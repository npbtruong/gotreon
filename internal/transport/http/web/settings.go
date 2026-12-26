package web

import (
	"io"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/repository"
	"github.com/npbtruong/gotreon/internal/service"
	"github.com/npbtruong/gotreon/internal/transport/http/httpx"
	"github.com/npbtruong/gotreon/internal/transport/http/middleware"
)

func (h *Handler) settingsRoutes(me *gin.RouterGroup) {
	s := me.Group("/settings")
	own := middleware.Own(h.App)
	s.GET("", h.H(h.profileForm))
	s.POST("/profile", h.H(h.saveProfile))
	s.POST("/avatar", h.H(h.saveAvatar))
	s.GET("/security", h.H(h.security))
	s.POST("/password", own, h.H(h.savePassword))
	s.POST("/email", own, h.H(h.saveEmail))
	s.POST("/verify-email", h.H(h.resendVerification))
	s.POST("/sessions/:id/revoke", own, h.H(h.revokeSession))
	s.POST("/identities/:id/unlink", own, h.H(h.unlink))
	s.POST("/link/:provider", own, h.H(h.linkIdentity))
	s.GET("/2fa", own, h.H(h.totpSetup))
	s.POST("/2fa/enable", own, h.H(h.totpEnable))
	s.POST("/2fa/disable", own, h.H(h.totpDisable))
	s.GET("/notifications", h.H(h.notificationForm))
	s.POST("/notifications", h.H(h.saveNotifications))
	s.POST("/tours/:key", h.H(h.closeTour))
	s.GET("/privacy", h.H(h.privacy))
	s.POST("/privacy", h.H(h.savePrivacy))
	s.POST("/privacy/export", h.H(h.requestExport))
	s.GET("/privacy/export/:id", h.H(h.downloadExport))
	s.POST("/privacy/delete", own, h.H(h.requestDeletion))
	s.POST("/privacy/keep", h.H(h.cancelDeletion))
	s.POST("/deactivate", own, h.H(h.deactivate))
	s.GET("/billing", h.H(h.billing))
	s.POST("/billing/cards", h.H(h.addCard))
	s.POST("/billing/cards/:id/default", h.H(h.defaultCard))
	s.POST("/billing/cards/:id/delete", h.H(h.deleteCard))
	s.GET("/billing/:invoice", h.H(h.receipt))
	s.GET("/addresses", h.H(h.addresses))
	s.POST("/addresses", h.H(h.saveAddress))
	s.POST("/addresses/:id/delete", h.H(h.deleteAddress))
	s.GET("/memberships", h.H(h.memberships))
	s.GET("/memberships/:id", h.H(h.membership))
	s.POST("/memberships/:id", h.H(h.saveMembership))
	s.GET("/memberships/:id/renew", h.H(h.renewForm))
	s.POST("/memberships/:id/renew", h.H(h.renew))
	s.GET("/memberships/:id/cancel", h.H(h.cancelForm))
	s.POST("/memberships/:id/cancel", h.H(h.cancel))
	s.POST("/memberships/:id/stay", h.H(h.stay))
	s.POST("/memberships/:id/pause", h.H(h.pause))
	s.POST("/memberships/:id/resume", h.H(h.resume))
	s.GET("/referrals", h.H(h.referrals))

	support := me.Group("/support")
	support.GET("", h.H(h.tickets))
	support.POST("", h.H(h.openTicket))
	support.GET("/:id", h.H(h.ticket))
	support.POST("/:id", h.H(h.replyTicket))

	dev := me.Group("/developers", middleware.Flag(h.App, domain.FlagAPI))
	dev.GET("", h.H(h.developers))
	dev.POST("/tokens", h.H(h.createToken))
	dev.POST("/tokens/:id/revoke", h.H(h.revokeToken))
	dev.POST("/clients", h.H(h.createClient))
	dev.POST("/clients/:id/delete", h.H(h.deleteClient))
	me.GET("/oauth/authorize", middleware.Flag(h.App, domain.FlagAPI), h.H(h.consent))
	me.POST("/oauth/authorize", middleware.Flag(h.App, domain.FlagAPI), h.H(h.authorize))
}

// render draws a settings page inside the shared settings menu.
func settings(c *httpx.Context, section, title string, d httpx.Data) error {
	if d == nil {
		d = httpx.Data{}
	}
	d["Section"], d["Title"] = section, c.T(title)
	return c.Render("public/settings-"+section, d)
}

func (h *Handler) profileForm(c *httpx.Context) error { return settings(c, "profile", "Hồ sơ", nil) }

func (h *Handler) saveProfile(c *httpx.Context) error {
	in := service.ProfileInput{Name: c.Str("name"), Username: c.Str("username"), Bio: c.Str("bio"), Country: c.Str("country"), Locale: c.Str("locale"), Timezone: c.Str("timezone")}
	if err := h.Users.UpdateProfile(c.Ctx(), c.Me, in); err != nil {
		return err
	}
	return c.Done("Đã lưu hồ sơ", "/settings")
}

func (h *Handler) saveAvatar(c *httpx.Context) error {
	f, err := c.File("avatar")
	if err != nil {
		return err
	}
	m, err := h.Media.Upload(c.Ctx(), service.UploadInput{UserID: c.Me.ID, Header: f, Public: true, ImageOnly: true, MaxWidth: 400})
	if err != nil {
		return err
	}
	if err := h.Users.SetAvatar(c.Ctx(), c.Me, h.Media.URL(m)); err != nil {
		return err
	}
	return c.Done("Đã cập nhật ảnh đại diện", "/settings")
}

// --- Security -----------------------------------------------------------------------------------

func (h *Handler) security(c *httpx.Context) error {
	own := repository.Where("user_id = ?", c.Me.ID)
	sessions, err := h.Store.Sessions.List(c.Ctx(), own, repository.Order("last_seen_at DESC"))
	if err != nil {
		return err
	}
	ids, err := h.Store.Identities.List(c.Ctx(), own)
	if err != nil {
		return err
	}
	return settings(c, "security", "Bảo mật", httpx.Data{"Sessions": sessions, "Current": c.Session.ID, "Identities": ids, "Providers": h.Providers})
}

func (h *Handler) savePassword(c *httpx.Context) error {
	if err := h.Auth.ChangePassword(c.Ctx(), c.Me, c.PostForm("current"), c.PostForm("password"), c.Session.ID); err != nil {
		return err
	}
	return c.Done("Đã đổi mật khẩu và đăng xuất các thiết bị khác", "/settings/security")
}

func (h *Handler) saveEmail(c *httpx.Context) error {
	if err := h.Auth.RequestEmailChange(c.Ctx(), c.Me, c.PostForm("password"), c.Str("email")); err != nil {
		return err
	}
	return c.Done("Hãy mở email mới để xác nhận thay đổi", "/settings/security")
}

func (h *Handler) resendVerification(c *httpx.Context) error {
	if c.Me.IsVerified() {
		return c.Go("/settings/security")
	}
	if err := h.Auth.Limit(c.Ctx(), "verify:"+strconv.FormatInt(c.Me.ID, 10), 3, 3600e9); err != nil {
		return err
	}
	if err := h.Auth.SendVerification(c.Ctx(), c.Me); err != nil {
		return err
	}
	return c.Done("Đã gửi lại email xác minh", c.Referer("/settings/security"))
}

// revokeSession signs out one device, or every other device with id 0.
func (h *Handler) revokeSession(c *httpx.Context) error {
	if err := h.Auth.RevokeSessions(c.Ctx(), c.Me.ID, c.ID("id"), c.Session.ID); err != nil {
		return err
	}
	return c.Done("Đã đăng xuất thiết bị", "/settings/security")
}

func (h *Handler) unlink(c *httpx.Context) error {
	if err := h.Auth.UnlinkIdentity(c.Ctx(), c.Me, c.ID("id")); err != nil {
		return err
	}
	return c.Done("Đã huỷ liên kết", "/settings/security")
}

func (h *Handler) totpSetup(c *httpx.Context) error {
	if c.Me.TOTPEnabled {
		return c.Go("/settings/security")
	}
	secret, uri, err := h.Auth.BeginTOTP(c.Ctx(), c.Me)
	if err != nil {
		return err
	}
	return settings(c, "2fa", "Xác thực hai lớp", httpx.Data{"Secret": secret, "QR": qrDataURI(uri)})
}

func (h *Handler) totpEnable(c *httpx.Context) error {
	codes, err := h.Auth.EnableTOTP(c.Ctx(), c.Me, c.Str("code"))
	if err != nil {
		return err
	}
	return settings(c, "2fa", "Xác thực hai lớp", httpx.Data{"Codes": codes})
}

func (h *Handler) totpDisable(c *httpx.Context) error {
	if err := h.Auth.DisableTOTP(c.Ctx(), c.Me, c.PostForm("password")); err != nil {
		return err
	}
	return c.Done("Đã tắt xác thực hai lớp", "/settings/security")
}

// --- Notifications and privacy ----------------------------------------------------------------------

func (h *Handler) notificationForm(c *httpx.Context) error {
	return settings(c, "notifications", "Thông báo", httpx.Data{"Kinds": domain.NotificationKinds})
}

func (h *Handler) saveNotifications(c *httpx.Context) error {
	email, inApp := map[string]bool{}, map[string]bool{}
	for _, k := range c.Strs("email") {
		email[k] = true
	}
	for _, k := range c.Strs("app") {
		inApp[k] = true
	}
	if err := h.Users.UpdateNotifications(c.Ctx(), c.Me, email, inApp); err != nil {
		return err
	}
	return c.Done("Đã lưu cài đặt thông báo", "/settings/notifications")
}

// closeTour is called by the browser when a guided tour ends.
func (h *Handler) closeTour(c *httpx.Context) error {
	if err := h.Users.CloseTour(c.Ctx(), c.Me, c.Param("key")); err != nil {
		return err
	}
	c.Status(http.StatusNoContent)
	return nil
}

func (h *Handler) privacy(c *httpx.Context) error {
	blocks, err := h.Store.UserBlocks.List(c.Ctx(), repository.Where("blocker_id = ?", c.Me.ID), repository.With("Blocked"))
	if err != nil {
		return err
	}
	reqs, err := h.Store.PrivacyRequests.List(c.Ctx(), repository.Where("user_id = ?", c.Me.ID), repository.Order("id DESC"), repository.Limit(10))
	if err != nil {
		return err
	}
	return settings(c, "privacy", "Riêng tư", httpx.Data{"Blocks": blocks, "Requests": reqs})
}

func (h *Handler) savePrivacy(c *httpx.Context) error {
	in := service.PrivacyInput{ProfilePublic: c.On("profile_public"), ShowMemberships: c.On("show_memberships"), AllowMessages: c.On("allow_messages"), ShowAdult: c.On("show_adult")}
	if err := h.Users.UpdatePrivacy(c.Ctx(), c.Me, in); err != nil {
		return err
	}
	return c.Done("Đã lưu cài đặt riêng tư", "/settings/privacy")
}

func (h *Handler) requestExport(c *httpx.Context) error {
	if err := h.Users.RequestPrivacy(c.Ctx(), c.Me, "export", ""); err != nil {
		return err
	}
	return c.Done("Đang chuẩn bị dữ liệu. Chúng tôi sẽ báo khi có thể tải.", "/settings/privacy")
}

func (h *Handler) downloadExport(c *httpx.Context) error {
	r, err := h.Store.PrivacyRequests.First(c.Ctx(), repository.Where("id = ? AND user_id = ? AND kind = ? AND status = ?", c.ID("id"), c.Me.ID, "export", "done"))
	if err != nil {
		return err
	}
	f, err := h.Files.Open(r.FilePath)
	if err != nil {
		return domain.ErrNotFound
	}
	defer f.Close()
	c.Header("Content-Type", "application/zip")
	c.Header("Content-Disposition", `attachment; filename="gotreon-data.zip"`)
	_, err = io.Copy(c.Writer, f)
	return err
}

func (h *Handler) requestDeletion(c *httpx.Context) error {
	if err := h.Users.RequestPrivacy(c.Ctx(), c.Me, "delete", c.PostForm("password")); err != nil {
		return err
	}
	return c.Done("Tài khoản sẽ bị xoá sau 14 ngày. Bạn có thể đổi ý trước lúc đó.", "/settings/privacy")
}

func (h *Handler) cancelDeletion(c *httpx.Context) error {
	if err := h.Users.CancelDeletion(c.Ctx(), c.Me.ID); err != nil {
		return err
	}
	return c.Done("Đã huỷ yêu cầu xoá tài khoản", "/settings/privacy")
}

func (h *Handler) deactivate(c *httpx.Context) error {
	if err := h.Users.Deactivate(c.Ctx(), c.Me, c.PostForm("password")); err != nil {
		return err
	}
	c.SetCookie(middleware.SessionCookie, "", -1)
	return c.Done("Tài khoản đã tạm ngưng. Đăng nhập lại bất cứ lúc nào để mở.", "/")
}

// --- Billing --------------------------------------------------------------------------------------------

func (h *Handler) billing(c *httpx.Context) error {
	year := int(c.QInt("year"))
	list, err := h.Billing.History(c.Ctx(), c.Me.ID, year, c.Zone, c.PageNum())
	if err != nil {
		return err
	}
	d := httpx.Data{"Payments": list, "Year": year, "ThisYear": domain.Now().In(c.Zone).Year()}
	if err := h.paymentData(c, d); err != nil {
		return err
	}
	if d["Orders"], err = h.Checkouts.Unfinished(c.Ctx(), c.Me.ID); err != nil {
		return err
	}
	return settings(c, "billing", "Thanh toán", d)
}

func (h *Handler) addCard(c *httpx.Context) error {
	if _, err := h.newCard(c); err != nil {
		return err
	}
	return c.Done("Đã thêm thẻ", c.Referer("/settings/billing"))
}

func (h *Handler) defaultCard(c *httpx.Context) error {
	if err := h.Billing.SetDefaultMethod(c.Ctx(), c.Me.ID, c.ID("id")); err != nil {
		return err
	}
	return c.Done("Đã đổi thẻ mặc định", "/settings/billing")
}

func (h *Handler) deleteCard(c *httpx.Context) error {
	if err := h.Billing.RemoveMethod(c.Ctx(), c.Me.ID, c.ID("id")); err != nil {
		return err
	}
	return c.Done("Đã xoá thẻ", "/settings/billing")
}

func (h *Handler) receipt(c *httpx.Context) error {
	p, refunds, err := h.Billing.Receipt(c.Ctx(), c.Me.ID, c.Param("invoice"))
	if err != nil {
		return err
	}
	return c.Render("public/receipt", httpx.Data{"Title": c.T("Biên nhận") + " " + p.Invoice, "P": p, "Refunds": refunds})
}

func (h *Handler) addresses(c *httpx.Context) error {
	rows, err := h.Store.Addresses.List(c.Ctx(), repository.Where("user_id = ?", c.Me.ID), repository.Order("is_default DESC, id"))
	if err != nil {
		return err
	}
	return settings(c, "addresses", "Địa chỉ nhận hàng", httpx.Data{"Addresses": rows})
}

func (h *Handler) saveAddress(c *httpx.Context) error {
	if _, err := h.Users.SaveAddress(c.Ctx(), c.Me.ID, addressForm(c)); err != nil {
		return err
	}
	return c.Done("Đã lưu địa chỉ", "/settings/addresses")
}

func (h *Handler) deleteAddress(c *httpx.Context) error {
	if err := h.Users.DeleteAddress(c.Ctx(), c.Me.ID, c.ID("id")); err != nil {
		return err
	}
	return c.Done("Đã xoá địa chỉ", "/settings/addresses")
}

// --- Memberships ----------------------------------------------------------------------------------------

func (h *Handler) memberships(c *httpx.Context) error {
	rows, err := h.Memberships.Mine(c.Ctx(), c.Me.ID)
	if err != nil {
		return err
	}
	past, err := h.Store.Memberships.List(c.Ctx(), repository.Where("user_id = ? AND status = ?", c.Me.ID, domain.MemberEnded), repository.With("Creator"), repository.Order("ended_at DESC"), repository.Limit(20))
	if err != nil {
		return err
	}
	gifts, err := h.Store.Gifts.List(c.Ctx(), repository.Where("buyer_id = ? AND from_creator = ?", c.Me.ID, false), repository.With("Creator", "Tier"), repository.Order("id DESC"), repository.Limit(20))
	if err != nil {
		return err
	}
	return settings(c, "memberships", "Gói thành viên", httpx.Data{"Memberships": rows, "Past": past, "Gifts": gifts})
}

func (h *Handler) loadMembership(c *httpx.Context) (*domain.Membership, error) {
	return h.Memberships.Get(c.Ctx(), c.Me.ID, c.ID("id"))
}

func (h *Handler) membership(c *httpx.Context) error {
	m, err := h.loadMembership(c)
	if err != nil {
		return err
	}
	events, err := h.Memberships.History(c.Ctx(), m.ID)
	if err != nil {
		return err
	}
	d := httpx.Data{"M": m, "Events": events, "CanPay": m.CanPayNow(domain.Now()), "Providers": providers(h.Redirects)}
	if d["Methods"], err = h.Billing.Methods(c.Ctx(), c.Me.ID); err != nil {
		return err
	}
	if d["Addresses"], err = h.Store.Addresses.List(c.Ctx(), repository.Where("user_id = ?", c.Me.ID)); err != nil {
		return err
	}
	if m.PendingTierID != nil {
		if d["Pending"], err = h.Store.Tiers.Get(c.Ctx(), *m.PendingTierID); err != nil {
			return err
		}
	}
	if m.OwnTierID != nil {
		if d["Own"], err = h.Store.Tiers.Get(c.Ctx(), *m.OwnTierID); err != nil {
			return err
		}
	}
	return settings(c, "membership", "Gói thành viên", d)
}

func (h *Handler) saveMembership(c *httpx.Context) error {
	in := service.MembershipPrefs{EmailPosts: c.On("email_posts"), NotifyPosts: c.On("notify_posts"), MethodID: c.I64("method"), AddressID: c.I64("address")}
	if err := h.Memberships.UpdatePrefs(c.Ctx(), c.Me, c.ID("id"), in); err != nil {
		return err
	}
	return c.Done("Đã lưu thay đổi", "/settings/memberships/"+c.Param("id"))
}

func (h *Handler) cancelForm(c *httpx.Context) error {
	m, err := h.loadMembership(c)
	if err != nil {
		return err
	}
	offer, err := h.Promotions.Retention(c.Ctx(), m.CreatorID, c.Me.ID)
	if err != nil {
		return err
	}
	tiers, err := h.Tiers.List(c.Ctx(), m.CreatorID, true)
	if err != nil {
		return err
	}
	var cheaper *domain.Tier
	for i := range tiers {
		if m.Tier != nil && tiers[i].PriceMinor < m.Tier.PriceMinor && (cheaper == nil || tiers[i].PriceMinor > cheaper.PriceMinor) {
			cheaper = &tiers[i]
		}
	}
	return settings(c, "cancel", "Huỷ gia hạn", httpx.Data{"M": m, "Offer": offer, "Cheaper": cheaper})
}

func (h *Handler) cancel(c *httpx.Context) error {
	if err := h.Memberships.Cancel(c.Ctx(), c.Me, c.ID("id"), c.Str("reason"), c.Str("comment")); err != nil {
		return err
	}
	return c.Done("Đã huỷ gia hạn. Bạn vẫn xem được nội dung đến hết kỳ đã trả.", "/settings/memberships/"+c.Param("id"))
}

func (h *Handler) stay(c *httpx.Context) error {
	if err := h.Memberships.AcceptRetention(c.Ctx(), c.Me, c.ID("id")); err != nil {
		return err
	}
	return c.Done("Cảm ơn bạn đã ở lại! Ưu đãi áp dụng từ kỳ tới.", "/settings/memberships/"+c.Param("id"))
}

func (h *Handler) pause(c *httpx.Context) error {
	if err := h.Memberships.Pause(c.Ctx(), c.Me.ID, c.ID("id"), c.Num("months")); err != nil {
		return err
	}
	return c.Done("Đã tạm dừng gói thành viên", "/settings/memberships/"+c.Param("id"))
}

func (h *Handler) resume(c *httpx.Context) error {
	if err := h.Memberships.Resume(c.Ctx(), c.Me.ID, c.ID("id")); err != nil {
		return err
	}
	return c.Done("Gói thành viên đã tiếp tục", "/settings/memberships/"+c.Param("id"))
}

func (h *Handler) referrals(c *httpx.Context) error {
	rows, err := h.Store.Referrals.List(c.Ctx(), repository.Where("referrer_id = ?", c.Me.ID), repository.With("User"), repository.Order("id DESC"))
	if err != nil {
		return err
	}
	return settings(c, "referrals", "Giới thiệu nhà sáng tạo", httpx.Data{"Referrals": rows, "Link": h.Config.BaseURL + "/r/" + c.Me.Username,
		"Bonus": int64(h.Platform.Int(c.Ctx(), "referral_bonus")), "Threshold": int64(h.Platform.Int(c.Ctx(), "referral_threshold"))})
}
