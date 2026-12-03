package segment

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// ErrNoCities means there is no city to offer: the users table is empty or
// the caller passed an empty list.
var ErrNoCities = errors.New("segment: no cities")

// Whitelist lists the DSL vocabulary in sorted order. It is derived from the
// maps in rule.go, never maintained by hand (DECISIONS #53).
type Whitelist struct {
	GroupKeys  []string
	Attributes []string
	Events     []string
	// SingleValueOperators are attribute operators that take "value".
	SingleValueOperators []string
	// MultiValueOperators are attribute operators that take "values".
	MultiValueOperators []string
	// WindowOperators are event operators that take only "within_days".
	WindowOperators []string
	// LaterEventOperators are event operators that also take "later_event".
	LaterEventOperators []string
	Limits              Limits
}

// Limits mirrors the constants in limits.go for prompt and schema builders.
type Limits struct {
	MaxGroupDepth int
	MaxConditions int
	MinDays       int
	MaxDays       int
	MaxValues     int
	MaxValueRunes int
}

// Values of the proposal envelope's "outcome" field.
const (
	OutcomeRule     = "rule"
	OutcomeTooVague = "too_vague"
	OutcomeEveryone = "everyone"
)

var outcomes = []string{OutcomeRule, OutcomeTooVague, OutcomeEveryone}

// Vocabulary returns the DSL whitelist.
func Vocabulary() Whitelist {
	whitelist := Whitelist{
		GroupKeys:  sortedKeys(groupKeys),
		Attributes: sortedKeys(attributes),
		Events:     sortedKeys(events),
		Limits: Limits{
			MaxGroupDepth: MaxGroupDepth,
			MaxConditions: MaxConditions,
			MinDays:       MinDays,
			MaxDays:       MaxDays,
			MaxValues:     MaxValues,
			MaxValueRunes: MaxValueRunes,
		},
	}
	for _, name := range sortedKeys(attributeOperators) {
		if attributeOperators[name].takesSingleValue() {
			whitelist.SingleValueOperators = append(whitelist.SingleValueOperators, name)
		} else {
			whitelist.MultiValueOperators = append(whitelist.MultiValueOperators, name)
		}
	}
	for _, name := range sortedKeys(eventOperators) {
		if eventOperators[name].takesLaterEvent() {
			whitelist.LaterEventOperators = append(whitelist.LaterEventOperators, name)
		} else {
			whitelist.WindowOperators = append(whitelist.WindowOperators, name)
		}
	}
	return whitelist
}

// OutputSchema builds the structured-output JSON schema for a segment
// proposal. Groups are unrolled with $defs up to MaxGroupDepth; the schema has
// no recursion and no optional properties. Cities become the only allowed
// city values, in the given order. It fails on an empty list and on a city
// that Parse would reject as a value.
//
// Groups and conditions share one anyOf per level so that, counted the worst
// way the API documents (every $ref expanded, every anyOf one union), the
// schema stays at 15 of the 16 allowed unions (DECISIONS #53).
func OutputSchema(cities []string) (map[string]any, error) {
	if err := checkCities(cities); err != nil {
		return nil, err
	}
	vocabulary := Vocabulary()
	definitions := map[string]any{}
	conditionNames, err := addConditionDefinitions(definitions, vocabulary, cities)
	if err != nil {
		return nil, err
	}
	definitions["condition"] = map[string]any{"anyOf": references(conditionNames)}

	childName := "condition"
	var rootBranches []any
	for depth := MaxGroupDepth; depth >= 1; depth-- {
		var groupNames []string
		for _, key := range vocabulary.GroupKeys {
			name := key + strconv.Itoa(depth)
			definitions[name] = closedObject(map[string]any{
				key: map[string]any{"type": "array", "items": reference(childName)},
			})
			groupNames = append(groupNames, name)
		}
		if depth == 1 {
			rootBranches = references(groupNames)
			break
		}
		childName = "node" + strconv.Itoa(depth)
		definitions[childName] = map[string]any{"anyOf": references(append(groupNames, conditionNames...))}
	}

	schema := closedObject(map[string]any{
		"outcome": map[string]any{"type": "string", "enum": outcomes},
		"rule":    map[string]any{"anyOf": append(rootBranches, map[string]any{"type": "null"})},
		"unsupported_criteria": map[string]any{
			"type":  "array",
			"items": map[string]any{"type": "string"},
		},
	})
	schema["$defs"] = definitions
	return normalize(schema)
}

// addConditionDefinitions adds one $def per condition shape and returns their
// names in a fixed order.
func addConditionDefinitions(definitions map[string]any, vocabulary Whitelist, cities []string) ([]string, error) {
	var names []string
	for _, attributeName := range vocabulary.Attributes {
		if attributes[attributeName] != attributeCity {
			return nil, fmt.Errorf("segment: no value list for attribute %q", attributeName)
		}
		cityEnum := map[string]any{"type": "string", "enum": cities}
		definitions[attributeName+"Value"] = closedObject(map[string]any{
			"attribute": map[string]any{"type": "string", "const": attributeName},
			"op":        map[string]any{"type": "string", "enum": vocabulary.SingleValueOperators},
			"value":     cityEnum,
		})
		definitions[attributeName+"Values"] = closedObject(map[string]any{
			"attribute": map[string]any{"type": "string", "const": attributeName},
			"op":        map[string]any{"type": "string", "enum": vocabulary.MultiValueOperators},
			"values":    map[string]any{"type": "array", "items": cityEnum},
		})
		names = append(names, attributeName+"Value", attributeName+"Values")
	}

	eventEnum := map[string]any{"type": "string", "enum": vocabulary.Events}
	days := map[string]any{"type": "integer"}
	definitions["eventWindow"] = closedObject(map[string]any{
		"event":       eventEnum,
		"op":          map[string]any{"type": "string", "enum": vocabulary.WindowOperators},
		"within_days": days,
	})
	definitions["eventWithLater"] = closedObject(map[string]any{
		"event":       eventEnum,
		"op":          map[string]any{"type": "string", "enum": vocabulary.LaterEventOperators},
		"later_event": eventEnum,
		"within_days": days,
	})
	return append(names, "eventWindow", "eventWithLater"), nil
}

func checkCities(cities []string) error {
	if len(cities) == 0 {
		return ErrNoCities
	}
	seen := make(map[string]bool, len(cities))
	for _, city := range cities {
		if code, message := valueProblem(city); code != "" {
			return fmt.Errorf("segment: city %s: %s", quoted(city), message)
		}
		if seen[city] {
			return fmt.Errorf("segment: city %s is listed twice", quoted(city))
		}
		seen[city] = true
	}
	return nil
}

// closedObject is an object schema whose properties are all required and
// that allows no other key, as structured outputs require.
func closedObject(properties map[string]any) map[string]any {
	return map[string]any{
		"type":                 "object",
		"properties":           properties,
		"required":             sortedKeys(properties),
		"additionalProperties": false,
	}
}

func reference(name string) map[string]any {
	return map[string]any{"$ref": "#/$defs/" + name}
}

func references(names []string) []any {
	branches := make([]any, 0, len(names))
	for _, name := range names {
		branches = append(branches, reference(name))
	}
	return branches
}

// normalize round-trips the schema through JSON so callers see exactly what
// the API receives: map[string]any, []any and no shared sub-values.
func normalize(schema map[string]any) (map[string]any, error) {
	data, err := json.Marshal(schema)
	if err != nil {
		return nil, fmt.Errorf("segment: marshal schema: %w", err)
	}
	var normalized map[string]any
	if err := json.Unmarshal(data, &normalized); err != nil {
		return nil, fmt.Errorf("segment: unmarshal schema: %w", err)
	}
	return normalized, nil
}

// PromptRules is the rule section of the segment system prompt. It states the
// limits the schema cannot express; only Parse enforces them. Cities come
// last so no other text precedes them.
func PromptRules(cities []string) string {
	vocabulary := Vocabulary()
	var text strings.Builder
	line := func(format string, arguments ...any) {
		fmt.Fprintf(&text, format+"\n", arguments...)
	}

	line("Answer with a JSON object with the keys \"outcome\", \"rule\" and \"unsupported_criteria\".")
	line("- outcome \"rule\": the brief names at least one criterion this language can express; \"rule\" holds the rule.")
	line("- outcome \"too_vague\": the brief names no criterion this language can express; \"rule\" is null.")
	line("- outcome \"everyone\": the brief asks for all users without a criterion; \"rule\" is null.")
	line("- unsupported_criteria: every criterion in the brief this language cannot express, in the brief's words." +
		" Never drop one and never approximate it with another condition.")
	line("Messaging permission and contact details are applied by the system; never express them in the rule.")
	line("")
	line("A rule is a group. Group keys: %s.", joinQuoted(vocabulary.GroupKeys))
	line("{\"all\": [...]} matches users who meet every child; {\"any\": [...]} matches users who meet at least one.")
	line("Groups nest at most %d levels deep, the outermost group being level 1. A group has at least one child.",
		MaxGroupDepth)
	line("")
	line("Conditions:")
	for _, attributeName := range vocabulary.Attributes {
		line("- {\"attribute\": %q, \"op\": %s, \"value\": <%s>}",
			attributeName, joinQuoted(vocabulary.SingleValueOperators), attributeName)
		line("- {\"attribute\": %q, \"op\": %s, \"values\": [<%s>, ...]}",
			attributeName, joinQuoted(vocabulary.MultiValueOperators), attributeName)
	}
	line("- {\"event\": <event>, \"op\": %s, \"within_days\": <days>}: the user had, or did not have,"+
		" the event in the last <days> days.", joinQuoted(vocabulary.WindowOperators))
	line("- {\"event\": <event>, \"op\": %s, \"later_event\": <event>, \"within_days\": <days>}:"+
		" the user had the event in the last <days> days and no later_event after it.",
		joinQuoted(vocabulary.LaterEventOperators))
	line("Events: %s.", joinQuoted(vocabulary.Events))
	line("")
	line("Choosing between not_occurred and occurred_without_later:")
	line("- The brief describes users who did A and then did not do B (\"A yapıp B yapmayan\"):" +
		" one occurred_without_later condition with event A and later_event B." +
		" Only a B after the A excludes the user; a B before the A does not." +
		" Do not write it as occurred A plus not_occurred B: that wrongly drops users whose B came before the A.")
	line("- The brief describes users who did not do B at all (\"hiç B yapmayan\"):" +
		" a not_occurred condition. Any B in the period excludes the user, whatever else the user did." +
		" Do not write it as occurred_without_later: that wrongly keeps users whose B came before the A.")
	line("Worked example from another system. Its event names do not exist here; never use them:")
	line("- \"users who borrowed a book in the last 14 days and did not return it\":" +
		" {\"event\": \"borrow_book\", \"op\": \"occurred_without_later\"," +
		" \"later_event\": \"return_book\", \"within_days\": 14}")
	line("- \"users who returned no book at all in the last 14 days\":" +
		" {\"event\": \"return_book\", \"op\": \"not_occurred\", \"within_days\": 14}")
	line("")
	line("Limits:")
	line("- within_days is a whole number from %d to %d.", MinDays, MaxDays)
	line("- At most %d conditions in the whole rule.", MaxConditions)
	line("- At most %d items in one \"values\" list.", MaxValues)
	line("- A value is at most %d characters.", MaxValueRunes)
	line("")
	line("Allowed cities, spelled exactly as listed: %s.", joinQuoted(cities))
	return text.String()
}

func joinQuoted(names []string) string {
	quotedNames := make([]string, 0, len(names))
	for _, name := range names {
		quotedNames = append(quotedNames, strconv.Quote(name))
	}
	return strings.Join(quotedNames, ", ")
}
