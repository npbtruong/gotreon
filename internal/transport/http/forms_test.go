package transport_test

import (
	"bytes"
	"cmp"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/html"

	"github.com/npbtruong/gotreon/internal/seed"
	"github.com/npbtruong/gotreon/internal/testkit"
)

type form struct {
	page, action string
	multipart    bool
	values       url.Values
	files        []string
}

var destructive = regexp.MustCompile(`delete|remove|revoke|logout|deactivate|/block|/ban|suspend|sign-out|unpublish|/status|password|2fa|cancel|archive|/leave|maintenance|/settings$|/flags|impersonat`)

// final forms end the session or make it read-only.
var final = regexp.MustCompile(`impersonat|/deactivate|/privacy/delete|sign-out|/users/\d+/suspend|/settings/password|/settings/email|sessions/`)

// known holds valid answers for fields whose value a page cannot suggest.
var known = map[string]string{
	"card": "4242424242424242", "cvc": "123", "exp_month": "12", "exp_year": "2032", "price": "50000", "amount": "50000", "bank": "Ngân hàng Mẫu", "account": "00001234567",
	"full_name": "Người Thử", "line1": "1 đường Mẫu", "city": "Huế", "country": "VN", "stream_url": "https://www.youtube.com/watch?v=aqz-KE-bpKQ", "replay_url": "https://www.youtube.com/watch?v=aqz-KE-bpKQ", "intro_video": "https://vimeo.com/1084537",
	"embed": "https://www.youtube.com/watch?v=aqz-KE-bpKQ", "options": "Lựa chọn", "current_password": seed.Password, "redirect_uris": "https://app.example.invalid/callback", "slug": "song-dem", "icon": "star", "title_en": "Test",
}

// Every form on every page is sent once with the values it offers. A form may be
// refused by a rule, but its address must exist and the server must not fail.
func TestEveryFormIsHandled(t *testing.T) {
	t.Parallel()
	for _, who := range visitors {
		t.Run(who.name, func(t *testing.T) {
			t.Parallel()
			_, srv := newServer(t, withProviders(testkit.NewProviders(t)))
			c := client(t, srv, who.email)
			c.CheckRedirect = nil
			found := map[string]form{}
			for _, p := range crawl(t, srv, c, who.start) {
				for _, f := range formsOf(t, p) {
					if key := patternOf(f.action) + " " + fieldNames(f.values); found[key].action == "" {
						found[key] = f
					}
				}
			}
			forms := []form{}
			for _, f := range found {
				if !strings.HasSuffix(f.action, "/logout") {
					forms = append(forms, f)
				}
			}
			// Destructive forms go last so that they do not pull the ground from
			// under the others.
			slices.SortFunc(forms, func(a, b form) int {
				return cmp.Or(cmp.Compare(rank(a), rank(b)), cmp.Compare(a.action, b.action), cmp.Compare(fieldNames(a.values), fieldNames(b.values)))
			})
			c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
			refused := 0
			for _, f := range forms {
				status, body := submit(t, srv, c, f)
				switch {
				case status >= 500 || status == http.StatusMethodNotAllowed || status == http.StatusNotFound && rank(f) == 0:
					t.Errorf("POST %s (on %s) = %d with %s", f.action, f.page, status, f.values.Encode())
				case status >= 400:
					refused++
					t.Logf("refused %d %s (on %s): %s", status, f.action, f.page, body)
				}
			}
			t.Logf("%d forms, %d refused by a rule", len(forms), refused)
		})
	}
}

func rank(f form) int {
	if final.MatchString(f.action) {
		return 2
	}
	if destructive.MatchString(f.action) {
		return 1
	}
	return 0
}

func fieldNames(v url.Values) string {
	names := []string{}
	for k := range v {
		names = append(names, k)
	}
	slices.Sort(names)
	return strings.Join(names, ",")
}

func submit(t *testing.T, srv *httptest.Server, c *http.Client, f form) (int, string) {
	t.Helper()
	var body io.Reader = strings.NewReader(f.values.Encode())
	kind := "application/x-www-form-urlencoded"
	if f.multipart {
		buf := &bytes.Buffer{}
		w := multipart.NewWriter(buf)
		for k, list := range f.values {
			for _, v := range list {
				_ = w.WriteField(k, v)
			}
		}
		for _, name := range f.files {
			part, _ := w.CreateFormFile(name, "test.png")
			_ = png.Encode(part, image.NewRGBA(image.Rect(0, 0, 600, 400)))
		}
		w.Close()
		body, kind = buf, w.FormDataContentType()
	}
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL+f.action, body)
	req.Header.Set("Content-Type", kind)
	req.Header.Set("HX-Request", "true")
	res, err := c.Do(req)
	if err != nil {
		t.Errorf("POST %s: %v", f.action, err)
		return 0, ""
	}
	defer res.Body.Close()
	return res.StatusCode, res.Header.Get("HX-Trigger")
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func has(n *html.Node, key string) bool {
	return slices.ContainsFunc(n.Attr, func(a html.Attribute) bool { return a.Key == key })
}

func walk(n *html.Node, visit func(*html.Node)) {
	visit(n)
	for c := range n.ChildNodes() {
		walk(c, visit)
	}
}

func formsOf(t *testing.T, p page) []form {
	t.Helper()
	doc, err := html.Parse(strings.NewReader(p.body))
	if err != nil {
		t.Fatal(err)
	}
	out := []form{}
	walk(doc, func(n *html.Node) {
		if n.Type != html.ElementNode {
			return
		}
		action := attr(n, "hx-post")
		if n.Data == "form" && strings.EqualFold(attr(n, "method"), "post") && action == "" {
			action = cmp.Or(attr(n, "action"), p.url)
		}
		if !strings.HasPrefix(action, "/") {
			return
		}
		f := form{page: p.url, action: action, multipart: attr(n, "enctype") == "multipart/form-data" || attr(n, "hx-encoding") == "multipart/form-data", values: url.Values{}}
		var extra map[string]string
		if json.Unmarshal([]byte(attr(n, "hx-vals")), &extra) == nil {
			for k, v := range extra {
				f.values.Set(k, v)
			}
		}
		submits := []*html.Node{}
		walk(n, func(e *html.Node) {
			switch {
			case e.Type != html.ElementNode || attr(e, "name") == "" && attr(e, "formaction") == "" || has(e, "disabled"):
			case e.Data == "button" || attr(e, "type") == "submit":
				submits = append(submits, e)
			default:
				fill(&f, e)
			}
		})
		if len(submits) == 0 {
			out = append(out, f)
		}
		for _, b := range submits { // each button is its own request
			g := f
			g.action = cmp.Or(attr(b, "formaction"), f.action)
			g.values = url.Values{}
			for k, v := range f.values {
				g.values[k] = v
			}
			if name := attr(b, "name"); name != "" {
				g.values[name] = []string{attr(b, "value")}
			}
			out = append(out, g)
		}
	})
	return out
}

func fill(f *form, e *html.Node) {
	name, value := attr(e, "name"), attr(e, "value")
	if name == "" {
		return
	}
	if v := known[name]; v != "" && (value == "" && e.Data == "input" || strings.HasPrefix(name, "exp_")) && attr(e, "type") != "hidden" && attr(e, "type") != "radio" && attr(e, "type") != "checkbox" {
		f.values.Add(name, v)
		return
	}
	switch e.Data {
	case "textarea":
		if e.FirstChild != nil {
			value = e.FirstChild.Data
		}
		f.values.Add(name, cmp.Or(value, "Nội dung thử nghiệm"))
	case "select":
		first, chosen := "", ""
		walk(e, func(o *html.Node) {
			if o.Type == html.ElementNode && o.Data == "option" {
				if v := attr(o, "value"); has(o, "selected") {
					chosen = v
				} else if first == "" {
					first = v
				}
			}
		})
		f.values.Add(name, cmp.Or(chosen, first))
	case "input":
		switch attr(e, "type") {
		case "file":
			f.files = append(f.files, name)
		case "checkbox":
			if has(e, "checked") || has(e, "required") || len(f.values[name]) == 0 && value != "" && value != "1" && value != "on" {
				f.values.Add(name, cmp.Or(value, "on"))
			}
		case "radio":
			if has(e, "checked") || len(f.values[name]) == 0 {
				f.values.Set(name, value)
			}
		case "number":
			f.values.Add(name, cmp.Or(value, attr(e, "min"), "1"))
		case "email":
			f.values.Add(name, cmp.Or(value, "someone@example.com"))
		case "url":
			f.values.Add(name, cmp.Or(value, "https://example.invalid/feed"))
		case "date":
			f.values.Add(name, cmp.Or(value, time.Now().AddDate(0, 0, 2).Format("2006-01-02")))
		case "datetime-local":
			f.values.Add(name, cmp.Or(value, time.Now().AddDate(0, 0, 2).Format("2006-01-02T15:04")))
		case "hidden", "search":
			f.values.Add(name, value)
		case "password":
			f.values.Add(name, "a-long-test-password")
		default:
			if value == "" && has(e, "required") {
				value = "Thử nghiệm"
			}
			f.values.Add(name, value)
		}
	}
}
