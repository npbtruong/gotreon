package web

import (
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/platform/security"
	"github.com/npbtruong/gotreon/internal/service"
	"github.com/npbtruong/gotreon/internal/transport/http/httpx"
	"github.com/npbtruong/gotreon/internal/transport/http/middleware"
)

const (
	pendingCookie  = "gt_2fa"
	oauthCookie    = "gt_oauth"
	referralCookie = "gt_ref"
)

func (h *Handler) authRoutes(r *gin.Engine) {
	r.GET("/login", h.H(h.loginForm))
	r.POST("/login", h.H(h.login))
	r.GET("/login/verify", h.H(h.totpForm))
	r.POST("/login/verify", h.H(h.totp))
	r.POST("/login/magic", h.H(h.sendMagic))
	r.GET("/register", h.H(h.registerForm))
	r.POST("/register", h.H(h.register))
	r.POST("/logout", h.H(h.logout))
	r.GET("/forgot-password", h.H(h.forgotForm))
	r.POST("/forgot-password", h.H(h.forgot))
	r.GET("/reset-password", h.H(h.resetForm))
	r.POST("/reset-password", h.H(h.reset))
	r.GET("/auth/verify", h.H(h.verifyEmail))
	r.GET("/auth/magic", h.H(h.magicForm))
	r.POST("/auth/magic", h.H(h.magic))
	r.GET("/auth/change-email", h.H(h.changeEmail))
	r.GET("/auth/:provider", h.H(h.oauthStart))
	r.GET("/auth/:provider/callback", h.H(h.oauthCallback))
	r.GET("/r/:username", h.H(h.referral))
}

func (h *Handler) authData(c *httpx.Context, title string) httpx.Data {
	return httpx.Data{"Title": c.T(title), "Next": httpx.SafePath(c.Q("next"), ""), "Providers": h.Providers, "Email": c.Q("email")}
}

// signIn finishes every login path: password, link, provider.
func (h *Handler) signIn(c *httpx.Context, u *domain.User, next string) error {
	raw, err := h.Auth.StartSession(c.Ctx(), u, c.Client(), nil)
	if err != nil {
		return err
	}
	c.SetCookie(middleware.SessionCookie, raw, int(h.Config.SessionTTL.Seconds()))
	c.SetCookie(pendingCookie, "", -1)
	return c.Go(httpx.SafePath(next, "/home"))
}

// challenge asks for the second factor, or signs in directly.
func (h *Handler) challenge(c *httpx.Context, u *domain.User, need bool, next string) error {
	if !need {
		return h.signIn(c, u, next)
	}
	id := strconv.FormatInt(u.ID, 10)
	c.SetCookie(pendingCookie, id+"|"+h.Keys.Sign("2fa:"+id, 10*time.Minute), 600)
	return c.Go("/login/verify?next=" + url.QueryEscape(next))
}

func (h *Handler) loginForm(c *httpx.Context) error {
	if c.Me != nil {
		return c.Go("/home")
	}
	return c.Render("auth/login", h.authData(c, "Đăng nhập"))
}

func (h *Handler) login(c *httpx.Context) error {
	u, need, err := h.Auth.Login(c.Ctx(), c.Str("email"), c.PostForm("password"), c.Client())
	if err != nil {
		return err
	}
	return h.challenge(c, u, need, c.Str("next"))
}

func (h *Handler) pending(c *httpx.Context) (*domain.User, error) {
	v, _ := c.Cookie(pendingCookie)
	id, sig, _ := strings.Cut(v, "|")
	if id == "" || !h.Keys.Verify("2fa:"+id, sig) {
		return nil, domain.ErrUnauthorized
	}
	n, _ := strconv.ParseInt(id, 10, 64)
	return h.Store.Users.Get(c.Ctx(), n)
}

func (h *Handler) totpForm(c *httpx.Context) error {
	if _, err := h.pending(c); err != nil {
		return err
	}
	return c.Render("auth/totp", h.authData(c, "Xác thực hai lớp"))
}

func (h *Handler) totp(c *httpx.Context) error {
	u, err := h.pending(c)
	if err != nil {
		return err
	}
	if err := h.Auth.CheckTOTP(c.Ctx(), u, c.Str("code")); err != nil {
		return err
	}
	return h.signIn(c, u, c.Str("next"))
}

func (h *Handler) sendMagic(c *httpx.Context) error {
	if err := h.Auth.SendLoginEmail(c.Ctx(), c.Str("email"), domain.TokenMagicLink, c.Client()); err != nil {
		return err
	}
	return c.Done("Nếu email có trong hệ thống, liên kết đăng nhập đã được gửi.", "/login")
}

func (h *Handler) registerForm(c *httpx.Context) error {
	if c.Me != nil {
		return c.Go("/home")
	}
	return c.Render("auth/register", h.authData(c, "Tạo tài khoản"))
}

func (h *Handler) register(c *httpx.Context) error {
	if err := h.Auth.Limit(c.Ctx(), "register:"+c.Client().Network(), 10, time.Hour); err != nil {
		return err
	}
	if h.Config.Demo {
		if err := h.Auth.Limit(c.Ctx(), "register", 300, 24*time.Hour); err != nil { // many addresses together
			return err
		}
		if domain.IsSample(c.Str("email")) {
			return domain.InvalidField("email", "Địa chỉ này dành cho tài khoản mẫu")
		}
	}
	if !c.On("terms") {
		return domain.InvalidField("terms", "Bạn cần đồng ý với điều khoản sử dụng")
	}
	ref, _ := c.Cookie(referralCookie)
	u, err := h.Auth.Register(c.Ctx(), service.RegisterInput{Name: c.Str("name"), Email: c.Str("email"), Password: c.PostForm("password"), Locale: c.Locale, Referral: ref})
	if err != nil {
		return err
	}
	c.Flash("success", "Chào mừng bạn! Hãy kiểm tra email để xác minh tài khoản.")
	return h.signIn(c, u, c.Str("next"))
}

func (h *Handler) logout(c *httpx.Context) error {
	if raw, err := c.Cookie(middleware.SessionCookie); err == nil {
		if err := h.Auth.Logout(c.Ctx(), raw); err != nil {
			return err
		}
	}
	c.SetCookie(middleware.SessionCookie, "", -1)
	return c.Go("/")
}

func (h *Handler) forgotForm(c *httpx.Context) error {
	return c.Render("auth/forgot", h.authData(c, "Quên mật khẩu"))
}

func (h *Handler) forgot(c *httpx.Context) error {
	if err := h.Auth.SendLoginEmail(c.Ctx(), c.Str("email"), domain.TokenResetPassword, c.Client()); err != nil {
		return err
	}
	return c.Done("Nếu email có trong hệ thống, hướng dẫn đặt lại mật khẩu đã được gửi.", "/login")
}

func (h *Handler) resetForm(c *httpx.Context) error {
	d := h.authData(c, "Đặt lại mật khẩu")
	d["Token"] = c.Q("token")
	return c.Render("auth/reset", d)
}

func (h *Handler) reset(c *httpx.Context) error {
	if err := h.Auth.ResetPassword(c.Ctx(), c.Str("token"), c.PostForm("password")); err != nil {
		return err
	}
	return c.Done("Mật khẩu đã được đổi. Hãy đăng nhập lại.", "/login")
}

func (h *Handler) verifyEmail(c *httpx.Context) error {
	if c.Me == nil {
		return c.Go("/login?next=" + url.QueryEscape("/auth/verify?token="+url.QueryEscape(c.Q("token"))))
	}
	if err := h.Auth.VerifyEmail(c.Ctx(), c.Me, c.Q("token")); err != nil {
		return err
	}
	return c.Done("Email đã được xác minh", "/home")
}

// magicForm asks for a click before using the link: mail scanners open links and
// would otherwise burn the one-time token.
func (h *Handler) magicForm(c *httpx.Context) error {
	d := h.authData(c, "Đăng nhập")
	d["Token"] = c.Q("token")
	return c.Render("auth/magic", d)
}

func (h *Handler) magic(c *httpx.Context) error {
	u, err := h.Auth.MagicLogin(c.Ctx(), c.Str("token"))
	if err != nil {
		return err
	}
	return h.challenge(c, u, u.TOTPEnabled, "/home")
}

func (h *Handler) changeEmail(c *httpx.Context) error {
	if err := h.Auth.ConfirmEmailChange(c.Ctx(), c.Q("token")); err != nil {
		return err
	}
	return c.Done("Email mới đã được xác nhận", "/settings/security")
}

func (h *Handler) referral(c *httpx.Context) error {
	c.SetCookie(referralCookie, c.Param("username"), 30*24*3600)
	return c.Go("/register")
}

// --- Social login -----------------------------------------------------------------------------

func (h *Handler) oauthStart(c *httpx.Context) error {
	return h.toProvider(c, httpx.SafePath(c.Q("next"), "/home"), false)
}

// linkIdentity adds a login provider to the signed-in account. It needs a form post
// and the password: a link from another site must not attach a stranger's login.
func (h *Handler) linkIdentity(c *httpx.Context) error {
	if err := h.Auth.Reauthenticate(c.Ctx(), c.Me, c.PostForm("password")); err != nil {
		return err
	}
	return h.toProvider(c, "/settings/security", true)
}

func linkKey(state string, userID int64) string {
	return "link:" + state + ":" + strconv.FormatInt(userID, 10)
}

func (h *Handler) toProvider(c *httpx.Context, next string, link bool) error {
	p, err := h.Auth.Provider(c.Param("provider"))
	if err != nil {
		return err
	}
	state, verifier, proof := security.Token(16), security.Token(32), ""
	if link {
		proof = h.Keys.Sign(linkKey(state, c.Me.ID), 10*time.Minute)
	}
	c.SetCookie(oauthCookie, strings.Join([]string{state, verifier, url.QueryEscape(next), url.QueryEscape(proof)}, "|"), 600)
	return c.Leave(p.AuthURL(state, verifier))
}

func (h *Handler) oauthCallback(c *httpx.Context) error {
	v, _ := c.Cookie(oauthCookie)
	c.SetCookie(oauthCookie, "", -1)
	parts := strings.SplitN(v, "|", 4)
	if len(parts) != 4 || parts[0] == "" || parts[0] != c.Q("state") {
		c.Flash("error", "Phiên đăng nhập đã hết hạn, vui lòng thử lại")
		return c.Go("/login")
	}
	p, err := h.Auth.Provider(c.Param("provider"))
	if err != nil {
		return err
	}
	profile, err := p.Exchange(c.Ctx(), c.Q("code"), parts[1])
	if err != nil {
		h.Log.Warn("oauth exchange", "provider", p.Key, "err", err)
		c.Flash("error", "Không đăng nhập được bằng dịch vụ này")
		return c.Go("/login")
	}
	var link *domain.User // set only when this account asked for it
	if proof, _ := url.QueryUnescape(parts[3]); proof != "" {
		if c.Me == nil || !h.Keys.Verify(linkKey(parts[0], c.Me.ID), proof) {
			return domain.ErrUnauthorized
		}
		link = c.Me
	}
	ref, _ := c.Cookie(referralCookie)
	u, err := h.Auth.SocialLogin(c.Ctx(), c.Param("provider"), profile, link, c.Locale, ref)
	if err != nil {
		return err
	}
	if link != nil {
		return c.Done("Đã liên kết tài khoản", "/settings/security")
	}
	next, _ := url.QueryUnescape(parts[2])
	return h.challenge(c, u, u.TOTPEnabled, next)
}
