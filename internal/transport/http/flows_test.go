package transport_test

import (
	"bufio"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"html"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/npbtruong/gotreon/internal/app"
	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/repository"
	"github.com/npbtruong/gotreon/internal/seed"
)

type browser struct {
	t   *testing.T
	srv *httptest.Server
	c   *http.Client
}

func open(t *testing.T, srv *httptest.Server, email string) browser {
	t.Helper()
	return browser{t, srv, client(t, srv, email)}
}

// get returns the final status, address and body after redirects.
func (b browser) get(path string) (int, string, string) {
	b.t.Helper()
	return b.read(b.c.Get(b.srv.URL + path))
}

func (b browser) post(path string, pairs ...string) (int, string, string) {
	b.t.Helper()
	v := url.Values{}
	for i := 0; i < len(pairs); i += 2 {
		v.Add(pairs[i], pairs[i+1])
	}
	return b.read(b.c.PostForm(b.srv.URL+path, v))
}

// try posts like htmx does, so a refusal keeps its status code.
func (b browser) try(path string, pairs ...string) int {
	b.t.Helper()
	v := url.Values{}
	for i := 0; i < len(pairs); i += 2 {
		v.Add(pairs[i], pairs[i+1])
	}
	req, _ := http.NewRequestWithContext(b.t.Context(), http.MethodPost, b.srv.URL+path, strings.NewReader(v.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("HX-Request", "true")
	status, _, _ := b.read(b.c.Do(req))
	return status
}

func (b browser) read(res *http.Response, err error) (int, string, string) {
	b.t.Helper()
	if err != nil {
		b.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	return res.StatusCode, res.Request.URL.Path, string(raw)
}

func id(n int64) string { return strconv.FormatInt(n, 10) }

// find loads one row or fails the test.
func find[T any](t *testing.T, r repository.Repo[T], scopes ...repository.Scope) *T {
	t.Helper()
	v, err := r.First(t.Context(), scopes...)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func page1(t *testing.T, a *app.App) *domain.Creator {
	return find(t, a.Deps.Store.Creators, repository.Where("slug = ?", "moc-lam"))
}

// A stranger signs up, verifies, pays and reads what was locked before.
func TestSignUpThenSubscribe(t *testing.T) {
	t.Parallel()
	a, srv := newServer(t)
	b := open(t, srv, "")
	creator := page1(t, a)
	locked := find(t, a.Deps.Store.Posts, repository.Where("creator_id = ? AND access = 'paid' AND status = 'published'", creator.ID))
	secret := regexp.MustCompile(`<p>([^<]{12,})`).FindStringSubmatch(locked.BodyHTML)[1]

	if _, _, body := b.get("/p/" + id(locked.ID)); strings.Contains(body, secret) {
		t.Fatal("a guest can read a paid post")
	}
	status, path, _ := b.post("/register", "name", "Khách Mới", "email", "khach-moi@gotreon.test", "password", "a-long-test-password", "terms", "on", "next", "/moc-lam/membership")
	if status != 200 || path != "/moc-lam/membership" {
		t.Fatalf("register ended at %s (%d)", path, status)
	}
	mail := find(t, a.Deps.Store.Emails, repository.Where("recipient = ?", "khach-moi@gotreon.test"))
	link := regexp.MustCompile(`/auth/verify\?[^"<\s]+`).FindString(mail.HTML)
	if status, _, _ := b.get(strings.ReplaceAll(link, "&amp;", "&")); link == "" || status != 200 {
		t.Fatalf("verification link %q = %d", link, status)
	}
	if u := find(t, a.Deps.Store.Users, repository.Where("email = ?", "khach-moi@gotreon.test")); !u.IsVerified() {
		t.Fatal("email is still unverified")
	}

	tier := find(t, a.Deps.Store.Tiers, repository.Where("creator_id = ? AND trial_days = 0 AND needs_shipping = 0", creator.ID))
	pay := func(card string) []string {
		return []string{"cadence", "monthly", "method", "new", "card", card, "cvc", "123", "exp_month", "12", "exp_year", "2032"}
	}
	if status := b.try("/checkout/"+id(tier.ID), pay("4000000000000002")...); status != http.StatusUnprocessableEntity {
		t.Fatalf("declined card = %d, want 422", status)
	}
	if _, _, body := b.get("/p/" + id(locked.ID)); strings.Contains(body, secret) {
		t.Fatal("a declined card opens the paid post")
	}
	newcomer := find(t, a.Deps.Store.Users, repository.Where("email = ?", "khach-moi@gotreon.test"))
	cards := func() int64 {
		n, err := a.Deps.Store.PaymentMethods.Count(t.Context(), repository.Where("user_id = ?", newcomer.ID))
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	if product := find(t, a.Deps.Store.Products, repository.Where("creator_id = ? AND status = 'published'", creator.ID)); b.try("/shop/buy/product/"+id(product.ID), pay("4000000000000002")...) != http.StatusUnprocessableEntity {
		t.Fatal("a declined card buys a product")
	}
	if n := cards(); n != 0 {
		t.Fatalf("%d refused cards were saved", n)
	}
	if status, path, _ := b.post("/checkout/"+id(tier.ID), pay("4242424242424242")...); status != 200 || !strings.HasPrefix(path, "/checkout/done/") {
		t.Fatalf("checkout ended at %s (%d)", path, status)
	}
	if _, _, body := b.get("/p/" + id(locked.ID)); !strings.Contains(body, secret) {
		t.Fatal("a paying member cannot read the paid post")
	}
	if n := cards(); n != 1 {
		t.Fatalf("%d cards are saved after paying with one", n)
	}

	// A new comment looks the same as after a reload, and keeps its replies.
	_, _, body := b.post("/p/"+id(locked.ID)+"/comments", "body", "Đọc xong muốn vẽ ngay.")
	if !strings.Contains(body, `<span class="badge">`+tier.Name+`</span>`) {
		t.Errorf("a new comment has no tier: %s", body)
	}
	cm := find(t, a.Deps.Store.Comments, repository.Where("user_id = ?", newcomer.ID))
	author := open(t, srv, seed.CreatorEmail)
	author.post("/p/"+id(locked.ID)+"/comments", "body", "Vẽ đi bạn!", "parent", id(cm.ID))
	if _, _, body := author.post("/comments/" + id(cm.ID) + "/pin"); !strings.Contains(body, "Vẽ đi bạn!") || !strings.Contains(body, `<span class="badge">`+tier.Name+`</span>`) {
		t.Errorf("a pinned comment lost its replies or its tier: %s", body)
	}
}

// Private files open only through the signed links printed for people with access.
func TestPrivateMediaNeedsAccess(t *testing.T) {
	t.Parallel()
	a, srv := newServer(t)
	post := find(t, a.Deps.Store.Posts, repository.Where("creator_id = ? AND access = 'members' AND kind = 'image' AND status = 'published'", page1(t, a).ID), repository.With("Media.Media"))
	path := "/media/" + post.Media[0].MediaID
	guest, creator := open(t, srv, ""), open(t, srv, seed.CreatorEmail)
	for name, b := range map[string]browser{"guest": guest, "creator": creator} {
		if status, _, _ := b.get(path); status != 403 {
			t.Errorf("%s opens an unsigned address: %d", name, status)
		}
	}
	signed := regexp.MustCompile(regexp.QuoteMeta(path) + `\?[^"\s]+`)
	if _, _, body := guest.get("/p/" + id(post.ID)); signed.MatchString(body) {
		t.Error("a guest receives the address of a private file")
	}
	_, _, body := creator.get("/p/" + id(post.ID))
	link := strings.ReplaceAll(signed.FindString(body), "&amp;", "&")
	if link == "" {
		t.Fatal("the creator's page has no signed address")
	}
	if status, _, _ := creator.get(link); status != 200 {
		t.Errorf("signed address = %d", status)
	}
	if status, _, _ := creator.get(link + "0"); status != 403 {
		t.Errorf("tampered signature = %d, want 403", status)
	}
}

// Nobody reaches the back office or a studio section above their role.
func TestAreasAreGuarded(t *testing.T) {
	t.Parallel()
	a, srv := newServer(t)
	guest, fan, creator := open(t, srv, ""), open(t, srv, seed.FanEmail), open(t, srv, seed.CreatorEmail)
	for _, path := range []string{"/admin", "/admin/users", "/admin/payouts", "/admin/settings", "/admin/audit", "/admin/payments.csv"} {
		for name, b := range map[string]browser{"fan": fan, "creator": creator} {
			if status, _, _ := b.get(path); status != 404 && status != 403 {
				t.Errorf("%s gets %s: %d", name, path, status)
			}
		}
		if _, end, _ := guest.get(path); end != "/login" {
			t.Errorf("guest at %s ends at %s", path, end)
		}
	}
	for _, path := range []string{"/admin/users/2/suspend", "/admin/creators/1/adjust", "/admin/payouts/1/process", "/admin/settings"} {
		if status := creator.try(path, "reason", "x", "amount", "1000000"); status != 404 && status != 403 {
			t.Errorf("creator posts to %s: %d", path, status)
		}
	}
	if _, end, _ := fan.get("/studio"); end != "/create" {
		t.Errorf("a fan without a page opens the studio: %s", end)
	}

	// The invited moderator works on the community, never on money.
	mod := open(t, srv, "ngoc-mai@gotreon.test")
	mail := find(t, a.Deps.Store.Emails, repository.Where("recipient = ? AND html LIKE '%/invite/%'", "ngoc-mai@gotreon.test"))
	invite := regexp.MustCompile(`/invite/[A-Za-z0-9_-]+`).FindString(mail.HTML)
	if invite == "" {
		t.Fatal("the invitation email has no link")
	}
	if status, _, _ := mod.post(invite); status != 200 {
		t.Fatalf("accepting the invitation = %d", status)
	}
	for path, want := range map[string]int{"/studio/comments": 200, "/studio/payouts": 403, "/studio/tiers": 403, "/studio/settings": 403, "/studio/audience.csv": 403} {
		if status, _, _ := mod.get(path); status != want {
			t.Errorf("moderator at %s = %d, want %d", path, status, want)
		}
	}
}

func TestCrossSitePostIsRefused(t *testing.T) {
	t.Parallel()
	_, srv := newServer(t)
	b := open(t, srv, seed.FanEmail)
	for header, value := range map[string]string{"Origin": "https://evil.example", "Sec-Fetch-Site": "cross-site"} {
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL+"/settings/profile", strings.NewReader("name=Hacked"))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set(header, value)
		if status, _, _ := b.read(b.c.Do(req)); status != http.StatusForbidden {
			t.Errorf("%s: %s = %d, want 403", header, value, status)
		}
	}
}

func TestOpenRedirectsAreBlocked(t *testing.T) {
	t.Parallel()
	_, srv := newServer(t)
	for _, next := range []string{"https://evil.example/", "//evil.example", `/\evil.example`, "javascript:alert(1)"} {
		b := open(t, srv, "")
		b.c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		res, err := b.c.PostForm(srv.URL+"/login", url.Values{"email": {seed.FanEmail}, "password": {seed.Password}, "next": {next}})
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if to := res.Header.Get("Location"); strings.Contains(to, "evil") || strings.HasPrefix(to, "javascript") {
			t.Errorf("next=%q redirects to %q", next, to)
		}
	}
}

// The authorization code flow with PKCE, then the API with its scopes.
func TestOAuthAndAPI(t *testing.T) {
	t.Parallel()
	a, srv := newServer(t)
	const callback = "https://app.example.invalid/callback"
	owner := find(t, a.Deps.Store.Users, repository.Where("email = ?", seed.CreatorEmail))
	app, secret, err := a.Services.Developer.CreateClient(t.Context(), owner.ID, "Ứng dụng thử", "", []string{callback})
	if err != nil {
		t.Fatal(err)
	}
	verifier := strings.Repeat("v", 50)
	sum := sha256.Sum256([]byte(verifier))
	b := open(t, srv, seed.CreatorEmail)
	b.c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, err := b.c.PostForm(srv.URL+"/oauth/authorize", url.Values{"client_id": {app.ClientID}, "redirect_uri": {callback}, "scopes": {"identity", "campaigns"}, "state": {"abc"},
		"decision": {"allow"}, "code_challenge": {base64.RawURLEncoding.EncodeToString(sum[:])}})
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	to, _ := url.Parse(res.Header.Get("Location"))
	if to.Query().Get("state") != "abc" || to.Query().Get("code") == "" {
		t.Fatalf("authorize redirects to %q", to)
	}
	exchange := func(verifier string) (int, map[string]any) {
		status, _, body := b.post("/oauth/token", "grant_type", "authorization_code", "client_id", app.ClientID, "client_secret", secret, "code", to.Query().Get("code"), "redirect_uri", callback, "code_verifier", verifier)
		out := map[string]any{}
		_ = json.Unmarshal([]byte(body), &out)
		return status, out
	}
	status, token := exchange(verifier)
	if status != 200 {
		t.Fatalf("token = %d %v", status, token)
	}
	if status, _ := exchange(verifier); status == 200 {
		t.Error("an authorization code works twice")
	}
	call := func(path, bearer string) (int, string) {
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+path, nil)
		req.Header.Set("Authorization", "Bearer "+bearer)
		status, _, body := browser{t, srv, &http.Client{}}.read(http.DefaultClient.Do(req))
		return status, body
	}
	bearer, _ := token["access_token"].(string)
	if status, body := call("/api/v1/identity", bearer); status != 200 || !strings.Contains(body, "Lam") {
		t.Errorf("identity = %d %s", status, body)
	}
	if status, body := call("/api/v1/campaigns", bearer); status != 200 || !strings.Contains(body, "Mộc Lam") {
		t.Errorf("campaigns = %d %s", status, body)
	}
	if status, _ := call("/api/v1/campaigns/1/members", bearer); status != 403 {
		t.Errorf("members without the scope = %d, want 403", status)
	}
	if status, _ := call("/api/v1/identity", "wrong"); status != 401 {
		t.Errorf("wrong token = %d, want 401", status)
	}
}

// A chat message reaches the event stream of the other people in the room.
func TestChatIsLive(t *testing.T) {
	t.Parallel()
	a, srv := newServer(t)
	room := find(t, a.Deps.Store.Chats, repository.Where("creator_id = ?", page1(t, a).ID))
	reader, writer := open(t, srv, seed.CreatorEmail), open(t, srv, seed.FanEmail)
	reader.c.Timeout = 0
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+"/events?chat="+id(room.ID), nil)
	res, err := reader.c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	events := make(chan string, 16)
	go func() {
		for s := bufio.NewScanner(res.Body); s.Scan(); {
			if name, ok := strings.CutPrefix(s.Text(), "event:"); ok {
				events <- strings.TrimSpace(name)
			}
		}
	}()
	wait := func(want string) {
		t.Helper()
		for limit := time.After(5 * time.Second); ; {
			select {
			case got := <-events:
				if got == want {
					return
				}
			case <-limit:
				t.Fatalf("no %q event", want)
			}
		}
	}
	wait("ready")
	if status, _, body := writer.post("/chats/"+id(room.ID), "body", "Xin chào từ bài kiểm tra"); status >= 400 {
		t.Fatalf("posting = %d %s", status, body)
	}
	wait("message")
	if _, _, body := reader.get("/chats/" + id(room.ID)); !strings.Contains(body, "Xin chào từ bài kiểm tra") {
		t.Error("the message is not on the page")
	}
}

// Text from people is never executed.
func TestUserTextIsEscaped(t *testing.T) {
	t.Parallel()
	a, srv := newServer(t)
	b := open(t, srv, seed.CreatorEmail)
	const attack = `<img src=x onerror=alert(1)><script>alert(2)</script>`
	if status, _, _ := b.post("/studio/posts", "kind", "text", "access", "public", "action", "publish", "title", attack, "body", "<p>ok</p>"+attack, "teaser", attack, "comments", "on"); status != 200 {
		t.Fatalf("publish = %d", status)
	}
	post := find(t, a.Deps.Store.Posts, repository.Where("title = ?", attack))
	b.post("/p/"+id(post.ID)+"/comments", "body", attack)
	for _, path := range []string{"/p/" + id(post.ID), "/moc-lam", "/studio/posts", "/rss/moc-lam", "/home"} {
		if _, _, body := b.get(path); strings.Contains(body, "<script>alert") || strings.Contains(body, "<img src=x") {
			t.Errorf("%s renders markup typed by a person", path)
		}
	}
}

// The buttons of the text editor speak the language of the page.
func TestEditorLanguages(t *testing.T) {
	t.Parallel()
	_, srv := newServer(t)
	b := open(t, srv, seed.CreatorEmail)
	for locale, word := range map[string]string{"vi": "Chữ đậm", "en": "Strikethrough"} {
		b.get("/locale/" + locale)
		for _, path := range []string{"/studio/posts/new?kind=text", "/studio/page"} {
			_, _, body := b.get(path)
			words := map[string]string{}
			m := regexp.MustCompile(`data-words="([^"]+)"`).FindStringSubmatch(body)
			if m == nil || json.Unmarshal([]byte(html.UnescapeString(m[1])), &words) != nil || words["bold"] != word && words["strike"] != word {
				t.Errorf("%s in %s: %v", path, locale, words)
			}
		}
	}
}

// A notice of the platform speaks the language of its reader.
func TestNoticeLanguages(t *testing.T) {
	t.Parallel()
	a, srv := newServer(t)
	store := a.Deps.Store
	if _, err := store.Announcements.Delete(t.Context(), repository.Where("id > 0")); err != nil {
		t.Fatal(err)
	}
	admin := open(t, srv, seed.AdminEmail)
	save := func(more ...string) int {
		return admin.try("/admin/announcements", append([]string{"title", "Bảo trì tối nay", "text", "Từ 23 giờ.", "audience", "all", "level", "info", "active", "1"}, more...)...)
	}
	for _, half := range [][]string{{"title_en", "Maintenance tonight"}, {"text_en", "From 11 pm."}} {
		if code := save(half...); code != http.StatusUnprocessableEntity {
			t.Errorf("half a translation (%s) is answered with %d", half[0], code)
		}
	}
	if n, err := store.Announcements.Count(t.Context()); err != nil || n != 0 {
		t.Fatalf("%d notices were saved: %v", n, err)
	}

	bar := func(locale string) string {
		admin.get("/locale/" + locale)
		_, _, body := admin.get("/home")
		_, body, _ = strings.Cut(body, "data-news=")
		body, _, _ = strings.Cut(body, "</div>")
		return body
	}
	save()
	for _, locale := range []string{"vi", "en"} {
		if got := bar(locale); !strings.Contains(got, "Bảo trì tối nay") || !strings.Contains(got, "Từ 23 giờ.") {
			t.Errorf("without a translation %s shows %q", locale, got)
		}
	}
	row := find(t, store.Announcements)
	save("id", id(row.ID), "title_en", "Maintenance tonight", "text_en", "From 11 pm.")
	if got := bar("vi"); !strings.Contains(got, "Bảo trì tối nay") || strings.Contains(got, "Maintenance") {
		t.Errorf("vi shows %q", got)
	}
	if got := bar("en"); !strings.Contains(got, "Maintenance tonight") || !strings.Contains(got, "From 11 pm.") || strings.Contains(got, "Bảo trì") {
		t.Errorf("en shows %q", got)
	}
	if _, _, body := admin.get("/admin/announcements"); !strings.Contains(body, `value="Bảo trì tối nay"`) || !strings.Contains(body, `value="Maintenance tonight"`) {
		t.Error("the form does not offer both languages")
	}
}
