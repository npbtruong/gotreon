# Tính năng: Patreon có gì, Gotreon làm đến đâu

## Patreon là gì, nói ngắn gọn

Patreon là nơi người hâm mộ trả tiền đều đặn cho một nhà sáng tạo. Nhà sáng tạo mở một trang, đặt vài hạng giá (ví dụ 50.000 ₫ và 150.000 ₫ mỗi tháng), mỗi hạng có quyền lợi riêng. Người ủng hộ chọn hạng, bị trừ tiền mỗi tháng hoặc mỗi năm, và xem được nội dung khoá. Patreon giữ một phần phí rồi chuyển phần còn lại cho nhà sáng tạo.

Có bốn nhóm người dùng:

- **Người hâm mộ**: tìm trang, tham gia, xem nội dung, trò chuyện, quản lý gói.
- **Nhà sáng tạo**: đăng bài, bán hạng và sản phẩm, xem số liệu, rút tiền.
- **Nhóm của nhà sáng tạo**: người được mời quản lý trang với quyền giới hạn.
- **Đội vận hành nền tảng**: kiểm duyệt, tài chính, hỗ trợ. Người ngoài không thấy khu quản trị thật của Patreon, nên phần này do Gotreon tự thiết kế.

## Cách đọc bảng

- **Có**: dùng được, có trong bộ test mở mọi trang và gửi mọi biểu mẫu.
- **Có, giới hạn**: dùng được nhưng khác bản gốc, lý do ghi ở cột ghi chú.

Không nằm trong phạm vi: ứng dụng điện thoại và thông báo đẩy, nối sẵn với dịch vụ của bên khác, bán hàng in theo yêu cầu, thu tiền theo từng tác phẩm. Bản web chạy tốt trên điện thoại; hệ thống khác nối vào qua API và webhook.

Danh sách tính năng Patreon lấy từ các nguồn ở cuối trang, tra vào tháng 12/2026. Một số trang trợ giúp của Patreon không mở được nên chỉ đọc qua phần tóm tắt của công cụ tìm kiếm; các tính năng mới của năm 2026 có thể thiếu chi tiết.

## Người hâm mộ

| Tính năng | Gotreon | Ở đâu, ghi chú |
|---|---|---|
| Đăng ký, đăng nhập, quên mật khẩu, xác minh email | Có | `/register`, `/login` |
| Đăng nhập bằng liên kết gửi qua email | Có | `/login` |
| Đăng nhập bằng Google | Có, giới hạn | Cần khoá OAuth; chưa thử với khoá thật |
| Xác thực hai lớp, mã dự phòng, quản lý thiết bị | Có | `/settings/security` |
| Khám phá theo lĩnh vực, tìm kiếm, gợi ý khi gõ | Có | `/explore`, `/search` |
| Đề xuất bài viết và nhà sáng tạo | Có | Theo lĩnh vực, độ phổ biến và trang đang theo dõi, không dùng học máy |
| Trang chủ với bài mới từ các trang đã tham gia | Có | `/home` |
| Bài ngắn công khai (Quips) | Có | `/quips`, gọi là "Bài ngắn" |
| Cộng đồng theo chủ đề (Niches) | Có | `/niches`, gọi là "Cộng đồng" |
| Tham gia miễn phí | Có | Nút trên trang sáng tạo |
| Tham gia trả phí theo tháng hoặc năm, trả cao hơn giá hạng | Có | `/checkout/:hạng` |
| Trả qua VNPay, MoMo | Có, khi đã điền khoá | Khách trả ở trang của cổng, tự thanh toán từng kỳ |
| Dùng thử miễn phí, mã ưu đãi | Có | Nhập ở trang thanh toán |
| Đổi hạng, tạm dừng, huỷ, tham gia lại | Có | `/settings/memberships` |
| Quà tặng thành viên 1–12 tháng (cùng hạng: cộng tháng; hạng thấp hơn: cộng thời gian theo giá trị; hạng cao hơn: dùng trước rồi trở lại hạng cũ) | Có | Trang tặng quà của từng nhà sáng tạo |
| Mua lẻ bài viết, bộ sưu tập, sản phẩm số | Có | `/shop`, thư viện đã mua |
| Xem video, nghe âm thanh, nhớ vị trí đang xem, đổi tốc độ, phụ đề | Có | Phát tệp gốc, không chuyển mã nhiều độ phân giải |
| Podcast riêng tư qua RSS cho ứng dụng nghe khác | Có | Mỗi thành viên một đường dẫn riêng |
| Phát trực tiếp, chat trực tiếp, hỏi đáp có bình chọn câu hỏi | Có, giới hạn | Nhúng luồng YouTube hoặc Vimeo, không tự nhận luồng video |
| Buổi ra mắt có đếm ngược | Có | Bài hẹn giờ dạng ra mắt |
| Bình luận, trả lời, thích, bình chọn, lưu bài | Có | Trang bài viết |
| Phòng chat, nhắc tên, tin nhắn riêng | Có | `/chats`, `/messages`, cập nhật tức thì |
| Thông báo trong ứng dụng và email, tắt từng loại | Có | `/settings/notifications` |
| Thẻ thanh toán, hoá đơn, địa chỉ nhận hàng | Có | `/settings/billing`, `/settings/addresses` |
| Hồ sơ công khai của người hâm mộ | Có | `/u/:tên` |
| Tải dữ liệu cá nhân, tạm ngưng, xoá tài khoản | Có | `/settings/privacy` |
| Báo cáo vi phạm, chặn, trung tâm trợ giúp, gửi yêu cầu hỗ trợ | Có | `/help`, nút báo cáo ở mọi nội dung |
| Tour tổng quan cho khách, người hâm mộ, Studio và quản trị | Có | Tự mở một lần ở `/`, `/home`, `/studio`, `/admin`; xem lại bằng dòng Tour tổng quan trong menu tài khoản (Studio, quản trị) hoặc ở chân trang |
| Hướng dẫn riêng cho từng trang | Có | Nút dấu hỏi ở góc phải dưới, chỉ nói về trang đang mở và không tự hiện |

## Nhà sáng tạo

| Tính năng | Gotreon | Ở đâu, ghi chú |
|---|---|---|
| Trang riêng: ảnh bìa, màu, giới thiệu, liên kết, thẻ | Có | `/studio/page` |
| Danh sách việc cần làm trước khi mở trang | Có | `/studio` |
| Hạng: giá tháng và năm, quyền lợi, giới hạn chỗ, dùng thử, lời chào, thứ tự, lưu trữ | Có | `/studio/tiers` |
| Bài viết chữ, ảnh, video, âm thanh, liên kết, bình chọn, phát trực tiếp | Có | `/studio/posts/new` |
| Chọn người xem: công khai, mọi thành viên, trả phí, từng hạng, chỉ người mua | Có | Trình soạn bài |
| Xem trước cho người chưa tham gia, tệp đính kèm, thẻ, hẹn giờ, mở công khai sau một thời gian | Có | Trình soạn bài |
| Cắt clip từ video, trích bài dài thành bài ngắn | Có, giới hạn | Cần `ffmpeg`; người dùng tự chọn đoạn, không có gợi ý tự động |
| Bộ sưu tập, thư viện tệp, ghim, nhân bản | Có | `/studio/collections`, `/studio/media` |
| Đồng tác giả, giới thiệu trang khác, chia sẻ bài của trang khác | Có | `/studio/collabs`, `/studio/recommendations` |
| Nhập bài từ RSS | Có | `/studio/posts` |
| Quản lý thành viên: bộ lọc, nhóm lưu sẵn, ghi chú, chặn, xuất CSV | Có | `/studio/audience` |
| Giao quyền lợi theo tháng, danh sách đủ điều kiện, mã vận đơn, xuất CSV | Có | `/studio/deliveries` |
| Tin nhắn riêng, gửi hàng loạt theo nhóm | Có | `/studio/messages` |
| Tin nhắn tự động khi tham gia, huỷ, đổi hạng | Có | `/studio/automations` |
| Phòng chat theo hạng, kiểm duyệt, từ khoá chặn, cấm | Có | `/studio/chats`, `/studio/settings` |
| Duyệt, ghim, ẩn bình luận | Có | `/studio/comments` |
| Khuyến mãi phần trăm, thời hạn, giữ chân người sắp rời đi | Có | `/studio/promotions` |
| Tặng gói cho người hâm mộ | Có | `/studio/gifts` |
| Cửa hàng số, đơn hàng, hoàn tiền | Có | `/studio/shop`, `/studio/sales` |
| Mục tiêu, cột mốc | Có | `/studio/goals` |
| Phân tích: thu nhập theo hạng và nguồn, tăng giảm thành viên, tỉ lệ rời đi, lý do huỷ, lượt xem, dùng thử, thử thu lại | Có | `/studio/insights` |
| Số dư, rút tiền thủ công hoặc tự động, sao kê | Có, giới hạn | Nhân sự ghi nhận chuyển khoản bằng tay ở `/admin/payouts` |
| Xác minh danh tính, thông tin thuế | Có, giới hạn | Nhân sự duyệt tay; không tạo mẫu thuế của từng nước |
| Nhóm quản lý với bốn vai trò: quản trị, biên tập, điều hành, phân tích | Có | `/studio/team` |
| Tạm dừng thu tiền toàn trang | Có | `/studio/settings` |
| Nút nhúng cho website khác | Có | `/widget/:trang` |
| API và OAuth, webhook có chữ ký và gửi lại | Có | `/api/v1`, `/studio/webhooks` |

## Quản trị nền tảng

| Mảng | Có gì | Ở đâu |
|---|---|---|
| Tổng quan | Doanh thu, phí, thành viên, việc cần xử lý, trang bán chạy | `/admin` |
| Người dùng | Tìm, khoá, mở khoá, xác minh email, gỡ hai lớp, đăng xuất mọi thiết bị, nhắn tin, đăng nhập thay để hỗ trợ (có ghi nhật ký) | `/admin/users` |
| Nhà sáng tạo | Duyệt trang, khoá, gắn nổi bật, nhãn 18+, đổi gói phí, cảnh cáo, điều chỉnh số dư | `/admin/creators` |
| Xác minh và thuế | Xem hồ sơ qua đường dẫn tạm, duyệt, từ chối kèm lý do | `/admin/verifications` |
| Yêu cầu dữ liệu | Theo dõi xuất và xoá dữ liệu | `/admin/privacy-requests` |
| An toàn | Báo cáo, cảnh cáo, kháng nghị, gỡ và khôi phục nội dung, từ khoá chặn, duyệt cộng đồng | `/admin/reports`, `/admin/strikes`, `/admin/content` |
| Hỗ trợ | Phiếu yêu cầu, ghi chú nội bộ, trạng thái | `/admin/tickets` |
| Tài chính | Giao dịch, đơn VNPay và MoMo, hoàn tiền, khiếu nại thanh toán, chi trả, gói đang chạy, quà, khuyến mãi, xuất CSV | `/admin/payments`, `/admin/checkouts`, `/admin/disputes`, `/admin/payouts` |
| Phí, tiền tệ, thuế | Gói phí, tỉ giá, thuế suất theo nước | `/admin/finance-settings` |
| Nội dung nền tảng | Trợ giúp, tin tức, trang pháp lý, mẫu email, thông báo toàn hệ thống (tiếng Việt và tiếng Anh), trang nổi bật, lĩnh vực | `/admin/articles` và các mục cạnh đó |
| Hệ thống | Cấu hình, bật tắt tính năng theo phần trăm người dùng, tác vụ nền, nhật ký email và webhook, ứng dụng API, tình trạng máy chủ, chế độ bảo trì | `/admin/settings`, `/admin/flags`, `/admin/system` |
| Nhân sự | Vai trò tự tạo, quyền chi tiết, nhật ký thao tác | `/admin/staff`, `/admin/audit` |

## Giới hạn cần biết trước khi dùng thật

- **Thẻ là thẻ thử.** Chưa nối cổng nào lưu thẻ và tự gia hạn.
- **VNPay và MoMo đã viết xong nhưng mới chạy với máy chủ giả lập**, chưa chạy với khoá thử của hai cổng. Gói trả qua hai cổng này không tự gia hạn: khách nhận đường dẫn và tự thanh toán.
- **Khiếu nại với ngân hàng** của đơn VNPay, MoMo do nhân sự nhập tay, hai cổng không báo tự động vào hệ thống.
- **Chi trả làm tay.** Hệ thống tính số dư và ghi nhận, người vận hành chuyển tiền bên ngoài.
- **Thuế suất và tỉ giá là số mẫu**, nhân sự tự cập nhật.
- **Điều khoản và chính sách riêng tư là văn bản mẫu**, cần luật sư soạn.
- **Mô tả giao dịch và bài trợ giúp** lưu bằng tiếng Việt, kể cả khi giao diện để tiếng Anh.

## Nguồn

- [TechCrunch, 20/08/2026: loạt tính năng mới của Patreon](https://techcrunch.com/2026/08/20/patreon-launches-30-new-creator-features-including-short-form-clips-and-revamped-discovery/)
- [Axios, 28/04/2026: mạng lưới khám phá của Patreon](https://axios.com/2026/04/28/patreon-discovery-network-creator-growth)
- [Hookdeck: webhook của Patreon](https://hookdeck.com/webhooks/platforms/guide-to-patreon-webhooks-features-and-best-practices)
- Trung tâm trợ giúp Patreon: [quản lý thành viên](https://support.patreon.com/hc/en-us/articles/360045516212-How-to-use-your-Relationship-manager), [giảm giá](https://support.patreon.com/hc/en-us/articles/27479665547917-Managing-discounts), [dùng thử](https://support.patreon.com/hc/en-us/articles/11044183172493-Free-Trials-FAQ), [thu phí theo ngày tham gia](https://support.patreon.com/hc/en-us/articles/8779192853261-Subscription-Billing-FAQ), [tặng gói](https://support.patreon.com/hc/en-us/articles/31345065123597-Gifting-memberships-to-your-fans-creator-to-fan-gifts)
