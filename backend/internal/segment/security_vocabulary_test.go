package segment

import (
	"encoding/json"
	"strings"
	"testing"
)

// The consent fields must not be offered to the model: the backend adds the
// consent filters itself (DECISIONS #5).
func TestSecurityGateSchemaAndPromptOfferNoConsentFields(t *testing.T) {
	consentFields := []string{"sms_opt_in", "email_opt_in", "phone", "email"}

	for _, cities := range [][]string{schemaTestCities, {"Adana", "Mersin"}} {
		schema, err := OutputSchema(cities)
		if err != nil {
			t.Fatalf("OutputSchema(%q): %v", cities, err)
		}
		encoded, err := json.Marshal(schema)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		if len(encoded) < 2 {
			t.Fatalf("schema JSON is empty: %s", encoded)
		}
		texts := map[string]string{
			"schema": strings.ToLower(string(encoded)),
			"prompt": strings.ToLower(PromptRules(cities)),
		}
		if texts["prompt"] == "" {
			t.Fatal("prompt is empty")
		}
		for name, text := range texts {
			for _, field := range consentFields {
				if strings.Contains(text, field) {
					t.Errorf("%s offers consent field %q", name, field)
				}
			}
		}
	}
}
