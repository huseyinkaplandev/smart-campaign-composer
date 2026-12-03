package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"smart-campaign-composer/backend/internal/llm"
	"smart-campaign-composer/backend/internal/llm/mock"
	"smart-campaign-composer/backend/internal/seed/seedtest"
	"smart-campaign-composer/backend/internal/segment"
	"smart-campaign-composer/backend/internal/segmentgen"
	"smart-campaign-composer/backend/internal/store/storetest"
)

type createResponse struct {
	ID     int64  `json:"id"`
	Status string `json:"status"`
}

type segmentResponse struct {
	CampaignID          int64           `json:"campaign_id"`
	Status              string          `json:"status"`
	Rule                json.RawMessage `json:"rule"`
	UnsupportedCriteria []string        `json:"unsupported_criteria"`
	Matched             int64           `json:"matched"`
	SMSEligible         int64           `json:"sms_eligible"`
	EmailEligible       int64           `json:"email_eligible"`
}

type segmentInvalidResponse struct {
	Error  string          `json:"error"`
	Errors []segment.Error `json:"errors"`
}

type needsCriteriaResponse struct {
	Error               string   `json:"error"`
	Reason              string   `json:"reason"`
	UnsupportedCriteria []string `json:"unsupported_criteria"`
}

func scriptedAnswer(text string) mock.ScriptedResponse {
	return mock.ScriptedResponse{Response: llm.Response{
		Text: text, StopReason: llm.StopEndTurn, Model: modelUnderTest,
	}}
}

func proposalText(outcome, rule string, criteria ...string) string {
	if rule == "" {
		rule = "null"
	}
	if criteria == nil {
		criteria = []string{}
	}
	encoded, err := json.Marshal(criteria)
	if err != nil {
		panic(err)
	}
	return `{"outcome":"` + outcome + `","rule":` + rule + `,"unsupported_criteria":` + string(encoded) + `}`
}

func sameJSON(t *testing.T, left, right string) bool {
	t.Helper()
	var leftValue, rightValue any
	if err := json.Unmarshal([]byte(left), &leftValue); err != nil {
		t.Fatalf("not JSON: %v; %q", err, left)
	}
	if err := json.Unmarshal([]byte(right), &rightValue); err != nil {
		t.Fatalf("not JSON: %v; %q", err, right)
	}
	return reflect.DeepEqual(leftValue, rightValue)
}

// rawField returns one top-level field of the response body as raw JSON.
func rawField(t *testing.T, recorder *httptest.ResponseRecorder, key string) string {
	t.Helper()
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(recorder.Body.Bytes(), &fields); err != nil {
		t.Fatalf("body %q is not a JSON object: %v", recorder.Body.String(), err)
	}
	raw, present := fields[key]
	if !present {
		t.Fatalf("body %s has no field %q", recorder.Body.String(), key)
	}
	return string(raw)
}

func idText(id int64) string {
	return strconv.FormatInt(id, 10)
}

func TestCreateCampaignReturns201AndStoresTheBriefVerbatim(t *testing.T) {
	database := storetest.NewDB(t)
	router := newTestRouter(database.Pool, &fakeSegmenter{}, llm.ModeMock, nil)

	briefs := map[string]string{
		"multi-line Turkish with outer spaces": "  İstanbul'daki kullanıcılar,\n  ikinci satır şğüöçı \n",
		"tab, CR and LF are allowed":           "a\tb\r\nc\nd",
		"2000 ASCII runes":                     strings.Repeat("a", 2000),
		"2000 multi-byte runes":                strings.Repeat("ş", 2000),
	}
	for name, brief := range briefs {
		t.Run(name, func(t *testing.T) {
			recorder := postCampaign(router, jsonBody(t, brief))
			if recorder.Code != http.StatusCreated {
				t.Fatalf("status = %d, want 201; body %s", recorder.Code, recorder.Body.String())
			}
			var response createResponse
			decodeStrict(t, recorder, &response)
			if response.ID <= 0 || response.Status != "draft" {
				t.Fatalf("response = %+v, want a positive id and status draft", response)
			}
			if stored := readCampaignRow(t, database.Pool, response.ID); stored.Brief != brief || stored.Status != "draft" {
				t.Fatalf("stored campaign = %+v, want the brief verbatim and status draft", stored)
			}
		})
	}
}

func TestCreateCampaignRejectsBadBriefs(t *testing.T) {
	database := storetest.NewDB(t)
	router := newTestRouter(database.Pool, &fakeSegmenter{}, llm.ModeMock, nil)

	tests := []struct {
		name       string
		body       string
		wantStatus int
		wantCode   string
	}{
		{"empty brief", jsonBody(t, ""), http.StatusUnprocessableEntity, "brief_empty"},
		{"whitespace-only brief", jsonBody(t, "  \n\t  "), http.StatusUnprocessableEntity, "brief_empty"},
		{"missing brief key", `{}`, http.StatusUnprocessableEntity, "brief_empty"},
		{"null brief", `{"brief":null}`, http.StatusUnprocessableEntity, "brief_empty"},
		{"2001 ASCII runes", jsonBody(t, strings.Repeat("a", 2001)), http.StatusUnprocessableEntity, "brief_too_long"},
		{"2001 multi-byte runes", jsonBody(t, strings.Repeat("ş", 2001)), http.StatusUnprocessableEntity, "brief_too_long"},
		{"brief with U+0000", jsonBody(t, "merhaba"+string(rune(0x00))+"dünya"), http.StatusUnprocessableEntity, "brief_invalid"},
		{"brief with U+0001", jsonBody(t, "merhaba"+string(rune(0x01))+"dünya"), http.StatusUnprocessableEntity, "brief_invalid"},
		{"brief with U+001B", jsonBody(t, "merhaba"+string(rune(0x1B))+"dünya"), http.StatusUnprocessableEntity, "brief_invalid"},
		{"brief with U+007F", jsonBody(t, "merhaba"+string(rune(0x7F))+"dünya"), http.StatusUnprocessableEntity, "brief_invalid"},
		{"brief with U+FFFD", jsonBody(t, "merhaba"+string(rune(0xFFFD))+"dünya"), http.StatusUnprocessableEntity, "brief_invalid"},
		{"brief with a lone surrogate escape", `{"brief":"a` + string(rune(92)) + `ud800b"}`, http.StatusUnprocessableEntity, "brief_invalid"},
		{"malformed JSON", `{"brief":`, http.StatusBadRequest, "invalid_body"},
		{"not JSON", `brief=merhaba`, http.StatusBadRequest, "invalid_body"},
		{"unknown key", `{"brief":"a","extra":1}`, http.StatusBadRequest, "invalid_body"},
		{"trailing object", `{"brief":"a"} {}`, http.StatusBadRequest, "invalid_body"},
		{"trailing garbage", `{"brief":"a"}x`, http.StatusBadRequest, "invalid_body"},
		{"brief is a number", `{"brief":5}`, http.StatusBadRequest, "invalid_body"},
		{"brief is an array", `{"brief":["a"]}`, http.StatusBadRequest, "invalid_body"},
		{"body is not UTF-8", `{"brief":"` + string([]byte{0xFF}) + `"}`, http.StatusBadRequest, "invalid_body"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			requireError(t, postCampaign(router, test.body), test.wantStatus, test.wantCode)
			if got := countCampaigns(t, database.Pool); got != 0 {
				t.Fatalf("%d campaigns stored after a rejected request, want 0", got)
			}
		})
	}
}

func TestCreateCampaignBodyLimitIsSixtyFourKiB(t *testing.T) {
	database := storetest.NewDB(t)
	router := newTestRouter(database.Pool, &fakeSegmenter{}, llm.ModeMock, nil)
	const limit = 65536
	base := `{"brief":"merhaba"}`

	t.Run("exactly 65536 bytes is accepted", func(t *testing.T) {
		body := base + strings.Repeat(" ", limit-len(base))
		if len(body) != limit {
			t.Fatalf("test body has %d bytes, want %d", len(body), limit)
		}
		recorder := postCampaign(router, body)
		if recorder.Code != http.StatusCreated {
			t.Fatalf("status = %d, want 201; body %s", recorder.Code, recorder.Body.String())
		}
	})

	t.Run("65537 bytes is rejected", func(t *testing.T) {
		before := countCampaigns(t, database.Pool)
		body := base + strings.Repeat(" ", limit+1-len(base))
		if len(body) != limit+1 {
			t.Fatalf("test body has %d bytes, want %d", len(body), limit+1)
		}
		requireError(t, postCampaign(router, body), http.StatusBadRequest, "invalid_body")
		if got := countCampaigns(t, database.Pool); got != before {
			t.Fatalf("campaigns = %d, want %d", got, before)
		}
	})

	t.Run("a brief far over 2000 characters is a length error", func(t *testing.T) {
		for _, brief := range []string{strings.Repeat("a", 24576), strings.Repeat("ş", 2001), strings.Repeat(`"`, 2001)} {
			requireError(t, postCampaign(router, jsonBody(t, brief)), http.StatusUnprocessableEntity, "brief_too_long")
		}
	})

	t.Run("a brief of 2000 escaped characters is accepted", func(t *testing.T) {
		escaped := strings.Repeat(string(rune('\\'))+"u015f", 2000)
		if recorder := postCampaign(router, `{"brief":"`+escaped+`"}`); recorder.Code != http.StatusCreated {
			t.Fatalf("status = %d, want 201; body %s", recorder.Code, recorder.Body.String())
		}
	})
}

func TestCampaignRoutesOnlyAcceptPost(t *testing.T) {
	database := storetest.NewDB(t)
	router := newTestRouter(database.Pool, &fakeSegmenter{}, llm.ModeMock, nil)

	for _, target := range []string{"/api/campaigns", "/api/campaigns/1/segment"} {
		recorder := sendRequest(router, http.MethodGet, target, "", nil)
		if recorder.Code != http.StatusMethodNotAllowed {
			t.Fatalf("GET %s status = %d, want 405", target, recorder.Code)
		}
	}
}

func TestSegmentGenerationReturnsCountsOfTheReferenceQuery(t *testing.T) {
	database := seededDatabase(t)
	id := insertCampaign(t, database.Pool, sampleBrief)
	client := mock.Scripted(scriptedAnswer(proposalText(segment.OutcomeRule, sampleBriefRule)))
	router := newTestRouter(database.Pool, realSegmenter(database.Pool, client, nil), llm.ModeMock, nil)

	recorder := postSegment(router, idText(id), "")
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body %s", recorder.Code, recorder.Body.String())
	}
	var response segmentResponse
	decodeStrict(t, recorder, &response)

	want := referenceCounts(t, database.Pool, seedtest.SampleBriefAudienceSQL)
	if want.Matched == 0 {
		t.Fatal("reference audience is empty; the comparison would prove nothing")
	}
	got := segment.Counts{Matched: response.Matched, SMSEligible: response.SMSEligible, EmailEligible: response.EmailEligible}
	if got != want {
		t.Fatalf("counts = %+v, want %+v from the reference query", got, want)
	}
	if response.CampaignID != id || response.Status != "audience_ready" {
		t.Fatalf("response = %+v, want campaign %d and status audience_ready", response, id)
	}
	if !sameJSON(t, string(response.Rule), sampleBriefRule) {
		t.Fatalf("rule = %s, want JSON equal to the sample rule", response.Rule)
	}
	if response.UnsupportedCriteria == nil || len(response.UnsupportedCriteria) != 0 {
		t.Fatalf("unsupported_criteria = %#v, want an empty array", response.UnsupportedCriteria)
	}
	if raw := rawField(t, recorder, "unsupported_criteria"); strings.ReplaceAll(raw, " ", "") != "[]" {
		t.Fatalf("unsupported_criteria in the body = %s, want []", raw)
	}

	row := readCampaignRow(t, database.Pool, id)
	if row.Status != "audience_ready" || row.Rule == nil || !sameJSON(t, *row.Rule, sampleBriefRule) {
		t.Fatalf("row = %+v, want audience_ready with the sample rule", row)
	}
	if row.Criteria == nil || !sameJSON(t, *row.Criteria, `[]`) {
		t.Fatalf("row criteria = %v, want []", row.Criteria)
	}
	if row.Matched == nil || row.SMS == nil || row.Email == nil ||
		(segment.Counts{Matched: *row.Matched, SMSEligible: *row.SMS, EmailEligible: *row.Email}) != want {
		t.Fatalf("row counts = (%v, %v, %v), want %+v", row.Matched, row.SMS, row.Email, want)
	}
}

func TestSegmentGenerationWithTheValidMockScenarioMatchesTheReferenceQuery(t *testing.T) {
	database := seededDatabase(t)
	id := insertCampaign(t, database.Pool, sampleBrief)
	router := newTestRouter(database.Pool,
		realSegmenter(database.Pool, mock.New(mock.ScenarioValid), nil), llm.ModeMock, nil)

	recorder := postSegment(router, idText(id), "")
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body %s", recorder.Code, recorder.Body.String())
	}
	var response segmentResponse
	decodeStrict(t, recorder, &response)
	want := referenceCounts(t, database.Pool, seedtest.SampleBriefAudienceSQL)
	got := segment.Counts{Matched: response.Matched, SMSEligible: response.SMSEligible, EmailEligible: response.EmailEligible}
	if want.Matched == 0 || got != want {
		t.Fatalf("counts = %+v, want %+v (non-empty) from the reference query", got, want)
	}
}

func TestSegmentGenerationWarnsWhenOnlyTheNegationGuardRejectsTheRepair(t *testing.T) {
	const (
		rule    = `{"all": [{"attribute": "city", "op": "eq", "value": "İstanbul"}]}`
		unknown = `{"all": [{"attribute": "city", "op": "eq", "value": "Atlantis"}]}`
		warning = "Brief'teki olumsuzluk kurala yansımamış olabilir."
	)
	database := seededDatabase(t)

	t.Run("only the guard", func(t *testing.T) {
		id := insertCampaign(t, database.Pool, sampleBrief)
		text := proposalText(segment.OutcomeRule, rule)
		client := mock.Scripted(scriptedAnswer(text), scriptedAnswer(text))
		router := newTestRouter(database.Pool, realSegmenter(database.Pool, client, nil), llm.ModeMock, nil)

		recorder := postSegment(router, idText(id), "")
		if recorder.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200; body %s", recorder.Code, recorder.Body.String())
		}
		var response segmentResponse
		decodeStrict(t, recorder, &response)
		if len(response.UnsupportedCriteria) != 1 || response.UnsupportedCriteria[0] != warning {
			t.Fatalf("unsupported_criteria = %q, want only the warning", response.UnsupportedCriteria)
		}
		row := readCampaignRow(t, database.Pool, id)
		if row.Status != "audience_ready" || row.Rule == nil || !sameJSON(t, *row.Rule, rule) {
			t.Fatalf("row = %+v, want audience_ready with the rule", row)
		}
		if row.Criteria == nil || !sameJSON(t, *row.Criteria, `["`+warning+`"]`) {
			t.Fatalf("row criteria = %v, want the stored warning", row.Criteria)
		}
	})

	t.Run("a real validation error", func(t *testing.T) {
		id := insertCampaign(t, database.Pool, sampleBrief)
		client := mock.Scripted(
			scriptedAnswer(proposalText(segment.OutcomeRule, rule)),
			scriptedAnswer(proposalText(segment.OutcomeRule, unknown)),
		)
		router := newTestRouter(database.Pool, realSegmenter(database.Pool, client, nil), llm.ModeMock, nil)

		recorder := postSegment(router, idText(id), "")
		if recorder.Code != http.StatusUnprocessableEntity || !strings.Contains(recorder.Body.String(), segment.CodeUnknownCity) ||
			strings.Contains(recorder.Body.String(), warning) {
			t.Fatalf("response = %d %s, want 422 with %s only", recorder.Code, recorder.Body.String(), segment.CodeUnknownCity)
		}
		if row := readCampaignRow(t, database.Pool, id); row.Status != "draft" || row.Rule != nil {
			t.Fatalf("row = %+v, want an unchanged draft", row)
		}
	})
}

func TestSegmentGenerationRegeneratesFromAudienceReady(t *testing.T) {
	database := seededDatabase(t)
	id := insertCampaign(t, database.Pool, "Ankara ve İzmir'deki kullanıcılara kampanya gönder.")
	secondRule := `{"any": [{"attribute": "city", "op": "in", "values": ["Ankara", "İzmir"]}]}`
	client := mock.Scripted(
		scriptedAnswer(proposalText(segment.OutcomeRule, sampleBriefRule, "birinci kriter")),
		scriptedAnswer(proposalText(segment.OutcomeRule, secondRule)),
	)
	router := newTestRouter(database.Pool, realSegmenter(database.Pool, client, nil), llm.ModeMock, nil)

	first := postSegment(router, idText(id), "")
	second := postSegment(router, idText(id), "")
	if first.Code != http.StatusOK || second.Code != http.StatusOK {
		t.Fatalf("statuses = %d, %d, want 200 twice; second body %s", first.Code, second.Code, second.Body.String())
	}
	var firstResponse, secondResponse segmentResponse
	decodeStrict(t, first, &firstResponse)
	decodeStrict(t, second, &secondResponse)

	secondReference := referenceCounts(t, database.Pool,
		`SELECT u.id, u.sms_opt_in AND u.phone IS NOT NULL, u.email_opt_in AND u.email IS NOT NULL
		 FROM users u WHERE u.city IN ('Ankara', 'İzmir')`)
	gotSecond := segment.Counts{
		Matched: secondResponse.Matched, SMSEligible: secondResponse.SMSEligible, EmailEligible: secondResponse.EmailEligible,
	}
	if gotSecond != secondReference || secondReference.Matched == 0 {
		t.Fatalf("second counts = %+v, want %+v (non-empty)", gotSecond, secondReference)
	}
	if firstResponse.Matched == secondResponse.Matched {
		t.Fatalf("both responses count %d; the regeneration would prove nothing", firstResponse.Matched)
	}
	if secondResponse.Status != "audience_ready" || !sameJSON(t, string(secondResponse.Rule), secondRule) {
		t.Fatalf("second response = %+v, want audience_ready with the second rule", secondResponse)
	}
	if len(firstResponse.UnsupportedCriteria) != 1 || len(secondResponse.UnsupportedCriteria) != 0 {
		t.Fatalf("criteria = %q then %q, want one then none", firstResponse.UnsupportedCriteria, secondResponse.UnsupportedCriteria)
	}

	row := readCampaignRow(t, database.Pool, id)
	if row.Status != "audience_ready" || row.Rule == nil || !sameJSON(t, *row.Rule, secondRule) {
		t.Fatalf("row = %+v, want the second rule", row)
	}
	if row.Criteria == nil || !sameJSON(t, *row.Criteria, `[]`) {
		t.Fatalf("row criteria = %v, want [] after regeneration", row.Criteria)
	}
	if row.Matched == nil || *row.Matched != secondReference.Matched {
		t.Fatalf("row matched = %v, want %d", row.Matched, secondReference.Matched)
	}
}

func TestSegmentGenerationOfMissingCampaignIs404WithoutCallingTheSegmenter(t *testing.T) {
	database := storetest.NewDB(t)
	insertCampaign(t, database.Pool, sampleBrief)
	segmenter := &fakeSegmenter{}
	router := newTestRouter(database.Pool, segmenter, llm.ModeMock, nil)

	for _, id := range []string{"999999", "abc", "0", "-1", "9223372036854775808", "1.5"} {
		t.Run(fmt.Sprintf("id %q", id), func(t *testing.T) {
			requireError(t, postSegment(router, id, ""), http.StatusNotFound, "campaign_not_found")
		})
	}
	if got := segmenter.callCount(); got != 0 {
		t.Fatalf("segmenter was called %d times, want 0", got)
	}
}

type failureCase struct {
	name      string
	scenario  string
	segmenter func(pool *pgxpool.Pool) Segmenter
	status    int
	code      string
	check     func(t *testing.T, recorder *httptest.ResponseRecorder)
}

func mockSegmenter(scenario mock.Scenario) func(*pgxpool.Pool) Segmenter {
	return func(pool *pgxpool.Pool) Segmenter {
		return realSegmenter(pool, mock.New(scenario), nil)
	}
}

func scriptedSegmenter(text string) func(*pgxpool.Pool) Segmenter {
	return func(pool *pgxpool.Pool) Segmenter {
		return realSegmenter(pool, mock.Scripted(scriptedAnswer(text), scriptedAnswer(text)), nil)
	}
}

func failingSegmenter(err error) func(*pgxpool.Pool) Segmenter {
	return func(*pgxpool.Pool) Segmenter { return &fakeSegmenter{err: err} }
}

const leakMarker = "UPSTREAM-TEXT-MARKER-5d1e"

func failureCases() []failureCase {
	invalidCheck := func(wantCodes ...string) func(*testing.T, *httptest.ResponseRecorder) {
		return func(t *testing.T, recorder *httptest.ResponseRecorder) {
			var response segmentInvalidResponse
			decodeStrict(t, recorder, &response)
			if len(response.Errors) == 0 {
				t.Fatalf("body %s has no errors", recorder.Body.String())
			}
			for _, reported := range response.Errors {
				if reported.Path == "" || reported.Code == "" || reported.Message == "" {
					t.Fatalf("error %+v has an empty field", reported)
				}
			}
			for _, code := range wantCodes {
				found := false
				for _, reported := range response.Errors {
					found = found || reported.Code == code
				}
				if !found {
					t.Fatalf("errors %+v hold no %s", response.Errors, code)
				}
			}
		}
	}
	needsCheck := func(reason string, minimumCriteria int) func(*testing.T, *httptest.ResponseRecorder) {
		return func(t *testing.T, recorder *httptest.ResponseRecorder) {
			var response needsCriteriaResponse
			decodeStrict(t, recorder, &response)
			if response.Reason != reason {
				t.Fatalf("reason = %q, want %q", response.Reason, reason)
			}
			if response.UnsupportedCriteria == nil || len(response.UnsupportedCriteria) < minimumCriteria {
				t.Fatalf("unsupported_criteria = %#v, want a non-nil array of at least %d", response.UnsupportedCriteria, minimumCriteria)
			}
			if raw := rawField(t, recorder, "unsupported_criteria"); raw == "null" {
				t.Fatal("unsupported_criteria is null, want an array")
			}
		}
	}
	noLeak := func(t *testing.T, recorder *httptest.ResponseRecorder) {
		if strings.Contains(recorder.Body.String(), leakMarker) {
			t.Fatalf("body %s holds the upstream error text", recorder.Body.String())
		}
	}
	fakeInvalid := &segmentgen.ErrInvalid{Errors: []segment.Error{
		{Path: "$.all[0]", Code: segment.CodeUnknownNode, Message: "node is not a group or condition"},
		{Path: "proposal.sql", Code: segment.CodeUnknownKey, Message: "unknown key"},
	}}

	return []failureCase{
		{"mock malformed", "malformed", mockSegmenter(mock.ScenarioValid), 422, "segment_invalid", func(t *testing.T, recorder *httptest.ResponseRecorder) {
			var response segmentInvalidResponse
			decodeStrict(t, recorder, &response)
			if len(response.Errors) != 1 || response.Errors[0].Path != "proposal" || response.Errors[0].Code != segment.CodeInvalidJSON {
				t.Fatalf("errors = %+v, want one proposal invalid_json", response.Errors)
			}
		}},
		{"mock unknown_field", "unknown_field", mockSegmenter(mock.ScenarioValid), 422, "segment_invalid", invalidCheck(segment.CodeUnknownAttribute)},
		{"mock unknown_city", "unknown_city", mockSegmenter(mock.ScenarioValid), 422, "segment_invalid", invalidCheck(segment.CodeUnknownCity)},
		{"mock limit_overflow", "limit_overflow", mockSegmenter(mock.ScenarioValid), 422, "segment_invalid", invalidCheck(segment.CodeOutOfRange)},
		{"mock too_vague", "too_vague", mockSegmenter(mock.ScenarioValid), 422, "brief_needs_criteria", needsCheck(segment.OutcomeTooVague, 1)},
		{"model says everyone", "", scriptedSegmenter(proposalText(segment.OutcomeEveryone, "")), 422, "brief_needs_criteria", needsCheck(segment.OutcomeEveryone, 0)},
		{"model says too_vague without criteria", "", scriptedSegmenter(proposalText(segment.OutcomeTooVague, "")), 422, "brief_needs_criteria", needsCheck(segment.OutcomeTooVague, 0)},
		{"mock refusal", "refusal", mockSegmenter(mock.ScenarioValid), 502, "llm_refusal", nil},
		{"mock max_tokens", "max_tokens", mockSegmenter(mock.ScenarioValid), 502, "llm_max_tokens", nil},
		{"ErrInvalid", "", failingSegmenter(fakeInvalid), 422, "segment_invalid", func(t *testing.T, recorder *httptest.ResponseRecorder) {
			var response segmentInvalidResponse
			decodeStrict(t, recorder, &response)
			if !reflect.DeepEqual(response.Errors, fakeInvalid.Errors) {
				t.Fatalf("errors = %+v, want %+v", response.Errors, fakeInvalid.Errors)
			}
		}},
		{"ErrNeedsCriteria with nil criteria", "", failingSegmenter(&segmentgen.ErrNeedsCriteria{Reason: segment.OutcomeEveryone}), 422, "brief_needs_criteria", needsCheck(segment.OutcomeEveryone, 0)},
		{"ErrRefusal", "", failingSegmenter(segmentgen.ErrRefusal), 502, "llm_refusal", nil},
		{"ErrMaxTokens", "", failingSegmenter(segmentgen.ErrMaxTokens), 502, "llm_max_tokens", nil},
		{"wrapped ErrRefusal", "", failingSegmenter(fmt.Errorf("generate: %w", segmentgen.ErrRefusal)), 502, "llm_refusal", nil},
		{"llm.ErrUnavailable", "", failingSegmenter(llm.ErrUnavailable), 502, "llm_unavailable", nil},
		{"wrapped llm.ErrUnavailable", "", failingSegmenter(fmt.Errorf("claude: %w: %s", llm.ErrUnavailable, leakMarker)), 502, "llm_unavailable", noLeak},
		{"llm.ErrTimeout", "", failingSegmenter(llm.ErrTimeout), 504, "timeout", nil},
		{"wrapped llm.ErrTimeout", "", failingSegmenter(fmt.Errorf("claude: %w", llm.ErrTimeout)), 504, "timeout", nil},
		{"context.DeadlineExceeded", "", failingSegmenter(context.DeadlineExceeded), 504, "timeout", nil},
		{"wrapped context.DeadlineExceeded", "", failingSegmenter(fmt.Errorf("call: %w", context.DeadlineExceeded)), 504, "timeout", nil},
		{"context.Canceled", "", failingSegmenter(context.Canceled), 504, "timeout", nil},
		{"wrapped context.Canceled", "", failingSegmenter(fmt.Errorf("call: %w", context.Canceled)), 504, "timeout", nil},
		{"other error", "", failingSegmenter(errors.New("boom " + leakMarker)), 500, "internal_error", noLeak},
		{"segmentgen.ErrClient", "", failingSegmenter(segmentgen.ErrClient), 500, "internal_error", nil},
		{"wrapped segmentgen.ErrClient", "", failingSegmenter(fmt.Errorf("generate: %w", segmentgen.ErrClient)), 500, "internal_error", nil},
	}
}

func TestSegmentGenerationFailuresMapToStatusesAndLeaveTheCampaignUnchanged(t *testing.T) {
	for _, state := range []string{"draft", "audience_ready"} {
		for _, test := range failureCases() {
			t.Run(state+"/"+test.name, func(t *testing.T) {
				database := databaseWithCities(t, "İstanbul")
				id := insertCampaign(t, database.Pool, sampleBrief)
				if state == "audience_ready" {
					markAudienceReady(t, database.Pool, id)
				}
				before := readCampaignRow(t, database.Pool, id)
				router := newTestRouter(database.Pool, test.segmenter(database.Pool), llm.ModeMock, nil)

				recorder := postSegment(router, idText(id), test.scenario)

				if test.check == nil {
					requireError(t, recorder, test.status, test.code)
				} else {
					if recorder.Code != test.status {
						t.Fatalf("status = %d, want %d; body %s", recorder.Code, test.status, recorder.Body.String())
					}
					var head errorBody
					if err := json.Unmarshal(recorder.Body.Bytes(), &head); err != nil || head.Error != test.code {
						t.Fatalf("error code = %q (%v), want %q; body %s", head.Error, err, test.code, recorder.Body.String())
					}
					test.check(t, recorder)
				}
				if after := readCampaignRow(t, database.Pool, id); !reflect.DeepEqual(after, before) {
					t.Fatalf("campaign changed by a failed generation:\nbefore %+v\nafter  %+v", before, after)
				}
			})
		}
	}
}

func TestSegmentGenerationRejectsUnknownMockScenarioBeforeAnything(t *testing.T) {
	database := storetest.NewDB(t)
	id := insertCampaign(t, database.Pool, sampleBrief)
	segmenter := &fakeSegmenter{}
	router := newTestRouter(database.Pool, segmenter, llm.ModeMock, nil)

	for _, scenario := range []string{"nope", "VALID", "refusal; drop"} {
		for name, target := range map[string]string{"existing campaign": idText(id), "missing campaign": "999999"} {
			t.Run(scenario+"/"+name, func(t *testing.T) {
				requireError(t, postSegment(router, target, scenario), http.StatusBadRequest, "unknown_mock_scenario")
			})
		}
	}
	if got := segmenter.callCount(); got != 0 {
		t.Fatalf("segmenter was called %d times, want 0", got)
	}
	if row := readCampaignRow(t, database.Pool, id); row.Status != "draft" || row.Rule != nil {
		t.Fatalf("campaign changed: %+v", row)
	}
}

func TestSegmentGenerationMockScenarioHeaderAppliesToOneRequest(t *testing.T) {
	database := databaseWithCities(t, "İstanbul")
	id := insertCampaign(t, database.Pool, sampleBrief)
	router := newTestRouter(database.Pool,
		realSegmenter(database.Pool, mock.New(mock.ScenarioValid), nil), llm.ModeMock, nil)

	requireError(t, postSegment(router, idText(id), "refusal"), http.StatusBadGateway, "llm_refusal")
	if row := readCampaignRow(t, database.Pool, id); row.Status != "draft" {
		t.Fatalf("status after a refused generation = %q, want draft", row.Status)
	}

	if recorder := postSegment(router, idText(id), ""); recorder.Code != http.StatusOK {
		t.Fatalf("next request without a header: status = %d, want 200 from the default scenario; body %s",
			recorder.Code, recorder.Body.String())
	}
	afterSuccess := readCampaignRow(t, database.Pool, id)
	if afterSuccess.Status != "audience_ready" {
		t.Fatalf("status = %q, want audience_ready", afterSuccess.Status)
	}

	requireError(t, postSegment(router, idText(id), "max_tokens"), http.StatusBadGateway, "llm_max_tokens")
	if row := readCampaignRow(t, database.Pool, id); !reflect.DeepEqual(row, afterSuccess) {
		t.Fatalf("a failed regeneration changed the campaign: %+v -> %+v", afterSuccess, row)
	}
	if recorder := postSegment(router, idText(id), ""); recorder.Code != http.StatusOK {
		t.Fatalf("request after the failure: status = %d, want 200; body %s", recorder.Code, recorder.Body.String())
	}
}

func TestSegmentGenerationHeaderOverridesTheConfiguredDefault(t *testing.T) {
	database := databaseWithCities(t, "İstanbul")
	id := insertCampaign(t, database.Pool, sampleBrief)
	router := newTestRouter(database.Pool,
		realSegmenter(database.Pool, mock.New(mock.ScenarioTooVague), nil), llm.ModeMock, nil)

	requireTooVague := func() {
		t.Helper()
		recorder := postSegment(router, idText(id), "")
		if recorder.Code != http.StatusUnprocessableEntity {
			t.Fatalf("status = %d, want 422; body %s", recorder.Code, recorder.Body.String())
		}
		var response needsCriteriaResponse
		decodeStrict(t, recorder, &response)
		if response.Error != "brief_needs_criteria" || response.Reason != segment.OutcomeTooVague {
			t.Fatalf("response = %+v, want error brief_needs_criteria and reason %q", response, segment.OutcomeTooVague)
		}
	}

	requireTooVague()
	if recorder := postSegment(router, idText(id), "valid"); recorder.Code != http.StatusOK {
		t.Fatalf("with header valid: status = %d, want 200; body %s", recorder.Code, recorder.Body.String())
	}
	requireTooVague()
}

func TestSegmentGenerationGivesTheSegmenterTheBriefAndAMinuteAtMost(t *testing.T) {
	database := databaseWithCities(t, "İstanbul")
	brief := "İzmir'deki\nkullanıcılar,\tşğüöçı"
	id := insertCampaign(t, database.Pool, brief)
	segmenter := &fakeSegmenter{inner: realSegmenter(database.Pool, mock.New(mock.ScenarioValid), nil)}
	router := newTestRouter(database.Pool, segmenter, llm.ModeMock, nil)

	started := time.Now()
	if recorder := postSegment(router, idText(id), ""); recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body %s", recorder.Code, recorder.Body.String())
	}
	call := segmenter.callAt(t, 0)
	if call.campaignID != id || call.brief != brief {
		t.Fatalf("segmenter got (%d, %q), want (%d, %q)", call.campaignID, call.brief, id, brief)
	}
	deadline, ok := call.ctx.Deadline()
	if !ok {
		t.Fatal("the segmenter context has no deadline")
	}
	if remaining := deadline.Sub(started); remaining <= 0 || remaining > 60*time.Second+time.Second {
		t.Fatalf("deadline is %v after the request started, want within 60s", remaining)
	}
	if untilDeadline := time.Until(deadline); untilDeadline > 60*time.Second {
		t.Fatalf("deadline is %v away, want at most 60s", untilDeadline)
	}
}
