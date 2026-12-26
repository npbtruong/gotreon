-- +goose Up
-- Reference data every installation needs. Demo content lives in cmd/seed.

INSERT INTO staff_roles (name, description, permissions, is_system, created_at, updated_at) VALUES
    ('Chủ sở hữu', 'Toàn quyền hệ thống', '["*"]', 1, strftime('%Y-%m-%d %H:%M:%S+00:00','now'), strftime('%Y-%m-%d %H:%M:%S+00:00','now')),
    ('Kiểm duyệt viên', 'Xử lý báo cáo và nội dung', '["dashboard.view", "content.moderate", "reports.manage", "creators.manage"]', 0, strftime('%Y-%m-%d %H:%M:%S+00:00','now'), strftime('%Y-%m-%d %H:%M:%S+00:00','now')),
    ('Tài chính', 'Giao dịch, chi trả, xác minh', '["dashboard.view", "finance.view", "finance.refund", "payouts.manage", "verifications.manage"]', 0, strftime('%Y-%m-%d %H:%M:%S+00:00','now'), strftime('%Y-%m-%d %H:%M:%S+00:00','now')),
    ('Hỗ trợ khách hàng', 'Yêu cầu hỗ trợ và người dùng', '["dashboard.view", "support.manage", "users.manage", "finance.view"]', 0, strftime('%Y-%m-%d %H:%M:%S+00:00','now'), strftime('%Y-%m-%d %H:%M:%S+00:00','now')),
    ('Biên tập viên', 'Trợ giúp, tin tức, thông báo', '["dashboard.view", "cms.manage", "marketing.manage"]', 0, strftime('%Y-%m-%d %H:%M:%S+00:00','now'), strftime('%Y-%m-%d %H:%M:%S+00:00','now'));

-- Fees are basis points; processing_fixed is in US cents.
INSERT INTO plans (code, name, description, fee_bps, processing_bps, processing_fixed, is_default, active, position, created_at, updated_at) VALUES
    ('standard', 'Tiêu chuẩn', 'Đầy đủ công cụ cho nhà sáng tạo độc lập', 800, 290, 30, 1, 1, 0, strftime('%Y-%m-%d %H:%M:%S+00:00','now'), strftime('%Y-%m-%d %H:%M:%S+00:00','now')),
    ('premium', 'Cao cấp', 'Hỗ trợ ưu tiên và quản lý nhóm', 1100, 290, 30, 0, 1, 1, strftime('%Y-%m-%d %H:%M:%S+00:00','now'), strftime('%Y-%m-%d %H:%M:%S+00:00','now')),
    ('partner', 'Đối tác', 'Dành cho trang được mời hợp tác', 500, 290, 30, 0, 1, 2, strftime('%Y-%m-%d %H:%M:%S+00:00','now'), strftime('%Y-%m-%d %H:%M:%S+00:00','now'));

-- Exchange rates are only defaults: staff maintain them under /admin/finance/settings.
INSERT INTO currencies (code, name, rate_to_usd, min_price, min_payout, active) VALUES
    ('USD', 'US Dollar', 1, 100, 1000, 1),
    ('EUR', 'Euro', 1.08, 100, 1000, 1),
    ('GBP', 'British Pound', 1.27, 100, 1000, 1),
    ('AUD', 'Australian Dollar', 0.66, 100, 1500, 1),
    ('CAD', 'Canadian Dollar', 0.73, 100, 1500, 1),
    ('SGD', 'Singapore Dollar', 0.75, 100, 1500, 1),
    ('JPY', 'Japanese Yen', 0.0067, 150, 1500, 1),
    ('KRW', 'Korean Won', 0.00072, 1500, 15000, 1),
    ('VND', 'Việt Nam Đồng', 4e-05, 20000, 200000, 1);

INSERT INTO tax_rates (country, name, rate_bps, active, created_at, updated_at) VALUES
    ('VN', 'VAT', 1000, 0, strftime('%Y-%m-%d %H:%M:%S+00:00','now'), strftime('%Y-%m-%d %H:%M:%S+00:00','now')),
    ('DE', 'MwSt.', 1900, 1, strftime('%Y-%m-%d %H:%M:%S+00:00','now'), strftime('%Y-%m-%d %H:%M:%S+00:00','now')),
    ('FR', 'TVA', 2000, 1, strftime('%Y-%m-%d %H:%M:%S+00:00','now'), strftime('%Y-%m-%d %H:%M:%S+00:00','now')),
    ('GB', 'VAT', 2000, 1, strftime('%Y-%m-%d %H:%M:%S+00:00','now'), strftime('%Y-%m-%d %H:%M:%S+00:00','now')),
    ('SG', 'GST', 900, 1, strftime('%Y-%m-%d %H:%M:%S+00:00','now'), strftime('%Y-%m-%d %H:%M:%S+00:00','now')),
    ('AU', 'GST', 1000, 1, strftime('%Y-%m-%d %H:%M:%S+00:00','now'), strftime('%Y-%m-%d %H:%M:%S+00:00','now'));

INSERT INTO categories (slug, name, icon, description, position, active, created_at, updated_at) VALUES
    ('podcast', 'Podcast & Âm thanh', 'podcast', 'Chương trình, kể chuyện, radio', 0, 1, strftime('%Y-%m-%d %H:%M:%S+00:00','now'), strftime('%Y-%m-%d %H:%M:%S+00:00','now')),
    ('video', 'Video & Phim', 'video', 'Phim ngắn, vlog, tài liệu', 1, 1, strftime('%Y-%m-%d %H:%M:%S+00:00','now'), strftime('%Y-%m-%d %H:%M:%S+00:00','now')),
    ('am-nhac', 'Âm nhạc', 'music', 'Nhạc sĩ, ban nhạc, nhà sản xuất', 2, 1, strftime('%Y-%m-%d %H:%M:%S+00:00','now'), strftime('%Y-%m-%d %H:%M:%S+00:00','now')),
    ('minh-hoa', 'Minh hoạ & Hội hoạ', 'palette', 'Tranh, truyện tranh, thiết kế', 3, 1, strftime('%Y-%m-%d %H:%M:%S+00:00','now'), strftime('%Y-%m-%d %H:%M:%S+00:00','now')),
    ('viet-lach', 'Viết lách', 'newspaper', 'Truyện, thơ, bản tin', 4, 1, strftime('%Y-%m-%d %H:%M:%S+00:00','now'), strftime('%Y-%m-%d %H:%M:%S+00:00','now')),
    ('tro-choi', 'Trò chơi', 'puzzle', 'Làm game, nhập vai, streamer', 5, 1, strftime('%Y-%m-%d %H:%M:%S+00:00','now'), strftime('%Y-%m-%d %H:%M:%S+00:00','now')),
    ('giao-duc', 'Giáo dục', 'book-open', 'Khoá học, ngôn ngữ, khoa học', 6, 1, strftime('%Y-%m-%d %H:%M:%S+00:00','now'), strftime('%Y-%m-%d %H:%M:%S+00:00','now')),
    ('nhiep-anh', 'Nhiếp ảnh', 'image', 'Ảnh đường phố, chân dung, du lịch', 7, 1, strftime('%Y-%m-%d %H:%M:%S+00:00','now'), strftime('%Y-%m-%d %H:%M:%S+00:00','now')),
    ('thu-cong', 'Thủ công', 'scissors', 'Đan móc, mộc, gốm', 8, 1, strftime('%Y-%m-%d %H:%M:%S+00:00','now'), strftime('%Y-%m-%d %H:%M:%S+00:00','now')),
    ('cong-nghe', 'Công nghệ', 'code', 'Lập trình, phần cứng, mã nguồn mở', 9, 1, strftime('%Y-%m-%d %H:%M:%S+00:00','now'), strftime('%Y-%m-%d %H:%M:%S+00:00','now')),
    ('suc-khoe', 'Sức khoẻ', 'activity', 'Thể thao, yoga, tinh thần', 10, 1, strftime('%Y-%m-%d %H:%M:%S+00:00','now'), strftime('%Y-%m-%d %H:%M:%S+00:00','now')),
    ('cong-dong', 'Cộng đồng', 'handshake', 'Dự án phi lợi nhuận, địa phương', 11, 1, strftime('%Y-%m-%d %H:%M:%S+00:00','now'), strftime('%Y-%m-%d %H:%M:%S+00:00','now'));

INSERT INTO feature_flags (key, description, enabled, rollout, updated_at) VALUES
    ('chats', 'Phòng chat cộng đồng', 1, 100, strftime('%Y-%m-%d %H:%M:%S+00:00','now')),
    ('shop', 'Cửa hàng sản phẩm số', 1, 100, strftime('%Y-%m-%d %H:%M:%S+00:00','now')),
    ('livestreams', 'Phát trực tiếp', 1, 100, strftime('%Y-%m-%d %H:%M:%S+00:00','now')),
    ('niches', 'Cộng đồng theo chủ đề', 1, 100, strftime('%Y-%m-%d %H:%M:%S+00:00','now')),
    ('gifts', 'Quà tặng thành viên', 1, 100, strftime('%Y-%m-%d %H:%M:%S+00:00','now')),
    ('quips', 'Bài ngắn', 1, 100, strftime('%Y-%m-%d %H:%M:%S+00:00','now')),
    ('public_api', 'API công khai và OAuth', 1, 100, strftime('%Y-%m-%d %H:%M:%S+00:00','now')),
    ('automations', 'Tin nhắn tự động', 1, 100, strftime('%Y-%m-%d %H:%M:%S+00:00','now'));

INSERT INTO articles (kind, slug, title, section, excerpt, body_html, published, position, author_id, created_at, updated_at) VALUES
    ('page', 'about', 'Về Gotreon', '', 'Gotreon là nơi nhà sáng tạo độc lập xây dựng cộng đồng và nhận hỗ trợ đều đặn từ người hâm mộ.', '<p>Gotreon giúp nhà sáng tạo có thu nhập ổn định từ chính những người yêu quý tác phẩm của họ. Bạn sở hữu mối quan hệ với cộng đồng, tự đặt giá và tự quyết định nội dung nào dành cho ai.</p><h2>Chúng tôi tin rằng</h2><ul><li>Tác phẩm tốt cần thời gian, và thời gian cần được trả công.</li><li>Người hâm mộ là cộng đồng, không phải lượt xem.</li><li>Phí phải rõ ràng trước khi bạn bấm thanh toán.</li></ul>', 1, 0, 0, strftime('%Y-%m-%d %H:%M:%S+00:00','now'), strftime('%Y-%m-%d %H:%M:%S+00:00','now')),
    ('page', 'terms', 'Điều khoản sử dụng', '', '', '<p>Đây là nội dung mẫu. Hãy thay bằng điều khoản đã được luật sư của bạn duyệt trước khi vận hành thật.</p><h2>Tài khoản</h2><p>Bạn chịu trách nhiệm bảo mật tài khoản và mọi hoạt động diễn ra trên đó.</p><h2>Thanh toán</h2><p>Gói thành viên tự động gia hạn cho đến khi bạn huỷ. Bạn có thể huỷ bất cứ lúc nào và vẫn giữ quyền truy cập đến hết kỳ đã trả.</p>', 1, 1, 0, strftime('%Y-%m-%d %H:%M:%S+00:00','now'), strftime('%Y-%m-%d %H:%M:%S+00:00','now')),
    ('page', 'privacy', 'Chính sách riêng tư', '', '', '<p>Đây là nội dung mẫu. Hãy thay bằng chính sách đã được luật sư của bạn duyệt trước khi vận hành thật.</p><h2>Dữ liệu chúng tôi lưu</h2><p>Hồ sơ, lịch sử thanh toán, nội dung bạn đăng. Chúng tôi không lưu số thẻ.</p><h2>Quyền của bạn</h2><p>Bạn có thể tải bản sao dữ liệu hoặc yêu cầu xoá tài khoản trong Cài đặt → Riêng tư.</p>', 1, 2, 0, strftime('%Y-%m-%d %H:%M:%S+00:00','now'), strftime('%Y-%m-%d %H:%M:%S+00:00','now')),
    ('page', 'guidelines', 'Tiêu chuẩn cộng đồng', '', '', '<p>Hãy tôn trọng nhau. Chúng tôi gỡ nội dung quấy rối, thù ghét, lừa đảo, gây hại cho trẻ em và vi phạm bản quyền.</p><h2>Cảnh cáo</h2><p>Mỗi cảnh cáo có hiệu lực 3 tháng. Trang nhận đủ số cảnh cáo tối đa sẽ bị khoá. Bạn được khiếu nại mỗi cảnh cáo một lần.</p>', 1, 3, 0, strftime('%Y-%m-%d %H:%M:%S+00:00','now'), strftime('%Y-%m-%d %H:%M:%S+00:00','now')),
    ('help', 'bat-dau-tham-gia', 'Tham gia một trang sáng tạo', 'Thành viên', 'Cách theo dõi miễn phí hoặc chọn hạng trả phí.', '<p>Mở trang của nhà sáng tạo, bấm <strong>Tham gia miễn phí</strong> để theo dõi, hoặc chọn một hạng để mở khoá nội dung riêng.</p>', 1, 4, 0, strftime('%Y-%m-%d %H:%M:%S+00:00','now'), strftime('%Y-%m-%d %H:%M:%S+00:00','now')),
    ('help', 'huy-goi-thanh-vien', 'Huỷ, tạm dừng hoặc đổi hạng', 'Thành viên', 'Bạn giữ quyền truy cập đến hết kỳ đã trả.', '<p>Vào <strong>Cài đặt → Gói thành viên</strong>, chọn gói cần đổi. Nâng hạng có hiệu lực ngay và trừ phần giá trị chưa dùng. Hạ hạng có hiệu lực từ kỳ sau.</p>', 1, 5, 0, strftime('%Y-%m-%d %H:%M:%S+00:00','now'), strftime('%Y-%m-%d %H:%M:%S+00:00','now')),
    ('help', 'thanh-toan-that-bai', 'Khi thanh toán không thành công', 'Thanh toán', 'Hệ thống thử lại sau 1, 3 và 5 ngày.', '<p>Trong thời gian thử lại bạn vẫn xem được nội dung. Cập nhật thẻ trong trang gói thành viên để thanh toán lại ngay.</p>', 1, 6, 0, strftime('%Y-%m-%d %H:%M:%S+00:00','now'), strftime('%Y-%m-%d %H:%M:%S+00:00','now')),
    ('help', 'tang-qua', 'Tặng và nhận quà', 'Thành viên', 'Mua 1–12 tháng thành viên cho người khác.', '<p>Trên trang nhà sáng tạo, chọn <strong>Tặng quà</strong>. Người nhận nhập mã tại <strong>/gift</strong>. Nếu họ đang trả phí, lần thu tiếp theo sẽ được dời lại.</p>', 1, 7, 0, strftime('%Y-%m-%d %H:%M:%S+00:00','now'), strftime('%Y-%m-%d %H:%M:%S+00:00','now')),
    ('help', 'tao-hang-thanh-vien', 'Tạo hạng thành viên', 'Nhà sáng tạo', 'Đặt giá, quyền lợi, số chỗ và dùng thử.', '<p>Trong Studio, mở <strong>Hạng & quyền lợi</strong>. Đổi giá chỉ áp dụng cho thành viên mới, người cũ giữ giá cũ.</p>', 1, 8, 0, strftime('%Y-%m-%d %H:%M:%S+00:00','now'), strftime('%Y-%m-%d %H:%M:%S+00:00','now')),
    ('help', 'chi-tra', 'Nhận tiền chi trả', 'Nhà sáng tạo', 'Xác minh danh tính, thêm tài khoản và rút tiền.', '<p>Tiền từ mỗi giao dịch được giữ vài ngày để phòng hoàn tiền, sau đó chuyển vào số dư khả dụng. Bạn có thể rút thủ công hoặc bật chi trả tự động hằng tháng.</p>', 1, 9, 0, strftime('%Y-%m-%d %H:%M:%S+00:00','now'), strftime('%Y-%m-%d %H:%M:%S+00:00','now')),
    ('help', 'podcast-rss', 'Nghe podcast riêng tư bằng ứng dụng khác', 'Thành viên', 'Mỗi thành viên có một đường dẫn RSS riêng.', '<p>Mở tab <strong>Podcast</strong> trên trang nhà sáng tạo và sao chép đường dẫn RSS của bạn vào ứng dụng nghe podcast. Không chia sẻ đường dẫn này.</p>', 1, 10, 0, strftime('%Y-%m-%d %H:%M:%S+00:00','now'), strftime('%Y-%m-%d %H:%M:%S+00:00','now')),
    ('news', 'chao-mung-den-voi-gotreon', 'Chào mừng đến với Gotreon', 'Tin sản phẩm', 'Nền tảng đã mở cửa cho nhà sáng tạo đầu tiên.', '<p>Hôm nay Gotreon mở cửa. Tạo trang, đặt hạng thành viên và mời những người hâm mộ đầu tiên của bạn.</p>', 1, 11, 0, strftime('%Y-%m-%d %H:%M:%S+00:00','now'), strftime('%Y-%m-%d %H:%M:%S+00:00','now'));

-- +goose Down
DELETE FROM articles;
DELETE FROM feature_flags;
DELETE FROM categories;
DELETE FROM tax_rates;
DELETE FROM currencies;
DELETE FROM plans;
DELETE FROM staff_roles;
