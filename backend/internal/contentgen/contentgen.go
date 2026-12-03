// Package contentgen asks the model for the message content of a campaign and
// accepts it only after the content validator passes.
package contentgen

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"smart-campaign-composer/backend/internal/content"
	"smart-campaign-composer/backend/internal/llm"
	"smart-campaign-composer/backend/internal/llmcall"
)

// PromptVersion identifies the first prompt, RepairPromptVersion the repair
// prompt.
const (
	PromptVersion       = "content-v2"
	RepairPromptVersion = "content-repair-v2"
)

// Budget bounds one Generate call, repair included. It equals
// segmentgen.Budget, which the startup check compares the timeouts with.
const Budget = 50 * time.Second

// MaxCalls is the number of model calls one Generate makes at most.
const MaxCalls = 2

// MaxReportedErrors bounds the error list of ErrInvalid, and with it the API
// response, the repair prompt and the llm_calls row.
const MaxReportedErrors = 50

var (
	// ErrRefusal means the model refused the brief.
	ErrRefusal = errors.New("contentgen: model refused")
	// ErrMaxTokens means the answer was cut off.
	ErrMaxTokens = errors.New("contentgen: answer was cut off")
	// ErrClient is a client failure that is neither llm.ErrTimeout nor
	// llm.ErrUnavailable. The cause is not attached: its text may hold prompt
	// or output text, which must not reach the logs.
	ErrClient = errors.New("contentgen: llm client failed")
)

// ErrInvalid lists the validation errors of the model's last answer, at most
// MaxReportedErrors of them.
type ErrInvalid struct {
	Errors []content.Error
}

// Error names only the error codes, so it is safe to log.
func (e *ErrInvalid) Error() string {
	return "contentgen: invalid content: " + strings.Join(e.codes(), ", ")
}

func (e *ErrInvalid) codes() []string {
	codes := make([]string, 0, len(e.Errors))
	for _, reported := range e.Errors {
		codes = append(codes, reported.Code)
	}
	return codes
}

// Config holds the model settings. RepairModel corrects an invalid answer.
type Config struct {
	Model       string
	RepairModel string
	MaxTokens   int64
}

// Generator turns briefs into validated content.
type Generator struct {
	pool   *pgxpool.Pool
	client llm.Client
	config Config
	logger *slog.Logger
}

// New returns a Generator. logger may be nil.
func New(pool *pgxpool.Pool, client llm.Client, config Config, logger *slog.Logger) *Generator {
	return &Generator{pool: pool, client: client, config: config, logger: logger}
}

// Generate asks the model and validates its answer. An invalid answer gets one
// repair call with the repair model; no other failure does. Every call is
// written to llm_calls, and an answer whose row cannot be written is not used.
func (g *Generator) Generate(ctx context.Context, campaignID int64, brief string) (content.Content, error) {
	ctx, cancel := context.WithTimeout(ctx, Budget)
	defer cancel()

	user, err := userMessage(brief)
	if err != nil {
		return content.Content{}, err
	}
	request := llm.Request{
		Purpose:         llm.PurposeContent,
		Model:           g.config.Model,
		System:          systemPrompt(),
		User:            user,
		Schema:          content.OutputSchema(),
		MaxTokens:       g.config.MaxTokens,
		Effort:          "low",
		DisableThinking: true,
	}
	generated, previous, err := g.attempt(ctx, campaignID, 1, PromptVersion, request, brief)
	var invalid *ErrInvalid
	if !errors.As(err, &invalid) {
		return generated, err
	}

	// The repair model rejects disabled thinking (DECISIONS #58).
	request.Model = g.config.RepairModel
	request.DisableThinking = false
	request.User, err = repairMessage(brief, previous, invalid.Errors)
	if err != nil {
		return content.Content{}, err
	}
	generated, _, err = g.attempt(ctx, campaignID, MaxCalls, RepairPromptVersion, request, brief)
	return generated, err
}

// attempt makes one call, validates the answer, logs and records it. It also
// returns the answer's text for the repair prompt.
func (g *Generator) attempt(ctx context.Context, campaignID int64, number int, promptVersion string,
	request llm.Request, brief string) (content.Content, string, error) {
	started := time.Now()
	response, err := g.client.Complete(ctx, request)
	latency := time.Since(started)

	var generated content.Content
	if err != nil {
		err = clientError(err)
	} else {
		generated, err = evaluate(response, brief)
	}

	call := llmcall.Call{
		CampaignID:    campaignID,
		Kind:          llmcall.KindContent,
		Attempt:       number,
		Model:         request.Model,
		PromptVersion: promptVersion,
		RawOutput:     response.Text,
		StopReason:    response.StopReason,
		Passed:        err == nil,
		ErrorKind:     errorKind(err),
		Latency:       latency,
		InputTokens:   response.InputTokens,
		OutputTokens:  response.OutputTokens,
	}
	g.logAttempt(ctx, call, errorCodes(err))
	var invalid *ErrInvalid
	if errors.As(err, &invalid) {
		call.ValidationErrors = invalid.Errors
	}
	if insertError := llmcall.Insert(ctx, g.pool, call); insertError != nil {
		return content.Content{}, "", fmt.Errorf("contentgen: %w", insertError)
	}
	return generated, response.Text, err
}

// evaluate checks the stop reason first: the text may violate the schema when
// the model refused or was cut off.
func evaluate(response llm.Response, brief string) (content.Content, error) {
	switch response.StopReason {
	case llm.StopRefusal:
		return content.Content{}, ErrRefusal
	case llm.StopMaxTokens, llm.StopContextWindowExceeded:
		return content.Content{}, ErrMaxTokens
	}
	generated, problems := content.Parse(response.Text, brief)
	if len(problems) > 0 {
		return content.Content{}, &ErrInvalid{Errors: problems[:min(len(problems), MaxReportedErrors)]}
	}
	return generated, nil
}

// clientError keeps the kind of a client error and drops its text.
func clientError(err error) error {
	for _, kind := range []error{llm.ErrTimeout, llm.ErrUnavailable, context.DeadlineExceeded, context.Canceled} {
		if errors.Is(err, kind) {
			return kind
		}
	}
	return ErrClient
}

// logAttempt writes codes and numbers only: never the brief, the answer, or
// the paths and messages of validation errors, which quote the answer.
func (g *Generator) logAttempt(ctx context.Context, call llmcall.Call, codes []string) {
	if g.logger == nil {
		return
	}
	level := slog.LevelInfo
	if !call.Passed {
		level = slog.LevelWarn
	}
	g.logger.Log(ctx, level, "content generation",
		"campaign_id", call.CampaignID,
		"attempt", call.Attempt,
		"model", call.Model,
		"stop_reason", call.StopReason,
		"error_codes", codes,
		"latency_ms", call.Latency.Milliseconds(),
		"input_tokens", call.InputTokens,
		"output_tokens", call.OutputTokens)
}

// errorKind is the llm_calls error_kind: empty when the call gave content.
func errorKind(err error) string {
	var invalid *ErrInvalid
	if errors.As(err, &invalid) {
		return "content_invalid"
	}
	if codes := errorCodes(err); len(codes) > 0 {
		return codes[0]
	}
	return ""
}

func errorCodes(err error) []string {
	var invalid *ErrInvalid
	switch {
	case err == nil:
		return []string{}
	case errors.As(err, &invalid):
		return invalid.codes()
	case errors.Is(err, ErrRefusal):
		return []string{"llm_refusal"}
	case errors.Is(err, ErrMaxTokens):
		return []string{"llm_max_tokens"}
	case errors.Is(err, llm.ErrUnavailable):
		return []string{"llm_unavailable"}
	case errors.Is(err, ErrClient):
		return []string{"llm_client_failed"}
	default:
		return []string{"timeout"}
	}
}
