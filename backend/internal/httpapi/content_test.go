package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"smart-campaign-composer/backend/internal/content"
	"smart-campaign-composer/backend/internal/contentgen"
	"smart-campaign-composer/backend/internal/llm"
	"smart-campaign-composer/backend/internal/llm/mock"
	"smart-campaign-composer/backend/internal/segment"
	"smart-campaign-composer/backend/internal/segmentgen"
	"smart-campaign-composer/backend/internal/store/storetest"
)

// fakeComposer records its calls. before runs inside Generate, to change the
// campaign while its content is being generated.
type fakeComposer struct {
	mutex  sync.Mutex
	result content.Content
	err    error
	before func()
	briefs []string
	ctx    context.Context
}

func (f *fakeComposer) Generate(ctx context.Context, _ int64, brief string) (content.Content, error) {
	f.mutex.Lock()
	defer f.mutex.Unlock()
	f.briefs, f.ctx = append(f.briefs, brief), ctx
	if f.before != nil {
		f.before()
	}
	return f.result, f.err
}

func newContentRouter(pool *pgxpool.Pool, composer Composer, mode llm.Mode, logger *slog.Logger) http.Handler {
	return NewRouter(Dependencies{
		Pool: pool, Segmenter: realSegmenter(pool, mock.New(mock.ScenarioValid), logger),
		Composer: composer, LLMMode: mode, Logger: logger,
	})
}

func realComposer(pool *pgxpool.Pool, client llm.Client, logger *slog.Logger) Composer {
	return contentgen.New(pool, client,
		contentgen.Config{Model: modelUnderTest, RepairModel: "repair-" + modelUnderTest, MaxTokens: 1024}, logger)
}

func sampleContent(marker string) content.Content {
	return content.Content{
		SMS:   content.SMS{Body: "Merhaba {{first_name}} " + marker},
		Email: content.Email{Subject: "Konu " + marker, Preheader: "Ön başlık", Body: "Gövde\nmetni"},
	}
}

func contentText(t *testing.T, value content.Content) string {
	t.Helper()
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	return string(encoded)
}

func postContent(router http.Handler, id, scenario string) *httptest.ResponseRecorder {
	headers := map[string]string{}
	if scenario != "" {
		headers[mockScenarioHeader] = scenario
	}
	return sendRequest(router, http.MethodPost, "/api/campaigns/"+id+"/content", "", headers)
}

func getCampaign(router http.Handler, id string) *httptest.ResponseRecorder {
	return sendRequest(router, http.MethodGet, "/api/campaigns/"+id, "", nil)
}

func markContentReady(t *testing.T, pool *pgxpool.Pool, id int64) {
	t.Helper()
	markAudienceReady(t, pool, id)
	previous := sampleContent("eski")
	if _, err := pool.Exec(context.Background(),
		`INSERT INTO campaign_contents (campaign_id, sms_body, email_subject, email_preheader, email_body)
		 VALUES ($1, $2, $3, $4, $5)`,
		id, previous.SMS.Body, previous.Email.Subject, previous.Email.Preheader, previous.Email.Body); err != nil {
		t.Fatalf("insert content: %v", err)
	}
	if _, err := pool.Exec(context.Background(),
		`UPDATE campaigns SET status = 'content_ready' WHERE id = $1`, id); err != nil {
		t.Fatalf("mark content_ready: %v", err)
	}
}

func inState(t *testing.T, pool *pgxpool.Pool, state, brief string) int64 {
	t.Helper()
	id := insertCampaign(t, pool, brief)
	switch state {
	case "audience_ready":
		markAudienceReady(t, pool, id)
	case "content_ready":
		markContentReady(t, pool, id)
	}
	return id
}

// requireKeys checks the exact keys of a JSON object, in any order.
func requireKeys(t *testing.T, raw string, want ...string) map[string]json.RawMessage {
	t.Helper()
	var fields map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &fields); err != nil {
		t.Fatalf("%q is not a JSON object: %v", raw, err)
	}
	slices.Sort(want)
	if got := slices.Sorted(maps.Keys(fields)); !slices.Equal(got, want) {
		t.Fatalf("keys = %q, want %q", got, want)
	}
	return fields
}

func TestContentGenerationMatchesTheContract(t *testing.T) {
	for _, state := range []string{"audience_ready", "content_ready"} {
		t.Run(state, func(t *testing.T) {
			database := storetest.NewDB(t)
			id := inState(t, database.Pool, state, sampleBrief)
			composer := &fakeComposer{result: sampleContent("yeni")}
			router := newContentRouter(database.Pool, composer, llm.ModeMock, nil)

			started := time.Now()
			recorder := postContent(router, idText(id), "")
			if recorder.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200; body %s", recorder.Code, recorder.Body.String())
			}
			fields := requireKeys(t, recorder.Body.String(), "campaign_id", "status", "sms", "email")
			requireKeys(t, string(fields["sms"]), "body")
			requireKeys(t, string(fields["email"]), "subject", "preheader", "body")
			want := `{"campaign_id":` + idText(id) + `,"status":"content_ready",` +
				strings.TrimPrefix(contentText(t, sampleContent("yeni")), "{")
			if !sameJSON(t, recorder.Body.String(), want) {
				t.Fatalf("body = %s, want %s", recorder.Body.String(), want)
			}

			if !slices.Equal(composer.briefs, []string{sampleBrief}) {
				t.Fatalf("composer briefs = %q, want the stored brief once", composer.briefs)
			}
			deadline, ok := composer.ctx.Deadline()
			if !ok || deadline.After(started.Add(61*time.Second)) {
				t.Fatalf("composer deadline = %v (%v), want one minute at most", deadline, ok)
			}
			read := getCampaign(router, idText(id))
			if rawField(t, read, "status") != `"content_ready"` ||
				!sameJSON(t, rawField(t, read, "content"), contentText(t, sampleContent("yeni"))) {
				t.Fatalf("stored campaign = %s", read.Body.String())
			}
		})
	}
}

func TestContentGenerationWithoutAnAudienceIsAConflict(t *testing.T) {
	database := storetest.NewDB(t)
	id := insertCampaign(t, database.Pool, sampleBrief)
	composer := &fakeComposer{result: sampleContent("x")}
	router := newContentRouter(database.Pool, composer, llm.ModeMock, nil)

	requireError(t, postContent(router, idText(id), ""), http.StatusConflict, "campaign_status_conflict")
	if len(composer.briefs) != 0 {
		t.Fatal("the model was called for a draft")
	}
	if got := readCampaignRow(t, database.Pool, id); got.Status != "draft" {
		t.Fatalf("status = %q, want draft", got.Status)
	}
}

func TestContentGenerationLosesToAStatusChangeDuringTheCall(t *testing.T) {
	database := storetest.NewDB(t)
	id := inState(t, database.Pool, "audience_ready", sampleBrief)
	composer := &fakeComposer{result: sampleContent("x"), before: func() {
		if _, err := database.Pool.Exec(context.Background(),
			`UPDATE campaigns SET status = 'draft' WHERE id = $1`, id); err != nil {
			t.Errorf("change status: %v", err)
		}
	}}
	router := newContentRouter(database.Pool, composer, llm.ModeMock, nil)
	requireError(t, postContent(router, idText(id), ""), http.StatusConflict, "campaign_status_conflict")
	if rawField(t, getCampaign(router, idText(id)), "content") != "null" {
		t.Fatal("content was stored")
	}
}

func TestCampaignEndpointsAnswer404ForUnknownIDs(t *testing.T) {
	database := storetest.NewDB(t)
	composer := &fakeComposer{result: sampleContent("x")}
	router := newContentRouter(database.Pool, composer, llm.ModeMock, nil)
	for _, id := range []string{"1", "0", "-1", "abc", "1.5", "99999999999999999999"} {
		requireError(t, postContent(router, id, ""), http.StatusNotFound, "campaign_not_found")
		requireError(t, getCampaign(router, id), http.StatusNotFound, "campaign_not_found")
	}
	if len(composer.briefs) != 0 {
		t.Fatal("the model was called for a missing campaign")
	}
}

func TestContentFailuresLeaveTheCampaignUnchanged(t *testing.T) {
	tests := []struct {
		name   string
		err    error
		status int
		code   string
	}{
		{"refusal", contentgen.ErrRefusal, 502, "llm_refusal"},
		{"max tokens", contentgen.ErrMaxTokens, 502, "llm_max_tokens"},
		{"unavailable", fmt.Errorf("claude: %w", llm.ErrUnavailable), 502, "llm_unavailable"},
		{"timeout", fmt.Errorf("claude: %w", llm.ErrTimeout), 504, "timeout"},
		{"deadline", context.DeadlineExceeded, 504, "timeout"},
		{"canceled", context.Canceled, 504, "timeout"},
		{"client", contentgen.ErrClient, 500, "internal_error"},
		{"other", errors.New("boom"), 500, "internal_error"},
	}
	for _, state := range []string{"audience_ready", "content_ready"} {
		for _, test := range tests {
			t.Run(state+"/"+test.name, func(t *testing.T) {
				database := storetest.NewDB(t)
				id := inState(t, database.Pool, state, sampleBrief)
				router := newContentRouter(database.Pool, &fakeComposer{err: test.err}, llm.ModeMock, nil)
				before := getCampaign(router, idText(id)).Body.String()
				requireError(t, postContent(router, idText(id), ""), test.status, test.code)
				if after := getCampaign(router, idText(id)).Body.String(); after != before {
					t.Fatalf("campaign changed: before %s, after %s", before, after)
				}
			})
		}
	}
}

func TestInvalidContentIs422WithTheErrorsAndKeepsTheStatus(t *testing.T) {
	scenarios := map[mock.Scenario][2]string{
		mock.ScenarioMalformed:           {"$", "invalid_json"},
		mock.ScenarioContentTooLong:      {"$.sms.body", "too_long"},
		mock.ScenarioEmptyField:          {"$.email.subject", "empty"},
		mock.ScenarioUnknownVariable:     {"$.sms.body", "unknown_variable"},
		mock.ScenarioUnfilledPlaceholder: {"$.email.body", "unfilled_placeholder"},
		mock.ScenarioInventedLink:        {"$.email.body", "unknown_link"},
	}
	for _, state := range []string{"audience_ready", "content_ready"} {
		for scenario, want := range scenarios {
			t.Run(state+"/"+string(scenario), func(t *testing.T) {
				database := storetest.NewDB(t)
				id := inState(t, database.Pool, state, sampleBrief)
				composer := realComposer(database.Pool, mock.New(mock.ScenarioValid), nil)
				router := newContentRouter(database.Pool, composer, llm.ModeMock, nil)
				before := getCampaign(router, idText(id)).Body.String()

				recorder := postContent(router, idText(id), string(scenario))
				if recorder.Code != http.StatusUnprocessableEntity {
					t.Fatalf("status = %d, want 422; body %s", recorder.Code, recorder.Body.String())
				}
				requireKeys(t, recorder.Body.String(), "error", "errors")
				var body segmentInvalidResponse
				decodeStrict(t, recorder, &body)
				if body.Error != "content_invalid" || len(body.Errors) != 1 ||
					body.Errors[0].Path != want[0] || body.Errors[0].Code != want[1] || body.Errors[0].Message == "" {
					t.Fatalf("body = %s, want content_invalid with %v", recorder.Body.String(), want)
				}
				if after := getCampaign(router, idText(id)).Body.String(); after != before {
					t.Fatalf("campaign changed: before %s, after %s", before, after)
				}
				var calls int
				if err := database.Pool.QueryRow(context.Background(),
					`SELECT count(*) FROM llm_calls WHERE campaign_id = $1 AND kind = 'content'`, id).Scan(&calls); err != nil {
					t.Fatalf("count llm_calls: %v", err)
				}
				if calls != 2 {
					t.Fatalf("llm_calls = %d, want 2 (one repair)", calls)
				}
			})
		}
	}
}

func TestContentIsRepairedOnce(t *testing.T) {
	database := storetest.NewDB(t)
	id := inState(t, database.Pool, "audience_ready", sampleBrief)
	client := mock.Scripted(scriptedAnswer("not JSON"), scriptedAnswer(contentText(t, sampleContent("tamir"))))
	router := newContentRouter(database.Pool, realComposer(database.Pool, client, nil), llm.ModeMock, nil)
	recorder := postContent(router, idText(id), "")
	if recorder.Code != http.StatusOK || rawField(t, recorder, "status") != `"content_ready"` {
		t.Fatalf("status = %d; body %s", recorder.Code, recorder.Body.String())
	}
	if requests := client.Requests(); len(requests) != 2 || requests[1].Model != "repair-"+modelUnderTest {
		t.Fatalf("requests = %d, want a repair with the repair model", len(requests))
	}
}

func TestUnknownMockScenarioIsRejectedBeforeContentIsGenerated(t *testing.T) {
	database := storetest.NewDB(t)
	id := inState(t, database.Pool, "audience_ready", sampleBrief)
	composer := &fakeComposer{result: sampleContent("x")}
	router := newContentRouter(database.Pool, composer, llm.ModeMock, nil)
	requireError(t, postContent(router, idText(id), "nope"), http.StatusBadRequest, "unknown_mock_scenario")
	if len(composer.briefs) != 0 {
		t.Fatal("the model was called")
	}
}

func TestSegmentInContentReadyDeletesTheContent(t *testing.T) {
	database := databaseWithCities(t, "İstanbul")
	id := inState(t, database.Pool, "content_ready", sampleBrief)
	router := newContentRouter(database.Pool, &fakeComposer{}, llm.ModeMock, nil)

	recorder := postSegment(router, idText(id), "")
	if recorder.Code != http.StatusOK || rawField(t, recorder, "status") != `"audience_ready"` {
		t.Fatalf("status = %d; body %s", recorder.Code, recorder.Body.String())
	}
	read := getCampaign(router, idText(id))
	if rawField(t, read, "status") != `"audience_ready"` || rawField(t, read, "content") != "null" {
		t.Fatalf("campaign = %s, want audience_ready without content", read.Body.String())
	}
	var rows int
	if err := database.Pool.QueryRow(context.Background(), `SELECT count(*) FROM campaign_contents`).Scan(&rows); err != nil {
		t.Fatalf("count: %v", err)
	}
	if rows != 0 {
		t.Fatalf("campaign_contents rows = %d, want 0", rows)
	}
}

func TestFailedSegmentInContentReadyKeepsTheContent(t *testing.T) {
	database := databaseWithCities(t, "İstanbul")
	id := inState(t, database.Pool, "content_ready", sampleBrief)
	router := newContentRouter(database.Pool, &fakeComposer{}, llm.ModeMock, nil)
	before := getCampaign(router, idText(id)).Body.String()
	for scenario, want := range map[mock.Scenario]int{
		mock.ScenarioUnknownField: 422, mock.ScenarioTooVague: 422, mock.ScenarioRefusal: 502,
	} {
		if recorder := postSegment(router, idText(id), string(scenario)); recorder.Code != want {
			t.Fatalf("%s: status = %d, want %d", scenario, recorder.Code, want)
		}
		if after := getCampaign(router, idText(id)).Body.String(); after != before {
			t.Fatalf("%s: campaign changed: before %s, after %s", scenario, before, after)
		}
	}
}

func TestGetCampaignMatchesTheContractInEveryState(t *testing.T) {
	const brief = "Brief\nikinci satır <b>ş</b>"
	encodedBrief, err := json.Marshal(brief)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	empty := `"rule":null,"unsupported_criteria":[],"matched":null,"sms_eligible":null,"email_eligible":null`
	audience := `"rule":` + previousRule +
		`,"unsupported_criteria":["eski kriter"],"matched":11,"sms_eligible":7,"email_eligible":5`
	tests := []struct{ state, segment, content string }{
		{"draft", empty, "null"},
		{"audience_ready", audience, "null"},
		{"content_ready", audience, contentText(t, sampleContent("eski"))},
	}
	for _, test := range tests {
		t.Run(test.state, func(t *testing.T) {
			database := storetest.NewDB(t)
			id := inState(t, database.Pool, test.state, brief)
			recorder := getCampaign(newContentRouter(database.Pool, &fakeComposer{}, llm.ModeMock, nil), idText(id))
			if recorder.Code != http.StatusOK || recorder.Header().Get("Content-Type") != "application/json" {
				t.Fatalf("status = %d, type %q", recorder.Code, recorder.Header().Get("Content-Type"))
			}
			requireKeys(t, recorder.Body.String(), "id", "brief", "status", "rule", "unsupported_criteria",
				"matched", "sms_eligible", "email_eligible", "content", "delivery")
			want := `{"id":` + idText(id) + `,"brief":` + string(encodedBrief) + `,"status":"` + test.state + `",` +
				test.segment + `,"content":` + test.content + `,"delivery":null}`
			if !sameJSON(t, recorder.Body.String(), want) {
				t.Fatalf("body = %s, want %s", recorder.Body.String(), want)
			}
		})
	}
}

func TestGetCampaignHeldUpByTheDatabaseIsAnInternalError(t *testing.T) {
	database := storetest.NewDB(t)
	id := insertCampaign(t, database.Pool, sampleBrief)
	router := newContentRouter(database.Pool, &fakeComposer{}, llm.ModeMock, nil)
	for name, request := range map[string]*http.Request{
		"read":   httptest.NewRequest(http.MethodGet, "/api/campaigns/"+idText(id), nil),
		"create": httptest.NewRequest(http.MethodPost, "/api/campaigns", strings.NewReader(`{"brief":"x"}`)),
	} {
		ctx, cancel := context.WithCancel(request.Context())
		cancel()
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, request.WithContext(ctx))
		t.Run(name, func(t *testing.T) {
			requireError(t, recorder, http.StatusInternalServerError, "internal_error")
		})
	}
}

// A segment generated with the same brief must not see content scenarios, and
// the other way round, so one header works for a whole flow.
func TestOneScenarioHeaderServesBothEndpoints(t *testing.T) {
	database := databaseWithCities(t, "İstanbul")
	id := insertCampaign(t, database.Pool, sampleBrief)
	client := mock.New(mock.ScenarioValid)
	router := newContentRouter(database.Pool, realComposer(database.Pool, client, nil), llm.ModeMock, nil)
	if recorder := postSegment(router, idText(id), string(mock.ScenarioInventedLink)); recorder.Code != http.StatusOK {
		t.Fatalf("segment status = %d; body %s", recorder.Code, recorder.Body.String())
	}
	if recorder := postContent(router, idText(id), string(mock.ScenarioUnknownCity)); recorder.Code != http.StatusOK {
		t.Fatalf("content status = %d; body %s", recorder.Code, recorder.Body.String())
	}
}

func TestValidationErrorsAreNeverNull(t *testing.T) {
	tests := []struct {
		name     string
		endpoint string
		err      error
		code     string
	}{
		{"segment nil errors", "segment", &segmentgen.ErrInvalid{}, "segment_invalid"},
		{"segment empty errors", "segment", &segmentgen.ErrInvalid{Errors: []segment.Error{}}, "segment_invalid"},
		{"segment wrapped nil errors", "segment", fmt.Errorf("generate: %w", &segmentgen.ErrInvalid{}), "segment_invalid"},
		{
			"segment wrapped empty errors", "segment",
			fmt.Errorf("generate: %w", &segmentgen.ErrInvalid{Errors: []segment.Error{}}), "segment_invalid",
		},
		{"content nil errors", "content", &contentgen.ErrInvalid{}, "content_invalid"},
		{"content wrapped nil errors", "content", fmt.Errorf("generate: %w", &contentgen.ErrInvalid{}), "content_invalid"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			database := storetest.NewDB(t)
			id := insertCampaign(t, database.Pool, sampleBrief)
			var recorder *httptest.ResponseRecorder
			switch test.endpoint {
			case "segment":
				router := newTestRouter(database.Pool, &fakeSegmenter{err: test.err}, llm.ModeMock, nil)
				recorder = postSegment(router, idText(id), "")
			case "content":
				markAudienceReady(t, database.Pool, id)
				router := newContentRouter(database.Pool, &fakeComposer{err: test.err}, llm.ModeMock, nil)
				recorder = postContent(router, idText(id), "")
			default:
				t.Fatalf("unknown endpoint %q", test.endpoint)
			}
			if recorder.Code != http.StatusUnprocessableEntity {
				t.Fatalf("status = %d, want 422; body %s", recorder.Code, recorder.Body.String())
			}
			requireKeys(t, recorder.Body.String(), "error", "errors")
			if got := rawField(t, recorder, "error"); got != `"`+test.code+`"` {
				t.Fatalf("error = %s, want %q; body %s", got, test.code, recorder.Body.String())
			}
			if got := rawField(t, recorder, "errors"); got != "[]" {
				t.Fatalf("errors = %s, want []; body %s", got, recorder.Body.String())
			}
		})
	}
}

func TestContentRowsHoldOnlyValidatedContent(t *testing.T) {
	database := storetest.NewDB(t)
	id := inState(t, database.Pool, "audience_ready", sampleBrief)
	invalid := sampleContent("https://evil.example.com")
	router := newContentRouter(database.Pool, &fakeComposer{result: invalid}, llm.ModeMock, nil)
	requireError(t, postContent(router, idText(id), ""), http.StatusInternalServerError, "internal_error")
	read := getCampaign(router, idText(id))
	if rawField(t, read, "content") != "null" || rawField(t, read, "status") != `"audience_ready"` {
		t.Fatalf("campaign = %s", read.Body.String())
	}
}
