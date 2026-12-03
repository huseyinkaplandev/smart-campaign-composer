package segmentgen

import (
	"regexp"
	"strings"
	"unicode"

	"smart-campaign-composer/backend/internal/segment"
)

// CodeNegationMissing means the brief has a negative expression but the rule
// excludes nobody by event and unsupported_criteria is empty.
const CodeNegationMissing = "negation_missing"

// negativeExpression matches a folded Turkish brief. The verb suffixes need a
// stem in front of them. "-madan" and "-maz" are left out: they also end
// ordinary words ("firmadan", "kaçmaz").
var negativeExpression = regexp.MustCompile(
	`\b(?:hic|hicbir\w*|degil\w*)\b|\B(?:mayan|meyen|mayip|meyip|mamis|memis|madi|medi|m[iu]yor)`)

var foldTurkish = strings.NewReplacer("ı", "i", "ş", "s", "ç", "c", "ğ", "g", "ö", "o", "ü", "u")

// missingNegation is a coarse check of the meaning (DECISIONS #75): it reports
// a brief with a negative expression whose proposal mentions no negation. It
// does not know which condition the negation belongs to.
func missingNegation(brief string, proposal parsedProposal) []segment.Error {
	if len(proposal.criteria) > 0 || proposal.rule.ExcludesByEvent() || !negativeExpression.MatchString(fold(brief)) {
		return nil
	}
	return []segment.Error{{
		Path: "proposal.rule",
		Code: CodeNegationMissing,
		Message: "the brief has a negative expression, but the rule has neither not_occurred nor " +
			"occurred_without_later and unsupported_criteria is empty; express the negation with one of them, " +
			"or list it in unsupported_criteria when the rule language cannot express it",
	}}
}

// fold lowers the text as Turkish and drops diacritics, composed or not.
func fold(text string) string {
	lowered := strings.ToLowerSpecial(unicode.TurkishCase, text)
	return strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Mn, r) {
			return -1
		}
		return r
	}, foldTurkish.Replace(lowered))
}
