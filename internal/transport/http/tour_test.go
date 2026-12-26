package transport_test

import (
	"io/fs"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/npbtruong/gotreon/internal/config"
	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/platform/security"
	"github.com/npbtruong/gotreon/internal/repository"
	"github.com/npbtruong/gotreon/internal/seed"
	"github.com/npbtruong/gotreon/internal/testkit"
	"github.com/npbtruong/gotreon/web"
)

var tourTag = regexp.MustCompile(`<dialog class="tour" id="tour" data-tour="(\w+)" data-keep="(\w+)"( data-auto)?`)

// tour returns the overview tour a page can run: its key, whether it starts by itself and
// who remembers that it was seen.
func (b browser) tour(path string) (key string, auto bool, keep string) {
	b.t.Helper()
	_, _, body := b.get(path)
	if m := tourTag.FindStringSubmatch(body); m != nil {
		return m[1], m[3] != "", m[2]
	}
	return "", false, ""
}

// Each area has an overview tour. It runs on the first page of the area and starts by
// itself until it is finished or skipped once. Every page of the area links to it.
func TestToursStartOnce(t *testing.T) {
	t.Parallel()
	a, srv := newServer(t)
	for _, area := range []struct {
		email, key, home string
		others           []string
	}{
		{seed.FanEmail, "fan", "/home", []string{"/library", "/explore", "/settings/profile", "/moc-lam", "/help"}},
		{seed.CreatorEmail, "studio", "/studio", []string{"/studio/posts", "/studio/payouts"}},
		{seed.AdminEmail, "admin", "/admin", []string{"/admin/categories", "/admin/payouts"}},
	} {
		b := open(t, srv, area.email)
		if key, auto, keep := b.tour(area.home); key != area.key || !auto || keep != "account" {
			t.Errorf("%s offers tour %q, auto %v, kept by %q", area.home, key, auto, keep)
		}
		for _, path := range append(area.others, area.home) {
			_, _, body := b.get(path)
			if n := strings.Count(body, `href="`+area.home+`#take-tour"`); n != 1 {
				t.Errorf("%s has %d links to the tour of %s, want 1", path, n, area.home)
			}
			if path != area.home && tourTag.MatchString(body) {
				t.Errorf("%s runs the tour of %s", path, area.home)
			}
		}
		for range 2 { // a replayed tour ends again
			if status := b.try("/settings/tours/" + area.key); status != http.StatusNoContent {
				t.Errorf("closing the %s tour = %d", area.key, status)
			}
		}
		if key, auto, _ := b.tour(area.home); key != area.key || auto {
			t.Errorf("after the tour %s offers %q, auto %v", area.home, key, auto)
		}
		if u := find(t, a.Deps.Store.Users, repository.Where("email = ?", area.email)); !slices.Equal(u.SeenTours, []string{area.key}) {
			t.Errorf("%s has seen %v", area.email, u.SeenTours)
		}
	}
	fan := open(t, srv, seed.FanEmail)
	for _, key := range []string{"guest", "admin-payouts"} { // the guide of a page is never remembered
		if status := fan.try("/settings/tours/" + key); status != http.StatusNotFound {
			t.Errorf("an account remembers the tour %s: %d", key, status)
		}
	}
}

func TestTourOfVisitors(t *testing.T) {
	t.Parallel()
	a, srv := newServer(t)
	guest := open(t, srv, "")
	if key, auto, keep := guest.tour("/"); key != "guest" || !auto || keep != "browser" {
		t.Errorf("guests get tour %q, auto %v, kept by %q", key, auto, keep)
	}
	for _, path := range []string{"/moc-lam", "/explore", "/login"} {
		if key, _, _ := guest.tour(path); key != "" {
			t.Errorf("the tour %q interrupts somebody who follows a link to %s", key, path)
		}
	}

	// Staff who visit as somebody else must not use up that person's tour.
	admin := open(t, srv, seed.AdminEmail)
	fan := find(t, a.Deps.Store.Users, repository.Where("email = ?", seed.FanEmail))
	admin.post("/admin/users/" + id(fan.ID) + "/impersonate")
	if _, _, body := admin.get("/home"); tourTag.MatchString(body) || strings.Contains(body, "#take-tour") {
		t.Error("a visit offers the tour")
	} else if !strings.Contains(body, `class="guide-fab"`) {
		t.Error("a visit has no page guide")
	}
	if status := admin.try("/settings/tours/fan"); status != http.StatusUnprocessableEntity {
		t.Errorf("a visit closes a tour: %d", status)
	}
}

// A role without the overview enters the admin area at the first page it may open.
func TestAdminHomeOfEveryRole(t *testing.T) {
	t.Parallel()
	a, srv := newServer(t)
	role := find(t, a.Deps.Store.StaffRoles, repository.Where("name = ?", "Hỗ trợ khách hàng"))
	if _, err := a.Deps.Store.Users.Update(t.Context(), map[string]any{"staff_role_id": role.ID}, repository.Where("email = ?", seed.FanEmail)); err != nil {
		t.Fatal(err)
	}
	staff := open(t, srv, seed.FanEmail)
	for _, info := range domain.AllPermissions {
		role.Permissions = []string{info.Key}
		if err := a.Deps.Store.StaffRoles.Patch(t.Context(), role, "permissions"); err != nil {
			t.Fatal(err)
		}
		if info.Key == domain.PermRefunds { // a right on the pages of another one
			continue
		}
		home := find(t, a.Deps.Store.Users, repository.Where("email = ?", seed.FanEmail), repository.With("StaffRole")).AdminHome()
		status, _, body := staff.get(home)
		if status != http.StatusOK || !tourTag.MatchString(body) || !strings.Contains(body, `class="guide-fab"`) {
			t.Errorf("a role with only %s enters at %s: status %d", info.Key, home, status)
		}
		if _, _, body := staff.get("/library"); !strings.Contains(body, `<a href="`+home+`">`) {
			t.Errorf("the account menu of a role with only %s does not lead to %s", info.Key, home)
		}
	}
}

// People share the accounts of a demo, so there each browser remembers for itself.
func TestToursOfADemo(t *testing.T) {
	t.Parallel()
	_, srv := newServer(t, func(cfg *config.Config) { cfg.Demo = true })
	fan := open(t, srv, seed.FanEmail)
	fan.try("/settings/tours/fan")
	if _, auto, keep := fan.tour("/home"); !auto || keep != "browser" {
		t.Errorf("in a demo the tour is auto %v, kept by %q", auto, keep)
	}
}

// withoutGuide are the pages that show no guide button: there is nothing to explain, or
// nothing should distract from the one thing to do.
var withoutGuide = []string{"public-error", "public-adult"}

// guides returns the block "guide" of every page of the three areas, by folder and name.
func guides(t *testing.T) map[string]string {
	t.Helper()
	files, err := fs.Glob(web.Files, "templates/pages/*/*.html")
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]string{}
	for _, file := range files {
		raw, err := fs.ReadFile(web.Files, file)
		if err != nil {
			t.Fatal(err)
		}
		key := strings.ReplaceAll(strings.TrimSuffix(strings.TrimPrefix(file, "templates/pages/"), ".html"), "/", "-")
		_, block, ok := strings.Cut(string(raw), `{{define "guide"}}`)
		wanted := !strings.HasPrefix(key, "auth-") && !strings.HasPrefix(key, "bare-") && !slices.Contains(withoutGuide, key)
		if ok != wanted {
			t.Errorf("%s has a guide: %v, want %v", key, ok, wanted)
		}
		if ok {
			found[key] = block
		}
	}
	return found
}

var (
	stepTarget = regexp.MustCompile(`"At" "([^"]+)"`)
	attribute  = regexp.MustCompile(`\[([a-z-]+)(?:([$^]?)='([^']*)')?\]`)
	name       = regexp.MustCompile(`([.#])([a-z][a-z0-9-]*)`)
)

// missing returns the first part of a CSS selector that nothing on the page matches.
// It looks at attributes, classes and ids one by one, which is enough to notice that
// one of them was renamed.
func missing(body, selector string) string {
	for _, m := range attribute.FindAllStringSubmatch(selector, -1) {
		if !strings.Contains(m[0], "=") {
			if !strings.Contains(body, " "+m[1]) {
				return m[0]
			}
			continue
		}
		value := regexp.QuoteMeta(m[3])
		if m[2] == "$" {
			value = `[^"]*` + value
		}
		if value += `"`; m[2] == "^" {
			value = strings.TrimSuffix(value, `"`)
		}
		if !regexp.MustCompile(m[1] + `="` + value).MatchString(body) {
			return m[0]
		}
	}
	for _, m := range name.FindAllStringSubmatch(attribute.ReplaceAllString(selector, ""), -1) {
		pattern := `class="[^"]*\b` + m[2] + `\b`
		if m[1] == "#" {
			pattern = `id="` + m[2] + `"`
		}
		if !regexp.MustCompile(pattern).MatchString(body) {
			return m[0]
		}
	}
	return ""
}

// Every step points at something: a renamed address or class would silently drop it.
func TestTourStepsPointAtThePage(t *testing.T) {
	t.Parallel()
	raw, err := fs.ReadFile(web.Files, "templates/partials/tour.html")
	if err != nil {
		t.Fatal(err)
	}
	a, srv := newServer(t)
	// the checklist is there while a page is not public yet
	if _, err := a.Deps.Store.Creators.Update(t.Context(), map[string]any{"status": domain.CreatorDraft}, repository.Where("slug = ?", "moc-lam")); err != nil {
		t.Fatal(err)
	}
	areas := map[string]struct{ email, path string }{"guest": {"", "/"}, "fan": {seed.FanEmail, "/home"}, "studio": {seed.CreatorEmail, "/studio"}, "admin": {seed.AdminEmail, "/admin"}}
	for key, area := range areas {
		_, block, ok := strings.Cut(string(raw), `{{define "tour-`+key+`"}}`)
		if !ok {
			t.Fatalf("there is no tour for %s", key)
		}
		block, _, _ = strings.Cut(block, "{{end}}")
		_, _, body := open(t, srv, area.email).get(area.path)
		body, _, _ = strings.Cut(body, `<dialog class="tour" id="tour"`)
		steps := stepTarget.FindAllStringSubmatch(block, -1)
		if len(steps) < 2 {
			t.Errorf("the %s tour has %d steps", key, len(steps))
		}
		for _, step := range steps {
			if part := missing(body, step[1]); part != "" {
				t.Errorf("the %s tour points at %s, but %s has no %s", key, step[1], area.path, part)
			}
		}
	}
}

// The same for the guides of single pages, which every page has. They are about that page
// only and wait for the button. A step may name other places to point at when a list is
// empty; here every list has something in it, so the first one has to exist.
func TestGuideStepsPointAtThePage(t *testing.T) {
	t.Parallel()
	a, srv := newServer(t, withProviders(testkit.NewProviders(t)))
	ctx, store := t.Context(), a.Deps.Store
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	change := func(_ int64, err error) { t.Helper(); must(err) }
	fan := find(t, store.Users, repository.Where("email = ?", seed.FanEmail))
	page := find(t, store.Creators, repository.Where("slug = ?", "moc-lam"))
	tier := tierOf(t, a, fan)
	paid := find(t, store.Payments, repository.Where("user_id = ? AND status = ?", fan.ID, domain.PaymentSucceeded))
	member := find(t, store.Memberships, repository.Where("user_id = ? AND kind = ? AND status = ? AND cancel_at_end = ?", fan.ID, domain.KindPaid, domain.MemberActive, false))
	follower := find(t, store.Memberships, repository.Where("creator_id = ? AND kind = ? AND status = ?", page.ID, domain.KindPaid, domain.MemberActive))
	benefit := find(t, store.Benefits, repository.Where("creator_id = ? AND deliverable = ? AND id IN (SELECT benefit_id FROM tier_benefits)", page.ID, true))
	posted := find(t, store.Tiers, repository.Where("id IN (SELECT tier_id FROM tier_benefits WHERE benefit_id = ?)", benefit.ID))
	change(store.Memberships.Update(ctx, map[string]any{"tier_id": posted.ID}, repository.ByID(follower.ID)))
	must(store.Webhooks.Create(ctx, &domain.Webhook{CreatorID: page.ID, URL: "https://example.com/hook", Events: []string{"post.published"}, Active: false}))
	order := &domain.Checkout{Ref: "GT-GUIDE", Gateway: "vnpay", UserID: fan.ID, CreatorID: page.ID, Kind: domain.PayMembership, Currency: "VND", Total: 50000, Amount: 50000, Status: domain.CheckoutReview, ExpiresAt: domain.Now()}
	must(store.Checkouts.Create(ctx, order))
	must(store.Gifts.Create(ctx, &domain.Gift{CreatorID: tier.CreatorID, TierID: tier.ID, BuyerID: fan.ID, Months: 1, Code: "GUIDE", Status: "active", ExpiresAt: domain.Now().AddDate(1, 0, 0)}))
	must(store.Team.Create(ctx, &domain.CreatorTeamMember{CreatorID: page.ID, Email: fan.Email, Role: "editor", TokenHash: security.Hash("guide-invite")}))
	must(store.Tickets.Create(ctx, &domain.SupportTicket{UserID: fan.ID, Subject: "Hỏi", Status: domain.TicketOpen, Priority: "normal", Category: "other"}))
	ticket := find(t, store.Tickets, repository.Where("user_id = ?", fan.ID))
	strike := find(t, store.Strikes, repository.Where("appeal_status = ?", "pending"))
	post := find(t, store.Posts, repository.Where("creator_id = ? AND status = ? AND access = ?", page.ID, domain.PostPublished, domain.AccessPublic))
	help := find(t, store.Articles, repository.Where("kind = ?", "help"))

	owner, reader, boss := open(t, srv, seed.CreatorEmail), open(t, srv, seed.FanEmail), open(t, srv, seed.AdminEmail)
	type place struct {
		who  browser
		path string
	}
	places := map[string]place{
		"admin-dashboard": {boss, "/admin"}, "admin-article-form": {boss, "/admin/articles/new"},
		"admin-user": {boss, "/admin/users/" + id(fan.ID)}, "admin-creator": {boss, "/admin/creators/" + id(page.ID)},
		"admin-payment": {boss, "/admin/payments/" + id(paid.ID)}, "admin-checkout": {boss, "/admin/checkouts/" + id(order.ID)},
		"admin-ticket": {boss, "/admin/tickets/" + id(ticket.ID)},

		"studio-overview": {owner, "/studio"}, "studio-post-form": {owner, "/studio/posts/new"}, "studio-product-form": {owner, "/studio/shop/new"},
		"studio-member": {owner, "/studio/audience/" + id(follower.ID)}, "studio-deliveries": {owner, "/studio/deliveries?benefit=" + id(benefit.ID)},

		"public-landing": {open(t, srv, ""), "/"}, "public-creator": {reader, page.URL()}, "public-post": {reader, "/p/" + id(post.ID)},
		"public-niche":   {reader, "/niches/" + find(t, store.Niches, repository.Where("status = ?", "active")).Slug},
		"public-product": {reader, "/shop/2"}, "public-buy": {reader, "/shop/buy/product/2"}, "public-checkout": {reader, "/checkout/" + id(tier.ID)},
		"public-order": {reader, "/orders/" + order.Ref}, "public-subscribed": {reader, "/checkout/done/" + id(member.ID)},
		"public-renew": {reader, "/settings/memberships/" + id(member.ID) + "/renew"}, "public-gift-buy": {reader, page.URL() + "/gift"},
		"public-gift-sent": {reader, "/gifts/sent/GUIDE"}, "public-gift": {reader, "/gift/GUIDE"}, "public-invite": {reader, "/invite/guide-invite"},
		"public-profile": {reader, "/u/" + fan.Username}, "public-article": {reader, "/help/" + help.Slug}, "public-ticket": {reader, "/support/" + id(ticket.ID)},
		"public-receipt":             {reader, "/settings/billing/" + paid.Invoice},
		"public-settings-membership": {reader, "/settings/memberships/" + id(member.ID)}, "public-settings-cancel": {reader, "/settings/memberships/" + id(member.ID) + "/cancel"},
		"public-settings-profile": {reader, "/settings"},
	}
	// The states these steps are about: a page that waits for approval, an appeal, a membership to pay by hand.
	change(store.Memberships.Update(ctx, map[string]any{"pay_via": "vnpay", "payment_method_id": nil, "period_end": domain.Now().AddDate(0, 0, 2)}, repository.ByID(member.ID)))
	read := map[string]string{}
	load := func(key string) {
		at, ok := places[key]
		if !ok {
			area, name, _ := strings.Cut(key, "-")
			at = map[string]place{"admin": {boss, "/admin/"}, "studio": {owner, "/studio/"}, "public": {reader, "/"}}[area]
			at.path += strings.Replace(name, "settings-", "settings/", 1)
			if area == "admin" || area == "studio" {
				at.path = "/" + area + "/" + name
			}
			places[key] = at
		}
		status, path, body := at.who.get(at.path)
		if status != http.StatusOK || path != strings.Split(at.path, "?")[0] {
			t.Errorf("%s: %s = %d at %s", key, at.path, status, path)
		}
		read[key] = body
	}
	written := guides(t)
	load("admin-strikes") // while the appeal waits for an answer
	change(store.Strikes.Update(ctx, map[string]any{"creator_id": page.ID, "appeal_status": ""}, repository.ByID(strike.ID)))
	for key := range written {
		if key != "admin-strikes" && key != "admin-creator" {
			load(key)
		}
	}
	change(store.Creators.Update(ctx, map[string]any{"status": domain.CreatorDraft, "status_reason": "pending_review"}, repository.ByID(page.ID)))
	load("admin-creator")

	for key, block := range written {
		body, guide, ok := strings.Cut(read[key], `<button type="button" class="guide-fab" data-tour-do="guide"`)
		if !ok || strings.Count(read[key], "data-tour-do=\"guide\"") != 1 {
			t.Errorf("%s has no guide button at %s", key, places[key].path)
			continue
		}
		guide, _, _ = strings.Cut(guide, "</dialog>")
		if !strings.Contains(guide, `id="guide"`) || strings.Contains(guide, "data-auto") || !strings.Contains(guide, `<section class="tour-step"`) {
			t.Errorf("the guide of %s is empty or starts by itself", key)
		}
		for _, step := range stepTarget.FindAllStringSubmatch(block, -1) {
			first, _, _ := strings.Cut(step[1], ", ")
			if part := missing(body, first); part != "" {
				t.Errorf("the guide of %s points at %s, but %s has no %s", key, first, places[key].path, part)
			}
		}
	}

	guest := open(t, srv, "")
	for _, path := range []string{"/login", "/register", "/no-such-page", "/terms"} {
		if _, _, body := guest.get(path); strings.Contains(body, "guide-fab") {
			t.Errorf("%s has a guide button, but nothing to explain", path)
		}
	}
}

// Support staff may look at payments but not refund them. The guide leaves out a step
// whose form is not on the page, so it says nothing about refunds to them either.
func TestStaffSeeOnlyWhatTheyMayDo(t *testing.T) {
	t.Parallel()
	a, srv := newServer(t)
	role := find(t, a.Deps.Store.StaffRoles, repository.Where("name = ?", "Hỗ trợ khách hàng"))
	if _, err := a.Deps.Store.Users.Update(t.Context(), map[string]any{"staff_role_id": role.ID}, repository.Where("email = ?", seed.FanEmail)); err != nil {
		t.Fatal(err)
	}
	paid := find(t, a.Deps.Store.Payments, repository.Where("status = ?", domain.PaymentSucceeded))
	path := "/admin/payments/" + id(paid.ID)
	for email, may := range map[string]bool{seed.AdminEmail: true, seed.FanEmail: false} {
		status, _, body := open(t, srv, email).get(path)
		if status != http.StatusOK || strings.Contains(body, `action="`+path+`/refund"`) != may {
			t.Errorf("%s sees %s with status %d, but the refund does not match the right to refund: %v", email, path, status, may)
		}
	}
}

// The tabs of the user list that are not a status of the account.
func TestUserListTabs(t *testing.T) {
	t.Parallel()
	a, srv := newServer(t)
	if _, err := a.Deps.Store.Users.Update(t.Context(), map[string]any{"email_verified_at": nil}, repository.Where("email = ?", seed.FanEmail)); err != nil {
		t.Fatal(err)
	}
	admin := open(t, srv, seed.AdminEmail)
	for tab, email := range map[string]string{"staff": seed.AdminEmail, "unverified": seed.FanEmail} {
		_, _, body := admin.get("/admin/users?status=" + tab)
		_, body, _ = strings.Cut(body, "<tbody>")
		if n := strings.Count(body, `class="person"`); n != 1 || !strings.Contains(body, email) {
			t.Errorf("the tab %s lists %d people", tab, n)
		}
	}
}

// The guides explain these buttons, so they have to do what they say.
func TestSafetyButtons(t *testing.T) {
	t.Parallel()
	a, srv := newServer(t)
	ctx, store := t.Context(), a.Deps.Store
	admin := open(t, srv, seed.AdminEmail)
	fan := find(t, store.Users, repository.Where("email = ?", seed.FanEmail))
	boss := find(t, store.Users, repository.Where("email = ?", seed.AdminEmail))

	appeals, err := store.Strikes.Count(ctx, repository.Where("appeal_status = ?", "pending"))
	if err != nil || appeals == 0 {
		t.Fatalf("%d appeals are waiting: %v", appeals, err)
	}
	for tab, want := range map[string]int{"pending": int(appeals), "accepted": 0, "rejected": 0} {
		_, _, body := admin.get("/admin/strikes?status=" + tab)
		if n := strings.Count(body, `<article class="panel">`); n != want {
			t.Errorf("the tab %s lists %d strikes, want %d", tab, n, want)
		}
	}

	ticket := find(t, store.Tickets, repository.Where("status = ?", domain.TicketOpen))
	for _, assignee := range []int64{boss.ID, 0} {
		admin.post("/admin/tickets/"+id(ticket.ID)+"/status", "status", "open", "priority", "normal", "assignee", id(assignee))
		if got := find(t, store.Tickets, repository.ByID(ticket.ID)).AssigneeID; assignee == 0 && got != nil || assignee != 0 && (got == nil || *got != assignee) {
			t.Errorf("the ticket belongs to %v, want %d", got, assignee)
		}
	}

	if _, err := store.Reports.Delete(ctx, repository.Where("id > 0")); err != nil {
		t.Fatal(err)
	}
	note := &domain.Report{TargetType: "message", TargetID: 1, Reason: "other", Status: domain.ReportOpen}
	account := &domain.Report{TargetType: "user", TargetID: fan.ID, Reason: "other", Status: domain.ReportOpen}
	for _, r := range []*domain.Report{note, account} {
		if err := store.Reports.Create(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, body := admin.get("/admin/reports"); strings.Count(body, `value="suspend"`) != 1 {
		t.Error("only the report about an account can end in a suspension")
	} else if strings.Count(body, `value="remove"`) != 1 {
		t.Error("an account is suspended, not removed")
	}
	admin.post("/admin/reports/"+id(account.ID)+"/resolve", "action", "suspend", "note", "spam")
	if u, r := find(t, store.Users, repository.ByID(fan.ID)), find(t, store.Reports, repository.ByID(account.ID)); u.Status != domain.UserSuspended || r.Status != domain.ReportActioned {
		t.Errorf("after the suspension the account is %s and the report %s", u.Status, r.Status)
	}
}
