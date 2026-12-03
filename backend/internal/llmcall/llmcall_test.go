package llmcall_test

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"smart-campaign-composer/backend/internal/llmcall"
	"smart-campaign-composer/backend/internal/store/storetest"
)

func newPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	database := storetest.NewDB(t)
	if _, err := database.Pool.Exec(context.Background(),
		`INSERT INTO campaigns (id, brief) VALUES (42, 'brief')`); err != nil {
		t.Fatalf("insert campaign: %v", err)
	}
	return database.Pool
}

func TestInsertStoresEveryField(t *testing.T) {
	pool := newPool(t)
	before := time.Now().Add(-time.Minute)
	err := llmcall.Insert(context.Background(), pool, llmcall.Call{
		CampaignID: 42, Kind: llmcall.KindContent, Attempt: 2, Model: "some-model", PromptVersion: "content-v3",
		RawOutput: "Merhaba İstanbul", StopReason: "end_turn",
		ValidationErrors: []map[string]string{{"path": "$.sms", "code": "too_long"}},
		Passed:           true, ErrorKind: "kind", Latency: 1234567 * time.Microsecond,
		InputTokens: 3062, OutputTokens: 59,
	})
	if err != nil {
		t.Fatalf("Insert: %v", err)
	}

	var stored []byte
	var createdAt time.Time
	if err := pool.QueryRow(context.Background(),
		`SELECT to_jsonb(llm_calls) - 'id' - 'created_at', created_at FROM llm_calls`).Scan(&stored, &createdAt); err != nil {
		t.Fatalf("read row: %v", err)
	}
	var got map[string]any
	if err := json.Unmarshal(stored, &got); err != nil {
		t.Fatalf("decode row: %v", err)
	}
	want := map[string]any{
		"campaign_id": 42.0, "kind": "content", "attempt": 2.0, "model": "some-model", "prompt_version": "content-v3",
		"raw_output": "Merhaba İstanbul", "stop_reason": "end_turn",
		"validation_errors": []any{map[string]any{"path": "$.sms", "code": "too_long"}},
		"passed":            true, "error_kind": "kind", "latency_ms": 1234.0, "input_tokens": 3062.0, "output_tokens": 59.0,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("row =\n%v\nwant exactly these columns\n%v", got, want)
	}
	if createdAt.Before(before) {
		t.Fatalf("created_at = %v", createdAt)
	}
}

func TestInsertStoresATransportFailure(t *testing.T) {
	pool := newPool(t)
	call := llmcall.Call{CampaignID: 42, Kind: llmcall.KindSegment, Attempt: 1, Model: "m", PromptVersion: "v", ErrorKind: "timeout"}
	if err := llmcall.Insert(context.Background(), pool, call); err != nil {
		t.Fatalf("Insert: %v", err)
	}
	var output, stopReason, validationErrors string
	if err := pool.QueryRow(context.Background(),
		`SELECT raw_output, stop_reason, validation_errors::text FROM llm_calls`).Scan(&output, &stopReason, &validationErrors); err != nil {
		t.Fatalf("read row: %v", err)
	}
	if output != "" || stopReason != "" || validationErrors != "[]" {
		t.Fatalf("row = %q, %q, %s", output, stopReason, validationErrors)
	}
}

func TestInsertReplacesWhatPostgresCannotStore(t *testing.T) {
	pool := newPool(t)
	call := llmcall.Call{
		CampaignID: 42, Kind: llmcall.KindSegment, Attempt: 1, Model: "m", PromptVersion: "v",
		RawOutput: "a" + string(rune(0)) + "b" + string([]byte{0xFF}) + "ş",
	}
	if err := llmcall.Insert(context.Background(), pool, call); err != nil {
		t.Fatalf("Insert: %v", err)
	}
	var output string
	if err := pool.QueryRow(context.Background(), `SELECT raw_output FROM llm_calls`).Scan(&output); err != nil {
		t.Fatalf("read row: %v", err)
	}
	replacement := string(rune(0xFFFD))
	if want := "a" + replacement + "b" + replacement + "ş"; output != want {
		t.Fatalf("raw_output = %q, want %q", output, want)
	}
}

func TestInsertWorksAfterTheCallersDeadline(t *testing.T) {
	pool := newPool(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	call := llmcall.Call{CampaignID: 42, Kind: llmcall.KindSegment, Attempt: 1, Model: "m", PromptVersion: "v", ErrorKind: "timeout"}
	if err := llmcall.Insert(ctx, pool, call); err != nil {
		t.Fatalf("Insert with a done context: %v", err)
	}
}

func TestInsertRejectsUnknownCampaignKindAndAttempt(t *testing.T) {
	pool := newPool(t)
	valid := llmcall.Call{CampaignID: 42, Kind: llmcall.KindSegment, Attempt: 1}
	tests := []struct {
		name   string
		change func(*llmcall.Call)
	}{
		{"unknown campaign", func(call *llmcall.Call) { call.CampaignID = 43 }},
		{"unknown kind", func(call *llmcall.Call) { call.Kind = "other" }},
		{"attempt 0", func(call *llmcall.Call) { call.Attempt = 0 }},
		{"attempt 3", func(call *llmcall.Call) { call.Attempt = 3 }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			call := valid
			test.change(&call)
			if err := llmcall.Insert(context.Background(), pool, call); err == nil {
				t.Fatal("Insert succeeded")
			}
		})
	}
	if err := llmcall.Insert(context.Background(), pool, valid); err != nil {
		t.Fatalf("control: the unchanged call is rejected too: %v", err)
	}
}
