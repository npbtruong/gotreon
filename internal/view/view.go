// Package view renders the HTML templates. Every file is parsed once per locale,
// with the translation function already bound to that locale.
package view

import (
	"bytes"
	"fmt"
	"html/template"
	"io/fs"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/npbtruong/gotreon/internal/i18n"
	"github.com/npbtruong/gotreon/internal/service"
)

// Data is what a handler passes to a template.
type Data = map[string]any

type Renderer struct {
	files  fs.FS
	i18n   *i18n.Catalog
	media  *service.MediaService
	assets string // cache-busting version of static files
	sprite map[string]bool
	reload bool
	names  []string                      // of the pages: "studio/posts"
	sets   map[string]*template.Template // by locale
}

// New parses every template. With reload the files are read again on each render,
// which gives instant feedback during development.
func New(files fs.FS, catalog *i18n.Catalog, media *service.MediaService, version string, reload bool) (*Renderer, error) {
	r := &Renderer{files: files, i18n: catalog, media: media, assets: version, reload: reload, sets: map[string]*template.Template{}, sprite: map[string]bool{}}
	raw, err := fs.ReadFile(files, "static/img/icons.svg")
	if err != nil {
		return nil, err
	}
	for _, part := range strings.Split(string(raw), `<symbol id="`)[1:] {
		id, _, _ := strings.Cut(part, `"`)
		r.sprite[id] = true
	}
	pages, err := fs.Glob(files, "templates/pages/*/*.html")
	if err != nil {
		return nil, err
	}
	for _, file := range pages {
		r.names = append(r.names, strings.TrimSuffix(strings.TrimPrefix(file, "templates/pages/"), ".html"))
	}
	for _, l := range i18n.Locales {
		if r.sets[l.Code], err = r.parse(l.Code, r.names...); err != nil {
			return nil, err
		}
	}
	return r, nil
}

var (
	defines = regexp.MustCompile(`\{\{-? ?(?:define|block) "([^"]+)"`)
	uses    = regexp.MustCompile(`(\{\{-? ?(?:define|block|template) ")([^"]+)"`)
)

// parse reads the layouts, the partials and the given pages into one set. A copy of
// the layouts for every page would take hundreds of megabytes, so the blocks that a
// page defines carry its name instead: "content" becomes "studio/posts/content".
func (r *Renderer) parse(locale string, pages ...string) (*template.Template, error) {
	t, err := template.New("").Funcs(r.funcs(locale)).ParseFS(r.files, "templates/layouts/*.html", "templates/partials/*.html")
	if err != nil {
		return nil, err
	}
	for _, page := range pages {
		raw, err := fs.ReadFile(r.files, "templates/pages/"+page+".html")
		if err != nil {
			return nil, err
		}
		own := map[string]bool{}
		for _, m := range defines.FindAllStringSubmatch(string(raw), -1) {
			own[m[1]] = true
		}
		text := uses.ReplaceAllStringFunc(string(raw), func(s string) string {
			if m := uses.FindStringSubmatch(s); own[m[2]] {
				return m[1] + page + "/" + m[2] + `"`
			}
			return s
		})
		if _, err := t.New(page).Parse(text); err != nil {
			return nil, err
		}
	}
	return t, nil
}

// lookup finds the templates of a locale and the full name of a block, which belongs
// to the page or is shared.
func (r *Renderer) lookup(locale, page, block string) (t *template.Template, name string, err error) {
	if t = r.sets[locale]; r.reload {
		pages := []string{page}
		if page == "" {
			pages = nil
		}
		if t, err = r.parse(locale, pages...); err != nil {
			return nil, "", err
		}
	}
	if t == nil {
		return nil, "", fmt.Errorf("no templates for locale %q", locale)
	}
	if name = page + "/" + block; t.Lookup(name) != nil {
		return t, name, nil
	}
	return t, block, nil
}

// Page renders a full page inside the layout of its folder. The layout also gets the
// steps of the page's own guide, if it has any for what is shown.
func (r *Renderer) Page(locale, name string, data Data) ([]byte, error) {
	layout, ok := data["Layout"].(string)
	if !ok {
		layout = path.Dir(name)
	}
	t, content, err := r.lookup(locale, name, "content")
	if err != nil {
		return nil, err
	}
	main, err := execute(t, content, data)
	if err != nil {
		return nil, err
	}
	data["Main"] = template.HTML(main) // escaped by its own template
	if guide := name + "/guide"; t.Lookup(guide) != nil {
		steps, err := execute(t, guide, data)
		if err != nil {
			return nil, err
		}
		if steps = bytes.TrimSpace(steps); len(steps) > 0 {
			data["Guide"] = template.HTML(steps)
		}
	}
	return execute(t, "layout-"+layout, data)
}

// Block renders one named block of a page, for htmx swaps of a page section.
func (r *Renderer) Block(locale, page, block string, data any) ([]byte, error) {
	t, name, err := r.lookup(locale, page, block)
	if err != nil {
		return nil, err
	}
	return execute(t, name, data)
}

// Partial renders a shared partial.
func (r *Renderer) Partial(locale, name string, data any) ([]byte, error) {
	return r.Block(locale, "", name, data)
}

// Rendering to a buffer first means that a template error becomes a clean 500
// instead of half a page.
func execute(t *template.Template, name string, data any) ([]byte, error) {
	var buf bytes.Buffer
	if err := t.ExecuteTemplate(&buf, name, data); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// HasIcon reports whether the sprite contains an icon.
func (r *Renderer) HasIcon(name string) bool { return r.sprite[name] }

// Icons lists the icon names, for pickers.
func (r *Renderer) Icons() []string { return slices.Sorted(maps.Keys(r.sprite)) }
