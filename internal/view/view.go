// Package view renders the HTML templates. They are parsed per locale, with the
// translation function already bound to it.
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
	"sync"
	"time"

	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/i18n"
	"github.com/npbtruong/gotreon/internal/service"
)

// Data is what a handler passes to a template.
type Data = map[string]any

// Reader is the person a page is written for.
type Reader struct {
	Locale string
	Zone   *time.Location
}

type Renderer struct {
	files  fs.FS
	i18n   *i18n.Catalog
	media  *service.MediaService
	assets string // cache-busting version of static files
	sprite map[string]bool
	reload bool
	names  []string         // of the pages: "studio/posts"
	pools  map[string]*pool // by locale
}

// set is one parsed copy of all templates. Its functions write times in the zone of
// its formatter, so it renders for one reader at a time.
type set struct {
	*template.Template
	format *formatter
}

// pool lends the sets of a locale. A copy takes about 5 MB and 15 ms to parse, and
// rendering only needs the processor, so a few copies serve any number of readers.
type pool struct {
	slots chan struct{}
	mu    sync.Mutex
	idle  []*set
}

const copies = 4 // of each locale, at most

// New parses every template. With reload the files are read again on each render,
// which gives instant feedback during development.
func New(files fs.FS, catalog *i18n.Catalog, media *service.MediaService, version string, reload bool) (*Renderer, error) {
	r := &Renderer{files: files, i18n: catalog, media: media, assets: version, reload: reload, pools: map[string]*pool{}, sprite: map[string]bool{}}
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
		s, err := r.parse(l.Code, r.names...)
		if err != nil {
			return nil, err
		}
		r.pools[l.Code] = &pool{slots: make(chan struct{}, copies), idle: []*set{s}}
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
func (r *Renderer) parse(locale string, pages ...string) (*set, error) {
	f := &formatter{locale: locale, t: func(s string) string { return r.i18n.T(locale, s) }, zone: domain.HomeZone}
	t, err := template.New("").Funcs(r.funcs(f)).ParseFS(r.files, "templates/layouts/*.html", "templates/partials/*.html")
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
	return &set{t, f}, nil
}

// borrow lends a set that writes for the reader. Call give when the render is over.
func (r *Renderer) borrow(rd Reader, page string) (s *set, give func(), err error) {
	p := r.pools[rd.Locale]
	if p == nil {
		return nil, nil, fmt.Errorf("no templates for locale %q", rd.Locale)
	}
	if r.reload {
		pages := []string{page}
		if page == "" {
			pages = nil
		}
		if s, err = r.parse(rd.Locale, pages...); err != nil {
			return nil, nil, err
		}
		s.format.zone = rd.Zone
		return s, func() {}, nil
	}
	p.slots <- struct{}{}
	p.mu.Lock()
	if n := len(p.idle); n > 0 {
		s, p.idle = p.idle[n-1], p.idle[:n-1]
	}
	p.mu.Unlock()
	if s == nil {
		if s, err = r.parse(rd.Locale, r.names...); err != nil {
			<-p.slots
			return nil, nil, err
		}
	}
	s.format.zone = rd.Zone
	return s, func() {
		p.mu.Lock()
		p.idle = append(p.idle, s)
		p.mu.Unlock()
		<-p.slots
	}, nil
}

// name is the full name of a block, which belongs to the page or is shared.
func (s *set) name(page, block string) string {
	if own := page + "/" + block; s.Lookup(own) != nil {
		return own
	}
	return block
}

// Page renders a full page inside the layout of its folder. The layout also gets the
// steps of the page's own guide, if it has any for what is shown.
func (r *Renderer) Page(rd Reader, name string, data Data) ([]byte, error) {
	layout, ok := data["Layout"].(string)
	if !ok {
		layout = path.Dir(name)
	}
	s, give, err := r.borrow(rd, name)
	if err != nil {
		return nil, err
	}
	defer give()
	main, err := s.execute(s.name(name, "content"), data)
	if err != nil {
		return nil, err
	}
	data["Main"] = template.HTML(main) // escaped by its own template
	if guide := name + "/guide"; s.Lookup(guide) != nil {
		steps, err := s.execute(guide, data)
		if err != nil {
			return nil, err
		}
		if steps = bytes.TrimSpace(steps); len(steps) > 0 {
			data["Guide"] = template.HTML(steps)
		}
	}
	return s.execute("layout-"+layout, data)
}

// Block renders one named block of a page, for htmx swaps of a page section.
func (r *Renderer) Block(rd Reader, page, block string, data any) ([]byte, error) {
	s, give, err := r.borrow(rd, page)
	if err != nil {
		return nil, err
	}
	defer give()
	return s.execute(s.name(page, block), data)
}

// Partial renders a shared partial.
func (r *Renderer) Partial(rd Reader, name string, data any) ([]byte, error) {
	return r.Block(rd, "", name, data)
}

// Rendering to a buffer first means that a template error becomes a clean 500
// instead of half a page.
func (s *set) execute(name string, data any) ([]byte, error) {
	var buf bytes.Buffer
	if err := s.ExecuteTemplate(&buf, name, data); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// HasIcon reports whether the sprite contains an icon.
func (r *Renderer) HasIcon(name string) bool { return r.sprite[name] }

// Icons lists the icon names, for pickers.
func (r *Renderer) Icons() []string { return slices.Sorted(maps.Keys(r.sprite)) }
