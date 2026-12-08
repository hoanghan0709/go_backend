# Backend ôn thi bằng lái xe

Xem [hướng dẫn dự án](read_me.md), [tài liệu API](docs/API.md) và [tiến độ công việc](work_follow.md).

Trang quản trị local: **http://localhost:8080/admin/**. Xem [hướng dẫn chạy và cấp quyền admin](docs/ADMIN_LOCAL.md) và [danh sách chức năng + REST API kèm chú thích](docs/CHUC_NANG_VA_REST_API.md).

## Triển khai backend trên Railway bằng Railpack

1. Kết nối Railway với repo backend `go-backend` và giữ **Root Directory** mặc định `/`. Nếu backend nằm trong một monorepo, đặt **Root Directory** thành `/go-backend` và **Config File Path** thành `/go-backend/railway.json`. [Cấu hình build trên Railway](https://docs.railway.com/builds/build-configuration)
2. Trong **Variables** của service backend, đặt `DATABASE_URL` thành chuỗi kết nối PostgreSQL. Nếu service PostgreSQL trên Railway có tên `Postgres`, dùng `${{Postgres.DATABASE_URL}}`. Đặt thêm `JWT_SECRET` bằng một giá trị ngẫu nhiên riêng cho môi trường triển khai. [Biến tham chiếu trên Railway](https://docs.railway.com/variables)
3. Triển khai service. Railpack build `./cmd/server` và server lắng nghe trên cổng `PORT` do Railway cấp khi `LISTEN_ADDR` chưa được đặt. Railway gọi `/health` để kiểm tra lúc khởi động. Sau khi tạo domain, kiểm tra bằng `curl -fsS https://<domain>/health`. [Healthcheck trên Railway](https://docs.railway.com/deployments/healthchecks)

Server tạo schema PostgreSQL khi khởi động. Nếu cần dữ liệu hiện có trong SQLite, nhập dữ liệu được phép sử dụng vào PostgreSQL riêng. Build mặc định đóng gói server và tài nguyên nhúng. Các câu hỏi có ảnh cần URL ảnh từ nguồn được phép sử dụng hoặc thư mục media được cung cấp khi triển khai.

## CORS khi triển khai backend trên Coolify

Nếu trình duyệt gọi trực tiếp API từ một origin khác, mở **Environment Variables** của ứng dụng backend trên Coolify và đặt `CORS_ALLOWED_ORIGINS`. Bật **Available at runtime**, lưu cấu hình rồi triển khai lại. [Biến môi trường trên Coolify](https://coolify.io/docs/applications/configuration/environment-variables)

```dotenv
CORS_ALLOWED_ORIGINS=https://app.example.com,https://preview.example.com
```

Thay các giá trị mẫu bằng origin thực tế của frontend. Mỗi origin gồm giao thức, tên miền và cổng nếu có. Dùng dấu phẩy giữa các origin và bỏ đường dẫn hoặc dấu `/` cuối. Để trống biến này nếu frontend gọi API qua reverse proxy cùng origin.
