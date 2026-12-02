package segment

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Error codes. They are part of the API response and, from D3 on, of the
// repair prompt (DECISIONS #24).
const (
	CodeTooLarge          = "too_large"
	CodeInvalidUTF8       = "invalid_utf8"
	CodeInvalidJSON       = "invalid_json"
	CodeTrailingData      = "trailing_data"
	CodeDuplicateKey      = "duplicate_key"
	CodeTooDeep           = "too_deep"
	CodeInvalidType       = "invalid_type"
	CodeRootNotGroup      = "root_not_group"
	CodeUnknownNode       = "unknown_node"
	CodeUnknownKey        = "unknown_key"
	CodeMissingKey        = "missing_key"
	CodeUnknownAttribute  = "unknown_attribute"
	CodeUnknownEvent      = "unknown_event"
	CodeUnknownOperator   = "unknown_operator"
	CodeEmptyGroup        = "empty_group"
	CodeTooManyConditions = "too_many_conditions"
	CodeTooManyValues     = "too_many_values"
	CodeOutOfRange        = "out_of_range"
	CodeInvalidValue      = "invalid_value"
)

// Error is one validation problem, located by a JSONPath-like path.
type Error struct {
	Path    string `json:"path"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Parse validates rule JSON and returns the typed rule. It reports every
// problem it finds; a rule with any error is rejected as a whole.
func Parse(data []byte) (Rule, []Error) {
	if len(data) > MaxBodyBytes {
		return Rule{}, []Error{{Path: "$", Code: CodeTooLarge,
			Message: fmt.Sprintf("rule is %d bytes, limit is %d", len(data), MaxBodyBytes)}}
	}
	if !utf8.Valid(data) {
		return Rule{}, []Error{{Path: "$", Code: CodeInvalidUTF8, Message: "rule is not valid UTF-8"}}
	}
	if syntaxError := checkSyntax(data); syntaxError != nil {
		return Rule{}, []Error{*syntaxError}
	}

	parser := &parser{}
	root := parser.parseRoot(data)
	if parser.conditions > MaxConditions {
		parser.fail("$", CodeTooManyConditions,
			fmt.Sprintf("rule has %d conditions, limit is %d", parser.conditions, MaxConditions))
	}
	if len(parser.errors) > 0 {
		return Rule{}, parser.errors
	}
	return Rule{root: root}, nil
}

// checkSyntax walks the raw tokens once. encoding/json silently keeps the last
// of duplicate keys, so duplicates are caught here, together with trailing
// data and excessive nesting.
func checkSyntax(data []byte) *Error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	if syntaxError := walkValue(decoder, "$", 0); syntaxError != nil {
		return syntaxError
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return &Error{Path: "$", Code: CodeTrailingData, Message: "unexpected data after the rule"}
	}
	return nil
}

func walkValue(decoder *json.Decoder, path string, depth int) *Error {
	token, err := decoder.Token()
	if err != nil {
		return &Error{Path: path, Code: CodeInvalidJSON, Message: "malformed JSON: " + err.Error()}
	}
	delimiter, isDelimiter := token.(json.Delim)
	if !isDelimiter {
		return nil
	}
	if depth+1 > maxJSONDepth {
		return &Error{Path: path, Code: CodeTooDeep,
			Message: fmt.Sprintf("JSON nesting exceeds %d levels", maxJSONDepth)}
	}

	switch delimiter {
	case '{':
		seen := make(map[string]bool)
		for decoder.More() {
			keyToken, err := decoder.Token()
			if err != nil {
				return &Error{Path: path, Code: CodeInvalidJSON, Message: "malformed JSON: " + err.Error()}
			}
			key := keyToken.(string)
			keyPath := childPath(path, key)
			if seen[key] {
				return &Error{Path: keyPath, Code: CodeDuplicateKey, Message: "key appears more than once"}
			}
			seen[key] = true
			if syntaxError := walkValue(decoder, keyPath, depth+1); syntaxError != nil {
				return syntaxError
			}
		}
	case '[':
		for index := 0; decoder.More(); index++ {
			if syntaxError := walkValue(decoder, indexPath(path, index), depth+1); syntaxError != nil {
				return syntaxError
			}
		}
	}
	if _, err := decoder.Token(); err != nil {
		return &Error{Path: path, Code: CodeInvalidJSON, Message: "malformed JSON: " + err.Error()}
	}
	return nil
}

type parser struct {
	errors     []Error
	conditions int
}

func (p *parser) fail(path, code, message string) {
	p.errors = append(p.errors, Error{Path: path, Code: code, Message: message})
}

func (p *parser) parseRoot(data []byte) *group {
	fields, ok := p.decodeObject("$", data)
	if !ok {
		return nil
	}
	if !hasAnyKey(fields, groupKeys) {
		p.fail("$", CodeRootNotGroup, `rule must be a group: {"all": [...]} or {"any": [...]}`)
		return nil
	}
	return p.parseGroup("$", fields, 1)
}

func (p *parser) parseNode(path string, raw json.RawMessage, depth int) node {
	fields, ok := p.decodeObject(path, raw)
	if !ok {
		return nil
	}
	switch {
	case hasAnyKey(fields, groupKeys):
		if group := p.parseGroup(path, fields, depth); group != nil {
			return group
		}
		return nil
	case hasKey(fields, "attribute"):
		p.conditions++
		if condition := p.parseAttributeCondition(path, fields); condition != nil {
			return condition
		}
		return nil
	case hasKey(fields, "event"):
		p.conditions++
		if condition := p.parseEventCondition(path, fields); condition != nil {
			return condition
		}
		return nil
	default:
		p.fail(path, CodeUnknownNode,
			`node must be a group ("all" or "any") or a condition ("attribute" or "event")`)
		return nil
	}
}

func (p *parser) parseGroup(path string, fields map[string]json.RawMessage, depth int) *group {
	if depth > MaxGroupDepth {
		p.fail(path, CodeTooDeep, fmt.Sprintf("groups nest deeper than %d levels", MaxGroupDepth))
		return nil
	}

	var key string
	for candidate := range groupKeys {
		if hasKey(fields, candidate) {
			if key != "" {
				p.fail(path, CodeInvalidValue, `group has both "all" and "any"`)
				return nil
			}
			key = candidate
		}
	}
	if !p.checkKeys(path, fields, []string{key}, nil) {
		return nil
	}

	childrenPath := childPath(path, key)
	children, ok := p.decodeArray(childrenPath, fields[key])
	if !ok {
		return nil
	}
	if len(children) == 0 {
		p.fail(childrenPath, CodeEmptyGroup, "group has no conditions")
		return nil
	}

	parsed := &group{kind: groupKeys[key]}
	valid := true
	for index, child := range children {
		childNode := p.parseNode(indexPath(childrenPath, index), child, depth+1)
		if childNode == nil {
			valid = false
			continue
		}
		parsed.children = append(parsed.children, childNode)
	}
	if !valid {
		return nil
	}
	return parsed
}

func (p *parser) parseAttributeCondition(path string, fields map[string]json.RawMessage) *attributeCondition {
	attributeName, attributeOK := p.decodeString(childPath(path, "attribute"), fields["attribute"])
	parsedAttribute, known := attributes[attributeName]
	if attributeOK && !known {
		p.fail(childPath(path, "attribute"), CodeUnknownAttribute,
			"unknown attribute "+quoted(attributeName)+"; allowed: "+allowedNames(attributes))
	}
	attributeOK = attributeOK && known

	operatorName, operatorOK := p.decodeRequiredString(path, fields, "op")
	parsedOperator, knownOperator := attributeOperators[operatorName]
	if operatorOK && !knownOperator {
		p.fail(childPath(path, "op"), CodeUnknownOperator,
			"unknown attribute operator "+quoted(operatorName)+"; allowed: "+allowedNames(attributeOperators))
	}
	operatorOK = operatorOK && knownOperator

	// Without a known operator the value key is ambiguous: either one is
	// allowed, and whichever is present is still checked.
	required := []string{"attribute"}
	optional := []string{"op"}
	switch {
	case !operatorOK:
		optional = append(optional, "value", "values")
	case parsedOperator.takesSingleValue():
		required = append(required, "value")
	default:
		required = append(required, "values")
	}
	keysOK := p.checkKeys(path, fields, required, optional)
	allowed := slices.Concat(required, optional)

	condition := &attributeCondition{attribute: parsedAttribute, operator: parsedOperator}
	valuesOK := true
	if raw, present := fields["value"]; present && slices.Contains(allowed, "value") {
		value, ok := p.decodeValue(childPath(path, "value"), raw)
		condition.values = []string{value}
		valuesOK = valuesOK && ok
	}
	if raw, present := fields["values"]; present && slices.Contains(allowed, "values") {
		values, ok := p.decodeValues(childPath(path, "values"), raw)
		condition.values = values
		valuesOK = valuesOK && ok
	}
	if !attributeOK || !operatorOK || !keysOK || !valuesOK {
		return nil
	}
	return condition
}

func (p *parser) parseEventCondition(path string, fields map[string]json.RawMessage) *eventCondition {
	parsedEvent, eventOK := p.decodeEvent(childPath(path, "event"), fields["event"])

	operatorName, operatorOK := p.decodeRequiredString(path, fields, "op")
	parsedOperator, knownOperator := eventOperators[operatorName]
	if operatorOK && !knownOperator {
		p.fail(childPath(path, "op"), CodeUnknownOperator,
			"unknown event operator "+quoted(operatorName)+"; allowed: "+allowedNames(eventOperators))
	}
	operatorOK = operatorOK && knownOperator

	required := []string{"event", "within_days"}
	optional := []string{"op"}
	switch {
	case !operatorOK:
		optional = append(optional, "later_event")
	case parsedOperator.takesLaterEvent():
		required = append(required, "later_event")
	}
	keysOK := p.checkKeys(path, fields, required, optional)
	allowed := slices.Concat(required, optional)

	condition := &eventCondition{event: parsedEvent, operator: parsedOperator}
	daysOK := false
	if raw, present := fields["within_days"]; present {
		condition.withinDays, daysOK = p.decodeDays(childPath(path, "within_days"), raw)
	}
	laterOK := true
	if raw, present := fields["later_event"]; present && slices.Contains(allowed, "later_event") {
		condition.laterEvent, laterOK = p.decodeEvent(childPath(path, "later_event"), raw)
	}
	if !eventOK || !operatorOK || !keysOK || !daysOK || !laterOK {
		return nil
	}
	return condition
}

// checkKeys rejects every key outside required and optional and reports every
// missing required key. "op" is optional here because decodeRequiredString
// already reports it when missing.
func (p *parser) checkKeys(path string, fields map[string]json.RawMessage, required, optional []string) bool {
	ok := true
	for _, key := range sortedKeys(fields) {
		if !slices.Contains(required, key) && !slices.Contains(optional, key) {
			p.fail(childPath(path, key), CodeUnknownKey, "unknown key "+quoted(key))
			ok = false
		}
	}
	for _, key := range required {
		if !hasKey(fields, key) {
			p.fail(childPath(path, key), CodeMissingKey, "missing key "+quoted(key))
			ok = false
		}
	}
	return ok
}

func (p *parser) decodeObject(path string, raw json.RawMessage) (map[string]json.RawMessage, bool) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || raw[0] != '{' {
		p.fail(path, CodeInvalidType, "expected an object")
		return nil, false
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		p.fail(path, CodeInvalidJSON, "malformed object")
		return nil, false
	}
	return fields, true
}

func (p *parser) decodeArray(path string, raw json.RawMessage) ([]json.RawMessage, bool) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || raw[0] != '[' {
		p.fail(path, CodeInvalidType, "expected an array")
		return nil, false
	}
	var items []json.RawMessage
	if err := json.Unmarshal(raw, &items); err != nil {
		p.fail(path, CodeInvalidJSON, "malformed array")
		return nil, false
	}
	return items, true
}

func (p *parser) decodeString(path string, raw json.RawMessage) (string, bool) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || raw[0] != '"' {
		p.fail(path, CodeInvalidType, "expected a string")
		return "", false
	}
	var value string
	if err := json.Unmarshal(raw, &value); err != nil {
		p.fail(path, CodeInvalidJSON, "malformed string")
		return "", false
	}
	return value, true
}

func (p *parser) decodeRequiredString(path string, fields map[string]json.RawMessage, key string) (string, bool) {
	raw, present := fields[key]
	if !present {
		p.fail(childPath(path, key), CodeMissingKey, "missing key "+quoted(key))
		return "", false
	}
	return p.decodeString(childPath(path, key), raw)
}

func (p *parser) decodeEvent(path string, raw json.RawMessage) (eventType, bool) {
	name, ok := p.decodeString(path, raw)
	if !ok {
		return 0, false
	}
	parsed, known := events[name]
	if !known {
		p.fail(path, CodeUnknownEvent, "unknown event "+quoted(name)+"; allowed: "+allowedNames(events))
		return 0, false
	}
	return parsed, true
}

// decodeValue accepts a user value such as a city name. It is only ever bound
// as a query parameter, but it still has to be a plain, short, printable string.
func (p *parser) decodeValue(path string, raw json.RawMessage) (string, bool) {
	value, ok := p.decodeString(path, raw)
	if !ok {
		return "", false
	}
	if code, message := valueProblem(value); code != "" {
		p.fail(path, code, message)
		return "", false
	}
	return value, true
}

// valueProblem returns the error code and message for a value Parse rejects,
// or empty strings for an acceptable value. OutputSchema applies it to cities.
func valueProblem(value string) (string, string) {
	switch {
	case value == "":
		return CodeInvalidValue, "value is empty"
	case utf8.RuneCountInString(value) > MaxValueRunes:
		return CodeOutOfRange, fmt.Sprintf("value is longer than %d characters", MaxValueRunes)
	}
	for _, character := range value {
		// encoding/json turns lone surrogate escapes into U+FFFD; reject them
		// instead of passing a silently altered value on.
		if character == utf8.RuneError || unicode.IsControl(character) || unicode.Is(unicode.Cf, character) {
			return CodeInvalidValue, "value contains a control, format or replacement character"
		}
	}
	return "", ""
}

func (p *parser) decodeValues(path string, raw json.RawMessage) ([]string, bool) {
	items, ok := p.decodeArray(path, raw)
	if !ok {
		return nil, false
	}
	switch {
	case len(items) == 0:
		p.fail(path, CodeInvalidValue, "values is empty")
		return nil, false
	case len(items) > MaxValues:
		p.fail(path, CodeTooManyValues, fmt.Sprintf("values has %d items, limit is %d", len(items), MaxValues))
		return nil, false
	}
	values := make([]string, 0, len(items))
	valid := true
	for index, item := range items {
		value, ok := p.decodeValue(indexPath(path, index), item)
		if !ok {
			valid = false
			continue
		}
		values = append(values, value)
	}
	return values, valid
}

var integerPattern = regexp.MustCompile(`^-?[0-9]+$`)

// decodeDays accepts only a JSON integer literal: 30.5, 3e1 and "30" are
// rejected rather than coerced.
func (p *parser) decodeDays(path string, raw json.RawMessage) (int32, bool) {
	raw = bytes.TrimSpace(raw)
	if !integerPattern.Match(raw) {
		p.fail(path, CodeInvalidType, "expected an integer number of days")
		return 0, false
	}
	days, err := strconv.ParseInt(string(raw), 10, 32)
	if err != nil || days < MinDays || days > MaxDays {
		p.fail(path, CodeOutOfRange, fmt.Sprintf("days must be between %d and %d", MinDays, MaxDays))
		return 0, false
	}
	return int32(days), true
}

func hasKey(fields map[string]json.RawMessage, key string) bool {
	_, present := fields[key]
	return present
}

func hasAnyKey[V any](fields map[string]json.RawMessage, keys map[string]V) bool {
	for key := range keys {
		if hasKey(fields, key) {
			return true
		}
	}
	return false
}

func sortedKeys[V any](values map[string]V) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}

func allowedNames[V any](whitelist map[string]V) string {
	return strings.Join(sortedKeys(whitelist), ", ")
}

var plainKeyPattern = regexp.MustCompile(`^[a-z_]{1,32}$`)

func childPath(path, key string) string {
	if plainKeyPattern.MatchString(key) {
		return path + "." + key
	}
	return path + "[" + quoted(key) + "]"
}

func indexPath(path string, index int) string {
	return path + "[" + strconv.Itoa(index) + "]"
}

// quoted echoes input back in messages, shortened so an attacker-sized key
// cannot bloat a response or a repair prompt.
func quoted(value string) string {
	const limit = 40
	if utf8.RuneCountInString(value) > limit {
		runes := []rune(value)
		value = string(runes[:limit]) + "…"
	}
	return strconv.Quote(value)
}
