package service

import (
	"context"
	"strconv"
	"strings"

	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/platform/realtime"
	"github.com/npbtruong/gotreon/internal/repository"
)

// LiveService runs livestream state and the live Q&A.
type LiveService struct {
	Deps
	posts  *PostService
	notify *NotifyService
	mod    *ModerationService
}

// LiveTopic is the realtime topic of a livestream post.
func LiveTopic(postID int64) string { return "live:" + strconv.FormatInt(postID, 10) }

// SetStatus goes on air or ends the stream.
func (s *LiveService) SetStatus(ctx context.Context, creatorID, postID int64, status string) error {
	p, err := s.posts.Of(ctx, creatorID, postID)
	if err != nil {
		return err
	}
	if p.Live == nil || p.Status != domain.PostPublished {
		return domain.Invalid("Hãy đăng bài trước khi phát trực tiếp")
	}
	now := domain.Now()
	switch {
	case status == domain.LiveOnAir && p.Live.Status != domain.LiveOnAir:
		if p.Live.StreamURL == "" {
			return domain.InvalidField("stream_url", "Hãy thêm nguồn phát trước khi lên sóng")
		}
		p.Live.Status, p.Live.StartedAt, p.Live.EndedAt = status, &now, nil
	case status == domain.LiveEnded && p.Live.Status == domain.LiveOnAir:
		p.Live.Status, p.Live.EndedAt = status, &now
	default:
		return domain.ErrConflict
	}
	if err := s.Store.Lives.Save(ctx, p.Live); err != nil {
		return err
	}
	s.Broker.Publish(ctx, LiveTopic(postID), realtime.Event{Name: "status", Data: status})
	if status != domain.LiveOnAir {
		return nil
	}
	members, err := s.Store.Memberships.List(ctx, repository.Where("creator_id = ? AND status <> ? AND is_blocked = ? AND notify_posts = ?", creatorID, domain.MemberEnded, false, true))
	if err != nil {
		return err
	}
	for i := range members {
		if !p.IsPublicNow(now) && !domain.AudienceAllows(p.Access, p.Tiers, &members[i]) {
			continue
		}
		if err := s.notify.Send(ctx, Note{UserID: members[i].UserID, Kind: "post_live", Params: map[string]string{"creator": p.Creator.Name, "title": p.Title}, URL: "/p/" + strconv.FormatInt(postID, 10)}); err != nil {
			s.Log.Error("notify live", "err", err)
		}
	}
	return nil
}

// Viewers returns the current audience and keeps the peak.
func (s *LiveService) Viewers(ctx context.Context, postID int64) int {
	n := s.Broker.Count(LiveTopic(postID))
	_, _ = s.Store.Lives.Update(ctx, map[string]any{"peak_viewers": n}, repository.Where("post_id = ? AND peak_viewers < ?", postID, n))
	return n
}

func (s *LiveService) view(ctx context.Context, u *domain.User, postID int64) (*PostView, error) {
	v, err := s.posts.View(ctx, u, postID)
	if err != nil {
		return nil, err
	}
	if !v.CanView || v.Live == nil || !v.Live.QAEnabled {
		return nil, domain.ErrForbidden
	}
	return v, nil
}

type QuestionView struct {
	domain.LiveQuestion
	Voted bool
}

// Questions lists the Q&A, most wanted first.
func (s *LiveService) Questions(ctx context.Context, u *domain.User, postID int64) ([]QuestionView, *PostView, error) {
	v, err := s.view(ctx, u, postID)
	if err != nil {
		return nil, nil, err
	}
	rows, err := s.Store.LiveQuestions.List(ctx, repository.Where("post_id = ?", postID), repository.With("User"), repository.Order("answered, votes DESC, id"), repository.Limit(100))
	if err != nil {
		return nil, nil, err
	}
	voted := map[int64]bool{}
	if u != nil {
		votes, err := s.Store.LiveVotes.List(ctx, repository.Where("user_id = ? AND question_id IN (SELECT id FROM live_questions WHERE post_id = ?)", u.ID, postID))
		if err != nil {
			return nil, nil, err
		}
		for _, x := range votes {
			voted[x.QuestionID] = true
		}
	}
	out := make([]QuestionView, len(rows))
	for i, r := range rows {
		out[i] = QuestionView{r, voted[r.ID]}
	}
	return out, v, nil
}

func (s *LiveService) Ask(ctx context.Context, u *domain.User, postID int64, body string) error {
	v, err := s.view(ctx, u, postID)
	if err != nil {
		return err
	}
	if body = strings.TrimSpace(body); body == "" || len([]rune(body)) > 300 {
		return domain.InvalidField("body", "Câu hỏi tối đa 300 ký tự")
	}
	if n, err := s.Store.LiveQuestions.Count(ctx, repository.Where("post_id = ? AND user_id = ?", postID, u.ID)); err != nil || n >= 5 {
		return domain.Invalid("Mỗi người được gửi tối đa 5 câu hỏi")
	}
	if !v.CanManage {
		if held, err := s.mod.Screen(ctx, v.Creator, u.ID, body); err != nil {
			return err
		} else if held != "" {
			return domain.InvalidField("body", "Câu hỏi có từ ngữ hoặc liên kết mà trang này không cho phép")
		}
	}
	err = s.Store.LiveQuestions.Create(ctx, &domain.LiveQuestion{PostID: postID, UserID: u.ID, Body: body})
	s.Broker.Publish(ctx, LiveTopic(postID), realtime.Event{Name: "question", Data: "1"})
	return err
}

func (s *LiveService) VoteQuestion(ctx context.Context, u *domain.User, postID, id int64) error {
	if _, err := s.view(ctx, u, postID); err != nil {
		return err
	}
	return s.Store.Tx(ctx, func(ctx context.Context) error {
		if ok, err := s.Store.LiveQuestions.Exists(ctx, repository.Where("id = ? AND post_id = ?", id, postID)); err != nil || !ok {
			return domain.ErrNotFound
		}
		n, err := s.Store.LiveVotes.Delete(ctx, repository.Where("question_id = ? AND user_id = ?", id, u.ID))
		if err != nil {
			return err
		}
		if n == 0 {
			if _, err := s.Store.LiveVotes.CreateIgnore(ctx, &domain.LiveQuestionVote{QuestionID: id, UserID: u.ID}); err != nil {
				return err
			}
		}
		_, err = s.Store.LiveQuestions.Update(ctx, map[string]any{"votes": repository.Expr("(SELECT count(*) FROM live_question_votes WHERE question_id = ?)", id)}, repository.ByID(id))
		return err
	})
}

// Answer marks a question as answered on air.
func (s *LiveService) Answer(ctx context.Context, u *domain.User, postID, id int64) error {
	v, err := s.view(ctx, u, postID)
	if err != nil {
		return err
	}
	if !v.CanManage {
		return domain.ErrForbidden
	}
	_, err = s.Store.LiveQuestions.Update(ctx, map[string]any{"answered": repository.Expr("1 - answered")}, repository.Where("id = ? AND post_id = ?", id, postID))
	s.Broker.Publish(ctx, LiveTopic(postID), realtime.Event{Name: "question", Data: "1"})
	return err
}
