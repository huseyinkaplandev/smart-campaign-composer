package claude

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"smart-campaign-composer/backend/internal/llm"
)

func TestCompleteMapsResponses(t *testing.T) {
	const validText = `{"outcome":"rule","rule":{"all":[{"attribute":"city","op":"eq","value":"İstanbul"}]},"unsupported_criteria":[]}`
	tests := []struct {
		fixture  string
		wantText string
		wantStop string
	}{
		{"valid", validText, llm.StopEndTurn},
		{"malformed", `{"outcome":"rule","rule":{`, llm.StopEndTurn},
		{"unknown-field", strings.TrimSuffix(validText, "}") + `,"sql":"SELECT 1"}`, llm.StopEndTurn},
		{"unknown-city", strings.Replace(validText, "İstanbul", "Atlantis", 1), llm.StopEndTurn},
		{"limit-overflow", `{"outcome":"rule","rule":{"all":[{"event":"purchase","op":"occurred","within_days":3650}]},"unsupported_criteria":[]}`, llm.StopEndTurn},
		{"refusal", "", llm.StopRefusal},
		{"max-tokens", `{"outcome":"rule","rule":{"all":[{"attri`, llm.StopMaxTokens},
		{"thinking", validText, llm.StopEndTurn},
	}
	for _, test := range tests {
		t.Run(test.fixture, func(t *testing.T) {
			fake := newFakeAPI(t, respond(t, http.StatusOK, test.fixture))
			got, err := New(fake.config(), nil).Complete(context.Background(), sampleRequest())
			if err != nil {
				t.Fatalf("Complete: %v", err)
			}
			want := llm.Response{
				Text: test.wantText, StopReason: test.wantStop, Model: "claude-haiku-5-5",
				InputTokens: 3062, OutputTokens: 59, CacheReadInputTokens: 17,
			}
			if got != want {
				t.Fatalf("response =\n%+v\nwant\n%+v", got, want)
			}
			if calls := len(fake.recorded()); calls != 1 {
				t.Fatalf("API was called %d times, want 1: an answered request is never retried", calls)
			}
		})
	}
}

func TestCompleteSendsTheRequest(t *testing.T) {
	fake := newFakeAPI(t, respond(t, http.StatusOK, "valid"))
	if _, err := New(fake.config(), nil).Complete(context.Background(), sampleRequest()); err != nil {
		t.Fatalf("Complete: %v", err)
	}
	request := fake.recorded()[0]
	if request.method != http.MethodPost || request.path != "/v1/messages" {
		t.Fatalf("request = %s %s", request.method, request.path)
	}
	if got := request.header.Get("Anthropic-Version"); got == "" {
		t.Fatal("no anthropic-version header")
	}
	var body map[string]any
	if err := json.Unmarshal(request.body, &body); err != nil {
		t.Fatalf("body: %v", err)
	}
	want := map[string]any{
		"model":      "claude-haiku-5-5",
		"max_tokens": 4096.0,
		"system":     []any{map[string]any{"type": "text", "text": "system prompt"}},
		"messages": []any{map[string]any{"role": "user", "content": []any{
			map[string]any{"type": "text", "text": "<brief>\n" + briefMarker + "\n</brief>"},
		}}},
		"thinking": map[string]any{"type": "disabled"},
		"output_config": map[string]any{
			"effort": "low",
			"format": map[string]any{"type": "json_schema", "schema": map[string]any{
				"type": "object", "additionalProperties": false,
				"required": []any{"outcome"}, "properties": map[string]any{"outcome": map[string]any{"type": "string"}},
			}},
		},
	}
	if !reflect.DeepEqual(body, want) {
		t.Fatalf("body =\n%v\nwant exactly\n%v", body, want)
	}
}

func TestCompleteOmitsWhatTheRequestLeavesEmpty(t *testing.T) {
	fake := newFakeAPI(t, respond(t, http.StatusOK, "valid"))
	request := llm.Request{Model: "claude-sonnet-5-5", User: "hello", MaxTokens: 10}
	if _, err := New(fake.config(), nil).Complete(context.Background(), request); err != nil {
		t.Fatalf("Complete: %v", err)
	}
	var body map[string]any
	if err := json.Unmarshal(fake.recorded()[0].body, &body); err != nil {
		t.Fatalf("body: %v", err)
	}
	for _, key := range []string{"system", "thinking", "output_config", "tools", "temperature"} {
		if _, found := body[key]; found {
			t.Errorf("body holds %q: %v", key, body[key])
		}
	}
}

func TestCompleteIgnoresTheEnvironment(t *testing.T) {
	t.Setenv("ANTHROPIC_API_KEY", "key-from-environment")
	t.Setenv("ANTHROPIC_AUTH_TOKEN", "token-from-environment")
	t.Setenv("ANTHROPIC_BASE_URL", "http://127.0.0.1:1")
	t.Setenv("ANTHROPIC_CUSTOM_HEADERS", "X-From-Environment: yes")
	fake := newFakeAPI(t, respond(t, http.StatusOK, "valid"))
	if _, err := New(fake.config(), nil).Complete(context.Background(), sampleRequest()); err != nil {
		t.Fatalf("Complete: %v", err)
	}
	for name, values := range fake.recorded()[0].header {
		if joined := strings.Join(values, ","); strings.Contains(joined, "from-environment") || name == "X-From-Environment" {
			t.Errorf("header %s comes from the environment", name)
		}
	}
}

func TestCompleteRetriesExactlyAsConfigured(t *testing.T) {
	tests := []struct {
		name       string
		maxRetries int
		status     int
		fixture    string
		wantCalls  int
	}{
		{"429 with one retry", 1, http.StatusTooManyRequests, "error-429", 2},
		{"429 with no retry", 0, http.StatusTooManyRequests, "error-429", 1},
		{"500 with two retries", 2, http.StatusInternalServerError, "error-429", 3},
		{"529 with one retry", 1, 529, "error-429", 2},
		{"400 is not retried", 1, http.StatusBadRequest, "error-400", 1},
		{"401 is not retried", 1, http.StatusUnauthorized, "error-400", 1},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			fake := newFakeAPI(t, respond(t, test.status, test.fixture))
			config := fake.config()
			config.MaxRetries = test.maxRetries
			_, err := New(config, nil).Complete(context.Background(), sampleRequest())
			if !errors.Is(err, llm.ErrUnavailable) || errors.Is(err, llm.ErrTimeout) {
				t.Fatalf("error = %v, want ErrUnavailable", err)
			}
			if got := len(fake.recorded()); got != test.wantCalls {
				t.Fatalf("API was called %d times, want %d", got, test.wantCalls)
			}
		})
	}

	t.Run("429 then an answer", func(t *testing.T) {
		fake := newFakeAPI(t, respond(t, http.StatusTooManyRequests, "error-429"), respond(t, http.StatusOK, "valid"))
		response, err := New(fake.config(), nil).Complete(context.Background(), sampleRequest())
		if err != nil || response.StopReason != llm.StopEndTurn {
			t.Fatalf("Complete = (%+v, %v)", response, err)
		}
	})
}

func TestUpstreamTimeoutStatusesAreTimeouts(t *testing.T) {
	tests := []struct {
		name       string
		status     int
		fixture    string
		maxRetries int
	}{
		{"504 with no retry", http.StatusGatewayTimeout, "error-429", 0},
		{"504 with one retry", http.StatusGatewayTimeout, "error-429", 1},
		{"408 with no retry", http.StatusRequestTimeout, "error-429", 0},
		{"408 with one retry", http.StatusRequestTimeout, "error-429", 1},
		{"500 that names a timeout", http.StatusInternalServerError, "error-timeout", 1},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			fake := newFakeAPI(t, respond(t, test.status, test.fixture))
			config := fake.config()
			config.MaxRetries = test.maxRetries
			_, err := New(config, nil).Complete(context.Background(), sampleRequest())
			if !errors.Is(err, llm.ErrTimeout) || errors.Is(err, llm.ErrUnavailable) {
				t.Fatalf("error = %v, want ErrTimeout and not ErrUnavailable", err)
			}
			if got, want := len(fake.recorded()), test.maxRetries+1; got != want {
				t.Fatalf("API was called %d times, want %d", got, want)
			}
		})
	}
}

func TestCompleteTransportFailures(t *testing.T) {
	t.Run("slow server times out per attempt", func(t *testing.T) {
		fake := newFakeAPI(t, hang)
		config := fake.config()
		config.Timeout = 50 * time.Millisecond
		started := time.Now()
		_, err := New(config, nil).Complete(context.Background(), sampleRequest())
		if !errors.Is(err, llm.ErrTimeout) {
			t.Fatalf("error = %v, want ErrTimeout", err)
		}
		if elapsed := time.Since(started); elapsed > config.WorstCase()+2*time.Second {
			t.Fatalf("took %s, worst case is %s", elapsed, config.WorstCase())
		}
		if got := len(fake.recorded()); got != 2 {
			t.Fatalf("API was called %d times, want 2", got)
		}
	})
	t.Run("the caller's deadline ends the call before the attempt timeout", func(t *testing.T) {
		fake := newFakeAPI(t, hang)
		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		defer cancel()
		_, err := New(fake.config(), nil).Complete(ctx, sampleRequest())
		if !errors.Is(err, llm.ErrTimeout) {
			t.Fatalf("error = %v, want ErrTimeout", err)
		}
		if got := len(fake.recorded()); got != 1 {
			t.Fatalf("API was called %d times, want 1", got)
		}
	})
	t.Run("a long Retry-After does not outlive the caller's deadline", func(t *testing.T) {
		fake := newFakeAPI(t, func(writer http.ResponseWriter, _ *http.Request) {
			writer.Header().Set("Retry-After", "3600")
			writer.WriteHeader(http.StatusTooManyRequests)
		})
		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		defer cancel()
		started := time.Now()
		_, err := New(fake.config(), nil).Complete(ctx, sampleRequest())
		if !errors.Is(err, llm.ErrTimeout) || time.Since(started) > 5*time.Second {
			t.Fatalf("error = %v after %s, want ErrTimeout at the deadline", err, time.Since(started))
		}
	})
	t.Run("a body that stalls times out", func(t *testing.T) {
		fake := newFakeAPI(t, func(writer http.ResponseWriter, request *http.Request) {
			writer.Header().Set("Content-Type", "application/json")
			_, _ = writer.Write([]byte(`{"id":`))
			writer.(http.Flusher).Flush()
			hang(writer, request)
		})
		config := fake.config()
		config.Timeout, config.MaxRetries = 100*time.Millisecond, 0
		_, err := New(config, nil).Complete(context.Background(), sampleRequest())
		if !errors.Is(err, llm.ErrTimeout) {
			t.Fatalf("error = %v, want ErrTimeout", err)
		}
	})
	t.Run("canceled caller", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		fake := newFakeAPI(t, func(_ http.ResponseWriter, request *http.Request) {
			cancel()
			<-request.Context().Done()
		})
		_, err := New(fake.config(), nil).Complete(ctx, sampleRequest())
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("error = %v, want context.Canceled", err)
		}
	})
	t.Run("connection refused", func(t *testing.T) {
		fake := newFakeAPI(t, hang)
		config := fake.config()
		config.MaxRetries = 0
		fake.server.Close()
		_, err := New(config, nil).Complete(context.Background(), sampleRequest())
		if !errors.Is(err, llm.ErrUnavailable) {
			t.Fatalf("error = %v, want ErrUnavailable", err)
		}
	})
	t.Run("answer that is not JSON", func(t *testing.T) {
		fake := newFakeAPI(t, func(writer http.ResponseWriter, _ *http.Request) {
			writer.Header().Set("Content-Type", "application/json")
			_, _ = writer.Write([]byte("not JSON"))
		})
		config := fake.config()
		config.MaxRetries = 0
		_, err := New(config, nil).Complete(context.Background(), sampleRequest())
		if !errors.Is(err, llm.ErrUnavailable) {
			t.Fatalf("error = %v, want ErrUnavailable", err)
		}
	})
}

func TestWorstCase(t *testing.T) {
	second := time.Second
	tests := []struct {
		timeout time.Duration
		retries int
		want    time.Duration
	}{
		{12 * second, 0, 12 * second},
		{12 * second, 1, 24*second + 500*time.Millisecond},
		{10 * second, 2, 31*second + 500*time.Millisecond},
		{second, 6, 7*second + 500*time.Millisecond + (1+2+4+8+8)*second},
	}
	for _, test := range tests {
		if got := (Config{Timeout: test.timeout, MaxRetries: test.retries}).WorstCase(); got != test.want {
			t.Errorf("WorstCase(%s, %d) = %s, want %s", test.timeout, test.retries, got, test.want)
		}
	}
}

func TestFailureLogNamesModelKindAndStatus(t *testing.T) {
	fake := newFakeAPI(t, respond(t, http.StatusBadRequest, "error-400"))
	var output bytes.Buffer
	_, _ = New(fake.config(), slog.New(slog.NewJSONHandler(&output, nil))).Complete(context.Background(), sampleRequest())
	var line map[string]any
	if err := json.Unmarshal(output.Bytes(), &line); err != nil {
		t.Fatalf("log %q: %v", output.String(), err)
	}
	delete(line, "time")
	want := map[string]any{
		"level": "WARN", "msg": "claude call failed", "model": "claude-haiku-5-5",
		"kind": llm.ErrUnavailable.Error(), "status": 400.0,
	}
	if !reflect.DeepEqual(line, want) {
		t.Fatalf("log line = %v, want exactly %v", line, want)
	}
}
