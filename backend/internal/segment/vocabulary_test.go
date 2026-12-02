package segment

// Tests for the derived vocabulary, the structured-output schema and the
// prompt rules (slice D3). The schema is inspected after a JSON round trip, so
// the tests do not depend on the Go types the builder used.

import (
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"
)

var schemaTestCities = []string{"Ankara", "Bursa", "İstanbul", "İzmir"}

func sortedMapKeys[V any](items map[string]V) []string {
	return slices.Sorted(maps.Keys(items))
}

func sortedUnique(items []string) []string {
	return slices.Compact(slices.Sorted(slices.Values(items)))
}

func TestVocabularyListsAreSortedAndMatchWhitelistMaps(t *testing.T) {
	vocabulary := Vocabulary()

	lists := []struct {
		name string
		got  []string
		want []string
	}{
		{"group keys", vocabulary.GroupKeys, sortedMapKeys(groupKeys)},
		{"attributes", vocabulary.Attributes, sortedMapKeys(attributes)},
		{"events", vocabulary.Events, sortedMapKeys(events)},
	}
	for _, list := range lists {
		t.Run(list.name, func(t *testing.T) {
			if !slices.IsSorted(list.got) {
				t.Fatalf("not sorted ascending: %q", list.got)
			}
			if !slices.Equal(list.got, list.want) {
				t.Fatalf("got %q, want %q", list.got, list.want)
			}
		})
	}

	unions := []struct {
		name     string
		first    []string
		second   []string
		wantKeys []string
	}{
		{"attribute operators", vocabulary.SingleValueOperators, vocabulary.MultiValueOperators,
			sortedMapKeys(attributeOperators)},
		{"event operators", vocabulary.WindowOperators, vocabulary.LaterEventOperators,
			sortedMapKeys(eventOperators)},
	}
	for _, union := range unions {
		t.Run(union.name, func(t *testing.T) {
			if len(union.first) == 0 || len(union.second) == 0 {
				t.Fatalf("both halves must be non-empty: %q and %q", union.first, union.second)
			}
			for _, half := range [][]string{union.first, union.second} {
				if !slices.IsSorted(half) {
					t.Fatalf("not sorted ascending: %q", half)
				}
			}
			combined := slices.Concat(union.first, union.second)
			slices.Sort(combined)
			if len(slices.Compact(slices.Clone(combined))) != len(combined) {
				t.Fatalf("halves overlap: %q and %q", union.first, union.second)
			}
			if !slices.Equal(combined, union.wantKeys) {
				t.Fatalf("union = %q, want %q", combined, union.wantKeys)
			}
		})
	}
}

func TestVocabularyLimitsEqualConstants(t *testing.T) {
	want := Limits{
		MaxGroupDepth: MaxGroupDepth,
		MaxConditions: MaxConditions,
		MinDays:       MinDays,
		MaxDays:       MaxDays,
		MaxValues:     MaxValues,
		MaxValueRunes: MaxValueRunes,
	}
	if got := Vocabulary().Limits; got != want {
		t.Fatalf("limits = %+v, want %+v", got, want)
	}
}

func TestVocabularyOperatorSplitMatchesParse(t *testing.T) {
	vocabulary := Vocabulary()
	if len(vocabulary.SingleValueOperators) == 0 || len(vocabulary.MultiValueOperators) == 0 ||
		len(vocabulary.WindowOperators) == 0 || len(vocabulary.LaterEventOperators) == 0 {
		t.Fatalf("operator lists must all be non-empty: %+v", vocabulary)
	}

	attributeRule := func(operator, field, payload string) string {
		return `{"all": [{"attribute": "city", "op": "` + operator + `", "` + field + `": ` +
			payload + `}]}`
	}
	eventRule := func(operator string, withLater bool) string {
		later := ""
		if withLater {
			later = `"later_event": "purchase", `
		}
		return `{"all": [{"event": "add_to_cart", "op": "` + operator + `", ` + later +
			`"within_days": 7}]}`
	}

	var cases []struct {
		name     string
		rule     string
		accepted bool
	}
	add := func(name, rule string, accepted bool) {
		cases = append(cases, struct {
			name     string
			rule     string
			accepted bool
		}{name, rule, accepted})
	}
	for _, operator := range vocabulary.SingleValueOperators {
		add(operator+" with value", attributeRule(operator, "value", `"Ankara"`), true)
		add(operator+" with values", attributeRule(operator, "values", `["Ankara"]`), false)
	}
	for _, operator := range vocabulary.MultiValueOperators {
		add(operator+" with values", attributeRule(operator, "values", `["Ankara"]`), true)
		add(operator+" with value", attributeRule(operator, "value", `"Ankara"`), false)
	}
	for _, operator := range vocabulary.LaterEventOperators {
		add(operator+" with later_event", eventRule(operator, true), true)
		add(operator+" without later_event", eventRule(operator, false), false)
	}
	for _, operator := range vocabulary.WindowOperators {
		add(operator+" without later_event", eventRule(operator, false), true)
		add(operator+" with later_event", eventRule(operator, true), false)
	}

	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			_, errors := Parse([]byte(test.rule))
			if test.accepted && len(errors) != 0 {
				t.Fatalf("rejected %s: %+v", test.rule, errors)
			}
			if !test.accepted && len(errors) == 0 {
				t.Fatalf("accepted %s", test.rule)
			}
		})
	}
}

func TestOutputSchemaRejectsMissingCities(t *testing.T) {
	for name, cities := range map[string][]string{"nil": nil, "empty": {}} {
		t.Run(name, func(t *testing.T) {
			_, err := OutputSchema(cities)
			if !errors.Is(err, ErrNoCities) {
				t.Fatalf("err = %v, want ErrNoCities", err)
			}
		})
	}
}

func TestOutputSchemaCityValidation(t *testing.T) {
	tests := []struct {
		name    string
		cities  []string
		wantErr bool
	}{
		{"empty city", []string{"Ankara", ""}, true},
		{"65 runes", []string{"Ankara", strings.Repeat("İ", 65)}, true},
		{"64 runes", []string{"Ankara", strings.Repeat("İ", 64)}, false},
		{"64 ascii runes", []string{strings.Repeat("a", 64)}, false},
		{"nul", []string{"Ank" + string(rune(0x00)) + "ara"}, true},
		{"bell", []string{"Ank" + string(rune(0x07)) + "ara"}, true},
		{"newline", []string{"Ank" + string(rune(0x0A)) + "ara"}, true},
		{"unit separator", []string{"Ank" + string(rune(0x1F)) + "ara"}, true},
		{"delete", []string{"Ank" + string(rune(0x7F)) + "ara"}, true},
		{"duplicate", []string{"Ankara", "Bursa", "Ankara"}, true},
		{"valid list", schemaTestCities, false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			schema, err := OutputSchema(test.cities)
			if test.wantErr {
				if err == nil {
					t.Fatalf("accepted %q", test.cities)
				}
				return
			}
			if err != nil {
				t.Fatalf("rejected %q: %v", test.cities, err)
			}
			if len(schema) == 0 {
				t.Fatal("schema is empty")
			}
		})
	}
}

func TestOutputSchemaRootShape(t *testing.T) {
	schema := newSchemaView(t, schemaTestCities)
	root := schema.root

	if !hasSchemaType(root, "object") {
		t.Fatalf("root type = %v, want object", root["type"])
	}
	properties := asNode(root["properties"])
	wantNames := []string{"outcome", "rule", "unsupported_criteria"}
	if got := sortedMapKeys(properties); !slices.Equal(got, wantNames) {
		t.Fatalf("root properties = %q, want %q", got, wantNames)
	}
	var required []string
	for _, name := range asList(root["required"]) {
		required = append(required, name.(string))
	}
	if !slices.Equal(sortedUnique(required), wantNames) || len(required) != len(wantNames) {
		t.Fatalf("root required = %q, want %q", required, wantNames)
	}

	t.Run("outcome", func(t *testing.T) {
		got := sortedUnique(schema.leafStrings(asNode(properties["outcome"])))
		want := []string{"everyone", "rule", "too_vague"}
		if !slices.Equal(got, want) {
			t.Fatalf("outcome enum = %q, want %q", got, want)
		}
		if len(schema.leafStrings(asNode(properties["outcome"]))) != len(want) {
			t.Fatal("outcome enum has duplicates or extra values")
		}
	})

	t.Run("unsupported criteria", func(t *testing.T) {
		criteria := schema.resolve(asNode(properties["unsupported_criteria"]))
		if !hasSchemaType(criteria, "array") {
			t.Fatalf("type = %v, want array", criteria["type"])
		}
		items := schema.resolve(asNode(criteria["items"]))
		if !hasSchemaType(items, "string") {
			t.Fatalf("items type = %v, want string", items["type"])
		}
	})

	t.Run("rule", func(t *testing.T) {
		rule := schema.resolve(asNode(properties["rule"]))
		branches := asList(rule["anyOf"])
		if len(branches) == 0 {
			t.Fatalf("rule has no anyOf: %v", rule)
		}
		hasNull := slices.ContainsFunc(branches, func(branch any) bool {
			node := schema.resolve(asNode(branch))
			return len(node) == 1 && node["type"] == "null"
		})
		if !hasNull {
			t.Fatalf("no {\"type\":\"null\"} branch in %v", branches)
		}
	})
}

func TestOutputSchemaEveryObjectIsClosedAndFullyRequired(t *testing.T) {
	schema := newSchemaView(t, schemaTestCities)
	objects := 0
	forEachSchemaNode(schema.root, true, func(node schemaNode) {
		if !hasSchemaType(node, "object") && node["properties"] == nil {
			return
		}
		objects++
		if closed, ok := node["additionalProperties"].(bool); !ok || closed {
			t.Errorf("additionalProperties = %v, want false: %v", node["additionalProperties"], node)
		}
		var required []string
		for _, name := range asList(node["required"]) {
			required = append(required, name.(string))
		}
		slices.Sort(required)
		if want := sortedMapKeys(asNode(node["properties"])); !slices.Equal(required, want) {
			t.Errorf("required = %q, want every property %q", required, want)
		}
	})
	if objects < 3 {
		t.Fatalf("found only %d object schemas", objects)
	}
}

func TestOutputSchemaUsesOnlySupportedFeatures(t *testing.T) {
	schema := newSchemaView(t, schemaTestCities)
	forbidden := []string{
		"oneOf", "allOf", "not", "minimum", "maximum", "exclusiveMinimum", "exclusiveMaximum",
		"multipleOf", "minLength", "maxLength", "pattern", "maxItems", "uniqueItems",
	}

	t.Run("forbidden keywords", func(t *testing.T) {
		forEachSchemaNode(schema.root, true, func(node schemaNode) {
			for _, keyword := range forbidden {
				if _, present := node[keyword]; present {
					t.Errorf("keyword %q used in %v", keyword, node)
				}
			}
			if minimum, present := node["minItems"]; present {
				if count, ok := minimum.(float64); !ok || count > 1 {
					t.Errorf("minItems = %v, want at most 1", minimum)
				}
			}
		})
	})

	t.Run("anyOf stands alone", func(t *testing.T) {
		unions := 0
		forEachSchemaNode(schema.root, true, func(node schemaNode) {
			if _, present := node["anyOf"]; !present {
				return
			}
			unions++
			for _, sibling := range []string{"type", "properties"} {
				if _, present := node[sibling]; present {
					t.Errorf("anyOf next to %q: %v", sibling, node)
				}
			}
		})
		if unions == 0 {
			t.Fatal("no anyOf found; the nullable rule needs one")
		}
	})

	t.Run("refs are local and resolve", func(t *testing.T) {
		refs := 0
		forEachSchemaNode(schema.root, true, func(node schemaNode) {
			value, present := node["$ref"]
			if !present {
				return
			}
			refs++
			ref, ok := value.(string)
			name, local := strings.CutPrefix(ref, "#/$defs/")
			if !ok || !local || name == "" || strings.Contains(name, "/") {
				t.Errorf("$ref %v is not of the form #/$defs/<name>", value)
				return
			}
			if asNode(asNode(schema.root["$defs"])[name]) == nil {
				t.Errorf("$ref %q does not resolve", ref)
			}
		})
		if refs == 0 {
			t.Fatal("no $ref found; the nested groups need definitions")
		}
	})

	t.Run("no recursion", func(t *testing.T) {
		defs := asNode(schema.root["$defs"])
		graph := map[string][]string{}
		for name, definition := range defs {
			forEachSchemaNode(asNode(definition), false, func(node schemaNode) {
				if ref, ok := node["$ref"].(string); ok {
					target, _ := strings.CutPrefix(ref, "#/$defs/")
					graph[name] = append(graph[name], target)
				}
			})
		}
		const (
			inProgress = 1
			finished   = 2
		)
		state := map[string]int{}
		var visit func(name string) bool
		visit = func(name string) bool {
			switch state[name] {
			case inProgress:
				return true
			case finished:
				return false
			}
			state[name] = inProgress
			for _, next := range graph[name] {
				if visit(next) {
					t.Errorf("$ref cycle through %q", name)
					return true
				}
			}
			state[name] = finished
			return false
		}
		for _, name := range sortedMapKeys(defs) {
			visit(name)
		}
	})
}

func TestOutputSchemaEnumsMatchWhitelist(t *testing.T) {
	schema := newSchemaView(t, schemaTestCities)
	occurrences := schema.propertyValues()

	union := func(name string) []string {
		var all []string
		for _, values := range occurrences[name] {
			all = append(all, values...)
		}
		return sortedUnique(all)
	}

	t.Run("attribute", func(t *testing.T) {
		if got, want := union("attribute"), sortedMapKeys(attributes); !slices.Equal(got, want) {
			t.Fatalf("attribute values = %q, want %q", got, want)
		}
	})
	t.Run("event", func(t *testing.T) {
		if got, want := union("event"), sortedMapKeys(events); !slices.Equal(got, want) {
			t.Fatalf("event values = %q, want %q", got, want)
		}
	})
	t.Run("later_event", func(t *testing.T) {
		if got, want := union("later_event"), sortedMapKeys(events); !slices.Equal(got, want) {
			t.Fatalf("later_event values = %q, want %q", got, want)
		}
	})
	t.Run("op", func(t *testing.T) {
		want := sortedUnique(slices.Concat(sortedMapKeys(attributeOperators), sortedMapKeys(eventOperators)))
		if got := union("op"); !slices.Equal(got, want) {
			t.Fatalf("op values = %q, want %q", got, want)
		}
	})
	for _, name := range []string{"value", "values"} {
		t.Run("city "+name+" in given order", func(t *testing.T) {
			if len(occurrences[name]) == 0 {
				t.Fatalf("no %q property in the schema", name)
			}
			for _, got := range occurrences[name] {
				if !slices.Equal(got, schemaTestCities) {
					t.Fatalf("%s enum = %q, want %q", name, got, schemaTestCities)
				}
			}
		})
	}
	t.Run("group keys", func(t *testing.T) {
		var names []string
		schema.expand(schema.root, 0, func(node schemaNode) {
			if !isGroupSchema(node) {
				return
			}
			for name := range asNode(node["properties"]) {
				if _, known := groupKeys[name]; !known {
					t.Errorf("group object has non-group property %q", name)
				}
				names = append(names, name)
			}
		})
		if got, want := sortedUnique(names), sortedMapKeys(groupKeys); !slices.Equal(got, want) {
			t.Fatalf("group property names = %q, want %q", got, want)
		}
	})
}

func TestOutputSchemaSampleConditionsParse(t *testing.T) {
	schema := newSchemaView(t, schemaTestCities)
	samples := schema.conditionSamples()
	if len(samples) == 0 {
		t.Fatal("no condition object reachable in the schema")
	}

	seenOperators := map[string]bool{}
	for _, sample := range samples {
		encoded, err := json.Marshal(map[string]any{"all": []any{sample}})
		if err != nil {
			t.Fatalf("marshal sample: %v", err)
		}
		if _, errors := Parse(encoded); len(errors) != 0 {
			t.Errorf("Parse rejected %s: %+v", encoded, errors)
		}
		seenOperators[sample["op"].(string)] = true
	}

	want := sortedUnique(slices.Concat(sortedMapKeys(attributeOperators), sortedMapKeys(eventOperators)))
	if got := sortedMapKeys(seenOperators); !slices.Equal(got, want) {
		t.Fatalf("operators covered by samples = %q, want %q", got, want)
	}
}

func TestOutputSchemaNestingReachesExactlyMaxGroupDepth(t *testing.T) {
	schema := newSchemaView(t, schemaTestCities)

	if got := schema.groupDepth(schema.root, 0); got != MaxGroupDepth {
		t.Fatalf("deepest reachable group = %d, want %d", got, MaxGroupDepth)
	}

	instance := schema.deepestRule(asNode(asNode(schema.root["properties"])["rule"]))
	if got := nestingOf(instance); got != MaxGroupDepth {
		t.Fatalf("deepest instance nests %d groups, want %d", got, MaxGroupDepth)
	}
	encoded, err := json.Marshal(instance)
	if err != nil {
		t.Fatalf("marshal instance: %v", err)
	}
	if _, errors := Parse(encoded); len(errors) != 0 {
		t.Fatalf("Parse rejected the deepest instance %s: %+v", encoded, errors)
	}
}

func TestOutputSchemaComplexityStaysWithinDocumentedLimits(t *testing.T) {
	const (
		maxUnions    = 16
		maxOptionals = 24
	)
	schema := newSchemaView(t, schemaTestCities)

	var unions, optionals int
	schema.expand(schema.root, 0, func(node schemaNode) {
		_, hasAnyOf := node["anyOf"]
		if hasAnyOf || asList(node["type"]) != nil {
			unions++
		}
		required := map[string]bool{}
		for _, name := range asList(node["required"]) {
			required[name.(string)] = true
		}
		for name := range asNode(node["properties"]) {
			if !required[name] {
				optionals++
			}
		}
	})
	t.Logf("unions = %d (limit %d), optional properties = %d (limit %d)",
		unions, maxUnions, optionals, maxOptionals)

	if unions > maxUnions {
		t.Errorf("unions = %d, API limit is %d", unions, maxUnions)
	}
	if optionals > maxOptionals {
		t.Errorf("optional properties = %d, API limit is %d", optionals, maxOptionals)
	}
	if unions != 15 {
		t.Errorf("unions = %d, this design has exactly 15", unions)
	}
	if optionals != 0 {
		t.Errorf("optional properties = %d, this design has none", optionals)
	}
}

func TestOutputSchemaMarshalsDeterministically(t *testing.T) {
	marshal := func() []byte {
		schema, err := OutputSchema(schemaTestCities)
		if err != nil {
			t.Fatalf("OutputSchema: %v", err)
		}
		encoded, err := json.Marshal(schema)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		return encoded
	}
	first, second := marshal(), marshal()
	if len(first) < 2 {
		t.Fatalf("schema JSON is empty: %s", first)
	}
	if string(first) != string(second) {
		t.Fatal("two calls with the same cities produced different JSON")
	}
}

func TestPromptRulesStatesLimitsVocabularyAndCities(t *testing.T) {
	prompt := PromptRules(schemaTestCities)
	vocabulary := Vocabulary()

	t.Run("limits as decimal text", func(t *testing.T) {
		lines := strings.Split(prompt, "\n")
		for name, want := range map[string]string{
			"MaxGroupDepth": "Groups nest at most " + strconv.Itoa(MaxGroupDepth) +
				" levels deep, the outermost group being level 1. A group has at least one child.",
			"MinDays and MaxDays": "- within_days is a whole number from " + strconv.Itoa(MinDays) +
				" to " + strconv.Itoa(MaxDays) + ".",
			"MaxConditions": "- At most " + strconv.Itoa(MaxConditions) + " conditions in the whole rule.",
			"MaxValues":     "- At most " + strconv.Itoa(MaxValues) + ` items in one "values" list.`,
			"MaxValueRunes": "- A value is at most " + strconv.Itoa(MaxValueRunes) + " characters.",
		} {
			if !slices.Contains(lines, want) {
				t.Errorf("prompt has no line for %s equal to %q", name, want)
			}
		}
	})

	t.Run("every vocabulary name", func(t *testing.T) {
		names := slices.Concat(vocabulary.GroupKeys, vocabulary.Attributes, vocabulary.Events,
			vocabulary.SingleValueOperators, vocabulary.MultiValueOperators,
			vocabulary.WindowOperators, vocabulary.LaterEventOperators)
		if len(names) == 0 {
			t.Fatal("vocabulary is empty")
		}
		for _, name := range names {
			if !strings.Contains(prompt, name) {
				t.Errorf("prompt does not contain %q", name)
			}
		}
	})

	t.Run("cities in given order", func(t *testing.T) {
		assertCitiesInOrder(t, prompt, schemaTestCities)
	})
}

func TestPromptRulesIsDeterministicAndDependsOnCities(t *testing.T) {
	first := PromptRules(schemaTestCities)
	if first == "" {
		t.Fatal("prompt is empty")
	}
	if second := PromptRules(schemaTestCities); first != second {
		t.Fatal("same cities produced different prompts")
	}
	if other := PromptRules([]string{"Adana", "Mersin"}); other == first {
		t.Fatal("different city lists produced the same prompt")
	}
}

func assertCitiesInOrder(t *testing.T, text string, cities []string) {
	t.Helper()
	previous := -1
	for _, city := range cities {
		index := strings.Index(text, city)
		if index < 0 {
			t.Fatalf("text does not contain city %q", city)
		}
		if index <= previous {
			t.Fatalf("city %q at %d is not after the previous city at %d", city, index, previous)
		}
		previous = index
	}
}

type schemaNode = map[string]any

type schemaView struct {
	t    *testing.T
	root schemaNode
}

const maxSchemaExpansionDepth = 64

// newSchemaView builds the schema and normalizes it through JSON so every
// object is a map[string]any and every list is a []any.
func newSchemaView(t *testing.T, cities []string) *schemaView {
	t.Helper()
	schema, err := OutputSchema(cities)
	if err != nil {
		t.Fatalf("OutputSchema(%q): %v", cities, err)
	}
	encoded, err := json.Marshal(schema)
	if err != nil {
		t.Fatalf("marshal schema: %v", err)
	}
	var root schemaNode
	if err := json.Unmarshal(encoded, &root); err != nil || len(root) == 0 {
		t.Fatalf("schema JSON %s does not decode to an object: %v", encoded, err)
	}
	return &schemaView{t: t, root: root}
}

func asNode(value any) schemaNode {
	node, _ := value.(map[string]any)
	return node
}

func asList(value any) []any {
	list, _ := value.([]any)
	return list
}

func hasSchemaType(node schemaNode, kind string) bool {
	if node["type"] == kind {
		return true
	}
	return slices.Contains(asList(node["type"]), any(kind))
}

func isGroupSchema(node schemaNode) bool {
	for name := range asNode(node["properties"]) {
		if _, known := groupKeys[name]; known {
			return true
		}
	}
	return false
}

func isConditionSchema(node schemaNode) bool {
	return asNode(node["properties"])["op"] != nil
}

// childSchemas lists the direct subschemas of a node, without following $ref.
func childSchemas(node schemaNode) []schemaNode {
	var children []schemaNode
	add := func(value any) {
		if child := asNode(value); child != nil {
			children = append(children, child)
		}
	}
	properties := asNode(node["properties"])
	for _, name := range sortedMapKeys(properties) {
		add(properties[name])
	}
	add(node["items"])
	for _, branch := range asList(node["anyOf"]) {
		add(branch)
	}
	add(node["additionalProperties"])
	return children
}

func forEachSchemaNode(node schemaNode, includeDefs bool, visit func(schemaNode)) {
	visit(node)
	for _, child := range childSchemas(node) {
		forEachSchemaNode(child, includeDefs, visit)
	}
	if includeDefs {
		definitions := asNode(node["$defs"])
		for _, name := range sortedMapKeys(definitions) {
			forEachSchemaNode(asNode(definitions[name]), includeDefs, visit)
		}
	}
}

func (s *schemaView) resolve(node schemaNode) schemaNode {
	s.t.Helper()
	for range 8 {
		ref, isRef := node["$ref"].(string)
		if !isRef {
			return node
		}
		name, local := strings.CutPrefix(ref, "#/$defs/")
		if !local || name == "" || strings.Contains(name, "/") {
			s.t.Fatalf("$ref %q is not local", ref)
		}
		node = asNode(asNode(s.root["$defs"])[name])
		if node == nil {
			s.t.Fatalf("$ref %q does not resolve", ref)
		}
	}
	s.t.Fatal("$ref chain too long")
	return nil
}

// expand visits the root and every subschema with each $ref replaced by its
// target, the way the API counts complexity. A cycle fails the test.
func (s *schemaView) expand(node schemaNode, depth int, visit func(schemaNode)) {
	s.t.Helper()
	if depth > maxSchemaExpansionDepth {
		s.t.Fatalf("schema expands deeper than %d levels; recursive $ref?", maxSchemaExpansionDepth)
	}
	resolved := s.resolve(node)
	visit(resolved)
	for _, child := range childSchemas(resolved) {
		s.expand(child, depth+1, visit)
	}
}

// leafStrings returns the enum and const strings of a schema, looking through
// arrays (items) and unions (anyOf), in declaration order.
func (s *schemaView) leafStrings(node schemaNode) []string {
	s.t.Helper()
	node = s.resolve(node)
	var values []string
	for _, item := range asList(node["enum"]) {
		if text, ok := item.(string); ok {
			values = append(values, text)
		}
	}
	if text, ok := node["const"].(string); ok {
		values = append(values, text)
	}
	if items := asNode(node["items"]); items != nil {
		values = append(values, s.leafStrings(items)...)
	}
	for _, branch := range asList(node["anyOf"]) {
		values = append(values, s.leafStrings(asNode(branch))...)
	}
	return values
}

// propertyValues maps a property name to one entry per occurrence in the
// expanded schema; each entry holds that occurrence's enum/const strings.
func (s *schemaView) propertyValues() map[string][][]string {
	s.t.Helper()
	occurrences := map[string][][]string{}
	s.expand(s.root, 0, func(node schemaNode) {
		properties := asNode(node["properties"])
		for _, name := range sortedMapKeys(properties) {
			occurrences[name] = append(occurrences[name], s.leafStrings(asNode(properties[name])))
		}
	})
	return occurrences
}

func (s *schemaView) sampleValue(node schemaNode) any {
	s.t.Helper()
	node = s.resolve(node)
	if values := asList(node["enum"]); len(values) > 0 {
		return values[0]
	}
	if value, present := node["const"]; present {
		return value
	}
	for _, branch := range asList(node["anyOf"]) {
		if candidate := s.resolve(asNode(branch)); !hasSchemaType(candidate, "null") {
			return s.sampleValue(candidate)
		}
	}
	switch {
	case hasSchemaType(node, "integer"), hasSchemaType(node, "number"):
		return float64(30)
	case hasSchemaType(node, "array"):
		return []any{s.sampleValue(asNode(node["items"]))}
	case hasSchemaType(node, "string"):
		return "x"
	}
	s.t.Fatalf("cannot build a sample for %v", node)
	return nil
}

// sampleCondition builds one instance of a condition object for the given op.
// When event and later_event would be the same event, later_event takes
// another allowed value, so the sample does not depend on how Parse treats a
// repeated event.
func (s *schemaView) sampleCondition(node schemaNode, operator string) map[string]any {
	s.t.Helper()
	properties := asNode(node["properties"])
	instance := map[string]any{}
	for name, property := range properties {
		instance[name] = s.sampleValue(asNode(property))
	}
	instance["op"] = operator
	event, hasEvent := instance["event"].(string)
	later, hasLater := instance["later_event"].(string)
	if hasEvent && hasLater && event == later {
		for _, candidate := range s.leafStrings(asNode(properties["later_event"])) {
			if candidate != event {
				instance["later_event"] = candidate
				break
			}
		}
	}
	return instance
}

// conditionSamples returns one instance per reachable condition object and
// per op value of that object, without duplicates.
func (s *schemaView) conditionSamples() []map[string]any {
	s.t.Helper()
	var samples []map[string]any
	seen := map[string]bool{}
	s.expand(s.root, 0, func(node schemaNode) {
		if !isConditionSchema(node) {
			return
		}
		for _, operator := range s.leafStrings(asNode(asNode(node["properties"])["op"])) {
			sample := s.sampleCondition(node, operator)
			encoded, err := json.Marshal(sample)
			if err != nil {
				s.t.Fatalf("marshal sample: %v", err)
			}
			if !seen[string(encoded)] {
				seen[string(encoded)] = true
				samples = append(samples, sample)
			}
		}
	})
	return samples
}

// groupDepth is the deepest number of group objects on any path through the
// expanded schema.
func (s *schemaView) groupDepth(node schemaNode, depth int) int {
	s.t.Helper()
	if depth > maxSchemaExpansionDepth {
		s.t.Fatalf("schema expands deeper than %d levels; recursive $ref?", maxSchemaExpansionDepth)
	}
	node = s.resolve(node)
	if isGroupSchema(node) {
		depth++
	}
	deepest := depth
	for _, child := range childSchemas(node) {
		deepest = max(deepest, s.groupDepth(child, depth))
	}
	return deepest
}

// deepestRule builds an instance that takes a group branch whenever the schema
// offers one, and a condition otherwise.
func (s *schemaView) deepestRule(node schemaNode) any {
	s.t.Helper()
	node = s.resolve(node)
	if branches := asList(node["anyOf"]); branches != nil {
		var condition schemaNode
		for _, branch := range branches {
			candidate := s.resolve(asNode(branch))
			if isGroupSchema(candidate) {
				return s.deepestRule(candidate)
			}
			if condition == nil && isConditionSchema(candidate) {
				condition = candidate
			}
		}
		if condition == nil {
			s.t.Fatalf("anyOf has neither a group nor a condition branch: %v", branches)
		}
		return s.deepestRule(condition)
	}
	if isConditionSchema(node) {
		operators := s.leafStrings(asNode(asNode(node["properties"])["op"]))
		if len(operators) == 0 {
			s.t.Fatalf("condition has no op values: %v", node)
		}
		return s.sampleCondition(node, operators[0])
	}
	if !isGroupSchema(node) {
		s.t.Fatalf("schema node is neither group nor condition: %v", node)
	}
	instance := map[string]any{}
	properties := asNode(node["properties"])
	for _, name := range sortedMapKeys(properties) {
		items := asNode(s.resolve(asNode(properties[name]))["items"])
		instance[name] = []any{s.deepestRule(items)}
	}
	return instance
}

func nestingOf(instance any) int {
	group, ok := instance.(map[string]any)
	if !ok {
		return 0
	}
	deepest := 0
	for name, children := range group {
		if _, isGroupKey := groupKeys[name]; !isGroupKey {
			continue
		}
		for _, child := range asList(children) {
			deepest = max(deepest, nestingOf(child))
		}
		return deepest + 1
	}
	return 0
}
