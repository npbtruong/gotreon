// Package seed fills an empty database with demo content. Everything goes through
// the services, day by day on a shifted clock, so renewals, declines, payouts and
// charts are the result of the real rules.
package seed

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strconv"
	"time"

	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/platform/security"
	"github.com/npbtruong/gotreon/internal/repository"
	"github.com/npbtruong/gotreon/internal/service"
)

// Accounts of the demo. They only ever exist in a database filled by this package.
const (
	AdminEmail   = "admin@gotreon.test"
	CreatorEmail = "lam-nguyen@gotreon.test"
	FanEmail     = "minh-anh@gotreon.test"
	Password     = "gotreon-demo-2026"
)

const DefaultDays = 300

type studio struct {
	page
	c     *domain.Creator
	u     *domain.User
	tiers []domain.Tier
	start int // day the page opened
	next  int // next post to publish
	every int // days between posts
}

type seeder struct {
	service.Deps
	*service.Services
	ctx     context.Context
	r       *rand.Rand
	hash    string
	admin   *domain.User
	fans    []*domain.User
	studios []*studio
	err     error
}

// Run creates the demo data. days is the length of the simulated past.
func Run(ctx context.Context, d service.Deps, s *service.Services, days int) error {
	if d.Config.IsProduction() {
		return errors.New("demo data is not allowed in production")
	}
	if n, err := d.Store.Users.Count(ctx); err != nil || n > 1 {
		return errors.Join(err, errors.New("the database already has users; start from an empty one"))
	}
	defer domain.SetClockShift(0)
	x := &seeder{Deps: d, Services: s, ctx: ctx, r: rand.New(rand.NewPCG(9, 26)), hash: security.HashPassword(Password)}
	x.at(-days, 1)
	x.people()
	for i := range pages {
		x.openPage(&pages[i], -days+min(days/3, i*days/24))
	}
	for day := -days; day < 0 && x.err == nil; day++ {
		x.day(day)
	}
	domain.SetClockShift(0)
	x.present()
	x.check(s.Creators.CheckProgress(ctx))
	// The simulated months must not flood the outbox on first start.
	x.must(0, second(d.Store.Emails.Update(ctx, map[string]any{"status": "sent", "sent_at": domain.Now()}, repository.Where("status = ?", "queued"))))
	if x.err != nil {
		return x.err
	}
	return mark(ctx, d, domain.Now())
}

// Guard refuses to serve demo accounts to other people, because their password is
// in the source code. A development copy behind a tunnel may keep the demo once its
// staff have passwords of their own.
func Guard(ctx context.Context, d service.Deps) error {
	if !d.Config.IsPublic() {
		return nil
	}
	if d.Config.IsProduction() {
		demo, err := d.Store.Users.Exists(ctx, repository.Where("email LIKE ?", "%"+domain.SampleDomain))
		if err == nil && demo {
			err = errors.New("the database holds demo accounts with a published password; start production from an empty one")
		}
		return err
	}
	staff, err := d.Store.Users.List(ctx, repository.Where("staff_role_id IS NOT NULL"))
	if err != nil {
		return err
	}
	for _, u := range staff {
		if security.VerifyPassword(u.PasswordHash, Password) {
			return fmt.Errorf("%s still has the published demo password; set another one with: gotreon admin %s <password>", u.Email, u.Email)
		}
	}
	return nil
}

func second[T any](_ T, err error) error { return err }

// must records the first unexpected error; later steps then do nothing useful but
// the run still ends with that error.
func (x *seeder) must(_ int, err error) {
	if err != nil && x.err == nil {
		x.err = fmt.Errorf("seed: %w", err)
	}
}

func (x *seeder) check(n int, err error) { x.must(n, err) }

// rule ignores refusals such as "card declined", which are part of the story.
func (x *seeder) rule(err error) {
	var refused *domain.ValidationError
	if err != nil && !errors.As(err, &refused) {
		x.must(0, err)
	}
}

func (x *seeder) at(day, hour int) {
	domain.SetClockShift(time.Duration(day)*24*time.Hour + time.Duration(hour)*time.Hour - 12*time.Hour)
}

func (x *seeder) chance(percent int) bool { return x.r.IntN(100) < percent }

func pick[T any](x *seeder, list []T) T { return list[x.r.IntN(len(list))] }

// --- People --------------------------------------------------------------------

func (x *seeder) user(name, card string) *domain.User {
	u := domain.NewUser(domain.Slugify(name)+domain.SampleDomain, domain.Slugify(name), name)
	u.PasswordHash, u.EmailVerifiedAt = x.hash, domain.Ptr(domain.Now())
	x.must(0, x.Store.Users.Create(x.ctx, u))
	if card != "" && x.err == nil {
		x.must(0, second(x.Billing.AddCard(x.ctx, u.ID, service.CardInput{Number: card, CVC: "123", Month: 12, Year: domain.Now().Year() + 4})))
	}
	return u
}

func (x *seeder) people() {
	var err error
	x.admin, err = x.Admin.EnsureOwner(x.ctx, AdminEmail, Password)
	x.must(0, err)
	for i, name := range fanNames {
		card := "4242424242424242"
		if i%6 == 5 {
			card = "4000000000000341" // the first charge works, renewals fail
		}
		u := x.user(name, card)
		x.fans = append(x.fans, u)
		if x.err == nil {
			x.must(0, second(x.Users.SaveAddress(x.ctx, u.ID, domain.Address{FullName: name, Phone: "0900000" + strconv.Itoa(100+i), Line1: strconv.Itoa(i+10) + " đường Mẫu", City: "TP. Hồ Chí Minh", Country: "VN", IsDefault: true})))
		}
	}
	if x.err == nil {
		x.must(0, x.Users.UpdateProfile(x.ctx, x.fans[0], service.ProfileInput{Name: "Minh Anh", Username: "minh-anh", Bio: "Thích tranh màu nước, podcast và cà phê sáng.", Country: "VN", Locale: "vi"}))
	}
}

// --- Pages -----------------------------------------------------------------------

func (x *seeder) image(st *studio, seed uint64, w, h int, public bool) *domain.Media {
	return x.file(st, domain.Slugify(st.name)+"-"+strconv.FormatUint(seed, 10)+".jpg", picture(st.style, st.colors, seed, w, h), public)
}

func (x *seeder) file(st *studio, name string, data []byte, public bool) *domain.Media {
	if x.err != nil || data == nil {
		return nil
	}
	in := service.UploadInput{UserID: st.u.ID, CreatorID: &st.c.ID, Header: upload(name, data), Public: public, Sample: true}
	if public {
		in.ImageOnly, in.MaxWidth = true, 1600
	}
	m, err := x.Media.Upload(x.ctx, in)
	x.must(0, err)
	return m
}

func (x *seeder) openPage(p *page, day int) {
	if x.err != nil {
		return
	}
	x.at(day, 9)
	st := &studio{page: *p, u: x.user(p.owner, "4242424242424242"), start: day, every: max(1, -day/(len(p.posts)+3))}
	cat, err := x.Discovery.Category(x.ctx, p.category)
	x.must(0, err)
	if x.err != nil {
		return
	}
	if st.c, err = x.Creators.Create(x.ctx, st.u, p.name, p.slug, p.currency, cat.ID, false); err != nil {
		x.must(0, err)
		return
	}
	seed := uint64(len(x.studios)+1) * 100
	if m := x.image(st, seed, 480, 480, true); m != nil {
		x.must(0, x.Creators.SetImage(x.ctx, st.c, "avatar_url", x.Media.URL(m)))
	}
	if m := x.image(st, seed+1, 1600, 480, true); m != nil {
		x.must(0, x.Creators.SetImage(x.ctx, st.c, "cover_url", x.Media.URL(m)))
	}
	layout := []string{"grid", "list"}[len(x.studios)%2]
	x.must(0, x.Creators.UpdatePage(x.ctx, st.c, service.PageInput{Name: p.name, Slug: p.slug, Tagline: p.tagline, About: p.about, AccentColor: p.accent, Layout: layout, Tags: p.tags, CategoryID: cat.ID,
		LinkLabels: []string{"Website"}, LinkURLs: []string{"https://example.com/" + p.slug}}))
	for _, b := range p.benefits {
		x.must(0, x.Tiers.SaveBenefit(x.ctx, st.c.ID, b))
	}
	benefits, err := x.Tiers.Benefits(x.ctx, st.c.ID)
	x.must(0, err)
	for i, t := range p.tiers {
		ids := []int64{}
		for _, b := range benefits {
			if slices.ContainsFunc(t.benefits, func(n int) bool { return p.benefits[n].Title == b.Title }) {
				ids = append(ids, b.ID)
			}
		}
		x.must(0, x.Tiers.Save(x.ctx, st.c, &domain.Tier{Name: t.name, Description: t.text, PriceMinor: t.price, AnnualEnabled: true, AnnualDiscount: 10, TrialDays: t.trial, SeatLimit: t.seats, NeedsShipping: t.shipping,
			Recommended: i == 1, Status: domain.TierPublished, WelcomeMessage: "Cảm ơn bạn đã tham gia hạng " + t.name + "!"}, ids))
	}
	x.must(0, x.Creators.MarkPublished(x.ctx, st.c))
	st.tiers, err = x.Tiers.List(x.ctx, st.c.ID, true)
	x.must(0, err)
	x.verify(st)
	x.studios = append(x.studios, st)
}

// verify approves the identity of a page and adds a bank account.
func (x *seeder) verify(st *studio) {
	if x.err != nil {
		return
	}
	doc, err := x.Media.Upload(x.ctx, service.UploadInput{UserID: st.u.ID, Header: upload("giay-to-mau.jpg", picture("tiles", st.colors, 5, 640, 400)), Sample: true})
	x.must(0, err)
	if x.err != nil {
		return
	}
	x.must(0, x.Creators.SubmitVerification(x.ctx, st.c, service.VerificationInput{Kind: "identity", LegalName: st.owner, EntityType: "individual", Country: "VN", Number: "MAU-000000" + strconv.Itoa(len(x.studios)+10), DocumentID: doc.ID}))
	v, err := x.Store.Verifications.First(x.ctx, repository.Where("creator_id = ?", st.c.ID))
	x.must(0, err)
	if x.err != nil {
		return
	}
	x.must(0, x.Moderation.ReviewVerification(x.ctx, x.admin, v.ID, true, ""))
	x.must(0, x.Payouts.AddMethod(x.ctx, st.c.ID, service.PayoutMethodInput{Kind: "bank", Holder: st.owner, Bank: "Ngân hàng Mẫu", Account: "00000000" + strconv.Itoa(1000+len(x.studios))}))
	st.c, err = x.Store.Creators.Get(x.ctx, st.c.ID)
	x.must(0, err)
}

// --- Daily life --------------------------------------------------------------------

func (x *seeder) day(day int) {
	x.at(day, 8+x.r.IntN(3))
	for _, st := range x.studios {
		if day <= st.start || x.err != nil {
			continue
		}
		if st.next < len(st.posts) && (day-st.start)%st.every == 0 {
			x.publish(st, day)
		}
		x.visitors(st, day)
		if x.chance(16) {
			x.join(st, pick(x, x.fans))
		}
		if x.chance(2) {
			x.leave(st)
		}
	}
	x.check(x.Memberships.RenewDue(x.ctx))
	x.check(x.Posts.PublishDue(x.ctx))
	x.check(x.Posts.FanOut(x.ctx))
	x.check(x.Automations.Run(x.ctx))
	if domain.Now().Day() == 5 {
		x.payday()
	}
}

func (x *seeder) join(st *studio, fan *domain.User) {
	m, err := x.Memberships.Find(x.ctx, fan.ID, st.c.ID)
	x.must(0, err)
	switch {
	case m.Live():
		return
	case x.chance(28):
		_, err = x.Memberships.JoinFree(x.ctx, fan, st.c)
	default:
		t := st.tiers[min(len(st.tiers)-1, []int{0, 0, 0, 1, 1, 1, 1, 2}[x.r.IntN(8)])]
		in := service.SubscribeInput{TierID: t.ID, Cadence: domain.Monthly}
		if x.chance(12) {
			in.Cadence = domain.Annual
		}
		if a, _ := x.Store.Addresses.Maybe(x.ctx, repository.Where("user_id = ?", fan.ID)); a != nil {
			in.AddressID = a.ID
		}
		if pm, _ := x.Store.PaymentMethods.Maybe(x.ctx, repository.Where("user_id = ?", fan.ID)); pm != nil {
			in.MethodID = pm.ID
		}
		_, _, err = x.Memberships.Subscribe(x.ctx, fan, st.c, in)
	}
	x.rule(err)
}

func (x *seeder) leave(st *studio) {
	members, err := x.Store.Memberships.List(x.ctx, repository.Where("creator_id = ? AND kind = 'paid' AND status = 'active' AND cancel_at_end = 0", st.c.ID), repository.With("User"), repository.Order("id"))
	x.must(0, err)
	if len(members) == 0 {
		return
	}
	m := pick(x, members)
	notes := []string{"", "Mình sẽ quay lại sau khi xong đợt thi.", "Nội dung hay nhưng mình cần cắt giảm chi tiêu.", ""}
	x.rule(x.Memberships.Cancel(x.ctx, m.User, m.ID, pick(x, domain.ExitReasons).Key, pick(x, notes)))
}

func (x *seeder) visitors(st *studio, day int) {
	if day < -42 {
		return
	}
	sources := []string{"direct", "explore", "search", "feed", "external"}
	posts, err := x.Store.Posts.List(x.ctx, repository.Where("creator_id = ? AND status = ?", st.c.ID, domain.PostPublished))
	x.must(0, err)
	for i := range 3 + x.r.IntN(8) {
		var post int64
		if len(posts) > 0 && x.chance(70) {
			post = pick(x, posts).ID
		}
		x.Creators.TrackView(x.ctx, st.c.ID, post, fmt.Sprintf("demo-%d-%d", day, i), pick(x, sources))
	}
}

func (x *seeder) payday() {
	for _, st := range x.studios {
		p, err := x.Payouts.Request(x.ctx, st.c, 0, true)
		x.rule(err)
		if p == nil || err != nil {
			continue
		}
		if !x.recent(31) {
			x.must(0, x.Payouts.Process(x.ctx, x.admin, p.ID, domain.PayoutPaid, "CK"+strconv.FormatInt(100000+p.ID, 10), ""))
		}
	}
}

// recent reports whether the simulated day is within n days of today.
func (x *seeder) recent(n int) bool { return time.Since(domain.Now()) < time.Duration(n)*24*time.Hour }

func (x *seeder) publish(st *studio, day int) {
	def := st.posts[st.next]
	seed := uint64(st.c.ID)*100 + uint64(st.next) + 10
	st.next++
	in := service.PostInput{Kind: def.kind, Access: def.access, Title: def.title, Teaser: def.teaser, Body: def.body, Action: "publish", Comments: true, Email: true, Tags: st.tags}
	if def.access == "tiers" {
		for _, t := range st.tiers[1:] {
			in.TierIDs = append(in.TierIDs, t.ID)
		}
	}
	cover := x.image(st, seed, 1200, 675, true)
	if cover != nil {
		in.Cover = x.Media.URL(cover)
	}
	add := func(m *domain.Media) {
		if m != nil {
			in.MainIDs = append(in.MainIDs, m.ID)
		}
	}
	switch def.kind {
	case domain.PostImage:
		for i := range uint64(1 + x.r.IntN(3)) {
			add(x.image(st, seed+i*31, 1200, 800, false))
		}
	case domain.PostAudio:
		in.Season, in.Episode = 1, st.next
		add(x.file(st, domain.Slugify(def.title)+".wav", tune(seed, 40), false))
	case domain.PostVideo:
		if clip := film(picture(st.style, st.colors, seed, 1280, 720), "12"); clip != nil {
			add(x.file(st, domain.Slugify(def.title)+".mp4", clip, false))
		} else {
			in.Embed = "https://www.youtube.com/watch?v=aqz-KE-bpKQ" // an open film by the Blender Foundation
		}
	case domain.PostLink:
		in.Embed = "https://go.dev/ref/mem"
	case domain.PostPoll:
		in.PollOptions, in.PollEndsAt = []string{"Lựa chọn A", "Lựa chọn B", "Cả hai"}, domain.Ptr(domain.Now().AddDate(0, 0, 14))
		if st.slug == "moc-lam" {
			in.PollOptions = []string{"Mùa mưa", "Mùa khô", "Mùa hoa dã quỳ"}
		}
	case domain.PostLivestream:
		in.LiveAt, in.StreamURL, in.QA, in.Chat = domain.Ptr(domain.Now().AddDate(0, 0, -day+2)), "https://www.youtube.com/watch?v=aqz-KE-bpKQ", true, true
	}
	if x.err != nil {
		return
	}
	p, err := x.Posts.Save(x.ctx, st.c, st.u, in)
	x.must(0, err)
	if err != nil {
		return
	}
	x.react(st, p)
}

// react adds likes, votes and comments from members who can open the post.
func (x *seeder) react(st *studio, p *domain.Post) {
	comments := slices.Clone(st.comments)
	x.r.Shuffle(len(comments), func(i, j int) { comments[i], comments[j] = comments[j], comments[i] })
	for _, fan := range x.fans {
		v, err := x.Posts.View(x.ctx, fan, p.ID)
		x.must(0, err)
		if x.err != nil || !v.CanView {
			continue
		}
		if x.chance(45) {
			x.rule(second(x.Posts.ToggleLike(x.ctx, fan, p.ID)))
		}
		if p.Kind == domain.PostPoll && x.chance(60) && v.Poll != nil {
			x.rule(second(x.Posts.Vote(x.ctx, fan, p.ID, []int64{pick(x, v.Poll.Options).ID})))
		}
		if len(comments) > 0 && x.chance(14) {
			c, err := x.Comments.Create(x.ctx, fan, p.ID, 0, comments[0])
			x.rule(err)
			comments = comments[1:]
			if err == nil && x.chance(50) {
				x.rule(second(x.Comments.Create(x.ctx, st.u, p.ID, c.ID, pick(x, []string{"Cảm ơn bạn nhiều nhé!", "Mình sẽ kể kỹ hơn ở bài sau.", "Câu hỏi hay, để mình bổ sung vào bài."}))))
			}
		}
	}
}
