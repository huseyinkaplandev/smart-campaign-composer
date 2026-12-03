// Package content defines the message content of a campaign: its JSON shape,
// its limits and the validator every content passes before it is stored.
package content

import (
	"strings"

	"smart-campaign-composer/backend/internal/segment"
)

// Limits in characters (runes). SMS and subject come from the brief of the
// case (DECISIONS #10, #11), the other two from DECISIONS #63. They apply to
// the text rendered with the fallback values.
const (
	MaxSMSRunes       = 160
	MaxSubjectRunes   = 80
	MaxPreheaderRunes = 120
	MaxEmailBodyRunes = 2000
)

// Content is what is sent on both channels. The texts are templates.
type Content struct {
	SMS   SMS   `json:"sms"`
	Email Email `json:"email"`
}

// SMS is the SMS template.
type SMS struct {
	Body string `json:"body"`
}

// Email is the email template, plain text only (DECISIONS #13).
type Email struct {
	Subject   string `json:"subject"`
	Preheader string `json:"preheader"`
	Body      string `json:"body"`
}

// Error is one validation problem, in the shape segment errors have.
type Error = segment.Error

// Variable is a personalization variable, written as {{name}} in a template.
type Variable struct {
	Name string
	// Fallback replaces an empty value (DECISIONS #12).
	Fallback string
}

// Variables is the whitelist (DECISIONS #12).
func Variables() []Variable {
	return []Variable{
		{Name: "first_name", Fallback: "değerli müşterimiz"},
		{Name: "last_name", Fallback: "müşterimiz"},
		{Name: "city", Fallback: "şehriniz"},
	}
}

// RenderFallback fills every variable of the whitelist with its fallback.
func RenderFallback(template string) string {
	for _, variable := range Variables() {
		template = strings.ReplaceAll(template, "{{"+variable.Name+"}}", variable.Fallback)
	}
	return template
}

// OutputSchema is the structured output schema. Lengths are left out on
// purpose: the API does not support them, only Parse enforces them.
func OutputSchema() map[string]any {
	text := map[string]any{"type": "string"}
	return object(map[string]any{
		keySMS: object(map[string]any{keyBody: text}, keyBody),
		keyEmail: object(map[string]any{keySubject: text, keyPreheader: text, keyBody: text},
			keySubject, keyPreheader, keyBody),
	}, keySMS, keyEmail)
}

func object(properties map[string]any, required ...string) map[string]any {
	return map[string]any{
		"type": "object", "properties": properties, "required": required, "additionalProperties": false,
	}
}
