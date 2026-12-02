package segment

// Tests for how the prompt closes with the city list and for the cities the
// output schema refuses (slice D3).

import (
	"errors"
	"strconv"
	"strings"
	"testing"
)

func TestPromptRulesEndsWithQuotedCityList(t *testing.T) {
	tests := []struct {
		name   string
		cities []string
	}{
		{"two ascii cities", []string{"Ankara", "Bursa"}},
		{"turkish dotted capital i", []string{"Adana", "İstanbul", "İzmir"}},
		{"single city", []string{"İzmir"}},
		{"order is kept as given", []string{"Zonguldak", "Ankara", "İzmir", "Çorum"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			quoted := make([]string, len(test.cities))
			for index, city := range test.cities {
				quoted[index] = strconv.Quote(city)
			}
			want := "Allowed cities, spelled exactly as listed: " + strings.Join(quoted, ", ") + "."

			lines := strings.Split(PromptRules(test.cities), "\n")
			last := ""
			for index := len(lines) - 1; index >= 0; index-- {
				if strings.TrimSpace(lines[index]) != "" {
					last = lines[index]
					break
				}
			}
			if last != want {
				t.Fatalf("last non-empty line = %q, want %q", last, want)
			}
		})
	}
}

func TestOutputSchemaRejectsCitiesThatParseRejects(t *testing.T) {
	zeroWidthSpace := string(rune(0x200B))
	zeroWidthJoiner := string(rune(0x200D))
	byteOrderMark := string(rune(0xFEFF))
	leftToRightMark := string(rune(0x200E))
	rightToLeftOverride := string(rune(0x202E))
	replacement := string(rune(0xFFFD))

	tests := []struct {
		name     string
		city     string
		rejected bool
	}{
		{"zero width space alone", zeroWidthSpace, true},
		{"zero width space inside", "Ank" + zeroWidthSpace + "ara", true},
		{"zero width space at end", "Ankara" + zeroWidthSpace, true},
		{"zero width joiner alone", zeroWidthJoiner, true},
		{"zero width joiner inside", "Ank" + zeroWidthJoiner + "ara", true},
		{"byte order mark alone", byteOrderMark, true},
		{"byte order mark at start", byteOrderMark + "Ankara", true},
		{"left to right mark inside", "Ank" + leftToRightMark + "ara", true},
		{"right to left override inside", "Ank" + rightToLeftOverride + "ara", true},
		{"replacement character alone", replacement, true},
		{"replacement character inside", "Ank" + replacement + "ara", true},
		{"plain city control", "Ankara", false},
		{"turkish city control", "İzmir", false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, schemaErr := OutputSchema([]string{"Bursa", test.city})
			if errors.Is(schemaErr, ErrNoCities) {
				t.Fatalf("err = ErrNoCities for a non-empty list")
			}
			if (schemaErr != nil) != test.rejected {
				t.Fatalf("OutputSchema(%q) err = %v, want rejected = %v", test.city, schemaErr, test.rejected)
			}

			rule := `{"all": [{"attribute": "city", "op": "eq", "value": ` + jsonString(test.city) + `}]}`
			_, parseErrors := Parse([]byte(rule))
			if (len(parseErrors) != 0) != test.rejected {
				t.Fatalf("Parse(%s) errors = %+v, want rejected = %v", rule, parseErrors, test.rejected)
			}
		})
	}
}
