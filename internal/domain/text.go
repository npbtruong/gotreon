package domain

import (
	"strings"
	"unicode"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

// StripDiacritics removes accents, including the Vietnamese đ.
func StripDiacritics(s string) string {
	out, _, err := transform.String(transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC), s)
	if err != nil {
		out = s
	}
	return strings.NewReplacer("đ", "d", "Đ", "D").Replace(out)
}

// Truncate shortens a string to n runes at a word boundary when possible.
func Truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	cut := string(r[:n])
	if i := strings.LastIndexByte(cut, ' '); i > len(cut)/2 {
		cut = cut[:i]
	}
	return cut + "…"
}

// SplitList parses comma or newline separated input into unique trimmed values.
func SplitList(s string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, p := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == '\n' || r == '\r' }) {
		p = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(p), "#"))
		if k := strings.ToLower(p); p != "" && !seen[k] {
			seen[k] = true
			out = append(out, p)
		}
	}
	return out
}

// ContainsTerm finds the first blocked term in a text, ignoring case and accents.
func ContainsTerm(text string, terms []string) (string, bool) {
	hay := strings.ToLower(StripDiacritics(text))
	for _, t := range terms {
		if n := strings.ToLower(StripDiacritics(strings.TrimSpace(t))); n != "" && strings.Contains(hay, n) {
			return t, true
		}
	}
	return "", false
}
