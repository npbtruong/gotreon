package web

import (
	"encoding/base64"
	"html/template"
	"net/url"
	"strconv"
	"strings"

	qrcode "github.com/skip2/go-qrcode"

	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/repository"
	"github.com/npbtruong/gotreon/internal/service"
	"github.com/npbtruong/gotreon/internal/transport/http/httpx"
)

func qrDataURI(text string) template.URL {
	png, err := qrcode.Encode(text, qrcode.Medium, 220)
	if err != nil {
		return ""
	}
	return template.URL("data:image/png;base64," + base64.StdEncoding.EncodeToString(png))
}

// --- Help centre ---------------------------------------------------------------------------

func (h *Handler) help(c *httpx.Context) error {
	rows, err := h.Support.Articles(c.Ctx(), "help", c.Q("q"), 200)
	if err != nil {
		return err
	}
	type section struct {
		Name  string
		Items []domain.Article
	}
	out := []section{}
	for _, a := range rows {
		i := 0
		for i < len(out) && out[i].Name != a.Section {
			i++
		}
		if i == len(out) {
			out = append(out, section{Name: a.Section})
		}
		out[i].Items = append(out[i].Items, a)
	}
	return c.Render("public/help", httpx.Data{"Title": c.T("Trợ giúp"), "Sections": out, "Q": c.Q("q")})
}

func (h *Handler) article(kind string) httpx.Handler {
	return func(c *httpx.Context) error {
		a, err := h.Support.Article(c.Ctx(), kind, c.Param("slug"))
		if err != nil {
			return err
		}
		return c.Render("public/article", httpx.Data{"Title": a.Title, "Article": a, "Description": a.Excerpt})
	}
}

func (h *Handler) page(slug string) httpx.Handler {
	return func(c *httpx.Context) error {
		a, err := h.Support.Article(c.Ctx(), "page", slug)
		if err != nil {
			return err
		}
		return c.Render("public/article", httpx.Data{"Title": a.Title, "Article": a, "Description": a.Excerpt})
	}
}

func (h *Handler) news(c *httpx.Context) error {
	rows, err := h.Support.Articles(c.Ctx(), "news", "", 50)
	if err != nil {
		return err
	}
	return c.Render("public/news", httpx.Data{"Title": c.T("Tin tức"), "Articles": rows})
}

func (h *Handler) feedback(c *httpx.Context) error {
	if err := h.Auth.Limit(c.Ctx(), "feedback:"+c.Client().Network()+c.Param("slug"), 1, 24*3600e9); err != nil {
		return err
	}
	if err := h.Support.Feedback(c.Ctx(), c.Param("slug"), c.Str("helpful") == "yes"); err != nil {
		return err
	}
	return c.Done("Cảm ơn góp ý của bạn", "/help/"+c.Param("slug"))
}

// --- Tickets ------------------------------------------------------------------------------------

func (h *Handler) tickets(c *httpx.Context) error {
	rows, err := h.Support.Mine(c.Ctx(), c.Me.ID)
	if err != nil {
		return err
	}
	return c.Render("public/support", httpx.Data{"Title": c.T("Yêu cầu hỗ trợ"), "Tickets": rows, "Invoice": c.Q("invoice"), "Category": c.Q("category")})
}

func (h *Handler) openTicket(c *httpx.Context) error {
	t, err := h.Support.Open(c.Ctx(), c.Me, c.Str("category"), c.Str("subject"), c.Str("body"), c.Str("invoice"))
	if err != nil {
		return err
	}
	return c.Done("Đã gửi yêu cầu. Chúng tôi sẽ trả lời sớm.", "/support/"+strconv.FormatInt(t.ID, 10))
}

func (h *Handler) ticket(c *httpx.Context) error {
	t, err := h.Support.Get(c.Ctx(), c.ID("id"), c.Me.ID)
	if err != nil {
		return err
	}
	return c.Render("public/ticket", httpx.Data{"Title": t.Subject, "Ticket": t})
}

func (h *Handler) replyTicket(c *httpx.Context) error {
	t, err := h.Support.Get(c.Ctx(), c.ID("id"), c.Me.ID)
	if err != nil {
		return err
	}
	if c.On("close") {
		if err := h.Support.SetStatus(c.Ctx(), t.ID, domain.TicketClosed, t.Priority, nil); err != nil {
			return err
		}
		return c.Done("Đã đóng yêu cầu", "/support/"+c.Param("id"))
	}
	if err := h.Support.Reply(c.Ctx(), c.Me, t, c.Str("body"), false, false); err != nil {
		return err
	}
	return c.Done("Đã gửi trả lời", "/support/"+c.Param("id"))
}

// --- Developer portal -------------------------------------------------------------------------------

func (h *Handler) developerPage(c *httpx.Context, d httpx.Data) error {
	own := repository.Where("user_id = ?", c.Me.ID)
	var err error
	if d["Tokens"], err = h.Store.APITokens.List(c.Ctx(), own, repository.Where("revoked_at IS NULL"), repository.With("Client"), repository.Order("id DESC")); err != nil {
		return err
	}
	if d["Clients"], err = h.Store.OAuthClients.List(c.Ctx(), own, repository.Order("id DESC")); err != nil {
		return err
	}
	d["Title"] = c.T("Nhà phát triển")
	return c.Render("public/developers", d)
}

func (h *Handler) developers(c *httpx.Context) error { return h.developerPage(c, httpx.Data{}) }

func (h *Handler) createToken(c *httpx.Context) error {
	raw, err := h.Developer.CreateToken(c.Ctx(), c.Me.ID, c.Str("name"), c.Strs("scopes"))
	if err != nil {
		return err
	}
	return h.developerPage(c, httpx.Data{"NewToken": raw}) // shown once, never stored
}

func (h *Handler) revokeToken(c *httpx.Context) error {
	if err := h.Developer.RevokeToken(c.Ctx(), c.Me.ID, c.ID("id")); err != nil {
		return err
	}
	return c.Done("Đã thu hồi token", "/developers")
}

func (h *Handler) createClient(c *httpx.Context) error {
	client, secret, err := h.Developer.CreateClient(c.Ctx(), c.Me.ID, c.Str("name"), c.Str("description"), strings.Fields(c.Str("redirect_uris")))
	if err != nil {
		return err
	}
	return h.developerPage(c, httpx.Data{"NewClient": client, "NewSecret": secret})
}

func (h *Handler) deleteClient(c *httpx.Context) error {
	if err := h.Developer.DeleteClient(c.Ctx(), c.Me.ID, c.ID("id")); err != nil {
		return err
	}
	return c.Done("Đã xoá ứng dụng", "/developers")
}

// consent is the "allow this app" screen of the OAuth flow.
func (h *Handler) consent(c *httpx.Context) error {
	client, err := h.Developer.Client(c.Ctx(), c.Q("client_id"), c.Q("redirect_uri"))
	if err != nil {
		return err
	}
	scopes := service.CleanScopes(strings.Fields(c.Q("scope")))
	if c.Q("response_type") != "code" || len(scopes) == 0 {
		return domain.Invalid("Yêu cầu cấp quyền không hợp lệ")
	}
	if m := c.Q("code_challenge_method"); c.Q("code_challenge") != "" && m != "S256" {
		return domain.Invalid("Chỉ hỗ trợ PKCE S256")
	}
	return c.Render("auth/consent", httpx.Data{"Title": c.T("Cấp quyền ứng dụng"), "Client": client, "Scopes": scopes, "Redirect": c.Q("redirect_uri"), "State": c.Q("state"), "Challenge": c.Q("code_challenge")})
}

func (h *Handler) authorize(c *httpx.Context) error {
	redirect := c.Str("redirect_uri")
	client, err := h.Developer.Client(c.Ctx(), c.Str("client_id"), redirect)
	if err != nil {
		return err
	}
	to, err := url.Parse(redirect)
	if err != nil {
		return domain.Invalid("Redirect URI không khớp với ứng dụng")
	}
	q := to.Query()
	if c.Str("decision") == "allow" {
		code, err := h.Developer.Authorize(c.Ctx(), client, c.Me.ID, c.Strs("scopes"), redirect, c.Str("code_challenge"))
		if err != nil {
			return err
		}
		q.Set("code", code)
	} else {
		q.Set("error", "access_denied")
	}
	if s := c.Str("state"); s != "" {
		q.Set("state", s)
	}
	to.RawQuery = q.Encode()
	c.Redirect(303, to.String())
	return nil
}
