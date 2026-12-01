package segment_test

import (
	"strings"
	"testing"

	"smart-campaign-composer/backend/internal/segment"
)

// The approve transaction (D5) builds its snapshot query outside this package,
// so the consent predicates must stay exported.
func TestConsentPredicatesAreExported(t *testing.T) {
	for name, predicate := range map[string]string{
		"SMSEligibleSQL":   segment.SMSEligibleSQL,
		"EmailEligibleSQL": segment.EmailEligibleSQL,
	} {
		if strings.TrimSpace(predicate) == "" {
			t.Errorf("%s is empty", name)
		}
	}
}
