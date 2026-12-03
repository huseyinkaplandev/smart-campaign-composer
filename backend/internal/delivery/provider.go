package delivery

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Provider sends one message. The message id is the idempotency key.
type Provider interface {
	Send(ctx context.Context, message Message) (providerMessageID string, err error)
}

// ErrRejected means the provider will never accept the message.
var ErrRejected = errors.New("delivery: provider rejected the message")

// ThrottledError means the provider asks the whole channel to wait.
type ThrottledError struct {
	RetryAfter time.Duration
}

func (e *ThrottledError) Error() string {
	return fmt.Sprintf("delivery: provider throttled for %s", e.RetryAfter)
}

const (
	defaultRetryAfter = time.Second
	maxRetryAfter     = time.Minute
	maxAnswerBytes    = 4 << 10
)

// HTTPProvider calls the provider's HTTP API. Its errors hold neither the
// message nor the provider's answer, because they are stored and logged.
type HTTPProvider struct {
	baseURL string
	client  *http.Client
}

// NewHTTPProvider returns a provider at baseURL. The caller's context limits a call.
func NewHTTPProvider(baseURL string) *HTTPProvider {
	return &HTTPProvider{
		baseURL: strings.TrimRight(baseURL, "/"),
		client: &http.Client{
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

type smsRequest struct {
	To   string `json:"to"`
	Body string `json:"body"`
}

type emailRequest struct {
	To        string `json:"to"`
	Subject   string `json:"subject"`
	Preheader string `json:"preheader"`
	Body      string `json:"body"`
}

// Send implements Provider.
func (p *HTTPProvider) Send(ctx context.Context, message Message) (string, error) {
	var payload any = smsRequest{To: message.Recipient, Body: message.Body}
	if message.Channel == ChannelEmail {
		payload = emailRequest{
			To: message.Recipient, Subject: message.Subject, Preheader: message.Preheader, Body: message.Body,
		}
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return "", errors.New("delivery: encode message")
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, p.baseURL+"/"+string(message.Channel), bytes.NewReader(encoded))
	if err != nil {
		return "", errors.New("delivery: build request")
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Idempotency-Key", message.ID)

	response, err := p.client.Do(request)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return "", errors.New("delivery: provider timeout")
		}
		return "", errors.New("delivery: provider unreachable")
	}
	defer func() {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, maxAnswerBytes))
		_ = response.Body.Close()
	}()
	return readAnswer(response)
}

func readAnswer(response *http.Response) (string, error) {
	status := response.StatusCode
	switch {
	case status == http.StatusOK:
	case status == http.StatusTooManyRequests:
		return "", &ThrottledError{RetryAfter: retryAfter(response.Header.Get("Retry-After"))}
	case status >= 400 && status < 500 && status != http.StatusRequestTimeout:
		return "", fmt.Errorf("%w: status %d", ErrRejected, status)
	default:
		return "", fmt.Errorf("delivery: provider status %d", status)
	}
	var answer struct {
		MessageID string `json:"message_id"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, maxAnswerBytes)).Decode(&answer); err != nil || answer.MessageID == "" {
		return "", errors.New("delivery: provider answer without a message id")
	}
	return answer.MessageID, nil
}

func retryAfter(header string) time.Duration {
	seconds, err := strconv.Atoi(header)
	if err != nil || seconds < 1 {
		return defaultRetryAfter
	}
	if seconds > int(maxRetryAfter/time.Second) {
		return maxRetryAfter
	}
	return time.Duration(seconds) * time.Second
}
