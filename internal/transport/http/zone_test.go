package transport_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/repository"
	"github.com/npbtruong/gotreon/internal/seed"
)

// in moves the device of a browser to a zone, as js/zone.js does.
func (b browser) in(zone string) browser {
	b.t.Helper()
	at, err := url.Parse(b.srv.URL)
	if err != nil {
		b.t.Fatal(err)
	}
	b.c.Jar.SetCookies(at, []*http.Cookie{{Name: "gt_zone", Value: zone, Path: "/"}})
	return b
}

func TestReadersSeeTheirOwnTime(t *testing.T) {
	t.Parallel()
	a, srv := newServer(t)
	ctx, store := t.Context(), a.Deps.Store
	admin := open(t, srv, seed.AdminEmail)
	p := find(t, store.Payments, repository.Order("id"))
	at := time.Date(2026, 3, 31, 20, 30, 0, 0, time.UTC)
	if _, err := store.Payments.Update(ctx, map[string]any{"created_at": at}, repository.ByID(p.ID)); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ zone, name, screen, file, day, other string }{
		{"Asia/Saigon", "Asia/Ho_Chi_Minh", "03:30 01/04/2026", "2026-04-01 03:30", "2026-04-01", "2026-03-31"},
		{"Asia/Tokyo", "Asia/Tokyo", "05:30 01/04/2026", "2026-04-01 05:30", "2026-04-01", "2026-03-31"},
		{"America/Los_Angeles", "America/Los_Angeles", "13:30 31/03/2026", "2026-03-31 13:30", "2026-03-31", "2026-04-01"},
	} {
		admin.in(c.zone)
		q := "q=" + p.Invoice
		if _, _, body := admin.get("/admin/payments?" + q); !strings.Contains(body, c.screen) {
			t.Errorf("%s: the page does not show %s", c.zone, c.screen)
		}
		if _, _, body := admin.get("/admin/payments.csv?" + q); !strings.Contains(body, c.file) || !strings.Contains(body, "Thời gian ("+c.name+")") {
			t.Errorf("%s: wrong file:\n%s", c.zone, body)
		}
		for day, found := range map[string]bool{c.day: true, c.other: false} {
			if _, _, body := admin.get("/admin/payments.csv?" + q + "&from=" + day + "&to=" + day); strings.Contains(body, p.Invoice) != found {
				t.Errorf("%s: payment found on %s = %v, want %v", c.zone, day, !found, found)
			}
		}
		if u := find(t, store.Users, repository.Where("email = ?", seed.AdminEmail)); u.Timezone != c.name || u.TimezoneFixed {
			t.Errorf("%s: the account remembers %q, fixed %v", c.zone, u.Timezone, u.TimezoneFixed)
		}
	}
	// A device that tells nonsense, or nothing, gets the last zone known.
	for _, zone := range []string{"Mars/Base", "Local", "../../etc/passwd"} {
		if _, _, body := admin.in(zone).get("/admin/payments?q=" + p.Invoice); !strings.Contains(body, "13:30 31/03/2026") {
			t.Errorf("device zone %q: the last known zone is lost", zone)
		}
	}
	if _, _, body := open(t, srv, seed.AdminEmail).get("/admin/payments?q=" + p.Invoice); !strings.Contains(body, "13:30 31/03/2026") {
		t.Error("a second device without a zone does not use the last one known")
	}
}

func TestTypedTimesAreInTheReadersZone(t *testing.T) {
	t.Parallel()
	a, srv := newServer(t)
	admin := open(t, srv, seed.AdminEmail).in("Asia/Tokyo")
	admin.post("/admin/announcements", "title", "Bảo trì", "text", "Tối nay", "audience", "all", "level", "info", "active", "on", "starts_at", "2027-01-01T08:00", "ends_at", "2027-01-01T10:00")
	n := find(t, a.Deps.Store.Announcements, repository.Where("title = ?", "Bảo trì"))
	if got := n.StartsAt.UTC().Format(time.RFC3339); got != "2026-12-31T23:00:00Z" {
		t.Errorf("08:00 in Tokyo is stored as %s", got)
	}
	for zone, want := range map[string]string{"Asia/Tokyo": "2027-01-01T08:00", "Asia/Ho_Chi_Minh": "2027-01-01T06:00"} {
		if _, _, body := admin.in(zone).get("/admin/announcements"); !strings.Contains(body, `value="`+want+`"`) || !strings.Contains(body, "Giờ của bạn: "+strings.ReplaceAll(domain.ZoneLabel(domain.LoadZone(zone)), "+", "&#43;")) {
			t.Errorf("%s: the form does not show %s with its zone", zone, want)
		}
	}
}

func TestChosenZoneWinsOverTheDevice(t *testing.T) {
	t.Parallel()
	a, srv := newServer(t)
	fan := open(t, srv, seed.FanEmail).in("Asia/Tokyo")
	me := func() *domain.User { return find(t, a.Deps.Store.Users, repository.Where("email = ?", seed.FanEmail)) }
	profile := func(zone string) int {
		u := me()
		return fan.try("/settings/profile", "name", u.DisplayName, "username", u.Username, "bio", u.Bio, "country", u.Country, "locale", "vi", "timezone", zone)
	}
	if _, _, body := fan.get("/settings"); !strings.Contains(body, `data-zone="Asia/Tokyo"`) || !strings.Contains(body, "Theo thiết bị (Tokyo, GMT&#43;9)") {
		t.Error("the settings do not say which zone the device has")
	}
	if status := profile("Mars/Base"); status != http.StatusUnprocessableEntity || me().TimezoneFixed {
		t.Errorf("a wrong zone = %d", status)
	}
	profile("Europe/Paris")
	fan.get("/settings") // shows and drops the message of the form
	if _, _, body := fan.get("/settings"); strings.Contains(body, "data-zone") || !strings.Contains(body, `<option value="Europe/Paris" selected>`) {
		t.Error("a chosen zone must not follow the device")
	}
	if u := me(); u.Timezone != "Europe/Paris" || !u.TimezoneFixed {
		t.Errorf("stored zone = %q, %v", u.Timezone, u.TimezoneFixed)
	}
	profile("")
	fan.get("/settings")
	if u := me(); u.Timezone != "Asia/Tokyo" || u.TimezoneFixed {
		t.Errorf("after going back to the device: %q, %v", u.Timezone, u.TimezoneFixed)
	}
	// Staff who visit an account see its times and leave its zone alone.
	admin := open(t, srv, seed.AdminEmail).in("America/New_York")
	admin.post("/admin/users/" + id(me().ID) + "/impersonate")
	if _, _, body := admin.get("/settings"); !strings.Contains(body, "(Tokyo, GMT&#43;9)") || strings.Contains(body, "data-zone") {
		t.Error("a visit does not show the times of the account")
	}
	if u := me(); u.Timezone != "Asia/Tokyo" {
		t.Errorf("a visit changed the zone to %q", u.Timezone)
	}
}

// The page asks js/zone.js to load it again only when nothing is lost by that.
func TestOnlyPlainPagesLoadAgain(t *testing.T) {
	t.Parallel()
	_, srv := newServer(t)
	guest := open(t, srv, "")
	if _, _, body := guest.get("/explore"); !strings.Contains(body, `data-zone="Asia/Ho_Chi_Minh"`) || !strings.Contains(body, "/static/js/zone.js") {
		t.Error("a guest's page does not tell its zone")
	}
	fan := open(t, srv, seed.FanEmail)
	if _, _, body := fan.post("/settings/profile", "name", "Minh Anh", "username", "minh-anh", "locale", "vi"); !strings.Contains(body, "Đã lưu hồ sơ") || strings.Contains(body, "data-zone") {
		t.Error("a page with a message would be loaded again and lose it")
	}
}
