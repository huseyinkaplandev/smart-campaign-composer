package segment

import (
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

// Invisible characters and JSON escapes in test inputs are built from code
// points, never written as escapes in source: an editing tool that decodes
// escapes turns them into plain text and the test silently stops testing
// anything (docs/lessons.md, D2). TestSecurityGateInputsAreReal checks them.
var (
	nulCharacter    = string(rune(0x00))
	startOfHeading  = string(rune(0x01))
	zeroWidthSpace  = string(rune(0x200B))
	bidiOverride    = string(rune(0x202E))
	invalidUTF8Byte = string([]byte{0xFF})

	escapedCityRule  = `{"all": [{"attribute": "ci` + jsonEscape('t') + `y", "op": "eq", "value": "Adana"}]}`
	escapedNamesRule = `{"all": [{"attr` + jsonEscape('i') + `bute": "ci` + jsonEscape('t') + `y", "op": "` +
		jsonEscape('e') + `q", "value": "Adana"}]}`
	loneSurrogateRule = `{"all": [{"attribute": "city", "op": "eq", "value": "Ankara` + jsonEscape(0xD800) + `"}]}`
)

// jsonEscape returns the six-character JSON escape of a code point: a
// backslash, the letter u and four lowercase hex digits.
func jsonEscape(codePoint rune) string {
	hex := strconv.FormatInt(int64(codePoint), 16)
	return "\\" + "u" + strings.Repeat("0", 4-len(hex)) + hex
}

func TestSecurityGateInputsAreReal(t *testing.T) {
	runes := map[string]struct {
		value string
		want  rune
	}{
		"nul":              {nulCharacter, 0x00},
		"start of heading": {startOfHeading, 0x01},
		"zero width space": {zeroWidthSpace, 0x200B},
		"bidi override":    {bidiOverride, 0x202E},
	}
	for name, test := range runes {
		t.Run(name, func(t *testing.T) {
			got, size := utf8.DecodeRuneInString(test.value)
			if size != len(test.value) || got != test.want {
				t.Fatalf("%q is not exactly U+%04X", test.value, test.want)
			}
		})
	}

	t.Run("invalid utf8 byte", func(t *testing.T) {
		if len(invalidUTF8Byte) != 1 || invalidUTF8Byte[0] != 0xFF || utf8.ValidString(invalidUTF8Byte) {
			t.Fatalf("%q is not the single byte 0xFF", invalidUTF8Byte)
		}
	})

	escape := "\\" + "u"
	escapes := map[string]struct {
		input string
		count int
	}{
		"escaped city rule":   {escapedCityRule, 1},
		"escaped names rule":  {escapedNamesRule, 3},
		"lone surrogate rule": {loneSurrogateRule, 1},
	}
	for name, test := range escapes {
		t.Run(name, func(t *testing.T) {
			if got := strings.Count(test.input, escape); got != test.count {
				t.Fatalf("%d JSON escapes in %s, want %d", got, test.input, test.count)
			}
		})
	}
	if jsonEscape(0xD800) != escape+"d800" || jsonEscape('t') != escape+"0074" {
		t.Fatal("jsonEscape does not produce six-character escapes")
	}
}
