# Tiện ích cài máy in «Tem GHN»

## 1.4.0
- Mới: cài hỏng thì nhật ký lỗi tự về chat riêng của chủ app qua bot, khỏi chép tay (cần bot 2.101.0).
- Phần kiểm tra đường in dùng chung với lệnh /in kiemtra của bot.

## 1.3.0
- Mới: chép luôn cài đặt in (khổ giấy, độ đậm, tốc độ) từ trạm in, khỏi chọn khổ bằng tay.
- Mới: Kiểm tra — xem từng chặng từ máy kho tới máy in, in thử 1 tem, chỉ ra chỗ hỏng. Đã có máy in thì mở tiện ích ra là chọn được.
- Mới: Windows chặn driver thì tự dọn sạch bản cũ (tệp, mục đăng ký, gói driver) rồi cài lại từ đầu. Tệp cũ cất ở C:\\ProgramData\\ghn-driver-cu. Không đụng tới máy in khác.
- Windows bật chế độ in được bảo vệ thì mở đúng trang để tắt rồi cài tiếp.

## 1.2.0
- Mới: lấy bộ driver đang chạy tốt ở trạm in (qua bot) rồi cài, không cần tải driver trên mạng. Cần bot 2.99.0 và trạm in 1.13.0.
- Trạm in không gửi được thì vẫn dùng driver đã tải về như trước.

## 1.1.1
- Sửa: Windows đã nhận gói driver nhưng không cài được ("An error occurred…"): tự khởi động lại dịch vụ in để nhả tệp bị giữ, rồi thử từng bản driver có trong kho của Windows.
- Hỏng thì hiện mã lỗi thật và ghi chi tiết ra Desktop\\loi-cai-may-in.txt.

## 1.1.0
- Mới: máy chưa có driver thì tự tìm driver đã tải về (C:\Seagull, C:\HPRT, Desktop, Downloads, thư mục của tiện ích) và cho Windows cài thẳng, không qua bộ cài của hãng (bộ cài này hay kẹt ở "Restart System").

## 1.0.0
- Tạo máy in «Tem GHN» in qua bot tới trạm in.
