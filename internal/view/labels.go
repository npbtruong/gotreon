package view

import (
	"github.com/npbtruong/gotreon/internal/domain"
	"github.com/npbtruong/gotreon/internal/service"
)

// Option is a choice of a select box; Label groups give codes a readable name.
type Option = domain.PermissionInfo

// groups holds every enum shown in the interface. The Vietnamese text is also the
// translation key, so a new status only needs one line here.
var groups = map[string][]Option{
	"kind":    append(append([]Option{}, domain.PostKinds...), Option{Key: domain.PostQuip, Label: "Bài ngắn"}),
	"access":  {{Key: "public", Label: "Mọi người"}, {Key: "members", Label: "Mọi thành viên"}, {Key: "paid", Label: "Thành viên trả phí"}, {Key: "tiers", Label: "Hạng được chọn"}, {Key: "none", Label: "Chỉ người mua lẻ"}},
	"policy":  {{Key: "public", Label: "Bất kỳ ai"}, {Key: "members", Label: "Mọi thành viên"}, {Key: "paid", Label: "Thành viên trả phí"}, {Key: "none", Label: "Không ai"}},
	"post":    {{Key: "draft", Label: "Bản nháp"}, {Key: "scheduled", Label: "Đã hẹn giờ"}, {Key: "published", Label: "Đã đăng"}, {Key: "removed", Label: "Bị gỡ"}},
	"live":    {{Key: "scheduled", Label: "Sắp diễn ra"}, {Key: "live", Label: "Đang phát"}, {Key: "ended", Label: "Đã kết thúc"}},
	"creator": {{Key: "draft", Label: "Chưa công khai"}, {Key: "published", Label: "Đang hoạt động"}, {Key: "suspended", Label: "Bị khoá"}},
	"user":    {{Key: "active", Label: "Hoạt động"}, {Key: "suspended", Label: "Bị khoá"}, {Key: "deactivated", Label: "Tạm ngưng"}, {Key: "deleted", Label: "Đã xoá"}},
	"tier":    {{Key: "draft", Label: "Bản nháp"}, {Key: "published", Label: "Đang mở"}, {Key: "archived", Label: "Đã lưu trữ"}},
	"cadence": {{Key: "monthly", Label: "Hằng tháng"}, {Key: "annual", Label: "Hằng năm"}},
	"per":     {{Key: "monthly", Label: "tháng"}, {Key: "annual", Label: "năm"}},
	"member": {{Key: "active", Label: "Đang hoạt động"}, {Key: "trialing", Label: "Dùng thử"}, {Key: "past_due", Label: "Chờ thanh toán"},
		{Key: "paused", Label: "Tạm dừng"}, {Key: "ended", Label: "Đã kết thúc"}},
	"memberkind": {{Key: "free", Label: "Miễn phí"}, {Key: "paid", Label: "Trả phí"}, {Key: "gift", Label: "Quà tặng"}},
	"audience": {{Key: "paid", Label: "Trả phí"}, {Key: "free", Label: "Miễn phí"}, {Key: "trial", Label: "Dùng thử"}, {Key: "gift", Label: "Được tặng"}, {Key: "retrying", Label: "Đang thử thu lại"},
		{Key: "paused", Label: "Tạm dừng"}, {Key: "cancelling", Label: "Sắp rời đi"}, {Key: "former", Label: "Từng trả phí"}, {Key: "annual", Label: "Gói năm"}, {Key: "blocked", Label: "Bị chặn"}},
	"event": {{Key: "joined_free", Label: "Đã tham gia miễn phí"}, {Key: "joined_paid", Label: "Trở thành thành viên trả phí"}, {Key: "trial_started", Label: "Bắt đầu dùng thử"}, {Key: "upgraded", Label: "Nâng hạng"},
		{Key: "downgraded", Label: "Hạ hạng"}, {Key: "renewed", Label: "Gia hạn"}, {Key: "declined", Label: "Thanh toán thất bại"}, {Key: "payment_due", Label: "Đến hạn, chờ thanh toán"}, {Key: "recovered", Label: "Thu lại thành công"}, {Key: "cancelled", Label: "Đã huỷ gia hạn"},
		{Key: "ended", Label: "Kết thúc gói"}, {Key: "paused", Label: "Tạm dừng"}, {Key: "resumed", Label: "Tiếp tục"}, {Key: "gift_redeemed", Label: "Nhận quà"}, {Key: "gift_over", Label: "Hết quà tặng, trở lại hạng cũ"}, {Key: "refunded", Label: "Được hoàn tiền"}},
	"payment": {{Key: "succeeded", Label: "Thành công"}, {Key: "failed", Label: "Thất bại"}, {Key: "refunded", Label: "Đã hoàn"}, {Key: "partially_refunded", Label: "Hoàn một phần"}, {Key: "disputed", Label: "Khiếu nại"}},
	"paykind": {{Key: "membership", Label: "Đăng ký thành viên"}, {Key: "renewal", Label: "Gia hạn"}, {Key: "upgrade", Label: "Nâng hạng"}, {Key: "gift", Label: "Quà tặng"}, {Key: "product", Label: "Sản phẩm"}, {Key: "post", Label: "Bài bán lẻ"},
		{Key: "monthly", Label: "Gói tháng"}, {Key: "annual", Label: "Gói năm"}},
	"provider": {{Key: "vnpay", Label: "VNPay"}, {Key: "momo", Label: "MoMo"}},
	"checkout": {{Key: "review", Label: "Đang đối soát"}, {Key: "pending", Label: "Chờ kết quả"}, {Key: "paid", Label: "Đã nhận tiền"}, {Key: "completed", Label: "Hoàn tất"}, {Key: "failed", Label: "Không thành công"}, {Key: "expired", Label: "Hết hạn"},
		{Key: "refund_due", Label: "Đang hoàn tiền"}, {Key: "refunded", Label: "Đã hoàn"}},
	"ledger":     {{Key: "earning", Label: "Thu nhập"}, {Key: "refund", Label: "Hoàn tiền"}, {Key: "dispute", Label: "Khiếu nại"}, {Key: "payout", Label: "Chi trả"}, {Key: "payout_reversal", Label: "Hoàn chi trả"}, {Key: "adjustment", Label: "Điều chỉnh"}},
	"payout":     {{Key: "requested", Label: "Chờ duyệt"}, {Key: "processing", Label: "Đang chuyển"}, {Key: "paid", Label: "Đã chuyển"}, {Key: "failed", Label: "Thất bại"}},
	"payoutkind": {{Key: "bank", Label: "Tài khoản ngân hàng"}, {Key: "momo", Label: "Ví MoMo"}, {Key: "paypal", Label: "PayPal"}, {Key: "payoneer", Label: "Payoneer"}},
	"goal":       {{Key: "members", Label: "Tổng thành viên"}, {Key: "paid_members", Label: "Thành viên trả phí"}, {Key: "monthly_earnings", Label: "Thu nhập hằng tháng"}, {Key: "posts", Label: "Số bài đăng"}},
	"benefit":    {{Key: "digital", Label: "Nội dung số"}, {Key: "community", Label: "Cộng đồng"}, {Key: "event", Label: "Sự kiện"}, {Key: "physical", Label: "Hiện vật gửi tận nhà"}, {Key: "credit", Label: "Ghi danh cảm ơn"}},
	"product":    {{Key: "download", Label: "Tệp tải về"}, {Key: "video", Label: "Video"}, {Key: "audio", Label: "Âm thanh"}, {Key: "collection", Label: "Bộ sưu tập bài viết"}},
	"sale":       {{Key: "draft", Label: "Bản nháp"}, {Key: "published", Label: "Đang bán"}, {Key: "removed", Label: "Bị gỡ"}},
	"team":       {{Key: "admin", Label: "Quản trị viên"}, {Key: "editor", Label: "Biên tập viên"}, {Key: "moderator", Label: "Điều hành viên"}, {Key: "analyst", Label: "Phân tích viên"}},
	"teamhelp":   {{Key: "admin", Label: "Mọi quyền, trừ chuyển quyền sở hữu"}, {Key: "editor", Label: "Bài viết, cộng đồng và số liệu"}, {Key: "moderator", Label: "Bình luận, tin nhắn và phòng chat"}, {Key: "analyst", Label: "Chỉ xem số liệu và thành viên"}},
	"verify":     {{Key: "pending", Label: "Chờ duyệt"}, {Key: "approved", Label: "Đã duyệt"}, {Key: "rejected", Label: "Từ chối"}},
	"verifykind": {{Key: "identity", Label: "Danh tính"}, {Key: "tax", Label: "Thuế"}},
	"taxform":    {{Key: "vn_mst", Label: "Mã số thuế Việt Nam"}, {Key: "w8ben", Label: "W-8BEN (ngoài Hoa Kỳ)"}, {Key: "w9", Label: "W-9 (Hoa Kỳ)"}},
	"entity":     {{Key: "individual", Label: "Cá nhân"}, {Key: "business", Label: "Doanh nghiệp"}},
	"ticket":     {{Key: "open", Label: "Đang mở"}, {Key: "pending", Label: "Chờ khách trả lời"}, {Key: "closed", Label: "Đã đóng"}},
	"priority":   {{Key: "low", Label: "Thấp"}, {Key: "normal", Label: "Thường"}, {Key: "high", Label: "Cao"}, {Key: "urgent", Label: "Khẩn cấp"}},
	"report":     {{Key: "open", Label: "Chờ xử lý"}, {Key: "actioned", Label: "Đã xử lý"}, {Key: "dismissed", Label: "Đã bỏ qua"}},
	"target":     {{Key: "post", Label: "Bài viết"}, {Key: "comment", Label: "Bình luận"}, {Key: "creator", Label: "Trang sáng tạo"}, {Key: "user", Label: "Người dùng"}, {Key: "chat_message", Label: "Tin trong phòng chat"}, {Key: "message", Label: "Tin nhắn riêng"}, {Key: "product", Label: "Sản phẩm"}},
	"dispute":    {{Key: "open", Label: "Đang mở"}, {Key: "won", Label: "Thắng"}, {Key: "lost", Label: "Thua"}},
	"appeal":     {{Key: "pending", Label: "Chờ xét khiếu nại"}, {Key: "accepted", Label: "Khiếu nại được chấp nhận"}, {Key: "rejected", Label: "Khiếu nại bị từ chối"}},
	"collab":     {{Key: "pending", Label: "Chờ trả lời"}, {Key: "accepted", Label: "Đã nhận lời"}, {Key: "declined", Label: "Đã từ chối"}},
	"gift":       {{Key: "active", Label: "Chưa dùng"}, {Key: "redeemed", Label: "Đã nhận"}, {Key: "refunded", Label: "Đã hoàn tiền"}, {Key: "expired", Label: "Hết hạn"}},
	"niche":      {{Key: "pending", Label: "Chờ duyệt"}, {Key: "active", Label: "Hoạt động"}, {Key: "hidden", Label: "Đã ẩn"}},
	"comment":    {{Key: "visible", Label: "Hiển thị"}, {Key: "held", Label: "Chờ duyệt"}, {Key: "removed", Label: "Đã gỡ"}},
	"article":    {{Key: "help", Label: "Trợ giúp"}, {Key: "page", Label: "Trang tĩnh"}, {Key: "news", Label: "Tin tức"}},
	"queue":      {{Key: "queued", Label: "Đang chờ"}, {Key: "sent", Label: "Đã gửi"}, {Key: "ok", Label: "Thành công"}, {Key: "failed", Label: "Thất bại"}},
	"topic":      service.TicketCategories,
	"level":      {{Key: "info", Label: "Thông tin"}, {Key: "success", Label: "Tin vui"}, {Key: "warning", Label: "Cảnh báo"}},
	"annaud":     {{Key: "all", Label: "Tất cả"}, {Key: "creators", Label: "Nhà sáng tạo"}, {Key: "fans", Label: "Người hâm mộ"}},
	"broadcast":  {{Key: "members", Label: "Mọi thành viên"}, {Key: "paid", Label: "Thành viên trả phí"}, {Key: "free", Label: "Thành viên miễn phí"}, {Key: "tiers", Label: "Một hạng cụ thể"}, {Key: "former", Label: "Người từng trả phí"}},
	"source": {{Key: "direct", Label: "Trực tiếp"}, {Key: "home", Label: "Trang chủ"}, {Key: "explore", Label: "Khám phá"}, {Key: "search", Label: "Tìm kiếm"}, {Key: "email", Label: "Email"}, {Key: "social", Label: "Mạng xã hội"},
		{Key: "internal", Label: "Trong Gotreon"}, {Key: "external", Label: "Trang web khác"}, {Key: "widget", Label: "Nút nhúng"}, {Key: "quips", Label: "Bài ngắn"}, {Key: "niches", Label: "Niche"}},
	"blockterm": {{Key: "hold", Label: "Giữ lại chờ duyệt"}, {Key: "reject", Label: "Từ chối ngay"}},
	"notegroup": {{Key: "fan", Label: "Cộng đồng"}, {Key: "billing", Label: "Thanh toán"}, {Key: "creator", Label: "Trang của tôi"}, {Key: "account", Label: "Tài khoản"}},
	"reason":    domain.ReportReasons,
	"exit":      domain.ExitReasons,
	"trigger":   domain.AutomationTriggers,
	"perm":      domain.AllPermissions,
	"scope":     domain.APIScopes,
	"hook":      domain.WebhookEvents,
	"category":  service.TicketCategories,
	"country": {{Key: "VN", Label: "Việt Nam"}, {Key: "US", Label: "Hoa Kỳ"}, {Key: "GB", Label: "Vương quốc Anh"}, {Key: "AU", Label: "Úc"}, {Key: "CA", Label: "Canada"}, {Key: "SG", Label: "Singapore"}, {Key: "JP", Label: "Nhật Bản"},
		{Key: "KR", Label: "Hàn Quốc"}, {Key: "DE", Label: "Đức"}, {Key: "FR", Label: "Pháp"}, {Key: "TH", Label: "Thái Lan"}, {Key: "TW", Label: "Đài Loan"}},
}

// Options lists the choices of a group.
func Options(group string) []Option { return groups[group] }

// Label returns the readable name of a code, or the code itself.
func Label(group, key string) string {
	for _, o := range groups[group] {
		if o.Key == key {
			return o.Label
		}
	}
	return key
}

func translated(in []Option, t func(string) string) []Option {
	out := make([]Option, len(in))
	for i, o := range in {
		out[i] = Option{Key: o.Key, Label: t(o.Label)}
	}
	return out
}

// tones maps a status to the colour of its badge. Badges always carry text too.
var tones = map[string]string{
	"published": "ok", "active": "ok", "succeeded": "ok", "paid": "ok", "approved": "ok", "live": "live", "sent": "ok", "ok": "ok", "won": "ok", "accepted": "ok", "visible": "ok", "redeemed": "ok", "completed": "ok", "true": "ok",
	"scheduled": "info", "trialing": "info", "processing": "info", "gift": "info", "open": "warn", "queued": "info",
	"pending": "warn", "requested": "warn", "past_due": "warn", "held": "warn", "paused": "warn", "partially_refunded": "warn", "disputed": "warn", "warning": "warn", "high": "warn", "deactivated": "warn", "refund_due": "warn", "review": "warn",
	"failed": "bad", "removed": "bad", "suspended": "bad", "rejected": "bad", "lost": "bad", "refunded": "bad", "deleted": "bad", "urgent": "bad", "expired": "bad",
}
