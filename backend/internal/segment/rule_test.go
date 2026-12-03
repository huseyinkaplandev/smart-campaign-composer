package segment_test

import (
	"testing"

	"smart-campaign-composer/backend/internal/segment"
)

func TestRuleExcludesByEvent(t *testing.T) {
	tests := []struct {
		name string
		rule string
		want bool
	}{
		{"occurred only",
			`{"all": [{"event": "add_to_cart", "op": "occurred", "within_days": 30}]}`, false},
		{"city eq and occurred",
			`{"all": [{"attribute": "city", "op": "eq", "value": "İstanbul"},` +
				` {"event": "add_to_cart", "op": "occurred", "within_days": 30}]}`, false},
		{"city neq only",
			`{"all": [{"attribute": "city", "op": "neq", "value": "İstanbul"}]}`, false},
		{"city not_in only",
			`{"any": [{"attribute": "city", "op": "not_in", "values": ["Ankara", "İzmir"]}]}`, false},
		{"not_occurred",
			`{"all": [{"event": "add_to_cart", "op": "not_occurred", "within_days": 30}]}`, true},
		{"not_occurred of purchase under any",
			`{"any": [{"event": "purchase", "op": "not_occurred", "within_days": 90}]}`, true},
		{"occurred_without_later",
			`{"all": [{"attribute": "city", "op": "eq", "value": "İstanbul"},` +
				` {"event": "add_to_cart", "op": "occurred_without_later", "later_event": "purchase", "within_days": 30}]}`, true},
		{"not_occurred nested in all then any",
			`{"all": [{"attribute": "city", "op": "eq", "value": "İstanbul"},` +
				` {"any": [{"event": "purchase", "op": "occurred", "within_days": 7},` +
				` {"event": "add_to_cart", "op": "not_occurred", "within_days": 30}]}]}`, true},
		{"occurred_without_later nested in all then any",
			`{"all": [{"any": [{"attribute": "city", "op": "eq", "value": "Bursa"},` +
				` {"event": "add_to_cart", "op": "occurred_without_later", "later_event": "purchase", "within_days": 30}]}]}`, true},
		{"nested group with only occurred",
			`{"all": [{"attribute": "city", "op": "neq", "value": "Ankara"},` +
				` {"any": [{"event": "add_to_cart", "op": "occurred", "within_days": 7},` +
				` {"event": "purchase", "op": "occurred", "within_days": 7}]}]}`, false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			rule, errs := segment.Parse([]byte(test.rule))
			if len(errs) != 0 {
				t.Fatalf("Parse(%s) = %+v, want a valid rule", test.rule, errs)
			}
			if got := rule.ExcludesByEvent(); got != test.want {
				t.Fatalf("ExcludesByEvent() = %v, want %v for %s", got, test.want, test.rule)
			}
		})
	}
}
