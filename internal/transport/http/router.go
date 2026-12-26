// Package transport builds the HTTP handler of the application.
package transport

import (
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"net/http"
	"os"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/jobs"
	"github.com/npbtruong/gotreon/internal/service"
	"github.com/npbtruong/gotreon/internal/transport/http/admin"
	"github.com/npbtruong/gotreon/internal/transport/http/api"
	"github.com/npbtruong/gotreon/internal/transport/http/httpx"
	"github.com/npbtruong/gotreon/internal/transport/http/middleware"
	"github.com/npbtruong/gotreon/internal/transport/http/studio"
	webui "github.com/npbtruong/gotreon/internal/transport/http/web"
	"github.com/npbtruong/gotreon/internal/view"
	"github.com/npbtruong/gotreon/web"
)

// NewRouter wires middleware and every route group.
func NewRouter(d service.Deps, s *service.Services, j *jobs.Scheduler, closing <-chan struct{}) (http.Handler, error) {
	// In development templates are read from disk, so edits show on reload.
	files, reload := fs.FS(web.Files), false
	if !d.Config.IsProduction() {
		if _, err := os.Stat("web/templates/layouts"); err == nil {
			files, reload = os.DirFS("web"), true
		}
	}
	version, err := assetVersion(files)
	if err != nil {
		return nil, err
	}
	renderer, err := view.New(files, d.I18n, s.Media, version, reload)
	if err != nil {
		return nil, err
	}
	app := &httpx.App{Deps: d, Services: s, View: renderer, Jobs: j, Closing: closing}

	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	r.MaxMultipartMemory = 8 << 20
	if err := r.SetTrustedProxies(d.Config.TrustedProxies); err != nil {
		return nil, err
	}
	r.Use(middleware.Recover(app), middleware.Guard(app), middleware.Log(app), middleware.Headers(app))
	r.GET("/healthz", func(g *gin.Context) {
		if err := d.Store.Ping(g.Request.Context()); err != nil {
			g.String(http.StatusServiceUnavailable, "database unavailable")
			return
		}
		g.String(http.StatusOK, "ok")
	})
	r.GET("/static/*path", static(files, reload))
	r.GET("/favicon.ico", func(g *gin.Context) { g.Redirect(http.StatusMovedPermanently, "/static/img/logo.svg") })

	webui.RegisterNotifications(r, app)

	r.Use(middleware.Session(app), middleware.Maintenance(app), middleware.ReadOnly, middleware.Limits(app))
	api.Register(r, app)
	admin.Register(r, app)
	studio.Register(r, app)
	webui.Register(r, app)
	r.NoRoute(app.H(func(*httpx.Context) error { return domain.ErrNotFound }))

	// Cross-site form posts are refused by the browser's own Origin and
	// Sec-Fetch-Site headers. The JSON API uses bearer tokens, not cookies.
	guard := http.NewCrossOriginProtection()
	guard.AddInsecureBypassPattern("/api/")
	guard.AddInsecureBypassPattern("/oauth/token")
	return middleware.Local(app, guard.Handler(r)), nil
}

// static serves the embedded assets. URLs carry a version, so they never expire.
func static(files fs.FS, reload bool) gin.HandlerFunc {
	sub, _ := fs.Sub(files, "static")
	server := http.StripPrefix("/static", http.FileServerFS(sub))
	return func(g *gin.Context) {
		if strings.HasSuffix(g.Request.URL.Path, "/") { // no directory listings
			g.Status(http.StatusNotFound)
			return
		}
		if reload {
			g.Header("Cache-Control", "no-cache")
		} else {
			g.Header("Cache-Control", "public, max-age=31536000, immutable")
		}
		server.ServeHTTP(g.Writer, g.Request)
	}
}

// assetVersion hashes the assets so that a new build busts the browser cache.
func assetVersion(files fs.FS) (string, error) {
	h := sha256.New()
	err := fs.WalkDir(files, "static", func(p string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return err
		}
		raw, err := fs.ReadFile(files, p)
		h.Write(raw)
		return err
	})
	return hex.EncodeToString(h.Sum(nil))[:10], err
}
