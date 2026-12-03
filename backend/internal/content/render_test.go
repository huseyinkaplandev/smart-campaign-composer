package content_test

import (
	"strings"
	"testing"

	"smart-campaign-composer/backend/internal/content"
)

func TestRenderFillsEveryPartForOneRecipient(t *testing.T) {
	const all = "{{first_name}}/{{last_name}}/{{city}}/{{first_name}}"
	template := content.Content{SMS: content.SMS{Body: all}, Email: content.Email{Subject: all, Preheader: all, Body: all}}
	got := template.Render(content.Recipient{FirstName: "Ayşe", LastName: "Yılmaz", City: "İzmir"})
	const want = "Ayşe/Yılmaz/İzmir/Ayşe"
	if got.SMS.Body != want || got.Email != (content.Email{Subject: want, Preheader: want, Body: want}) {
		t.Fatalf("rendered = %+v, want every part %q", got, want)
	}
}

func TestRenderUsesTheFallbackForAnEmptyValue(t *testing.T) {
	template := content.Content{SMS: content.SMS{Body: "Merhaba {{first_name}} {{last_name}}, {{city}}"}}
	for _, empty := range []string{"", "  ", "\n\t"} {
		got := template.Render(content.Recipient{FirstName: empty, LastName: empty, City: empty}).SMS.Body
		if got != "Merhaba değerli müşterimiz müşterimiz, şehriniz" {
			t.Errorf("value %q rendered as %q", empty, got)
		}
	}
}

func TestRenderDoesNotExpandVariablesInsideAValue(t *testing.T) {
	template := content.Content{SMS: content.SMS{Body: "{{first_name}} {{last_name}}"}}
	got := template.Render(content.Recipient{FirstName: "{{last_name}}", LastName: "Kaya"}).SMS.Body
	if got != "{{last_name}} Kaya" {
		t.Fatalf("rendered = %q", got)
	}
}

func TestRenderKeepsAValueOnOneLine(t *testing.T) {
	template := content.Content{Email: content.Email{Subject: "{{first_name}}!"}}
	got := template.Render(content.Recipient{FirstName: " Ayşe\r\n  Nur "}).Email.Subject
	if got != "Ayşe Nur!" {
		t.Fatalf("rendered = %q", got)
	}
}

func TestTooLongCountsRunesAtTheLimits(t *testing.T) {
	text := func(length int) string { return strings.Repeat("ş", length) }
	fits := content.Content{
		SMS:   content.SMS{Body: text(160)},
		Email: content.Email{Subject: text(80), Preheader: text(120), Body: text(2000)},
	}
	if fits.SMSTooLong() || fits.EmailTooLong() {
		t.Fatal("content at its limits reported as too long")
	}
	tests := map[string]struct {
		change     func(*content.Content)
		sms, email bool
	}{
		"sms":        {func(c *content.Content) { c.SMS.Body += "a" }, true, false},
		"subject":    {func(c *content.Content) { c.Email.Subject += "a" }, false, true},
		"preheader":  {func(c *content.Content) { c.Email.Preheader += "a" }, false, true},
		"email body": {func(c *content.Content) { c.Email.Body += "a" }, false, true},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			checked := fits
			test.change(&checked)
			if checked.SMSTooLong() != test.sms || checked.EmailTooLong() != test.email {
				t.Fatalf("too long = %v, %v; want %v, %v", checked.SMSTooLong(), checked.EmailTooLong(), test.sms, test.email)
			}
		})
	}
}
