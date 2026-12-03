package httpapi

import (
	"context"
	"net/http"
	"testing"
	"time"

	"smart-campaign-composer/backend/internal/seed"
	"smart-campaign-composer/backend/internal/segment"
	"smart-campaign-composer/backend/internal/store/storetest"
)

func countForRule(t *testing.T, router http.Handler, rule string) segment.Counts {
	t.Helper()
	recorder := postRule(router, rule)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; rule %s; body %s", recorder.Code, rule, recorder.Body.String())
	}
	var counts segment.Counts
	decodeStrict(t, recorder, &counts)
	return counts
}

func TestSegmentCountUnknownCityMatchesNobody(t *testing.T) {
	database := storetest.NewDB(t)
	if _, err := seed.Run(context.Background(), database.Pool, time.Now()); err != nil {
		t.Fatalf("seed: %v", err)
	}
	router := NewRouter(Dependencies{Pool: database.Pool, Segmenter: &fakeSegmenter{}, Composer: &fakeComposer{}})

	tests := []struct {
		name string
		rule string
	}{
		{
			name: "eq with one unknown city",
			rule: `{"all": [{"attribute": "city", "op": "eq", "value": "Atlantis"}]}`,
		},
		{
			name: "in with two unknown cities",
			rule: `{"all": [{"attribute": "city", "op": "in", "values": ["Atlantis", "Mordor"]}]}`,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := countForRule(t, router, test.rule); got != (segment.Counts{}) {
				t.Fatalf("counts = %+v, want all zero", got)
			}
		})
	}
}

func TestSegmentCountUnknownCityBesideSeededCityChangesNothing(t *testing.T) {
	database := storetest.NewDB(t)
	if _, err := seed.Run(context.Background(), database.Pool, time.Now()); err != nil {
		t.Fatalf("seed: %v", err)
	}
	router := NewRouter(Dependencies{Pool: database.Pool, Segmenter: &fakeSegmenter{}, Composer: &fakeComposer{}})

	seededOnly := countForRule(t, router,
		`{"all": [{"attribute": "city", "op": "in", "values": ["İstanbul"]}]}`)
	if seededOnly.Matched == 0 {
		t.Fatal("the seeded city matches nobody; the comparison would prove nothing")
	}

	mixed := countForRule(t, router,
		`{"all": [{"attribute": "city", "op": "in", "values": ["Atlantis", "İstanbul"]}]}`)
	if mixed != seededOnly {
		t.Fatalf("counts with an unknown city = %+v, want %+v as without it", mixed, seededOnly)
	}
}
