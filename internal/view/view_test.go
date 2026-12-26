package view

import (
	"io/fs"
	"regexp"
	"strings"
	"testing"

	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/i18n"
	"github.com/npbtruong/gotreon/web"
)

// Every page must parse, and may only name icons, label groups and partials that exist.
func TestTemplatesAreConsistent(t *testing.T) {
	catalog, err := i18n.Load(web.Files, "locales")
	if err != nil {
		t.Fatal(err)
	}
	r, err := New(web.Files, catalog, nil, "test", false)
	if err != nil {
		t.Fatal(err)
	}
	set, give, err := r.borrow(Reader{"vi", domain.HomeZone}, "")
	if err != nil {
		t.Fatal(err)
	}
	defer give()
	checks := []struct {
		what    string
		pattern *regexp.Regexp
		known   func(string) bool
	}{
		{"icon", regexp.MustCompile(`(?:\bicon|"Icon") "([a-z0-9-]+)"`), r.HasIcon},
		{"label group", regexp.MustCompile(`(?:\blabel|\boptions|"Group") "([a-z-]+)"`), func(g string) bool { return len(Options(g)) > 0 }},
	}
	err = fs.WalkDir(web.Files, "templates", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		raw, err := fs.ReadFile(web.Files, path)
		if err != nil {
			return err
		}
		for _, c := range checks {
			for _, m := range c.pattern.FindAllStringSubmatch(string(raw), -1) {
				if !c.known(m[1]) {
					t.Errorf("%s: unknown %s %q", path, c.what, m[1])
				}
			}
		}
		page, ok := strings.CutPrefix(strings.TrimSuffix(path, ".html"), "templates/pages/")
		if !ok {
			page = ""
		}
		used := [][]string{}
		if ok {
			used = append(used, []string{"", "content"})
		}
		for _, m := range append(used, regexp.MustCompile(`{{template "([^"]+)"`).FindAllStringSubmatch(string(raw), -1)...) {
			if set.Lookup(set.name(page, m[1])) == nil {
				t.Errorf("%s: unknown partial %q", path, m[1])
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
