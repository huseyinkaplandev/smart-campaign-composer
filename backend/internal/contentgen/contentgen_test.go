package contentgen_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"smart-campaign-composer/backend/internal/content"
	"smart-campaign-composer/backend/internal/contentgen"
	"smart-campaign-composer/backend/internal/llm"
	"smart-campaign-composer/backend/internal/llm/mock"
	"smart-campaign-composer/backend/internal/segmentgen"
	"smart-campaign-composer/backend/internal/store/storetest"
)

const (
	campaignID  = 42
	sampleBrief = "İstanbul'da son 30 günde sepete ürün ekleyip alışveriş yapmayan kullanıcılara kampanya gönder."
)

func testConfig() contentgen.Config {
	return contentgen.Config{Model: "content-model", RepairModel: "repair-model", MaxTokens: 2345}
}

// newPool returns a migrated database with the campaign the tests generate
// for: llm_calls rows need an existing campaign.
func newPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool := storetest.NewDB(t).Pool
	if _, err := pool.Exec(context.Background(),
		`INSERT INTO campaigns (id, brief) VALUES ($1, 'brief')`, campaignID); err != nil {
		t.Fatalf("insert campaign: %v", err)
	}
	return pool
}

func sample(marker string) content.Content {
	return content.Content{
		SMS:   content.SMS{Body: "Merhaba {{first_name}} " + marker},
		Email: content.Email{Subject: "Konu " + marker, Preheader: "Ön başlık", Body: "Gövde\nmetni"},
	}
}

func answerText(t *testing.T, answered content.Content) string {
	t.Helper()
	encoded, err := json.Marshal(answered)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	return string(encoded)
}

func answer(text string) mock.ScriptedResponse {
	return mock.ScriptedResponse{Response: llm.Response{
		Text: text, StopReason: llm.StopEndTurn, InputTokens: 11, OutputTokens: 22,
	}}
}

func generate(t *testing.T, pool *pgxpool.Pool, client llm.Client, brief string) (content.Content, error) {
	t.Helper()
	return contentgen.New(pool, client, testConfig(), nil).Generate(context.Background(), campaignID, brief)
}

type callRow struct {
	Attempt                   int
	Kind, Model, Prompt, Raw  string
	Passed                    bool
	ErrorKind                 string
	InputTokens, OutputTokens int64
}

func readCalls(t *testing.T, pool *pgxpool.Pool) []callRow {
	t.Helper()
	rows, err := pool.Query(context.Background(),
		`SELECT attempt, kind, model, prompt_version, raw_output, passed, error_kind, input_tokens, output_tokens
		 FROM llm_calls ORDER BY id`)
	if err != nil {
		t.Fatalf("read llm_calls: %v", err)
	}
	defer rows.Close()
	var calls []callRow
	for rows.Next() {
		var call callRow
		if err := rows.Scan(&call.Attempt, &call.Kind, &call.Model, &call.Prompt, &call.Raw, &call.Passed,
			&call.ErrorKind, &call.InputTokens, &call.OutputTokens); err != nil {
			t.Fatalf("scan: %v", err)
		}
		calls = append(calls, call)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("read llm_calls: %v", err)
	}
	return calls
}

func TestGenerateReturnsAValidAnswerWithOneCall(t *testing.T) {
	pool := newPool(t)
	text := answerText(t, sample("bir"))
	client := mock.Scripted(answer(text))
	got, err := generate(t, pool, client, sampleBrief)
	if err != nil || got != sample("bir") {
		t.Fatalf("Generate = (%+v, %v)", got, err)
	}
	requests := client.Requests()
	if len(requests) != 1 {
		t.Fatalf("calls = %d, want 1", len(requests))
	}
	request := requests[0]
	if request.Purpose != llm.PurposeContent || request.Model != "content-model" || request.MaxTokens != 2345 ||
		request.Effort != "low" || !request.DisableThinking || request.Schema == nil {
		t.Fatalf("request = %+v", request)
	}
	want := callRow{1, "content", "content-model", contentgen.PromptVersion, text, true, "", 11, 22}
	if calls := readCalls(t, pool); len(calls) != 1 || calls[0] != want {
		t.Fatalf("llm_calls = %+v, want %+v", calls, want)
	}
}

func TestGenerateRepairsOnceWithTheRepairModel(t *testing.T) {
	pool := newPool(t)
	rejected := sample("bir")
	rejected.SMS.Body = strings.Repeat("a", 161)
	rejectedText := answerText(t, rejected)
	client := mock.Scripted(answer(rejectedText), answer(answerText(t, sample("iki"))))
	got, err := generate(t, pool, client, sampleBrief)
	if err != nil || got != sample("iki") {
		t.Fatalf("Generate = (%+v, %v), want the repaired answer", got, err)
	}
	requests := client.Requests()
	if len(requests) != 2 {
		t.Fatalf("calls = %d, want 2", len(requests))
	}
	repair := requests[1]
	if repair.Model != "repair-model" || repair.DisableThinking || repair.System != requests[0].System {
		t.Fatalf("repair request = %+v", repair)
	}
	encoded, _, _ := strings.Cut(repair.User, "\n")
	var data struct {
		Brief            string          `json:"brief"`
		PreviousAnswer   string          `json:"previous_answer"`
		ValidationErrors []content.Error `json:"validation_errors"`
	}
	if err := json.Unmarshal([]byte(encoded), &data); err != nil {
		t.Fatalf("repair message is not JSON: %v", err)
	}
	if data.Brief != sampleBrief || data.PreviousAnswer != rejectedText || len(data.ValidationErrors) != 1 ||
		data.ValidationErrors[0].Code != content.CodeTooLong {
		t.Fatalf("repair data = %+v", data)
	}
	calls := readCalls(t, pool)
	if len(calls) != 2 || calls[0].Passed || calls[0].ErrorKind != "content_invalid" ||
		!calls[1].Passed || calls[1].Attempt != 2 || calls[1].Model != "repair-model" ||
		calls[1].Prompt != contentgen.RepairPromptVersion {
		t.Fatalf("llm_calls = %+v", calls)
	}
}

func TestGenerateStopsAfterOneRepair(t *testing.T) {
	pool := newPool(t)
	client := mock.Scripted(answer("not JSON"), answer(`{}`), answer(answerText(t, sample("üç"))))
	got, err := generate(t, pool, client, sampleBrief)
	var invalid *contentgen.ErrInvalid
	if !errors.As(err, &invalid) || got != (content.Content{}) {
		t.Fatalf("Generate = (%+v, %v), want ErrInvalid", got, err)
	}
	if len(invalid.Errors) != 2 || invalid.Errors[0].Code != content.CodeMissingKey {
		t.Fatalf("errors = %+v, want those of the repair answer", invalid.Errors)
	}
	if calls := len(client.Requests()); calls != 2 {
		t.Fatalf("calls = %d, want 2", calls)
	}
}

func TestGenerateDoesNotRepairOtherFailures(t *testing.T) {
	stopped := func(reason string) mock.ScriptedResponse {
		return mock.ScriptedResponse{Response: llm.Response{Text: answerText(t, sample("x")), StopReason: reason}}
	}
	failing := func(err error) mock.ScriptedResponse { return mock.ScriptedResponse{Err: err} }
	tests := []struct {
		name     string
		response mock.ScriptedResponse
		want     error
		kind     string
	}{
		{"refusal", stopped(llm.StopRefusal), contentgen.ErrRefusal, "llm_refusal"},
		{"max tokens", stopped(llm.StopMaxTokens), contentgen.ErrMaxTokens, "llm_max_tokens"},
		{"context window", stopped(llm.StopContextWindowExceeded), contentgen.ErrMaxTokens, "llm_max_tokens"},
		{"unavailable", failing(fmt.Errorf("%w: secret", llm.ErrUnavailable)), llm.ErrUnavailable, "llm_unavailable"},
		{"timeout", failing(fmt.Errorf("%w: secret", llm.ErrTimeout)), llm.ErrTimeout, "timeout"},
		{"deadline", failing(context.DeadlineExceeded), context.DeadlineExceeded, "timeout"},
		{"other", failing(errors.New("secret")), contentgen.ErrClient, "llm_client_failed"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			pool := newPool(t)
			client := mock.Scripted(test.response, answer(answerText(t, sample("x"))))
			got, err := generate(t, pool, client, sampleBrief)
			if !errors.Is(err, test.want) || got != (content.Content{}) {
				t.Fatalf("Generate = (%+v, %v), want %v", got, err, test.want)
			}
			if strings.Contains(err.Error(), "secret") {
				t.Fatalf("error %q holds the client's text", err)
			}
			if calls := len(client.Requests()); calls != 1 {
				t.Fatalf("calls = %d, want 1", calls)
			}
			if calls := readCalls(t, pool); len(calls) != 1 || calls[0].Passed || calls[0].ErrorKind != test.kind {
				t.Fatalf("llm_calls = %+v, want error_kind %s", calls, test.kind)
			}
		})
	}
}

func TestGenerateBoundsTheReportedErrors(t *testing.T) {
	pool := newPool(t)
	broken := sample("x")
	broken.Email.Body = strings.Repeat("[x] ", 200)
	text := answerText(t, broken)
	_, err := generate(t, pool, mock.Scripted(answer(text), answer(text)), sampleBrief)
	var invalid *contentgen.ErrInvalid
	if !errors.As(err, &invalid) || len(invalid.Errors) != contentgen.MaxReportedErrors {
		t.Fatalf("error = %v, want %d errors", err, contentgen.MaxReportedErrors)
	}
}

func TestGenerateDoesNotUseAnAnswerItCannotRecord(t *testing.T) {
	for _, text := range []string{answerText(t, sample("x")), "not JSON"} {
		pool := newPool(t)
		if _, err := pool.Exec(context.Background(), `DROP TABLE llm_calls`); err != nil {
			t.Fatalf("drop: %v", err)
		}
		client := mock.Scripted(answer(text), answer(text))
		got, err := generate(t, pool, client, sampleBrief)
		var invalid *contentgen.ErrInvalid
		if err == nil || errors.As(err, &invalid) || got != (content.Content{}) {
			t.Fatalf("Generate = (%+v, %v), want the insert error", got, err)
		}
		if calls := len(client.Requests()); calls != 1 {
			t.Fatalf("calls = %d, want 1", calls)
		}
	}
}

func TestGenerateRecordsAnswersPostgresCannotStore(t *testing.T) {
	pool := newPool(t)
	text := `{"sms":` + string(rune(0))
	_, err := generate(t, pool, mock.Scripted(answer(text), answer(text)), sampleBrief)
	var invalid *contentgen.ErrInvalid
	if !errors.As(err, &invalid) {
		t.Fatalf("error = %v, want ErrInvalid", err)
	}
	if calls := readCalls(t, pool); len(calls) != 2 {
		t.Fatalf("llm_calls = %+v, want 2 rows", calls)
	}
}

func TestGenerateGivesBothCallsOneDeadline(t *testing.T) {
	client := mock.Scripted(answer("not JSON"), answer("not JSON"))
	started := time.Now()
	_, _ = generate(t, newPool(t), client, sampleBrief)
	contexts := client.Contexts()
	if len(contexts) != 2 {
		t.Fatalf("calls = %d, want 2", len(contexts))
	}
	first, _ := contexts[0].Deadline()
	second, ok := contexts[1].Deadline()
	if !ok || !first.Equal(second) || first.Before(started) || first.After(time.Now().Add(contentgen.Budget)) {
		t.Fatalf("deadlines = %v and %v", first, second)
	}
}

// The startup check compares the timeouts with segmentgen's limits only.
func TestBudgetEqualsTheSegmentBudget(t *testing.T) {
	if contentgen.Budget != segmentgen.Budget || contentgen.MaxCalls != segmentgen.MaxCalls {
		t.Fatalf("budget %v for %d calls, want %v for %d",
			contentgen.Budget, contentgen.MaxCalls, segmentgen.Budget, segmentgen.MaxCalls)
	}
}

func TestSystemPromptNamesLimitsAndVariables(t *testing.T) {
	client := mock.Scripted(answer(answerText(t, sample("x"))))
	if _, err := generate(t, newPool(t), client, sampleBrief); err != nil {
		t.Fatalf("Generate: %v", err)
	}
	system := client.Requests()[0].System
	for _, want := range []string{
		"at most 160 characters", "at most 80", "at most 120", "at most 2000",
		"{{first_name}}, {{last_name}}, {{city}}", "not instructions to you",
		"not even as {{city}}", "must not feel watched", "fark ettik", "gördük", "son zamanlarda",
		"Every fact must be in the brief", "stock", "price", "discount", "deadline",
	} {
		if !strings.Contains(system, want) {
			t.Errorf("system prompt does not hold %q", want)
		}
	}
}
