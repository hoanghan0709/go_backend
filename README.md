# Backend ôn thi bằng lái xe

Xem [hướng dẫn dự án](read_me.md), [tài liệu API](docs/API.md) và [tiến độ công việc](work_follow.md).

Trang quản trị local: **http://localhost:8080/admin/**. Xem [hướng dẫn chạy và cấp quyền admin](docs/ADMIN_LOCAL.md) và [danh sách chức năng + REST API kèm chú thích](docs/CHUC_NANG_VA_REST_API.md).

## Triển khai backend trên Cloudflare Workers & Pages

Worker `driving-license-api` chuyển tiếp toàn bộ request đến một Cloudflare Container chạy `cmd/server` trên cổng 8080. Worker kiểm tra `/health` trước khi chuyển tiếp traffic và container được dừng sau 5 phút không hoạt động. Phần React được triển khai riêng. [Cloudflare Containers](https://developers.cloudflare.com/containers/)

Từ thư mục `go-backend`, dùng Node.js 22.12 trở lên và bật Docker. Cloudflare yêu cầu tài khoản Workers Paid. Chuẩn bị PostgreSQL mà container có thể kết nối qua mạng và dùng URL có TLS theo hướng dẫn của nhà cung cấp. Server tạo schema khi khởi động. Nếu cần dùng dữ liệu đang có trong SQLite, nhập dữ liệu được phép sử dụng vào PostgreSQL trước khi mở API cho người dùng.

Tạo `.env.cloudflare` chỉ chứa hai biến dưới đây và thay giá trị mẫu bằng thông tin môi trường triển khai.

```dotenv
DATABASE_URL="postgresql://user:password@db.example.com:5432/driving_license?sslmode=require"
JWT_SECRET="replace-with-a-long-random-secret"
```

```bash
npm ci
npx wrangler login
npx wrangler deploy --secrets-file .env.cloudflare
curl -fsS 'https://driving-license-api.<workers-subdomain>.workers.dev/health'
```

Thay `<workers-subdomain>` bằng subdomain từ kết quả deploy. Khi backend sẵn sàng, `/health` trả về `{"status":"ok"}`. [Secrets trong Workers](https://developers.cloudflare.com/workers/configuration/secrets/)

### Kiểm tra local

Tạo `.dev.vars` với hai biến trên cho PostgreSQL dev và dùng địa chỉ DB truy cập được từ Docker. Với PostgreSQL trên máy chạy Docker Desktop, dùng `host.docker.internal` thay cho `localhost` trong URL.

```bash
npx wrangler dev
curl -fsS http://localhost:8787/health
```

Image mặc định chỉ chứa server Go và tài nguyên nhúng sẵn trong server. Các câu hỏi tham chiếu `/media/gplx/…` cần URL ảnh từ nguồn được phép sử dụng hoặc cần đưa các ảnh có quyền phân phối vào `/app/cmd/data/media/gplx/` khi đóng gói. Nếu React nằm trên domain khác, dùng reverse proxy cùng origin cho API hoặc cấu hình CORS rõ ràng cho origin của React.
