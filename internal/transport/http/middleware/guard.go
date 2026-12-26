package middleware

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/npbtruong/gotreon/internal/service"
	"github.com/npbtruong/gotreon/internal/transport/http/httpx"
)

// lane is one kind of request with its own places, so that a crowd in one lane
// leaves the others open.
type lane struct {
	name string
	all  chan struct{} // places of everybody
	each int           // places of one address
	wait time.Duration // how long a request may stand in line
	time time.Duration // to send the answer; 0 = no end
	rate int64         // requests per minute and address; 0 = no limit

	mu sync.Mutex
	by map[string]*line
}

// line holds the places of one address while it has requests here.
type line struct {
	places chan struct{}
	people int
}

func newLane(name string, all, each int, wait, answer time.Duration, rate int64) *lane {
	return &lane{name: name, all: make(chan struct{}, all), each: min(each, all), wait: wait, time: answer, rate: rate, by: map[string]*line{}}
}

func take(ctx context.Context, places chan struct{}) bool {
	select {
	case places <- struct{}{}:
		return true
	default:
	}
	select {
	case places <- struct{}{}:
		return true
	case <-ctx.Done():
		return false
	}
}

// enter waits for a place. The returned function gives it back; nil means that the
// lane stayed full.
func (l *lane) enter(ctx context.Context, who string) func() {
	l.mu.Lock()
	q := l.by[who]
	if q == nil {
		q = &line{places: make(chan struct{}, l.each)}
		l.by[who] = q
	}
	if q.people >= 10*l.each { // one address may not fill the memory with waiting requests
		l.mu.Unlock()
		return nil
	}
	q.people++
	l.mu.Unlock()
	drop := func() {
		l.mu.Lock()
		if q.people--; q.people == 0 {
			delete(l.by, who)
		}
		l.mu.Unlock()
	}
	ctx, cancel := context.WithTimeout(ctx, l.wait)
	defer cancel()
	if !take(ctx, q.places) {
		drop()
		return nil
	}
	if !take(ctx, l.all) {
		<-q.places
		drop()
		return nil
	}
	return func() {
		<-l.all
		<-q.places
		drop()
	}
}

// meter counts the bytes sent in a day. Hosts bill or suspend a site by its traffic,
// so a visitor who downloads without end must not use up the month.
type meter struct {
	limit int64 // 0 = no limit
	mu    sync.Mutex
	since time.Time
	total int64
	by    map[string]int64
}

// over reports whether an address has to stop. Files stop at three quarters of the
// day, which keeps the pages open longer.
func (m *meter) over(who string, file bool) bool {
	if m.limit <= 0 {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if now := time.Now(); now.Sub(m.since) >= 24*time.Hour {
		m.since, m.total, m.by = now, 0, map[string]int64{}
	}
	return m.total >= m.limit || file && m.total >= m.limit/4*3 || m.by[who] >= m.limit/4
}

func (m *meter) add(who string, n int) {
	if m.limit <= 0 || n <= 0 {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.total += int64(n)
	if m.by != nil {
		m.by[who] += int64(n)
	}
}

const (
	earlySize = 256 << 10 // more than nearly every form
	earlyTime = 15 * time.Second
)

// receive reads the start of a form before the form takes a place to be worked on.
// Somebody who sends one byte a second would otherwise hold that place meanwhile.
func receive(g *gin.Context) bool {
	ctl := http.NewResponseController(g.Writer)
	_ = ctl.SetReadDeadline(time.Now().Add(earlyTime))
	var b bytes.Buffer
	if _, err := io.CopyN(&b, g.Request.Body, earlySize); err != nil && !errors.Is(err, io.EOF) {
		return false
	}
	_ = ctl.SetReadDeadline(time.Time{})
	g.Request.Body = struct {
		io.Reader
		io.Closer
	}{io.MultiReader(&b, g.Request.Body), g.Request.Body}
	return true
}

// Guard keeps a small server answering: it limits how often one address asks, how
// many requests are worked on at once and how much is sent in a day. It runs before
// everything that costs time, so a refusal costs almost nothing.
func Guard(a *httpx.App) gin.HandlerFunc {
	busy := max(8, a.Config.MaxBusy)
	reads := a.Config.ReadLimit
	if !a.Config.IsPublic() { // on this computer everybody has the same address
		reads = 0
	}
	each := max(4, busy/4)
	pages := newLane("pages", busy, each, 5*time.Second, time.Minute, reads)
	// Forms have places of their own: checking a password is slow, and people who only
	// read should not wait for it.
	forms := newLane("forms", busy, each, 10*time.Second, 0, 0)
	arriving := newLane("arriving", 8*busy, each, time.Second, 0, 0)
	// A page shows many pictures at once, so files get more of everything.
	files := newLane("files", 2*busy, busy, 15*time.Second, 10*time.Minute, 5*reads)
	uploads := newLane("uploads", max(2, busy/8), 2, 20*time.Second, 0, 0)
	streams := newLane("streams", 4*busy, 12, 0, 0, reads)
	sent := &meter{limit: a.Config.DailyMB << 20}
	var warned sync.Map

	refuse := func(g *gin.Context, l *lane, why string, status int, text string) {
		g.Abort()
		if last, ok := warned.Load(why); !ok || time.Since(last.(time.Time)) > time.Minute { // a flood must not fill the log too
			warned.Store(why, time.Now())
			a.Log.Warn("guard refuses requests", "why", why, "lane", l.name)
		}
		if l == streams {
			g.Status(http.StatusNoContent) // tells the browser to stop reconnecting
			return
		}
		g.Header("Retry-After", "60")
		g.Header("Cache-Control", "no-store")
		g.Header("X-Content-Type-Options", "nosniff")
		g.String(status, text)
	}
	return func(g *gin.Context) {
		p, read := g.Request.URL.Path, g.Request.Method == http.MethodGet || g.Request.Method == http.MethodHead
		l := pages
		switch {
		case p == "/healthz": // a busy server is still a healthy one
			return
		case p == "/events":
			l = streams
		case strings.HasPrefix(p, "/static/"), strings.HasPrefix(p, "/media/"), strings.HasPrefix(p, "/rss/"):
			l = files
		case strings.HasPrefix(g.ContentType(), "multipart/"):
			l = uploads
		case !read:
			l = forms
		}
		who := service.Client{IP: g.ClientIP()}.Network()
		if sent.over(who, l == files) {
			refuse(g, l, "traffic", http.StatusServiceUnavailable, "Trang đã dùng hết lưu lượng của hôm nay. / This site has used up its traffic for today.")
			return
		}
		if read && l.rate > 0 && a.Auth.Limit(g.Request.Context(), "read:"+l.name+":"+who, l.rate, time.Minute) != nil {
			refuse(g, l, "rate", http.StatusTooManyRequests, "Bạn mở trang quá nhanh, vui lòng thử lại sau một phút. / Too many requests, please try again in a minute.")
			return
		}
		const crowded = "Trang đang quá đông, vui lòng thử lại sau ít phút. / The site is busy, please try again in a few minutes."
		if l == forms {
			leave := arriving.enter(g.Request.Context(), who)
			if leave == nil {
				refuse(g, arriving, "busy", http.StatusServiceUnavailable, crowded)
				return
			}
			ok := receive(g)
			leave()
			if !ok {
				g.Header("Connection", "close")
				refuse(g, arriving, "slow", http.StatusRequestTimeout, "Biểu mẫu gửi quá chậm. / The form took too long to arrive.")
				return
			}
		}
		leave := l.enter(g.Request.Context(), who)
		if leave == nil {
			refuse(g, l, "busy", http.StatusServiceUnavailable, crowded)
			return
		}
		defer leave()
		if read && l.time > 0 { // a reader who takes one byte a minute holds a place too
			_ = http.NewResponseController(g.Writer).SetWriteDeadline(time.Now().Add(l.time))
		}
		g.Next()
		sent.add(who, g.Writer.Size())
	}
}
