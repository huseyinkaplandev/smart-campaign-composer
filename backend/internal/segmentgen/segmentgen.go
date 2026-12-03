// Package segmentgen asks the model for a segment rule and accepts it only
// after the segment validator passes.
package segmentgen

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"smart-campaign-composer/backend/internal/llm"
	"smart-campaign-composer/backend/internal/segment"
)

// PromptVersion identifies the system prompt.
const PromptVersion = "segment-v1"

// Limits on unsupported_criteria, the only free text the model returns.
const (
	MaxUnsupportedCriteria = 20
	MaxCriterionRunes      = 200
)

// CodeOutcomeMismatch means the outcome and the rule contradict each other.
const CodeOutcomeMismatch = "outcome_mismatch"

var (
	// ErrRefusal means the model refused the brief.
	ErrRefusal = errors.New("segmentgen: model refused")
	// ErrMaxTokens means the answer was cut off.
	ErrMaxTokens = errors.New("segmentgen: answer was cut off")
	// ErrClient is a client failure that is neither llm.ErrTimeout nor
	// llm.ErrUnavailable. The cause is not attached: its text may hold prompt
	// or output text, which must not reach the logs.
	ErrClient = errors.New("segmentgen: llm client failed")
)

// ErrNeedsCriteria means the brief has no criterion that yields a rule.
type ErrNeedsCriteria struct {
	// Reason is segment.OutcomeTooVague or segment.OutcomeEveryone.
	Reason              string
	UnsupportedCriteria []string
}

func (e *ErrNeedsCriteria) Error() string {
	return "segmentgen: brief needs criteria: " + e.Reason
}

// ErrInvalid lists every validation error of the model's proposal. Paths
// starting with "$" are inside the rule; paths starting with "proposal" are in
// the envelope around it.
type ErrInvalid struct {
	Errors []segment.Error
}

// Error names only the error codes, so it is safe to log.
func (e *ErrInvalid) Error() string {
	return "segmentgen: invalid proposal: " + strings.Join(e.codes(), ", ")
}

func (e *ErrInvalid) codes() []string {
	codes := make([]string, 0, len(e.Errors))
	for _, reported := range e.Errors {
		codes = append(codes, reported.Code)
	}
	return codes
}

// Config holds the model settings.
type Config struct {
	Model     string
	MaxTokens int64
}

// Result is a validated proposal.
type Result struct {
	// Rule is the parsed rule; RawRule is the JSON it was parsed from.
	Rule                segment.Rule
	RawRule             json.RawMessage
	UnsupportedCriteria []string
}

// Generator turns briefs into validated rules.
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

// Generate asks the model once and validates its answer. It writes nothing to
// the database.
func (g *Generator) Generate(ctx context.Context, campaignID int64, brief string) (Result, error) {
	cities, err := segment.LoadCities(ctx, g.pool)
	if err != nil {
		return Result{}, err
	}
	schema, err := segment.OutputSchema(cities)
	if err != nil {
		return Result{}, err
	}

	started := time.Now()
	response, err := g.client.Complete(ctx, llm.Request{
		Model:           g.config.Model,
		System:          systemPrompt(cities),
		User:            userMessage(brief),
		Schema:          schema,
		MaxTokens:       g.config.MaxTokens,
		Effort:          "low",
		DisableThinking: true,
	})
	latency := time.Since(started)

	var result Result
	if err != nil {
		err = clientError(err)
	} else {
		result, err = evaluate(response, cities)
	}
	g.logAttempt(ctx, campaignID, response.StopReason, err, latency)
	return result, err
}

// evaluate checks the stop reason first: the text may violate the schema when
// the model refused or was cut off.
func evaluate(response llm.Response, cities []string) (Result, error) {
	switch response.StopReason {
	case llm.StopRefusal:
		return Result{}, ErrRefusal
	case llm.StopMaxTokens, llm.StopContextWindowExceeded:
		return Result{}, ErrMaxTokens
	}
	proposal, problems := parseProposal(response.Text, cities)
	if len(problems) > 0 {
		return Result{}, &ErrInvalid{Errors: problems}
	}
	if proposal.outcome != segment.OutcomeRule {
		return Result{}, &ErrNeedsCriteria{Reason: proposal.outcome, UnsupportedCriteria: proposal.criteria}
	}
	return Result{Rule: proposal.rule, RawRule: proposal.rawRule, UnsupportedCriteria: proposal.criteria}, nil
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

// logAttempt writes codes only: never the brief, the answer, or the paths and
// messages of validation errors, which quote the answer.
func (g *Generator) logAttempt(ctx context.Context, campaignID int64, stopReason string, err error, latency time.Duration) {
	if g.logger == nil {
		return
	}
	level := slog.LevelInfo
	if err != nil {
		level = slog.LevelWarn
	}
	g.logger.Log(ctx, level, "segment generation",
		"campaign_id", campaignID,
		"attempt", 1,
		"model", g.config.Model,
		"stop_reason", stopReason,
		"error_codes", errorCodes(err),
		"latency_ms", latency.Milliseconds())
}

func errorCodes(err error) []string {
	var invalid *ErrInvalid
	var needsCriteria *ErrNeedsCriteria
	switch {
	case err == nil:
		return []string{}
	case errors.As(err, &invalid):
		return invalid.codes()
	case errors.As(err, &needsCriteria):
		return []string{needsCriteria.Reason}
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
