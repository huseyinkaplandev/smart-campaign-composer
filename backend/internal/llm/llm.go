// Package llm defines the language model interface. Implementations live in
// subpackages; tests never call a real provider (CLAUDE.md invariant 7).
package llm

import (
	"context"
	"errors"
)

// Mode selects the implementation.
type Mode string

const (
	ModeMock   Mode = "mock"
	ModeClaude Mode = "claude"
)

// Stop reasons that callers act on.
const (
	StopEndTurn               = "end_turn"
	StopRefusal               = "refusal"
	StopMaxTokens             = "max_tokens"
	StopContextWindowExceeded = "model_context_window_exceeded"
)

// Implementations wrap every transport failure in one of these errors.
var (
	ErrTimeout     = errors.New("llm: timeout")
	ErrUnavailable = errors.New("llm: unavailable")
)

// Purpose says what a request is for. Only the mock reads it, to pick an
// answer; a provider never sees it.
type Purpose string

const (
	PurposeSegment Purpose = ""
	PurposeContent Purpose = "content"
)

// Request is one non-streaming completion with a structured output schema.
type Request struct {
	Purpose         Purpose
	Model           string
	System          string
	User            string
	Schema          map[string]any
	MaxTokens       int64
	Effort          string
	DisableThinking bool
}

// Response is the model's answer. Text may violate the schema when StopReason
// is not StopEndTurn.
type Response struct {
	Text                 string
	StopReason           string
	Model                string
	InputTokens          int64
	OutputTokens         int64
	CacheReadInputTokens int64
}

// Client completes one request.
type Client interface {
	Complete(ctx context.Context, request Request) (Response, error)
}
