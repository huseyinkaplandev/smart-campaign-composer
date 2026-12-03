package segmentgen_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"smart-campaign-composer/backend/internal/llm"
	"smart-campaign-composer/backend/internal/llm/mock"
	"smart-campaign-composer/backend/internal/seed/seedtest"
	"smart-campaign-composer/backend/internal/segment"
	"smart-campaign-composer/backend/internal/segmentgen"
)

func TestGenerateValidProposalCountsLikeTheReferenceQuery(t *testing.T) {
	database := seededDatabase(t)
	rule := `{"all": [{"op": "eq", "value": "İstanbul", "attribute": "city"},` +
		` {"within_days": 30, "later_event": "purchase", "op": "occurred_without_later", "event": "add_to_cart"}]}`
	criteria := []string{"kargosu ücretsiz olanlar", "doğum günü bu ay olanlar", "a"}
	client := mock.Scripted(answer(proposalText(segment.OutcomeRule, rule, criteria...)))

	result, err := generate(t, database.Pool, client, sampleBrief)
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	requireSingleCall(t, client)

	want := referenceCounts(t, database.Pool, seedtest.SampleBriefAudienceSQL)
	if want.Matched == 0 {
		t.Fatal("reference audience is empty; the comparison would prove nothing")
	}
	got, err := segment.Count(context.Background(), database.Pool, result.Rule)
	if err != nil {
		t.Fatalf("Count(result.Rule): %v", err)
	}
	if got != want {
		t.Fatalf("counts of result.Rule = %+v, want %+v from the reference query", got, want)
	}
	if !jsonEqual(t, result.RawRule, []byte(rule)) {
		t.Fatalf("RawRule = %s, want JSON equal to %s", result.RawRule, rule)
	}
	if !slices.Equal(result.UnsupportedCriteria, criteria) {
		t.Fatalf("UnsupportedCriteria = %q, want %q in the same order", result.UnsupportedCriteria, criteria)
	}
}

func TestGenerateKeepsEmptyCriteriaAsEmptySlice(t *testing.T) {
	database := databaseWithCities(t, "İstanbul")
	client := mock.Scripted(answer(proposalText(segment.OutcomeRule, sampleRule)))

	result, err := generate(t, database.Pool, client, sampleBrief)
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if result.UnsupportedCriteria == nil || len(result.UnsupportedCriteria) != 0 {
		t.Fatalf("UnsupportedCriteria = %#v, want a non-nil empty slice", result.UnsupportedCriteria)
	}
}

func TestGenerateSendsOneRequestBuiltFromTheConfig(t *testing.T) {
	database := databaseWithCities(t, "Ankara", "İstanbul")
	cities := loadCities(t, database.Pool)
	wantSchema, err := segment.OutputSchema(cities)
	if err != nil {
		t.Fatalf("OutputSchema: %v", err)
	}
	client := mock.Scripted(answer(proposalText(segment.OutcomeRule, sampleRule)))

	if _, err := generate(t, database.Pool, client, sampleBrief); err != nil {
		t.Fatalf("Generate: %v", err)
	}
	request := requireSingleCall(t, client)

	if request.Model != modelUnderTest {
		t.Errorf("Model = %q, want %q from the config", request.Model, modelUnderTest)
	}
	if request.MaxTokens != maxTokensUnderTest {
		t.Errorf("MaxTokens = %d, want %d from the config", request.MaxTokens, maxTokensUnderTest)
	}
	if request.Effort != "low" {
		t.Errorf("Effort = %q, want low", request.Effort)
	}
	if !request.DisableThinking {
		t.Error("DisableThinking = false, want true")
	}
	if !reflect.DeepEqual(request.Schema, wantSchema) {
		t.Errorf("Schema differs from segment.OutputSchema(cities)")
	}
}

var numberPattern = regexp.MustCompile(`[0-9]+`)

func TestGenerateBuildsSystemAndUserMessages(t *testing.T) {
	database := databaseWithCities(t, "Ankara", "İstanbul", "İzmir")
	cities := loadCities(t, database.Pool)
	brief := "Ankara'daki\nkullanıcılar için <b>kampanya</b> & \"indirim\" başlat"
	client := mock.Scripted(answer(proposalText(segment.OutcomeRule, sampleRule)))

	if _, err := generate(t, database.Pool, client, brief); err != nil {
		t.Fatalf("Generate: %v", err)
	}
	request := requireSingleCall(t, client)

	if strings.Count(request.User, "<brief>") != 1 || strings.Count(request.User, "</brief>") != 1 {
		t.Fatalf("User = %q, want exactly one <brief> and one </brief>", request.User)
	}
	start := strings.Index(request.User, "<brief>")
	end := strings.LastIndex(request.User, "</brief>")
	if start < 0 || end < start {
		t.Fatalf("User = %q, want <brief> before </brief>", request.User)
	}
	between := request.User[start+len("<brief>") : end]
	if strings.TrimSpace(between) != brief {
		t.Errorf("text between the brief tags = %q, want the brief %q verbatim", between, brief)
	}

	rules := segment.PromptRules(cities)
	if !strings.HasSuffix(request.System, rules) {
		t.Fatalf("System does not end with segment.PromptRules(cities)")
	}
	own := strings.TrimSuffix(request.System, rules)
	if strings.TrimSpace(own) == "" {
		t.Error("System holds no text before the rules, want the task text first")
	}
	if strings.Contains(request.System, brief) {
		t.Error("System holds the brief")
	}

	lowered := strings.ToLower(request.System)
	for _, word := range []string{"sms_opt_in", "email_opt_in", "opt-in", "phone", "email"} {
		if strings.Contains(lowered, word) {
			t.Errorf("System holds consent word %q", word)
		}
	}

	wantFirst, wantSecond := strconv.Itoa(segmentgen.MaxUnsupportedCriteria), strconv.Itoa(segmentgen.MaxCriterionRunes)
	var found bool
	for _, line := range strings.Split(request.System, "\n") {
		numbers := numberPattern.FindAllString(line, -1)
		if slices.Contains(numbers, wantFirst) && slices.Contains(numbers, wantSecond) {
			found = true
		}
	}
	if !found {
		t.Errorf("no System line holds both %s (criteria) and %s (runes per criterion)", wantFirst, wantSecond)
	}
}

func TestGenerateChecksStopReasonBeforeText(t *testing.T) {
	database := databaseWithCities(t, "İstanbul")
	tests := []struct {
		name   string
		reason string
		want   error
	}{
		{"refusal", llm.StopRefusal, segmentgen.ErrRefusal},
		{"max tokens", llm.StopMaxTokens, segmentgen.ErrMaxTokens},
		{"context window exceeded", llm.StopContextWindowExceeded, segmentgen.ErrMaxTokens},
	}
	texts := map[string]string{
		"valid proposal": proposalText(segment.OutcomeRule, sampleRule),
		"empty text":     "",
	}
	for _, test := range tests {
		for textName, text := range texts {
			t.Run(test.name+" with "+textName, func(t *testing.T) {
				client := mock.Scripted(
					mock.ScriptedResponse{Response: llm.Response{Text: text, StopReason: test.reason}},
					mock.ScriptedResponse{Response: llm.Response{Text: text, StopReason: test.reason}},
				)
				_, err := generate(t, database.Pool, client, sampleBrief)
				if !errors.Is(err, test.want) {
					t.Fatalf("error = %v, want %v", err, test.want)
				}
				requireSingleCall(t, client)
			})
		}
	}
}

func TestGenerateRejectsBrokenEnvelopes(t *testing.T) {
	database := databaseWithCities(t, "İstanbul")
	okEnvelope := proposalText(segment.OutcomeRule, sampleRule)
	longItem := strings.Repeat("x", segmentgen.MaxCriterionRunes+1)
	longMultiByteItem := strings.Repeat("ş", segmentgen.MaxCriterionRunes+1)
	tooMany := make([]string, segmentgen.MaxUnsupportedCriteria+1)
	for index := range tooMany {
		tooMany[index] = "criterion " + strconv.Itoa(index)
	}
	withCriteria := func(items ...string) string {
		return envelopeText(`"rule"`, sampleRule, criteriaText(items))
	}

	tests := []struct {
		name string
		text string
		want []string
	}{
		{"truncated JSON", `{"outcome":`, []string{"proposal invalid_json"}},
		{"not JSON", "Here is your rule: all users in Istanbul", []string{"proposal invalid_json"}},
		{"empty text", "", []string{"proposal invalid_json"}},
		{"trailing object", okEnvelope + " {}", []string{"proposal trailing_data"}},
		{"trailing array", okEnvelope + "\n[]", []string{"proposal trailing_data"}},
		{"array instead of object", `[]`, []string{"proposal invalid_type"}},
		{"string instead of object", `"rule"`, []string{"proposal invalid_type"}},
		{"number instead of object", `42`, []string{"proposal invalid_type"}},
		{"null instead of object", `null`, []string{"proposal invalid_type"}},
		{
			"unknown key",
			`{"outcome":"rule","rule":` + sampleRule + `,"unsupported_criteria":[],"sql":"DROP TABLE users"}`,
			[]string{"proposal.sql unknown_key"},
		},
		{
			"wrong-case outcome key does not count as outcome",
			`{"Outcome":"rule","rule":` + sampleRule + `,"unsupported_criteria":[]}`,
			[]string{"proposal.Outcome unknown_key", "proposal.outcome missing_key"},
		},
		{
			"duplicate outcome",
			`{"outcome":"rule","outcome":"rule","rule":` + sampleRule + `,"unsupported_criteria":[]}`,
			[]string{"proposal.outcome duplicate_key"},
		},
		{
			"duplicate unsupported_criteria",
			`{"outcome":"rule","rule":` + sampleRule + `,"unsupported_criteria":[],"unsupported_criteria":[]}`,
			[]string{"proposal.unsupported_criteria duplicate_key"},
		},
		{
			"missing outcome",
			`{"rule":` + sampleRule + `,"unsupported_criteria":[]}`,
			[]string{"proposal.outcome missing_key"},
		},
		{
			"missing rule",
			`{"outcome":"rule","unsupported_criteria":[]}`,
			[]string{"proposal.rule missing_key"},
		},
		{
			"missing unsupported_criteria",
			`{"outcome":"rule","rule":` + sampleRule + `}`,
			[]string{"proposal.unsupported_criteria missing_key"},
		},
		{"outcome is a number", envelopeText(`5`, sampleRule, `[]`), []string{"proposal.outcome invalid_type"}},
		{"outcome is null", envelopeText(`null`, sampleRule, `[]`), []string{"proposal.outcome invalid_type"}},
		{"outcome is an array", envelopeText(`["rule"]`, sampleRule, `[]`), []string{"proposal.outcome invalid_type"}},
		{"outcome unknown", envelopeText(`"everybody"`, `null`, `[]`), []string{"proposal.outcome invalid_value"}},
		{"outcome wrong case", envelopeText(`"RULE"`, sampleRule, `[]`), []string{"proposal.outcome invalid_value"}},
		{"outcome empty", envelopeText(`""`, sampleRule, `[]`), []string{"proposal.outcome invalid_value"}},
		{
			"criteria null",
			envelopeText(`"rule"`, sampleRule, `null`),
			[]string{"proposal.unsupported_criteria invalid_type"},
		},
		{
			"criteria is a string",
			envelopeText(`"rule"`, sampleRule, `"none"`),
			[]string{"proposal.unsupported_criteria invalid_type"},
		},
		{
			"criteria is an object",
			envelopeText(`"rule"`, sampleRule, `{}`),
			[]string{"proposal.unsupported_criteria invalid_type"},
		},
		{
			"criteria item is a number",
			envelopeText(`"rule"`, sampleRule, `["ok", 5]`),
			[]string{"proposal.unsupported_criteria[1] invalid_type"},
		},
		{
			"criteria item is null",
			envelopeText(`"rule"`, sampleRule, `["ok", null]`),
			[]string{"proposal.unsupported_criteria[1] invalid_type"},
		},
		{
			"criteria item is an array",
			envelopeText(`"rule"`, sampleRule, `["ok", ["x"]]`),
			[]string{"proposal.unsupported_criteria[1] invalid_type"},
		},
		{"criteria item empty", withCriteria("ok", ""), []string{"proposal.unsupported_criteria[1] invalid_value"}},
		{
			"criteria item blank",
			withCriteria("ok", " \t\n "),
			[]string{"proposal.unsupported_criteria[1] invalid_value"},
		},
		{
			"criteria item holds U+0000",
			withCriteria("ok", "bad"+string(rune(0x00))+"tail"),
			[]string{"proposal.unsupported_criteria[1] invalid_value"},
		},
		{
			"criteria item holds U+0001",
			withCriteria("ok", "bad"+string(rune(0x01))+"tail"),
			[]string{"proposal.unsupported_criteria[1] invalid_value"},
		},
		{
			"criteria item holds U+FFFD",
			withCriteria("ok", "bad"+string(rune(0xFFFD))+"tail"),
			[]string{"proposal.unsupported_criteria[1] invalid_value"},
		},
		{
			"criteria item holds raw invalid UTF-8 byte 0xFF",
			envelopeText(`"rule"`, sampleRule, `["ok","bad`+string([]byte{0xFF})+`tail"]`),
			[]string{"proposal.unsupported_criteria[1] invalid_value"},
		},
		{
			"one criterion over the maximum count",
			withCriteria(tooMany...),
			[]string{"proposal.unsupported_criteria too_many_values"},
		},
		{
			"criterion one rune over the limit",
			withCriteria("a", "b", longItem),
			[]string{"proposal.unsupported_criteria[2] out_of_range"},
		},
		{
			"multi-byte criterion one rune over the limit",
			withCriteria("a", "b", longMultiByteItem),
			[]string{"proposal.unsupported_criteria[2] out_of_range"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			client := scriptedTwice(test.text)
			result, err := generate(t, database.Pool, client, sampleBrief)
			got := pathCodes(requireInvalid(t, err))
			want := slices.Clone(test.want)
			slices.Sort(want)
			if !slices.Equal(got, want) {
				t.Fatalf("errors = %q, want %q", got, want)
			}
			if len(result.RawRule) != 0 {
				t.Fatalf("RawRule = %s, want an empty result on failure", result.RawRule)
			}
			requireRepairCall(t, client)
		})
	}
}

func TestGenerateRejectsFormatAndLineBreakCharactersInCriteria(t *testing.T) {
	database := databaseWithCities(t, "İstanbul")
	characters := []struct {
		name string
		char rune
	}{
		{"U+202E right-to-left override", 0x202E},
		{"U+200B zero width space", 0x200B},
		{"U+200D zero width joiner", 0x200D},
		{"U+FEFF byte order mark", 0xFEFF},
		{"U+E0041 tag latin capital letter a", 0xE0041},
		{"U+0085 next line", 0x0085},
	}
	fine := "kargosu ücretsiz olanlar"
	dirty := func(char rune) string {
		return "kargosu " + string(char) + "ücretsiz olanlar"
	}

	type brokenCase struct {
		name string
		text string
		want []string
	}
	var tests []brokenCase
	for _, character := range characters {
		tests = append(tests,
			brokenCase{
				character.name + " in the only item",
				proposalText(segment.OutcomeRule, sampleRule, dirty(character.char)),
				[]string{"proposal.unsupported_criteria[0] invalid_value"},
			},
			brokenCase{
				character.name + " in the second item",
				proposalText(segment.OutcomeRule, sampleRule, fine, dirty(character.char), fine),
				[]string{"proposal.unsupported_criteria[1] invalid_value"},
			},
		)
	}
	tests = append(tests,
		brokenCase{
			"U+202E in the third item of an everyone outcome",
			proposalText(segment.OutcomeEveryone, "", fine, fine, dirty(0x202E)),
			[]string{"proposal.unsupported_criteria[2] invalid_value"},
		},
		brokenCase{
			"U+202E in the second item of a too_vague outcome",
			proposalText(segment.OutcomeTooVague, "", fine, dirty(0x202E)),
			[]string{"proposal.unsupported_criteria[1] invalid_value"},
		},
	)

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			client := scriptedTwice(test.text)
			result, err := generate(t, database.Pool, client, sampleBrief)
			var needs *segmentgen.ErrNeedsCriteria
			if errors.As(err, &needs) {
				t.Fatalf("error is ErrNeedsCriteria, want the invalid proposal error: %v", err)
			}
			got := pathCodes(requireInvalid(t, err))
			if !slices.Equal(got, test.want) {
				t.Fatalf("errors = %q, want %q", got, test.want)
			}
			if len(result.RawRule) != 0 || len(result.UnsupportedCriteria) != 0 {
				t.Fatalf("result = %+v, want an empty result on failure", result)
			}
			requireRepairCall(t, client)
		})
	}
}

func TestGenerateShortensAndQuotesAnUnusualUnknownKey(t *testing.T) {
	database := databaseWithCities(t, "İstanbul")
	tests := []struct {
		name     string
		key      string
		wantPath string
	}{
		{
			"200-rune key is cut to 40 runes, gets an ellipsis and is quoted",
			strings.Repeat("k", 200),
			`proposal["` + strings.Repeat("k", 40) + `..."]`,
		},
		{
			"short key with a space, a double quote and a newline is quoted and kept whole",
			"a b\"c\nd",
			`proposal[` + strconv.Quote("a b\"c\nd") + `]`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			encodedKey, err := json.Marshal(test.key)
			if err != nil {
				t.Fatalf("json.Marshal(key): %v", err)
			}
			text := `{"outcome":"rule","rule":` + sampleRule + `,"unsupported_criteria":[],` +
				string(encodedKey) + `:1}`

			client := scriptedTwice(text)
			_, err = generate(t, database.Pool, client, sampleBrief)
			errs := requireInvalid(t, err)
			if len(errs) != 1 {
				t.Fatalf("errors = %+v, want exactly one", errs)
			}
			if errs[0].Code != "unknown_key" {
				t.Fatalf("code = %q, want unknown_key", errs[0].Code)
			}
			if errs[0].Path != test.wantPath {
				t.Fatalf("path = %q, want %q", errs[0].Path, test.wantPath)
			}
			if len(errs[0].Path) >= 100 {
				t.Fatalf("path is %d bytes, want fewer than 100", len(errs[0].Path))
			}
			if strings.Contains(errs[0].Path, "\n") {
				t.Fatalf("path = %q contains a raw newline", errs[0].Path)
			}
			requireRepairCall(t, client)
		})
	}
}

func TestGenerateAcceptsEnvelopeAtItsLimits(t *testing.T) {
	database := databaseWithCities(t, "İstanbul")
	maxCount := make([]string, segmentgen.MaxUnsupportedCriteria)
	for index := range maxCount {
		maxCount[index] = "criterion " + strconv.Itoa(index)
	}
	maxRunes := strings.Repeat("ş", segmentgen.MaxCriterionRunes)
	turkishCriterion := "İstanbul'daki çocuklu ailelerin ığüşöç ĞÜŞİÖÇ tercihleri"
	emojiCriterion := "kargo " + string(rune(0x1F69A)) + " ücretsiz " + string(rune(0x1F600)) + " olanlar"
	tests := []struct {
		name     string
		text     string
		criteria []string
	}{
		{"exactly the maximum count", proposalText(segment.OutcomeRule, sampleRule, maxCount...), maxCount},
		{
			"exactly the maximum runes, in multi-byte runes",
			proposalText(segment.OutcomeRule, sampleRule, "short", maxRunes),
			[]string{"short", maxRunes},
		},
		{
			"surrounding whitespace",
			"\n  " + proposalText(segment.OutcomeRule, sampleRule, "a") + "  \n",
			[]string{"a"},
		},
		{
			"Turkish letters, an apostrophe and an emoji without a joiner",
			proposalText(segment.OutcomeRule, sampleRule, turkishCriterion, emojiCriterion),
			[]string{turkishCriterion, emojiCriterion},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			result, err := generate(t, database.Pool, scriptedTwice(test.text), sampleBrief)
			if err != nil {
				t.Fatalf("Generate: %v", err)
			}
			if !slices.Equal(result.UnsupportedCriteria, test.criteria) {
				t.Fatalf("UnsupportedCriteria = %q, want %q", result.UnsupportedCriteria, test.criteria)
			}
		})
	}
}

func TestGenerateRejectsOutcomeAndRuleThatContradict(t *testing.T) {
	database := databaseWithCities(t, "İstanbul")
	tests := []struct {
		name string
		text string
	}{
		{"outcome rule without a rule", proposalText(segment.OutcomeRule, "")},
		{"outcome too_vague with a rule", proposalText(segment.OutcomeTooVague, sampleRule, "x")},
		{"outcome everyone with a rule", proposalText(segment.OutcomeEveryone, sampleRule)},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			client := scriptedTwice(test.text)
			_, err := generate(t, database.Pool, client, sampleBrief)
			got := pathCodes(requireInvalid(t, err))
			want := []string{"proposal.rule " + segmentgen.CodeOutcomeMismatch}
			if !slices.Equal(got, want) {
				t.Fatalf("errors = %q, want %q", got, want)
			}
			requireRepairCall(t, client)
		})
	}
}

func TestGenerateAsksForCriteriaWhenThereIsNoRule(t *testing.T) {
	database := databaseWithCities(t, "İstanbul")
	tests := []struct {
		name     string
		outcome  string
		criteria []string
	}{
		{"too vague", segment.OutcomeTooVague, []string{"çok iyi müşteriler", "sadık olanlar"}},
		{"everyone", segment.OutcomeEveryone, nil},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			client := scriptedTwice(proposalText(test.outcome, "", test.criteria...))
			_, err := generate(t, database.Pool, client, sampleBrief)
			needs := requireNeedsCriteria(t, err)
			if needs.Reason != test.outcome {
				t.Errorf("Reason = %q, want %q", needs.Reason, test.outcome)
			}
			if !slices.Equal(needs.UnsupportedCriteria, test.criteria) {
				t.Errorf("UnsupportedCriteria = %q, want %q", needs.UnsupportedCriteria, test.criteria)
			}
			var invalid *segmentgen.ErrInvalid
			if errors.As(err, &invalid) {
				t.Errorf("error is also ErrInvalid: %v", err)
			}
			requireSingleCall(t, client)
		})
	}
}

func TestGenerateReportsParseErrorsOfTheRule(t *testing.T) {
	database := databaseWithCities(t, "İstanbul")
	tests := []struct {
		name     string
		rule     string
		wantCode string
	}{
		{
			"unknown attribute",
			`{"all": [{"attribute": "sms_opt_in", "op": "eq", "value": "true"}]}`,
			segment.CodeUnknownAttribute,
		},
		{
			"days over the limit",
			`{"all": [{"event": "purchase", "op": "occurred", "within_days": 366}]}`,
			segment.CodeOutOfRange,
		},
		{
			"two problems at once",
			`{"all": [{"attribute": "sms_opt_in", "op": "eq", "value": "true"},` +
				` {"event": "purchase", "op": "occurred", "within_days": 0}]}`,
			segment.CodeUnknownAttribute,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, wantErrors := segment.Parse([]byte(test.rule))
			if len(wantErrors) == 0 || !slices.ContainsFunc(wantErrors, func(candidate segment.Error) bool {
				return candidate.Code == test.wantCode
			}) {
				t.Fatalf("test data is wrong: Parse errors = %+v, want %s", wantErrors, test.wantCode)
			}

			client := scriptedTwice(proposalText(segment.OutcomeRule, test.rule))
			_, err := generate(t, database.Pool, client, sampleBrief)
			got := requireInvalid(t, err)
			if !reflect.DeepEqual(got, wantErrors) {
				t.Fatalf("errors = %+v, want exactly segment.Parse's %+v", got, wantErrors)
			}
			for _, reported := range got {
				if !strings.HasPrefix(reported.Path, "$") {
					t.Errorf("path %q does not start with $", reported.Path)
				}
			}
			requireRepairCall(t, client)
		})
	}
}

func TestGenerateReportsUnknownCities(t *testing.T) {
	database := databaseWithCities(t, "Ankara", "İstanbul", "İzmir")
	cities := loadCities(t, database.Pool)
	tests := []struct {
		name      string
		rule      string
		wantPaths []string
	}{
		{
			"one unknown city",
			`{"all": [{"attribute": "city", "op": "eq", "value": "Atlantis"}]}`,
			[]string{"$.all[0].value"},
		},
		{
			"unknown cities in a list",
			`{"any": [{"attribute": "city", "op": "in", "values": ["İstanbul", "Atlantis", "Mordor"]}]}`,
			[]string{"$.any[0].values[1]", "$.any[0].values[2]"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			rule, errs := segment.Parse([]byte(test.rule))
			if len(errs) != 0 {
				t.Fatalf("test data is wrong: Parse errors = %+v", errs)
			}
			var fromParser []string
			for _, unknown := range rule.UnknownCities(cities) {
				fromParser = append(fromParser, unknown.Path+" "+segment.CodeUnknownCity)
			}
			var want []string
			for _, path := range test.wantPaths {
				want = append(want, path+" "+segment.CodeUnknownCity)
			}
			if !slices.Equal(fromParser, want) {
				t.Fatalf("test data is wrong: UnknownCities = %q, want %q", fromParser, want)
			}

			client := scriptedTwice(proposalText(segment.OutcomeRule, test.rule))
			_, err := generate(t, database.Pool, client, sampleBrief)
			got := pathCodes(requireInvalid(t, err))
			slices.Sort(want)
			if !slices.Equal(got, want) {
				t.Fatalf("errors = %q, want %q", got, want)
			}
			requireRepairCall(t, client)
		})
	}
}

func TestGenerateKeepsTransportErrorKinds(t *testing.T) {
	database := databaseWithCities(t, "İstanbul")
	tests := []struct {
		name   string
		cause  error
		target error
	}{
		{"llm timeout", fmt.Errorf("claude call: %w", llm.ErrTimeout), llm.ErrTimeout},
		{"llm unavailable", fmt.Errorf("claude call: %w", llm.ErrUnavailable), llm.ErrUnavailable},
		{"context canceled", fmt.Errorf("claude call: %w", context.Canceled), context.Canceled},
		{"context deadline exceeded", fmt.Errorf("claude call: %w", context.DeadlineExceeded), context.DeadlineExceeded},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			client := mock.Scripted(mock.ScriptedResponse{Err: test.cause}, mock.ScriptedResponse{Err: test.cause})
			_, err := generate(t, database.Pool, client, sampleBrief)
			if !errors.Is(err, test.target) {
				t.Fatalf("error = %v, want one that is %v", err, test.target)
			}
			if (test.target == llm.ErrTimeout || test.target == llm.ErrUnavailable) &&
				errors.Is(err, segmentgen.ErrClient) {
				t.Fatalf("error %v is also ErrClient", err)
			}
			requireSingleCall(t, client)
		})
	}
}

func TestGenerateWrapsOtherClientErrorsWithoutTheirText(t *testing.T) {
	database := databaseWithCities(t, "İstanbul")
	marker := "PROMPT-OR-OUTPUT-MARKER-3c91"
	cause := errors.New("upstream rejected the request: " + marker)
	client := mock.Scripted(mock.ScriptedResponse{Err: cause}, mock.ScriptedResponse{Err: cause})

	_, err := generate(t, database.Pool, client, sampleBrief)
	if !errors.Is(err, segmentgen.ErrClient) {
		t.Fatalf("error = %v, want ErrClient", err)
	}
	if strings.Contains(err.Error(), marker) {
		t.Fatalf("error text %q holds the client's text", err.Error())
	}
	for _, kind := range []error{llm.ErrTimeout, llm.ErrUnavailable, context.Canceled, context.DeadlineExceeded} {
		if errors.Is(err, kind) {
			t.Fatalf("error %v is also %v", err, kind)
		}
	}
	requireSingleCall(t, client)
}

func TestErrInvalidErrorNamesCodesButNoMessages(t *testing.T) {
	message := "MESSAGE-MARKER-9b2f"
	invalid := &segmentgen.ErrInvalid{Errors: []segment.Error{
		{Path: "$.all[0]", Code: segment.CodeUnknownNode, Message: message},
		{Path: "$.all[1].value", Code: segment.CodeUnknownCity, Message: message + " again"},
	}}
	text := invalid.Error()
	for _, code := range []string{segment.CodeUnknownNode, segment.CodeUnknownCity} {
		if !strings.Contains(text, code) {
			t.Errorf("Error() = %q, want it to name code %q", text, code)
		}
	}
	if strings.Contains(text, "MESSAGE-MARKER") {
		t.Errorf("Error() = %q holds a message", text)
	}

	database := databaseWithCities(t, "İstanbul")
	marker := "ATTRIBUTE-MARKER-77c1"
	rule := `{"all": [{"attribute": "` + marker + `", "op": "eq", "value": "İstanbul"}]}`
	_, err := generate(t, database.Pool, scriptedTwice(proposalText(segment.OutcomeRule, rule)), sampleBrief)
	errs := requireInvalid(t, err)
	if len(errs) == 0 || !strings.Contains(errs[0].Message, marker) {
		t.Fatalf("test data is wrong: messages %+v do not echo the marker", errs)
	}
	if !strings.Contains(err.Error(), segment.CodeUnknownAttribute) {
		t.Errorf("error text %q does not name %s", err.Error(), segment.CodeUnknownAttribute)
	}
	if strings.Contains(err.Error(), marker) {
		t.Errorf("error text %q holds a message", err.Error())
	}
}

func TestGenerateFailsWithoutCities(t *testing.T) {
	database := databaseWithCities(t)
	client := mock.Scripted(answer(proposalText(segment.OutcomeRule, sampleRule)))

	_, err := generate(t, database.Pool, client, sampleBrief)
	if !errors.Is(err, segment.ErrNoCities) {
		t.Fatalf("error = %v, want segment.ErrNoCities", err)
	}
	if got := len(client.Requests()); got != 0 {
		t.Fatalf("model was called %d times, want 0 when there is no city list", got)
	}
}

type testContextKey string

func TestGeneratePassesTheCallersContextToTheClient(t *testing.T) {
	database := databaseWithCities(t, "İstanbul")
	client := mock.Scripted(answer(proposalText(segment.OutcomeRule, sampleRule)))
	ctx := context.WithValue(context.Background(), testContextKey("marker"), "carried")

	generator := segmentgen.New(database.Pool, client, testConfig(), nil)
	if _, err := generator.Generate(ctx, 7, sampleBrief); err != nil {
		t.Fatalf("Generate: %v", err)
	}
	contexts := client.Contexts()
	if len(contexts) != 1 {
		t.Fatalf("client saw %d contexts, want 1", len(contexts))
	}
	if got := contexts[0].Value(testContextKey("marker")); got != "carried" {
		t.Fatalf("client context value = %v, want the caller's context", got)
	}
}

func TestGenerateLogsOnlyCodes(t *testing.T) {
	database := databaseWithCities(t, "İstanbul")
	const (
		briefMarker  = "BRIEF-MARKER-5d27"
		answerMarker = "ANSWER-MARKER-81fa"
		clientMarker = "CLIENT-ERROR-MARKER-c0e4"
	)
	brief := sampleBrief + " " + briefMarker
	withStop := func(text, stopReason string) mock.ScriptedResponse {
		return mock.ScriptedResponse{Response: llm.Response{Text: text, StopReason: stopReason, Model: modelUnderTest}}
	}
	validText := proposalText(segment.OutcomeRule, sampleRule, answerMarker)
	failure := func(err error) mock.ScriptedResponse { return mock.ScriptedResponse{Err: err} }

	// An empty wantStop means the attribute must be present as a JSON string,
	// whatever its value: no response exists to name it. wantModels has one
	// model per expected line.
	tests := []struct {
		name       string
		responses  []mock.ScriptedResponse
		wantLevel  string
		wantCodes  string
		wantStop   string
		wantModels []string
	}{
		{
			"valid proposal",
			[]mock.ScriptedResponse{answer(validText), answer(validText)},
			"INFO", `[]`, llm.StopEndTurn, []string{modelUnderTest},
		},
		{
			"refusal stop reason",
			[]mock.ScriptedResponse{withStop(answerMarker, llm.StopRefusal), withStop(answerMarker, llm.StopRefusal)},
			"WARN", `["llm_refusal"]`, llm.StopRefusal, []string{modelUnderTest},
		},
		{
			"max tokens stop reason",
			[]mock.ScriptedResponse{withStop(answerMarker, llm.StopMaxTokens), withStop(answerMarker, llm.StopMaxTokens)},
			"WARN", `["llm_max_tokens"]`, llm.StopMaxTokens, []string{modelUnderTest},
		},
		{
			"client error wrapping ErrUnavailable",
			[]mock.ScriptedResponse{
				failure(fmt.Errorf("claude call %s: %w", clientMarker, llm.ErrUnavailable)),
				failure(fmt.Errorf("claude call %s: %w", clientMarker, llm.ErrUnavailable)),
			},
			"WARN", `["llm_unavailable"]`, "", []string{modelUnderTest},
		},
		{
			"client error wrapping ErrTimeout",
			[]mock.ScriptedResponse{
				failure(fmt.Errorf("claude call %s: %w", clientMarker, llm.ErrTimeout)),
				failure(fmt.Errorf("claude call %s: %w", clientMarker, llm.ErrTimeout)),
			},
			"WARN", `["timeout"]`, "", []string{modelUnderTest},
		},
		{
			"other client error with text",
			[]mock.ScriptedResponse{
				failure(errors.New("upstream rejected the request: " + clientMarker)),
				failure(errors.New("upstream rejected the request: " + clientMarker)),
			},
			"WARN", `["llm_client_failed"]`, "", []string{modelUnderTest},
		},
		{
			"text that is not JSON",
			[]mock.ScriptedResponse{answer("Here is your rule: " + answerMarker), answer("Here is your rule: " + answerMarker)},
			"WARN", `["invalid_json"]`, llm.StopEndTurn, []string{modelUnderTest, repairModelUnderTest},
		},
		{
			"outcome too_vague",
			[]mock.ScriptedResponse{
				answer(proposalText(segment.OutcomeTooVague, "", answerMarker)),
				answer(proposalText(segment.OutcomeTooVague, "", answerMarker)),
			},
			"WARN", `["too_vague"]`, llm.StopEndTurn, []string{modelUnderTest},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var output bytes.Buffer
			logger := slog.New(slog.NewJSONHandler(&output, &slog.HandlerOptions{Level: slog.LevelDebug}))
			client := mock.Scripted(test.responses...)

			generator := segmentgen.New(database.Pool, client, testConfig(), logger)
			_, _ = generator.Generate(context.Background(), 42, brief)

			raw := output.String()
			lines := strings.Split(strings.TrimSpace(raw), "\n")
			wantModels := test.wantModels
			if strings.TrimSpace(raw) == "" || len(lines) != len(wantModels) {
				t.Fatalf("log output has %d lines, want exactly %d: %q", len(lines), len(wantModels), raw)
			}
			for index, line := range lines {
				requireLogLine(t, line, index+1, test.wantLevel, test.wantCodes, test.wantStop, wantModels[index])
			}

			for _, secret := range []string{briefMarker, answerMarker, clientMarker, sampleBrief} {
				if strings.Contains(raw, secret) {
					t.Errorf("log line holds %q: %s", secret, raw)
				}
			}
			for _, response := range test.responses {
				if response.Response.Text == "" {
					continue
				}
				encoded, err := json.Marshal(response.Response.Text)
				if err != nil {
					t.Fatalf("json.Marshal(text): %v", err)
				}
				inner := string(encoded[1 : len(encoded)-1])
				if strings.Contains(raw, inner) {
					t.Errorf("log line holds the model answer: %s", raw)
				}
			}
		})
	}
}

func requireLogLine(t *testing.T, line string, attempt int, wantLevel, wantCodes, wantStop, wantModel string) {
	t.Helper()
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(line), &fields); err != nil {
		t.Fatalf("log line is not JSON: %v; %q", err, line)
	}

	wantKeys := []string{
		"time", "level", "msg",
		"campaign_id", "attempt", "model", "stop_reason", "error_codes", "latency_ms",
	}
	gotKeys := make([]string, 0, len(fields))
	for key := range fields {
		gotKeys = append(gotKeys, key)
	}
	slices.Sort(gotKeys)
	slices.Sort(wantKeys)
	if !slices.Equal(gotKeys, wantKeys) {
		t.Fatalf("log attributes = %q, want exactly %q", gotKeys, wantKeys)
	}

	exact := map[string]string{
		"msg":         `"segment generation"`,
		"level":       `"` + wantLevel + `"`,
		"campaign_id": `42`,
		"attempt":     strconv.Itoa(attempt),
		"error_codes": wantCodes,
		"model":       strconv.Quote(wantModel),
	}
	if wantStop != "" {
		exact["stop_reason"] = strconv.Quote(wantStop)
	}
	for key, want := range exact {
		if got := string(fields[key]); got != want {
			t.Errorf("%s = %s, want %s", key, got, want)
		}
	}
	for _, key := range []string{"stop_reason", "model"} {
		var value string
		if err := json.Unmarshal(fields[key], &value); err != nil {
			t.Errorf("%s = %s, want a JSON string", key, fields[key])
		}
	}
	var latency float64
	if err := json.Unmarshal(fields["latency_ms"], &latency); err != nil || latency < 0 {
		t.Errorf("latency_ms = %s, want a non-negative JSON number", fields["latency_ms"])
	}
}
