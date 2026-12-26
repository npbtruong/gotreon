package view

import (
	"encoding/json"
	"io/fs"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/npbtruong/gotreon/web"
)

var (
	keyCall     = regexp.MustCompile(`\btf? "((?:[^"\\]|\\.)*)"`)
	placeholder = regexp.MustCompile(`\{\w+\}`)
	accented    = regexp.MustCompile(`[À-ỹđĐ]`)
)

// Every interface string of the templates and labels has an English version with
// the same placeholders.
func TestEnglishIsComplete(t *testing.T) {
	raw, err := fs.ReadFile(web.Files, "locales/en.json")
	if err != nil {
		t.Fatal(err)
	}
	en := map[string]string{}
	if err := json.Unmarshal(raw, &en); err != nil {
		t.Fatal(err)
	}
	keys := map[string]bool{}
	err = fs.WalkDir(web.Files, "templates", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		body, err := fs.ReadFile(web.Files, path)
		for _, m := range keyCall.FindAllStringSubmatch(string(body), -1) {
			keys[strings.ReplaceAll(m[1], `\"`, `"`)] = true
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, options := range groups {
		for _, o := range options {
			keys[o.Label] = true
		}
	}
	for key := range keys {
		if accented.MatchString(key) && en[key] == "" {
			t.Errorf("no English for %q", key)
		}
	}
	for key, text := range en {
		a, b := placeholder.FindAllString(key, -1), placeholder.FindAllString(text, -1)
		slices.Sort(a)
		slices.Sort(b)
		if !slices.Equal(a, b) {
			t.Errorf("placeholders of %q differ: %q", key, text)
		}
	}
}
