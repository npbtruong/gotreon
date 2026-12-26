// Package admin serves the back office of the platform.
package admin

import (
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/transport/http/httpx"
	"github.com/npbtruong/gotreon/internal/transport/http/middleware"
)

type Handler struct{ *httpx.App }

// Register mounts /admin. Every group requires one permission and every change is
// written to the audit log by the middleware, so no handler can forget it.
func Register(r *gin.Engine, app *httpx.App) {
	h := &Handler{app}
	group := func(perm string) *gin.RouterGroup {
		return r.Group("/admin", middleware.Staff(app, perm), h.audit)
	}

	g := group(domain.PermDashboard)
	g.GET("", h.H(h.dashboard))

	g = group(domain.PermUsers)
	g.GET("/users", h.H(h.users))
	g.GET("/users/:id", h.H(h.user))
	g.POST("/users/:id/suspend", h.H(h.userSuspend))
	g.POST("/users/:id/restore", h.H(h.userRestore))
	g.POST("/users/:id/verify-email", h.H(h.userVerify))
	g.POST("/users/:id/reset-2fa", h.H(h.userResetTOTP))
	g.POST("/users/:id/sign-out", h.H(h.userSignOut))
	g.POST("/users/:id/message", h.H(h.userMessage))
	g.POST("/users/:id/impersonate", h.H(h.impersonate))
	g.GET("/privacy-requests", h.H(h.privacyRequests))

	g = group(domain.PermCreators)
	g.GET("/creators", h.H(h.creators))
	g.GET("/creators/:id", h.H(h.creator))
	g.POST("/creators/:id/status", h.H(h.creatorStatus))
	g.POST("/creators/:id/review", h.H(h.creatorReview))
	g.POST("/creators/:id/flag", h.H(h.creatorFlag))
	g.POST("/creators/:id/plan", h.H(h.creatorPlan))
	g.POST("/creators/:id/strike", h.H(h.creatorStrike))

	g = group(domain.PermContent)
	g.GET("/content", h.H(h.content))
	g.POST("/content/:kind/:id/remove", h.H(h.contentRemove))
	g.POST("/content/:kind/:id/restore", h.H(h.contentRestore))
	g.GET("/terms", h.H(h.terms))
	g.POST("/terms", h.H(h.termSave))
	g.POST("/terms/:id/delete", h.H(h.termDelete))
	g.GET("/niches", h.H(h.niches))
	g.POST("/niches/:id/status", h.H(h.nicheStatus))

	g = group(domain.PermReports)
	g.GET("/reports", h.H(h.reports))
	g.POST("/reports/:id/resolve", h.H(h.reportResolve))
	g.GET("/strikes", h.H(h.strikes))
	g.POST("/strikes/:id/answer", h.H(h.strikeAnswer))

	g = group(domain.PermFinance)
	g.GET("/payments", h.H(h.payments))
	g.GET("/payments.csv", h.H(h.paymentsCSV))
	g.GET("/payments/:id", h.H(h.payment))
	g.GET("/checkouts", h.H(h.checkouts))
	g.GET("/checkouts/:id", h.H(h.checkout))
	g.GET("/subscriptions", h.H(h.subscriptions))
	g.GET("/gifts", h.H(h.gifts))
	g.GET("/promotions", h.H(h.promotions))
	g.GET("/disputes", h.H(h.disputes))

	g = group(domain.PermRefunds)
	g.POST("/payments/:id/refund", h.H(h.paymentRefund))
	g.POST("/refunds/:id/settle", h.H(h.refundSettle))
	g.POST("/payments/:id/dispute", h.H(h.disputeOpen))
	g.POST("/disputes/:id/resolve", h.H(h.disputeResolve))
	g.POST("/checkouts/:id/check", h.H(h.checkoutCheck))
	g.POST("/checkouts/:id/refund", h.H(h.checkoutRefund))
	g.POST("/checkouts/:id/resolve", h.H(h.checkoutResolve))
	g.POST("/creators/:id/adjust", h.H(h.adjust))

	g = group(domain.PermPayouts)
	g.GET("/payouts", h.H(h.payouts))
	g.POST("/payouts/:id/process", h.H(h.payoutProcess))
	g.POST("/payouts/:id/account", h.H(h.payoutAccount))

	g = group(domain.PermVerify)
	g.GET("/verifications", h.H(h.verifications))
	g.POST("/verifications/:id/review", h.H(h.verificationReview))

	g = group(domain.PermSupport)
	g.GET("/tickets", h.H(h.tickets))
	g.GET("/tickets/:id", h.H(h.ticket))
	g.POST("/tickets/:id/reply", h.H(h.ticketReply))
	g.POST("/tickets/:id/status", h.H(h.ticketStatus))

	g = group(domain.PermCMS)
	g.GET("/articles", h.H(h.articles))
	g.GET("/articles/new", h.H(h.articleForm))
	g.GET("/articles/:id", h.H(h.articleForm))
	g.POST("/articles", h.H(h.articleSave))
	g.GET("/email-templates", h.H(h.templates))
	g.POST("/email-templates/:key", h.H(h.templateSave))

	g = group(domain.PermMarketing)
	g.GET("/announcements", h.H(h.announcements))
	g.POST("/announcements", h.H(h.announcementSave))
	g.POST("/announcements/:id/delete", h.H(h.announcementDelete))
	g.GET("/featured", h.H(h.featured))
	g.POST("/featured/:id", h.H(h.featureToggle))
	g.GET("/categories", h.H(h.categories))
	g.POST("/categories", h.H(h.categorySave))

	g = group(domain.PermSettings)
	g.GET("/settings", h.H(h.settings))
	g.POST("/settings", h.H(h.settingsSave))
	g.GET("/flags", h.H(h.flags))
	g.POST("/flags/:key", h.H(h.flagSave))
	g.GET("/finance-settings", h.H(h.financeSettings))
	g.POST("/plans", h.H(h.planSave))
	g.POST("/currencies", h.H(h.currencySave))
	g.POST("/taxes", h.H(h.taxSave))
	g.GET("/jobs", h.H(h.jobs))
	g.POST("/jobs/:name/run", h.H(h.jobRun))
	g.GET("/system", h.H(h.system))
	g.GET("/emails", h.H(h.emails))
	g.POST("/emails/:id/retry", h.H(h.retry("email", "/admin/emails")))

	g = group(domain.PermStaff)
	g.GET("/staff", h.H(h.staff))
	g.POST("/staff", h.H(h.staffSave))
	g.POST("/roles", h.H(h.roleSave))
	g.POST("/roles/:id/delete", h.H(h.roleDelete))

	g = group(domain.PermDevelopers)
	g.GET("/clients", h.H(h.clients))
	g.POST("/clients/:id/toggle", h.H(h.clientToggle))
	g.GET("/webhooks", h.H(h.webhooks))
	g.POST("/webhooks/:id/retry", h.H(h.retry("hook", "/admin/webhooks")))

	g = group(domain.PermAudit)
	g.GET("/audit", h.H(h.auditLog))

	r.POST("/impersonation/stop", middleware.User, h.H(h.impersonateStop))
}

// privateFields never reach the audit log.
var privateFields = []string{"password", "body_html", "body", "message", "code"}

// audit records every successful change with its form values.
func (h *Handler) audit(g *gin.Context) {
	g.Next()
	c := httpx.From(g)
	if g.Request.Method != http.MethodPost || c.Failed() || g.Writer.Status() >= 400 {
		return
	}
	parts := strings.Split(strings.TrimPrefix(g.FullPath(), "/admin/"), "/")
	name := slices.DeleteFunc(slices.Clone(parts), func(p string) bool { return strings.HasPrefix(p, ":") })
	detail := []string{}
	keys := make([]string, 0, len(g.Request.PostForm))
	for k := range g.Request.PostForm {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		if v := strings.Join(g.Request.PostForm[k], ","); v != "" && !slices.Contains(privateFields, k) {
			detail = append(detail, k+"="+domain.Truncate(v, 200))
		}
	}
	target := g.Param("kind")
	if target == "" {
		target = parts[0]
	}
	if k := g.Param("key") + g.Param("name"); k != "" {
		detail = append(detail, k)
	}
	h.Platform.Audit(c.Ctx(), c.Me.ID, strings.Join(name, "."), target, c.ID("id"), domain.Truncate(strings.Join(detail, "; "), 1000), c.ClientIP())
}

func render(c *httpx.Context, name, title string, d httpx.Data) error {
	if d == nil {
		d = httpx.Data{}
	}
	d["Section"], d["Title"], d["Q"] = name, c.T(title), c.Q("q")
	return c.Render("admin/"+name, d)
}

// here is the current list with its filters, used after an action on a row.
func here(c *httpx.Context, fallback string) string {
	to := c.Referer(fallback)
	if u, err := url.Parse(to); err != nil || !strings.HasPrefix(u.Path, "/admin") {
		return fallback
	}
	return to
}
