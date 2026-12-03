// Package llmcall stores one row per model call, for audit and evaluation.
package llmcall

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Kind is what the call was made for.
type Kind string

const (
	KindSegment Kind = "segment"
	KindContent Kind = "content"
)

// insertTimeout bounds the insert, which does not use the caller's deadline.
const insertTimeout = 2 * time.Second

// Call is one model call. A transport failure has no output and no stop
// reason; ErrorKind names it.
type Call struct {
	CampaignID    int64
	Kind          Kind
	Attempt       int
	Model         string
	PromptVersion string
	RawOutput     string
	StopReason    string
	// ValidationErrors is encoded as JSON; nil becomes an empty array.
	ValidationErrors any
	// Passed means the validator accepted the output.
	Passed       bool
	ErrorKind    string
	Latency      time.Duration
	InputTokens  int64
	OutputTokens int64
}

// Insert writes the row even when ctx is already done: a call that used up the
// request's time must still be recorded.
func Insert(ctx context.Context, pool *pgxpool.Pool, call Call) error {
	validationErrors := call.ValidationErrors
	if validationErrors == nil {
		validationErrors = []any{}
	}
	encoded, err := json.Marshal(validationErrors)
	if err != nil {
		return fmt.Errorf("encode validation errors: %w", err)
	}
	insertContext, cancel := context.WithTimeout(context.WithoutCancel(ctx), insertTimeout)
	defer cancel()
	_, err = pool.Exec(insertContext,
		`INSERT INTO llm_calls (campaign_id, kind, attempt, model, prompt_version, raw_output, stop_reason,
		        validation_errors, passed, error_kind, latency_ms, input_tokens, output_tokens)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8::jsonb, $9, $10, $11, $12, $13)`,
		call.CampaignID, string(call.Kind), call.Attempt, storable(call.Model), call.PromptVersion,
		storable(call.RawOutput), storable(call.StopReason), string(encoded), call.Passed, call.ErrorKind,
		call.Latency.Milliseconds(), call.InputTokens, call.OutputTokens)
	if err != nil {
		return fmt.Errorf("insert llm call: %w", err)
	}
	return nil
}

// storable replaces what a Postgres text column cannot hold: U+0000 and
// invalid UTF-8. Only the audit copy changes; the validator saw the original.
func storable(text string) string {
	replacement := string(utf8.RuneError)
	return strings.ReplaceAll(strings.ToValidUTF8(text, replacement), string(rune(0)), replacement)
}
