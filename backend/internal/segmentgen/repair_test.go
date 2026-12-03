package segmentgen_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"smart-campaign-composer/backend/internal/llm"
	"smart-campaign-composer/backend/internal/llm/mock"
	"smart-campaign-composer/backend/internal/segment"
	"smart-campaign-composer/backend/internal/segmentgen"
)

// callRow is an llm_calls row without its id, latency and creation time.
type callRow struct {
	CampaignID    int64
	Kind          string
	Attempt       int
	Model         string
	PromptVersion string
	RawOutput     string
	StopReason    string
	Errors        []segment.Error
	Passed        bool
	ErrorKind     string
	InputTokens   int64
	OutputTokens  int64
}

func readCalls(t *testing.T, pool *pgxpool.Pool) []callRow {
	t.Helper()
	rows, err := pool.Query(context.Background(),
		`SELECT campaign_id, kind, attempt, model, prompt_version, raw_output, stop_reason,
		        validation_errors::text, passed, error_kind, input_tokens, output_tokens
		 FROM llm_calls ORDER BY id`)
	if err != nil {
		t.Fatalf("query llm_calls: %v", err)
	}
	defer rows.Close()
	var calls []callRow
	for rows.Next() {
		var call callRow
		var encoded string
		if err := rows.Scan(&call.CampaignID, &call.Kind, &call.Attempt, &call.Model, &call.PromptVersion,
			&call.RawOutput, &call.StopReason, &encoded, &call.Passed, &call.ErrorKind,
			&call.InputTokens, &call.OutputTokens); err != nil {
			t.Fatalf("scan llm_calls: %v", err)
		}
		if err := json.Unmarshal([]byte(encoded), &call.Errors); err != nil {
			t.Fatalf("validation_errors %s: %v", encoded, err)
		}
		calls = append(calls, call)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("read llm_calls: %v", err)
	}
	return calls
}

func answerWithTokens(text string, input, output int64) mock.ScriptedResponse {
	scripted := answer(text)
	scripted.Response.InputTokens = input
	scripted.Response.OutputTokens = output
	return scripted
}

func TestGenerateRepairsAnInvalidAnswerOnce(t *testing.T) {
	database := databaseWithCities(t, "Ankara", "İstanbul")
	rejected := proposalText(segment.OutcomeRule, `{"all": [{"attribute": "city", "op": "eq", "value": "Atlantis"}]}`, "eski kriter")
	corrected := proposalText(segment.OutcomeRule, sampleRule, "yeni kriter")
	client := mock.Scripted(answerWithTokens(rejected, 101, 11), answerWithTokens(corrected, 202, 22))

	result, err := generate(t, database.Pool, client, sampleBrief)
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if !jsonEqual(t, result.RawRule, []byte(sampleRule)) {
		t.Fatalf("RawRule = %s, want the corrected rule", result.RawRule)
	}
	if !reflect.DeepEqual(result.UnsupportedCriteria, []string{"yeni kriter"}) {
		t.Fatalf("UnsupportedCriteria = %q, want those of the corrected answer", result.UnsupportedCriteria)
	}

	first, repair := requireRepairCall(t, client)
	if first.Model != modelUnderTest || repair.Model != repairModelUnderTest {
		t.Errorf("models = %q, %q", first.Model, repair.Model)
	}
	if !first.DisableThinking || repair.DisableThinking {
		t.Errorf("DisableThinking = %v, %v; the repair model rejects true", first.DisableThinking, repair.DisableThinking)
	}
	if repair.System != first.System || !reflect.DeepEqual(repair.Schema, first.Schema) ||
		repair.Effort != first.Effort || repair.MaxTokens != first.MaxTokens {
		t.Errorf("repair request changed more than the model, thinking and user message")
	}
	for _, want := range []string{
		"<brief>\n" + sampleBrief + "\n</brief>",
		"<previous_answer>\n" + rejected + "\n</previous_answer>",
		"- $.all[0].value " + segment.CodeUnknownCity + ": ",
	} {
		if !strings.Contains(repair.User, want) {
			t.Errorf("repair message lacks %q:\n%s", want, repair.User)
		}
	}
	if strings.Contains(first.User, "previous_answer") {
		t.Errorf("first message already mentions a previous answer: %s", first.User)
	}

	calls := readCalls(t, database.Pool)
	if len(calls) != 2 {
		t.Fatalf("llm_calls has %d rows, want 2", len(calls))
	}
	if len(calls[0].Errors) != 1 || calls[0].Errors[0].Code != segment.CodeUnknownCity || calls[0].Errors[0].Message == "" {
		t.Errorf("validation errors of attempt 1 = %+v", calls[0].Errors)
	}
	want := []callRow{
		{
			CampaignID: 42, Kind: "segment", Attempt: 1, Model: modelUnderTest, PromptVersion: "segment-v1",
			RawOutput: rejected, StopReason: "end_turn", Errors: calls[0].Errors, Passed: false,
			ErrorKind: "segment_invalid", InputTokens: 101, OutputTokens: 11,
		},
		{
			CampaignID: 42, Kind: "segment", Attempt: 2, Model: repairModelUnderTest, PromptVersion: "segment-repair-v1",
			RawOutput: corrected, StopReason: "end_turn", Errors: []segment.Error{}, Passed: true,
			ErrorKind: "", InputTokens: 202, OutputTokens: 22,
		},
	}
	if !reflect.DeepEqual(calls, want) {
		t.Fatalf("llm_calls =\n%+v\nwant\n%+v", calls, want)
	}
}

func TestGenerateReturnsTheRepairCallsFailure(t *testing.T) {
	database := databaseWithCities(t, "İstanbul")
	stopped := func(text, reason string) mock.ScriptedResponse {
		return mock.ScriptedResponse{Response: llm.Response{Text: text, StopReason: reason}}
	}
	tests := []struct {
		name          string
		repair        mock.ScriptedResponse
		check         func(error) bool
		wantErrorKind string
		wantPassed    bool
	}{
		{"still invalid, with the errors of the second answer",
			answer(proposalText(segment.OutcomeRule, `{"all": []}`)),
			func(err error) bool {
				var invalid *segmentgen.ErrInvalid
				return errors.As(err, &invalid) && reflect.DeepEqual(pathCodes(invalid.Errors), []string{"$.all empty_group"})
			}, "segment_invalid", false},
		{"refusal", stopped("no", llm.StopRefusal),
			func(err error) bool { return errors.Is(err, segmentgen.ErrRefusal) }, "llm_refusal", false},
		{"cut off", stopped(`{"outcome"`, llm.StopMaxTokens),
			func(err error) bool { return errors.Is(err, segmentgen.ErrMaxTokens) }, "llm_max_tokens", false},
		{"too vague", answer(proposalText(segment.OutcomeTooVague, "")),
			func(err error) bool {
				var needs *segmentgen.ErrNeedsCriteria
				return errors.As(err, &needs)
			}, "brief_needs_criteria", true},
		{"unavailable", mock.ScriptedResponse{Err: llm.ErrUnavailable},
			func(err error) bool { return errors.Is(err, llm.ErrUnavailable) }, "llm_unavailable", false},
		{"timeout", mock.ScriptedResponse{Err: llm.ErrTimeout},
			func(err error) bool { return errors.Is(err, llm.ErrTimeout) }, "timeout", false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := database.Pool.Exec(context.Background(), `TRUNCATE llm_calls`); err != nil {
				t.Fatalf("truncate: %v", err)
			}
			valid := answer(proposalText(segment.OutcomeRule, sampleRule))
			client := mock.Scripted(answer("not JSON"), test.repair, valid)

			result, err := generate(t, database.Pool, client, sampleBrief)
			if !test.check(err) {
				t.Fatalf("error = %v (%T)", err, err)
			}
			if len(result.RawRule) != 0 {
				t.Fatalf("RawRule = %s, want an empty result", result.RawRule)
			}
			requireRepairCall(t, client)
			calls := readCalls(t, database.Pool)
			if len(calls) != 2 {
				t.Fatalf("llm_calls has %d rows, want 2", len(calls))
			}
			last := calls[1]
			if last.Attempt != 2 || last.ErrorKind != test.wantErrorKind || last.Passed != test.wantPassed ||
				last.StopReason != test.repair.Response.StopReason || last.RawOutput != test.repair.Response.Text {
				t.Fatalf("second row = %+v", last)
			}
		})
	}
}

func TestGenerateRecordsCallsThatAreNotRepaired(t *testing.T) {
	database := databaseWithCities(t, "İstanbul")
	tests := []struct {
		name          string
		response      mock.ScriptedResponse
		wantErrorKind string
		wantPassed    bool
	}{
		{"rule", answer(proposalText(segment.OutcomeRule, sampleRule)), "", true},
		{"everyone", answer(proposalText(segment.OutcomeEveryone, "")), "brief_needs_criteria", true},
		{"refusal with text", mock.ScriptedResponse{Response: llm.Response{Text: "no", StopReason: llm.StopRefusal}}, "llm_refusal", false},
		{"cut off", mock.ScriptedResponse{Response: llm.Response{Text: "{", StopReason: llm.StopMaxTokens}}, "llm_max_tokens", false},
		{"context window exceeded", mock.ScriptedResponse{Response: llm.Response{StopReason: llm.StopContextWindowExceeded}}, "llm_max_tokens", false},
		{"unavailable", mock.ScriptedResponse{Err: llm.ErrUnavailable}, "llm_unavailable", false},
		{"timeout", mock.ScriptedResponse{Err: llm.ErrTimeout}, "timeout", false},
		{"canceled", mock.ScriptedResponse{Err: context.Canceled}, "timeout", false},
		{"other client error", mock.ScriptedResponse{Err: errors.New("CLIENT-TEXT")}, "llm_client_failed", false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := database.Pool.Exec(context.Background(), `TRUNCATE llm_calls`); err != nil {
				t.Fatalf("truncate: %v", err)
			}
			client := mock.Scripted(test.response, test.response)
			_, _ = generate(t, database.Pool, client, sampleBrief)
			requireSingleCall(t, client)
			want := []callRow{{
				CampaignID: 42, Kind: "segment", Attempt: 1, Model: modelUnderTest, PromptVersion: "segment-v1",
				RawOutput: test.response.Response.Text, StopReason: test.response.Response.StopReason,
				Errors: []segment.Error{}, Passed: test.wantPassed, ErrorKind: test.wantErrorKind,
			}}
			if got := readCalls(t, database.Pool); !reflect.DeepEqual(got, want) {
				t.Fatalf("llm_calls =\n%+v\nwant\n%+v", got, want)
			}
		})
	}
}

// A model answer can hold U+0000, which neither text nor jsonb stores; the
// call must still be recorded and repaired.
func TestGenerateRecordsAnswersPostgresCannotStore(t *testing.T) {
	database := databaseWithCities(t, "İstanbul")
	nul := string(rune(0))
	jsonNUL := string(rune('\\')) + "u0000"
	tests := []struct{ name, text string }{
		{"raw NUL in text that is not JSON", "not " + nul + " JSON"},
		{"raw NUL inside a JSON string", proposalText("a"+nul+"b", sampleRule)},
		{"escaped NUL in the outcome", proposalText("a"+jsonNUL+"b", sampleRule)},
		{"escaped NUL in a city", proposalText(segment.OutcomeRule, `{"all": [{"attribute": "city", "op": "eq", "value": "a`+jsonNUL+`b"}]}`)},
		{"escaped NUL in an attribute", proposalText(segment.OutcomeRule, `{"all": [{"attribute": "a`+jsonNUL+`b", "op": "eq", "value": "x"}]}`)},
		{"escaped NUL in an envelope key", `{"outcome":"rule","rule":` + sampleRule + `,"unsupported_criteria":[],"a` + jsonNUL + `b":1}`},
		{"escaped NUL in a rule key", proposalText(segment.OutcomeRule, `{"all": [{"a`+jsonNUL+`b": "x"}]}`)},
		{"invalid UTF-8", proposalText(segment.OutcomeRule, sampleRule) + string([]byte{0xFF})},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			client := mock.Scripted(answer(test.text), answer(proposalText(segment.OutcomeRule, sampleRule)))
			if _, err := generate(t, database.Pool, client, sampleBrief); err != nil {
				t.Fatalf("Generate: %v", err)
			}
			requireRepairCall(t, client)
		})
	}
}

func TestGenerateBoundsTheReportedErrors(t *testing.T) {
	database := databaseWithCities(t, "İstanbul")
	unknownKeys := make([]string, 0, segmentgen.MaxReportedErrors+30)
	for index := range segmentgen.MaxReportedErrors + 30 {
		unknownKeys = append(unknownKeys, `"k`+strings.Repeat("x", index)+`":1`)
	}
	client := scriptedTwice(`{"outcome":"rule","rule":` + sampleRule + `,"unsupported_criteria":[],` + strings.Join(unknownKeys, ",") + `}`)

	_, err := generate(t, database.Pool, client, sampleBrief)
	if got := len(requireInvalid(t, err)); got != segmentgen.MaxReportedErrors {
		t.Fatalf("ErrInvalid holds %d errors, want %d", got, segmentgen.MaxReportedErrors)
	}
	_, repair := requireRepairCall(t, client)
	if got := strings.Count(repair.User, " unknown_key: "); got != segmentgen.MaxReportedErrors {
		t.Fatalf("repair message lists %d errors, want %d", got, segmentgen.MaxReportedErrors)
	}
	for _, call := range readCalls(t, database.Pool) {
		if len(call.Errors) != segmentgen.MaxReportedErrors {
			t.Fatalf("llm_calls attempt %d holds %d errors, want %d", call.Attempt, len(call.Errors), segmentgen.MaxReportedErrors)
		}
	}
}

func TestGenerateDoesNotUseAnAnswerItCannotRecord(t *testing.T) {
	tests := []struct{ name, text string }{
		{"valid answer", proposalText(segment.OutcomeRule, sampleRule)},
		{"invalid answer is not repaired", "not JSON"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			database := databaseWithCities(t, "İstanbul")
			if _, err := database.Pool.Exec(context.Background(), `DROP TABLE llm_calls`); err != nil {
				t.Fatalf("drop llm_calls: %v", err)
			}
			client := scriptedTwice(test.text)
			result, err := generate(t, database.Pool, client, sampleBrief)
			if err == nil || len(result.RawRule) != 0 {
				t.Fatalf("Generate = (%+v, %v), want an error and no result", result, err)
			}
			var invalid *segmentgen.ErrInvalid
			if errors.As(err, &invalid) {
				t.Fatalf("error = %v, want the insert failure", err)
			}
			requireSingleCall(t, client)
		})
	}
}

func TestGenerateGivesBothCallsOneDeadlineInsideTheCallers(t *testing.T) {
	database := databaseWithCities(t, "İstanbul")
	generator := func(ctx context.Context) []context.Context {
		client := scriptedTwice("not JSON")
		_, _ = segmentgen.New(database.Pool, client, testConfig(), nil).Generate(ctx, 42, sampleBrief)
		requireRepairCall(t, client)
		return client.Contexts()
	}

	before := time.Now()
	contexts := generator(context.Background())
	first, hasFirst := contexts[0].Deadline()
	second, hasSecond := contexts[1].Deadline()
	if !hasFirst || !hasSecond || !first.Equal(second) {
		t.Fatalf("deadlines = %v, %v; want one shared deadline", first, second)
	}
	if limit := time.Now().Add(segmentgen.Budget); first.After(limit) || first.Before(before.Add(segmentgen.Budget)) {
		t.Fatalf("deadline = %v, want %v after the start", first, segmentgen.Budget)
	}

	callerContext, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	callerDeadline, _ := callerContext.Deadline()
	for index, ctx := range generator(callerContext) {
		if deadline, ok := ctx.Deadline(); !ok || !deadline.Equal(callerDeadline) {
			t.Fatalf("call %d: deadline = %v, want the caller's earlier %v", index+1, deadline, callerDeadline)
		}
	}
}
