package segmentgen

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"smart-campaign-composer/backend/internal/segment"
)

const (
	envelopePath = "proposal"

	keyOutcome  = "outcome"
	keyRule     = "rule"
	keyCriteria = "unsupported_criteria"
)

// parsedProposal is an envelope without errors.
type parsedProposal struct {
	outcome  string
	rawRule  json.RawMessage
	rule     segment.Rule
	criteria []string
}

// parseProposal validates the envelope and the rule in it. It reports every
// problem it finds; a proposal with any error is rejected as a whole.
func parseProposal(text string, cities []string) (parsedProposal, []segment.Error) {
	fields, found := readEnvelope(text)
	if fields == nil {
		return parsedProposal{}, found
	}
	var proposal parsedProposal
	outcomeKnown := false
	if raw, present := fields[keyOutcome]; present {
		var problem *segment.Error
		proposal.outcome, problem = parseOutcome(raw)
		if problem != nil {
			found = append(found, *problem)
		}
		outcomeKnown = problem == nil
	}
	if raw, present := fields[keyCriteria]; present {
		criteria, problems := parseCriteria(raw)
		proposal.criteria = criteria
		found = append(found, problems...)
	}
	if raw, present := fields[keyRule]; present && outcomeKnown {
		rule, problems := parseRule(proposal.outcome, raw, cities)
		proposal.rule, proposal.rawRule = rule, raw
		found = append(found, problems...)
	}
	if len(found) > 0 {
		return parsedProposal{}, found
	}
	return proposal, nil
}

// readEnvelope splits the envelope into its known keys. encoding/json matches
// struct fields case-insensitively and keeps the last of duplicate keys, so
// the keys are read token by token. It returns nil fields when the text is not
// exactly one JSON object.
func readEnvelope(text string) (map[string]json.RawMessage, []segment.Error) {
	malformed := []segment.Error{{Path: envelopePath, Code: segment.CodeInvalidJSON, Message: "answer is not valid JSON"}}
	decoder := json.NewDecoder(strings.NewReader(text))
	start, err := decoder.Token()
	if err != nil {
		return nil, malformed
	}
	if start != json.Delim('{') {
		return nil, []segment.Error{{Path: envelopePath, Code: segment.CodeInvalidType, Message: "answer must be an object"}}
	}

	var found []segment.Error
	fields := make(map[string]json.RawMessage)
	seen := make(map[string]bool)
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return nil, malformed
		}
		key, isString := token.(string)
		if !isString {
			return nil, malformed
		}
		var raw json.RawMessage
		if err := decoder.Decode(&raw); err != nil {
			return nil, malformed
		}
		switch {
		case seen[key]:
			found = append(found, segment.Error{Path: keyPath(key), Code: segment.CodeDuplicateKey,
				Message: "key appears more than once"})
		case key == keyOutcome || key == keyRule || key == keyCriteria:
			fields[key] = raw
		default:
			found = append(found, segment.Error{Path: keyPath(key), Code: segment.CodeUnknownKey, Message: "unknown key"})
		}
		seen[key] = true
	}
	if _, err := decoder.Token(); err != nil {
		return nil, malformed
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return nil, []segment.Error{{Path: envelopePath, Code: segment.CodeTrailingData,
			Message: "unexpected data after the answer"}}
	}
	for _, key := range []string{keyOutcome, keyRule, keyCriteria} {
		if !seen[key] {
			found = append(found, segment.Error{Path: keyPath(key), Code: segment.CodeMissingKey,
				Message: "required key is missing"})
		}
	}
	return fields, found
}

func parseOutcome(raw json.RawMessage) (string, *segment.Error) {
	outcome, ok := decodeString(raw)
	if !ok {
		return "", &segment.Error{Path: keyPath(keyOutcome), Code: segment.CodeInvalidType, Message: "outcome must be a string"}
	}
	switch outcome {
	case segment.OutcomeRule, segment.OutcomeTooVague, segment.OutcomeEveryone:
		return outcome, nil
	default:
		return "", &segment.Error{Path: keyPath(keyOutcome), Code: segment.CodeInvalidValue,
			Message: "outcome must be rule, too_vague or everyone"}
	}
}

func parseRule(outcome string, raw json.RawMessage, cities []string) (segment.Rule, []segment.Error) {
	hasRule := string(bytes.TrimSpace(raw)) != "null"
	if hasRule != (outcome == segment.OutcomeRule) {
		return segment.Rule{}, []segment.Error{{Path: keyPath(keyRule), Code: CodeOutcomeMismatch,
			Message: "rule must be set if and only if outcome is rule"}}
	}
	if !hasRule {
		return segment.Rule{}, nil
	}
	rule, problems := segment.Parse(raw)
	if len(problems) > 0 {
		return segment.Rule{}, problems
	}
	return rule, rule.UnknownCities(cities)
}

func parseCriteria(raw json.RawMessage) ([]string, []segment.Error) {
	path := keyPath(keyCriteria)
	invalidType := []segment.Error{{Path: path, Code: segment.CodeInvalidType, Message: "unsupported_criteria must be an array"}}
	var items []json.RawMessage
	if err := json.Unmarshal(raw, &items); err != nil || items == nil {
		return nil, invalidType
	}
	if len(items) > MaxUnsupportedCriteria {
		return nil, []segment.Error{{Path: path, Code: segment.CodeTooManyValues,
			Message: fmt.Sprintf("unsupported_criteria has %d items, limit is %d", len(items), MaxUnsupportedCriteria)}}
	}

	var found []segment.Error
	criteria := make([]string, 0, len(items))
	for index, item := range items {
		itemPath := path + "[" + strconv.Itoa(index) + "]"
		criterion, ok := decodeString(item)
		if !ok {
			found = append(found, segment.Error{Path: itemPath, Code: segment.CodeInvalidType, Message: "criterion must be a string"})
			continue
		}
		if code, message := criterionProblem(criterion); code != "" {
			found = append(found, segment.Error{Path: itemPath, Code: code, Message: message})
			continue
		}
		criteria = append(criteria, criterion)
	}
	return criteria, found
}

func criterionProblem(criterion string) (string, string) {
	if strings.TrimSpace(criterion) == "" {
		return segment.CodeInvalidValue, "criterion is empty"
	}
	if utf8.RuneCountInString(criterion) > MaxCriterionRunes {
		return segment.CodeOutOfRange, fmt.Sprintf("criterion is longer than %d characters", MaxCriterionRunes)
	}
	for _, character := range criterion {
		// encoding/json turns invalid UTF-8 and lone surrogates into U+FFFD.
		if character == utf8.RuneError || unicode.IsControl(character) || unicode.Is(unicode.Cf, character) {
			return segment.CodeInvalidValue, "criterion contains a control, format or replacement character"
		}
	}
	return "", ""
}

// decodeString accepts only a JSON string; json.Unmarshal alone accepts null.
func decodeString(raw json.RawMessage) (string, bool) {
	var value *string
	if err := json.Unmarshal(raw, &value); err != nil || value == nil {
		return "", false
	}
	return *value, true
}

var plainKeyPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,39}$`)

// keyPath shortens and quotes unusual keys, so the model cannot bloat a
// response with a key of its own.
func keyPath(key string) string {
	if plainKeyPattern.MatchString(key) {
		return envelopePath + "." + key
	}
	if runes := []rune(key); len(runes) > 40 {
		key = string(runes[:40]) + "..."
	}
	return envelopePath + "[" + strconv.Quote(key) + "]"
}
