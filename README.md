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

## Chuyển ngân hàng học liệu từ SQLite lên PostgreSQL

Trong `/admin/` ở cả hai máy chủ, vào **Nhập dữ liệu → Chuyển học liệu**. Tải tệp bằng **Xuất học liệu** ở máy nguồn, rồi chọn tệp và bấm **Nhập bản sao** ở máy đích. Nếu gặp trùng ID từ hai database khác nhau, chọn **Nhập với ID mới** để bổ sung học liệu và giữ dữ liệu đích. Xem [hướng dẫn trang quản trị](docs/ADMIN_LOCAL.md#3-các-màn-hình).

### Dùng dòng lệnh

Chạy các lệnh từ thư mục `go-backend`. Bản xuất giữ ID, quan hệ, trạng thái xuất bản, nguồn và đường dẫn ảnh của chủ đề, biển báo, câu hỏi, đáp án, đề thi, cấu hình đề random và bài học. Tài khoản, mật khẩu, token và lịch sử học hoặc thi không có trong bản xuất.

1. Trên máy local, xuất SQLite ra tệp mới ngoài repo.

   ```sh
   python3 scripts/export_learning_data.py cmd/data/gorm.db /tmp/learning-data.sql
   ```

2. Chạy backend với PostgreSQL đích một lần để tạo schema. Từ máy kết nối được tới PostgreSQL, dùng biến `DATABASE_URL` của database đích hoặc các biến kết nối chuẩn của PostgreSQL, sau đó nhập tệp đã xuất. Nếu PostgreSQL trên Coolify chỉ mở mạng nội bộ, chép tệp qua SSH tới máy chạy lệnh nhập có kết nối nội bộ tới database. [Tham số kết nối của psql](https://www.postgresql.org/docs/17/app-psql.html)

   ```sh
   sh scripts/import_learning_data.sh /tmp/learning-data.sql
   ```

   PostgreSQL nhập toàn bộ trong một giao dịch. Nếu các bảng học liệu đích đã có nội dung hoặc có lỗi trong lúc nhập, thao tác sẽ dừng. Chỉ dùng tệp SQL do script xuất tạo ra từ nguồn bạn kiểm soát.

3. Nếu nội dung dùng ảnh `/media/gplx/…`, gắn thư mục lưu trữ vào container backend, ví dụ `/data`, và đặt `DATABASE_PATH=/data/gorm.db` cùng với `DATABASE_URL`. Đặt các ảnh được phép phân phối vào `/data/media/gplx/` theo thư mục con gốc. Backend dùng PostgreSQL cho dữ liệu và dùng thư mục cha của `DATABASE_PATH` để tìm ảnh.

## Chuyển ảnh học liệu trên Coolify

1. Trong ứng dụng backend, thêm **Persistent Storage → Directory Mount** từ một thư mục dành riêng cho ảnh trên máy chủ vào `/data/media/gplx` trong container. Thư mục đích cần cho phép tiến trình Go ghi tệp. [Hướng dẫn mount thư mục trên Coolify](https://coolify.io/docs/core/persistent-storage/storage-mounts/bind-mounts)
2. Đặt `DATABASE_PATH=/data/gorm.db` ở runtime bên cạnh `DATABASE_URL` PostgreSQL hiện có, rồi redeploy backend.
3. Ở trang admin máy nguồn, mở **Nhập dữ liệu → Chuyển ảnh học liệu** và bấm **Xuất ảnh ZIP**. Ở máy đích, chọn ZIP đó và bấm **Nhập ảnh ZIP**. Các đường dẫn ảnh trong JSON học liệu có hiệu lực ngay khi ảnh tương ứng được nhập.
