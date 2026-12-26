package web

import (
	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/repository"
	"github.com/npbtruong/gotreon/internal/service"
	"github.com/npbtruong/gotreon/internal/transport/http/httpx"
)

func (h *Handler) post(c *httpx.Context) error {
	ctx := c.Ctx()
	v, err := h.Posts.View(ctx, c.Me, c.ID("id"))
	if err != nil {
		return err
	}
	title := v.Title
	if title == "" {
		title = domain.Truncate(v.Teaser, 60)
	}
	d := httpx.Data{"Title": title, "Post": v, "Creator": v.Creator, "Description": v.Teaser, "Image": v.CoverURL}
	if (v.IsAdult || v.Creator.IsAdult) && !v.CanManage && !adultOK(c) {
		return c.Render("public/adult", d)
	}
	if d["Comments"], err = h.Comments.List(ctx, c.Me, v, c.Q("sort"), 1); err != nil {
		return err
	}
	if !v.CanView {
		if d["Tiers"], err = h.Tiers.List(ctx, v.CreatorID, true); err != nil {
			return err
		}
	}
	if c.Me != nil {
		m, err := h.Memberships.Find(ctx, c.Me.ID, v.CreatorID)
		if err != nil {
			return err
		}
		if m.Live() {
			d["Membership"] = m
		}
		p, err := h.Store.Progress.Maybe(ctx, repository.Where("user_id = ? AND post_id = ?", c.Me.ID, v.ID))
		if err != nil {
			return err
		}
		if p != nil && p.Percent() < 95 {
			d["Progress"] = p
		}
	}
	if v.Live != nil && v.CanView {
		d["Viewers"] = h.Live.Viewers(ctx, v.ID)
		if c.Me != nil {
			d["Stream"] = "live=" + c.Param("id")
			if v.Live.ChatEnabled {
				if d["Messages"], err = h.Chats.LiveMessages(ctx, c.Me, v, 0); err != nil {
					return err
				}
			}
			if v.Live.QAEnabled {
				if d["Questions"], _, err = h.Live.Questions(ctx, c.Me, v.ID); err != nil {
					return err
				}
			}
		}
	}
	more, err := h.Posts.Feed(ctx, c.Me, repository.PostFilter{Scope: repository.FeedCreator, CreatorID: v.CreatorID, PerPage: 4, ShowAdult: true})
	if err != nil {
		return err
	}
	d["More"] = more.Items
	if !v.CanManage {
		h.Creators.TrackView(ctx, v.CreatorID, v.ID, c.Visitor(), source(c))
	}
	return c.Render("public/post", d)
}

func (h *Handler) like(c *httpx.Context) error {
	v, err := h.Posts.ToggleLike(c.Ctx(), c.Me, c.ID("id"))
	if err != nil {
		return err
	}
	return c.Partial("like", v)
}

func (h *Handler) save(c *httpx.Context) error {
	v, err := h.Posts.ToggleSave(c.Ctx(), c.Me, c.ID("id"))
	if err != nil {
		return err
	}
	return c.Partial("bookmark", v)
}

func (h *Handler) vote(c *httpx.Context) error {
	v, err := h.Posts.Vote(c.Ctx(), c.Me, c.ID("id"), c.IDs("option"))
	if err != nil {
		return err
	}
	return c.Partial("poll", v)
}

func (h *Handler) progress(c *httpx.Context) error {
	if err := h.Posts.SaveProgress(c.Ctx(), c.Me.ID, c.ID("id"), c.Num("seconds"), c.Num("total")); err != nil {
		return err
	}
	c.Status(204)
	return nil
}

// --- Comments ---------------------------------------------------------------------------------

func (h *Handler) comments(c *httpx.Context) error {
	v, err := h.Posts.View(c.Ctx(), c.Me, c.ID("id"))
	if err != nil {
		return err
	}
	list, err := h.Comments.List(c.Ctx(), c.Me, v, c.Q("sort"), c.PageNum())
	if err != nil {
		return err
	}
	return c.Block("public/post", "comment-list", httpx.Data{"Post": v, "Comments": list})
}

func (h *Handler) comment(c *httpx.Context) error {
	cm, err := h.Comments.Create(c.Ctx(), c.Me, c.ID("id"), c.I64("parent"), c.Str("body"))
	if err != nil {
		return err
	}
	if cm.Status != "visible" {
		c.Toast("info", "Bình luận đang chờ nhà sáng tạo duyệt", "")
	}
	return h.commentPartial(c, cm)
}

// commentPartial renders one comment with the rights of the reader.
func (h *Handler) commentPartial(c *httpx.Context, cm *domain.Comment) error {
	v, err := h.Posts.View(c.Ctx(), c.Me, cm.PostID)
	if err != nil {
		return err
	}
	if err := h.Comments.Show(c.Ctx(), c.Me, v, cm); err != nil {
		return err
	}
	return c.Partial("comment", httpx.Data{"C": cm, "Post": v, "Me": c.Me})
}

func (h *Handler) likeComment(c *httpx.Context) error {
	cm, err := h.Comments.ToggleLike(c.Ctx(), c.Me, c.ID("id"))
	if err != nil {
		return err
	}
	return c.Partial("comment-like", cm)
}

func (h *Handler) editComment(c *httpx.Context) error {
	cm, err := h.Comments.Edit(c.Ctx(), c.Me, c.ID("id"), c.Str("body"))
	if err != nil {
		return err
	}
	return h.commentPartial(c, cm)
}

func (h *Handler) moderateComment(c *httpx.Context) error {
	cm, err := h.Comments.Moderate(c.Ctx(), c.Me, c.ID("id"), c.Param("action"))
	if err != nil {
		return err
	}
	if cm.Status == "removed" {
		c.Toast("success", "Đã xoá bình luận", "")
		c.String(200, "")
		return nil
	}
	return h.commentPartial(c, cm)
}

// --- Livestream --------------------------------------------------------------------------------

// liveRefresh re-renders the player when the stream starts or ends.
func (h *Handler) liveRefresh(c *httpx.Context) error {
	v, err := h.Posts.View(c.Ctx(), c.Me, c.ID("id"))
	if err != nil {
		return err
	}
	return c.Partial("live-stage", httpx.Data{"Post": v, "Viewers": h.Live.Viewers(c.Ctx(), v.ID)})
}

func (h *Handler) questions(c *httpx.Context) error {
	q, v, err := h.Live.Questions(c.Ctx(), c.Me, c.ID("id"))
	if err != nil {
		return err
	}
	return c.Partial("questions", httpx.Data{"Questions": q, "Post": v})
}

func (h *Handler) ask(c *httpx.Context) error {
	if err := h.Live.Ask(c.Ctx(), c.Me, c.ID("id"), c.Str("body")); err != nil {
		return err
	}
	return h.questions(c)
}

func (h *Handler) voteQuestion(c *httpx.Context) error {
	if err := h.Live.VoteQuestion(c.Ctx(), c.Me, c.ID("id"), c.ID("qid")); err != nil {
		return err
	}
	return h.questions(c)
}

func (h *Handler) answerQuestion(c *httpx.Context) error {
	if err := h.Live.Answer(c.Ctx(), c.Me, c.ID("id"), c.ID("qid")); err != nil {
		return err
	}
	return h.questions(c)
}

func (h *Handler) liveChat(c *httpx.Context) error {
	v, err := h.Posts.View(c.Ctx(), c.Me, c.ID("id"))
	if err != nil {
		return err
	}
	if !v.CanView {
		return domain.ErrForbidden
	}
	rows, err := h.Chats.LiveMessages(c.Ctx(), c.Me, v, c.QInt("after"))
	if err != nil {
		return err
	}
	return c.Partial("chat-new", httpx.Data{"Messages": rows, "After": c.QInt("after"), "Me": c.Me, "Live": true})
}

func (h *Handler) livePost(c *httpx.Context) error {
	v, err := h.Posts.View(c.Ctx(), c.Me, c.ID("id"))
	if err != nil {
		return err
	}
	if err := h.Chats.LivePost(c.Ctx(), c.Me, v, c.Str("body")); err != nil {
		return err
	}
	c.Status(204)
	return nil
}

// events is the single event stream of a tab. Every topic is access checked here.
func (h *Handler) events(c *httpx.Context) error {
	topics := []string{service.UserTopic(c.Me.ID)}
	if id := c.QInt("chat"); id != 0 {
		if _, err := h.Chats.Enter(c.Ctx(), c.Me, id); err != nil {
			return err
		}
		topics = append(topics, service.ChatTopic(id))
	}
	if id := c.QInt("live"); id != 0 {
		v, err := h.Posts.View(c.Ctx(), c.Me, id)
		if err != nil {
			return err
		}
		if !v.CanView {
			return domain.ErrForbidden
		}
		topics = append(topics, service.LiveTopic(id))
	}
	if id := c.QInt("conversation"); id != 0 {
		conv, err := h.Store.Conversations.Get(c.Ctx(), id)
		if err != nil {
			return err
		}
		if conv.UserID != c.Me.ID {
			pages, err := h.Creators.ManagedBy(c.Ctx(), c.Me.ID)
			if err != nil {
				return err
			}
			ok := false
			for _, p := range pages {
				ok = ok || p.CreatorID == conv.CreatorID && domain.TeamCan(p.Role, domain.CapCommunity)
			}
			if !ok {
				return domain.ErrForbidden
			}
		}
		topics = append(topics, service.ConversationTopic(id))
	}
	return c.Stream(topics...)
}
