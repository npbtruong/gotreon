package studio

import (
	"net/url"
	"strconv"

	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/repository"
	"github.com/npbtruong/gotreon/internal/service"
	"github.com/npbtruong/gotreon/internal/transport/http/httpx"
)

func (h *Handler) comments(c *httpx.Context) error {
	status := c.Q("status")
	list, err := h.Comments.Inbox(c.Ctx(), c.Creator.ID, status, c.PageNum())
	if err != nil {
		return err
	}
	bans, err := h.Store.ChatBans.List(c.Ctx(), repository.Where("creator_id = ?", c.Creator.ID), repository.With("User"), repository.Order("id DESC"))
	if err != nil {
		return err
	}
	return render(c, "comments", "Bình luận", httpx.Data{"Comments": list, "Status": status, "Bans": bans})
}

func (h *Handler) commentModerate(c *httpx.Context) error {
	if _, err := h.Comments.Moderate(c.Ctx(), c.Me, c.ID("id"), c.Param("action")); err != nil {
		return err
	}
	return c.Done("Đã cập nhật bình luận", c.Referer("/studio/comments"))
}

func (h *Handler) ban(c *httpx.Context) error {
	if err := h.Moderation.Ban(c.Ctx(), c.Creator.ID, c.I64("user"), c.Num("days"), c.Str("reason")); err != nil {
		return err
	}
	return c.Done("Đã cấm người dùng bình luận và chat", c.Referer("/studio/comments"))
}

func (h *Handler) unban(c *httpx.Context) error {
	if err := h.Moderation.Unban(c.Ctx(), c.Creator.ID, c.ID("user")); err != nil {
		return err
	}
	return c.Done("Đã bỏ cấm", "/studio/comments")
}

// --- Messages -------------------------------------------------------------------------------

func (h *Handler) inboxData(c *httpx.Context) (httpx.Data, error) {
	list, err := h.Messages.Inbox(c.Ctx(), 0, c.Creator.ID, c.Q("q"), c.PageNum())
	if err != nil {
		return nil, err
	}
	tiers, err := h.Tiers.List(c.Ctx(), c.Creator.ID, false)
	if err != nil {
		return nil, err
	}
	sent, err := h.Store.Broadcasts.List(c.Ctx(), repository.Where("creator_id = ?", c.Creator.ID), repository.Order("id DESC"), repository.Limit(10))
	return httpx.Data{"Inbox": list, "Tiers": tiers, "Broadcasts": sent, "Q": c.Q("q"), "Side": "creator"}, err
}

func (h *Handler) messages(c *httpx.Context) error {
	d, err := h.inboxData(c)
	if err != nil {
		return err
	}
	return render(c, "messages", "Tin nhắn", d)
}

func (h *Handler) conversation(c *httpx.Context) error {
	d, err := h.inboxData(c)
	if err != nil {
		return err
	}
	conv, rows, err := h.Messages.Open(c.Ctx(), c.ID("id"), 0, c.Creator.ID, 0)
	if err != nil {
		return err
	}
	d["Conv"], d["Messages"], d["Stream"] = conv, rows, "conversation="+c.Param("id")
	m, err := h.Memberships.Find(c.Ctx(), conv.UserID, c.Creator.ID)
	if err != nil {
		return err
	}
	if m != nil {
		d["Member"] = m
	}
	return render(c, "messages", "Tin nhắn", d)
}

func (h *Handler) newMessages(c *httpx.Context) error {
	_, rows, err := h.Messages.Open(c.Ctx(), c.ID("id"), 0, c.Creator.ID, c.QInt("after"))
	if err != nil {
		return err
	}
	return c.Partial("messages-new", httpx.Data{"Messages": rows, "After": c.QInt("after"), "Side": "creator", "Me": c.Me})
}

func (h *Handler) reply(c *httpx.Context) error {
	conv, _, err := h.Messages.Open(c.Ctx(), c.ID("id"), 0, c.Creator.ID, 0)
	if err != nil {
		return err
	}
	if _, err := h.Messages.Send(c.Ctx(), conv, c.Me, service.MessageInput{Body: c.Str("body"), MediaID: c.Str("media"), FromCreator: true}); err != nil {
		return err
	}
	if c.IsFragment() {
		c.Status(204)
		return nil
	}
	return c.Go("/studio/messages/" + strconv.FormatInt(conv.ID, 10))
}

func (h *Handler) startConversation(c *httpx.Context) error {
	m, err := h.Memberships.Find(c.Ctx(), c.ID("user"), c.Creator.ID)
	if err != nil {
		return err
	}
	if m == nil {
		return domain.Invalid("Chỉ có thể nhắn cho người đã tham gia trang")
	}
	conv, err := h.Messages.Start(c.Ctx(), c.Creator.ID, m.UserID)
	if err != nil {
		return err
	}
	return c.Go("/studio/messages/" + strconv.FormatInt(conv.ID, 10))
}

func (h *Handler) broadcast(c *httpx.Context) error {
	b, err := h.Messages.Broadcast(c.Ctx(), c.Creator, c.Me, c.Str("audience"), c.I64("tier"), c.Str("body"))
	if err != nil {
		return err
	}
	return c.Done(h.I18n.Format(c.Locale, "Đã gửi tới {n} thành viên", map[string]string{"n": strconv.FormatInt(b.Recipients, 10)}), "/studio/messages")
}

// --- Chat rooms ---------------------------------------------------------------------------------

func (h *Handler) chats(c *httpx.Context) error {
	rows, err := h.Store.Chats.List(c.Ctx(), repository.Where("creator_id = ?", c.Creator.ID), repository.With("Tiers"), repository.Order("archived, position, id"))
	if err != nil {
		return err
	}
	tiers, err := h.Tiers.List(c.Ctx(), c.Creator.ID, false)
	if err != nil {
		return err
	}
	return render(c, "chats", "Phòng chat", httpx.Data{"Chats": rows, "Tiers": tiers})
}

func (h *Handler) chatSave(c *httpx.Context) error {
	chat := &domain.Chat{Name: c.Str("name"), Description: c.Str("description"), Access: c.Str("access"), SlowMode: c.Num("slow_mode"), ReadOnly: c.On("read_only"), Archived: c.On("archived")}
	chat.ID = c.I64("id")
	if err := h.Chats.Save(c.Ctx(), c.Creator.ID, chat, c.IDs("tiers")); err != nil {
		return err
	}
	return c.Done("Đã lưu phòng chat", "/studio/chats")
}

// --- Audience --------------------------------------------------------------------------------------

func (h *Handler) audienceFilter(c *httpx.Context) (f repository.AudienceFilter, err error) {
	if err = c.ShouldBindQuery(&f); err != nil {
		return f, domain.Invalid("Bộ lọc không hợp lệ")
	}
	f.Zone = c.Zone
	f.MinLifetime, err = domain.ParseMoney(c.Q("min"), c.Creator.Currency)
	if err != nil {
		return f, domain.InvalidField("min", err.Error())
	}
	return f, nil
}

func (h *Handler) audience(c *httpx.Context) error {
	ctx := c.Ctx()
	f, err := h.audienceFilter(c)
	if err != nil {
		return err
	}
	list, err := h.Memberships.Audience(ctx, c.Creator.ID, f, c.PageNum(), 25)
	if err != nil {
		return err
	}
	d := httpx.Data{"Members": list, "F": f}
	if d["Tiers"], err = h.Tiers.List(ctx, c.Creator.ID, false); err != nil {
		return err
	}
	if d["States"], err = h.Store.MemberStates(ctx, c.Creator.ID); err != nil {
		return err
	}
	if d["Segments"], err = h.Store.Segments.List(ctx, repository.Where("creator_id = ?", c.Creator.ID), repository.Order("name")); err != nil {
		return err
	}
	q := url.Values{}
	for k, v := range c.Request.URL.Query() {
		if k != "page" && len(v) > 0 && v[0] != "" {
			q[k] = v
		}
	}
	d["Filter"] = q.Encode()
	return render(c, "audience", "Thành viên", d)
}

func (h *Handler) audienceCSV(c *httpx.Context) error {
	f, err := h.audienceFilter(c)
	if err != nil {
		return err
	}
	rows, err := h.Store.AudienceAll(c.Ctx(), c.Creator.ID, f)
	if err != nil {
		return err
	}
	out := make([][]string, 0, len(rows))
	for _, m := range rows {
		tier, next := "", ""
		if m.Tier != nil {
			tier = m.Tier.Name
		}
		if m.PeriodEnd != nil {
			next = c.When(*m.PeriodEnd, "2006-01-02")
		}
		out = append(out, []string{m.User.DisplayName, m.User.Email, tier, string(m.Kind), string(m.Status), string(m.Cadence), domain.MoneyInput(m.PriceMinor, c.Creator.Currency),
			domain.MoneyInput(m.Supported, c.Creator.Currency), c.Creator.Currency, c.When(m.JoinedAt, "2006-01-02"), next, strconv.FormatBool(m.CancelAtEnd)})
	}
	return c.CSV("members-"+c.Creator.Slug, []string{"Tên", "Email", "Hạng", "Loại", "Trạng thái", "Chu kỳ", "Giá", "Tổng đã ủng hộ", "Tiền tệ", "Ngày tham gia", "Kỳ tới", "Đã huỷ gia hạn"}, out)
}

func (h *Handler) member(c *httpx.Context) error {
	m, pays, events, err := h.Memberships.Member(c.Ctx(), c.Creator.ID, c.ID("id"))
	if err != nil {
		return err
	}
	benefits, err := h.Store.Deliveries.List(c.Ctx(), repository.Where("membership_id = ?", m.ID), repository.Order("id DESC"), repository.Limit(24))
	if err != nil {
		return err
	}
	all, err := h.Tiers.Benefits(c.Ctx(), c.Creator.ID)
	if err != nil {
		return err
	}
	names := map[int64]string{}
	for _, b := range all {
		names[b.ID] = b.Title
	}
	d := httpx.Data{"M": m, "Payments": pays, "Events": events, "Deliveries": benefits, "BenefitNames": names}
	d["Section"], d["Title"] = "audience", m.User.DisplayName
	return c.Render("studio/member", d)
}

func (h *Handler) memberNote(c *httpx.Context) error {
	if err := h.Memberships.SetNote(c.Ctx(), c.Creator.ID, c.ID("id"), c.Str("note")); err != nil {
		return err
	}
	return c.Done("Đã lưu ghi chú", "/studio/audience/"+c.Param("id"))
}

func (h *Handler) memberBlock(c *httpx.Context) error {
	block := c.On("block")
	if err := h.Memberships.SetBlocked(c.Ctx(), c.Creator.ID, c.ID("id"), block); err != nil {
		return err
	}
	if block {
		return c.Done("Đã chặn thành viên. Gói trả phí sẽ không gia hạn nữa.", "/studio/audience/"+c.Param("id"))
	}
	return c.Done("Đã bỏ chặn thành viên", "/studio/audience/"+c.Param("id"))
}

func (h *Handler) segmentSave(c *httpx.Context) error {
	if err := h.Memberships.SaveSegment(c.Ctx(), c.Creator.ID, c.Str("name"), c.Str("query")); err != nil {
		return err
	}
	return c.Done("Đã lưu phân khúc", "/studio/audience?"+c.Str("query"))
}

func (h *Handler) segmentDelete(c *httpx.Context) error {
	if err := h.Memberships.DeleteSegment(c.Ctx(), c.Creator.ID, c.ID("id")); err != nil {
		return err
	}
	return c.Done("Đã xoá phân khúc", "/studio/audience")
}

// --- Benefit deliveries --------------------------------------------------------------------------------

func (h *Handler) deliveryData(c *httpx.Context) (httpx.Data, []repository.Eligibility, error) {
	all, err := h.Tiers.Benefits(c.Ctx(), c.Creator.ID)
	if err != nil {
		return nil, nil, err
	}
	benefits, picked := []domain.Benefit{}, domain.Benefit{}
	for _, b := range all {
		if !b.Deliverable {
			continue
		}
		benefits = append(benefits, b)
		if b.ID == c.QInt("benefit") || picked.ID == 0 {
			picked = b
		}
	}
	period := c.Q("period")
	if period == "" {
		period = domain.MonthOf(domain.Now())
	}
	d := httpx.Data{"Benefits": benefits, "Benefit": picked, "Period": period}
	rows := []repository.Eligibility{}
	if picked.ID != 0 {
		if rows, err = h.Tiers.Eligible(c.Ctx(), c.Creator.ID, picked.ID, period); err != nil {
			return nil, nil, err
		}
	}
	done := 0
	for _, r := range rows {
		if r.Delivered {
			done++
		}
	}
	d["Rows"], d["DoneCount"] = rows, done
	return d, rows, nil
}

func (h *Handler) deliveries(c *httpx.Context) error {
	d, _, err := h.deliveryData(c)
	if err != nil {
		return err
	}
	return render(c, "deliveries", "Giao quyền lợi", d)
}

func (h *Handler) deliveriesCSV(c *httpx.Context) error {
	d, rows, err := h.deliveryData(c)
	if err != nil {
		return err
	}
	out := make([][]string, 0, len(rows))
	for _, r := range rows {
		out = append(out, []string{r.DisplayName, r.Email, r.TierName, r.Address, r.Phone, strconv.FormatBool(r.Delivered), r.Tracking})
	}
	return c.CSV("benefit-"+d["Period"].(string), []string{"Tên", "Email", "Hạng", "Địa chỉ", "Điện thoại", "Đã giao", "Mã vận đơn"}, out)
}

func (h *Handler) deliver(c *httpx.Context) error {
	done := c.Str("done") != "no"
	for _, id := range c.IDs("members") {
		if err := h.Tiers.Deliver(c.Ctx(), c.Creator.ID, c.I64("benefit"), id, c.Me.ID, c.Str("period"), c.Str("tracking"), done); err != nil {
			return err
		}
	}
	return c.Done("Đã cập nhật trạng thái giao", "/studio/deliveries?benefit="+url.QueryEscape(c.Str("benefit"))+"&period="+url.QueryEscape(c.Str("period")))
}
