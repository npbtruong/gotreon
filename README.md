# Gotreon

Nền tảng thành viên cho nhà sáng tạo: mở trang riêng, bán hạng thành viên theo tháng hoặc năm, đăng nội dung có kiểm soát người xem, trò chuyện với người ủng hộ và nhận chi trả. Kèm khu quản trị đầy đủ cho đội vận hành.

Viết bằng Go (Gin), SQLite, HTMX. Redis là tuỳ chọn.

## Chạy trong một phút

Cần Go 1.27 trở lên. Không cần gcc, Node hay Docker.

```powershell
go run ./cmd/gotreon seed
```

```powershell
go run ./cmd/gotreon
```

Mở http://localhost:8080. Lệnh `seed` tạo dữ liệu mẫu (8 trang sáng tạo, 300 ngày giao dịch) và chỉ chạy trên database trống, không chạy ở môi trường production. Email và mật khẩu của ba tài khoản mẫu (quản trị, nhà sáng tạo, người hâm mộ) nằm ở đầu file [internal/seed/seed.go](internal/seed/seed.go).

Muốn bắt đầu từ số không, bỏ qua `seed` và tạo tài khoản chủ hệ thống:

```powershell
go run ./cmd/gotreon admin ban@example.com "mat-khau-cua-ban"
```

Muốn làm lại dữ liệu mẫu: dừng máy chủ, xoá thư mục `data`, chạy lại `seed`.

## Ba khu vực

| Khu vực | Địa chỉ | Dành cho |
|---|---|---|
| Trang công khai | `/` | Khách và người hâm mộ |
| Studio | `/studio` | Nhà sáng tạo và nhóm của họ |
| Quản trị | `/admin` | Nhân sự nền tảng, phân quyền theo vai trò |

Tính năng theo từng nhóm: [docs/FEATURES.md](docs/FEATURES.md). Cách tổ chức mã và cách thêm tính năng: [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md).

## Thanh toán

Mặc định chưa có tiền thật nào được thu hay chuyển.

### Thẻ thử

Có sẵn, không cần khoá. Hạn dùng bất kỳ trong tương lai:

| Số thẻ | Kết quả |
|---|---|
| 4242 4242 4242 4242 | Thành công |
| 5555 5555 5555 4444 | Thành công |
| 4000 0000 0000 0002 | Bị từ chối |
| 4000 0000 0000 9995 | Không đủ tiền |
| 4000 0000 0000 0341 | Lần đầu thành công, gia hạn thất bại |

### Thử VNPay và MoMo không cần khoá

```powershell
go run ./cmd/gotreon fakepay
```

Lệnh này chạy Gotreon như bình thường, kèm một cổng giả lập đóng vai VNPay và MoMo ở http://127.0.0.1:9191. Dừng bản đang chạy trước, vì hai bản dùng chung địa chỉ. Chọn VNPay hoặc MoMo khi thanh toán, trang giả lập cho chọn một trong năm kết quả:

| Nút | Để thử |
|---|---|
| Trả tiền | Cổng báo về (IPN), khách quay lại |
| Huỷ thanh toán | Đơn thất bại, khách được thử lại |
| Không đủ số dư | Thông báo lỗi của ngân hàng hoặc ví |
| Trả tiền rồi đóng trang | Đơn hoàn tất chỉ nhờ IPN |
| Trả tiền, thông báo thất lạc | Tác vụ nền tự hỏi lại cổng, mất 2 đến 3 phút |

- Hoàn tiền từ `/admin/payments` cũng chạy qua cổng giả lập. Đơn được nhớ trong `data/fakepay.json` nên khởi động lại vẫn hoàn được.
- Khoá trong `.env` bị bỏ qua trong lần chạy này, file không bị sửa. Muốn tách khỏi dữ liệu đang có, đặt `DATABASE_PATH` sang file khác.
- Lệnh từ chối chạy ở production hoặc khi `APP_BASE_URL` không phải máy này.
- Cổng giả lập viết theo tài liệu của hai bên, nên không thay được lần thử với khoá sandbox thật trước khi thu tiền.

### VNPay và MoMo

Chép file cấu hình mẫu (chỉ lần đầu), điền khoá vào `.env`, rồi khởi động lại:

```powershell
Copy-Item .env.example .env
```

Hai cổng tự hiện ở trang thanh toán khi `.env` có đủ khoá. Địa chỉ để trống là môi trường thử của họ. `.env` đã nằm trong `.gitignore`.

| Cổng | Lấy khoá thử ở | Biến cần điền |
|---|---|---|
| VNPay | https://pay.vnpaytest.vn/dev-registration | `VNPAY_TMN_CODE`, `VNPAY_HASH_SECRET` |
| MoMo | Trang doanh nghiệp https://business.momo.vn | `MOMO_PARTNER_CODE`, `MOMO_ACCESS_KEY`, `MOMO_SECRET_KEY` |

- **Địa chỉ nhận kết quả (IPN)** là `APP_BASE_URL` cộng `/pay/vnpay/ipn` hoặc `/pay/momo/ipn`, phải truy cập được từ Internet. VNPay: khai báo địa chỉ này trong trang quản lý của họ. MoMo: ứng dụng tự gửi kèm mỗi đơn.
- **Chạy trên máy cá nhân** thì cổng không gọi vào được. Đơn vẫn hoàn tất khi khách quay lại trang, hoặc nhờ tác vụ nền tự hỏi lại cổng sau 2 đến 3 phút.
- **Thẻ thử của VNPay**: https://sandbox.vnpayment.vn/apis/vnpay-demo/. MoMo cần ứng dụng MoMo bản thử trên điện thoại.
- **Gói không tự trừ tiền** qua hai cổng này. Khách nhận đường dẫn thanh toán 3 ngày trước khi hết kỳ, có thêm 9 ngày sau đó rồi mới mất quyền lợi.
- **Giá ngoại tệ** được đổi sang đồng theo tỷ giá ở `/admin/finance-settings`.
- **Theo dõi đơn, hỏi lại kết quả, hoàn tiền** ở `/admin/checkouts`. Khoản hoàn mà cổng không trả lời nằm ở `/admin/payments?status=unconfirmed`: tiền được giữ lại tới khi nhân sự tra cứu và xác nhận.

Khi thu tiền thật, điền địa chỉ chính thức của cổng và đặt `PAYMENT_GATEWAY=none`. Ứng dụng từ chối khởi động nếu tiền thử và tiền thật có thể lẫn vào nhau: thẻ thử hoặc một cổng ở chế độ thử còn bật cạnh cổng thật, hoặc database đã có đơn trả bằng tiền thử. Vì vậy hãy mở bán bằng một database mới.

### Mở ra Internet để thử IPN

Bản chạy trên máy chỉ trả lời địa chỉ `localhost`, vì mật khẩu của tài khoản mẫu nằm trong mã nguồn. Muốn mở qua đường hầm (ngrok, Cloudflare Tunnel):

1. Đặt `APP_BASE_URL` là địa chỉ HTTPS của đường hầm, `APP_SECRET` là chuỗi ngẫu nhiên từ 32 ký tự, `TRUSTED_PROXIES=127.0.0.1`.
2. Đổi mật khẩu nhân sự: `go run ./cmd/gotreon admin <email> "<mật khẩu mới>"`. Bật xác thực hai lớp thì mới vào được `/admin`.
3. Khởi động lại. Thiếu bước nào, ứng dụng dừng và nói rõ bước đó.

Thêm cổng khác: hiện thực `payment.Redirector` (khách trả ở trang của cổng) hoặc `payment.Gateway` (thẻ lưu sẵn, tự gia hạn) trong [internal/platform/payment](internal/platform/payment).

## Cấu hình

Mọi biến nằm trong [.env.example](.env.example). Các mục hay dùng:

- `REDIS_URL`: cần khi chạy nhiều tiến trình. Để trống thì cache và kênh thời gian thực nằm trong bộ nhớ.
- `SMTP_ADDR`: để trống thì email không gửi ra ngoài. `/admin/emails` chỉ liệt kê tiêu đề và người nhận; muốn đọc nội dung khi chạy trên máy, dùng hộp thư thử ở dưới.
- `APP_SECRET`: bắt buộc ở production và mỗi khi `APP_BASE_URL` không phải máy này, tối thiểu 32 ký tự.
- `TRUSTED_PROXIES`: địa chỉ của proxy đứng trước. Để trống sau một proxy thì mọi khách dùng chung một giới hạn tần suất.
- `ffmpeg` có trong PATH thì cắt clip và tạo ảnh đại diện video hoạt động; không có thì hai việc đó tắt.

## Docker

Chỉ dịch vụ phụ (Redis và hộp thư thử ở http://localhost:8025):

```powershell
docker compose up -d redis mailpit
```

Cả ứng dụng:

```powershell
docker compose up -d --build
```

## Demo trên Render

`Dockerfile.demo` đóng gói ứng dụng kèm sẵn dữ liệu mẫu, `render.yaml` khai báo dịch vụ ở gói miễn phí. Bản này chỉ để trình diễn: máy ngủ sau 15 phút không có khách, và mỗi lần thức dậy dữ liệu trở về ban đầu, ngày tháng được dời đến hôm nay.

1. Đẩy mã lên GitHub.
2. Trên Render chọn **New > Blueprint**, chọn kho mã này rồi bấm **Apply**. Không phải điền gì: Render tự tạo `APP_SECRET`, `DEMO_ADMIN_PASSWORD` và `DEMO_USER_PASSWORD`, ứng dụng tự nhận địa chỉ của mình.
3. Mở mục **Environment** của dịch vụ, chép `DEMO_ADMIN_PASSWORD`. Đăng nhập bằng `admin@gotreon.test` và mật khẩu đó. Các tài khoản mẫu còn lại (ví dụ `lam-nguyen@gotreon.test`, `minh-anh@gotreon.test`) dùng chung `DEMO_USER_PASSWORD`.

Mật khẩu mẫu ở đầu file [internal/seed/seed.go](internal/seed/seed.go) không vào được bản này. Các điểm khác bản chạy thật:

- **Quản trị không cần xác thực hai lớp**, vì thiết lập sẽ mất mỗi lần máy ngủ. Chỉ lệnh `gotreon demo` có ngoại lệ này; lệnh đó từ chối database không phải dữ liệu mẫu, từ chối `APP_ENV=production` và từ chối khoá thu tiền thật.
- **Thanh toán** dùng thẻ thử ở trên. Muốn hiện VNPay và MoMo thì thêm khoá sandbox vào **Environment**; địa chỉ `onrender.com` nhận được IPN.
- **Email không gửi ra ngoài** vì gói miễn phí chặn cổng SMTP; `/admin/emails` chỉ liệt kê tiêu đề và người nhận. Vì vậy quên mật khẩu, đăng nhập bằng liên kết, đổi email và mời người vào nhóm quản lý không dùng được. Người mới đăng ký muốn mở trang sáng tạo thì quản trị viên xác minh giúp: **Quản trị > Người dùng**, mở người đó, bấm **Xác minh email**.
- **Tệp tải lên** chỉ nhận ảnh, tối đa 5 MB, từ tài khoản đã xác minh email. Máy chủ vẽ lại từng ảnh nên mã giấu trong tệp không còn. Video, âm thanh và tài liệu bị từ chối.
- **Đăng nhập của tài khoản mẫu** không đổi được: mật khẩu, email, hai lớp, xoá tài khoản.
- **Máy tìm kiếm** được yêu cầu bỏ qua trang.

Các giới hạn chống phá nằm trong `Dockerfile.demo`, đổi được ở mục **Environment**:

| Biến | Mặc định | Ý nghĩa |
|---|---|---|
| `READS_PER_MINUTE` | 150 | Số trang một địa chỉ IP được mở mỗi phút |
| `WRITES_PER_MINUTE` | 60 | Số biểu mẫu một địa chỉ IP được gửi mỗi phút |
| `MAX_BUSY` | 24 | Số yêu cầu xử lý cùng lúc, còn lại phải chờ |
| `DAILY_TRAFFIC_MB` | 250 | Lưu lượng mỗi ngày; một địa chỉ dùng tối đa một phần tư |

Gói miễn phí có [5 GB lưu lượng mỗi tháng](https://render.com/docs/outbound-bandwidth). Không gắn thẻ thanh toán vào Render thì hết lưu lượng chỉ bị tạm ngừng đến tháng sau; có gắn thẻ thì bị tính tiền phần vượt.

Khi bị phá: trên Render chọn **Manual Deploy > Restart service**, dữ liệu trở về ban đầu. Muốn đóng cửa tạm thời thì bật bảo trì ở `/admin/settings`.

Thử đúng image đó trên máy, rồi mở http://localhost:10000 (mật khẩu quản trị khi này là mật khẩu mẫu):

```powershell
docker build -f Dockerfile.demo -t gotreon-demo .
```

```powershell
docker run --rm -p 127.0.0.1:10000:10000 gotreon-demo
```

## Kiểm thử

```powershell
go test ./...
```

Bộ test dựng dữ liệu mẫu rồi mở mọi liên kết bằng bốn vai trò, gửi thử mọi biểu mẫu, và chạy các luồng chính (đăng ký, trả phí, gia hạn, hoàn tiền, VNPay và MoMo với máy chủ giả lập, phân quyền, OAuth, chat trực tiếp). Chạy cùng bộ test đó trên Redis trống:

```powershell
$env:TEST_REDIS_URL = "redis://127.0.0.1:6379"; go test ./internal/transport/http
```

## Trước khi mở cho người dùng thật

1. Điền khoá thật của VNPay hoặc MoMo, đặt `PAYMENT_GATEWAY=none`, thử một đơn nhỏ rồi hoàn tiền. Lập quy trình chuyển tiền cho nhà sáng tạo.
2. Thay nội dung mẫu ở trang điều khoản và quyền riêng tư (`/admin/articles`).
3. Đặt `APP_ENV=production`, `APP_SECRET`, `APP_BASE_URL` dùng HTTPS, `TRUSTED_PROXIES`, `SMTP_ADDR`. Dùng database mới, không dùng dữ liệu mẫu.
4. Rà lại thuế suất và tỉ giá mẫu ở `/admin/finance-settings`.
5. Sao lưu `data/` định kỳ: gồm database và tệp tải lên.
