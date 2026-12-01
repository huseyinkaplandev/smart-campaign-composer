package main

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"smart-campaign-composer/backend/internal/seed"
	"smart-campaign-composer/backend/internal/store/storetest"
)

func TestAPIHandlerServesSegmentCountWithPool(t *testing.T) {
	database := storetest.NewDB(t)
	if _, err := seed.Run(context.Background(), database.Pool, time.Now()); err != nil {
		t.Fatalf("seed: %v", err)
	}
	handler := newAPIHandler(database.Pool, slog.New(slog.NewTextHandler(io.Discard, nil)))

	body := `{"all": [{"attribute": "city", "op": "eq", "value": "İzmir"}]}`
	request := httptest.NewRequest(http.MethodPost, "/api/segments/count", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body %s", recorder.Code, recorder.Body.String())
	}

	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("readyz status = %d, want 200; body %s", recorder.Code, recorder.Body.String())
	}
}
