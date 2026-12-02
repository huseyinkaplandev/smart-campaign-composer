package segment

// Tests for the city list the schema and prompt offer to the model, and for
// the check that every city a rule names is on that list (slice D3).

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"smart-campaign-composer/backend/internal/store/storetest"
)

func TestUnknownCitiesParseStillAcceptsUnknownCity(t *testing.T) {
	rule, errors := Parse([]byte(`{"all": [{"attribute": "city", "op": "eq", "value": "Atlantis"}]}`))
	if len(errors) != 0 {
		t.Fatalf("Parse rejected an unknown city: %+v", errors)
	}
	if got := rule.UnknownCities([]string{"Ankara"}); len(got) != 1 {
		t.Fatalf("UnknownCities = %+v, want one error", got)
	}
}

func TestUnknownCitiesReportsEveryUnknownValueInDocumentOrder(t *testing.T) {
	const purchase = `{"event": "purchase", "op": "occurred", "within_days": 30}`
	decomposedIstanbul := "I" + string(rune(0x0307)) + "stanbul"
	known := []string{"Ankara", "İstanbul"}

	tests := []struct {
		name       string
		rule       string
		allowed    []string
		wantPaths  []string
		wantCities []string
	}{
		{
			name:    "eq known",
			rule:    `{"all": [{"attribute": "city", "op": "eq", "value": "Ankara"}]}`,
			allowed: known,
		},
		{
			name:    "in all known",
			rule:    `{"all": [{"attribute": "city", "op": "in", "values": ["Ankara", "İstanbul"]}]}`,
			allowed: known,
		},
		{
			name:       "eq unknown",
			rule:       `{"all": [{"attribute": "city", "op": "eq", "value": "Atlantis"}]}`,
			allowed:    known,
			wantPaths:  []string{"$.all[0].value"},
			wantCities: []string{"Atlantis"},
		},
		{
			name:       "neq unknown",
			rule:       `{"any": [{"attribute": "city", "op": "neq", "value": "Atlantis"}]}`,
			allowed:    known,
			wantPaths:  []string{"$.any[0].value"},
			wantCities: []string{"Atlantis"},
		},
		{
			name: "in with two unknown",
			rule: `{"all": [{"attribute": "city", "op": "in",
				"values": ["Ankara", "Atlantis", "Mordor"]}]}`,
			allowed:    known,
			wantPaths:  []string{"$.all[0].values[1]", "$.all[0].values[2]"},
			wantCities: []string{"Atlantis", "Mordor"},
		},
		{
			name:       "not_in unknown first",
			rule:       `{"all": [{"attribute": "city", "op": "not_in", "values": ["Gotham", "Ankara"]}]}`,
			allowed:    known,
			wantPaths:  []string{"$.all[0].values[0]"},
			wantCities: []string{"Gotham"},
		},
		{
			name: "nested path",
			rule: `{"any": [{"all": [` + purchase +
				`, {"attribute": "city", "op": "neq", "value": "Atlantis"}]}]}`,
			allowed:    known,
			wantPaths:  []string{"$.any[0].all[1].value"},
			wantCities: []string{"Atlantis"},
		},
		{
			name:       "lowercase is unknown",
			rule:       `{"all": [{"attribute": "city", "op": "eq", "value": "istanbul"}]}`,
			allowed:    known,
			wantPaths:  []string{"$.all[0].value"},
			wantCities: []string{"istanbul"},
		},
		{
			name:       "uppercase is unknown",
			rule:       `{"all": [{"attribute": "city", "op": "eq", "value": "ISTANBUL"}]}`,
			allowed:    known,
			wantPaths:  []string{"$.all[0].value"},
			wantCities: []string{"ISTANBUL"},
		},
		{
			name:       "decomposed Unicode form is unknown",
			rule:       `{"all": [{"attribute": "city", "op": "eq", "value": ` + jsonString(decomposedIstanbul) + `}]}`,
			allowed:    known,
			wantPaths:  []string{"$.all[0].value"},
			wantCities: []string{decomposedIstanbul},
		},
		{
			name:    "event only",
			rule:    `{"all": [` + purchase + `]}`,
			allowed: known,
		},
		{
			name: "nil allowed makes every city unknown",
			rule: `{"all": [{"attribute": "city", "op": "eq", "value": "Ankara"},
				{"attribute": "city", "op": "in", "values": ["Ankara", "İstanbul"]}]}`,
			allowed:    nil,
			wantPaths:  []string{"$.all[0].value", "$.all[1].values[0]", "$.all[1].values[1]"},
			wantCities: []string{"Ankara", "Ankara", "İstanbul"},
		},
		{
			name:       "empty allowed makes every city unknown",
			rule:       `{"all": [{"attribute": "city", "op": "eq", "value": "Ankara"}]}`,
			allowed:    []string{},
			wantPaths:  []string{"$.all[0].value"},
			wantCities: []string{"Ankara"},
		},
		{
			name: "same unknown city in two conditions",
			rule: `{"any": [{"attribute": "city", "op": "eq", "value": "Atlantis"},
				{"attribute": "city", "op": "neq", "value": "Atlantis"}]}`,
			allowed:    known,
			wantPaths:  []string{"$.any[0].value", "$.any[1].value"},
			wantCities: []string{"Atlantis", "Atlantis"},
		},
		{
			name: "same unknown city twice in one list",
			rule: `{"all": [{"attribute": "city", "op": "in",
				"values": ["Atlantis", "Atlantis"]}]}`,
			allowed:    known,
			wantPaths:  []string{"$.all[0].values[0]", "$.all[0].values[1]"},
			wantCities: []string{"Atlantis", "Atlantis"},
		},
		{
			name: "document order across nesting",
			rule: `{"all": [{"attribute": "city", "op": "in", "values": ["Mordor", "Ankara"]},
				{"any": [{"attribute": "city", "op": "eq", "value": "Atlantis"}]},
				{"attribute": "city", "op": "not_in", "values": ["Gotham"]}]}`,
			allowed: known,
			wantPaths: []string{
				"$.all[0].values[0]", "$.all[1].any[0].value", "$.all[2].values[0]",
			},
			wantCities: []string{"Mordor", "Atlantis", "Gotham"},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			rule, parseErrors := Parse([]byte(test.rule))
			if len(parseErrors) != 0 {
				t.Fatalf("test rule does not parse: %+v", parseErrors)
			}
			got := rule.UnknownCities(test.allowed)

			if len(test.wantPaths) == 0 {
				if got != nil {
					t.Fatalf("errors = %+v, want nil", got)
				}
				return
			}
			var gotPaths []string
			for index, problem := range got {
				gotPaths = append(gotPaths, problem.Path)
				if problem.Code != CodeUnknownCity {
					t.Errorf("error %d code = %q, want %q", index, problem.Code, CodeUnknownCity)
				}
				if index < len(test.wantCities) &&
					!strings.Contains(problem.Message, `"`+test.wantCities[index]+`"`) {
					t.Errorf("error %d message %q does not quote %q",
						index, problem.Message, test.wantCities[index])
				}
			}
			if !slices.Equal(gotPaths, test.wantPaths) {
				t.Fatalf("paths = %q, want %q", gotPaths, test.wantPaths)
			}
		})
	}
}

func TestUnknownCitiesZeroRuleHasNoErrors(t *testing.T) {
	if got := (Rule{}).UnknownCities([]string{"Ankara"}); len(got) != 0 {
		t.Fatalf("errors = %+v, want none", got)
	}
	if got := (Rule{}).UnknownCities(nil); len(got) != 0 {
		t.Fatalf("errors with nil allowed = %+v, want none", got)
	}
}

func TestLoadCitiesEmptyUsersTableIsErrNoCities(t *testing.T) {
	database := storetest.NewDB(t)
	cities, err := LoadCities(context.Background(), database.Pool)
	if !errors.Is(err, ErrNoCities) {
		t.Fatalf("err = %v, cities = %q, want ErrNoCities", err, cities)
	}
}

func TestLoadCitiesReturnsDistinctCitiesInByteOrder(t *testing.T) {
	ctx := context.Background()
	database := storetest.NewDB(t)

	inserted := []string{"İzmir", "Istanbul", "istanbul", "Ankara", "Çorum", "Zonguldak", "Ankara"}
	for _, city := range inserted {
		if _, err := database.Pool.Exec(ctx,
			`INSERT INTO users (first_name, last_name, city) VALUES ('Test', 'User', $1)`, city); err != nil {
			t.Fatalf("insert %q: %v", city, err)
		}
	}

	crossCheck := slices.Compact(slices.Sorted(slices.Values(inserted)))
	literal := []string{"Ankara", "Istanbul", "Zonguldak", "istanbul", "Çorum", "İzmir"}
	if !slices.Equal(crossCheck, literal) {
		t.Fatalf("test data is inconsistent: sorted %q, literal %q", crossCheck, literal)
	}

	got, err := LoadCities(ctx, database.Pool)
	if err != nil {
		t.Fatalf("LoadCities: %v", err)
	}
	if !slices.Equal(got, literal) {
		t.Fatalf("cities = %q, want %q", got, literal)
	}
	if !slices.Equal(got, crossCheck) {
		t.Fatalf("cities = %q, want byte-sorted distinct %q", got, crossCheck)
	}
}

func TestLoadCitiesSeededOrderIsStableAndFeedsSchemaAndPrompt(t *testing.T) {
	ctx := context.Background()
	pool := seededPool(t)

	cities, err := LoadCities(ctx, pool)
	if err != nil {
		t.Fatalf("LoadCities: %v", err)
	}
	if len(cities) < 2 {
		t.Fatalf("seeded database has %d cities", len(cities))
	}
	again, err := LoadCities(ctx, pool)
	if err != nil {
		t.Fatalf("second LoadCities: %v", err)
	}
	if !slices.Equal(cities, again) {
		t.Fatalf("two calls differ: %q and %q", cities, again)
	}
	for index := 1; index < len(cities); index++ {
		if strings.Compare(cities[index-1], cities[index]) >= 0 {
			t.Fatalf("not strictly increasing in byte order at %d: %q then %q",
				index, cities[index-1], cities[index])
		}
	}

	schema := newSchemaView(t, cities)
	occurrences := schema.propertyValues()
	for _, name := range []string{"value", "values"} {
		if len(occurrences[name]) == 0 {
			t.Fatalf("no %q property in the schema", name)
		}
		for _, got := range occurrences[name] {
			if !slices.Equal(got, cities) {
				t.Fatalf("schema %s enum = %q, want %q", name, got, cities)
			}
		}
	}
	assertCitiesInOrder(t, PromptRules(cities), cities)
}
