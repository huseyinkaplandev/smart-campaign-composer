package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"smart-campaign-composer/backend/internal/llm"
	"smart-campaign-composer/backend/internal/seed"
	"smart-campaign-composer/backend/internal/segmentgen"
	"smart-campaign-composer/backend/internal/store/storetest"
)

const (
	modelUnderTest = "model-under-test"

	sampleBrief = "İstanbul'da son 30 günde sepete ürün ekleyip alışveriş yapmayan kullanıcılara kampanya gönder."

	previousRule = `{"all": [{"attribute": "city", "op": "eq", "value": "Ankara"}]}`
)

type segmentCall struct {
	ctx        context.Context
	campaignID int64
	brief      string
}

// fakeSegmenter records its calls. It answers with inner when set, otherwise
// with result and err.
type fakeSegmenter struct {
	mutex  sync.Mutex
	inner  Segmenter
	result segmentgen.Result
	err    error
	calls  []segmentCall
}

func (f *fakeSegmenter) Generate(ctx context.Context, campaignID int64, brief string) (segmentgen.Result, error) {
	f.mutex.Lock()
	f.calls = append(f.calls, segmentCall{ctx: ctx, campaignID: campaignID, brief: brief})
	inner, result, err := f.inner, f.result, f.err
	f.mutex.Unlock()
	if inner != nil {
		return inner.Generate(ctx, campaignID, brief)
	}
	return result, err
}

func (f *fakeSegmenter) callCount() int {
	f.mutex.Lock()
	defer f.mutex.Unlock()
	return len(f.calls)
}

func (f *fakeSegmenter) callAt(t *testing.T, index int) segmentCall {
	t.Helper()
	f.mutex.Lock()
	defer f.mutex.Unlock()
	if index >= len(f.calls) {
		t.Fatalf("segmenter was called %d times, want a call %d", len(f.calls), index)
	}
	return f.calls[index]
}

func newTestRouter(pool *pgxpool.Pool, segmenter Segmenter, mode llm.Mode, logger *slog.Logger) http.Handler {
	return NewRouter(Dependencies{
		Pool: pool, Segmenter: segmenter, Composer: &fakeComposer{}, LLMMode: mode, Logger: logger,
	})
}

func realSegmenter(pool *pgxpool.Pool, client llm.Client, logger *slog.Logger) Segmenter {
	return segmentgen.New(pool, client, segmentgen.Config{Model: modelUnderTest, RepairModel: "repair-" + modelUnderTest, MaxTokens: 1024}, logger)
}

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func databaseWithCities(t *testing.T, cities ...string) *storetest.DB {
	t.Helper()
	database := storetest.NewDB(t)
	for _, city := range cities {
		if _, err := database.Pool.Exec(context.Background(),
			`INSERT INTO users (first_name, last_name, city) VALUES ('Test', 'User', $1)`, city); err != nil {
			t.Fatalf("insert user in %q: %v", city, err)
		}
	}
	return database
}

func seededDatabase(t *testing.T) *storetest.DB {
	t.Helper()
	database := storetest.NewDB(t)
	if _, err := seed.Run(context.Background(), database.Pool, time.Now()); err != nil {
		t.Fatalf("seed: %v", err)
	}
	return database
}

func insertCampaign(t *testing.T, pool *pgxpool.Pool, brief string) int64 {
	t.Helper()
	var id int64
	if err := pool.QueryRow(context.Background(),
		`INSERT INTO campaigns (brief) VALUES ($1) RETURNING id`, brief).Scan(&id); err != nil {
		t.Fatalf("insert campaign: %v", err)
	}
	return id
}

// markAudienceReady gives the campaign a previous segment, the way an earlier
// successful generation would have left it.
func markAudienceReady(t *testing.T, pool *pgxpool.Pool, id int64) {
	t.Helper()
	if _, err := pool.Exec(context.Background(),
		`UPDATE campaigns SET status = 'audience_ready', segment_rule = $2::jsonb,
		        unsupported_criteria = '["eski kriter"]'::jsonb,
		        matched_count = 11, sms_eligible_count = 7, email_eligible_count = 5
		 WHERE id = $1`, id, previousRule); err != nil {
		t.Fatalf("mark audience_ready: %v", err)
	}
}

type campaignRow struct {
	Brief     string
	Status    string
	Rule      *string
	Criteria  *string
	Matched   *int64
	SMS       *int64
	Email     *int64
	UpdatedAt string
}

func readCampaignRow(t *testing.T, pool *pgxpool.Pool, id int64) campaignRow {
	t.Helper()
	var current campaignRow
	err := pool.QueryRow(context.Background(),
		`SELECT brief, status, segment_rule::text, unsupported_criteria::text, matched_count,
		        sms_eligible_count, email_eligible_count, updated_at::text
		 FROM campaigns WHERE id = $1`, id).
		Scan(&current.Brief, &current.Status, &current.Rule, &current.Criteria, &current.Matched,
			&current.SMS, &current.Email, &current.UpdatedAt)
	if err != nil {
		t.Fatalf("read campaign %d: %v", id, err)
	}
	return current
}

func countCampaigns(t *testing.T, pool *pgxpool.Pool) int {
	t.Helper()
	var count int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM campaigns`).Scan(&count); err != nil {
		t.Fatalf("count campaigns: %v", err)
	}
	return count
}

func sendRequest(router http.Handler, method, target, body string, headers map[string]string) *httptest.ResponseRecorder {
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	request := httptest.NewRequest(method, target, reader)
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	for name, value := range headers {
		request.Header.Set(name, value)
	}
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	return recorder
}

func postCampaign(router http.Handler, body string) *httptest.ResponseRecorder {
	return sendRequest(router, http.MethodPost, "/api/campaigns", body, nil)
}

// postSegment sends the segment request; scenario "" sends no header.
func postSegment(router http.Handler, id, scenario string) *httptest.ResponseRecorder {
	headers := map[string]string{}
	if scenario != "" {
		headers[mockScenarioHeader] = scenario
	}
	return sendRequest(router, http.MethodPost, "/api/campaigns/"+id+"/segment", "", headers)
}

type errorBody struct {
	Error string `json:"error"`
}

func requireError(t *testing.T, recorder *httptest.ResponseRecorder, wantStatus int, wantCode string) {
	t.Helper()
	if recorder.Code != wantStatus {
		t.Fatalf("status = %d, want %d; body %s", recorder.Code, wantStatus, recorder.Body.String())
	}
	var body errorBody
	decodeStrict(t, recorder, &body)
	if body.Error != wantCode {
		t.Fatalf("error code = %q, want %q; body %s", body.Error, wantCode, recorder.Body.String())
	}
}

func jsonBody(t *testing.T, brief string) string {
	t.Helper()
	encoded, err := json.Marshal(map[string]string{"brief": brief})
	if err != nil {
		t.Fatalf("encode body: %v", err)
	}
	return string(encoded)
}
