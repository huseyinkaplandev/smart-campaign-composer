package mock_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"smart-campaign-composer/backend/internal/content"
	"smart-campaign-composer/backend/internal/llm"
	"smart-campaign-composer/backend/internal/llm/mock"
	"smart-campaign-composer/backend/internal/segment"
)

const modelUnderTest = "model-under-test"

func TestContentScenariosProduceTheirKindOfAnswer(t *testing.T) {
	const brief = "İstanbul'da son 30 günde sepete ürün ekleyip alışveriş yapmayan kullanıcılara kampanya gönder."
	tests := []struct {
		scenario   mock.Scenario
		stopReason string
		want       []string
	}{
		{mock.ScenarioValid, llm.StopEndTurn, nil},
		{mock.ScenarioMalformed, llm.StopEndTurn, []string{"$ invalid_json"}},
		{mock.ScenarioContentTooLong, llm.StopEndTurn, []string{"$.sms.body too_long"}},
		{mock.ScenarioEmptyField, llm.StopEndTurn, []string{"$.email.subject empty"}},
		{mock.ScenarioUnknownVariable, llm.StopEndTurn, []string{"$.sms.body unknown_variable"}},
		{mock.ScenarioUnfilledPlaceholder, llm.StopEndTurn, []string{"$.email.body unfilled_placeholder"}},
		{mock.ScenarioInventedLink, llm.StopEndTurn, []string{"$.email.body unknown_link"}},
		{mock.ScenarioRefusal, llm.StopRefusal, nil},
		{mock.ScenarioMaxTokens, llm.StopMaxTokens, nil},
		{mock.ScenarioUnknownCity, llm.StopEndTurn, nil},
		{mock.ScenarioTooVague, llm.StopEndTurn, nil},
	}
	for _, test := range tests {
		t.Run(string(test.scenario), func(t *testing.T) {
			response, err := mock.New(test.scenario).Complete(context.Background(),
				llm.Request{Purpose: llm.PurposeContent, Model: modelUnderTest})
			if err != nil {
				t.Fatalf("Complete: %v", err)
			}
			if response.StopReason != test.stopReason || response.Model != modelUnderTest {
				t.Fatalf("response = %+v", response)
			}
			if test.stopReason != llm.StopEndTurn {
				return
			}
			var got []string
			_, errs := content.Parse(response.Text, brief)
			for _, reported := range errs {
				got = append(got, reported.Path+" "+reported.Code)
			}
			if !slices.Equal(got, test.want) {
				t.Fatalf("errors = %q, want %q", got, test.want)
			}
		})
	}
}

func TestContentScenariosPlayValidForSegments(t *testing.T) {
	valid := complete(t, mock.ScenarioValid)
	for _, scenario := range []mock.Scenario{
		mock.ScenarioContentTooLong, mock.ScenarioEmptyField, mock.ScenarioUnknownVariable,
		mock.ScenarioUnfilledPlaceholder, mock.ScenarioInventedLink,
	} {
		if got := complete(t, scenario); got != valid {
			t.Errorf("%s: response = %+v, want the valid one", scenario, got)
		}
	}
}

const sampleBriefRule = `{"all": [
  {"attribute": "city", "op": "eq", "value": "İstanbul"},
  {"event": "add_to_cart", "op": "occurred_without_later", "later_event": "purchase", "within_days": 30}
]}`

type contextKey string

type proposal struct {
	Outcome             string
	Rule                json.RawMessage
	UnsupportedCriteria json.RawMessage
}

func decodeProposal(t *testing.T, text string) proposal {
	t.Helper()
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(text), &fields); err != nil {
		t.Fatalf("text is not a JSON object: %v; text %q", err, text)
	}
	keys := slices.Sorted(maps.Keys(fields))
	if !slices.Equal(keys, []string{"outcome", "rule", "unsupported_criteria"}) {
		t.Fatalf("envelope keys = %v, want outcome, rule, unsupported_criteria", keys)
	}
	var outcome string
	if err := json.Unmarshal(fields["outcome"], &outcome); err != nil {
		t.Fatalf("outcome %s is not a string: %v", fields["outcome"], err)
	}
	return proposal{Outcome: outcome, Rule: fields["rule"], UnsupportedCriteria: fields["unsupported_criteria"]}
}

func complete(t *testing.T, scenario mock.Scenario) llm.Response {
	t.Helper()
	response, err := mock.New(scenario).Complete(context.Background(), llm.Request{Model: modelUnderTest})
	if err != nil {
		t.Fatalf("Complete(%s): %v", scenario, err)
	}
	if response.Model != modelUnderTest {
		t.Fatalf("response model = %q, want the request's model %q", response.Model, modelUnderTest)
	}
	return response
}

func hasCode(errs []segment.Error, code string) bool {
	return slices.ContainsFunc(errs, func(candidate segment.Error) bool { return candidate.Code == code })
}

// canonicalRule is the group key plus its children, each re-encoded with sorted
// keys and the children sorted, so key and child order do not matter.
func canonicalRule(t *testing.T, raw []byte) string {
	t.Helper()
	var root map[string][]any
	if err := json.Unmarshal(raw, &root); err != nil {
		t.Fatalf("rule %s is not a group of conditions: %v", raw, err)
	}
	var parts []string
	for _, key := range slices.Sorted(maps.Keys(root)) {
		children := make([]string, 0, len(root[key]))
		for _, child := range root[key] {
			encoded, err := json.Marshal(child)
			if err != nil {
				t.Fatalf("encode child: %v", err)
			}
			children = append(children, string(encoded))
		}
		slices.Sort(children)
		parts = append(parts, key+"="+strings.Join(children, "|"))
	}
	return strings.Join(parts, ";")
}

func criteriaOf(t *testing.T, raw json.RawMessage) []string {
	t.Helper()
	var criteria []string
	if err := json.Unmarshal(raw, &criteria); err != nil {
		t.Fatalf("unsupported_criteria %s is not an array of strings: %v", raw, err)
	}
	return criteria
}

func TestParseScenarioReturnsEachScenarioByExactName(t *testing.T) {
	tests := map[string]mock.Scenario{
		"valid":          mock.ScenarioValid,
		"malformed":      mock.ScenarioMalformed,
		"unknown_field":  mock.ScenarioUnknownField,
		"unknown_city":   mock.ScenarioUnknownCity,
		"limit_overflow": mock.ScenarioLimitOverflow,
		"refusal":        mock.ScenarioRefusal,
		"max_tokens":     mock.ScenarioMaxTokens,
		"too_vague":      mock.ScenarioTooVague,

		"content_too_long":     mock.ScenarioContentTooLong,
		"empty_field":          mock.ScenarioEmptyField,
		"unknown_variable":     mock.ScenarioUnknownVariable,
		"unfilled_placeholder": mock.ScenarioUnfilledPlaceholder,
		"invented_link":        mock.ScenarioInventedLink,
	}
	for name, want := range tests {
		t.Run(name, func(t *testing.T) {
			got, err := mock.ParseScenario(name)
			if err != nil {
				t.Fatalf("ParseScenario(%q): %v", name, err)
			}
			if got != want {
				t.Fatalf("ParseScenario(%q) = %q, want %q", name, got, want)
			}
		})
	}
}

func TestParseScenarioRejectsUnknownNames(t *testing.T) {
	for _, name := range []string{"", "nope", "VALID", " valid", "valid "} {
		t.Run(fmt.Sprintf("%q", name), func(t *testing.T) {
			if _, err := mock.ParseScenario(name); !errors.Is(err, mock.ErrUnknownScenario) {
				t.Fatalf("ParseScenario(%q) error = %v, want ErrUnknownScenario", name, err)
			}
		})
	}
}

func TestValidScenarioProposesTheSampleBriefRule(t *testing.T) {
	response := complete(t, mock.ScenarioValid)
	if response.StopReason != llm.StopEndTurn {
		t.Fatalf("stop reason = %q, want %q", response.StopReason, llm.StopEndTurn)
	}
	got := decodeProposal(t, response.Text)
	if got.Outcome != segment.OutcomeRule {
		t.Fatalf("outcome = %q, want %q", got.Outcome, segment.OutcomeRule)
	}
	if _, errs := segment.Parse(got.Rule); len(errs) != 0 {
		t.Fatalf("Parse rejects the mock rule: %+v", errs)
	}
	if gotRule, wantRule := canonicalRule(t, got.Rule), canonicalRule(t, []byte(sampleBriefRule)); gotRule != wantRule {
		t.Fatalf("rule = %s, want the sample brief rule %s", gotRule, wantRule)
	}
	criteria := criteriaOf(t, got.UnsupportedCriteria)
	if criteria == nil || len(criteria) != 0 {
		t.Fatalf("unsupported_criteria = %s, want an empty array, not null", got.UnsupportedCriteria)
	}
}

func TestFailureScenariosProduceTheirKindOfAnswer(t *testing.T) {
	tests := []struct {
		name     string
		scenario mock.Scenario
		check    func(t *testing.T, response llm.Response)
	}{
		{
			name:     "malformed",
			scenario: mock.ScenarioMalformed,
			check: func(t *testing.T, response llm.Response) {
				if response.StopReason != llm.StopEndTurn {
					t.Fatalf("stop reason = %q, want %q", response.StopReason, llm.StopEndTurn)
				}
				if json.Valid([]byte(response.Text)) {
					t.Fatalf("text %q is valid JSON, want invalid JSON", response.Text)
				}
			},
		},
		{
			name:     "unknown_field",
			scenario: mock.ScenarioUnknownField,
			check: func(t *testing.T, response llm.Response) {
				got := decodeProposal(t, response.Text)
				if got.Outcome != segment.OutcomeRule {
					t.Fatalf("outcome = %q, want %q", got.Outcome, segment.OutcomeRule)
				}
				if _, errs := segment.Parse(got.Rule); !hasCode(errs, segment.CodeUnknownAttribute) {
					t.Fatalf("Parse errors = %+v, want %s", errs, segment.CodeUnknownAttribute)
				}
			},
		},
		{
			name:     "unknown_city",
			scenario: mock.ScenarioUnknownCity,
			check: func(t *testing.T, response llm.Response) {
				got := decodeProposal(t, response.Text)
				if got.Outcome != segment.OutcomeRule {
					t.Fatalf("outcome = %q, want %q", got.Outcome, segment.OutcomeRule)
				}
				rule, errs := segment.Parse(got.Rule)
				if len(errs) != 0 {
					t.Fatalf("Parse must accept the rule, got %+v", errs)
				}
				if unknown := rule.UnknownCities([]string{"İstanbul"}); len(unknown) < 1 {
					t.Fatal("UnknownCities([İstanbul]) reports nothing, want at least one unknown city")
				}
			},
		},
		{
			name:     "limit_overflow",
			scenario: mock.ScenarioLimitOverflow,
			check: func(t *testing.T, response llm.Response) {
				got := decodeProposal(t, response.Text)
				if got.Outcome != segment.OutcomeRule {
					t.Fatalf("outcome = %q, want %q", got.Outcome, segment.OutcomeRule)
				}
				if _, errs := segment.Parse(got.Rule); !hasCode(errs, segment.CodeOutOfRange) {
					t.Fatalf("Parse errors = %+v, want %s", errs, segment.CodeOutOfRange)
				}
			},
		},
		{
			name:     "refusal",
			scenario: mock.ScenarioRefusal,
			check: func(t *testing.T, response llm.Response) {
				if response.StopReason != llm.StopRefusal {
					t.Fatalf("stop reason = %q, want %q", response.StopReason, llm.StopRefusal)
				}
			},
		},
		{
			name:     "max_tokens",
			scenario: mock.ScenarioMaxTokens,
			check: func(t *testing.T, response llm.Response) {
				if response.StopReason != llm.StopMaxTokens {
					t.Fatalf("stop reason = %q, want %q", response.StopReason, llm.StopMaxTokens)
				}
			},
		},
		{
			name:     "too_vague",
			scenario: mock.ScenarioTooVague,
			check: func(t *testing.T, response llm.Response) {
				if response.StopReason != llm.StopEndTurn {
					t.Fatalf("stop reason = %q, want %q", response.StopReason, llm.StopEndTurn)
				}
				got := decodeProposal(t, response.Text)
				if got.Outcome != segment.OutcomeTooVague {
					t.Fatalf("outcome = %q, want %q", got.Outcome, segment.OutcomeTooVague)
				}
				if strings.TrimSpace(string(got.Rule)) != "null" {
					t.Fatalf("rule = %s, want null", got.Rule)
				}
				if criteria := criteriaOf(t, got.UnsupportedCriteria); len(criteria) < 1 {
					t.Fatal("unsupported_criteria is empty, want at least one criterion")
				}
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			test.check(t, complete(t, test.scenario))
		})
	}
}

func TestWithScenarioOverridesTheDefaultForOneCall(t *testing.T) {
	client := mock.New(mock.ScenarioValid)
	overridden := mock.WithScenario(context.Background(), mock.ScenarioRefusal)

	response, err := client.Complete(overridden, llm.Request{Model: modelUnderTest})
	if err != nil {
		t.Fatalf("Complete with override: %v", err)
	}
	if response.StopReason != llm.StopRefusal {
		t.Fatalf("stop reason with override = %q, want %q", response.StopReason, llm.StopRefusal)
	}

	response, err = client.Complete(context.Background(), llm.Request{Model: modelUnderTest})
	if err != nil {
		t.Fatalf("Complete without override: %v", err)
	}
	if response.StopReason != llm.StopEndTurn || decodeProposal(t, response.Text).Outcome != segment.OutcomeRule {
		t.Fatalf("next call = %+v, want the default valid scenario", response)
	}

	refusing := mock.New(mock.ScenarioRefusal)
	response, err = refusing.Complete(mock.WithScenario(context.Background(), mock.ScenarioValid),
		llm.Request{Model: modelUnderTest})
	if err != nil {
		t.Fatalf("Complete with valid override: %v", err)
	}
	if response.StopReason != llm.StopEndTurn {
		t.Fatalf("stop reason = %q, want the override to replace a refusing default", response.StopReason)
	}
}

func TestScenarioFromContextReturnsTheOverride(t *testing.T) {
	got, ok := mock.ScenarioFromContext(mock.WithScenario(context.Background(), mock.ScenarioMaxTokens))
	if !ok || got != mock.ScenarioMaxTokens {
		t.Fatalf("ScenarioFromContext = (%q, %v), want (%q, true)", got, ok, mock.ScenarioMaxTokens)
	}

	if got, ok := mock.ScenarioFromContext(context.Background()); ok {
		t.Fatalf("ScenarioFromContext(plain) = (%q, true), want ok = false", got)
	}
}

func TestClientWithUnknownScenarioFails(t *testing.T) {
	for _, scenario := range []mock.Scenario{"bogus", "", "VALID"} {
		t.Run(fmt.Sprintf("%q", scenario), func(t *testing.T) {
			_, err := mock.New(scenario).Complete(context.Background(), llm.Request{Model: modelUnderTest})
			if !errors.Is(err, mock.ErrUnknownScenario) {
				t.Fatalf("error = %v, want ErrUnknownScenario", err)
			}
		})
	}
}

func TestCompleteReturnsContextCanceledForCanceledContext(t *testing.T) {
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	for _, scenario := range []mock.Scenario{mock.ScenarioValid, mock.ScenarioRefusal} {
		t.Run(string(scenario), func(t *testing.T) {
			_, err := mock.New(scenario).Complete(canceled, llm.Request{Model: modelUnderTest})
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("error = %v, want context.Canceled", err)
			}
		})
	}
}

func TestScriptedPlaysResponsesInOrderAndFailsWhenTheyRunOut(t *testing.T) {
	first := llm.Response{Text: "one", StopReason: llm.StopEndTurn, Model: "m1", InputTokens: 11, OutputTokens: 3}
	second := llm.Response{Text: "two", StopReason: llm.StopMaxTokens, Model: "m2", CacheReadInputTokens: 5}
	boom := errors.New("transport down")
	client := mock.Scripted(
		mock.ScriptedResponse{Response: first},
		mock.ScriptedResponse{Err: boom},
		mock.ScriptedResponse{Response: second},
	)
	ctx := context.Background()

	got, err := client.Complete(ctx, llm.Request{Model: "r1"})
	if err != nil || got != first {
		t.Fatalf("call 1 = (%+v, %v), want (%+v, nil)", got, err, first)
	}
	if _, err = client.Complete(ctx, llm.Request{Model: "r2"}); !errors.Is(err, boom) {
		t.Fatalf("call 2 error = %v, want the scripted error", err)
	}
	got, err = client.Complete(ctx, llm.Request{Model: "r3"})
	if err != nil || got != second {
		t.Fatalf("call 3 = (%+v, %v), want (%+v, nil)", got, err, second)
	}
	if _, err = client.Complete(ctx, llm.Request{Model: "r4"}); err == nil {
		t.Fatal("call 4 succeeded, want an error when the responses run out")
	}
}

func TestScriptedRecordsRequestsAndContextsInOrder(t *testing.T) {
	client := mock.Scripted(
		mock.ScriptedResponse{Response: llm.Response{Text: "a"}},
		mock.ScriptedResponse{Response: llm.Response{Text: "b"}},
		mock.ScriptedResponse{Response: llm.Response{Text: "c"}},
	)
	if len(client.Requests()) != 0 || len(client.Contexts()) != 0 {
		t.Fatal("a new client has recorded calls")
	}

	requests := []llm.Request{
		{Model: "m0", System: "s0", User: "u0", Schema: map[string]any{"type": "object"}, MaxTokens: 10, Effort: "low"},
		{Model: "m1", System: "s1", User: "u1", MaxTokens: 20, DisableThinking: true},
		{Model: "m2", System: "s2", User: "u2", MaxTokens: 30},
	}
	for index, request := range requests {
		ctx := context.WithValue(context.Background(), contextKey("call"), index)
		if _, err := client.Complete(ctx, request); err != nil {
			t.Fatalf("call %d: %v", index, err)
		}
	}

	recorded := client.Requests()
	if !reflect.DeepEqual(recorded, requests) {
		t.Fatalf("Requests() = %+v, want %+v", recorded, requests)
	}
	contexts := client.Contexts()
	if len(contexts) != len(requests) {
		t.Fatalf("Contexts() has %d entries, want %d", len(contexts), len(requests))
	}
	for index, ctx := range contexts {
		if got := ctx.Value(contextKey("call")); got != index {
			t.Fatalf("context %d carries call %v, want %d", index, got, index)
		}
	}
}

func TestScriptedRequestsReturnsACopy(t *testing.T) {
	client := mock.Scripted(mock.ScriptedResponse{Response: llm.Response{Text: "a"}})
	if _, err := client.Complete(context.Background(), llm.Request{Model: "original"}); err != nil {
		t.Fatalf("Complete: %v", err)
	}

	first := client.Requests()
	if len(first) != 1 {
		t.Fatalf("Requests() has %d entries, want 1", len(first))
	}
	first[0].Model = "changed"

	second := client.Requests()
	if len(second) != 1 || second[0].Model != "original" {
		t.Fatalf("Requests() after the caller changed its copy = %+v, want model original", second)
	}
}

func TestScriptedIsSafeForConcurrentUse(t *testing.T) {
	const calls = 20
	responses := make([]mock.ScriptedResponse, calls)
	for index := range responses {
		responses[index] = mock.ScriptedResponse{Response: llm.Response{Text: "ok"}}
	}
	client := mock.Scripted(responses...)

	var group sync.WaitGroup
	failures := make(chan error, calls)
	for index := range calls {
		group.Add(1)
		go func() {
			defer group.Done()
			_, err := client.Complete(context.Background(), llm.Request{Model: fmt.Sprintf("m%02d", index)})
			failures <- err
		}()
	}
	group.Wait()
	close(failures)
	for err := range failures {
		if err != nil {
			t.Errorf("concurrent call failed: %v", err)
		}
	}

	var models []string
	for _, request := range client.Requests() {
		models = append(models, request.Model)
	}
	slices.Sort(models)
	var want []string
	for index := range calls {
		want = append(want, fmt.Sprintf("m%02d", index))
	}
	if !slices.Equal(models, want) {
		t.Fatalf("recorded models = %v, want %v", models, want)
	}
	if got := len(client.Contexts()); got != calls {
		t.Fatalf("Contexts() has %d entries, want %d", got, calls)
	}
}
