// Package middleware holds the cross-cutting HTTP concerns.
package middleware

import (
	"errors"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/npbtruong/gotreon/internal/config"
	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/i18n"
	"github.com/npbtruong/gotreon/internal/transport/http/httpx"
)

const (
	SessionCookie = "gt_session"
	LocaleCookie  = "gt_lang"
	zoneCookie    = "gt_zone" // written by web/static/js/zone.js
	pageCookie    = "gt_page"
)

// Recover turns a panic into the normal error page.
func Recover(a *httpx.App) gin.HandlerFunc {
	return gin.CustomRecoveryWithWriter(nil, func(g *gin.Context, r any) {
		a.Log.Error("panic", "path", g.Request.URL.Path, "panic", r)
		if _, ok := g.Get("gotreon"); ok {
			httpx.From(g).Fail(errors.New("panic"))
			return
		}
		g.AbortWithStatus(http.StatusInternalServerError)
	})
}

// Local keeps a private development copy private. Demo accounts and the default
// secret are known to everybody, so a copy that a tunnel or a proxy has made
// reachable answers only after APP_BASE_URL was set, which turns the protection on.
func Local(a *httpx.App, next http.Handler) http.Handler {
	if a.Config.IsPublic() {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		ok := config.IsLocalHost(strings.Trim(host, "[]"))
		for _, k := range []string{"X-Forwarded-For", "X-Real-Ip", "Cf-Connecting-Ip"} {
			for v := range strings.SplitSeq(r.Header.Get(k), ",") {
				if v = strings.TrimSpace(v); v != "" && !config.IsLocalHost(v) {
					ok = false
				}
			}
		}
		if !ok {
			a.Log.Warn("refused a request from outside: set APP_BASE_URL to the public address first", "host", r.Host)
			http.Error(w, "This copy of Gotreon is private. To open it to others, set APP_BASE_URL to its public address and APP_SECRET, then restart.", http.StatusMisdirectedRequest)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// Log writes one line per request; static files and probes are skipped.
func Log(a *httpx.App) gin.HandlerFunc {
	return func(g *gin.Context) {
		start := time.Now()
		g.Next()
		p := g.Request.URL.Path
		if strings.HasPrefix(p, "/static/") || p == "/healthz" {
			return
		}
		a.Log.Info("http", "method", g.Request.Method, "path", p, "status", g.Writer.Status(), "ms", time.Since(start).Milliseconds())
	}
}

const csp = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob: https:; media-src 'self' blob:; font-src 'self'; connect-src 'self'; object-src 'none'; base-uri 'self'; " +
	"frame-src https://www.youtube-nocookie.com https://player.vimeo.com https://open.spotify.com https://w.soundcloud.com; "

// Headers sets the security headers. Only the widget may be framed elsewhere.
func Headers(a *httpx.App) gin.HandlerFunc {
	https := strings.HasPrefix(a.Config.BaseURL, "https://")
	return func(g *gin.Context) {
		h := g.Writer.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), payment=()")
		if strings.HasPrefix(g.Request.URL.Path, "/widget/") {
			h.Set("Content-Security-Policy", csp+"frame-ancestors *")
		} else {
			h.Set("X-Frame-Options", "SAMEORIGIN")
			h.Set("Content-Security-Policy", csp+"frame-ancestors 'self'")
		}
		if https {
			h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}
		if a.Config.Demo { // made-up people and whatever visitors write do not belong in search results
			h.Set("X-Robots-Tag", "noindex, nofollow, noarchive")
		}
		g.Next()
	}
}

// bodyTime is how long a client may take to send a form. It is longer than any
// call to a payment provider, because the deadline also ends the request.
const bodyTime = time.Minute

// Body caps the size of a request without files and the time to send it, so slow
// senders cannot hold connections open.
func Body(g *gin.Context) {
	if g.Request.Method == http.MethodGet || g.Request.Method == http.MethodHead {
		return
	}
	_ = http.NewResponseController(g.Writer).SetReadDeadline(time.Now().Add(bodyTime))
	g.Request.Body = http.MaxBytesReader(g.Writer, g.Request.Body, 4<<20)
}

const (
	fileTime = 5 * time.Minute // for a picture or a document
	fileSize = 24 << 20
	bigPath  = "/studio/media" // the only form that takes videos
	bigTime  = 2 * time.Hour
)

// files reads a form with files. Only signed-in users may send one, and only the
// media library takes large files. Sending can take long, so the session is read
// again afterwards: the rights may have changed meanwhile.
func files(a *httpx.App, c *httpx.Context) error {
	if c.Me == nil {
		return domain.ErrUnauthorized
	}
	size, limit := min(fileSize, (a.Config.MaxUploadMB+1)<<20), fileTime
	if c.Request.URL.Path == bigPath && !a.Config.Demo { // a demo takes pictures only
		size, limit = (a.Config.MaxUploadMB+8)<<20, bigTime
	}
	_ = http.NewResponseController(c.Writer).SetReadDeadline(time.Now().Add(limit))
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, size)
	if err := c.Request.ParseMultipartForm(8 << 20); err != nil {
		return domain.Invalid("Tệp tải lên quá lớn hoặc bị gián đoạn")
	}
	raw, _ := c.Cookie(SessionCookie)
	var err error
	if c.Me, c.Session, err = a.Auth.Resolve(c.Ctx(), raw); err != nil {
		c.Me, c.Session = nil, nil
		return domain.ErrUnauthorized
	}
	return nil
}

// Limits caps the body size and the number of writes per client.
func Limits(a *httpx.App) gin.HandlerFunc {
	return func(g *gin.Context) {
		if m := g.Request.Method; m == http.MethodGet || m == http.MethodHead {
			return
		}
		c := httpx.From(g)
		if err := a.Auth.Limit(c.Ctx(), "write:"+c.Client().Network(), a.Config.WriteLimit, time.Minute); err != nil {
			c.Fail(err)
			return
		}
		if !strings.HasPrefix(g.ContentType(), "multipart/") {
			Body(g)
		} else if err := files(a, c); err != nil {
			c.Fail(err)
		}
	}
}

// Session resolves the signed-in user, the interface language and the time zone.
func Session(a *httpx.App) gin.HandlerFunc {
	return func(g *gin.Context) {
		c := a.Attach(g)
		if raw, err := g.Cookie(SessionCookie); err == nil && raw != "" {
			u, s, err := a.Auth.Resolve(c.Ctx(), raw)
			switch {
			case err == nil:
				c.Me, c.Session, c.Locale = u, s, u.Locale
			case errors.Is(err, domain.ErrNotFound), errors.Is(err, domain.ErrUnauthorized):
				c.SetCookie(SessionCookie, "", -1)
			default:
				c.Fail(err)
				return
			}
		}
		if c.Me == nil {
			c.Locale = guestLocale(g)
		}
		if !i18n.Has(c.Locale) {
			c.Locale = i18n.Default
		}
		zone(a, c)
	}
}

// zone finds the zone of the reader: the one chosen in the settings, else that of the
// device, else the last one known. Staff who look at the site as a user see the
// user's times, and their own device changes nothing in that account.
func zone(a *httpx.App, c *httpx.Context) {
	c.Zone = c.Me.Zone()
	if c.Me != nil && (c.Me.TimezoneFixed || c.Session.ImpersonatorID != nil) {
		return
	}
	c.Follows = true
	name, _ := c.Cookie(zoneCookie)
	device := domain.LoadZone(name)
	if device == nil {
		return
	}
	c.Zone = device
	if c.Me != nil && c.Me.Timezone != device.String() {
		if err := a.Users.FollowZone(c.Ctx(), c.Me, device); err != nil {
			a.Log.Error("follow zone", "err", err)
		}
	}
}

func guestLocale(g *gin.Context) string {
	if v, err := g.Cookie(LocaleCookie); err == nil && i18n.Has(v) {
		return v
	}
	if strings.HasPrefix(strings.ToLower(g.GetHeader("Accept-Language")), "en") {
		return "en"
	}
	return i18n.Default
}

// ReadOnly lets staff look at the site as a user without acting in their name.
func ReadOnly(g *gin.Context) {
	c := httpx.From(g)
	if c.Session == nil || c.Session.ImpersonatorID == nil {
		return
	}
	p := g.Request.URL.Path
	// These pages change the account although they are opened with a plain link.
	personal := strings.HasPrefix(p, "/auth/") || p == "/settings/2fa"
	if m := g.Request.Method; !personal && (m == http.MethodGet || m == http.MethodHead) {
		return
	}
	if p != "/impersonation/stop" && p != "/logout" {
		c.Fail(domain.Invalid("Chế độ xem thay chỉ cho phép đọc. Hãy thoát để thao tác."))
	}
}

// Maintenance closes the site for everybody but staff.
func Maintenance(a *httpx.App) gin.HandlerFunc {
	return func(g *gin.Context) {
		c := httpx.From(g)
		p := g.Request.URL.Path
		if c.Me.IsStaff() || strings.HasPrefix(p, "/static/") || p == "/healthz" || p == "/login" || strings.HasPrefix(p, "/login/") || p == "/logout" || !a.Platform.Bool(c.Ctx(), "maintenance") {
			return
		}
		g.Header("Retry-After", "600")
		_ = c.RenderStatus(http.StatusServiceUnavailable, "public/error", httpx.Data{"Title": c.T("Đang bảo trì"), "Code": 503, "Message": c.T("Chúng tôi đang nâng cấp hệ thống và sẽ trở lại sớm.")})
		g.Abort()
	}
}

// User requires a signed-in user.
func User(g *gin.Context) {
	if c := httpx.From(g); c.Me == nil {
		c.Fail(domain.ErrUnauthorized)
	}
}

// Own protects the logins of the sample accounts of a demo. Several people use them,
// and one of them must not lock the others out.
func Own(a *httpx.App) gin.HandlerFunc {
	return func(g *gin.Context) {
		if c := httpx.From(g); a.Config.Demo && domain.IsSample(c.Me.Email) {
			c.Fail(domain.Invalid("Nhiều người dùng chung tài khoản mẫu này nên không đổi được đăng nhập của nó. Hãy tự đăng ký một tài khoản để thử."))
		}
	}
}

// Flag hides the routes of a disabled feature.
func Flag(a *httpx.App, key string) gin.HandlerFunc {
	return func(g *gin.Context) {
		if c := httpx.From(g); !a.Platform.Enabled(c.Ctx(), key, c.MyID()) {
			c.Fail(domain.ErrNotFound)
		}
	}
}

// Studio loads the page being managed: the one chosen in the switcher, else the first.
func Studio(a *httpx.App) gin.HandlerFunc {
	return func(g *gin.Context) {
		c := httpx.From(g)
		pages, err := a.Creators.ManagedBy(c.Ctx(), c.Me.ID)
		if err != nil {
			c.Fail(err)
			return
		}
		if len(pages) == 0 {
			_ = c.Go("/create")
			g.Abort()
			return
		}
		pick := pages[0]
		if want, err := g.Cookie(pageCookie); err == nil {
			for _, p := range pages {
				if p.Creator.Slug == want {
					pick = p
				}
			}
		}
		c.Creator, c.Role = pick.Creator, pick.Role
	}
}

// SwitchPage remembers which page the studio shows.
func SwitchPage(c *httpx.Context, slug string) { c.SetCookie(pageCookie, slug, 365*24*3600) }

// Cap requires a team capability on the current page.
func Cap(capability string) gin.HandlerFunc {
	return func(g *gin.Context) {
		if c := httpx.From(g); !domain.TeamCan(c.Role, capability) {
			c.Fail(domain.ErrForbidden)
		}
	}
}

// Staff requires a staff permission. Two-factor login is mandatory for staff on a
// public site, and an impersonated session can never open the admin area. A demo
// goes without the second factor: it holds nothing real and forgets everything.
func Staff(a *httpx.App, perm string) gin.HandlerFunc {
	return func(g *gin.Context) {
		c := httpx.From(g)
		switch {
		case c.Me == nil:
			c.Fail(domain.ErrUnauthorized)
		case !c.Me.IsStaff() || c.Session.ImpersonatorID != nil:
			c.Fail(domain.ErrNotFound) // do not reveal that the page exists
		case !c.Me.Can(perm):
			c.Fail(domain.ErrForbidden)
		case a.Config.IsPublic() && !a.Config.Demo && !c.Me.TOTPEnabled:
			c.Flash("error", "Nhân sự phải bật xác thực hai lớp trước khi vào trang quản trị")
			_ = c.Go("/settings/security")
			g.Abort()
		}
	}
}
