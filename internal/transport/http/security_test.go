package transport_test

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/npbtruong/gotreon/internal/config"
	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/repository"
	"github.com/npbtruong/gotreon/internal/seed"
)

func (b browser) with(method, path, body string, headers ...string) (int, http.Header, string) {
	b.t.Helper()
	req, _ := http.NewRequestWithContext(b.t.Context(), method, b.srv.URL+path, strings.NewReader(body))
	for i := 0; i < len(headers); i += 2 {
		if headers[i] == "Host" {
			req.Host = headers[i+1]
		}
		req.Header.Set(headers[i], headers[i+1])
	}
	res, err := b.c.Do(req)
	if err != nil {
		b.t.Fatal(err)
	}
	status, _, text := b.read(res, nil)
	return status, res.Header, text
}

// A development copy with demo accounts must not answer through a tunnel until its
// owner has set the public address, which switches the protection on.
func TestPrivateCopyRefusesTunnels(t *testing.T) {
	t.Parallel()
	_, srv := newServer(t)
	guest := open(t, srv, "")
	for _, h := range [][]string{{"Host", "abc.trycloudflare.com"}, {"X-Forwarded-For", "203.0.113.9"}, {"X-Forwarded-For", "127.0.0.1, 203.0.113.9"}, {"Cf-Connecting-Ip", "203.0.113.9"}} {
		for _, path := range []string{"/login", "/healthz", "/pay/vnpay/ipn"} {
			if status, _, _ := guest.with("GET", path, "", h...); status != http.StatusMisdirectedRequest {
				t.Errorf("%s with %v = %d", path, h, status)
			}
		}
	}
	for _, h := range [][]string{{"Host", "localhost:8080"}, {"Host", "127.0.0.1"}, {"Host", "[::1]:8080"}, {"X-Forwarded-For", "127.0.0.1"}} {
		if status, _, _ := guest.with("GET", "/login", "", h...); status != 200 {
			t.Errorf("this computer with %v = %d", h, status)
		}
	}
	_, public := newServer(t, func(cfg *config.Config) { cfg.BaseURL = "https://gotreon.example" })
	if status, _, _ := open(t, public, "").with("GET", "/login", "", "Host", "gotreon.example", "X-Forwarded-For", "203.0.113.9"); status != 200 {
		t.Errorf("a public site refuses its visitors: %d", status)
	}
}

// Staff of a public site need a second factor; only the throw-away demo does without.
func TestStaffNeedASecondFactorInPublic(t *testing.T) {
	t.Parallel()
	for demo, want := range map[bool]string{false: "/settings/security", true: "/admin"} {
		_, srv := newServer(t, func(cfg *config.Config) { cfg.BaseURL, cfg.Demo = "http://gotreon.example", demo })
		if _, end, _ := open(t, srv, seed.AdminEmail).get("/admin"); end != want {
			t.Errorf("demo %v: the admin area leads to %s, want %s", demo, end, want)
		}
	}
}

func TestVisitingStaffCannotTouchTheAccount(t *testing.T) {
	t.Parallel()
	a, srv := newServer(t, func(cfg *config.Config) { cfg.GoogleClientID, cfg.GoogleClientSecret = "id", "secret" })
	admin := open(t, srv, seed.AdminEmail)
	fan := find(t, a.Deps.Store.Users, repository.Where("email = ?", seed.FanEmail))
	if _, end, _ := admin.post("/admin/users/" + id(fan.ID) + "/impersonate"); end != "/home" {
		t.Fatalf("the visit starts at %s", end)
	}
	for _, path := range []string{"/auth/google", "/auth/google/callback?state=x&code=y", "/auth/change-email?token=x", "/settings/2fa"} {
		if status, _, _ := admin.with("GET", path, "", "HX-Request", "true"); status != 422 {
			t.Errorf("GET %s during a visit = %d, want a refusal", path, status)
		}
	}
	if status := admin.try("/settings/profile", "name", "Changed", "username", "changed"); status != 422 {
		t.Errorf("posting during a visit = %d", status)
	}
	admin.get("/locale/en")
	if u := find(t, a.Deps.Store.Users, repository.ByID(fan.ID)); u.Locale != "vi" {
		t.Error("a visit changed the language of the account")
	}
}

func TestPicturesDoNotSwitchTheLanguage(t *testing.T) {
	t.Parallel()
	a, srv := newServer(t)
	fan := open(t, srv, seed.FanEmail)
	locale := func() string {
		return find(t, a.Deps.Store.Users, repository.Where("email = ?", seed.FanEmail)).Locale
	}
	fan.with("GET", "/locale/en", "", "Sec-Fetch-Dest", "image")
	if locale() != "vi" {
		t.Error("an image in a post switched the language")
	}
	fan.with("GET", "/locale/en", "", "Sec-Fetch-Dest", "document")
	if locale() != "en" {
		t.Error("the language link does nothing")
	}
}

// google stands in for the login provider: the code is the subject of the profile.
func google(t *testing.T) *httptest.Server {
	m := http.NewServeMux()
	m.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": r.FormValue("code"), "token_type": "Bearer"})
	})
	m.HandleFunc("/me", func(w http.ResponseWriter, r *http.Request) {
		sub := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		_ = json.NewEncoder(w).Encode(map[string]any{"sub": sub, "email": sub + "@example.com", "email_verified": true, "name": sub})
	})
	srv := httptest.NewServer(m)
	t.Cleanup(srv.Close)
	return srv
}

// An account gets another login only after its owner asked for it with the password.
func TestLinkingALoginNeedsThePassword(t *testing.T) {
	t.Parallel()
	a, srv := newServer(t, func(cfg *config.Config) { cfg.GoogleClientID, cfg.GoogleClientSecret = "id", "secret" })
	idp := google(t)
	p := a.Deps.Providers[0]
	p.Config.Endpoint.TokenURL, p.Config.Endpoint.AuthURL, p.ProfileURL = idp.URL+"/token", idp.URL+"/auth", idp.URL+"/me"
	victim := find(t, a.Deps.Store.Users, repository.Where("email = ?", seed.FanEmail))
	linked := func() int64 {
		n, err := a.Deps.Store.Identities.Count(t.Context(), repository.Where("user_id = ?", victim.ID))
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	b := open(t, srv, seed.FanEmail)
	b.c.CheckRedirect = func(r *http.Request, _ []*http.Request) error {
		if strings.HasPrefix(r.URL.String(), idp.URL) {
			return http.ErrUseLastResponse
		}
		return nil
	}
	state := func(res *http.Response, err error) string {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		u, _ := url.Parse(res.Header.Get("Location"))
		return u.Query().Get("state")
	}

	// A link on another site starts the plain login: nothing is attached.
	s := state(b.c.Get(srv.URL + "/auth/google"))
	if s == "" {
		t.Fatal("the login did not start")
	}
	b.get("/auth/google/callback?code=attacker&state=" + url.QueryEscape(s))
	if linked() != 0 {
		t.Fatal("a stranger's login was attached to the account")
	}

	b = open(t, srv, seed.FanEmail)
	b.c.CheckRedirect = func(r *http.Request, _ []*http.Request) error {
		if strings.HasPrefix(r.URL.String(), idp.URL) {
			return http.ErrUseLastResponse
		}
		return nil
	}
	if status := b.try("/settings/link/google", "password", "wrong"); status != 422 {
		t.Errorf("a wrong password starts the linking: %d", status)
	}
	s = state(b.c.PostForm(srv.URL+"/settings/link/google", url.Values{"password": {seed.Password}}))
	if s == "" {
		t.Fatal("the linking did not start")
	}
	if _, end, _ := b.get("/auth/google/callback?code=mine&state=" + url.QueryEscape(s)); end != "/settings/security" || linked() != 1 {
		t.Errorf("linking ends at %s with %d logins", end, linked())
	}
}

// Uploaded files are data: neither the browser nor htmx may run them as a page.
func TestUploadedPagesNeverRun(t *testing.T) {
	t.Parallel()
	a, srv := newServer(t)
	creator := open(t, srv, seed.CreatorEmail)
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	part, _ := w.CreateFormFile("file", "page.html")
	_, _ = part.Write([]byte("<!doctype html><html><body><form action=/settings/email method=post hx-trigger=load></form></body></html>"))
	_ = w.Close()
	form := body.String()
	if _, h, _ := open(t, srv, "").with("POST", "/studio/media", form, "Content-Type", w.FormDataContentType(), "HX-Request", "true"); !strings.Contains(h.Get("HX-Location")+h.Get("HX-Redirect"), "/login") {
		t.Errorf("a guest uploads: %v", h)
	}
	if status, _, text := creator.with("POST", "/studio/media", form, "Content-Type", w.FormDataContentType(), "HX-Request", "true"); status >= 400 {
		t.Fatalf("upload = %d %s", status, text)
	}
	m := find(t, a.Deps.Store.Media, repository.Where("name = 'page.html'"))
	link := a.Services.Media.URL(m)
	status, h, _ := creator.with("GET", link, "")
	if status != 200 || h.Get("Content-Type") != "application/octet-stream" || !strings.HasPrefix(h.Get("Content-Disposition"), "attachment") || !strings.Contains(h.Get("Content-Security-Policy"), "sandbox") {
		t.Errorf("uploaded page = %d %v", status, h)
	}
	for _, k := range []string{"HX-Request", "HX-Boosted"} {
		if status, _, _ := creator.with("GET", link, "", "HX-Request", "true", k, "true"); status != 403 {
			t.Errorf("htmx may load an uploaded page: %d", status)
		}
	}
	for path, where := range map[string]string{"/p/" + id(find(t, a.Deps.Store.Posts, repository.Where("creator_id = ? AND access = 'public' AND body_html <> '' AND status = 'published'", page1(t, a).ID)).ID): "post", "/moc-lam?tab=about": "page"} {
		if _, _, text := creator.get(path); strings.Contains(text, `class="prose"`) && !strings.Contains(text, `class="prose" hx-boost="false"`) {
			t.Errorf("links written by the author of a %s run through htmx", where)
		}
	}
}

// Staff settle a refund that the provider never confirmed.
func TestStaffSettleAnUnconfirmedRefund(t *testing.T) {
	t.Parallel()
	a, srv := newServer(t)
	admin := open(t, srv, seed.AdminEmail)
	p := find(t, a.Deps.Store.Payments, repository.Where("status = 'succeeded' AND refunded = 0 AND kind = 'renewal'"), repository.Order("id DESC"))
	if _, err := a.Deps.Store.Payments.Update(t.Context(), map[string]any{"refunded": 1, "status": domain.PaymentPartial}, repository.ByID(p.ID)); err != nil {
		t.Fatal(err)
	}
	r := &domain.Refund{PaymentID: p.ID, Amount: 1, Reason: "waiting", IssuedBy: 1, Unconfirmed: true}
	if err := a.Deps.Store.Refunds.Create(t.Context(), r); err != nil {
		t.Fatal(err)
	}
	if _, _, body := admin.get("/admin"); !strings.Contains(body, "/admin/payments?status=unconfirmed") {
		t.Error("the dashboard does not mention the refund")
	}
	if _, _, body := admin.get("/admin/payments?status=unconfirmed"); !strings.Contains(body, p.Invoice) || strings.Count(body, "/admin/payments/") < 1 {
		t.Error("the list does not show the payment")
	}
	if _, _, body := admin.get("/admin/payments/" + id(p.ID)); !strings.Contains(body, "/admin/refunds/"+id(r.ID)+"/settle") {
		t.Error("the payment has no buttons to settle the refund")
	}
	if status := open(t, srv, seed.CreatorEmail).try("/admin/refunds/"+id(r.ID)+"/settle", "sent", "1"); status != 404 && status != 403 {
		t.Errorf("a creator settles refunds: %d", status)
	}
	if status, _, _ := admin.post("/admin/refunds/"+id(r.ID)+"/settle", "sent", "1"); status != 200 {
		t.Errorf("settling = %d", status)
	}
	if find(t, a.Deps.Store.Refunds, repository.ByID(r.ID)).Unconfirmed {
		t.Error("the refund still waits")
	}
}

// Slow senders are cut off, but the connection still answers normal requests.
func TestBigFormsAreRefused(t *testing.T) {
	t.Parallel()
	_, srv := newServer(t)
	fan := open(t, srv, seed.FanEmail)
	fan.c.Timeout = 10 * time.Second
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	part, _ := w.CreateFormFile("file", "a.jpg")
	_, _ = part.Write(bytes.Repeat([]byte("x"), 25<<20))
	_ = w.Close()
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL+"/settings/avatar", &body)
	req.Header.Set("Content-Type", w.FormDataContentType())
	req.Header.Set("HX-Request", "true")
	res, err := fan.c.Do(req)
	if err == nil {
		defer res.Body.Close()
		if res.StatusCode != 422 && res.StatusCode != 413 {
			t.Errorf("25 MB for an avatar = %d", res.StatusCode)
		}
	}
	if status, _, _ := fan.get("/home"); status != 200 {
		t.Errorf("the next page = %d", status)
	}
}
