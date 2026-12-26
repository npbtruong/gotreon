# Kiến trúc

## Nguyên tắc

1. Phụ thuộc chỉ đi một chiều, từ ngoài vào trong. `domain` không biết gì về HTTP hay database.
2. Mọi thao tác ghi đi qua `service`. Handler được đọc trực tiếp từ `Store`, không được ghi.
3. Thứ gì có thể thay (thanh toán, email, lưu trữ, cache, kênh thời gian thực) đều đứng sau interface trong `platform`.
4. HTML dựng ở máy chủ. HTMX thay từng mảnh trang; tắt JavaScript thì liên kết và biểu mẫu cơ bản vẫn chạy.

```
cmd/gotreon            lệnh serve, demo, fakepay, admin, seed
internal/
  app/                 nơi duy nhất nối các phần với nhau
  config/              đọc biến môi trường
  domain/              thực thể, hằng số, lỗi, tiền tệ
  repository/          GORM: Repo[T] dùng chung và các truy vấn báo cáo
  service/             nghiệp vụ, mỗi file một mảng
  transport/http/
    httpx/             Context, biểu mẫu, SSE, CSV
    middleware/        phiên đăng nhập, phân quyền, giới hạn tần suất, bảo mật
    web/ studio/ admin/ api/    mỗi khu vực một gói, routes.go liệt kê mọi đường dẫn
  jobs/                tác vụ nền
  platform/            cache, database, mailer, oauth, payment, realtime, security, storage
  view/ i18n/          hàm template, nhãn, biểu đồ SVG, bản dịch
  seed/ testkit/       dữ liệu mẫu, tiện ích kiểm thử
migrations/            SQL, tự chạy khi khởi động
web/templates          layouts, partials, pages/<khu vực>
web/static             css, js, font, icon (không có bước build)
web/locales            bản dịch
```

## Một yêu cầu đi qua những đâu

`middleware` nhận phiên và quyền → handler trong `web|studio|admin` đọc biểu mẫu → gọi `service` → `service` kiểm tra quy tắc, ghi qua `repository` trong một giao dịch, gọi `platform` nếu cần → handler trả trang, mảnh HTML hoặc chuyển hướng.

Lỗi nghiệp vụ là `domain.Invalid(...)` hoặc `domain.InvalidField(...)`. Handler chỉ `return err`; tầng `httpx` đổi thành thông báo, trang lỗi hoặc JSON.

## Các quyết định đáng biết

- **Tiền** là số nguyên theo đơn vị nhỏ nhất của từng loại tiền. Mỗi khoản thu, phí, hoàn, chi trả ghi một dòng trong `ledger_entries`; số dư là tổng của sổ này. Test kiểm tra sổ khớp với giao dịch.
- **Nội dung khoá** bị xoá khỏi `PostView` ngay trong `service`, nên template không thể làm lộ. Tệp riêng tư chỉ mở bằng đường dẫn có chữ ký và hạn dùng.
- **Chống giả mạo yêu cầu** dùng `http.CrossOriginProtection` của Go cùng cookie SameSite, không cần token trong biểu mẫu.
- **Thời gian** lưu UTC qua `domain.Now()`, hiện và nhập theo múi giờ của người đọc (`Context.Zone`): múi giờ chọn trong Cài đặt, nếu không thì của thiết bị (`js/zone.js` báo qua cookie `gt_zone`), nếu không biết thì giờ Việt Nam. Email dùng múi giờ đã lưu của người nhận. Báo cáo theo tháng luôn cắt theo giờ Việt Nam (`domain.MonthStart`) để ai xem cũng thấy cùng một con số. Mốc thời gian đưa vào truy vấn phải là UTC, vì SQLite so sánh dạng chữ.
- **Chống quá tải**: `middleware.Guard` chạy trước mọi thứ, giới hạn số lượt mở trang, số yêu cầu xử lý cùng lúc và lưu lượng mỗi ngày. Xem trang, gửi biểu mẫu, tải tệp và kết nối trực tiếp có chỗ riêng, nên nghẽn một loại không kéo theo loại khác.
- **Thời gian thực** dùng SSE tại `/events`. Không có Redis thì chạy trong một tiến trình; có Redis thì nhiều tiến trình cùng nhận.
- **Tác vụ nền** lặp lại an toàn và có khoá, xem lịch sử và chạy tay ở `/admin/jobs`.
- **Template** của mọi trang nằm chung một bộ cho mỗi ngôn ngữ để tốn ít bộ nhớ. Mỗi lượt hiện trang mượn riêng một bộ để đặt múi giờ, tối đa 4 bộ cho mỗi ngôn ngữ (`view.pool`). Khối mà một trang tự định nghĩa được gắn tên trang phía trước (`studio/posts/content`), nên hai trang đặt trùng tên khối cũng không đụng nhau; bố cục chèn nội dung trang bằng `{{.Main}}`.
- **SQLite** chạy chế độ WAL bằng driver thuần Go nên không cần gcc. Truy vấn báo cáo dùng hàm ngày của SQLite; đổi sang database khác phải viết lại các file `*_queries.go`.

## Thêm một tính năng

Ví dụ thêm "sổ lưu bút" cho trang sáng tạo:

1. `migrations/0000N_guestbook.sql`: tạo bảng.
2. `internal/domain/community.go`: thêm struct `GuestbookEntry`.
3. `internal/repository/store.go`: thêm `Guestbook Repo[domain.GuestbookEntry]`.
4. `internal/service/guestbook.go`: thêm `GuestbookService` với quy tắc nghiệp vụ, đăng ký trong `service.go`.
5. `internal/transport/http/web/routes.go`: thêm đường dẫn; viết handler cạnh các handler cùng mảng.
6. `web/templates/pages/public/guestbook.html`: dùng lại partial có sẵn, mọi chữ đặt trong `{{t "..."}}`.
7. Thêm bản dịch vào `web/locales/en.json`.

Liên kết và biểu mẫu mới được `TestEveryLinkWorks` và `TestEveryFormIsHandled` tự tìm thấy, miễn là có một trang dẫn tới chúng.

## Đơn trả ở trang khác

VNPay và MoMo dùng chung `CheckoutService` (`internal/service/checkouts.go`):

1. `Start` tính giá, lưu đơn vào bảng `checkouts` rồi mở trang của cổng.
2. Kết quả về bằng ba đường: trình duyệt quay lại (`Returned`), cổng gọi vào (`Notified`), tác vụ nền hỏi lại mỗi phút (`Sweep`). Mọi đường đều kiểm chữ ký và số tiền, rồi vào `settle`.
3. `settle` chỉ cho một bên chuyển đơn sang "đã nhận tiền". `complete` ghi hoá đơn và mở quyền trong cùng một transaction, nên thông báo trùng không tạo hai hoá đơn.
4. Không giao được hàng (hết chỗ, mua trùng, trang bị khoá) thì tự hoàn tiền. Cổng từ chối hoàn thì đơn chuyển sang "Đang đối soát" cho nhân sự xử lý.

`platform/payment/standin` đóng vai máy chủ của hai cổng, tự kiểm chữ ký bằng mã riêng. Bộ test và lệnh `gotreon fakepay` dùng chung gói này. Thêm một tình huống trên trang thanh toán giả lập là thêm một dòng vào `outcomes` trong `page.go`.

## Thêm nhà cung cấp

| Muốn đổi | Hiện thực | Đăng ký ở |
|---|---|---|
| Thẻ lưu sẵn, tự gia hạn | `payment.Gateway` | `payment.New` |
| Cổng trả tiền ở trang khác (VNPay, MoMo) | `payment.Redirector` | `payment.NewRedirects` |
| Nơi lưu tệp (S3...) | interface trong `platform/storage` | `internal/app/app.go` |
| Gửi email | interface trong `platform/mailer` | `internal/app/app.go` |
| Đăng nhập mạng xã hội | `platform/oauth` | `internal/app/app.go` |

## Giao diện

Màu, chữ, khoảng cách là biến CSS ở đầu `web/static/css/app.css`. Biểu tượng nằm trong một file SVG chung. Khi chạy từ mã nguồn ở môi trường development, sửa template và CSS chỉ cần tải lại trang; sửa Go thì phải khởi động lại.

### Hướng dẫn sử dụng

Có hai loại, không trộn vào nhau. Cả hai do `web/static/js/tour.js` hiện từng bước.

| | Tour tổng quan | Hướng dẫn của một trang |
|---|---|---|
| Nói về | Cả một khu: khách, người hâm mộ, Studio, quản trị | Chỉ trang đang mở |
| Nằm ở | `web/templates/partials/tour.html` | Khối `guide` ở cuối file của trang đó |
| Tự mở | Một lần, ở trang đầu của khu: `/`, `/home`, `/studio`, `/admin` | Không bao giờ |
| Mở lại | Menu tài khoản (Studio, quản trị) hoặc chân trang (các trang còn lại) | Nút tròn ở góc phải dưới |
| Nhớ đã xem | Cột `users.seen_tours`. Khách chưa đăng nhập, và bản `gotreon demo` có nhiều người dùng chung tài khoản, thì trình duyệt tự nhớ | Không cần nhớ |

`tour()` trong `httpx/context.go` quyết định trang nào thuộc khu nào. Tour chỉ chạy ở trang đầu của khu, nơi có đủ những thứ nó chỉ tới. Liên kết xem lại là địa chỉ trang đó kèm `#take-tour`, nên bấm ở đâu cũng về đúng trang rồi mới chạy. Vai trò không có quyền Xem tổng quan thì trang đầu là mục đầu tiên họ được mở (`User.AdminHome`).

Mọi trang đều có khối `guide`, trừ đăng nhập, đăng ký, trang lỗi, xác nhận độ tuổi, bài tin tức và các trang như Điều khoản. Trang không có khối này, hoặc khối ra rỗng, thì không có nút. Thông báo nhanh xếp phía trên nút; thứ gì cũng muốn nằm ở góc này thì dùng biến CSS `--dock`.

Khối `guide` mở đầu bằng một dòng `page-about`: trang này để làm gì, khi nào cần vào. Phần lớn các trang chỉ cần đúng một bước đó. Trước khi thêm bước nữa, hãy chọn đúng chỗ cho điều cần nói:

| Điều cần nói | Đặt ở đâu |
|---|---|
| Màn hình đã ghi rồi, hoặc nhìn là hiểu | Không viết |
| Chỉ liên quan một ô nhập | `<small>` ngay dưới ô đó |
| Bấm nút là có hậu quả | `data-confirm` của nút đó |
| Nhiều bước phải làm đúng thứ tự, hoặc nút làm điều không ai ngờ tới | Thêm một dòng `tour-step` |

- **Thêm bước**: thêm một dòng `tour-step` với `At` là selector CSS của phần cần chỉ, rồi thêm bản dịch vào `en.json`. Bỏ `At` thì bước đứng giữa màn hình. Phần đó không có trên trang (thiếu quyền, danh sách trống, tính năng đang tắt) thì bước tự bị bỏ qua, trừ bước đầu tiên. Nhiều selector cách nhau bằng `, ` thì lấy cái đầu tiên đang hiện.
- **Thêm trang mới**: viết luôn khối `guide`. Thiếu thì `TestGuideStepsPointAtThePage` báo lỗi. Mỗi bước một ý, tối đa khoảng 40 từ, gọi nút đúng như tên trên màn hình.
- Đổi địa chỉ hay tên class mà một bước đang chỉ tới thì `TestTourStepsPointAtThePage` hoặc `TestGuideStepsPointAtThePage` báo lỗi.
