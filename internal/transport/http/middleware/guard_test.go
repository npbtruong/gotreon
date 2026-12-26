package middleware

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/npbtruong/gotreon/internal/config"
	"github.com/npbtruong/gotreon/internal/service"
	"github.com/npbtruong/gotreon/internal/testkit"
	"github.com/npbtruong/gotreon/internal/transport/http/httpx"
)

// guarded runs Guard in front of a page of 100 KB; ask requests it from an address.
func guarded(t *testing.T, set func(*config.Config)) (ask func(path, ip string) int, served *atomic.Int32) {
	k := testkit.New(t, func(d *service.Deps) { d.Config.BaseURL = "https://demo.example"; set(&d.Config) })
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	testkit.Must(t, r.SetTrustedProxies([]string{"127.0.0.1"}))
	r.Use(Guard(&httpx.App{Deps: k.Deps, Services: k.Services}))
	served = &atomic.Int32{}
	r.NoRoute(func(g *gin.Context) { served.Add(1); g.String(http.StatusOK, strings.Repeat("x", 100<<10)) })
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)
	return func(path, ip string) int {
		t.Helper()
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+path, nil)
		req.Header.Set("X-Forwarded-For", ip)
		res, err := http.DefaultClient.Do(req)
		testkit.Must(t, err)
		_ = res.Body.Close()
		return res.StatusCode
	}, served
}

func TestGuardSlowsDownOneAddress(t *testing.T) {
	ask, served := guarded(t, func(c *config.Config) { c.ReadLimit = 5 })
	for range 5 {
		if got := ask("/", "203.0.113.7"); got != 200 {
			t.Fatalf("a normal reader got %d", got)
		}
	}
	for range 20 {
		if got := ask("/explore", "203.0.113.7"); got != http.StatusTooManyRequests {
			t.Fatalf("a flood got %d", got)
		}
	}
	if n := served.Load(); n != 5 {
		t.Errorf("%d requests of the flood reached the site", n-5)
	}
	if got := ask("/", "203.0.113.8"); got != 200 {
		t.Errorf("another reader got %d", got)
	}
	if got := ask("/static/app.css", "203.0.113.7"); got != 200 {
		t.Errorf("files count as pages: %d", got)
	}
	if got := ask("/healthz", "203.0.113.7"); got != 200 {
		t.Errorf("the host sees a dead server: %d", got)
	}
	for i := range 6 { // one IPv6 customer with many addresses
		want := 200
		if i == 5 {
			want = http.StatusTooManyRequests
		}
		if got := ask("/", "2001:db8:1:2::"+string(rune('1'+i))); got != want {
			t.Errorf("address %d of the same customer got %d, want %d", i, got, want)
		}
	}
}

func TestGuardLeavesAPrivateCopyAlone(t *testing.T) {
	ask, _ := guarded(t, func(c *config.Config) { c.BaseURL, c.ReadLimit = "http://localhost:8080", 1 })
	for range 5 {
		if got := ask("/", "127.0.0.1"); got != 200 {
			t.Fatalf("got %d", got)
		}
	}
}

func TestGuardStopsAtTheTrafficOfADay(t *testing.T) {
	ask, _ := guarded(t, func(c *config.Config) { c.DailyMB = 1 })
	count := func(path, ip string) (n int) {
		for ask(path, ip) == 200 {
			if n++; n > 30 {
				t.Fatal("the site never stops sending")
			}
		}
		return n
	}
	if n := count("/media/film", "203.0.113.1"); n != 3 { // a quarter of the day, 256 KB
		t.Errorf("one address got %d files", n)
	}
	files := 3
	for _, ip := range []string{"203.0.113.2", "203.0.113.3", "203.0.113.4", "203.0.113.5"} {
		files += count("/media/film", ip)
	}
	if files != 8 { // three quarters, 768 KB
		t.Errorf("%d files left the site", files)
	}
	if got := ask("/", "203.0.113.9"); got != 200 {
		t.Errorf("pages stop together with the files: %d", got)
	}
	m := &meter{limit: 100, since: time.Now().Add(-25 * time.Hour), total: 100, by: map[string]int64{"a": 100}}
	if m.over("a", true) {
		t.Error("the next day does not start over")
	}
}

func TestSlowSendersDoNotHoldThePlaces(t *testing.T) {
	k := testkit.New(t, func(d *service.Deps) { d.Config.MaxBusy = 8 })
	r := gin.New()
	testkit.Must(t, r.SetTrustedProxies([]string{"127.0.0.1"}))
	r.Use(Guard(&httpx.App{Deps: k.Deps, Services: k.Services}))
	r.NoRoute(func(g *gin.Context) {
		n, _ := io.Copy(io.Discard, g.Request.Body)
		g.String(http.StatusOK, "%d", n)
	})
	srv := httptest.NewServer(r)
	defer srv.Close()
	for i := range 40 { // five times the places of the site
		c, err := net.Dial("tcp", srv.Listener.Addr().String())
		testkit.Must(t, err)
		defer c.Close()
		_, err = fmt.Fprintf(c, "POST /login HTTP/1.1\r\nHost: x\r\nX-Forwarded-For: 192.0.2.%d\r\nContent-Length: 1000\r\n\r\na", i)
		testkit.Must(t, err)
	}
	time.Sleep(200 * time.Millisecond)
	start := time.Now()
	for _, size := range []int{0, 100, earlySize, 3 << 20} { // a form arrives whole, whatever its size
		res, err := http.Post(srv.URL+"/login", "application/json", strings.NewReader(strings.Repeat("x", size)))
		testkit.Must(t, err)
		got, _ := io.ReadAll(res.Body)
		_ = res.Body.Close()
		if res.StatusCode != 200 || string(got) != fmt.Sprint(size) {
			t.Errorf("a form of %d bytes: %d, %s arrived", size, res.StatusCode, got)
		}
	}
	res, err := http.Get(srv.URL)
	testkit.Must(t, err)
	_ = res.Body.Close()
	if took := time.Since(start); res.StatusCode != 200 || took > 3*time.Second {
		t.Errorf("a reader got %d; everything took %s", res.StatusCode, took)
	}
}

func TestLaneHasPlacesForEverybody(t *testing.T) {
	l := newLane("test", 3, 2, 20*time.Millisecond, 0, 0)
	in := func(who string) func() { return l.enter(t.Context(), who) }
	a, b := in("greedy"), in("greedy")
	if a == nil || b == nil || in("greedy") != nil {
		t.Fatal("one address does not get exactly its two places")
	}
	c := in("other")
	if c == nil {
		t.Fatal("one address took the places of the others")
	}
	if in("late") != nil {
		t.Error("the lane takes more than it has")
	}
	time.AfterFunc(5*time.Millisecond, a)
	d := in("late")
	if d == nil {
		t.Error("nobody gets a place that became free")
	}
	b()
	c()
	d()
	if len(l.by) != 0 || len(l.all) != 0 {
		t.Errorf("%d addresses and %d places are never given back", len(l.by), len(l.all))
	}
}
