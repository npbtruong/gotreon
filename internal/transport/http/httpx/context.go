package httpx

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/gin-gonic/gin"

	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/i18n"
	"github.com/npbtruong/gotreon/internal/platform/security"
	"github.com/npbtruong/gotreon/internal/service"
	"github.com/npbtruong/gotreon/internal/view"
)

// Data is the template data of a page.
type Data = view.Data

// Context is a gin context enriched with the signed-in user.
type Context struct {
	*gin.Context
	App     *App
	Me      *domain.User
	Session *domain.Session
	Locale  string
	Zone    *time.Location // in which the reader sees and types times
	Follows bool           // Zone comes from the device, not from a choice in the settings

	// Set by the studio middleware.
	Creator *domain.Creator
	Role    string

	flash  *Flash
	failed bool
}

// Failed reports that the handler ended with an error, even when the browser was
// redirected and the status code looks fine.
func (c *Context) Failed() bool { return c.failed }

// Ctx is the context to pass to services: it ends with the request.
func (c *Context) Ctx() context.Context { return c.Request.Context() }

// T translates a source string to the reader's language.
func (c *Context) T(s string) string { return c.App.I18n.T(c.Locale, s) }

// Client describes the browser for sessions and rate limits.
func (c *Context) Client() service.Client {
	return service.Client{IP: c.ClientIP(), UserAgent: c.Request.UserAgent()}
}

// MyID is the user id, 0 for guests.
func (c *Context) MyID() int64 {
	if c.Me == nil {
		return 0
	}
	return c.Me.ID
}

// Visitor identifies a reader for traffic counts without a tracking cookie: the
// hash changes every day and cannot be turned back into an address.
func (c *Context) Visitor() string {
	if c.Me != nil {
		return fmt.Sprintf("u%d", c.Me.ID)
	}
	return security.Hash(c.App.Config.Secret + domain.DayOf(domain.Now()) + c.ClientIP() + c.Request.UserAgent())[:16]
}

// --- htmx ------------------------------------------------------------------------------------

// IsHTMX reports any request sent by htmx, boosted navigation included.
func (c *Context) IsHTMX() bool { return c.GetHeader("HX-Request") == "true" }

// IsFragment reports a request that expects a piece of a page.
func (c *Context) IsFragment() bool {
	return c.IsHTMX() && c.GetHeader("HX-Boosted") != "true" && c.GetHeader("HX-History-Restore-Request") != "true"
}

// When writes a time for files, in the reader's zone.
func (c *Context) When(t time.Time, layout string) string { return t.In(c.Zone).Format(layout) }

// --- Rendering ---------------------------------------------------------------------------------

func (c *Context) reader() view.Reader { return view.Reader{Locale: c.Locale, Zone: c.Zone} }

func (c *Context) write(status int, body []byte, err error) error {
	if err != nil {
		return err
	}
	c.Header("Vary", "HX-Request")
	if c.Me != nil {
		c.Header("Cache-Control", "no-store")
	}
	c.Data(status, "text/html; charset=utf-8", body)
	return nil
}

// Render writes a full page.
func (c *Context) Render(name string, d Data) error { return c.RenderStatus(http.StatusOK, name, d) }

func (c *Context) RenderStatus(status int, name string, d Data) error {
	full := c.base()
	full["Tour"] = c.tour(name)
	for k, v := range d {
		full[k] = v
	}
	body, err := c.App.View.Page(c.reader(), name, full)
	return c.write(status, body, err)
}

// Block writes one block of a page, with the same data keys as the page.
func (c *Context) Block(page, block string, d Data) error {
	full := c.light()
	for k, v := range d {
		full[k] = v
	}
	body, err := c.App.View.Block(c.reader(), page, block, full)
	return c.write(http.StatusOK, body, err)
}

// Partial writes a shared partial.
func (c *Context) Partial(name string, data any) error {
	body, err := c.App.View.Partial(c.reader(), name, data)
	return c.write(http.StatusOK, body, err)
}

// light is the part of the base data that needs no query.
func (c *Context) light() Data {
	d := Data{"Path": c.Request.URL.Path, "Query": c.Request.URL.Query(), "Locale": c.Locale, "BaseURL": c.App.Config.BaseURL}
	if c.Me != nil {
		d["Me"] = c.Me
	}
	if c.Creator != nil {
		caps := map[string]bool{}
		for _, k := range []string{domain.CapContent, domain.CapCommunity, domain.CapAudience, domain.CapInsights, domain.CapMoney, domain.CapSettings} {
			caps[k] = domain.TeamCan(c.Role, k)
		}
		d["Page"], d["Role"], d["Caps"] = c.Creator, c.Role, caps
	}
	return d
}

var flags = []string{domain.FlagChats, domain.FlagShop, domain.FlagLive, domain.FlagNiches, domain.FlagGifts, domain.FlagQuips, domain.FlagAPI, domain.FlagAutomation}

func (c *Context) base() Data {
	ctx, d := c.Ctx(), c.light()
	d["Site"] = map[string]string{"Name": c.App.Platform.Setting(ctx, "site_name"), "Tagline": c.App.Platform.Setting(ctx, "site_tagline"), "Support": c.App.Platform.Setting(ctx, "support_email")}
	d["Flash"], d["Banner"], d["Locales"] = c.takeFlash(), c.App.Platform.Setting(ctx, "announcement_bar"), i18n.Locales
	// js/zone.js loads the page again when the device is in another zone. It must not do
	// so after a form or when a message would be lost.
	if c.Follows && c.Request.Method == http.MethodGet && d["Flash"].(*Flash) == nil {
		d["Zone"] = c.Zone.String()
	}
	on := map[string]bool{}
	for _, f := range flags {
		on[f] = c.App.Platform.Enabled(ctx, f, c.MyID())
	}
	d["On"] = on
	if c.Me == nil {
		return d
	}
	d["Notes"], d["Unread"] = c.App.Notify.Unread(ctx, c.Me.ID)
	d["Impersonating"] = c.impersonating()
	pages, err := c.App.Creators.ManagedBy(ctx, c.Me.ID)
	if err != nil {
		c.App.Log.Error("managed pages", "err", err)
	}
	d["Pages"] = pages
	if news, err := c.App.Platform.Announcements(ctx, len(pages) > 0, c.Locale); err == nil {
		d["News"] = news
	}
	return d
}

func (c *Context) impersonating() bool { return c.Session != nil && c.Session.ImpersonatorID != nil }

// Tour tells the layouts about the overview tour of their area. Its steps are in
// web/templates/partials/tour.html. The guide of a page needs nothing from here.
type Tour struct {
	Key  string
	Home string // the page it runs on; every other page of the area links to it
	Here bool   // that page is the one shown now
	Auto bool   // starts by itself
	Keep string // who remembers that it was seen: "account" or "browser"
}

// tour finds the overview tour for a page. It runs on the first page of its area only,
// where everything it points at is there, and people who follow a link to a post or are
// paying are not interrupted. Nobody takes a tour while visiting as somebody else.
func (c *Context) tour(page string) *Tour {
	if c.impersonating() {
		return nil
	}
	tour := &Tour{Key: domain.TourGuest, Home: "/", Keep: "browser"}
	if c.Me != nil {
		switch path.Dir(page) {
		case "studio":
			tour.Key, tour.Home = domain.TourStudio, "/studio"
		case "admin":
			tour.Key, tour.Home = domain.TourAdmin, c.Me.AdminHome()
		default:
			tour.Key, tour.Home = domain.TourFan, "/home"
		}
		if !c.App.Config.Demo { // people share the accounts of a demo
			tour.Keep = "account"
		}
	}
	tour.Here = c.Request.URL.Path == tour.Home
	tour.Auto = tour.Here && (tour.Keep == "browser" || !c.Me.HasSeenTour(tour.Key))
	return tour
}

// --- Flash and redirects --------------------------------------------------------------------------

// Flash is a message shown once on the next page.
type Flash struct{ Kind, Text string }

const flashCookie = "gt_flash"

// SetCookie writes a cookie with the site's defaults.
func (c *Context) SetCookie(name, value string, maxAge int) {
	http.SetCookie(c.Writer, &http.Cookie{Name: name, Value: value, Path: "/", MaxAge: maxAge, HttpOnly: true, Secure: strings.HasPrefix(c.App.Config.BaseURL, "https://"), SameSite: http.SameSiteLaxMode})
}

func (c *Context) Flash(kind, text string) {
	c.flash = &Flash{kind, c.T(text)}
	raw, _ := json.Marshal(c.flash)
	c.SetCookie(flashCookie, base64.RawURLEncoding.EncodeToString(raw), 60)
}

func (c *Context) takeFlash() *Flash {
	if c.flash != nil { // set and shown in the same request
		c.SetCookie(flashCookie, "", -1)
		return c.flash
	}
	v, err := c.Request.Cookie(flashCookie)
	if err != nil {
		return nil
	}
	c.SetCookie(flashCookie, "", -1)
	raw, err := base64.RawURLEncoding.DecodeString(v.Value)
	var f Flash
	if err != nil || json.Unmarshal(raw, &f) != nil {
		return nil
	}
	return &f
}

// Go navigates to another page after a form.
func (c *Context) Go(to string) error {
	if c.IsFragment() {
		c.trigger("HX-Location", map[string]any{
			"path": to, "target": "body", "swap": "innerHTML show:window:top",
			"headers": map[string]string{"HX-Boosted": "true"}, // ask for the whole page
		})
		c.Status(http.StatusNoContent)
		return nil
	}
	c.Redirect(http.StatusSeeOther, to)
	return nil
}

// Leave sends the browser to another site. htmx cannot follow such a redirect
// itself, so it is told to load the address.
func (c *Context) Leave(address string) error {
	if c.IsHTMX() {
		c.Header("HX-Redirect", address)
		c.Status(http.StatusNoContent)
		return nil
	}
	c.Redirect(http.StatusSeeOther, address)
	return nil
}

// Done shows a success message on the next page.
func (c *Context) Done(text, to string) error {
	c.Flash("success", text)
	return c.Go(to)
}

// Referer is the local page the request came from.
func (c *Context) Referer(fallback string) string {
	raw := c.GetHeader("HX-Current-URL")
	if raw == "" {
		raw = c.Request.Referer()
	}
	if u, err := url.Parse(raw); err == nil && u.Path != "" && (u.Host == "" || u.Host == c.Request.Host) {
		return SafePath(u.RequestURI(), fallback)
	}
	return fallback
}

// SafePath only accepts paths of this site, which prevents open redirects.
func SafePath(p, fallback string) string {
	if !strings.HasPrefix(p, "/") || strings.HasPrefix(p, "//") || strings.ContainsAny(p, "\\\r\n\t") {
		return fallback
	}
	return p
}

// Toast shows a message without touching the page.
func (c *Context) Toast(kind, text, field string) {
	c.trigger("HX-Trigger", map[string]any{"toast": map[string]string{"kind": kind, "text": c.T(text), "field": field}})
}

// trigger writes a JSON header. Headers are ASCII, so other runes are escaped.
func (c *Context) trigger(header string, v any) {
	raw, _ := json.Marshal(v)
	var b strings.Builder
	for _, r := range string(raw) {
		switch {
		case r < 128:
			b.WriteRune(r)
		case r > 0xFFFF:
			hi, lo := utf16.EncodeRune(r)
			fmt.Fprintf(&b, `\u%04x\u%04x`, hi, lo)
		default:
			fmt.Fprintf(&b, `\u%04x`, r)
		}
	}
	c.Header(header, b.String())
}

// --- Errors ------------------------------------------------------------------------------------------

// Status maps a service error to an HTTP status and a safe message.
func (c *Context) status(err error) (int, string, string) {
	var v *domain.ValidationError
	var big *http.MaxBytesError
	switch {
	case errors.As(err, &v):
		return http.StatusUnprocessableEntity, v.Message, v.Field
	case errors.As(err, &big):
		return http.StatusRequestEntityTooLarge, "Tệp tải lên quá lớn", ""
	case errors.Is(err, domain.ErrNotFound):
		return http.StatusNotFound, domain.ErrNotFound.Error(), ""
	case errors.Is(err, domain.ErrUnauthorized):
		return http.StatusUnauthorized, domain.ErrUnauthorized.Error(), ""
	case errors.Is(err, domain.ErrForbidden):
		return http.StatusForbidden, domain.ErrForbidden.Error(), ""
	case errors.Is(err, domain.ErrConflict):
		return http.StatusConflict, domain.ErrConflict.Error(), ""
	case errors.Is(err, domain.ErrRateLimited):
		return http.StatusTooManyRequests, domain.ErrRateLimited.Error(), ""
	}
	return http.StatusInternalServerError, "Đã có lỗi xảy ra. Chúng tôi đã ghi nhận và sẽ kiểm tra.", ""
}

// Fail turns an error into the right response: a toast that keeps the form as it
// was typed (htmx), a redirect with a message (plain form) or an error page.
func (c *Context) Fail(err error) {
	if errors.Is(err, context.Canceled) {
		c.Abort()
		return
	}
	c.failed = true
	status, msg, field := c.status(err)
	if status == http.StatusInternalServerError {
		c.App.Log.Error("request failed", "method", c.Request.Method, "path", c.Request.URL.Path, "user", c.MyID(), "err", err)
	}
	c.Abort()
	if c.Writer.Written() {
		return
	}
	read := c.Request.Method == http.MethodGet || c.Request.Method == http.MethodHead
	switch {
	case c.GetHeader("Accept") == "text/event-stream":
		c.Status(http.StatusNoContent) // tells the browser to stop reconnecting
	case status == http.StatusUnauthorized:
		next := c.Request.URL.RequestURI()
		if !read || c.IsFragment() {
			next = c.Referer("/home")
		}
		_ = c.Go("/login?next=" + url.QueryEscape(next))
	case c.IsHTMX() && (!read || c.IsFragment()):
		c.Toast("error", msg, field)
		c.Header("HX-Reswap", "none")
		c.Header("HX-Push-Url", "false")
		c.Status(status)
		c.Writer.WriteHeaderNow()
	case !read:
		c.Flash("error", msg)
		c.Redirect(http.StatusSeeOther, c.Referer("/"))
	default:
		if err := c.RenderStatus(status, "public/error", Data{"Title": c.T(msg), "Code": status, "Message": c.T(msg)}); err != nil {
			c.App.Log.Error("render error page", "err", err)
			c.String(status, msg)
		}
	}
}
