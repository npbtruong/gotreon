package view

import (
	"html"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/i18n"
	"github.com/npbtruong/gotreon/web"
)

// Readers in many zones load pages at the same time. Nobody may see the times of
// somebody else, and the renderer may not keep more copies than it promises.
func TestReadersKeepTheirOwnZone(t *testing.T) {
	catalog, err := i18n.Load(web.Files, "locales")
	if err != nil {
		t.Fatal(err)
	}
	r, err := New(web.Files, catalog, nil, "test", false)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 26, 16, 30, 0, 0, time.UTC)
	want := map[string]string{"Asia/Ho_Chi_Minh": "23:30 26/12/2026", "Asia/Tokyo": "01:30 27/12/2026", "Europe/Paris": "17:30 26/12/2026", "America/New_York": "11:30 26/12/2026", "Asia/Kolkata": "22:00 26/12/2026"}
	var wg sync.WaitGroup
	for i := range 40 {
		for zone, text := range want {
			wg.Go(func() {
				locale := []string{"vi", "en"}[i%2]
				if locale == "en" {
					day, _ := time.Parse("15:04 02/01/2006", text)
					text = day.Format("Jan 2, 2006 15:04")
				}
				s, give, err := r.borrow(Reader{locale, domain.LoadZone(zone)}, "")
				if err != nil {
					t.Error(err)
					return
				}
				defer give()
				time.Sleep(time.Millisecond) // let the others try to take the same copy
				if got := s.format.datetime(at); got != text {
					t.Errorf("%s in %s = %q, want %q", zone, locale, got, text)
				}
				note, err := s.execute("zone-note", nil)
				if err != nil || !strings.Contains(html.UnescapeString(string(note)), domain.ZoneLabel(domain.LoadZone(zone))) {
					t.Errorf("note of %s = %q, %v", zone, note, err)
				}
			})
		}
	}
	wg.Wait()
	for locale, p := range r.pools {
		if len(p.idle) > copies || len(p.slots) != 0 {
			t.Errorf("%s: %d copies, %d still lent", locale, len(p.idle), len(p.slots))
		}
	}
	if _, err := r.Page(Reader{"xx", domain.HomeZone}, "public/home", Data{}); err == nil {
		t.Error("an unknown language must be an error")
	}
	for range copies * 2 { // a broken page gives its copy back
		if _, err := r.Partial(Reader{"vi", domain.HomeZone}, "no-such-partial", nil); err == nil {
			t.Error("a missing partial must be an error")
		}
	}
}
