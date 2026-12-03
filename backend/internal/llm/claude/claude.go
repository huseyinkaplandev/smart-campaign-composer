// Package claude is the llm.Client for the Anthropic Messages API. It knows
// nothing about segments or message content.
package claude

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"

	"smart-campaign-composer/backend/internal/llm"
)

// APIKey prints and encodes as a placeholder, so a config that holds it can
// reach a log or a test failure without the key.
type APIKey string

const redactedKey = "[redacted]"

func (APIKey) String() string               { return redactedKey }
func (APIKey) GoString() string             { return redactedKey }
func (APIKey) MarshalText() ([]byte, error) { return []byte(redactedKey), nil }

// Config holds the connection settings.
type Config struct {
	APIKey APIKey
	// Timeout bounds one attempt.
	Timeout time.Duration
	// MaxRetries is the number of SDK retries after the first attempt.
	MaxRetries int
	// BaseURL and HTTPClient are for tests; empty means the real API.
	BaseURL    string
	HTTPClient *http.Client
}

// The SDK waits 0.5s, 1s, 2s, ... up to 8s between attempts.
const (
	firstBackoff = 500 * time.Millisecond
	maxBackoff   = 8 * time.Second
)

// WorstCase is the longest Complete can take when every attempt times out. A
// Retry-After header can exceed it; then the caller's deadline ends the call.
func (c Config) WorstCase() time.Duration {
	total := c.Timeout
	backoff := firstBackoff
	for range c.MaxRetries {
		total += min(backoff, maxBackoff) + c.Timeout
		backoff = min(backoff*2, maxBackoff)
	}
	return total
}

// Client sends requests to the Messages API. Retries are the SDK's.
type Client struct {
	api    anthropic.Client
	logger *slog.Logger
}

// New returns a Client. logger may be nil. Nothing is read from the
// environment.
func New(config Config, logger *slog.Logger) *Client {
	options := []option.RequestOption{
		option.WithoutEnvironmentDefaults(),
		option.WithAPIKey(string(config.APIKey)),
		option.WithRequestTimeout(config.Timeout),
		option.WithMaxRetries(config.MaxRetries),
	}
	if config.BaseURL != "" {
		options = append(options, option.WithBaseURL(config.BaseURL))
	}
	if config.HTTPClient != nil {
		options = append(options, option.WithHTTPClient(config.HTTPClient))
	}
	return &Client{api: anthropic.NewClient(options...), logger: logger}
}

// Complete returns the text blocks of the answer; other blocks, such as
// thinking, are skipped.
func (c *Client) Complete(ctx context.Context, request llm.Request) (llm.Response, error) {
	message, err := c.api.Messages.New(ctx, parameters(request))
	if err != nil {
		return llm.Response{}, c.failure(ctx, request.Model, err)
	}
	var text strings.Builder
	for _, block := range message.Content {
		if block.Type == "text" {
			text.WriteString(block.Text)
		}
	}
	return llm.Response{
		Text:                 text.String(),
		StopReason:           string(message.StopReason),
		Model:                message.Model,
		InputTokens:          message.Usage.InputTokens,
		OutputTokens:         message.Usage.OutputTokens,
		CacheReadInputTokens: message.Usage.CacheReadInputTokens,
	}, nil
}

func parameters(request llm.Request) anthropic.MessageNewParams {
	params := anthropic.MessageNewParams{
		Model:     request.Model,
		MaxTokens: request.MaxTokens,
		Messages:  []anthropic.MessageParam{anthropic.NewUserMessage(anthropic.NewTextBlock(request.User))},
	}
	if request.System != "" {
		params.System = []anthropic.TextBlockParam{{Text: request.System}}
	}
	if request.Schema != nil {
		params.OutputConfig.Format = anthropic.JSONOutputFormatParam{Schema: request.Schema}
	}
	if request.Effort != "" {
		params.OutputConfig.Effort = anthropic.OutputConfigEffort(request.Effort)
	}
	if request.DisableThinking {
		params.Thinking = anthropic.ThinkingConfigParamUnion{OfDisabled: &anthropic.ThinkingConfigDisabledParam{}}
	}
	return params
}

// failure keeps only the kind of an SDK error. Its text holds the URL and the
// response body, so it is neither logged nor wrapped.
func (c *Client) failure(ctx context.Context, model string, err error) error {
	if errors.Is(ctx.Err(), context.Canceled) {
		return context.Canceled
	}
	kind, status := llm.ErrUnavailable, 0
	var apiError *anthropic.Error
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		kind = llm.ErrTimeout
	case errors.As(err, &apiError):
		status = apiError.StatusCode
		if isUpstreamTimeout(apiError) {
			kind = llm.ErrTimeout
		}
	}
	if c.logger != nil {
		c.logger.WarnContext(ctx, "claude call failed", "model", model, "kind", kind.Error(), "status", status)
	}
	return kind
}

// isUpstreamTimeout reports an answer saying that the API ran out of time
// itself. timeout_error can come with a status other than 504.
func isUpstreamTimeout(apiError *anthropic.Error) bool {
	return apiError.StatusCode == http.StatusGatewayTimeout ||
		apiError.StatusCode == http.StatusRequestTimeout ||
		apiError.Type() == anthropic.ErrorTypeTimeoutError
}
