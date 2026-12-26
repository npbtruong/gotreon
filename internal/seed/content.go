package seed

import "github.com/npbtruong/gotreon/internal/domain"

type tierDef struct {
	name, text string
	price      int64
	benefits   []int // indexes into page.benefits
	seats      int64
	trial      int
	shipping   bool
}

type postDef struct{ kind, access, title, teaser, body string } // access: public | members | paid | tiers (second tier and up)

type page struct {
	owner, name, slug, tagline, category, currency, accent, style string
	colors                                                        palette
	about, tags                                                   string
	benefits                                                      []domain.Benefit
	tiers                                                         []tierDef
	posts                                                         []postDef
	comments                                                      []string
}

func benefit(kind, title string, deliverable bool) domain.Benefit {
	return domain.Benefit{Kind: kind, Title: title, Deliverable: deliverable}
}

var pages = []page{
	{owner: "Lam Nguyễn", name: "Mộc Lam", slug: "moc-lam", tagline: "Tranh minh hoạ về rừng, sương và những ngôi nhà nhỏ", category: "minh-hoa", currency: "VND", accent: "#176B55", style: "hills",
		colors:   palette{hex(0xF6E7C8), hex(0xEFB98B), hex(0xF7F3E3), hex(0x7FA58C), hex(0x123B35)},
		about:    "<p>Chào bạn, mình là Lam. Mình vẽ phong cảnh cao nguyên bằng màu nước và bút số.</p><p>Tiền ủng hộ giúp mình dành trọn hai ngày mỗi tuần cho bộ tranh dài <strong>Một năm trong rừng thông</strong>.</p><ul><li>Mỗi tháng 4 tranh mới</li><li>File gốc kèm lớp màu</li><li>Bưu thiếp in giấy mỹ thuật</li></ul>",
		tags:     "minh hoạ, màu nước, phong cảnh",
		benefits: []domain.Benefit{benefit("digital", "Hình nền độ phân giải cao mỗi tháng", false), benefit("digital", "File gốc kèm lớp và bộ cọ", false), benefit("community", "Phòng chat dành cho thành viên", false), benefit("physical", "Bưu thiếp in gửi tận nhà", true)},
		tiers:    []tierDef{{name: "Hạt mầm", text: "Đủ để mình mua giấy và màu.", price: 49000, benefits: []int{0}}, {name: "Tán lá", text: "Xem toàn bộ quá trình vẽ và tải file gốc.", price: 129000, benefits: []int{0, 1, 2}, trial: 7}, {name: "Cổ thụ", text: "Mỗi tháng một bưu thiếp ký tay.", price: 299000, benefits: []int{0, 1, 2, 3}, seats: 30, shipping: true}},
		posts: []postDef{
			{"text", "public", "Vì sao mình mở trang này", "", "<p>Ba năm qua mình vẽ xen giữa các dự án thuê ngoài. Trang này là cách để mình vẽ đều hơn, chậm hơn, và kể lại quá trình cho những người thật sự quan tâm.</p>"},
			{"image", "public", "Sương sớm ở đồi thông", "Bức đầu tiên của bộ tranh năm nay.", "<p>Mình ngồi chờ từ 4 giờ 30. Sương tan rất nhanh nên phải phác mảng lớn trước, chi tiết để về nhà vẽ tiếp.</p>"},
			{"image", "members", "Hình nền tháng: Con dốc sau nhà", "Hai kích thước cho điện thoại và máy tính.", "<p>Bấm vào ảnh để tải. Bản điện thoại để trống phía trên cho đồng hồ.</p>"},
			{"video", "paid", "Vẽ sương bằng ba lớp màu loãng", "Cách mình giữ độ trong khi chồng màu.", "<p>Trong video mình dùng đúng ba màu. Chờ khô hẳn giữa mỗi lớp là bước hay bị bỏ qua nhất.</p>"},
			{"image", "tiers", "File gốc: Trạm kiểm lâm bỏ hoang", "File nhiều lớp và bộ cọ mình dùng.", "<p>File có 24 lớp, đặt tên theo thứ tự vẽ. Bạn có thể dùng để học, xin đừng đăng lại nguyên bản.</p>"},
			{"poll", "members", "Tháng tới vẽ mùa nào?", "Bạn chọn, mình vẽ.", "<p>Kết quả quyết định bưu thiếp tháng sau.</p>"},
			{"text", "paid", "Nhật ký vẽ tuần 14: khi bố cục không chịu nghe lời", "Mình đã bỏ bức này hai lần.", "<p>Vấn đề nằm ở đường chân trời: nó cắt đúng giữa tranh. Kéo xuống một phần ba là mọi thứ ổn lại.</p>"},
			{"image", "public", "Bưu thiếp đợt này đã về tới xưởng in", "", "<p>Giấy 300gsm, in thử lần hai mới đúng màu xanh mình muốn.</p>"},
		},
		comments: []string{"Màu xanh lần này đẹp quá, nhìn mát cả người.", "Mình vừa in ra treo góc làm việc, cảm ơn Lam!", "Cho mình hỏi bạn dùng giấy gì vậy?", "Đợi bộ mùa mưa lâu lắm rồi.", "Xem xong muốn mua vé lên Đà Lạt luôn."}},
	{owner: "Hà Trần", name: "Sóng Đêm", slug: "song-dem", tagline: "Podcast kể chuyện thật của người làm ca đêm", category: "podcast", currency: "VND", accent: "#2864A5", style: "arcs",
		colors:   palette{hex(0x0F2540), hex(0x1D3F66), hex(0x2F6690), hex(0x81A4B8), hex(0xF1C27B)},
		about:    "<p>Mỗi tuần một cuộc trò chuyện với người làm việc khi thành phố đã ngủ: y tá, tài xế, thợ làm bánh, người gác đèn biển.</p>",
		tags:     "podcast, kể chuyện, đời sống",
		benefits: []domain.Benefit{benefit("digital", "Nghe sớm trước 3 ngày", false), benefit("digital", "Tập phụ mỗi tháng", false), benefit("community", "Gửi câu hỏi cho khách mời", false)},
		tiers:    []tierDef{{name: "Người nghe", text: "Nghe sớm mọi tập.", price: 39000, benefits: []int{0}}, {name: "Trực đêm", text: "Thêm tập phụ và phần hỏi đáp.", price: 99000, benefits: []int{0, 1, 2}}},
		posts: []postDef{
			{"audio", "public", "Tập 1: Chuyến xe cuối của chú Tư", "Bốn mươi năm lái xe, chú nhớ nhất một hành khách không lên xe.", "<p>Ghi âm tại bến lúc 23 giờ 40.</p>"},
			{"audio", "public", "Tập 2: Lò bánh mì số 5", "Mẻ đầu ra lò lúc 2 giờ sáng.", "<p>Cô Hạnh giải thích vì sao vỏ bánh kêu khi nguội.</p>"},
			{"audio", "paid", "Tập phụ: Phần cô Hạnh không muốn phát", "Cô đã đồng ý cho thành viên nghe.", "<p>Một câu chuyện về lần lò tắt giữa đêm mất điện.</p>"},
			{"audio", "members", "Tập 3: Phòng cấp cứu lúc 3 giờ", "Điều dưỡng Minh kể về sự im lặng.", "<p>Tên nhân vật đã được đổi theo yêu cầu.</p>"},
			{"text", "public", "Bộ thu âm mình đang dùng", "", "<p>Hai micro cài áo, một máy ghi âm cầm tay và rất nhiều pin dự phòng.</p>"},
			{"audio", "tiers", "Hỏi đáp tháng này: cách thuyết phục khách mời", "Mình trả lời 9 câu hỏi của bạn.", "<p>Câu ngắn nhất: đừng thuyết phục, hãy quay lại lần thứ ba.</p>"},
			{"audio", "public", "Tập 4: Người gác đèn biển", "Sóng to tới mức phải ghi âm trong tủ quần áo.", "<p>Phần nền tiếng sóng là thật.</p>"},
		},
		comments: []string{"Nghe trên đường về sau ca trực, thấy như đang kể chuyện mình.", "Đoạn cuối làm mình im lặng mất mấy phút.", "Tập này xứng đáng nghe lại lần hai.", "Âm thanh nền hay quá, không cần nhạc."}},
	{owner: "Cát Lê", name: "Lò Gốm Cát", slug: "lo-gom-cat", tagline: "Gốm thủ công, men tro và những mẻ nung hỏng", category: "thu-cong", currency: "VND", accent: "#926000", style: "tiles",
		colors:   palette{hex(0xF3E9DC), hex(0xC08552), hex(0x5E3023), hex(0x895737), hex(0xDAB49D)},
		about:    "<p>Xưởng nhỏ có hai người và một lò gas. Bọn mình ghi lại công thức men, cả mẻ thành công lẫn mẻ hỏng.</p>",
		tags:     "gốm, thủ công, men gốm",
		benefits: []domain.Benefit{benefit("digital", "Công thức men đầy đủ", false), benefit("event", "Buổi xem mở lò trực tuyến", false), benefit("physical", "Một chiếc chén mỗi quý", true)},
		tiers:    []tierDef{{name: "Đất", text: "Đọc nhật ký xưởng.", price: 59000, benefits: []int{1}}, {name: "Men", text: "Toàn bộ công thức và video.", price: 149000, benefits: []int{0, 1}}, {name: "Lửa", text: "Nhận chén từ mỗi mẻ đẹp.", price: 499000, benefits: []int{0, 1, 2}, seats: 12, shipping: true}},
		posts: []postDef{
			{"image", "public", "Mẻ nung số 41: gần như hỏng hết", "Và vì sao bọn mình vẫn đăng.", "<p>Nhiệt tăng quá nhanh ở 600 độ. 17 trong 20 món nứt.</p>"},
			{"text", "paid", "Men tro trấu: tỉ lệ sau 12 lần thử", "Bảng tỉ lệ và nhiệt độ.", "<ul><li>Tro trấu 45</li><li>Tràng thạch 35</li><li>Đất sét 20</li></ul><p>Nung 1.230 độ, giữ nhiệt 15 phút.</p>"},
			{"video", "members", "Vuốt chén trà trong 4 phút", "Không cắt dựng.", "<p>Chú ý ngón cái của tay trái: nó quyết định độ dày đáy.</p>"},
			{"image", "tiers", "Bản vẽ khuôn đĩa lá sen", "Kích thước thật, in A3.", "<p>Đã tính độ co 12%.</p>"},
			{"text", "public", "Mua đất ở đâu khi mới bắt đầu", "", "<p>Đừng mua 20kg ngay. Hãy xin 1kg và làm thử ba món.</p>"},
			{"poll", "public", "Màu nào cho bộ chén quý tới?", "", "<p>Cả ba đều đã nung thử thành công.</p>"},
		},
		comments: []string{"Cảm ơn vì đã chia sẻ cả mẻ hỏng.", "Công thức men tro mình thử được rồi!", "Chiếc chén quý trước vẫn là chiếc mình dùng mỗi sáng.", "Lò gas có ổn định hơn lò điện không ạ?"}},
	{owner: "An Bùi", name: "Byte & Bánh", slug: "byte-va-banh", tagline: "Practical Go and SQL lessons, one small project at a time", category: "cong-nghe", currency: "USD", accent: "#123B35", style: "tiles",
		colors:   palette{hex(0x123B35), hex(0x176B55), hex(0xC9EF6A), hex(0xE8F3ED), hex(0x0E2A26)},
		about:    "<p>I write short, finished projects instead of long courses. Every lesson ends with something you can run.</p><p>Members get the source code, the tests and my notes on what I would do differently.</p>",
		tags:     "golang, sql, backend",
		benefits: []domain.Benefit{benefit("digital", "Source code of every project", false), benefit("community", "Weekly code review thread", false), benefit("event", "Monthly live session", false)},
		tiers:    []tierDef{{name: "Reader", text: "All articles, no paywall surprises.", price: 400, benefits: []int{0}, trial: 7}, {name: "Builder", text: "Source code, reviews and live sessions.", price: 1200, benefits: []int{0, 1, 2}}, {name: "Team", text: "For small teams that learn together.", price: 4900, benefits: []int{0, 1, 2}, seats: 10}},
		posts: []postDef{
			{"text", "public", "Five SQLite settings I change on every project", "WAL, busy timeout and three more.", "<p>Defaults are safe, but they are tuned for a phone from 2004. Start with <strong>WAL</strong> and a busy timeout of five seconds.</p>"},
			{"text", "members", "Building a rate limiter in 60 lines", "Fixed window first, sliding window later.", "<p>Start with the simplest version that can be tested, then measure.</p>"},
			{"text", "paid", "A job queue without a message broker", "One table, one index, one loop.", "<p>The trick is the claim query: update first, read second.</p>"},
			{"livestream", "paid", "Live: reviewing three member projects", "Bring your questions.", "<p>We will look at error handling and package layout.</p>"},
			{"link", "public", "The Go memory model, explained by its authors", "Worth reading twice.", "<p>Read it once for the rules and once for the reasoning.</p>"},
			{"text", "tiers", "Project 7: invoices as PDF", "Full source and tests.", "<p>Money is stored in minor units. Rounding happens once, at the end.</p>"},
			{"poll", "members", "What should project 8 be?", "", "<p>Voting closes at the end of the week.</p>"},
		},
		comments: []string{"The claim query just clicked for me, thank you.", "Could you do a follow-up about migrations?", "Ran the tests on Windows too, all green.", "Short and useful. More of this please."}},
	{owner: "Linh Phạm", name: "Linh Phạm Photo", slug: "linh-pham-photo", tagline: "Ảnh đường phố lúc 5 giờ sáng", category: "nhiep-anh", currency: "VND", accent: "#B6413A", style: "hills",
		colors:   palette{hex(0x2B2D42), hex(0xE07A5F), hex(0xF4D58D), hex(0x8D5B4C), hex(0x1B1B2F)},
		about:    "<p>Mình chụp phố khi mọi người chưa thức hẳn. Ở đây có ảnh, câu chuyện và cả thông số máy.</p>",
		tags:     "nhiếp ảnh, đường phố, du lịch",
		benefits: []domain.Benefit{benefit("digital", "Ảnh kích thước lớn", false), benefit("digital", "Bộ màu chỉnh ảnh", false)},
		tiers:    []tierDef{{name: "Dậy sớm", text: "Ảnh kích thước lớn mỗi tuần.", price: 45000, benefits: []int{0}}, {name: "Ánh sáng đầu ngày", text: "Thêm bộ màu và buổi góp ý ảnh.", price: 119000, benefits: []int{0, 1}}},
		posts: []postDef{
			{"image", "public", "Chợ hoa trước giờ mở cửa", "Hai mươi phút ánh sáng đẹp nhất.", "<p>35mm, f/2, 1/125.</p>"},
			{"image", "paid", "Bộ ảnh: Người giao báo cuối cùng của khu phố", "12 ảnh và phần kể.", "<p>Bác Sáu đồng ý cho chụp sau tuần thứ ba.</p>"},
			{"text", "public", "Xin phép chụp người lạ như thế nào", "", "<p>Cười, chỉ vào máy ảnh, chờ gật đầu. Nếu lắc đầu thì cảm ơn và đi tiếp.</p>"},
			{"image", "members", "Bến phà ngày sương", "Ảnh nền cho máy tính.", "<p>Chụp ngược sáng, tăng sáng một nấc.</p>"},
			{"image", "tiers", "Bộ màu: Phố vàng", "Tệp cho Lightroom.", "<p>Giảm cân bằng trắng 300 trước khi áp dụng.</p>"},
		},
		comments: []string{"Ánh sáng tấm số 3 quá đẹp.", "Đọc xong thấy muốn dậy sớm hơn.", "Bác Sáu nhìn hiền thật."}},
	{owner: "Duy Võ", name: "Trạm Nhạc 9", slug: "tram-nhac-9", tagline: "Nhạc không lời để làm việc và ngủ", category: "am-nhac", currency: "VND", accent: "#176B55", style: "bars",
		colors:   palette{hex(0xE8F3ED), hex(0xF2F8DC), hex(0x176B55), hex(0x123B35), hex(0xE4B94F), hex(0x8FB996)},
		about:    "<p>Mỗi tuần một bản nhạc mới, thu bằng đàn thật trong phòng 9 mét vuông.</p>",
		tags:     "nhạc không lời, guitar, thư giãn",
		benefits: []domain.Benefit{benefit("digital", "Tải nhạc chất lượng gốc", false), benefit("digital", "Bản nhạc và hợp âm", false), benefit("credit", "Tên bạn trong phần cảm ơn", false)},
		tiers:    []tierDef{{name: "Khán giả", text: "Tải mọi bản nhạc.", price: 35000, benefits: []int{0}}, {name: "Ban nhạc", text: "Thêm bản nhạc và hợp âm.", price: 89000, benefits: []int{0, 1, 2}}},
		posts: []postDef{
			{"audio", "public", "Mưa trên mái tôn", "Guitar và tiếng mưa thật.", "<p>Micro đặt ở cửa sổ, đàn ở góc phòng.</p>"},
			{"audio", "members", "Bản nháp số 12", "Chưa có tên, bạn đặt giúp nhé.", "<p>Viết tên vào phần bình luận.</p>"},
			{"audio", "paid", "Đường ray (bản đầy đủ)", "Thêm hai phút so với bản công khai.", "<p>Phần cuối chỉ có một nốt ngân.</p>"},
			{"text", "tiers", "Hợp âm: Mưa trên mái tôn", "Kèm cách bấm dễ hơn.", "<p>Capo ngăn 2. Vòng chính: Em7, Cadd9, G, D/F#.</p>"},
			{"audio", "public", "Quán cà phê sau giờ đóng cửa", "", "<p>Bản này thu một lần duy nhất.</p>"},
		},
		comments: []string{"Mở vòng lặp cả buổi chiều.", "Con mình ngủ được nhờ bài này.", "Đặt tên là Bậc Thềm đi anh!"}},
	{owner: "Khói Đặng", name: "Bếp Khói", slug: "bep-khoi", tagline: "Món nhà quê nấu bằng bếp củi", category: "video", currency: "VND", accent: "#B7791F", style: "petals",
		colors:   palette{hex(0xFFF3D6), hex(0xF7D08A), hex(0xE07A3F), hex(0x7A9E5A), hex(0xB6413A), hex(0x4E6E3A)},
		about:    "<p>Công thức của bà ngoại, cân đo lại bằng gram để ai cũng nấu được.</p>",
		tags:     "nấu ăn, bếp củi, công thức",
		benefits: []domain.Benefit{benefit("digital", "Công thức in được", false), benefit("digital", "Video không quảng cáo", false)},
		tiers:    []tierDef{{name: "Nhóm lửa", text: "Công thức in được.", price: 29000, benefits: []int{0}}, {name: "Mâm cơm", text: "Mọi video và công thức.", price: 79000, benefits: []int{0, 1}}},
		posts: []postDef{
			{"video", "public", "Cá kho tộ, lửa nhỏ 90 phút", "Bí quyết nằm ở nước màu.", "<p>Thắng đường tới khi có màu cánh gián rồi mới cho cá.</p>"},
			{"text", "paid", "Công thức: Canh chua bông so đũa", "Định lượng cho 4 người.", "<ul><li>Cá 500g</li><li>Me 40g</li><li>Bông so đũa 150g</li></ul>"},
			{"image", "public", "Xây lại bếp củi", "", "<p>Gạch cũ, đất sét và hai ngày cuối tuần.</p>"},
			{"text", "members", "Muối dưa không bị khú", "", "<p>Nước muối 5%, đun sôi để nguội hẳn.</p>"},
		},
		comments: []string{"Nấu theo thành công ngay lần đầu.", "Nhớ bếp của ngoại quá.", "Cho em hỏi thay me bằng sấu được không?"}},
	{owner: "Phong Hồ", name: "Pixel Rừng", slug: "pixel-rung", tagline: "Making a cosy forest game, in public", category: "tro-choi", currency: "USD", accent: "#217A53", style: "petals",
		colors:   palette{hex(0x0B3D2E), hex(0x145C43), hex(0x3E8E5A), hex(0xC9EF6A), hex(0xE4B94F), hex(0x2F6F4F)},
		about:    "<p>A two-person team building a quiet game about looking after a forest. Members play every build first.</p>",
		tags:     "gamedev, pixel art, indie",
		benefits: []domain.Benefit{benefit("digital", "Early builds", false), benefit("credit", "Your name in the credits", false), benefit("community", "Design votes", false)},
		tiers:    []tierDef{{name: "Seedling", text: "Dev diary and votes.", price: 300, benefits: []int{2}}, {name: "Ranger", text: "Play every build early.", price: 900, benefits: []int{0, 1, 2}, trial: 7}},
		posts: []postDef{
			{"text", "public", "Devlog 1: a game where nothing chases you", "", "<p>Our first rule: the player is never in a hurry.</p>"},
			{"image", "members", "Animal sketches", "Which one should we animate first?", "<p>The fox wins every internal vote.</p>"},
			{"text", "paid", "Devlog 6: why we removed the timer", "It was fun for us and stressful for everyone else.", "<p>Test sessions got 40% longer after the change.</p>"},
			{"text", "tiers", "Build 0.4 is ready", "Download and known issues.", "<p>Save files from 0.3 still work.</p>"},
			{"poll", "members", "Rain: every day or once a week?", "", "<p>We like both. You decide.</p>"},
		},
		comments: []string{"The fox, obviously.", "Played for two hours and forgot dinner.", "Removing the timer was the right call."}},
}

var fanNames = []string{"Minh Anh", "Thảo Vy", "Quốc Bảo", "Hoàng Nam", "Ngọc Mai", "Tuấn Kiệt", "Phương Uyên", "Đức Huy", "Khánh Linh", "Gia Hân", "Trọng Nghĩa", "Bích Ngọc", "Hải Đăng", "Thu Trang", "Văn Toàn", "Yến Nhi",
	"Thành Đạt", "Mỹ Duyên", "Nhật Minh", "Kim Chi", "Hữu Phước", "Diệu Linh", "Tiến Dũng", "Hồng Nhung", "Xuân Trường", "Bảo Châu", "Công Vinh", "Lan Hương", "Sarah Miller", "James Carter", "Emma Wilson", "Lucas Martin", "Thanh Tùng", "Ánh Tuyết", "Quang Hải", "Trúc Quỳnh"}
