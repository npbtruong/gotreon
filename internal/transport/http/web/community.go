package web

import (
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/service"
	"github.com/npbtruong/gotreon/internal/transport/http/httpx"
	"github.com/npbtruong/gotreon/internal/transport/http/middleware"
)

func (h *Handler) communityRoutes(me *gin.RouterGroup) {
	me.GET("/messages", h.H(h.inbox))
	me.GET("/messages/:id", h.H(h.conversation))
	me.GET("/messages/:id/new", h.H(h.newMessages))
	me.POST("/messages/:id", h.H(h.sendMessage))
	me.POST("/c/:id/message", h.H(h.startConversation))
	me.POST("/message/:id/unsend", h.H(h.unsend))
	me.POST("/uploads/image", h.H(h.uploadImage))

	chats := me.Group("", middleware.Flag(h.App, domain.FlagChats))
	chats.GET("/chats", h.H(h.chats))
	chats.GET("/chats/:id", h.H(h.chat))
	chats.GET("/chats/:id/new", h.H(h.newChatMessages))
	chats.POST("/chats/:id", h.H(h.postChat))
	chats.POST("/chats/:id/mute", h.H(h.muteChat))
	chats.POST("/chat-messages/:id/react", h.H(h.react))
	chats.POST("/chat-messages/:id/:action", h.H(h.moderateChat))

	me.GET("/notifications", h.H(h.notifications))
	me.GET("/notifications/badge", h.H(h.badges))
	me.GET("/notifications/panel", h.H(h.notificationPanel))
	me.GET("/notifications/:id", h.H(h.openNotification))
	me.POST("/notifications/read", h.H(h.readAll))

	me.GET("/report", h.H(h.reportForm))
	me.POST("/report", h.H(h.report))
	me.POST("/u/:username/block", h.H(h.block))
	me.POST("/u/:username/unblock", h.H(h.unblock))
}

// --- Private messages ----------------------------------------------------------------------------

func (h *Handler) inbox(c *httpx.Context) error {
	list, err := h.Messages.Inbox(c.Ctx(), c.Me.ID, 0, "", c.PageNum())
	if err != nil {
		return err
	}
	return c.Render("public/messages", httpx.Data{"Title": c.T("Tin nhắn"), "Inbox": list})
}

func (h *Handler) conversation(c *httpx.Context) error {
	conv, rows, err := h.Messages.Open(c.Ctx(), c.ID("id"), c.Me.ID, 0, 0)
	if err != nil {
		return err
	}
	list, err := h.Messages.Inbox(c.Ctx(), c.Me.ID, 0, "", 1)
	if err != nil {
		return err
	}
	can, err := h.Messages.CanWrite(c.Ctx(), c.Me, conv.Creator)
	if err != nil {
		return err
	}
	return c.Render("public/messages", httpx.Data{"Title": conv.Creator.Name, "Inbox": list, "Conv": conv, "Messages": rows, "CanWrite": can, "Side": "fan", "Stream": "conversation=" + c.Param("id")})
}

func (h *Handler) newMessages(c *httpx.Context) error {
	_, rows, err := h.Messages.Open(c.Ctx(), c.ID("id"), c.Me.ID, 0, c.QInt("after"))
	if err != nil {
		return err
	}
	return c.Partial("messages-new", httpx.Data{"Messages": rows, "After": c.QInt("after"), "Side": "fan", "Me": c.Me})
}

func (h *Handler) sendMessage(c *httpx.Context) error {
	conv, _, err := h.Messages.Open(c.Ctx(), c.ID("id"), c.Me.ID, 0, 0)
	if err != nil {
		return err
	}
	if _, err := h.Messages.Send(c.Ctx(), conv, c.Me, service.MessageInput{Body: c.Str("body"), MediaID: c.Str("media")}); err != nil {
		return err
	}
	if c.IsFragment() {
		c.Status(204)
		return nil
	}
	return c.Go("/messages/" + strconv.FormatInt(conv.ID, 10))
}

func (h *Handler) startConversation(c *httpx.Context) error {
	page, err := h.creatorByID(c)
	if err != nil {
		return err
	}
	if ok, err := h.Messages.CanWrite(c.Ctx(), c.Me, page); err != nil {
		return err
	} else if !ok {
		return domain.Invalid("Trang này chỉ nhận tin nhắn từ thành viên phù hợp. Hãy tham gia trước.")
	}
	conv, err := h.Messages.Start(c.Ctx(), page.ID, c.Me.ID)
	if err != nil {
		return err
	}
	return c.Go("/messages/" + strconv.FormatInt(conv.ID, 10))
}

func (h *Handler) unsend(c *httpx.Context) error {
	if err := h.Messages.Unsend(c.Ctx(), c.Me.ID, c.ID("id")); err != nil {
		return err
	}
	return c.Partial("message-removed", nil)
}

// uploadImage stores a picture for a message or a chat; it returns a preview that
// carries the hidden form field.
func (h *Handler) uploadImage(c *httpx.Context) error {
	f, err := c.File("file")
	if err != nil {
		return err
	}
	m, err := h.Media.Upload(c.Ctx(), service.UploadInput{UserID: c.Me.ID, Header: f, ImageOnly: true, MaxWidth: 1600})
	if err != nil {
		return err
	}
	return c.Partial("attached", httpx.Data{"Name": "media", "M": m})
}

// --- Chat rooms --------------------------------------------------------------------------------------

func (h *Handler) chats(c *httpx.Context) error {
	rooms, err := h.Chats.Mine(c.Ctx(), c.Me)
	if err != nil {
		return err
	}
	return c.Render("public/chats", httpx.Data{"Title": c.T("Phòng chat"), "Rooms": rooms})
}

func (h *Handler) chat(c *httpx.Context) error {
	ctx := c.Ctx()
	room, err := h.Chats.Enter(ctx, c.Me, c.ID("id"))
	if err != nil {
		return err
	}
	rows, err := h.Chats.Messages(ctx, c.Me, room, 0, c.QInt("before"))
	if err != nil {
		return err
	}
	if c.IsFragment() {
		return c.Partial("chat-older", httpx.Data{"Messages": rows, "Room": room, "Me": c.Me})
	}
	pinned, err := h.Chats.Pinned(ctx, room.ID)
	if err != nil {
		return err
	}
	rooms, err := h.Chats.Mine(ctx, c.Me)
	if err != nil {
		return err
	}
	return c.Render("public/chats", httpx.Data{"Title": room.Name, "Rooms": rooms, "Room": room, "Messages": rows, "Pinned": pinned, "Emoji": domain.ChatReactions, "Creator": room.Creator, "Stream": "chat=" + strconv.FormatInt(room.ID, 10)})
}

func (h *Handler) newChatMessages(c *httpx.Context) error {
	room, err := h.Chats.Enter(c.Ctx(), c.Me, c.ID("id"))
	if err != nil {
		return err
	}
	rows, err := h.Chats.Messages(c.Ctx(), c.Me, room, c.QInt("after"), 0)
	if err != nil {
		return err
	}
	return c.Partial("chat-new", httpx.Data{"Messages": rows, "After": c.QInt("after"), "Room": room, "Me": c.Me})
}

func (h *Handler) postChat(c *httpx.Context) error {
	room, err := h.Chats.Enter(c.Ctx(), c.Me, c.ID("id"))
	if err != nil {
		return err
	}
	if err := h.Chats.Post(c.Ctx(), c.Me, room, c.Str("body"), c.Str("media"), c.I64("reply")); err != nil {
		return err
	}
	if c.IsFragment() {
		c.Status(204)
		return nil
	}
	return c.Go("/chats/" + strconv.FormatInt(room.ID, 10))
}

func (h *Handler) muteChat(c *httpx.Context) error {
	if _, err := h.Chats.Enter(c.Ctx(), c.Me, c.ID("id")); err != nil {
		return err
	}
	if err := h.Chats.ToggleMute(c.Ctx(), c.Me.ID, c.ID("id")); err != nil {
		return err
	}
	return c.Go("/chats/" + c.Param("id"))
}

func (h *Handler) react(c *httpx.Context) error {
	m, room, err := h.Chats.React(c.Ctx(), c.Me, c.ID("id"), c.Str("emoji"))
	if err != nil {
		return err
	}
	return c.Partial("chat-message", httpx.Data{"M": m, "Room": room, "Me": c.Me})
}

func (h *Handler) moderateChat(c *httpx.Context) error {
	m, room, err := h.Chats.Moderate(c.Ctx(), c.Me, c.ID("id"), c.Param("action"))
	if err != nil {
		return err
	}
	return c.Partial("chat-message", httpx.Data{"M": m, "Room": room, "Me": c.Me})
}

// --- Notifications --------------------------------------------------------------------------------------

func (h *Handler) notifications(c *httpx.Context) error {
	list, err := h.Notify.List(c.Ctx(), c.Me.ID, c.Q("group"), c.PageNum())
	if err != nil {
		return err
	}
	return c.Render("public/notifications", httpx.Data{"Title": c.T("Thông báo"), "List": list, "Group": c.Q("group")})
}

func (h *Handler) notificationPanel(c *httpx.Context) error {
	list, err := h.Notify.List(c.Ctx(), c.Me.ID, "", 1)
	if err != nil {
		return err
	}
	return c.Partial("notification-panel", httpx.Data{"Items": list.Items[:min(8, len(list.Items))]})
}

// badges refreshes the counters of the top bar after a realtime signal.
func (h *Handler) badges(c *httpx.Context) error {
	notes, unread := h.Notify.Unread(c.Ctx(), c.Me.ID)
	return c.Partial("badges", httpx.Data{"Notes": notes, "Unread": unread})
}

func (h *Handler) openNotification(c *httpx.Context) error {
	to, err := h.Notify.Open(c.Ctx(), c.Me.ID, c.ID("id"))
	if err != nil {
		return err
	}
	return c.Go(to)
}

func (h *Handler) readAll(c *httpx.Context) error {
	if err := h.Notify.ReadAll(c.Ctx(), c.Me.ID); err != nil {
		return err
	}
	return c.Go(c.Referer("/notifications"))
}

// --- Safety ------------------------------------------------------------------------------------------------

func (h *Handler) reportForm(c *httpx.Context) error {
	return c.Partial("report-form", httpx.Data{"Type": c.Q("type"), "ID": c.QInt("id")})
}

func (h *Handler) report(c *httpx.Context) error {
	if err := h.Moderation.Report(c.Ctx(), c.Me, c.Str("type"), c.I64("id"), c.Str("reason"), c.Str("details")); err != nil {
		return err
	}
	return c.Done("Cảm ơn bạn đã báo cáo. Đội ngũ sẽ xem xét sớm.", c.Referer("/home"))
}

func (h *Handler) block(c *httpx.Context) error {
	u, _, err := h.Users.PublicProfile(c.Ctx(), c.Param("username"), c.Me)
	if err != nil {
		return err
	}
	if err := h.Users.Block(c.Ctx(), c.Me.ID, u.ID); err != nil {
		return err
	}
	return c.Done("Đã chặn người dùng này", "/settings/privacy")
}

func (h *Handler) unblock(c *httpx.Context) error {
	u, _, err := h.Users.PublicProfile(c.Ctx(), c.Param("username"), c.Me)
	if err != nil {
		return err
	}
	if err := h.Users.Unblock(c.Ctx(), c.Me.ID, u.ID); err != nil {
		return err
	}
	return c.Done("Đã bỏ chặn", c.Referer("/settings/privacy"))
}
