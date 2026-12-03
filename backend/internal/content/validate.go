package content

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Codes of problems with a text.
const (
	CodeEmpty               = "empty"
	CodeTooLong             = "too_long"
	CodeInvalidCharacter    = "invalid_character"
	CodeUnknownVariable     = "unknown_variable"
	CodeUnfilledPlaceholder = "unfilled_placeholder"
	CodeUnknownLink         = "unknown_link"
)

type field struct {
	path, label, text string
	limit             int
	multiline         bool
}

// Validate reports every problem of the content. brief is the only source of
// links the content may use.
func Validate(checked Content, brief string) []Error {
	allowedLinks := make(map[string]bool)
	for _, link := range links(brief) {
		allowedLinks[link] = true
	}
	var found []Error
	for _, current := range []field{
		{path: "$.sms.body", label: "SMS", text: checked.SMS.Body, limit: MaxSMSRunes, multiline: true},
		{path: "$.email.subject", label: "Subject", text: checked.Email.Subject, limit: MaxSubjectRunes},
		{path: "$.email.preheader", label: "Preheader", text: checked.Email.Preheader, limit: MaxPreheaderRunes},
		{path: "$.email.body", label: "Email body", text: checked.Email.Body, limit: MaxEmailBodyRunes, multiline: true},
	} {
		found = append(found, current.problems(allowedLinks)...)
	}
	return found
}

func (f field) problems(allowedLinks map[string]bool) []Error {
	var found []Error
	report := func(code, message string) {
		found = append(found, Error{Path: f.path, Code: code, Message: message})
	}
	withoutVariables := variablePattern.ReplaceAllString(f.text, "")
	if !strings.ContainsFunc(withoutVariables, isLetterOrDigit) {
		report(CodeEmpty, f.label+" has no text")
		return found
	}
	if strings.ContainsFunc(f.text, f.isInvalidCharacter) {
		report(CodeInvalidCharacter, f.label+" contains a control, format or replacement character")
	}
	for _, match := range variablePattern.FindAllStringSubmatch(f.text, -1) {
		if !isVariable(match[1]) {
			report(CodeUnknownVariable, f.label+" uses the unknown variable "+quoteShort(match[0]))
		}
	}
	for _, placeholder := range placeholderPattern.FindAllString(withoutVariables, -1) {
		report(CodeUnfilledPlaceholder, f.label+" contains the unfilled placeholder "+quoteShort(placeholder))
	}

	rendered := RenderFallback(f.text)
	if length := utf8.RuneCountInString(rendered); length > f.limit {
		report(CodeTooLong, fmt.Sprintf("%s is %d of %d characters", f.label, length, f.limit))
	}
	for _, link := range links(rendered) {
		if !allowedLinks[link] {
			report(CodeUnknownLink, f.label+" contains a link that is not in the brief: "+quoteShort(link))
		}
	}
	return found
}

func isLetterOrDigit(character rune) bool {
	return unicode.IsLetter(character) || unicode.IsDigit(character)
}

// isInvalidCharacter also rejects U+FFFD: encoding/json turns invalid UTF-8
// and lone surrogates into it.
func (f field) isInvalidCharacter(character rune) bool {
	if character == '\n' {
		return !f.multiline
	}
	return character == utf8.RuneError || unicode.IsControl(character) ||
		unicode.In(character, unicode.Cf, unicode.Zl, unicode.Zp, unicode.Co)
}

var variablePattern = regexp.MustCompile(`\{\{([^{}]*)\}\}`)

func isVariable(name string) bool {
	for _, variable := range Variables() {
		if variable.Name == name {
			return true
		}
	}
	return false
}

// placeholderPattern runs on the text without {{...}}, so every brace left is
// a placeholder. Square and angle brackets also cover Markdown links and HTML.
var placeholderPattern = regexp.MustCompile(
	`\{[^{}]*\}?|\}|\[[^\[\]]*\]|<[^<>]*>|%[A-Za-z_]{2,}%|_{2,}|\b[Xx]{2,}\b|(?i:\b(?:lorem ipsum|todo|tbd)\b)`)

const dot = `[.\x{3002}\x{FF0E}\x{FF61}]`

// linkPattern takes a URL up to the next space, and every dotted word that a
// mail or SMS client could turn into a link. A missing space after a full stop
// looks the same and is rejected too: a missed link costs more than a repair.
var linkPattern = regexp.MustCompile(`(?i)[a-z][a-z0-9+.-]*://\S+|(?:mailto|tel|sms):\S+|` +
	`\d{1,3}(?:` + dot + `\d{1,3}){3}(?:[:/?#]\S*)?|` +
	`[\p{L}\p{N}_@%+-]+(?:` + dot + `[\p{L}\p{N}_-]+)*` + dot + `(?:\p{L}{2,}|xn--[a-z0-9-]+)(?:[:/?#]\S*)?`)

// suffixPattern is a closing quote, or an apostrophe with a Turkish case
// suffix, after a link.
var suffixPattern = regexp.MustCompile(`['"\x{2018}\x{2019}\x{201C}\x{201D}]\p{L}*[.,;:!?)\x{2026}]*$`)

func links(text string) []string {
	found := linkPattern.FindAllString(text, -1)
	for index, link := range found {
		link = suffixPattern.ReplaceAllString(link, "")
		found[index] = strings.TrimRight(link, ".,;:!?)"+string(rune(0x2026)))
	}
	return found
}
