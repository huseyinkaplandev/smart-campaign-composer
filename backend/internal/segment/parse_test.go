package segment

import (
	"slices"
	"testing"
)

const sampleBriefRule = `{"all": [
  {"attribute": "city", "op": "eq", "value": "İstanbul"},
  {"event": "add_to_cart", "op": "occurred_without_later", "later_event": "purchase", "within_days": 30}
]}`

// validRules is the corpus of accepted rules; the security gate compiles every
// one of them and checks the SQL it produces.
var validRules = map[string]string{
	"sample brief":     sampleBriefRule,
	"single eq":        `{"all": [{"attribute": "city", "op": "eq", "value": "Ankara"}]}`,
	"neq":              `{"any": [{"attribute": "city", "op": "neq", "value": "Ankara"}]}`,
	"in":               `{"all": [{"attribute": "city", "op": "in", "values": ["Ankara", "İzmir"]}]}`,
	"not in":           `{"all": [{"attribute": "city", "op": "not_in", "values": ["İstanbul"]}]}`,
	"occurred":         `{"all": [{"event": "purchase", "op": "occurred", "within_days": 7}]}`,
	"not occurred":     `{"all": [{"event": "purchase", "op": "not_occurred", "within_days": 90}]}`,
	"same later event": `{"all": [{"event": "add_to_cart", "op": "occurred_without_later", "later_event": "add_to_cart", "within_days": 14}]}`,
	"day bounds":       `{"any": [{"event": "purchase", "op": "occurred", "within_days": 1}, {"event": "purchase", "op": "occurred", "within_days": 365}]}`,
	"nested to limit": `{"all": [
	  {"any": [
	    {"all": [{"attribute": "city", "op": "in", "values": ["Bursa", "Konya"]}]},
	    {"event": "add_to_cart", "op": "occurred", "within_days": 7}
	  ]},
	  {"attribute": "city", "op": "neq", "value": "İstanbul"}
	]}`,
	"whitespace and key order": "  {\n\"all\" : [ {\"value\":\"Adana\", \"op\":\"eq\", \"attribute\":\"city\"} ] }\n",
	"escaped whitelist name":   `{"all": [{"attribute": "ci\u0074y", "op": "eq", "value": "Adana"}]}`,
	"turkish and spaces":       `{"all": [{"attribute": "city", "op": "eq", "value": "Şanlıurfa Merkez"}]}`,
}

func TestParseAcceptsValidRules(t *testing.T) {
	for name, input := range validRules {
		t.Run(name, func(t *testing.T) {
			rule, errors := Parse([]byte(input))
			if len(errors) > 0 {
				t.Fatalf("errors = %+v", errors)
			}
			if rule.root == nil {
				t.Fatal("rule has no root")
			}
		})
	}
}

func TestParseReportsEveryError(t *testing.T) {
	input := `{"all": [
	  {"attribute": "country", "op": "eq", "value": "TR"},
	  {"event": "purchase", "op": "occurred", "within_days": 0},
	  {"attribute": "city", "op": "eq", "value": "Ankara", "note": "x"}
	]}`

	_, errors := Parse([]byte(input))
	want := []Error{
		{Path: "$.all[0].attribute", Code: CodeUnknownAttribute},
		{Path: "$.all[1].within_days", Code: CodeOutOfRange},
		{Path: "$.all[2].note", Code: CodeUnknownKey},
	}
	assertErrors(t, errors, want)
}

func TestParseErrorPaths(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  []Error
	}{
		{
			name:  "nested unknown operator",
			input: `{"any": [{"all": [{"event": "purchase", "op": "happened", "within_days": 3}]}]}`,
			want:  []Error{{Path: "$.any[0].all[0].op", Code: CodeUnknownOperator}},
		},
		{
			name:  "missing within_days",
			input: `{"all": [{"event": "purchase", "op": "occurred"}]}`,
			want:  []Error{{Path: "$.all[0].within_days", Code: CodeMissingKey}},
		},
		{
			name:  "missing later_event",
			input: `{"all": [{"event": "add_to_cart", "op": "occurred_without_later", "within_days": 3}]}`,
			want:  []Error{{Path: "$.all[0].later_event", Code: CodeMissingKey}},
		},
		{
			name:  "unusual key is quoted in the path",
			input: `{"all": [{"attribute": "city", "op": "eq", "value": "Ankara", "x y": 1}]}`,
			want:  []Error{{Path: `$.all[0]["x y"]`, Code: CodeUnknownKey}},
		},
		{
			name:  "bad value inside values",
			input: `{"all": [{"attribute": "city", "op": "in", "values": ["Ankara", ""]}]}`,
			want:  []Error{{Path: "$.all[0].values[1]", Code: CodeInvalidValue}},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, errors := Parse([]byte(test.input))
			assertErrors(t, errors, test.want)
		})
	}
}

func TestParseKeepsCheckingInsideCondition(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  []Error
	}{
		{
			name:  "unknown attribute and operator, extra key, bad value",
			input: `{"all": [{"attribute": "country", "op": "like", "value": "", "note": 1}]}`,
			want: []Error{
				{Path: "$.all[0].attribute", Code: CodeUnknownAttribute},
				{Path: "$.all[0].op", Code: CodeUnknownOperator},
				{Path: "$.all[0].note", Code: CodeUnknownKey},
				{Path: "$.all[0].value", Code: CodeInvalidValue},
			},
		},
		{
			name:  "unknown event and operator, extra key, days and later event",
			input: `{"all": [{"event": "visit", "op": "seen", "within_days": 400, "later_event": "refund", "x": 1}]}`,
			want: []Error{
				{Path: "$.all[0].event", Code: CodeUnknownEvent},
				{Path: "$.all[0].op", Code: CodeUnknownOperator},
				{Path: "$.all[0].x", Code: CodeUnknownKey},
				{Path: "$.all[0].within_days", Code: CodeOutOfRange},
				{Path: "$.all[0].later_event", Code: CodeUnknownEvent},
			},
		},
		{
			name:  "unknown attribute with a value key that does not fit the operator",
			input: `{"all": [{"attribute": "country", "op": "eq", "values": ["TR"]}]}`,
			want: []Error{
				{Path: "$.all[0].attribute", Code: CodeUnknownAttribute},
				{Path: "$.all[0].values", Code: CodeUnknownKey},
				{Path: "$.all[0].value", Code: CodeMissingKey},
			},
		},
		{
			name:  "missing operator still checks the rest",
			input: `{"all": [{"event": "purchase", "within_days": 0}]}`,
			want: []Error{
				{Path: "$.all[0].op", Code: CodeMissingKey},
				{Path: "$.all[0].within_days", Code: CodeOutOfRange},
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, errors := Parse([]byte(test.input))
			assertErrors(t, errors, test.want)
		})
	}
}

// assertErrors compares path and code; messages are free text.
func assertErrors(t *testing.T, got, want []Error) {
	t.Helper()
	type key struct{ path, code string }
	gotKeys := make([]key, 0, len(got))
	for _, item := range got {
		if item.Message == "" {
			t.Errorf("error %s %s has no message", item.Path, item.Code)
		}
		gotKeys = append(gotKeys, key{item.Path, item.Code})
	}
	wantKeys := make([]key, 0, len(want))
	for _, item := range want {
		wantKeys = append(wantKeys, key{item.Path, item.Code})
	}
	if !slices.Equal(gotKeys, wantKeys) {
		t.Fatalf("errors = %+v, want %+v", got, want)
	}
}
