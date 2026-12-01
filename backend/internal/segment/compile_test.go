package segment

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

func TestCompileGolden(t *testing.T) {
	tests := []struct {
		name     string
		rule     string
		wantSQL  string
		wantArgs []any
	}{
		{
			name: "sample brief",
			rule: sampleBriefRule,
			wantSQL: "(u.city = $1 AND EXISTS (SELECT 1 FROM user_events e1 WHERE e1.user_id = u.id" +
				" AND e1.type = $2 AND e1.occurred_at >= now() - make_interval(days => $3)" +
				" AND NOT EXISTS (SELECT 1 FROM user_events e2 WHERE e2.user_id = u.id" +
				" AND e2.type = $4 AND e2.occurred_at > e1.occurred_at)))",
			wantArgs: []any{"İstanbul", "add_to_cart", int32(30), "purchase"},
		},
		{
			name:     "in and not occurred",
			rule:     `{"all": [{"attribute": "city", "op": "in", "values": ["Ankara", "İzmir"]}, {"event": "purchase", "op": "not_occurred", "within_days": 90}]}`,
			wantSQL:  "(u.city = ANY($1) AND NOT EXISTS (SELECT 1 FROM user_events e1 WHERE e1.user_id = u.id AND e1.type = $2 AND e1.occurred_at >= now() - make_interval(days => $3)))",
			wantArgs: []any{[]string{"Ankara", "İzmir"}, "purchase", int32(90)},
		},
		{
			name:     "not in",
			rule:     `{"all": [{"attribute": "city", "op": "not_in", "values": ["İstanbul", "Ankara"]}]}`,
			wantSQL:  "(u.city <> ALL($1))",
			wantArgs: []any{[]string{"İstanbul", "Ankara"}},
		},
		{
			name:     "any with nested all",
			rule:     `{"any": [{"attribute": "city", "op": "eq", "value": "Bursa"}, {"all": [{"attribute": "city", "op": "neq", "value": "İstanbul"}, {"event": "add_to_cart", "op": "occurred", "within_days": 7}]}]}`,
			wantSQL:  "(u.city = $1 OR (u.city <> $2 AND EXISTS (SELECT 1 FROM user_events e1 WHERE e1.user_id = u.id AND e1.type = $3 AND e1.occurred_at >= now() - make_interval(days => $4))))",
			wantArgs: []any{"Bursa", "İstanbul", "add_to_cart", int32(7)},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			predicate := mustCompile(t, test.rule)
			if predicate.SQL != test.wantSQL {
				t.Fatalf("SQL\n got: %s\nwant: %s", predicate.SQL, test.wantSQL)
			}
			if !reflect.DeepEqual(predicate.Args, test.wantArgs) {
				t.Fatalf("args = %#v, want %#v", predicate.Args, test.wantArgs)
			}
		})
	}
}

func TestCompileRejectsRuleNotFromParse(t *testing.T) {
	if _, err := Compile(Rule{}); !errors.Is(err, ErrInvalidRule) {
		t.Fatalf("Compile(Rule{}) error = %v, want ErrInvalidRule", err)
	}
	if _, err := Count(context.Background(), nil, Rule{}); !errors.Is(err, ErrInvalidRule) {
		t.Fatalf("Count(Rule{}) error = %v, want ErrInvalidRule", err)
	}
}

func mustCompile(t *testing.T, input string) Predicate {
	t.Helper()
	rule, ruleErrors := Parse([]byte(input))
	if len(ruleErrors) > 0 {
		t.Fatalf("parse: %+v", ruleErrors)
	}
	predicate, err := Compile(rule)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	return predicate
}
