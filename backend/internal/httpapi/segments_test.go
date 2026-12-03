package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"smart-campaign-composer/backend/internal/seed"
	"smart-campaign-composer/backend/internal/seed/seedtest"
	"smart-campaign-composer/backend/internal/segment"
	"smart-campaign-composer/backend/internal/store/storetest"
)

const sampleBriefRule = `{"all": [
  {"attribute": "city", "op": "eq", "value": "İstanbul"},
  {"event": "add_to_cart", "op": "occurred_without_later", "later_event": "purchase", "within_days": 30}
]}`

func TestSegmentCountReturnsThreeNumbers(t *testing.T) {
	database := storetest.NewDB(t)
	if _, err := seed.Run(context.Background(), database.Pool, time.Now()); err != nil {
		t.Fatalf("seed: %v", err)
	}
	router := NewRouter(Dependencies{Pool: database.Pool, Segmenter: &fakeSegmenter{}, Composer: &fakeComposer{}})

	recorder := postRule(router, sampleBriefRule)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body %s", recorder.Code, recorder.Body.String())
	}
	var counts segment.Counts
	decodeStrict(t, recorder, &counts)
	want := referenceCounts(t, database.Pool, seedtest.SampleBriefAudienceSQL)
	if want.Matched == 0 {
		t.Fatal("reference audience is empty; the comparison would prove nothing")
	}
	if counts != want {
		t.Fatalf("counts = %+v, want %+v from the reference query", counts, want)
	}
}

func TestSegmentCountRejectsInvalidRules(t *testing.T) {
	router := NewRouter(Dependencies{Pool: storetest.NewDB(t).Pool, Segmenter: &fakeSegmenter{}, Composer: &fakeComposer{}})

	tests := []struct {
		name       string
		body       string
		wantStatus int
		wantCodes  []string
	}{
		{
			name:       "every error listed",
			body:       `{"all": [{"attribute": "sms_opt_in", "op": "eq", "value": "true"}, {"event": "purchase", "op": "occurred", "within_days": 0}]}`,
			wantStatus: http.StatusUnprocessableEntity,
			wantCodes:  []string{segment.CodeUnknownAttribute, segment.CodeOutOfRange},
		},
		{
			name:       "injection in operator",
			body:       `{"all": [{"attribute": "city", "op": "= 'x' OR '1'='1", "value": "Ankara"}]}`,
			wantStatus: http.StatusUnprocessableEntity,
			wantCodes:  []string{segment.CodeUnknownOperator},
		},
		{
			name:       "body over the limit",
			body:       `{"all": []}` + strings.Repeat(" ", segment.MaxBodyBytes),
			wantStatus: http.StatusRequestEntityTooLarge,
			wantCodes:  []string{segment.CodeTooLarge},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			recorder := postRule(router, test.body)
			if recorder.Code != test.wantStatus {
				t.Fatalf("status = %d, want %d; body %s", recorder.Code, test.wantStatus, recorder.Body.String())
			}
			var response segmentErrorsResponse
			decodeStrict(t, recorder, &response)
			if len(response.Errors) != len(test.wantCodes) {
				t.Fatalf("errors = %+v, want codes %v", response.Errors, test.wantCodes)
			}
			for index, code := range test.wantCodes {
				if response.Errors[index].Code != code || response.Errors[index].Path == "" {
					t.Fatalf("errors = %+v, want codes %v", response.Errors, test.wantCodes)
				}
			}
		})
	}
}

func TestSegmentCountOnlyAcceptsPost(t *testing.T) {
	router := NewRouter(Dependencies{Pool: storetest.NewDB(t).Pool, Segmenter: &fakeSegmenter{}, Composer: &fakeComposer{}})
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/segments/count", nil))
	if recorder.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want 405", recorder.Code)
	}
}

func TestSegmentCountTimeoutReturns504(t *testing.T) {
	router := NewRouter(Dependencies{Pool: storetest.NewDB(t).Pool, Segmenter: &fakeSegmenter{}, Composer: &fakeComposer{}})

	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	expired, cancelExpired := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancelExpired()

	for name, ctx := range map[string]context.Context{"request canceled": canceled, "deadline passed": expired} {
		t.Run(name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			request := httptest.NewRequestWithContext(ctx, http.MethodPost, "/api/segments/count",
				strings.NewReader(sampleBriefRule))
			router.ServeHTTP(recorder, request)
			if recorder.Code != http.StatusGatewayTimeout {
				t.Fatalf("status = %d, want 504; body %s", recorder.Code, recorder.Body.String())
			}
		})
	}
}

func TestIsTimeoutRecognizesStatementTimeout(t *testing.T) {
	ctx := context.Background()
	database := storetest.NewDB(t)

	err := pgx.BeginFunc(ctx, database.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SET LOCAL statement_timeout = '10ms'"); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, "SELECT pg_sleep(1)")
		return err
	})
	var pgError *pgconn.PgError
	if !errors.As(err, &pgError) || pgError.Code != queryCanceled {
		t.Fatalf("statement timeout error = %v, want SQLSTATE %s", err, queryCanceled)
	}
	if !isTimeout(fmt.Errorf("count audience: %w", err)) {
		t.Fatalf("isTimeout(%v) = false, want true", err)
	}
	if isTimeout(errors.New("connection refused")) {
		t.Fatal("isTimeout(other error) = true, want false")
	}
}

func postRule(handler http.Handler, body string) *httptest.ResponseRecorder {
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/segments/count", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(recorder, request)
	return recorder
}

func decodeStrict(t *testing.T, recorder *httptest.ResponseRecorder, target any) {
	t.Helper()
	decoder := json.NewDecoder(bytes.NewReader(recorder.Body.Bytes()))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		t.Fatalf("decode body: %v", err)
	}
}

func referenceCounts(t *testing.T, pool *pgxpool.Pool, referenceSQL string) segment.Counts {
	t.Helper()
	var counts segment.Counts
	err := pool.QueryRow(context.Background(),
		"SELECT count(*), count(*) FILTER (WHERE reference.sms), count(*) FILTER (WHERE reference.email)"+
			" FROM ("+referenceSQL+") AS reference(id, sms, email)").
		Scan(&counts.Matched, &counts.SMSEligible, &counts.EmailEligible)
	if err != nil {
		t.Fatalf("reference counts: %v", err)
	}
	return counts
}
