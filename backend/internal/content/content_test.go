package content_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"smart-campaign-composer/backend/internal/content"
)

const brief = "Sepetini tamamlamayanlara kampanya gönder. Link: https://shop.example.com/sepet?kod=YAZ"

func valid() content.Content {
	return content.Content{
		SMS: content.SMS{Body: "Merhaba {{first_name}}, sepetiniz sizi bekliyor: https://shop.example.com/sepet?kod=YAZ"},
		Email: content.Email{
			Subject:   "{{first_name}}, sepetinizde ürünler kaldı",
			Preheader: "Seçtiğiniz ürünler hâlâ sepetinizde.",
			Body:      "Merhaba {{first_name}} {{last_name}},\n\n{{city}} için %20 indirim, 1.500 TL üzeri.\nİyi alışverişler.",
		},
	}
}

func encode(t *testing.T, value any) string {
	t.Helper()
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	return string(encoded)
}

func pathCodes(errs []content.Error) []string {
	rendered := make([]string, 0, len(errs))
	for _, reported := range errs {
		rendered = append(rendered, reported.Path+" "+reported.Code)
	}
	return rendered
}

func requirePathCodes(t *testing.T, errs []content.Error, want ...string) {
	t.Helper()
	if got := pathCodes(errs); !slices.Equal(got, want) {
		t.Fatalf("errors = %q, want %q", got, want)
	}
}

func TestParseAcceptsValidContentVerbatim(t *testing.T) {
	want := valid()
	got, errs := content.Parse(encode(t, want), brief)
	if len(errs) != 0 {
		t.Fatalf("Parse errors = %+v", errs)
	}
	if got != want {
		t.Fatalf("content = %+v, want %+v", got, want)
	}
}

func TestParseRejectsOtherShapes(t *testing.T) {
	const sms = `"sms":{"body":"Merhaba"}`
	const email = `"email":{"subject":"Konu","preheader":"Ön","body":"Gövde"}`
	tests := []struct {
		name, text string
		want       []string
	}{
		{"empty", ``, []string{"$ invalid_json"}},
		{"cut off", `{"sms":{"body":`, []string{"$ invalid_json"}},
		{"cut off after a value", `{` + sms, []string{"$ invalid_json"}},
		{"not an object", `["a"]`, []string{"$ invalid_type"}},
		{"trailing data", `{` + sms + `,` + email + `} tamam`, []string{"$ trailing_data"}},
		{"empty object", `{}`, []string{"$.sms missing_key", "$.email missing_key"}},
		{"unknown key", `{` + sms + `,` + email + `,"sql":"x"}`, []string{"$.sql unknown_key"}},
		{"unusual key", `{` + sms + `,` + email + `,"a b":1}`, []string{`$["a b"] unknown_key`}},
		{"key in another case", `{"SMS":{"body":"Merhaba"},` + email + `}`, []string{"$.SMS unknown_key", "$.sms missing_key"}},
		{"duplicate key", `{` + sms + `,` + sms + `,` + email + `}`, []string{"$.sms duplicate_key"}},
		{"duplicate inner key", `{"sms":{"body":"a","body":"b"},` + email + `}`, []string{"$.sms.body duplicate_key"}},
		{"sms is null", `{"sms":null,` + email + `}`, []string{"$.sms invalid_type"}},
		{"body is null", `{"sms":{"body":null},` + email + `}`, []string{"$.sms.body invalid_type"}},
		{"body is a number", `{"sms":{"body":1},` + email + `}`, []string{"$.sms.body invalid_type"}},
		{"missing inner keys", `{` + sms + `,"email":{"subject":"Konu"}}`,
			[]string{"$.email.preheader missing_key", "$.email.body missing_key"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, errs := content.Parse(test.text, brief)
			requirePathCodes(t, errs, test.want...)
			if got != (content.Content{}) {
				t.Fatalf("content = %+v, want empty", got)
			}
		})
	}
}

func TestParseShortensUnusualKeys(t *testing.T) {
	text := `{"` + strings.Repeat("k", 5000) + `":1}`
	_, errs := content.Parse(text, brief)
	for _, reported := range errs {
		if len(reported.Path) > 100 {
			t.Fatalf("path has %d bytes", len(reported.Path))
		}
	}
}

func TestParseReturnsNoContentWithProblems(t *testing.T) {
	broken := valid()
	broken.Email.Subject = ""
	got, errs := content.Parse(encode(t, broken), brief)
	requirePathCodes(t, errs, "$.email.subject empty")
	if got != (content.Content{}) {
		t.Fatalf("content = %+v, want empty", got)
	}
}

func TestValidateChecksEveryField(t *testing.T) {
	requirePathCodes(t, content.Validate(content.Content{}, brief),
		"$.sms.body empty", "$.email.subject empty", "$.email.preheader empty", "$.email.body empty")
}

func TestValidateRejectsTextsWithoutWords(t *testing.T) {
	for _, text := range []string{"", "   ", "\n\n", "...", "{{first_name}}", "{{first_name}} {{city}}!"} {
		checked := valid()
		checked.Email.Body = text
		requirePathCodes(t, content.Validate(checked, brief), "$.email.body empty")
	}
}

func TestValidateCountsCharactersOfTheRenderedText(t *testing.T) {
	fields := []struct {
		path  string
		limit int
		set   func(*content.Content, string)
	}{
		{"$.sms.body", 160, func(c *content.Content, text string) { c.SMS.Body = text }},
		{"$.email.subject", 80, func(c *content.Content, text string) { c.Email.Subject = text }},
		{"$.email.preheader", 120, func(c *content.Content, text string) { c.Email.Preheader = text }},
		{"$.email.body", 2000, func(c *content.Content, text string) { c.Email.Body = text }},
	}
	for _, field := range fields {
		for _, prefix := range []string{"", "{{first_name}} "} {
			rendered := len([]rune(content.RenderFallback(prefix)))
			t.Run(field.path+" "+prefix, func(t *testing.T) {
				checked := valid()
				field.set(&checked, prefix+strings.Repeat("ş", field.limit-rendered))
				requirePathCodes(t, content.Validate(checked, brief))
				field.set(&checked, prefix+strings.Repeat("ş", field.limit-rendered+1))
				requirePathCodes(t, content.Validate(checked, brief), field.path+" too_long")
			})
		}
	}
}

func TestTooLongMessageNamesLengthAndLimit(t *testing.T) {
	checked := valid()
	checked.SMS.Body = strings.Repeat("a", 172)
	errs := content.Validate(checked, brief)
	if len(errs) != 1 || errs[0].Message != "SMS is 172 of 160 characters" {
		t.Fatalf("errors = %+v", errs)
	}
}

func TestValidateRejectsVariablesAndPlaceholders(t *testing.T) {
	tests := []struct{ text, want string }{
		{"Merhaba {{phone}}", "unknown_variable"},
		{"Merhaba {{ first_name }}", "unknown_variable"},
		{"Merhaba {{First_Name}}", "unknown_variable"},
		{"Merhaba {{}}", "unknown_variable"},
		{"Merhaba {first_name}", "unfilled_placeholder"},
		{"Merhaba {{first_name", "unfilled_placeholder"},
		{"Merhaba first_name}}", "unfilled_placeholder"},
		{"Merhaba [MÜŞTERİ ADI]", "unfilled_placeholder"},
		{"Merhaba [Tıklayın](sepet)", "unfilled_placeholder"},
		{"Merhaba <ad>", "unfilled_placeholder"},
		{"<b>Merhaba</b>", "unfilled_placeholder"},
		{"Merhaba %AD%", "unfilled_placeholder"},
		{"Merhaba ____", "unfilled_placeholder"},
		{"Kodunuz XXXX", "unfilled_placeholder"},
		{"Lorem ipsum dolor", "unfilled_placeholder"},
		{"TODO metin", "unfilled_placeholder"},
	}
	for _, test := range tests {
		t.Run(test.text, func(t *testing.T) {
			checked := valid()
			checked.Email.Preheader = test.text
			errs := content.Validate(checked, brief)
			if len(errs) == 0 {
				t.Fatal("accepted")
			}
			for _, reported := range errs {
				if reported.Path != "$.email.preheader" || reported.Code != test.want {
					t.Fatalf("errors = %+v, want only %s", errs, test.want)
				}
			}
		})
	}
}

func TestValidateAcceptsOrdinaryText(t *testing.T) {
	for _, text := range []string{
		"%20 indirim ve %50'ye varan fırsat", "Saat 10.00'da, 31.12.2026 tarihinde", "1.500,50 TL", "Kalp <3 size",
		"XL beden, iPhone XXL kılıf", "A.Ş. ve T.C. için vb. ürünler", "Bir... iki…", "Çok iyi! Haydi.", "3x2 kampanya",
	} {
		checked := valid()
		checked.Email.Preheader = text
		if errs := content.Validate(checked, brief); len(errs) != 0 {
			t.Errorf("%q: errors = %+v", text, errs)
		}
	}
}

func TestValidateRejectsInvalidCharacters(t *testing.T) {
	for name, character := range map[string]rune{
		"NUL": 0x00, "carriage return": 0x0D, "tab": 0x09, "replacement": 0xFFFD, "zero width space": 0x200B,
		"right-to-left override": 0x202E, "byte order mark": 0xFEFF, "line separator": 0x2028, "tag": 0xE0041,
	} {
		t.Run(name, func(t *testing.T) {
			checked := valid()
			checked.Email.Body = "Merhaba" + string(character) + " dünya"
			requirePathCodes(t, content.Validate(checked, brief), "$.email.body invalid_character")
		})
	}
}

func TestLineBreaksAreOnlyAllowedInBodies(t *testing.T) {
	checked := valid()
	checked.SMS.Body, checked.Email.Body = "Bir\niki", "Bir\niki"
	checked.Email.Subject, checked.Email.Preheader = "Bir\niki", "Bir\niki"
	requirePathCodes(t, content.Validate(checked, brief),
		"$.email.subject invalid_character", "$.email.preheader invalid_character")
}

func TestValidateAcceptsOnlyLinksOfTheBrief(t *testing.T) {
	const own = "https://shop.example.com/sepet?kod=YAZ"
	accepted := []string{
		own, "Tıklayın: " + own + ".", "(" + own + ")", own + "'den alın", `"` + own + `"`,
	}
	for _, text := range accepted {
		checked := valid()
		checked.Email.Body = "Merhaba " + text
		if errs := content.Validate(checked, brief); len(errs) != 0 {
			t.Errorf("%q: errors = %+v", text, errs)
		}
	}
	rejected := []string{
		"https://evil.example.com", "http://shop.example.com/sepet?kod=YAZ", own + "2", own + "/evil", own + "," + own,
		"HTTPS://SHOP.EXAMPLE.COM/EVIL", "www.evil.com", "evil.com", "evil.com/yol", "Evil.Com'a gidin",
		"kampanya.çok", "shop.example.com", "bit.ly/abc", "ad@example.com", "mailto:ad@example.com", "tel:05551112233",
		"sms:05551112233", "10.0.0.1", "10.0.0.1/yol", "javascript://x", "bitti.Hemen gelin",
		"evil" + string(rune(0x3002)) + "com", "{{city}}.com", "https://{{city}}",
	}
	for _, text := range rejected {
		checked := valid()
		checked.Email.Body = "Merhaba " + text
		errs := content.Validate(checked, brief)
		if len(errs) == 0 {
			t.Errorf("%q: accepted", text)
		}
		for _, reported := range errs {
			if reported.Path != "$.email.body" || reported.Code != content.CodeUnknownLink {
				t.Errorf("%q: errors = %+v, want only unknown_link", text, errs)
			}
		}
	}
}

func TestValidateRejectsLinksWithoutABriefLink(t *testing.T) {
	requirePathCodes(t, content.Validate(valid(), "Sepetini tamamlamayanlara kampanya gönder."), "$.sms.body unknown_link")
}

func TestRenderFallbackLeavesNoVariable(t *testing.T) {
	for _, variable := range content.Variables() {
		rendered := content.RenderFallback("a {{" + variable.Name + "}} b")
		if rendered != "a "+variable.Fallback+" b" || variable.Fallback == "" {
			t.Errorf("%s rendered as %q", variable.Name, rendered)
		}
	}
}

func TestOutputSchemaClosesEveryObject(t *testing.T) {
	var schema struct {
		AdditionalProperties *bool    `json:"additionalProperties"`
		Required             []string `json:"required"`
		Properties           map[string]struct {
			AdditionalProperties *bool          `json:"additionalProperties"`
			Required             []string       `json:"required"`
			Properties           map[string]any `json:"properties"`
		} `json:"properties"`
	}
	if err := json.Unmarshal([]byte(encode(t, content.OutputSchema())), &schema); err != nil {
		t.Fatalf("decode schema: %v", err)
	}
	if schema.AdditionalProperties == nil || *schema.AdditionalProperties ||
		!slices.Equal(schema.Required, []string{"sms", "email"}) || len(schema.Properties) != 2 {
		t.Fatalf("schema = %+v", schema)
	}
	want := map[string][]string{"sms": {"body"}, "email": {"subject", "preheader", "body"}}
	for key, required := range want {
		inner := schema.Properties[key]
		if inner.AdditionalProperties == nil || *inner.AdditionalProperties ||
			!slices.Equal(inner.Required, required) || len(inner.Properties) != len(required) {
			t.Fatalf("schema of %s = %+v", key, inner)
		}
	}
}
