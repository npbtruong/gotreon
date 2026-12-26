package view

import (
	"encoding/json"
	"fmt"
	"html/template"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/service"
)

func (r *Renderer) funcs(f *formatter) template.FuncMap {
	locale, t := f.locale, f.t
	return template.FuncMap{
		// text
		"t":       t,
		"tf":      func(s string, kv ...any) string { return r.i18n.Format(locale, s, params(kv)) },
		"label":   func(group string, key any) string { return t(Label(group, fmt.Sprint(key))) },
		"options": func(group string) []Option { return translated(Options(group), t) },
		"tone":    func(status any) string { return tones[fmt.Sprint(status)] },
		"notice": func(n domain.Notification) string {
			return r.i18n.Format(locale, domain.NotificationKindOf(n.Kind).Text, n.Params)
		},
		"truncate": func(n int, s string) string { return domain.Truncate(s, n) },
		"plain":    service.PlainText,
		"safe":     func(s string) template.HTML { return template.HTML(service.CleanHTML(s)) }, //nolint:gosec // sanitised here
		"para":     paragraphs,
		"initials": domain.Initials,
		"locale":   func() string { return locale },

		// numbers and dates
		"money":      domain.FormatMoney,
		"moneyInput": domain.MoneyInput,
		"decimals":   domain.Decimals,
		"usd":        func(n int64) string { return domain.FormatMoney(n, "USD") },
		"num":        f.number,
		"short":      f.short,
		"pctInput":   func(n int) string { return strconv.FormatFloat(float64(n)/100, 'f', -1, 64) },
		"rawquery":   func(q string) template.URL { return template.URL(q) }, //nolint:gosec // only used after "?" with encoded filters
		"bps":        func(n int) string { return strconv.FormatFloat(float64(n)/100, 'f', -1, 64) + "%" },
		"bytes":      f.bytes,
		"clock":      clock,
		"date":       f.date,
		"datetime":   f.datetime,
		"month":      f.month,
		"ago":        f.ago,
		"iso":        iso,
		"local":      func(v any) string { return f.format(v, "2006-01-02T15:04") }, // value of a datetime-local input
		"zone":       func() string { return domain.ZoneLabel(f.zone) },
		"zonelabel":  domain.ZoneLabel,
		"abroad": func() bool { // the reader's clock is not that of the platform
			now := domain.Now()
			return now.In(f.zone).Format(time.DateTime) != now.In(domain.HomeZone).Format(time.DateTime)
		},
		"zones": domain.ZoneChoices,
		"now":   domain.Now,
		"years": func() (out []int) { // expiry years of a card
			for y := domain.Now().Year(); len(out) < 12; y++ {
				out = append(out, y)
			}
			return
		},
		"future": func(v any) bool { x, ok := asTime(v); return ok && x.After(domain.Now()) },

		// markup
		"icon":     r.icon,
		"kindicon": func(kind string) (template.HTML, error) { return r.icon(kindIcons[kind]) },
		"asset":    func(p string) string { return "/static/" + p + "?v=" + r.assets },
		"media":    func(m *domain.Media) string { return r.media.URL(m) },
		"save":     func(m *domain.Media) string { return withQuery(r.media.URL(m), "download=1") },
		"mediaptr": func(m domain.Media) *domain.Media { return &m }, // for list items that are plain values
		"poster":   func(m *domain.Media) string { return withSuffix(r.media.URL(m), "poster") },
		"vtt":      func(m *domain.Media) string { return withSuffix(r.media.URL(m), "captions") },
		"embed":    service.EmbedURL,
		"frame":    func(s string) template.URL { return template.URL(service.EmbedURL(s)) }, //nolint:gosec // host allow-list
		"css":      func(s string) template.CSS { return template.CSS(cssColor(s)) },         //nolint:gosec // hex only
		"bars":     f.bars,
		"line":     f.line,
		"split":    f.split,

		// data
		"dict": dict, "list": func(v ...any) []any { return v },
		"add": func(a, b int) int { return a + b }, "sub": func(a, b int64) int64 { return a - b }, "mul": func(a, b int64) int64 { return a * b },
		"plus": func(a, b int64) int64 { return a + b }, "neg": func(a int64) int64 { return -a }, "minus": func(a int) int { return -a }, "i64": func(n int) int64 { return int64(n) },
		"pct": func(a, b int64) int64 { return a * 100 / max(1, b) },
		"seq": func(from, to int) (out []int) {
			for ; from <= to; from++ {
				out = append(out, from)
			}
			return
		},
		"join": func(sep string, v []string) string { return strings.Join(v, sep) },
		"has":  has, "hasPrefix": strings.HasPrefix, "str": func(v any) string { return fmt.Sprint(v) },
		"val":   deref,
		"json":  func(v any) (string, error) { b, err := json.Marshal(v); return string(b), err },
		"query": query,
		"idurl": func(prefix string, id any) string { return prefix + fmt.Sprint(id) },
		"tierIn": func(tiers []domain.Tier, id int64) bool {
			return slices.ContainsFunc(tiers, func(t domain.Tier) bool { return t.ID == id })
		},
		"benefitIn": func(b []domain.Benefit, id int64) bool {
			return slices.ContainsFunc(b, func(x domain.Benefit) bool { return x.ID == id })
		},
	}
}

func params(kv []any) map[string]string {
	m := map[string]string{}
	for i := 0; i+1 < len(kv); i += 2 {
		m[fmt.Sprint(kv[i])] = fmt.Sprint(kv[i+1])
	}
	return m
}

// dict builds the argument of a partial. Domain structs are stored as pointers so
// that their pointer methods stay callable inside the partial.
func dict(kv ...reflect.Value) (map[string]any, error) {
	if len(kv)%2 != 0 {
		return nil, fmt.Errorf("dict needs key/value pairs")
	}
	m := make(map[string]any, len(kv)/2)
	for i := 0; i < len(kv); i += 2 {
		k := unwrap(kv[i])
		if k.Kind() != reflect.String {
			return nil, fmt.Errorf("dict key %v is not a string", k)
		}
		switch v := unwrap(kv[i+1]); {
		case !v.IsValid():
			m[k.String()] = nil
		case v.Kind() == reflect.Struct && v.CanAddr() && strings.Contains(v.Type().PkgPath(), "/internal/domain"):
			m[k.String()] = v.Addr().Interface()
		default:
			m[k.String()] = v.Interface()
		}
	}
	return m, nil
}

// has reports whether a slice contains a value.
func unwrap(v reflect.Value) reflect.Value {
	for v.IsValid() && v.Kind() == reflect.Interface {
		v = v.Elem()
	}
	return v
}

func has(items any, v any) bool {
	rv := reflect.ValueOf(items)
	if rv.Kind() != reflect.Slice {
		return false
	}
	want := fmt.Sprint(v)
	for i := range rv.Len() {
		if fmt.Sprint(rv.Index(i).Interface()) == want {
			return true
		}
	}
	return false
}

// deref unwraps optional ids and strings ("" / 0 when nil).
func deref(v any) any {
	rv := reflect.ValueOf(v)
	if rv.Kind() != reflect.Pointer {
		return v
	}
	if rv.IsNil() {
		return reflect.Zero(rv.Type().Elem()).Interface()
	}
	return rv.Elem().Interface()
}

// query returns the current query string with some keys replaced.
func query(q url.Values, kv ...any) template.URL {
	out := url.Values{}
	for k, v := range q {
		out[k] = v
	}
	for i := 0; i+1 < len(kv); i += 2 {
		k, v := fmt.Sprint(kv[i]), fmt.Sprint(kv[i+1])
		if v == "" {
			out.Del(k)
		} else {
			out.Set(k, v)
		}
	}
	return template.URL("?" + out.Encode()) //nolint:gosec // encoded above
}

func withSuffix(u, part string) string {
	path, q, _ := strings.Cut(u, "?")
	if u = path + "/" + part; q != "" {
		u += "?" + q
	}
	return u
}

var kindIcons = map[string]string{
	domain.PostText: "file-text", domain.PostImage: "images", domain.PostVideo: "video", domain.PostAudio: "headphones", domain.PostLink: "link",
	domain.PostPoll: "vote", domain.PostLivestream: "radio", domain.PostQuip: "zap", "download": "download", "collection": "layers",
}

func cssColor(s string) string {
	if len(s) != 7 || s[0] != '#' {
		return "#176B55"
	}
	for _, c := range s[1:] {
		if !strings.ContainsRune("0123456789abcdefABCDEF", c) {
			return "#176B55"
		}
	}
	return s
}

func (r *Renderer) icon(name string, class ...string) (template.HTML, error) {
	if !r.sprite[name] {
		return "", fmt.Errorf("unknown icon %q", name)
	}
	return template.HTML(fmt.Sprintf(`<svg class="icon %s" aria-hidden="true"><use href="/static/img/icons.svg?v=%s#%s"/></svg>`, template.HTMLEscapeString(strings.Join(class, " ")), r.assets, name)), nil //nolint:gosec // escaped
}

// paragraphs renders user text: escaped, with line breaks and safe links.
func paragraphs(s string) template.HTML {
	var b strings.Builder
	for i, line := range strings.Split(strings.TrimSpace(s), "\n") {
		if i > 0 {
			b.WriteString("<br>")
		}
		for j, w := range strings.Split(line, " ") {
			if j > 0 {
				b.WriteByte(' ')
			}
			e := template.HTMLEscapeString(w)
			if strings.HasPrefix(w, "https://") || strings.HasPrefix(w, "http://") {
				e = `<a href="` + e + `" rel="nofollow noopener ugc" target="_blank">` + e + `</a>`
			}
			b.WriteString(e)
		}
	}
	return template.HTML(b.String()) //nolint:gosec // every word is escaped
}

// --- Formatting --------------------------------------------------------------------------

// formatter writes numbers and times for one reader. The templates keep a pointer to
// it, so that a set can serve readers in different zones, one after the other.
type formatter struct {
	locale string
	t      func(string) string
	zone   *time.Location
}

func asTime(v any) (time.Time, bool) {
	switch x := v.(type) {
	case time.Time:
		return x, !x.IsZero()
	case *time.Time:
		if x != nil {
			return *x, !x.IsZero()
		}
	}
	return time.Time{}, false
}

// iso is the same for every reader; scripts use it.
func iso(v any) string {
	x, ok := asTime(v)
	if !ok {
		return ""
	}
	return x.UTC().Format(time.RFC3339)
}

func (f *formatter) format(v any, layout string) string {
	x, ok := asTime(v)
	if !ok {
		return ""
	}
	return x.In(f.zone).Format(layout)
}

func (f *formatter) date(v any) string {
	if f.locale == "en" {
		return f.format(v, "Jan 2, 2006")
	}
	return f.format(v, "02/01/2006")
}
func (f *formatter) datetime(v any) string {
	if f.locale == "en" {
		return f.format(v, "Jan 2, 2006 15:04")
	}
	return f.format(v, "15:04 02/01/2006")
}

// month renders "2026-12" for charts and statements.
func (f *formatter) month(s string) string {
	x, err := time.Parse("2006-01", s)
	if err != nil {
		if x, err = time.Parse(time.DateOnly, s); err != nil {
			return s
		}
		return x.Format("02/01")
	}
	if f.locale == "en" {
		return x.Format("Jan 2006")
	}
	return "Th " + x.Format("1/2006")
}

func (f *formatter) ago(v any) string {
	x, ok := asTime(v)
	if !ok {
		return ""
	}
	d := time.Since(x)
	future := d < 0
	d = d.Abs()
	var s string
	switch {
	case d < time.Minute:
		return f.t("vừa xong")
	case d < time.Hour:
		s = strconv.Itoa(int(d.Minutes())) + " " + f.t("phút")
	case d < 24*time.Hour:
		s = strconv.Itoa(int(d.Hours())) + " " + f.t("giờ")
	case d < 48*time.Hour:
		s = f.t("1 ngày")
	case d < 7*24*time.Hour:
		s = strconv.Itoa(int(d.Hours()/24)) + " " + f.t("ngày")
	default:
		return f.date(v)
	}
	if future {
		return strings.ReplaceAll(f.t("sau {x}"), "{x}", s)
	}
	return strings.ReplaceAll(f.t("{x} trước"), "{x}", s)
}

func toInt64(v any) int64 {
	rv := reflect.ValueOf(v)
	switch {
	case rv.CanInt():
		return rv.Int()
	case rv.CanFloat():
		return int64(rv.Float())
	}
	return 0
}

func (f *formatter) number(v any) string {
	s := domain.FormatMoney(toInt64(v), "KRW")
	s = strings.ReplaceAll(s, "₩", "")
	if f.locale != "en" {
		s = strings.ReplaceAll(s, ",", ".")
	}
	return s
}

func (f *formatter) short(v any) string {
	n := toInt64(v)
	switch {
	case n >= 1_000_000:
		return strconv.FormatFloat(float64(n/100_000)/10, 'f', -1, 64) + "M"
	case n >= 10_000:
		return strconv.FormatFloat(float64(n/100)/10, 'f', -1, 64) + "K"
	}
	return f.number(n)
}

func (f *formatter) bytes(n int64) string {
	switch {
	case n >= 1<<30:
		return strconv.FormatFloat(float64(n)/(1<<30), 'f', 1, 64) + " GB"
	case n >= 1<<20:
		return strconv.FormatFloat(float64(n)/(1<<20), 'f', 1, 64) + " MB"
	}
	return strconv.FormatInt(max(1, n>>10), 10) + " KB"
}

// clock renders seconds as 1:02:03.
func clock(sec int) string {
	if sec >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", sec/3600, sec/60%60, sec%60)
	}
	return fmt.Sprintf("%d:%02d", sec/60, sec%60)
}

func withQuery(u, q string) string {
	if strings.Contains(u, "?") {
		return u + "&" + q
	}
	return u + "?" + q
}
