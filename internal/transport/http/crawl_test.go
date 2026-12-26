package transport_test

import (
	"html"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/npbtruong/gotreon/internal/seed"
	"github.com/npbtruong/gotreon/internal/testkit"
)

var (
	linkPattern = regexp.MustCompile(`(?:href|hx-get|data-modal|action-get)="([^"]+)"`)
	numbers     = regexp.MustCompile(`\d+`)
	uuids       = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f-]{27}`)
	broken      = []string{"<no value>", "&lt;no value&gt;", "&lt;nil&gt;", "ZgotmplZ", "%!d(", "%!s("}
)

func client(t *testing.T, srv *httptest.Server, email string) *http.Client {
	t.Helper()
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar, Timeout: 20 * time.Second}
	if email == "" {
		return c
	}
	res, err := c.PostForm(srv.URL+"/login", url.Values{"email": {email}, "password": {seed.Password}})
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if strings.HasSuffix(res.Request.URL.Path, "/login") {
		t.Fatalf("login as %s failed", email)
	}
	return c
}

// Every link a person can reach must lead to a page that renders without errors.
func TestEveryLinkWorks(t *testing.T) {
	t.Parallel()
	_, srv := newServer(t, withProviders(testkit.NewProviders(t)))
	for _, who := range visitors {
		t.Run(who.name, func(t *testing.T) {
			t.Parallel()
			crawl(t, srv, client(t, srv, who.email), who.start)
		})
	}
}

// visitors are the four kinds of people the site serves, with their entry pages.
var visitors = []struct {
	name, email string
	start       []string
}{
	{"guest", "", []string{"/", "/explore", "/login", "/register", "/forgot-password", "/pricing", "/help", "/news", "/developers", "/support", "/search?q=rung", "/niches", "/quips", "/widget/moc-lam", "/rss/moc-lam", "/sitemap.xml"}},
	{"fan", seed.FanEmail, []string{"/", "/library", "/messages", "/chats", "/notifications", "/settings", "/settings/2fa", "/create", "/support", "/shop/buy/product/2", "/search?q=gom"}},
	{"creator", seed.CreatorEmail, []string{"/studio", "/studio/posts/new?kind=image", "/studio/posts/new?kind=video", "/studio/posts/new?kind=audio", "/studio/posts/new?kind=poll", "/studio/posts/new?kind=livestream", "/studio/posts/new?kind=link", "/studio/media/pick?name=main&kind=image", "/studio/insights?months=24"}},
	{"admin", seed.AdminEmail, []string{"/admin", "/admin/users?q=lam", "/admin/creators/1", "/admin/content?kind=comment", "/admin/content?kind=product", "/admin/tickets?status=all", "/admin/featured?q=a"}},
}

// page is one HTML document found by the crawler.
type page struct {
	url  string
	body string
}

// crawl follows links breadth first, at most three examples per address pattern.
func crawl(t *testing.T, srv *httptest.Server, c *http.Client, queue []string) []page {
	t.Helper()
	pages, seen, samples, from := []page{}, map[string]bool{}, map[string]int{}, map[string]string{}
	for len(queue) > 0 {
		target := queue[0]
		queue = queue[1:]
		pattern := patternOf(target)
		if seen[target] || samples[pattern] >= 3 {
			continue
		}
		seen[target] = true
		samples[pattern]++
		res, err := c.Get(srv.URL + target)
		if err != nil {
			t.Errorf("%s: %v", target, err)
			continue
		}
		raw, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode >= 400 {
			t.Errorf("GET %s = %d (linked from %s)", target, res.StatusCode, from[target])
			continue
		}
		if !strings.Contains(res.Header.Get("Content-Type"), "text/html") {
			continue
		}
		body := string(raw)
		pages = append(pages, page{res.Request.URL.Path, body})
		for _, b := range broken {
			if i := strings.Index(body, b); i >= 0 {
				t.Errorf("GET %s contains %q near %q", target, b, body[max(0, i-80):min(len(body), i+40)])
			}
		}
		for _, m := range linkPattern.FindAllStringSubmatch(body, -1) {
			link := html.UnescapeString(m[1])
			if strings.HasPrefix(link, "?") {
				link = res.Request.URL.Path + link
			}
			link, _, _ = strings.Cut(link, "#")
			if !strings.HasPrefix(link, "/") || strings.HasPrefix(link, "//") || strings.HasPrefix(link, "/events") || strings.HasPrefix(link, "/locale") || strings.HasPrefix(link, "/auth/") {
				continue
			}
			if !seen[link] {
				queue = append(queue, link)
				if from[link] == "" {
					from[link] = target
				}
			}
		}
	}
	t.Logf("%d pages, %d patterns", len(seen), len(samples))
	return pages
}

func patternOf(target string) string {
	pattern := numbers.ReplaceAllString(uuids.ReplaceAllString(target, ":uuid"), ":n")
	if i := strings.Index(pattern, "next="); i > 0 {
		pattern = pattern[:i]
	}
	return pattern
}
