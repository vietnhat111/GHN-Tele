# Trạm in GHN

## 1.26.0
- Chỉnh tem ngay ở trạm: Thêm… → Chỉnh tem. Dịch trái, phải, lên, xuống; đậm, nhạt; to, nhỏ; xoay 90°; In thử; Về mặc định. Chỉ có nút bấm, không hỏi PIN. Bot giữ bản chính: chỉnh ở đây thì bot lưu, chủ app chỉnh bằng /in chinh thì ở đây đổi theo. Bot chưa nối vào lần nào thì mục này mờ. Cần bot từ 2.149.0.
- Đóng bảng mà có đổi thì «Gần đây» ghi 1 dòng «Đã chỉnh tem».
- Nút In thử in theo cài đặt chỉnh tem đang dùng (trước in như gốc).
- Chỉ áp dụng cho tem in qua bot, không đụng tới lệnh in thẳng từ phần mềm ở máy này hay từ máy kho.

## 1.25.0
- Khai cuộn giấy theo mét (từ bot): số tem ban đầu là ước tính, sau một cuộn đếm từ đầu tới hết thì trạm tự biết 1 cuộn ra mấy tem.
- Máy in báo hết giấy rồi in lại được: cửa sổ hiện «Lắp cuộn mới?» với 2 nút, bot cũng hỏi chủ app. Chỉ dựa vào tình trạng Windows báo sẵn, không hỏi thêm máy in; driver không báo hết giấy thì không có câu hỏi, vẫn bấm «Đã thay cuộn giấy» như cũ.
- Danh sách từ máy kho: ngừng 1 phút mới coi là in xong (trước là 20 giây).

## 1.24.2
- Chuyển ảnh tem của bot thành chấm in nhanh gấp đôi, chấm in ra giống hệt trước.
- Ghi cài đặt ra đĩa không còn giữ chân cửa sổ và bot; không đổi gì thì không ghi, mã ghép nối và PIN không bị mã hóa lại sau mỗi tem.
- Tạm dừng, Tiếp tục, Xóa chạy ở luồng riêng: máy in trả lời chậm thì cửa sổ vẫn không đứng.
- Cửa sổ chỉ vẽ lại khi có gì đổi. Lúc ẩn thì 3 giây mới thức 1 lần (trước là nửa giây) và 30 giây mới hỏi máy in 1 lần; mở ra là hỏi lại ngay.
- Phần theo dõi hàng đợi hay nút bấm gặp lỗi lạ thì ghi vào «Gần đây» rồi chạy tiếp, không làm tắt trạm in.

## 1.24.1
- Sửa tận gốc: cửa sổ trạm in đang mở thì súng quét bắn mã vào Chrome không ăn. Mở cửa sổ, bật menu, trả lời hộp hỏi, bấm ở thanh tác vụ hay kéo cửa sổ đều chọn trạm in rồi giữ luôn bàn phím. Giờ cửa sổ hiện mà không chọn, có bị chọn thì trả ngay cho phần mềm vừa dùng.
- Trạm in không đọc phím nào nữa: mã quét lạc vào không bấm nhầm nút, không thành PIN sai. Nhập PIN bằng cách bấm số trên màn hình.

## 1.24.0
- Lúc máy rảnh, dưới nút In thử có dòng «In lại tem cuối: 1, 3, 5 tem». Bấm thì hỏi lại kèm mã, không hỏi PIN. Chỉ tính tem in qua bot trong 2 giờ gần nhất. Cần bot từ 2.132.0.

## 1.23.1
- Sửa: khổ giấy có sẵn trong driver đã in đủ 80 × 80 thì dùng luôn khổ đó. Trước đây luôn xin khổ riêng, driver trừ khe giữa hai tem nên vùng in bị hụt, tem bị co nhỏ.

## 1.23.0
- Mã vạch được vẽ lại cho mỗi vạch rộng tròn chấm in, không còn vạch to vạch nhỏ do co tem theo tỉ lệ lẻ. Mã không đọc được thì để nguyên.
- Tem sau được gửi ngay khi tem trước xong: bớt tới 0,4 giây mỗi tờ.

## 1.22.0
- Lượt đang chờ có nút «In trước»: in ngay sau tem đang ra. Máy đang dừng thì bấm Tiếp tục là lượt đó đi trước.
- In lại 1, 3, 5 tem cuối: không hỏi PIN nữa. Xóa và In lại từng tem vẫn hỏi.

## 1.21.0
- Đang tạm dừng thì có nút in lại 1, 3 hoặc 5 tem cuối. Nhập PIN, bấm Tiếp tục là in lại các tem đó rồi chạy tiếp.

## 1.20.0
- Hàng đợi hiện thêm lệnh in thẳng từ máy này và danh sách máy kho đang ra giấy. Tạm dừng, Tiếp tục, Xóa được cả hai loại.
- Đang tạm dừng thì lệnh in mới cũng đứng đợi, cửa sổ không tự ẩn. Tắt mở lại trạm in vẫn giữ trạng thái dừng.
- Máy in có thể ra thêm vài tem đã nhận trước lúc dừng hay xóa. Xóa danh sách máy kho đang in thì số tem trong ngày và giấy còn lại có thể lệch.

## 1.19.0
- Cửa sổ thành trình quản lý in: thấy lượt đang in tới tem mấy, còn khoảng bao lâu, ai đang chờ, tem nào vừa in.
- Tạm dừng là dừng cả máy sau tem đang in, Tiếp tục thì chạy nốt lượt dở rồi tới lượt sau. Ai cũng bấm được.
- Xóa lượt in và In lại từng tem: phải nhập PIN. Máy chưa đặt PIN thì hỏi Có / Không.
- Chỉ hiện mã đơn, tên người gửi, số tem. Bot mất liên lạc quá 3 phút thì cửa sổ về như cũ.

## 1.18.2
- Bluetooth: xin gói to nhất, vùng nhận 1 MB. Đọc mã sau 0,4 giây ngừng thay vì 1,5 giây.
- Trả lời thêm câu hỏi còn giấy (ESC v). Đo riêng thời gian truyền và thời gian app nghỉ.

## 1.18.1
- Trả lời câu hỏi tình trạng dính ngay sau ảnh tem: app khỏi đứng chờ giữa các tem.
- Báo mã cho bot ngay khi đọc được, im 12 giây mới chốt danh sách. Bot tắt giữa chừng cũng không mất mã.
- Điện thoại nối rồi thì thôi phát Bluetooth. Nhật ký ghi mỗi tem nhận mất mấy giây.

## 1.18.0
- Nhận in từ điện thoại: đọc mã vạch trong ảnh tem app gửi, chuyển danh sách mã cho bot; bot hiện nút và in tem gốc theo hàng đợi. Không in ảnh của app nữa.
- Nhiều tem dính liền, xoay ngang, gửi nhiều đợt đều đọc được. Mã vạch thấy mà không đọc ra thì báo số lượng.

## 1.17.1
- Nhận in từ điện thoại: ghi rõ từng bước (đã nối, nhận bao nhiêu, kiểu lệnh gì, thấy mấy tem, vì sao không in). Trước đây không thấy hình tem thì im lặng.
- Ưu tiên kênh 1, vì nhiều app gọi thẳng kênh này khi không tìm thấy dịch vụ.
- Bot xem được các dòng này từ xa bằng /in tram.

## 1.17.0
- Nhận in từ điện thoại: bấm «Bluetooth…» là máy phát Bluetooth 3 phút, ghép đôi rồi chọn tên máy trong app là in được. Mặc định tắt.
- Đọc được lệnh TSPL (đẩy thẳng ra máy in), ảnh ESC/POS và CPCL (in lại đúng khổ giấy). Kiểu lạ thì không in, báo chủ app tên kiểu lệnh, không kèm nội dung tem.
- Chỉ điện thoại đã ghép đôi mới gửi được.

## 1.16.0
- Cửa sổ để yên 1 phút thì tự ẩn xuống cạnh đồng hồ. Chưa ghép nối, chưa chọn máy in hoặc chưa cho bot vào thì vẫn để hiện.

## 1.15.0
- Gỡ trạm in, tạo mã ghép nối mới: nhập đúng PIN rồi mới hiện câu hỏi, và chọn sẵn «Không».
- Chưa đặt PIN thì ẩn hai mục này. Chưa ghép nối, hoặc bot vắng mặt quá 30 phút thì vẫn hiện để còn gỡ được.

## 1.14.3
- Bỏ phần quét mã in lại tem: cửa sổ trạm in nhận nhầm mã người dùng đang quét vào Chrome. In lại hoặc in danh sách thì làm ở Telegram.
- Cửa sổ trạm in không tự được chọn khi phần mềm khác đóng cửa sổ, bấm nút cũng không giành bàn phím.

## 1.14.2
- Bỏ hẳn việc dò hết giấy ở nền: không mở cổng USB, không tự đoán lúc thay cuộn. Vẫn đếm tem và báo sắp hết giấy theo số đếm; thay cuộn thì bấm «Đã thay cuộn giấy».

## 1.14.1
- Sửa: thôi mở cổng USB của máy in mỗi 5 giây để dò hết giấy. Việc này chen vào lúc phần mềm khác ở máy này đang in.

## 1.14.0
- Cho máy kho chép cài đặt in (khổ giấy, độ đậm, tốc độ) của máy in tem. Chỉ đọc.

## 1.13.0
- Máy kho cần cài máy in thì lấy bộ driver đang chạy ở máy này qua bot, khỏi tải trên mạng. Chỉ gửi đúng thư mục driver của máy in tem.

## 1.12.1
- Bong bóng cạnh đồng hồ chỉ còn báo sắp hết giấy và lệnh in nhiều hơn giấy còn lại. Việc khác xem trong cửa sổ.

## 1.12.0
- Ô quét mã: quét (hoặc gõ) mã đơn rồi Enter là bot in lại tem.
- In xong danh sách dài thì báo chủ app; lệnh in nhiều tem hơn số giấy còn lại thì báo trước.
- Nhận ra hết giấy qua cờ chuẩn USB, không cần driver báo.

## 1.11.0
- Khám driver theo yêu cầu của bot: khổ giấy, tình trạng, bộ đếm của Windows và của máy in. Chỉ đọc.

## 1.10.0
- Tự nhận ra lúc thay cuộn giấy khi driver báo hết giấy cho Windows; không chắc thì hỏi chủ app.

## 1.9.0
- Đếm cả tem in thẳng từ máy này (đọc số trang trong hàng đợi in của Windows, không đọc nội dung).
- Theo dõi cuộn giấy: còn khoảng 30 tem thì hiện ở cạnh đồng hồ và báo chủ app. Lắp cuộn mới: Thêm… → Đã thay cuộn giấy.

## 1.8.0
- Nhận lệnh in từ mọi phần mềm trên máy kho (máy in «Tem GHN»), qua bot, mã hoá như tem thường.

## 1.7.0
- Xoay tem 90° / 180° / 270° (chỉnh từ bot).
- Trang thử mới: mã vạch dọc, mã vạch ngang và mã QR quét được, vạch đen kèm thước để soi điểm in hỏng.

## 1.6.0
- Có người đổi máy in, tạo mã mới, gỡ hoặc tắt trạm in thì báo về chủ app.
- Khoá PIN (chủ app đặt từ bot): các việc trên phải nhập PIN mới làm được. Sai 5 lần thì nghỉ 1 phút và báo chủ app.

## 1.5.0
- Giao diện mới: thẻ tình trạng có màu, số tem trong ngày, danh sách tem gần đây kèm lý do khi hỏng, nút Chép mã ghép nối.
- Lỡ bấm No khi Windows hỏi quyền thì có nút «Cho phép bot» để làm lại, không phải mở lại chương trình.
- Tình trạng máy in tự cập nhật; in hỏng lúc đang ẩn thì báo ở cạnh đồng hồ.

## 1.4.0
- Cửa sổ riêng có nút bấm thay cho cửa sổ dòng lệnh. Bấm X chỉ ẩn xuống biểu tượng cạnh đồng hồ; tắt hẳn bằng chuột phải → Thoát.

## 1.3.0
- Chạy ẩn: bật máy là nằm sẵn ở biểu tượng máy in cạnh đồng hồ, không chiếm thanh tác vụ. Bấm để mở cửa sổ, chuột phải để in thử hoặc tắt.

## 1.2.0
- Nhận chỉnh tem từ bot: xê dịch, đậm nhạt, cỡ tem.

## 1.1.0
- Tự nhận bản mới từ bot: kiểm chữ ký, chạy thử rồi mới thay; bản mới không mở được thì quay về bản cũ.

## 1.0.0
- Chạy trên máy Windows có cắm máy in tem, nhận tem từ bot qua mạng LAN và in khổ 80×80.
- Tự chọn máy in tem, tự mở khi đăng nhập Windows, chỉ nhận lệnh từ bot có mã ghép nối, dữ liệu mã hoá.
- Báo lại bot khi máy in tắt, hết giấy, mở nắp, kẹt giấy.
