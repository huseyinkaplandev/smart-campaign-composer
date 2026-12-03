package segmentgen_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"smart-campaign-composer/backend/internal/llm/mock"
	"smart-campaign-composer/backend/internal/segment"
	"smart-campaign-composer/backend/internal/segmentgen"
)

const (
	onlyOccurredRule = `{"all": [{"attribute": "city", "op": "eq", "value": "İstanbul"},
  {"event": "add_to_cart", "op": "occurred", "within_days": 30}]}`

	notOccurredRule = `{"all": [{"attribute": "city", "op": "eq", "value": "İstanbul"},
  {"event": "purchase", "op": "not_occurred", "within_days": 30}]}`

	negationMissingError = "proposal.rule " + segmentgen.CodeNegationMissing
	negationWarning      = "Brief'teki olumsuzluk kurala yansımamış olabilir."
)

// recordedAnswer is a real answer of the model that left out a negation
// (campaign 45: audience 378 instead of 286).
type recordedAnswer struct {
	Brief        string `json:"brief"`
	Model        string `json:"model"`
	StopReason   string `json:"stop_reason"`
	InputTokens  int64  `json:"input_tokens"`
	OutputTokens int64  `json:"output_tokens"`
	RawOutput    string `json:"raw_output"`
}

func loadRecordedAnswer(t *testing.T) recordedAnswer {
	t.Helper()
	content, err := os.ReadFile(filepath.Join("testdata", "recorded-missing-negation.json"))
	if err != nil {
		t.Fatalf("read recorded answer: %v", err)
	}
	var recorded recordedAnswer
	if err := json.Unmarshal(content, &recorded); err != nil {
		t.Fatalf("decode recorded answer: %v", err)
	}
	if recorded.Brief == "" || recorded.RawOutput == "" {
		t.Fatalf("recorded answer is incomplete: %+v", recorded)
	}
	return recorded
}

func recordedRule(t *testing.T, recorded recordedAnswer) []byte {
	t.Helper()
	var envelope struct {
		Rule json.RawMessage `json:"rule"`
	}
	if err := json.Unmarshal([]byte(recorded.RawOutput), &envelope); err != nil {
		t.Fatalf("recorded raw_output is not an envelope: %v", err)
	}
	return envelope.Rule
}

func TestGenerateRejectsTheRecordedAnswerThatLeftOutTheNegation(t *testing.T) {
	database := databaseWithCities(t, "İstanbul")
	recorded := loadRecordedAnswer(t)
	corrected := proposalText(segment.OutcomeRule, sampleRule)
	client := mock.Scripted(answer(recorded.RawOutput), answer(corrected))

	result, err := generate(t, database.Pool, client, recorded.Brief)
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if !jsonEqual(t, result.RawRule, []byte(sampleRule)) {
		t.Fatalf("RawRule = %s, want the corrected rule", result.RawRule)
	}
	if result.UnsupportedCriteria == nil || len(result.UnsupportedCriteria) != 0 {
		t.Fatalf("UnsupportedCriteria = %#v, want a non-nil empty slice", result.UnsupportedCriteria)
	}
	requireRepairCall(t, client)

	calls := readCalls(t, database.Pool)
	if len(calls) != 2 {
		t.Fatalf("llm_calls has %d rows, want 2", len(calls))
	}
	first, second := calls[0], calls[1]
	if first.Attempt != 1 || first.Passed || first.ErrorKind != "segment_invalid" || first.RawOutput != recorded.RawOutput {
		t.Errorf("attempt 1 = %+v, want a failed segment_invalid row of the recorded answer", first)
	}
	if got := pathCodes(first.Errors); !reflect.DeepEqual(got, []string{negationMissingError}) {
		t.Errorf("attempt 1 errors = %q, want exactly %q", got, negationMissingError)
	}
	if second.Attempt != 2 || !second.Passed || second.ErrorKind != "" || second.RawOutput != corrected {
		t.Errorf("attempt 2 = %+v, want a passed row of the corrected answer", second)
	}
}

func TestGenerateRepairMessageSaysWhatNegationIsMissing(t *testing.T) {
	database := databaseWithCities(t, "İstanbul")
	recorded := loadRecordedAnswer(t)
	client := mock.Scripted(answer(recorded.RawOutput), answer(proposalText(segment.OutcomeRule, sampleRule)))

	if _, err := generate(t, database.Pool, client, recorded.Brief); err != nil {
		t.Fatalf("Generate: %v", err)
	}
	_, repair := requireRepairCall(t, client)

	prefix := "- " + negationMissingError + ": "
	var line string
	for _, candidate := range strings.Split(repair.User, "\n") {
		if strings.HasPrefix(candidate, prefix) {
			line = candidate
			break
		}
	}
	if line == "" {
		t.Fatalf("repair message has no line starting %q:\n%s", prefix, repair.User)
	}
	for _, want := range []string{"not_occurred", "occurred_without_later", "unsupported_criteria"} {
		if !strings.Contains(line, want) {
			t.Errorf("repair line lacks %q: %s", want, line)
		}
	}
}

func TestGenerateAcceptsARepairThatOnlyTheGuardRejectsWithAWarning(t *testing.T) {
	database := databaseWithCities(t, "İstanbul")
	recorded := loadRecordedAnswer(t)
	client := scriptedTwice(recorded.RawOutput)

	result, err := generate(t, database.Pool, client, recorded.Brief)
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	requireRepairCall(t, client)
	if !jsonEqual(t, result.RawRule, recordedRule(t, recorded)) {
		t.Fatalf("RawRule = %s, want the repaired rule unchanged", result.RawRule)
	}
	if want := []string{negationWarning}; !reflect.DeepEqual(result.UnsupportedCriteria, want) {
		t.Fatalf("UnsupportedCriteria = %q, want %q", result.UnsupportedCriteria, want)
	}

	calls := readCalls(t, database.Pool)
	if len(calls) != 2 {
		t.Fatalf("llm_calls has %d rows, want 2", len(calls))
	}
	if first := calls[0]; first.Passed || first.ErrorKind != "segment_invalid" {
		t.Errorf("attempt 1 = %+v, want a failed segment_invalid row", first)
	}
	second := calls[1]
	if second.Attempt != 2 || !second.Passed || second.ErrorKind != "" || second.RawOutput != recorded.RawOutput {
		t.Errorf("attempt 2 = %+v, want a passed row of the model's own text", second)
	}
	if got := pathCodes(second.Errors); !reflect.DeepEqual(got, []string{negationMissingError}) {
		t.Errorf("attempt 2 errors = %q, want %q kept for the record", got, negationMissingError)
	}
}

func TestGenerateStillRejectsARepairWithARealValidationError(t *testing.T) {
	database := databaseWithCities(t, "İstanbul")
	recorded := loadRecordedAnswer(t)
	unknownCity := strings.ReplaceAll(recorded.RawOutput, "İstanbul", "Atlantis")
	client := mock.Scripted(answer(recorded.RawOutput), answer(unknownCity))

	result, err := generate(t, database.Pool, client, recorded.Brief)
	errs := requireInvalid(t, err)
	want := []string{"$.all[0].value " + segment.CodeUnknownCity}
	if got := pathCodes(errs); !reflect.DeepEqual(got, want) {
		t.Fatalf("errors = %q, want only %q", got, want)
	}
	if len(result.RawRule) != 0 || len(result.UnsupportedCriteria) != 0 {
		t.Fatalf("result = %+v, want an empty result", result)
	}
	requireRepairCall(t, client)

	calls := readCalls(t, database.Pool)
	if len(calls) != 2 || calls[1].Passed || calls[1].ErrorKind != "segment_invalid" {
		t.Fatalf("llm_calls = %+v, want two rows, the second a failed segment_invalid", calls)
	}
}

func TestGenerateDoesNotWarnAfterARepairThatFixesTheNegation(t *testing.T) {
	database := databaseWithCities(t, "İstanbul")
	recorded := loadRecordedAnswer(t)
	client := mock.Scripted(answer("not JSON"), answer(proposalText(segment.OutcomeRule, sampleRule)))

	result, err := generate(t, database.Pool, client, recorded.Brief)
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if result.UnsupportedCriteria == nil || len(result.UnsupportedCriteria) != 0 {
		t.Fatalf("UnsupportedCriteria = %#v, want a non-nil empty slice", result.UnsupportedCriteria)
	}
}

func TestGenerateDetectsANegativeBrief(t *testing.T) {
	database := databaseWithCities(t, "İstanbul")
	combiningCedilla := string(rune(0x0327))
	briefs := []string{
		"sepete ekleyip satın almayanlara",
		"Sepete ürün ekleyip satın almayanlara kampanya",
		"Bu ay alışveriş yapmayan kullanıcılara kampanya",
		"Kampanyayı kabul etmeyenlere hatırlatma",
		"Sepete ürün ekleyip üye değilse kampanya",
		"Sepete ürün ekleyip aktif değil olanlara kampanya",
		"Sepete ürün ekleyip hiç alışveriş",
		"Sepete ürün ekleyip hiçbir alışveriş",
		"Sepete ekleyip almamış kullanıcılara kampanya",
		"Sepete ekledi ama almadı diyenlere kampanya",
		"Sepete ekleyip almıyor olanlara kampanya",
		"Sepete ekleyip almayıp giden kullanıcılara kampanya",
		"Sepete ürün ekleyip SATIN ALMAYAN kullanıcılara kampanya",
		"Sepete ürün ekleyip ALMAMIŞ olanlara kampanya",
		"Sepete ürün ekleyip HİÇ sipariş verenler",
		"Sepete ürün ekleyip üye DEĞİL olanlara kampanya",
		"Sepete urun ekleyip almamis olanlara kampanya",
		"Sepete urun ekleyip hic siparis verenler",
		"Sepete urun ekleyip uye degil olanlara kampanya",
		"Sepete ürün ekleyip hi" + "c" + combiningCedilla + " gelenler",
	}
	for _, brief := range briefs {
		t.Run(brief, func(t *testing.T) {
			client := scriptedTwice(proposalText(segment.OutcomeRule, onlyOccurredRule))

			result, err := generate(t, database.Pool, client, brief)
			if err != nil {
				t.Fatalf("Generate: %v", err)
			}
			_, repair := requireRepairCall(t, client)
			if !strings.Contains(repair.User, "- "+negationMissingError+": ") {
				t.Fatalf("repair message does not report %q:\n%s", negationMissingError, repair.User)
			}
			if want := []string{negationWarning}; !reflect.DeepEqual(result.UnsupportedCriteria, want) {
				t.Fatalf("UnsupportedCriteria = %q, want %q", result.UnsupportedCriteria, want)
			}
		})
	}
}

func TestGenerateDoesNotFlagABriefWithoutANegation(t *testing.T) {
	database := databaseWithCities(t, "İstanbul")
	briefs := []string{
		"Sepete ürün ekleyenlere kampanya",
		"Sosyal media ve medikal ürünleri sepete ekleyenlere",
		"Hicaz turu sepete ekleyenlere",
		"Memiş Market sepete ekleyenlere",
		"Fırsatı kaçırmayın, sepete ekleyenlere",
	}
	for _, brief := range briefs {
		t.Run(brief, func(t *testing.T) {
			client := mock.Scripted(answer(proposalText(segment.OutcomeRule, onlyOccurredRule)))

			result, err := generate(t, database.Pool, client, brief)
			if err != nil {
				t.Fatalf("Generate: %v", err)
			}
			requireSingleCall(t, client)
			if !jsonEqual(t, result.RawRule, []byte(onlyOccurredRule)) {
				t.Fatalf("RawRule = %s, want the proposed rule", result.RawRule)
			}
		})
	}
}

func TestGenerateAcceptsANegativeBriefThatIsHandledSomehow(t *testing.T) {
	database := databaseWithCities(t, "İstanbul")
	const brief = "Sepete ürün ekleyip satın almayanlara kampanya"
	tests := []struct {
		name         string
		rule         string
		criteria     []string
		wantCriteria []string
	}{
		{"not_occurred", notOccurredRule, nil, []string{}},
		{"occurred_without_later", sampleRule, nil, []string{}},
		{"unsupported criterion instead of a rule condition", onlyOccurredRule,
			[]string{"satın almayanlar"}, []string{"satın almayanlar"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			client := mock.Scripted(answer(proposalText(segment.OutcomeRule, test.rule, test.criteria...)))

			result, err := generate(t, database.Pool, client, brief)
			if err != nil {
				t.Fatalf("Generate: %v", err)
			}
			requireSingleCall(t, client)
			if !jsonEqual(t, result.RawRule, []byte(test.rule)) {
				t.Fatalf("RawRule = %s, want %s", result.RawRule, test.rule)
			}
			if !reflect.DeepEqual(result.UnsupportedCriteria, test.wantCriteria) {
				t.Fatalf("UnsupportedCriteria = %#v, want %#v", result.UnsupportedCriteria, test.wantCriteria)
			}
		})
	}
}

func TestGenerateLeavesATooVagueNegativeBriefAlone(t *testing.T) {
	database := databaseWithCities(t, "İstanbul")
	client := scriptedTwice(proposalText(segment.OutcomeTooVague, ""))

	_, err := generate(t, database.Pool, client, "Sepete ürün ekleyip satın almayanlara kampanya")
	requireNeedsCriteria(t, err)
	requireSingleCall(t, client)
}

func TestGenerateReportsOnlyTheOtherErrorForANegativeBrief(t *testing.T) {
	database := databaseWithCities(t, "İstanbul")
	rule := `{"all": [{"attribute": "city", "op": "eq", "value": "Atlantis"},
  {"event": "add_to_cart", "op": "occurred", "within_days": 30}]}`
	client := scriptedTwice(proposalText(segment.OutcomeRule, rule))

	_, err := generate(t, database.Pool, client, "Sepete ürün ekleyip satın almayanlara kampanya")
	errs := requireInvalid(t, err)
	want := []string{"$.all[0].value " + segment.CodeUnknownCity}
	if got := pathCodes(errs); !reflect.DeepEqual(got, want) {
		t.Fatalf("errors = %q, want only %q", got, want)
	}
	_, repair := requireRepairCall(t, client)
	if strings.Contains(repair.User, segmentgen.CodeNegationMissing) {
		t.Fatalf("repair message mentions %s although another error came first:\n%s",
			segmentgen.CodeNegationMissing, repair.User)
	}
}

func TestRecordedAnswerAudienceIsLargerThanTheCorrectRule(t *testing.T) {
	database := seededDatabase(t)
	recorded := loadRecordedAnswer(t)

	count := func(name string, raw []byte) segment.Counts {
		rule, errs := segment.Parse(raw)
		if len(errs) != 0 {
			t.Fatalf("Parse(%s rule) = %+v", name, errs)
		}
		counts, err := segment.Count(context.Background(), database.Pool, rule)
		if err != nil {
			t.Fatalf("Count(%s rule): %v", name, err)
		}
		return counts
	}
	wrong := count("recorded", recordedRule(t, recorded))
	right := count("correct", []byte(sampleRule))

	// The run matched 378 instead of 286. The exact numbers depend on the age of
	// the seed because the rule counts days back from now.
	if wrong.Matched <= right.Matched {
		t.Fatalf("matched = %d (recorded rule), %d (correct rule); want the recorded rule to match more",
			wrong.Matched, right.Matched)
	}
}
