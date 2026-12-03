package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"smart-campaign-composer/backend/internal/store/storetest"
)

func TestReadiness(t *testing.T) {
	passing := Check{Name: "db", Run: func(context.Context) error { return nil }}
	failing := Check{Name: "db", Run: func(context.Context) error { return errors.New("connection refused") }}
	blocking := Check{Name: "db", Run: func(ctx context.Context) error {
		<-ctx.Done()
		return ctx.Err()
	}}

	tests := []struct {
		name       string
		checks     []Check
		wantStatus int
		wantBody   readinessResponse
	}{
		{
			name:       "all checks pass",
			checks:     []Check{passing},
			wantStatus: http.StatusOK,
			wantBody:   readinessResponse{Status: "ok", Checks: map[string]string{"db": "ok"}},
		},
		{
			name:       "failing check",
			checks:     []Check{passing, {Name: "queue", Run: failing.Run}},
			wantStatus: http.StatusServiceUnavailable,
			wantBody: readinessResponse{Status: "unavailable", Checks: map[string]string{
				"db": "ok", "queue": "failed",
			}},
		},
		{
			name:       "check exceeding the timeout",
			checks:     []Check{blocking},
			wantStatus: http.StatusServiceUnavailable,
			wantBody: readinessResponse{Status: "unavailable", Checks: map[string]string{
				"db": "failed",
			}},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			handler := newReadinessHandler(test.checks, 50*time.Millisecond, nil)
			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/readyz", nil))

			if recorder.Code != test.wantStatus {
				t.Fatalf("status = %d, want %d", recorder.Code, test.wantStatus)
			}
			assertBody(t, recorder, test.wantBody)
		})
	}
}

func TestReadinessWithDatabase(t *testing.T) {
	database := storetest.NewDB(t)
	router := NewRouter(Dependencies{
		ReadinessChecks: []Check{{Name: "db", Run: database.Pool.Ping}},
		Pool:            database.Pool,
		Segmenter:       &fakeSegmenter{},
		Composer:        &fakeComposer{},
	})

	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body %s", recorder.Code, recorder.Body.String())
	}

	database.Pool.Close()
	recorder = httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("status after pool close = %d, want 503", recorder.Code)
	}
}

func TestHealth(t *testing.T) {
	database := storetest.NewDB(t)
	recorder := httptest.NewRecorder()
	NewRouter(Dependencies{Pool: database.Pool, Segmenter: &fakeSegmenter{}, Composer: &fakeComposer{}}).ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", recorder.Code)
	}
}

func assertBody(t *testing.T, recorder *httptest.ResponseRecorder, want readinessResponse) {
	t.Helper()
	var got readinessResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode body %q: %v", recorder.Body.String(), err)
	}
	if got.Status != want.Status || len(got.Checks) != len(want.Checks) {
		t.Fatalf("body = %+v, want %+v", got, want)
	}
	for name, value := range want.Checks {
		if got.Checks[name] != value {
			t.Fatalf("check %q = %q, want %q", name, got.Checks[name], value)
		}
	}
}
