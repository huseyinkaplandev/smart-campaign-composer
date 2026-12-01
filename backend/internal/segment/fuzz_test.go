package segment

import (
	"fmt"
	"slices"
	"testing"
)

// FuzzParseCompile checks one property on every input: Parse rejects it, or
// the compiled SQL does not depend on any user value. The rule's values are
// replaced with distinct sentinels that stay inside the limits and the rule is
// compiled again; the SQL must be byte-identical and every value must reach
// Args unchanged. Comparing whole SQL texts avoids the substring false alarms
// of values such as "u" or "$1" (docs/lessons.md, D2).
func FuzzParseCompile(f *testing.F) {
	for _, input := range validRules {
		f.Add(input)
	}
	for _, payload := range injectionPayloads {
		f.Add(identifierSlots[0].render(payload))
	}
	for _, payload := range valuePayloads {
		f.Add(`{"all": [{"attribute": "city", "op": "eq", "value": ` + jsonString(payload) + `}]}`)
		f.Add(`{"any": [{"attribute": "city", "op": "in", "values": ["Ankara", ` + jsonString(payload) + `]}]}`)
	}
	f.Fuzz(func(t *testing.T, input string) {
		rule, errors := Parse([]byte(input))
		if len(errors) > 0 {
			if rule.root != nil {
				t.Fatal("rejected rule still carries a root")
			}
			return
		}
		predicate, err := Compile(rule)
		if err != nil {
			t.Fatalf("accepted rule does not compile: %v", err)
		}
		assertSQLShape(t, predicate)
		assertValuesAreArgs(t, ruleValues(rule), predicate.Args)

		sentinelRule := Rule{root: withSentinels(rule.root, new(int)).(*group)}
		sentinelPredicate, err := Compile(sentinelRule)
		if err != nil {
			t.Fatalf("sentinel rule does not compile: %v", err)
		}
		if sentinelPredicate.SQL != predicate.SQL {
			t.Fatalf("SQL depends on user values:\n input    %s\n sentinel %s", predicate.SQL, sentinelPredicate.SQL)
		}
		assertValuesAreArgs(t, ruleValues(sentinelRule), sentinelPredicate.Args)
	})
}

// withSentinels copies a parsed tree and replaces every string with "v<n>" and
// every day count with another day count in 1..365.
func withSentinels(current node, counter *int) node {
	switch typed := current.(type) {
	case *group:
		children := make([]node, len(typed.children))
		for index, child := range typed.children {
			children[index] = withSentinels(child, counter)
		}
		return &group{kind: typed.kind, children: children}
	case *attributeCondition:
		values := make([]string, len(typed.values))
		for index := range typed.values {
			*counter++
			values[index] = fmt.Sprintf("v%d", *counter)
		}
		return &attributeCondition{attribute: typed.attribute, operator: typed.operator, values: values}
	case *eventCondition:
		copied := *typed
		copied.withinDays = typed.withinDays%MaxDays + MinDays
		return &copied
	default:
		panic(fmt.Sprintf("unknown node %T", current))
	}
}

// ruleValues returns every user-supplied value of a parsed rule as text.
func ruleValues(rule Rule) []string {
	values := ruleStrings(rule)
	var walk func(node)
	walk = func(current node) {
		switch typed := current.(type) {
		case *group:
			for _, child := range typed.children {
				walk(child)
			}
		case *eventCondition:
			values = append(values, fmt.Sprint(typed.withinDays))
		}
	}
	walk(rule.root)
	return values
}

func assertValuesAreArgs(t *testing.T, values []string, args []any) {
	t.Helper()
	var flattened []string
	for _, arg := range args {
		switch typed := arg.(type) {
		case []string:
			flattened = append(flattened, typed...)
		default:
			flattened = append(flattened, fmt.Sprint(typed))
		}
	}
	for _, value := range values {
		index := slices.Index(flattened, value)
		if index < 0 {
			t.Fatalf("value %q is not a bound argument; args %v", value, flattened)
		}
		flattened = slices.Delete(flattened, index, index+1)
	}
}
