package segmentgen_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"smart-campaign-composer/backend/internal/llm"
	"smart-campaign-composer/backend/internal/llm/mock"
	"smart-campaign-composer/backend/internal/seed"
	"smart-campaign-composer/backend/internal/segment"
	"smart-campaign-composer/backend/internal/segmentgen"
	"smart-campaign-composer/backend/internal/store/storetest"
)

const (
	modelUnderTest             = "model-under-test"
	repairModelUnderTest       = "repair-model-under-test"
	maxTokensUnderTest   int64 = 2345

	sampleRule = `{"all": [
  {"attribute": "city", "op": "eq", "value": "İstanbul"},
  {"event": "add_to_cart", "op": "occurred_without_later", "later_event": "purchase", "within_days": 30}
]}`

	sampleBrief = "İstanbul'da son 30 günde sepete ürün ekleyip alışveriş yapmayan kullanıcılara kampanya gönder."
)

func testConfig() segmentgen.Config {
	return segmentgen.Config{Model: modelUnderTest, RepairModel: repairModelUnderTest, MaxTokens: maxTokensUnderTest}
}

// newDatabase returns a migrated database with the campaigns the tests generate
// for: llm_calls rows need an existing campaign.
func newDatabase(t *testing.T) *storetest.DB {
	t.Helper()
	database := storetest.NewDB(t)
	if _, err := database.Pool.Exec(context.Background(),
		`INSERT INTO campaigns (id, brief) VALUES (42, 'brief'), (7, 'brief')`); err != nil {
		t.Fatalf("insert campaigns: %v", err)
	}
	return database
}

// databaseWithCities returns a migrated database whose users live in the given
// cities and have no events.
func databaseWithCities(t *testing.T, cities ...string) *storetest.DB {
	t.Helper()
	database := newDatabase(t)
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
	database := newDatabase(t)
	if _, err := seed.Run(context.Background(), database.Pool, time.Now()); err != nil {
		t.Fatalf("seed: %v", err)
	}
	return database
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

// proposalText builds the model's envelope. rule is raw JSON; "" means null.
func proposalText(outcome, rule string, criteria ...string) string {
	if rule == "" {
		rule = "null"
	}
	return envelopeText(`"`+outcome+`"`, rule, criteriaText(criteria))
}

func envelopeText(outcome, rule, criteria string) string {
	return `{"outcome":` + outcome + `,"rule":` + rule + `,"unsupported_criteria":` + criteria + `}`
}

func criteriaText(criteria []string) string {
	if criteria == nil {
		criteria = []string{}
	}
	encoded, err := json.Marshal(criteria)
	if err != nil {
		panic(err)
	}
	return string(encoded)
}

func answer(text string) mock.ScriptedResponse {
	return mock.ScriptedResponse{Response: llm.Response{
		Text: text, StopReason: llm.StopEndTurn, Model: modelUnderTest,
	}}
}

// scriptedTwice holds two copies of the answer, so a repair call gets the same
// answer again.
func scriptedTwice(text string) *mock.ScriptedClient {
	return mock.Scripted(answer(text), answer(text))
}

func generate(t *testing.T, pool *pgxpool.Pool, client llm.Client, brief string) (segmentgen.Result, error) {
	t.Helper()
	return segmentgen.New(pool, client, testConfig(), nil).Generate(context.Background(), 42, brief)
}

func requireSingleCall(t *testing.T, client *mock.ScriptedClient) llm.Request {
	t.Helper()
	requests := client.Requests()
	if len(requests) != 1 {
		t.Fatalf("model was called %d times, want exactly 1 (no repair call)", len(requests))
	}
	return requests[0]
}

// requireRepairCall returns the first and the repair request.
func requireRepairCall(t *testing.T, client *mock.ScriptedClient) (llm.Request, llm.Request) {
	t.Helper()
	requests := client.Requests()
	if len(requests) != 2 {
		t.Fatalf("model was called %d times, want exactly 2 (one repair call)", len(requests))
	}
	return requests[0], requests[1]
}

func requireInvalid(t *testing.T, err error) []segment.Error {
	t.Helper()
	var invalid *segmentgen.ErrInvalid
	if !errors.As(err, &invalid) {
		t.Fatalf("error = %v (%T), want *segmentgen.ErrInvalid", err, err)
	}
	return invalid.Errors
}

func requireNeedsCriteria(t *testing.T, err error) *segmentgen.ErrNeedsCriteria {
	t.Helper()
	var needs *segmentgen.ErrNeedsCriteria
	if !errors.As(err, &needs) {
		t.Fatalf("error = %v (%T), want *segmentgen.ErrNeedsCriteria", err, err)
	}
	return needs
}

// pathCodes renders errors as "path code", sorted.
func pathCodes(errs []segment.Error) []string {
	rendered := make([]string, 0, len(errs))
	for _, candidate := range errs {
		rendered = append(rendered, candidate.Path+" "+candidate.Code)
	}
	slices.Sort(rendered)
	return rendered
}

func jsonEqual(t *testing.T, left, right []byte) bool {
	t.Helper()
	var leftValue, rightValue any
	if err := json.Unmarshal(left, &leftValue); err != nil {
		t.Fatalf("not JSON: %v; %q", err, left)
	}
	if err := json.Unmarshal(right, &rightValue); err != nil {
		t.Fatalf("not JSON: %v; %q", err, right)
	}
	return reflect.DeepEqual(leftValue, rightValue)
}

func loadCities(t *testing.T, pool *pgxpool.Pool) []string {
	t.Helper()
	cities, err := segment.LoadCities(context.Background(), pool)
	if err != nil {
		t.Fatalf("LoadCities: %v", err)
	}
	return cities
}
