package seed

import (
	"slices"
	"strconv"
	"time"

	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/repository"
	"github.com/npbtruong/gotreon/internal/service"
)

// present adds what a visitor sees today: open conversations, live offers and the
// queues of the back office.
func (x *seeder) present() {
	if x.err != nil {
		return
	}
	steps := []func(){x.offers, x.shop, x.community, x.niches, x.messages, x.backOffice, x.orders, x.openPoll}
	for _, step := range steps {
		if step(); x.err != nil {
			return
		}
	}
}

// openPoll publishes one more poll: those of the past months are closed by now, and a
// visitor should find one to vote in.
func (x *seeder) openPoll() {
	lam := x.studios[0]
	lam.next = len(lam.posts)
	lam.posts = append(slices.Clone(lam.posts), postDef{"poll", "members", "Bưu thiếp đợt tới vẽ mùa nào?", "Bạn chọn, mình vẽ.", "<p>Bình chọn mở trong hai tuần, sau đó mình bắt tay vào vẽ.</p>"})
	x.at(-2, 19)
	x.publish(lam, -2)
	x.check(x.Posts.FanOut(x.ctx))
	domain.SetClockShift(0)
}

func (x *seeder) offers() {
	ctx, lam := x.ctx, x.studios[0]
	for _, st := range x.studios {
		x.must(0, x.Creators.SaveGoal(ctx, st.c, domain.Goal{Kind: "paid_members", Title: "Cộng đồng 30 thành viên", Description: "Khi đạt mốc, mình sẽ mở một buổi trò chuyện chung.", Target: 30}))
	}
	x.must(0, x.Creators.SaveGoal(ctx, lam.c, domain.Goal{Kind: "monthly_earnings", Title: "Thuê xưởng vẽ nhỏ", Description: "Đủ tiền thuê, mình sẽ mở lớp vẽ miễn phí mỗi tháng.", Target: 5_000_000}))
	x.must(0, x.Creators.UpdateCommunity(ctx, lam.c, service.CommunityInput{CommentPolicy: domain.AccessMembers, MessagePolicy: domain.AccessMembers, BlockedWords: "spam", Welcome: "Chào mừng bạn tới xưởng Mộc Lam!", HoldLinks: true, AllowGifts: true, AllowDiscovery: true, ShowMemberCount: true, ShowEarnings: true}))
	now := domain.Now()
	for _, p := range []domain.Promotion{
		{Title: "Mừng năm mới", Kind: "discount", Scope: "membership", PercentOff: 20, Periods: 3, StartsAt: now, EndsAt: domain.Ptr(now.AddDate(0, 1, 0)), Active: true},
		{Title: "Ở lại cùng Lam", Kind: "discount", Scope: "membership", PercentOff: 30, Periods: 2, StartsAt: now, Active: true, Retention: true},
		{Title: "Bạn cũ quay về", Kind: "discount", Scope: "membership", Code: "VEROI", PercentOff: 50, Periods: 1, StartsAt: now, Active: true},
		{Title: "Cửa hàng cuối năm", Kind: "discount", Scope: "shop", Code: "TET", PercentOff: 15, StartsAt: now, Active: true},
	} {
		x.must(0, x.Promotions.Save(ctx, lam.c.ID, &p))
	}
	x.must(0, x.Automations.Save(ctx, lam.c.ID, domain.Automation{Trigger: domain.EventJoinedPaid, Subject: "Chào mừng", Body: "Chào {name}, cảm ơn bạn đã đồng hành cùng {creator}! Bạn thích cảnh nào nhất?", Enabled: true}))
	x.must(0, x.Automations.Save(ctx, lam.c.ID, domain.Automation{Trigger: domain.EventEnded, DelayDays: 7, Subject: "Hẹn gặp lại", Body: "Chào {name}, nếu muốn quay lại bạn có thể dùng mã dưới đây.", Enabled: true}))
	x.must(0, x.Creators.Recommend(ctx, lam.c, "lo-gom-cat", "Hàng xóm cùng xóm nghề."))
	x.must(0, x.Creators.Recommend(ctx, lam.c, "linh-pham-photo", "Ánh sáng trong ảnh của Linh dạy mình nhiều thứ."))
	x.must(0, x.Creators.Recommend(ctx, x.studios[1].c, "tram-nhac-9", "Nhạc nền của nhiều tập."))
	x.must(0, second(x.Memberships.CreatorGift(ctx, lam.u, lam.c, service.GiftInput{TierID: lam.tiers[0].ID, Months: 3, Message: "Tặng bạn ba tháng cùng vẽ."})))
	x.rule(second(x.Memberships.BuyGift(ctx, x.fans[1], lam.c, service.GiftInput{TierID: lam.tiers[1].ID, Months: 1, MethodID: x.card(x.fans[1]), Email: "ban-be@gotreon.test", Message: "Chúc mừng sinh nhật!"})))
	x.must(0, x.Memberships.SaveSegment(ctx, lam.c.ID, "Ủng hộ lâu nhất", "kind=paid&sort=oldest"))
	x.must(0, x.Creators.Invite(ctx, lam.c, lam.u, x.fans[4].Email, "moderator"))
	for i, st := range x.studios[:4] {
		if i%2 == 0 {
			x.must(0, x.Admin.SetCreatorFlag(ctx, x.admin, st.c.ID, "is_featured"))
		}
	}
}

func (x *seeder) card(u *domain.User) int64 {
	m, err := x.Store.PaymentMethods.First(x.ctx, repository.Where("user_id = ?", u.ID))
	x.must(0, err)
	if m == nil {
		return 0
	}
	return m.ID
}

func (x *seeder) shop() {
	ctx, lam := x.ctx, x.studios[0]
	// Collections group what was already posted.
	posts, err := x.Store.Posts.List(ctx, repository.Where("creator_id = ?", lam.c.ID), repository.Order("id"))
	x.must(0, err)
	x.must(0, x.Posts.SaveCollection(ctx, lam.c.ID, domain.Collection{Title: "Một năm trong rừng thông", Description: "Trọn bộ tranh của năm nay, theo thứ tự vẽ.", IsPublished: true, CoverURL: posts[1].CoverURL}))
	cols, err := x.Posts.Collections(ctx, lam.c.ID, false)
	x.must(0, err)
	for _, p := range posts[1:5] {
		x.must(0, x.Store.CollectionPosts.Create(ctx, &domain.CollectionPost{CollectionID: cols[0].ID, PostID: p.ID}))
	}
	x.must(0, x.Posts.TogglePin(ctx, lam.c.ID, posts[1].ID))
	for i, st := range x.studios[:6] {
		price, member := int64(89000), 20
		if st.currency == "USD" {
			price = 900
		}
		p := &domain.Product{Title: []string{"Bộ 12 hình nền rừng thông", "Trọn mùa 1, bản tải về", "Sổ tay men gốm (PDF)", "Go service starter kit", "Bộ màu Phố vàng", "Album Phòng 9 mét vuông"}[i], Kind: "download", PriceMinor: price, MemberPercent: member, Status: "published",
			Description: "Tải về ngay sau khi mua. Dùng cho mục đích cá nhân."}
		if m := x.image(st, uint64(700+i), 1000, 750, true); m != nil {
			p.CoverURL = x.Media.URL(m)
		}
		file := x.image(st, uint64(720+i), 1600, 1000, false)
		if x.err != nil {
			return
		}
		x.must(0, x.Shop.Save(ctx, st.c, p, []string{file.ID}))
		for _, fan := range x.fans[i : i+5] {
			x.rule(second(x.Shop.Buy(ctx, fan, service.ItemInput{Type: domain.ItemProduct, ID: p.ID, MethodID: x.card(fan)})))
		}
	}
	x.must(0, x.Shop.Save(ctx, lam.c, &domain.Product{Title: "Trọn bộ Một năm trong rừng thông", Kind: "collection", PriceMinor: 199000, CollectionID: &cols[0].ID, Status: "published", CoverURL: posts[1].CoverURL, Description: "Mở khoá mọi bài trong bộ sưu tập."}, nil))
}

func (x *seeder) community() {
	ctx := x.ctx
	lines := []string{"Chào cả nhà!", "Có ai lên Đà Lạt tuần này không?", "Mình vừa thử công thức hôm qua, ổn lắm.", "Hôm nay trời đẹp, đi vẽ thôi.", "Cho mình xin tên loại giấy với."}
	for _, st := range x.studios[:3] {
		x.must(0, x.Chats.Save(ctx, st.c.ID, &domain.Chat{Name: "Phòng khách", Description: "Trò chuyện chung, chào người mới ở đây.", Access: domain.AccessMembers}, nil))
		x.must(0, x.Chats.Save(ctx, st.c.ID, &domain.Chat{Name: "Hậu trường", Description: "Tiến độ công việc mỗi ngày.", Access: domain.AccessPaid, SlowMode: 5}, nil))
		rooms, err := x.Chats.RoomsOf(ctx, st.u, st.c.ID)
		x.must(0, err)
		for _, room := range rooms[:1] {
			said := 0
			for _, fan := range x.fans {
				r, err := x.Chats.Enter(ctx, fan, room.ID)
				if err != nil || said >= len(lines) {
					continue
				}
				x.rule(x.Chats.Post(ctx, fan, r, lines[said], "", 0))
				said++
			}
			if r, err := x.Chats.Enter(ctx, st.u, room.ID); err == nil {
				x.rule(x.Chats.Post(ctx, st.u, r, "Chào mọi người, tối nay mình đăng bài mới nhé.", "", 0))
			}
		}
	}
	// A draft, a scheduled countdown and a live session for the studio.
	lam := x.studios[0]
	_, err := x.Posts.Save(ctx, lam.c, lam.u, service.PostInput{Kind: domain.PostText, Access: domain.AccessPaid, Title: "Ghi chú: năm tới sẽ vẽ gì", Body: "<p>Bản nháp.</p>", Action: "draft", Comments: true})
	x.must(0, err)
	when := domain.Now().AddDate(0, 0, 3)
	drop := service.PostInput{Kind: domain.PostImage, Access: domain.AccessMembers, Title: "Ra mắt bộ tranh mùa mưa", Teaser: "Tám bức, mở cùng lúc cho mọi thành viên.", Action: "schedule", PublishAt: &when, IsDrop: true, Comments: true}
	if m := x.image(lam, 990, 1200, 800, false); m != nil {
		drop.MainIDs = []string{m.ID}
	}
	if m := x.image(lam, 991, 1200, 675, true); m != nil {
		drop.Cover = x.Media.URL(m)
	}
	_, err = x.Posts.Save(ctx, lam.c, lam.u, drop)
	x.must(0, err)
	_, err = x.Posts.Save(ctx, x.studios[2].c, x.studios[2].u, service.PostInput{Kind: domain.PostText, Access: domain.AccessPublic, Title: "Hai xưởng, một bộ chén", Body: "<p>Lam vẽ hoạ tiết, bọn mình nung. Bộ đầu tiên có 20 chiếc.</p>", Collaborators: "moc-lam", Action: "publish", Comments: true})
	x.must(0, err)
	live, err := x.Store.Posts.Maybe(ctx, repository.Where("kind = ?", domain.PostLivestream))
	x.must(0, err)
	if live != nil {
		for i, fan := range x.fans {
			if x.Live.Ask(ctx, fan, live.ID, []string{"How do you decide on package names?", "Do you test handlers or only services?", "What would you change in project 3?"}[i%3]) == nil && i > 20 {
				break
			}
		}
	}
	member, err := x.Memberships.Find(ctx, x.fans[0].ID, lam.c.ID)
	x.must(0, err)
	if !member.Live() {
		_, _, err = x.Memberships.Subscribe(ctx, x.fans[0], lam.c, service.SubscribeInput{TierID: lam.tiers[1].ID, Cadence: domain.Monthly, MethodID: x.card(x.fans[0])})
		x.must(0, err)
	}
}

func (x *seeder) niches() {
	ctx := x.ctx
	defs := []struct{ name, text, quip string }{
		{"Vẽ mỗi ngày", "Khoe bản phác hôm nay, dù xấu hay đẹp.", "Phác 10 phút trước giờ cơm. Cái cây bên trái nghiêng quá nhưng mình thích vậy."},
		{"Người mê gốm", "Men, lò, đất và những mẻ hỏng.", "Mẻ 42 ra lò: 19 trên 20 món nguyên vẹn. Kỷ lục mới của xưởng."},
		{"Dân làm podcast", "Micro, biên tập và cách mời khách.", "Mẹo nhỏ: ghi 30 giây im lặng ở mỗi địa điểm, lúc dựng sẽ cảm ơn chính mình."},
		{"Nấu ăn cuối tuần", "Món ngon cần thời gian.", ""},
	}
	authors := []*studio{x.studios[0], x.studios[2], x.studios[1], x.studios[6]}
	for i, d := range defs {
		n, err := x.Niches.Propose(ctx, authors[i].u, d.name, d.text, "Tôn trọng nhau. Không quảng cáo.", 0)
		x.must(0, err)
		if x.err != nil || d.quip == "" {
			continue // the last one waits for review
		}
		x.must(0, x.Admin.SetNicheStatus(ctx, n.ID, "active"))
		for _, fan := range x.fans[i*3 : i*3+12] {
			_, _, err := x.Niches.ToggleJoin(ctx, fan.ID, n.Slug)
			x.rule(err)
		}
		st := authors[i]
		in := service.QuipInput{Body: d.quip, NicheID: n.ID}
		if m := x.image(st, uint64(800+i), 1080, 1350, false); m != nil {
			in.MediaID = m.ID
		}
		p, err := x.Posts.Quip(ctx, st.c, st.u, in)
		x.must(0, err)
		for _, fan := range x.fans[:12+i*4] {
			x.rule(second(x.Posts.ToggleLike(ctx, fan, p.ID)))
		}
	}
	p, err := x.Posts.Quip(ctx, x.studios[4].c, x.studios[4].u, service.QuipInput{Body: "5 giờ 12 phút, cả con phố chỉ có tiếng chổi tre."})
	x.must(0, err)
	x.rule(second(x.Posts.ToggleLike(ctx, x.fans[2], p.ID)))
}

func (x *seeder) messages() {
	ctx, lam := x.ctx, x.studios[0]
	x.must(0, second(x.Messages.Broadcast(ctx, lam.c, lam.u, "paid", 0, "Tuần này mình gửi bưu thiếp đợt mới. Ai đổi địa chỉ thì cập nhật trước thứ sáu giúp mình nhé.")))
	conv, err := x.Messages.Start(ctx, lam.c.ID, x.fans[0].ID)
	x.must(0, err)
	for _, m := range []struct {
		from *domain.User
		text string
	}{{x.fans[0], "Chị ơi, bưu thiếp tháng này có cảnh sương không ạ?"}, {lam.u, "Có nhé, hai trong bốn mẫu là sương sớm."}, {x.fans[0], "Tuyệt quá, em đợi!"}} {
		x.must(0, second(x.Messages.Send(ctx, conv, m.from, service.MessageInput{Body: m.text, FromCreator: m.from == lam.u})))
	}
}

func (x *seeder) backOffice() {
	ctx := x.ctx
	// Support
	for i, q := range [][3]string{{"billing", "Tôi bị trừ tiền hai lần", "Hoá đơn hôm qua hiện hai dòng giống nhau, nhờ kiểm tra giúp."}, {"account", "Không nhận được email xác minh", "Tôi đã kiểm tra cả thư rác."}, {"creator", "Đổi loại tiền của trang", "Tôi muốn chuyển từ USD sang VND."}} {
		t, err := x.Support.Open(ctx, x.fans[5+i], q[0], q[1], q[2], "")
		x.must(0, err)
		if i == 1 && x.err == nil {
			x.must(0, x.Support.Reply(ctx, x.admin, t, "Chào bạn, chúng tôi vừa gửi lại email. Bạn kiểm tra giúp nhé.", true, false))
		}
	}
	// Reports, a strike with an appeal, held words
	comment, err := x.Store.Comments.First(ctx, repository.Order("id DESC"))
	x.must(0, err)
	post, err := x.Store.Posts.First(ctx, repository.Where("creator_id = ? AND access = 'public'", x.studios[6].c.ID))
	x.must(0, err)
	if x.err != nil {
		return
	}
	x.must(0, x.Moderation.Report(ctx, x.fans[8], "comment", comment.ID, domain.ReportReasons[0].Key, "Bình luận này lặp lại ở nhiều bài."))
	x.must(0, x.Moderation.Report(ctx, x.fans[9], "post", post.ID, domain.ReportReasons[1].Key, "Tôi thấy ảnh này ở trang khác."))
	x.must(0, x.Moderation.Strike(ctx, x.admin.ID, x.studios[6].c.ID, nil, "Dùng nhạc chưa có quyền trong một video"))
	strike, err := x.Store.Strikes.First(ctx, repository.Order("id DESC"))
	x.must(0, err)
	x.must(0, x.Moderation.Appeal(ctx, x.studios[6].c.ID, strike.ID, "Bản nhạc do bạn tôi sáng tác, tôi gửi kèm giấy cho phép."))
	x.must(0, x.Admin.SaveTerm(ctx, "lừa đảo", "hold"))
	x.must(0, x.Admin.SaveTerm(ctx, "casino", "reject"))
	// Money: a refund and an open dispute
	pays, err := x.Store.Payments.List(ctx, repository.Where("status = 'succeeded' AND creator_id = ?", x.studios[1].c.ID), repository.Order("id DESC"), repository.Limit(2))
	x.must(0, err)
	if len(pays) == 2 {
		x.must(0, x.Billing.Refund(ctx, pays[0].ID, 0, pays[0].Total, x.admin.ID, "Khách mua nhầm hạng"))
		x.must(0, x.Billing.OpenDispute(ctx, pays[1].ID, "Khách nói không nhận ra giao dịch"))
	}
	// A page waiting for review and one that was closed
	for i, name := range []string{"Vườn Chữ", "Trang Bị Khoá"} {
		u := x.user("Chủ trang "+strconv.Itoa(i+1), "")
		if x.err != nil {
			return
		}
		c, err := x.Creators.Create(ctx, u, name, domain.Slugify(name), "VND", 0, false)
		x.must(0, err)
		if x.err != nil {
			return
		}
		if i == 0 {
			x.must(0, second(x.Store.Creators.Update(ctx, map[string]any{"status_reason": "pending_review"}, repository.ByID(c.ID))))
			x.must(0, x.Creators.SubmitVerification(ctx, c, service.VerificationInput{Kind: "tax", LegalName: u.DisplayName, EntityType: "individual", Country: "VN", TaxForm: "vn_mst", Number: "MAU-8000000000"}))
		} else {
			x.must(0, x.Admin.SetCreatorStatus(ctx, c.ID, domain.CreatorSuspended, "Mạo danh một nghệ sĩ khác"))
		}
	}
	x.must(0, x.Admin.SaveAnnouncement(ctx, domain.Announcement{Title: "Bài ngắn đã có mặt", Body: "Đăng những khoảnh khắc ngắn, ai cũng xem được.", TitleEN: "Short videos now available!", BodyEN: "Post your short now!", LinkURL: "/quips", Audience: "all", Level: "info", StartsAt: domain.Now(), Active: true}))
	x.must(0, second(x.Admin.SaveArticle(ctx, x.admin, domain.Article{Kind: "news", Slug: "ra-mat-bai-ngan", Title: "Bài ngắn: những khoảnh khắc nhỏ", Section: "Sản phẩm", Excerpt: "Một cách nhẹ nhàng để người mới tìm thấy bạn.", BodyHTML: "<p>Bài ngắn luôn công khai và có thể đăng vào cộng đồng theo chủ đề.</p><p>Bạn cũng có thể trích một đoạn từ bài dài thành bài ngắn.</p>", Published: true})))
}

// orders shows how VNPay and MoMo orders end when no purchase comes out of them.
// They are written directly because the demo has no provider to talk to.
func (x *seeder) orders() {
	fan, now := x.fans[0], domain.Now()
	for i, o := range []struct {
		gateway, code, reason string
		status                domain.CheckoutStatus
		paid                  bool
	}{
		{"vnpay", "24", "Bạn đã huỷ thanh toán", domain.CheckoutFailed, false},
		{"momo", "", "Đã hết thời gian chờ thanh toán", domain.CheckoutExpired, false},
		{"vnpay", "00", "Hạng này vừa hết chỗ", domain.CheckoutRefunded, true},
		{"momo", "1080", "Cổng thanh toán từ chối yêu cầu hoàn tiền. Hãy kiểm tra giao dịch trên trang quản lý của cổng.", domain.CheckoutReview, true},
	} {
		s := x.studios[2+i]
		t := s.tiers[0]
		amount, err := x.Platform.Convert(x.ctx, t.PriceMinor, s.c.Currency, domain.ChargeCurrency)
		x.must(0, err)
		at := now.AddDate(0, 0, i-9)
		co := &domain.Checkout{Ref: "GTDEMO" + strconv.Itoa(1001+i), Gateway: o.gateway, UserID: fan.ID, CreatorID: s.c.ID, Kind: domain.PayMembership, Description: s.c.Name + " – " + t.Name, Total: t.PriceMinor, Currency: s.c.Currency, Amount: amount,
			Status: o.status, Code: o.code, Reason: o.reason, RetryURL: "/checkout/" + strconv.FormatInt(t.ID, 10), ExpiresAt: at.Add(15 * time.Minute)}
		co.CreatedAt = at
		if o.paid {
			co.GatewayRef, co.PaidAt = "DEMO"+strconv.Itoa(1+i), domain.Ptr(at.Add(2*time.Minute))
		}
		if x.err == nil {
			x.must(0, x.Store.Checkouts.Create(x.ctx, co))
		}
	}
}
