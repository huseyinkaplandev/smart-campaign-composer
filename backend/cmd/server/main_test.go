package main

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"smart-campaign-composer/backend/internal/llm"
	"smart-campaign-composer/backend/internal/llm/mock"
	"smart-campaign-composer/backend/internal/seed"
	"smart-campaign-composer/backend/internal/store/storetest"
)

func testLLMConfig(scenario mock.Scenario) llmConfig {
	return llmConfig{
		Mode: llm.ModeMock, MockScenario: scenario,
		SegmentModel: "test-model", ContentModel: "test-content-model", RepairModel: "test-repair-model", MaxTokens: 1024,
	}
}

func seededHandler(t *testing.T, scenario mock.Scenario) http.Handler {
	t.Helper()
	database := storetest.NewDB(t)
	if _, err := seed.Run(context.Background(), database.Pool, time.Now()); err != nil {
		t.Fatalf("seed: %v", err)
	}
	return newAPIHandler(database.Pool, testLLMConfig(scenario), slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func post(handler http.Handler, target, body string, headers map[string]string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodPost, target, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	for name, value := range headers {
		request.Header.Set(name, value)
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	return recorder
}

func createCampaign(t *testing.T, handler http.Handler) int64 {
	t.Helper()
	body, err := json.Marshal(map[string]string{
		"brief": "İstanbul'da son 30 günde sepete ürün ekleyip alışveriş yapmayan kullanıcılara kampanya gönder.",
	})
	if err != nil {
		t.Fatalf("encode brief: %v", err)
	}
	recorder := post(handler, "/api/campaigns", string(body), nil)
	if recorder.Code != http.StatusCreated {
		t.Fatalf("create status = %d, want 201; body %s", recorder.Code, recorder.Body.String())
	}
	var created struct {
		ID     int64  `json:"id"`
		Status string `json:"status"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &created); err != nil || created.ID <= 0 || created.Status != "draft" {
		t.Fatalf("create body = %s, want a positive id and status draft (%v)", recorder.Body.String(), err)
	}
	return created.ID
}

func errorCodeOf(t *testing.T, recorder *httptest.ResponseRecorder) string {
	t.Helper()
	var body struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatalf("body %q is not JSON: %v", recorder.Body.String(), err)
	}
	return body.Error
}

func TestAPIHandlerServesSegmentCountWithPool(t *testing.T) {
	handler := seededHandler(t, mock.ScenarioValid)

	body := `{"all": [{"attribute": "city", "op": "eq", "value": "İzmir"}]}`
	recorder := post(handler, "/api/segments/count", body, nil)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body %s", recorder.Code, recorder.Body.String())
	}

	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("readyz status = %d, want 200; body %s", recorder.Code, recorder.Body.String())
	}
}

func TestAPIHandlerGeneratesASegmentInMockMode(t *testing.T) {
	handler := seededHandler(t, mock.ScenarioValid)
	id := createCampaign(t, handler)

	recorder := post(handler, "/api/campaigns/"+strconv.FormatInt(id, 10)+"/segment", "", nil)
	if recorder.Code != http.StatusOK {
		t.Fatalf("segment status = %d, want 200; body %s", recorder.Code, recorder.Body.String())
	}
	var response struct {
		CampaignID int64           `json:"campaign_id"`
		Status     string          `json:"status"`
		Rule       json.RawMessage `json:"rule"`
		Matched    int64           `json:"matched"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode body %q: %v", recorder.Body.String(), err)
	}
	if response.CampaignID != id || response.Status != "audience_ready" {
		t.Fatalf("response = %+v, want campaign %d and status audience_ready", response, id)
	}
	if response.Matched <= 0 {
		t.Fatalf("matched = %d, want > 0 for the sample brief on the seeded data", response.Matched)
	}
	if len(response.Rule) == 0 || string(response.Rule) == "null" {
		t.Fatalf("rule = %s, want the generated rule", response.Rule)
	}
}

func TestAPIHandlerGeneratesAndServesContentInMockMode(t *testing.T) {
	handler := seededHandler(t, mock.ScenarioValid)
	target := "/api/campaigns/" + strconv.FormatInt(createCampaign(t, handler), 10)

	for _, step := range []string{"/segment", "/content"} {
		if recorder := post(handler, target+step, "", nil); recorder.Code != http.StatusOK {
			t.Fatalf("%s status = %d, want 200; body %s", step, recorder.Code, recorder.Body.String())
		}
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, target, nil))
	var response struct {
		Status  string `json:"status"`
		Content struct {
			SMS   struct{ Body string }
			Email struct{ Subject, Preheader, Body string }
		} `json:"content"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode body %q: %v", recorder.Body.String(), err)
	}
	content := response.Content
	if recorder.Code != http.StatusOK || response.Status != "content_ready" || content.SMS.Body == "" ||
		content.Email.Subject == "" || content.Email.Preheader == "" || content.Email.Body == "" {
		t.Fatalf("response = %d %s, want the generated content", recorder.Code, recorder.Body.String())
	}
}

func TestAPIHandlerUsesTheConfiguredMockScenario(t *testing.T) {
	handler := seededHandler(t, mock.ScenarioRefusal)
	id := createCampaign(t, handler)

	recorder := post(handler, "/api/campaigns/"+strconv.FormatInt(id, 10)+"/segment", "", nil)
	if recorder.Code != http.StatusBadGateway || errorCodeOf(t, recorder) != "llm_refusal" {
		t.Fatalf("response = %d %s, want 502 llm_refusal from the configured scenario",
			recorder.Code, recorder.Body.String())
	}
}

func TestAPIHandlerReadsTheMockScenarioHeaderInMockMode(t *testing.T) {
	handler := seededHandler(t, mock.ScenarioValid)
	id := createCampaign(t, handler)
	target := "/api/campaigns/" + strconv.FormatInt(id, 10) + "/segment"

	recorder := post(handler, target, "", map[string]string{"X-LLM-Mock-Scenario": "malformed"})
	if recorder.Code != http.StatusUnprocessableEntity || errorCodeOf(t, recorder) != "segment_invalid" {
		t.Fatalf("response with header malformed = %d %s, want 422 segment_invalid",
			recorder.Code, recorder.Body.String())
	}

	recorder = post(handler, target, "", map[string]string{"X-LLM-Mock-Scenario": "nope"})
	if recorder.Code != http.StatusBadRequest || errorCodeOf(t, recorder) != "unknown_mock_scenario" {
		t.Fatalf("response with an unknown scenario = %d %s, want 400 unknown_mock_scenario",
			recorder.Code, recorder.Body.String())
	}
}
