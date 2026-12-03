package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"smart-campaign-composer/backend/internal/llm/claude"
	"smart-campaign-composer/backend/internal/seed"
	"smart-campaign-composer/backend/internal/store"
	"smart-campaign-composer/backend/internal/store/storetest"
)

const handlerLimit = 60 * time.Second

// attemptPlan is what the fake API does with one HTTP request: wait, then
// answer. A plan without a status never answers.
type attemptPlan struct {
	wait       time.Duration
	status     int
	text       string
	retryAfter string
}

// fakeTransport plays the plans in order on the clock of the test.
type fakeTransport struct {
	mutex    sync.Mutex
	plans    []attemptPlan
	models   []string
	bodies   [][]byte
	deadline []time.Time
}

func (f *fakeTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	body, err := io.ReadAll(request.Body)
	if err != nil {
		return nil, err
	}
	var sent struct {
		Model string `json:"model"`
	}
	if err := json.Unmarshal(body, &sent); err != nil {
		return nil, err
	}
	f.mutex.Lock()
	index := len(f.models)
	f.models = append(f.models, sent.Model)
	f.bodies = append(f.bodies, body)
	deadline, _ := request.Context().Deadline()
	f.deadline = append(f.deadline, deadline)
	f.mutex.Unlock()
	if index >= len(f.plans) {
		return nil, fmt.Errorf("unplanned request %d", index+1)
	}

	plan := f.plans[index]
	if plan.status == 0 {
		<-request.Context().Done()
		return nil, request.Context().Err()
	}
	select {
	case <-time.After(plan.wait):
	case <-request.Context().Done():
		return nil, request.Context().Err()
	}
	content, err := json.Marshal(map[string]any{
		"id": "msg_test", "type": "message", "role": "assistant", "model": sent.Model,
		"content":     []any{map[string]any{"type": "text", "text": plan.text}},
		"stop_reason": "end_turn", "usage": map[string]any{"input_tokens": 1, "output_tokens": 1},
	})
	if err != nil {
		return nil, err
	}
	header := http.Header{"Content-Type": {"application/json"}}
	if plan.retryAfter != "" {
		header.Set("Retry-After", plan.retryAfter)
	}
	return &http.Response{
		StatusCode: plan.status, Header: header, Request: request, Body: io.NopCloser(bytes.NewReader(content)),
	}, nil
}

// claudeHandler is the production wiring with the default numbers; only the
// transport is fake.
func claudeHandler(t *testing.T, pool *pgxpool.Pool, transport http.RoundTripper) http.Handler {
	t.Helper()
	config, err := loadLLMConfig(environment(map[string]string{"LLM_MODE": "claude", "ANTHROPIC_API_KEY": apiKeyValue}))
	if err != nil {
		t.Fatalf("loadLLMConfig: %v", err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	claudeConfig := config.claudeConfig()
	claudeConfig.HTTPClient = &http.Client{Transport: transport}
	return newHandler(pool, config, claude.New(claudeConfig, logger), logger)
}

func TestSegmentRequestFitsTheHandlerLimit(t *testing.T) {
	const (
		haiku  = "claude-haiku-5-5"
		sonnet = "claude-sonnet-5-5"
		late   = 11900 * time.Millisecond
	)
	valid := `{"outcome":"rule","rule":{"all":[{"attribute":"city","op":"eq","value":"İstanbul"}]},"unsupported_criteria":[]}`
	hang := attemptPlan{}
	answer := func(wait time.Duration, text string) attemptPlan {
		return attemptPlan{wait: wait, status: http.StatusOK, text: text}
	}
	tests := []struct {
		name       string
		plans      []attemptPlan
		wantStatus int
		wantError  string
		wantModels []string
		wantRows   []string
		atLeast    time.Duration
		atMost     time.Duration
	}{
		{
			name:       "every attempt of the first call hangs, no repair follows",
			plans:      []attemptPlan{hang, hang},
			wantStatus: http.StatusGatewayTimeout, wantError: "timeout",
			wantModels: []string{haiku, haiku},
			wantRows:   []string{"1 timeout false"},
			atLeast:    24 * time.Second, atMost: 24500 * time.Millisecond,
		},
		{
			name:       "worst case: late invalid answer, then every repair attempt hangs",
			plans:      []attemptPlan{hang, answer(late, "not JSON"), hang, hang},
			wantStatus: http.StatusGatewayTimeout, wantError: "timeout",
			wantModels: []string{haiku, haiku, sonnet, sonnet},
			wantRows:   []string{"1 segment_invalid false", "2 timeout false"},
			atLeast:    48 * time.Second, atMost: 49 * time.Second,
		},
		{
			name:       "worst case that still succeeds: late invalid answer, late correct repair",
			plans:      []attemptPlan{hang, answer(late, "not JSON"), hang, answer(late, valid)},
			wantStatus: http.StatusOK,
			wantModels: []string{haiku, haiku, sonnet, sonnet},
			wantRows:   []string{"1 segment_invalid false", "2  true"},
			atLeast:    48 * time.Second, atMost: 49 * time.Second,
		},
		{
			name:       "worst case that stays invalid",
			plans:      []attemptPlan{hang, answer(late, "not JSON"), hang, answer(late, "not JSON")},
			wantStatus: http.StatusUnprocessableEntity, wantError: "segment_invalid",
			wantModels: []string{haiku, haiku, sonnet, sonnet},
			wantRows:   []string{"1 segment_invalid false", "2 segment_invalid false"},
			atLeast:    48 * time.Second, atMost: 49 * time.Second,
		},
		{
			name:       "a long Retry-After in the first call is cut at the budget",
			plans:      []attemptPlan{{wait: time.Second, status: http.StatusTooManyRequests, retryAfter: "3600"}},
			wantStatus: http.StatusGatewayTimeout, wantError: "timeout",
			wantModels: []string{haiku},
			wantRows:   []string{"1 timeout false"},
			atLeast:    50 * time.Second, atMost: 50 * time.Second,
		},
		{
			name: "a long Retry-After in the repair call is cut at the same budget",
			plans: []attemptPlan{
				hang, answer(late, "not JSON"), {wait: late, status: http.StatusTooManyRequests, retryAfter: "3600"},
			},
			wantStatus: http.StatusGatewayTimeout, wantError: "timeout",
			wantModels: []string{haiku, haiku, sonnet},
			wantRows:   []string{"1 segment_invalid false", "2 timeout false"},
			atLeast:    50 * time.Second, atMost: 50 * time.Second,
		},
		{
			name: "a Retry-After that leaves too little time cuts the repair call",
			plans: []attemptPlan{
				{wait: late, status: http.StatusTooManyRequests, retryAfter: "20"}, answer(late, "not JSON"), hang,
			},
			wantStatus: http.StatusGatewayTimeout, wantError: "timeout",
			wantModels: []string{haiku, haiku, sonnet},
			wantRows:   []string{"1 segment_invalid false", "2 timeout false"},
			atLeast:    50 * time.Second, atMost: 50 * time.Second,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			database := storetest.NewDB(t)
			if _, err := seed.Run(context.Background(), database.Pool, time.Now()); err != nil {
				t.Fatalf("seed: %v", err)
			}
			transport := &fakeTransport{plans: test.plans}
			synctest.Test(t, func(t *testing.T) {
				// The pool lives in the bubble: its channels must not cross it.
				pool, err := store.Open(context.Background(), database.URL)
				if err != nil {
					t.Fatalf("open: %v", err)
				}
				defer pool.Close()
				handler := claudeHandler(t, pool, transport)
				id := createCampaign(t, handler)

				started := time.Now()
				recorder := post(handler, "/api/campaigns/"+strconv.FormatInt(id, 10)+"/segment", "", nil)
				elapsed := time.Since(started)

				if elapsed > handlerLimit {
					t.Errorf("request took %s, the handler limit is %s", elapsed, handlerLimit)
				}
				if elapsed < test.atLeast || elapsed > test.atMost {
					t.Errorf("request took %s, want between %s and %s", elapsed, test.atLeast, test.atMost)
				}
				if recorder.Code != test.wantStatus || (test.wantError != "" && errorCodeOf(t, recorder) != test.wantError) {
					t.Errorf("response = %d %s, want %d %s", recorder.Code, recorder.Body.String(), test.wantStatus, test.wantError)
				}
				if !slices.Equal(transport.models, test.wantModels) {
					t.Errorf("models = %q, want %q", transport.models, test.wantModels)
				}
				for index, deadline := range transport.deadline {
					if deadline.IsZero() || deadline.After(started.Add(50*time.Second)) {
						t.Errorf("attempt %d has deadline %v, want one within 50s of the start", index+1, deadline)
					}
				}
			})
			requireCallRows(t, database.Pool, test.wantRows)
		})
	}
}

func requireCallRows(t *testing.T, pool *pgxpool.Pool, want []string) {
	t.Helper()
	var joined string
	if err := pool.QueryRow(context.Background(),
		`SELECT coalesce(string_agg(attempt || ' ' || error_kind || ' ' || passed, E'\n' ORDER BY id), '') FROM llm_calls`).
		Scan(&joined); err != nil {
		t.Fatalf("read llm_calls: %v", err)
	}
	if joined != strings.Join(want, "\n") {
		t.Errorf("llm_calls rows:\n%s\nwant:\n%s", joined, strings.Join(want, "\n"))
	}
}
