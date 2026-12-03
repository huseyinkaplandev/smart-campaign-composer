package content

import (
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Codes of problems with the shape of the answer.
const (
	CodeInvalidJSON  = "invalid_json"
	CodeTrailingData = "trailing_data"
	CodeInvalidType  = "invalid_type"
	CodeDuplicateKey = "duplicate_key"
	CodeUnknownKey   = "unknown_key"
	CodeMissingKey   = "missing_key"
)

const (
	rootPath = "$"

	keySMS       = "sms"
	keyEmail     = "email"
	keyBody      = "body"
	keySubject   = "subject"
	keyPreheader = "preheader"
)

// Parse reads the model's answer and validates it against the brief it was
// written for. It reports every problem it finds; an answer with any problem
// is rejected as a whole and nothing is corrected.
func Parse(text, brief string) (Content, []Error) {
	var parsed Content
	root, found := readObject(text, rootPath, keySMS, keyEmail)
	if raw, present := root[keySMS]; present {
		fields, problems := readObject(string(raw), rootPath+"."+keySMS, keyBody)
		found = append(found, problems...)
		found = append(found, readTexts(fields, rootPath+"."+keySMS, map[string]*string{keyBody: &parsed.SMS.Body})...)
	}
	if raw, present := root[keyEmail]; present {
		fields, problems := readObject(string(raw), rootPath+"."+keyEmail, keySubject, keyPreheader, keyBody)
		found = append(found, problems...)
		found = append(found, readTexts(fields, rootPath+"."+keyEmail, map[string]*string{
			keySubject: &parsed.Email.Subject, keyPreheader: &parsed.Email.Preheader, keyBody: &parsed.Email.Body,
		})...)
	}
	if len(found) > 0 {
		return Content{}, found
	}
	if problems := Validate(parsed, brief); len(problems) > 0 {
		return Content{}, problems
	}
	return parsed, nil
}

// readObject splits a JSON object into its known keys. encoding/json matches
// struct fields case-insensitively and keeps the last of duplicate keys, so
// the keys are read token by token.
func readObject(text, path string, keys ...string) (map[string]json.RawMessage, []Error) {
	malformed := []Error{{Path: path, Code: CodeInvalidJSON, Message: "answer is not valid JSON"}}
	decoder := json.NewDecoder(strings.NewReader(text))
	start, err := decoder.Token()
	if err != nil {
		return nil, malformed
	}
	if start != json.Delim('{') {
		return nil, []Error{{Path: path, Code: CodeInvalidType, Message: "must be an object"}}
	}

	var found []Error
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
			found = append(found, Error{Path: keyPath(path, key), Code: CodeDuplicateKey,
				Message: "key appears more than once"})
		case slices.Contains(keys, key):
			fields[key] = raw
		default:
			found = append(found, Error{Path: keyPath(path, key), Code: CodeUnknownKey, Message: "unknown key"})
		}
		seen[key] = true
	}
	if _, err := decoder.Token(); err != nil {
		return nil, malformed
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return nil, []Error{{Path: path, Code: CodeTrailingData, Message: "unexpected data after the answer"}}
	}
	for _, key := range keys {
		if !seen[key] {
			found = append(found, Error{Path: keyPath(path, key), Code: CodeMissingKey, Message: "required key is missing"})
		}
	}
	return fields, found
}

// readTexts decodes the fields that are present. json.Unmarshal alone accepts
// null for a string.
func readTexts(fields map[string]json.RawMessage, path string, targets map[string]*string) []Error {
	var found []Error
	for _, key := range []string{keySubject, keyPreheader, keyBody} {
		target, wanted := targets[key]
		raw, present := fields[key]
		if !wanted || !present {
			continue
		}
		var value *string
		if err := json.Unmarshal(raw, &value); err != nil || value == nil {
			found = append(found, Error{Path: keyPath(path, key), Code: CodeInvalidType, Message: "must be a string"})
			continue
		}
		*target = *value
	}
	return found
}

var plainKeyPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,39}$`)

// keyPath shortens and quotes unusual keys, so the model cannot bloat a
// response with a key of its own.
func keyPath(path, key string) string {
	if plainKeyPattern.MatchString(key) {
		return path + "." + key
	}
	return path + "[" + quoteShort(key) + "]"
}

func quoteShort(text string) string {
	const limit = 60
	if runes := []rune(text); len(runes) > limit {
		text = string(runes[:limit]) + "..."
	}
	return strconv.Quote(text)
}
