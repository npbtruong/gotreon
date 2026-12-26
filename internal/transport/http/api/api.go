// Package api serves the public JSON API (v1) and the OAuth token endpoint.
package api

import (
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/repository"
	"github.com/npbtruong/gotreon/internal/transport/http/httpx"
	"github.com/npbtruong/gotreon/internal/transport/http/middleware"
)

type Handler struct{ *httpx.App }

// request is an authenticated API call.
type request struct {
	*httpx.Context
	Token *domain.APIToken
}

type handler func(r *request) (any, error)

func Register(r *gin.Engine, app *httpx.App) {
	h := &Handler{app}
	r.POST("/oauth/token", middleware.Flag(app, domain.FlagAPI), h.token)
	v1 := r.Group("/api/v1", func(g *gin.Context) {
		if !app.Platform.Enabled(g.Request.Context(), domain.FlagAPI, 0) {
			fail(g, domain.ErrNotFound)
		}
	})
	v1.GET("/identity", h.with("identity", h.identity))
	v1.GET("/identity/memberships", h.with("identity.memberships", h.memberships))
	v1.GET("/campaigns", h.with("campaigns", h.campaigns))
	v1.GET("/campaigns/:id", h.with("campaigns", h.campaign))
	v1.GET("/campaigns/:id/members", h.with("campaigns.members", h.members))
	v1.GET("/members/:id", h.with("campaigns.members", h.member))
	v1.GET("/campaigns/:id/posts", h.with("campaigns.posts", h.posts))
	v1.GET("/posts/:id", h.with("campaigns.posts", h.post))
	v1.GET("/campaigns/:id/webhooks", h.with("w:campaigns.webhook", h.webhooks))
	v1.POST("/campaigns/:id/webhooks", h.with("w:campaigns.webhook", h.webhookSave))
	v1.PATCH("/campaigns/:id/webhooks/:hook", h.with("w:campaigns.webhook", h.webhookSave))
	v1.DELETE("/campaigns/:id/webhooks/:hook", h.with("w:campaigns.webhook", h.webhookDelete))
}

// fail writes the error envelope of the API.
func fail(g *gin.Context, err error) {
	status, code, msg := http.StatusInternalServerError, "internal", "Internal error"
	var v *domain.ValidationError
	switch {
	case errors.As(err, &v):
		status, code, msg = http.StatusUnprocessableEntity, "invalid", v.Message
	case errors.Is(err, domain.ErrNotFound):
		status, code, msg = http.StatusNotFound, "not_found", "Resource not found"
	case errors.Is(err, domain.ErrUnauthorized):
		status, code, msg = http.StatusUnauthorized, "unauthorized", "Missing or invalid access token"
		g.Header("WWW-Authenticate", "Bearer")
	case errors.Is(err, domain.ErrForbidden):
		status, code, msg = http.StatusForbidden, "insufficient_scope", "The token does not allow this action"
	case errors.Is(err, domain.ErrRateLimited):
		status, code, msg = http.StatusTooManyRequests, "rate_limited", "Too many requests"
		g.Header("Retry-After", "60")
	default:
		_ = g.Error(err)
	}
	g.AbortWithStatusJSON(status, gin.H{"error": gin.H{"code": code, "message": msg}})
}

// with authenticates the bearer token, checks the scope and writes the JSON.
func (h *Handler) with(scope string, fn handler) gin.HandlerFunc {
	return func(g *gin.Context) {
		raw, ok := strings.CutPrefix(g.GetHeader("Authorization"), "Bearer ")
		if !ok {
			fail(g, domain.ErrUnauthorized)
			return
		}
		c := httpx.From(g)
		t, err := h.Developer.Authenticate(c.Ctx(), strings.TrimSpace(raw))
		if err != nil {
			fail(g, err)
			return
		}
		if !slices.Contains(t.Scopes, scope) {
			fail(g, domain.ErrForbidden)
			return
		}
		if err := h.Auth.Limit(c.Ctx(), "api:"+strconv.FormatInt(t.ID, 10), 120, time.Minute); err != nil {
			fail(g, err)
			return
		}
		out, err := fn(&request{c, t})
		if err != nil {
			if !isKnown(err) {
				h.Log.Error("api request failed", "path", g.Request.URL.Path, "err", err)
			}
			fail(g, err)
			return
		}
		if out == nil {
			g.Status(http.StatusNoContent)
			return
		}
		g.Header("Cache-Control", "no-store")
		g.JSON(http.StatusOK, out)
	}
}

func isKnown(err error) bool {
	var v *domain.ValidationError
	return errors.As(err, &v) || errors.Is(err, domain.ErrNotFound) || errors.Is(err, domain.ErrForbidden) || errors.Is(err, domain.ErrUnauthorized)
}

// list is the envelope of every collection.
func list[T any](p domain.Page[T], items any) gin.H {
	return gin.H{"data": items, "meta": gin.H{"page": p.Number, "pages": p.Pages(), "total": p.Total}}
}

// campaignOf loads a page the token owner manages.
func (h *Handler) campaignOf(r *request, id int64, capability string) (*domain.Creator, error) {
	pages, err := h.Creators.ManagedBy(r.Ctx(), r.Token.UserID)
	if err != nil {
		return nil, err
	}
	for _, p := range pages {
		if p.CreatorID == id && domain.TeamCan(p.Role, capability) {
			return p.Creator, nil
		}
	}
	return nil, domain.ErrNotFound
}

func (h *Handler) identity(r *request) (any, error) {
	u := r.Token.User
	out := gin.H{"id": u.ID, "username": u.Username, "display_name": u.DisplayName, "avatar_url": u.AvatarURL, "bio": u.Bio, "created_at": u.CreatedAt}
	if slices.Contains(r.Token.Scopes, "identity.email") {
		out["email"], out["email_verified"] = u.Email, u.IsVerified()
	}
	return gin.H{"data": out}, nil
}

func (h *Handler) memberships(r *request) (any, error) {
	rows, err := h.Memberships.Mine(r.Ctx(), r.Token.UserID)
	return gin.H{"data": rows}, err
}

func (h *Handler) campaigns(r *request) (any, error) {
	pages, err := h.Creators.ManagedBy(r.Ctx(), r.Token.UserID)
	out := []*domain.Creator{}
	for _, p := range pages {
		out = append(out, p.Creator)
	}
	return gin.H{"data": out}, err
}

func (h *Handler) campaign(r *request) (any, error) {
	c, err := h.campaignOf(r, r.ID("id"), domain.CapInsights)
	if err != nil {
		return nil, err
	}
	tiers, err := h.Tiers.List(r.Ctx(), c.ID, true)
	return gin.H{"data": gin.H{"campaign": c, "tiers": tiers}}, err
}

// memberJSON hides the email and private fields of the user record.
func memberJSON(m domain.Membership) gin.H {
	out := gin.H{"id": m.ID, "kind": m.Kind, "status": m.Status, "cadence": m.Cadence, "price_minor": m.PriceMinor, "currency": m.Currency, "lifetime_minor": m.Supported,
		"joined_at": m.JoinedAt, "period_end": m.PeriodEnd, "ended_at": m.EndedAt, "cancel_at_period_end": m.CancelAtEnd}
	if m.User != nil {
		out["user"] = gin.H{"id": m.User.ID, "username": m.User.Username, "display_name": m.User.DisplayName, "email": m.User.Email}
	}
	if m.Tier != nil {
		out["tier"] = gin.H{"id": m.Tier.ID, "name": m.Tier.Name}
	}
	return out
}

func (h *Handler) members(r *request) (any, error) {
	c, err := h.campaignOf(r, r.ID("id"), domain.CapAudience)
	if err != nil {
		return nil, err
	}
	p, err := h.Memberships.Audience(r.Ctx(), c.ID, repository.AudienceFilter{Kind: r.Q("kind"), TierID: r.QInt("tier")}, r.PageNum(), 50)
	if err != nil {
		return nil, err
	}
	items := make([]gin.H, 0, len(p.Items))
	for _, m := range p.Items {
		items = append(items, memberJSON(m))
	}
	return list(p, items), nil
}

func (h *Handler) member(r *request) (any, error) {
	m, err := h.Store.Memberships.Get(r.Ctx(), r.ID("id"), repository.With("User", "Tier"), repository.WithSupported())
	if err != nil {
		return nil, err
	}
	if _, err := h.campaignOf(r, m.CreatorID, domain.CapAudience); err != nil {
		return nil, err
	}
	return gin.H{"data": memberJSON(*m)}, nil
}

func (h *Handler) posts(r *request) (any, error) {
	c, err := h.campaignOf(r, r.ID("id"), domain.CapContent)
	if err != nil {
		return nil, err
	}
	p, err := h.Store.Posts.Page(r.Ctx(), r.PageNum(), 50, []repository.Scope{repository.Where("creator_id = ? AND status = ?", c.ID, domain.PostPublished)}, repository.Order("published_at DESC, id DESC"))
	return list(p, p.Items), err
}

func (h *Handler) post(r *request) (any, error) {
	p, err := h.Store.Posts.Get(r.Ctx(), r.ID("id"))
	if err != nil {
		return nil, err
	}
	if _, err := h.campaignOf(r, p.CreatorID, domain.CapContent); err != nil {
		return nil, err
	}
	return gin.H{"data": p}, nil
}

func hookJSON(w domain.Webhook) gin.H {
	return gin.H{"id": w.ID, "url": w.URL, "events": w.Events, "active": w.Active, "failures": w.Failures, "created_at": w.CreatedAt}
}

func (h *Handler) webhooks(r *request) (any, error) {
	c, err := h.campaignOf(r, r.ID("id"), domain.CapSettings)
	if err != nil {
		return nil, err
	}
	rows, err := h.Store.Webhooks.List(r.Ctx(), repository.Where("creator_id = ?", c.ID), repository.Order("id"))
	out := make([]gin.H, 0, len(rows))
	for _, w := range rows {
		out = append(out, hookJSON(w))
	}
	return gin.H{"data": out}, err
}

func (h *Handler) webhookSave(r *request) (any, error) {
	c, err := h.campaignOf(r, r.ID("id"), domain.CapSettings)
	if err != nil {
		return nil, err
	}
	in := struct {
		URL    string   `json:"url"`
		Events []string `json:"events"`
		Active *bool    `json:"active"`
	}{}
	if err := r.ShouldBindJSON(&in); err != nil {
		return nil, domain.Invalid("The body must be valid JSON")
	}
	secret, err := h.Developer.SaveWebhook(r.Ctx(), c.ID, r.ID("hook"), in.URL, in.Events, in.Active == nil || *in.Active)
	if err != nil {
		return nil, err
	}
	if secret == "" {
		return gin.H{"data": gin.H{"id": r.ID("hook")}}, nil
	}
	return gin.H{"data": gin.H{"url": in.URL, "secret": secret}}, nil
}

func (h *Handler) webhookDelete(r *request) (any, error) {
	c, err := h.campaignOf(r, r.ID("id"), domain.CapSettings)
	if err != nil {
		return nil, err
	}
	return nil, h.Developer.DeleteWebhook(r.Ctx(), c.ID, r.ID("hook"))
}

// token implements the OAuth token endpoint; its errors follow RFC 6749.
func (h *Handler) token(g *gin.Context) {
	c := httpx.From(g)
	id, secret, ok := g.Request.BasicAuth()
	if !ok {
		id, secret = c.Str("client_id"), c.Str("client_secret")
	}
	g.Header("Cache-Control", "no-store")
	if err := h.Auth.Limit(c.Ctx(), "token:"+c.Client().Network(), 60, time.Minute); err != nil {
		g.JSON(http.StatusTooManyRequests, gin.H{"error": "slow_down"})
		return
	}
	var out any
	var err error
	switch c.Str("grant_type") {
	case "authorization_code":
		out, err = h.Developer.ExchangeCode(c.Ctx(), id, secret, c.Str("code"), c.Str("redirect_uri"), c.Str("code_verifier"))
	case "refresh_token":
		out, err = h.Developer.RefreshToken(c.Ctx(), id, secret, c.Str("refresh_token"))
	default:
		g.JSON(http.StatusBadRequest, gin.H{"error": "unsupported_grant_type"})
		return
	}
	var v *domain.ValidationError
	if errors.As(err, &v) {
		status := http.StatusBadRequest
		if v.Message == "invalid_client" {
			status = http.StatusUnauthorized
		}
		g.JSON(status, gin.H{"error": v.Message})
		return
	}
	if err != nil {
		h.Log.Error("oauth token", "err", err)
		g.JSON(http.StatusInternalServerError, gin.H{"error": "server_error"})
		return
	}
	g.JSON(http.StatusOK, out)
}
