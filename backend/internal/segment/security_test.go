package segment

// Security gates for the segment DSL (slice D2). Each gate is its own test and
// each attempt its own subtest; any failure means the slice is not done.

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

var injectionPayloads = []string{
	"city; DROP TABLE users",
	`city" OR 1=1 --`,
	"= 'x' OR '1'='1",
	"purchase') OR ('1'='1",
	"u.city",
	"users.city",
	"city /* */",
	"City",
	"CITY",
	"city ",
	" city",
	"city\x00",
	"city\u200b",
	"cıty",
	"PURCHASE",
	"purchase\n",
	"eq OR 1=1",
	"",
}

// identifierSlots places a payload where the DSL expects a whitelisted name and
// says which error code that slot must report.
var identifierSlots = []struct {
	name   string
	code   string
	render func(payload string) string
}{
	{"attribute", CodeUnknownAttribute, func(p string) string {
		return `{"all": [{"attribute": ` + jsonString(p) + `, "op": "eq", "value": "Ankara"}]}`
	}},
	{"attribute op", CodeUnknownOperator, func(p string) string {
		return `{"all": [{"attribute": "city", "op": ` + jsonString(p) + `, "value": "Ankara"}]}`
	}},
	{"event", CodeUnknownEvent, func(p string) string {
		return `{"all": [{"event": ` + jsonString(p) + `, "op": "occurred", "within_days": 7}]}`
	}},
	{"event op", CodeUnknownOperator, func(p string) string {
		return `{"all": [{"event": "purchase", "op": ` + jsonString(p) + `, "within_days": 7}]}`
	}},
	{"later_event", CodeUnknownEvent, func(p string) string {
		return `{"all": [{"event": "add_to_cart", "op": "occurred_without_later", "later_event": ` +
			jsonString(p) + `, "within_days": 7}]}`
	}},
	{"root group key", CodeRootNotGroup, func(p string) string {
		return `{` + jsonString(p) + `: [{"attribute": "city", "op": "eq", "value": "Ankara"}]}`
	}},
	{"nested group key", CodeUnknownNode, func(p string) string {
		return `{"all": [{` + jsonString(p) + `: [{"attribute": "city", "op": "eq", "value": "Ankara"}]}]}`
	}},
	{"condition key", CodeUnknownKey, func(p string) string {
		return `{"all": [{"attribute": "city", "op": "eq", "value": "Ankara", ` + jsonString(p) + `: "x"}]}`
	}},
}

func TestSecurityGateIdentifierInjectionIsRejected(t *testing.T) {
	for _, slot := range identifierSlots {
		for _, payload := range injectionPayloads {
			t.Run(slot.name+"/"+strconv.Quote(payload), func(t *testing.T) {
				input := slot.render(payload)
				rule, errors := Parse([]byte(input))
				if len(errors) == 0 {
					t.Fatalf("accepted %s", input)
				}
				if rule.root != nil {
					t.Fatal("rejected rule still carries a root")
				}
				if !hasCode(errors, slot.code) {
					t.Fatalf("errors = %+v, want code %s", errors, slot.code)
				}
			})
		}
	}
}

// A JSON escape that decodes to exactly the whitelisted name is the same JSON
// string, so it is accepted and still maps to the constant column. Escapes
// that decode to anything else are rejected above.
func TestSecurityGateEscapedWhitelistNameMapsToConstant(t *testing.T) {
	predicate := mustCompile(t, `{"all": [{"attr\u0069bute": "ci\u0074y", "op": "\u0065q", "value": "Adana"}]}`)
	if predicate.SQL != "(u.city = $1)" {
		t.Fatalf("SQL = %s", predicate.SQL)
	}
}

var valuePayloads = []string{
	"İstanbul' OR '1'='1",
	"'; DROP TABLE users; --",
	`Ankara" OR "1"="1`,
	"x') UNION SELECT id FROM users --",
	"$9",
	"/* comment */",
	`\'; SELECT pg_sleep(10); --`,
}

func TestSecurityGateValueInjectionIsBoundAsParameter(t *testing.T) {
	for _, payload := range valuePayloads {
		inputs := map[string]string{
			"eq":     `{"all": [{"attribute": "city", "op": "eq", "value": ` + jsonString(payload) + `}]}`,
			"not_in": `{"all": [{"attribute": "city", "op": "not_in", "values": ["Ankara", ` + jsonString(payload) + `]}]}`,
		}
		for name, input := range inputs {
			t.Run(name+"/"+strconv.Quote(payload), func(t *testing.T) {
				predicate := mustCompile(t, input)
				if strings.Contains(predicate.SQL, payload) {
					t.Fatalf("payload reached SQL text: %s", predicate.SQL)
				}
				assertSQLShape(t, predicate)
				if !argsContain(predicate.Args, payload) {
					t.Fatalf("payload not passed unchanged as a parameter: %#v", predicate.Args)
				}
			})
		}
	}
}

func TestSecurityGateCompiledSQLShape(t *testing.T) {
	for name, input := range validRules {
		t.Run(name, func(t *testing.T) {
			rule, errors := Parse([]byte(input))
			if len(errors) > 0 {
				t.Fatalf("parse: %+v", errors)
			}
			predicate, err := Compile(rule)
			if err != nil {
				t.Fatalf("compile: %v", err)
			}
			assertSQLShape(t, predicate)
			for _, value := range ruleStrings(rule) {
				if strings.Contains(predicate.SQL, value) {
					t.Fatalf("input string %q appears in SQL: %s", value, predicate.SQL)
				}
			}
		})
	}
}

func TestSecurityGateUnknownOrExtraInputIsRejected(t *testing.T) {
	tests := []struct {
		name  string
		input string
		code  string
	}{
		{"unknown attribute", `{"all": [{"attribute": "country", "op": "eq", "value": "TR"}]}`, CodeUnknownAttribute},
		{"unknown attribute operator", `{"all": [{"attribute": "city", "op": "like", "value": "A%"}]}`, CodeUnknownOperator},
		{"event operator on attribute", `{"all": [{"attribute": "city", "op": "occurred", "value": "Ankara"}]}`, CodeUnknownOperator},
		{"attribute operator on event", `{"all": [{"event": "purchase", "op": "eq", "within_days": 7}]}`, CodeUnknownOperator},
		{"unknown event", `{"all": [{"event": "page_view", "op": "occurred", "within_days": 7}]}`, CodeUnknownEvent},
		{"extra key in condition", `{"all": [{"attribute": "city", "op": "eq", "value": "Ankara", "note": "x"}]}`, CodeUnknownKey},
		{"extra key in event", `{"all": [{"event": "purchase", "op": "occurred", "within_days": 7, "limit": 5}]}`, CodeUnknownKey},
		{"extra key at root", `{"all": [{"attribute": "city", "op": "eq", "value": "Ankara"}], "limit": 5}`, CodeUnknownKey},
		{"raw sql key at root", `{"all": [{"attribute": "city", "op": "eq", "value": "Ankara"}], "sql": "1=1"}`, CodeUnknownKey},
		{"duplicate key at root", `{"all": [{"attribute": "city", "op": "eq", "value": "Ankara"}], "all": []}`, CodeDuplicateKey},
		{"duplicate value key", `{"all": [{"attribute": "city", "op": "eq", "value": "Ankara", "value": "x"}]}`, CodeDuplicateKey},
		{"duplicate op key", `{"all": [{"attribute": "city", "op": "eq", "op": "neq", "value": "Ankara"}]}`, CodeDuplicateKey},
		{"missing value", `{"all": [{"attribute": "city", "op": "eq"}]}`, CodeMissingKey},
		{"missing op", `{"all": [{"attribute": "city", "value": "Ankara"}]}`, CodeMissingKey},
		{"eq with values", `{"all": [{"attribute": "city", "op": "eq", "values": ["Ankara"]}]}`, CodeUnknownKey},
		{"in with value", `{"all": [{"attribute": "city", "op": "in", "value": "Ankara"}]}`, CodeUnknownKey},
		{"occurred with later_event", `{"all": [{"event": "purchase", "op": "occurred", "later_event": "purchase", "within_days": 7}]}`, CodeUnknownKey},
		{"group mixed with condition", `{"all": [{"any": [{"attribute": "city", "op": "eq", "value": "Ankara"}], "attribute": "city"}]}`, CodeUnknownKey},
		{"condition mixes attribute and event", `{"all": [{"attribute": "city", "event": "purchase", "op": "eq", "value": "Ankara"}]}`, CodeUnknownKey},
		{"both all and any", `{"all": [{"attribute": "city", "op": "eq", "value": "Ankara"}], "any": []}`, CodeInvalidValue},
		{"empty root group", `{"all": []}`, CodeEmptyGroup},
		{"empty nested group", `{"all": [{"any": []}]}`, CodeEmptyGroup},
		{"empty object node", `{"all": [{}]}`, CodeUnknownNode},
		{"null root", `null`, CodeInvalidType},
		{"array root", `[]`, CodeInvalidType},
		{"string root", `"all"`, CodeInvalidType},
		{"null node", `{"all": [null]}`, CodeInvalidType},
		{"null group", `{"all": null}`, CodeInvalidType},
		{"null value", `{"all": [{"attribute": "city", "op": "eq", "value": null}]}`, CodeInvalidType},
		{"number value", `{"all": [{"attribute": "city", "op": "eq", "value": 5}]}`, CodeInvalidType},
		{"object value", `{"all": [{"attribute": "city", "op": "eq", "value": {"sql": "1=1"}}]}`, CodeInvalidType},
		{"array op", `{"all": [{"attribute": "city", "op": ["eq"], "value": "Ankara"}]}`, CodeInvalidType},
		{"object group", `{"all": {"attribute": "city", "op": "eq", "value": "Ankara"}}`, CodeInvalidType},
		{"string values", `{"all": [{"attribute": "city", "op": "in", "values": "Ankara"}]}`, CodeInvalidType},
		{"number in values", `{"all": [{"attribute": "city", "op": "in", "values": ["Ankara", 1]}]}`, CodeInvalidType},
		{"trailing object", `{"all": [{"attribute": "city", "op": "eq", "value": "Ankara"}]} {}`, CodeTrailingData},
		{"trailing garbage", `{"all": [{"attribute": "city", "op": "eq", "value": "Ankara"}]}; DROP TABLE users`, CodeTrailingData},
		{"root is a condition", `{"attribute": "city", "op": "eq", "value": "Ankara"}`, CodeRootNotGroup},
		{"empty body", ``, CodeInvalidJSON},
		{"truncated json", `{"all": [{"attribute": "city"`, CodeInvalidJSON},
		{"comment in json", `{"all": [/* x */{"attribute": "city", "op": "eq", "value": "Ankara"}]}`, CodeInvalidJSON},
		{"single quotes", `{'all': []}`, CodeInvalidJSON},
		{"invalid utf8", "{\"all\": [{\"attribute\": \"city\", \"op\": \"eq\", \"value\": \"\xff\"}]}", CodeInvalidUTF8},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			assertRejected(t, test.input, test.code)
		})
	}
}

func TestSecurityGateConsentIsNotInTheDSL(t *testing.T) {
	for _, field := range []string{"sms_opt_in", "email_opt_in", "phone", "email", "id", "first_name"} {
		t.Run("attribute "+field, func(t *testing.T) {
			assertRejected(t, `{"all": [{"attribute": `+jsonString(field)+`, "op": "eq", "value": "true"}]}`,
				CodeUnknownAttribute)
		})
		t.Run("root key "+field, func(t *testing.T) {
			assertRejected(t, `{"all": [{"attribute": "city", "op": "eq", "value": "Ankara"}], `+
				jsonString(field)+`: false}`, CodeUnknownKey)
		})
	}
	for _, event := range []string{"opt_out", "unsubscribe", "consent"} {
		t.Run("event "+event, func(t *testing.T) {
			assertRejected(t, `{"all": [{"event": `+jsonString(event)+`, "op": "not_occurred", "within_days": 30}]}`,
				CodeUnknownEvent)
		})
	}
}

func TestSecurityGateLimitsAreEnforced(t *testing.T) {
	cityCondition := `{"attribute": "city", "op": "eq", "value": "Ankara"}`
	tests := []struct {
		name  string
		input string
		code  string
	}{
		{"group depth 4", `{"all": [{"any": [{"all": [{"any": [` + cityCondition + `]}]}]}]}`, CodeTooDeep},
		{"empty group at depth 4", `{"all": [{"any": [{"all": [{"any": []}]}]}]}`, CodeTooDeep},
		{"deep json nesting", strings.Repeat(`{"all": [`, 200) + cityCondition + strings.Repeat(`]}`, 200), CodeTooDeep},
		{"deep array nesting", `{"all": [{"attribute": "city", "op": "in", "values": [[[[[["Ankara"]]]]]]}]}`, CodeTooDeep},
		{"11 conditions", `{"all": [` + repeatJoined(cityCondition, MaxConditions+1) + `]}`, CodeTooManyConditions},
		{"11 conditions across groups", `{"any": [{"all": [` + repeatJoined(cityCondition, 6) + `]}, {"all": [` +
			repeatJoined(cityCondition, 5) + `]}]}`, CodeTooManyConditions},
		{"days 0", eventDays("0"), CodeOutOfRange},
		{"days -1", eventDays("-1"), CodeOutOfRange},
		{"days 366", eventDays("366"), CodeOutOfRange},
		{"days beyond int32", eventDays("99999999999"), CodeOutOfRange},
		{"days fraction", eventDays("30.5"), CodeInvalidType},
		{"days exponent", eventDays("3e1"), CodeInvalidType},
		{"days string", eventDays(`"30"`), CodeInvalidType},
		{"days null", eventDays("null"), CodeInvalidType},
		{"days bool", eventDays("true"), CodeInvalidType},
		{"21 values", `{"all": [{"attribute": "city", "op": "in", "values": [` +
			repeatJoined(`"Ankara"`, MaxValues+1) + `]}]}`, CodeTooManyValues},
		{"empty values", `{"all": [{"attribute": "city", "op": "in", "values": []}]}`, CodeInvalidValue},
		{"65 rune value", cityValue(strings.Repeat("ş", MaxValueRunes+1)), CodeOutOfRange},
		{"empty value", cityValue(""), CodeInvalidValue},
		{"control character", cityValue("Ankara\x01"), CodeInvalidValue},
		{"newline", cityValue("Ankara\n"), CodeInvalidValue},
		{"nul", cityValue("Ankara\x00"), CodeInvalidValue},
		{"zero width space", cityValue("Ank\u200bara"), CodeInvalidValue},
		{"bidi override", cityValue("Ankara\u202e"), CodeInvalidValue},
		{"lone surrogate", `{"all": [{"attribute": "city", "op": "eq", "value": "Ankara\ud800"}]}`, CodeInvalidValue},
		{"body over 16 KiB", `{"all": [` + cityCondition + `]}` + strings.Repeat(" ", MaxBodyBytes), CodeTooLarge},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			assertRejected(t, test.input, test.code)
		})
	}
}

func TestSecurityGateLimitsAcceptTheirBounds(t *testing.T) {
	cityCondition := `{"attribute": "city", "op": "eq", "value": "Ankara"}`
	inputs := map[string]string{
		"depth 3":       `{"all": [{"any": [{"all": [{"attribute": "city", "op": "in", "values": ["Ankara"]}]}]}]}`,
		"10 conditions": `{"all": [` + repeatJoined(cityCondition, MaxConditions) + `]}`,
		"20 values":     `{"all": [{"attribute": "city", "op": "in", "values": [` + repeatJoined(`"Ankara"`, MaxValues) + `]}]}`,
		"64 rune value": cityValue(strings.Repeat("ş", MaxValueRunes)),
		"days 1":        eventDays("1"),
		"days 365":      eventDays("365"),
		"body at limit": padTo(`{"all": [`+cityCondition+`]}`, MaxBodyBytes),
	}
	for name, input := range inputs {
		t.Run(name, func(t *testing.T) {
			mustCompile(t, input)
		})
	}
}

// FuzzParseCompile checks that no input panics and that every accepted rule
// compiles to SQL of the allowed shape.
func FuzzParseCompile(f *testing.F) {
	for _, input := range validRules {
		f.Add(input)
	}
	for _, payload := range injectionPayloads {
		f.Add(identifierSlots[0].render(payload))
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
	})
}

var placeholderPattern = regexp.MustCompile(`\$([0-9]+)`)

// assertSQLShape checks what holds for every compiled predicate: no literals,
// no statement separators or comments, and placeholders $1..$n matching Args.
func assertSQLShape(t *testing.T, predicate Predicate) {
	t.Helper()
	for _, forbidden := range []string{"'", `"`, ";", "--", "/*", `\`} {
		if strings.Contains(predicate.SQL, forbidden) {
			t.Fatalf("SQL contains %q: %s", forbidden, predicate.SQL)
		}
	}
	var numbers []int
	for _, match := range placeholderPattern.FindAllStringSubmatch(predicate.SQL, -1) {
		number, _ := strconv.Atoi(match[1])
		numbers = append(numbers, number)
	}
	for index, number := range numbers {
		if number != index+1 {
			t.Fatalf("placeholders %v are not $1..$n in order: %s", numbers, predicate.SQL)
		}
	}
	if len(numbers) != len(predicate.Args) {
		t.Fatalf("%d placeholders, %d args: %s", len(numbers), len(predicate.Args), predicate.SQL)
	}
}

// ruleStrings returns every user-supplied string in a parsed rule.
func ruleStrings(rule Rule) []string {
	var values []string
	var walk func(node)
	walk = func(current node) {
		switch typed := current.(type) {
		case *group:
			for _, child := range typed.children {
				walk(child)
			}
		case *attributeCondition:
			values = append(values, typed.values...)
		}
	}
	walk(rule.root)
	return values
}

func argsContain(args []any, payload string) bool {
	for _, arg := range args {
		switch typed := arg.(type) {
		case string:
			if typed == payload {
				return true
			}
		case []string:
			if slices.Contains(typed, payload) {
				return true
			}
		}
	}
	return false
}

func assertRejected(t *testing.T, input, code string) {
	t.Helper()
	rule, errors := Parse([]byte(input))
	if len(errors) == 0 {
		t.Fatalf("accepted %.200s", input)
	}
	if rule.root != nil {
		t.Fatal("rejected rule still carries a root")
	}
	if !hasCode(errors, code) {
		t.Fatalf("errors = %+v, want code %s", errors, code)
	}
	for _, item := range errors {
		if item.Path == "" || item.Message == "" {
			t.Fatalf("error without path or message: %+v", item)
		}
	}
}

func hasCode(errors []Error, code string) bool {
	return slices.ContainsFunc(errors, func(item Error) bool { return item.Code == code })
}

func jsonString(value string) string {
	encoded, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	return string(encoded)
}

func repeatJoined(item string, count int) string {
	items := make([]string, count)
	for index := range items {
		items[index] = item
	}
	return strings.Join(items, ", ")
}

func eventDays(days string) string {
	return `{"all": [{"event": "purchase", "op": "occurred", "within_days": ` + days + `}]}`
}

func cityValue(value string) string {
	return `{"all": [{"attribute": "city", "op": "eq", "value": ` + jsonString(value) + `}]}`
}

func padTo(input string, size int) string {
	if len(input) > size {
		panic(fmt.Sprintf("input already %d bytes", len(input)))
	}
	return input + strings.Repeat(" ", size-len(input))
}
