package main

// Nhật ký thay đổi nhúng trong exe — dùng cho tin "🆕 Đã lên bản…" sau mỗi lần cập nhật
// (tự cập nhật hay chép exe bằng tay đều báo) và lệnh /moi.
//
// QUY ƯỚC: mỗi lần đổi số `version` trong main.go thì thêm một mục ở ĐẦU danh sách,
// viết cho người trong kho đọc (không viết thuật ngữ code).

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type relNote struct {
	Ver   string
	Fixed []string // 🛠 đã sửa — bản chi tiết cho chủ app
	New   []string // ✨ mới — bản chi tiết cho chủ app
	Hello string   // lời chào viết sẵn cho nhóm — có thì đăng nguyên văn 1 lần sau khi lên bản, thay cho danh sách Team
	Team  []string // tóm tắt cho anh em trong nhóm: chỉ điều họ thấy/dùng được, lời dễ hiểu (trống = không báo nhóm)
}

var changelog = []relNote{
	{Ver: "2.149.4",
		Fixed: []string{
			"💬 Lời bình cuối ngày bớt lặp: mỗi tối bot đổi cách mở đầu và cách chốt (28 tối mới quay lại 1 kiểu), câu mẫu xoay vòng, và ý nào vừa dùng mấy bữa (hàng cồng kềnh, về nhà ăn gì, xe về dồn) thì bot dặn AI tránh. Bấm «Câu khác» cũng đổi sang kiểu khác hẳn.",
		}},
	{Ver: "2.149.3",
		Fixed: []string{
			"📍 Bấm «Xe ở đâu» mà GHN không có định vị của xe đó: bot ghi ngay trong tin «GHN chưa có vị trí xe này» thay vì báo «GHN trả lời lạ (http 500)». Bấm dồn cũng chỉ hỏi GHN 1 lần mỗi 2 phút.",
		}},
	{Ver: "2.149.2",
		Fixed: []string{
			"🏷 Tên Telegram dạng «mã NV - TTB - NVPTTT - Họ Tên - bưu cục - số» giờ bot gọi đúng Họ Tên. Trước đây gặp chữ viết tắt đứng trước tên thì bot hiện nguyên cả dòng (kèm mã NV và số) trong tin «Đã in cho…».",
		}},
	{Ver: "2.149.1",
		Fixed: []string{
			"🔕 Trạm in xong danh sách từ máy kho thì không nhắn chủ app nữa (trước lúc báo lúc không, lại báo trễ). Chỉ nhắn khi có sự cố: hết giấy, sắp hết giấy, đổi cài đặt, sai PIN… In xong vẫn ghi ở «Gần đây» trên cửa sổ trạm và trong /nhatky.",
		}},
	{Ver: "2.149.0",
		New: []string{
			"🎚 Chỉnh tem ngay ở cửa sổ trạm in: Thêm… → Chỉnh tem. Có nút dịch trái, phải, lên, xuống, đậm, nhạt, to, nhỏ, xoay 90°, In thử và Về mặc định; không hỏi PIN. Chỉnh ở trạm hay bằng /in chinh đều ra cùng một cài đặt. Cần trạm in 1.26.0: chủ app gõ /in tram để cập nhật.",
			"Nút «In thử» ở trạm giờ in theo đúng cài đặt chỉnh tem đang dùng (trước in như gốc).",
			"Phần chỉnh chỉ áp dụng cho tem in qua bot; tem in thẳng từ Chrome ở máy trạm và danh sách từ máy kho vẫn theo cài đặt driver Windows.",
		}},
	{Ver: "2.148.3",
		Fixed: []string{
			"🧹 Dọn mã bên trong: bỏ hơn 30 hàm cũ không còn chỗ nào dùng (phần lớn là cách trình bày tin xe đời trước). Cách bot chạy và trả lời không đổi.",
		}},
	{Ver: "2.148.2",
		Fixed: []string{
			"🏠 Gỡ nút «Hiện địa chỉ». Lần tra đó xưng tên app trên GHN nên anh không cần dùng; địa chỉ vẫn xem trên trang Kiểm đơn như trước.",
		}},
	{Ver: "2.148.1",
		Fixed: []string{
			"🏠 Nút «Hiện địa chỉ» giờ đọc địa chỉ người nhận ở trang tra đơn của GHN (chỗ tra cũ không có địa chỉ). Vẫn chỉ chủ app, chỉ chat riêng, bấm mới lấy, tin tự xoá sau 10 phút.",
		}},
	{Ver: "2.148.0",
		New: []string{
			"🏠 Địa chỉ người nhận: dưới tin /don và /khach trong chat riêng của chủ app có nút «Hiện địa chỉ». Bấm mới hỏi GHN, địa chỉ ra 1 tin riêng tự xoá sau 10 phút; không lưu, không ghi nhật ký, không đưa AI, không bao giờ hiện trong nhóm. Tính chung 30 lượt tra mỗi giờ.",
			"GHN không trả địa chỉ ở chỗ bot đang tra thì bot báo rõ, và /nhatky ghi tên các mục GHN trả (không ghi nội dung) để dò tiếp.",
		},
	},
	{Ver: "2.147.1",
		Fixed: []string{
			"🤝 Thu hẹp trợ lý: chỉ vào việc khi câu anh nhắn có ý sai bảo rõ (gửi, nhắn, nhắc nhóm; bật, tắt, chạy, xem; dặn cách nói). Câu còn lại bot trả lời như trước bản 2.144.0: nhanh hơn, không tốn thêm lượt AI, ít hiểu sai.",
			"Bỏ câu mẫu, nút 👍, /tl dung và /tl thu (thừa so với nhu cầu). Vẫn giữ nút 👎 và /tl sai để dạy trợ lý, cùng các điều dặn cách nói.",
		},
	},
	{Ver: "2.147.0",
		New: []string{
			"🗣 Bot tự chỉnh cách nói theo lời anh: nhắn riêng «giảm tiếng Huế lại», «nói ngắn thôi», «bớt biểu tượng»… bot đọc lại thành 1 điều dặn, bấm ✅ Nhớ là bot làm theo trong mọi câu trả lời, cả trong nhóm, không cần cài bản mới.",
			"🎭 «Đổi giọng nghiêm túc hơn», «nói lầy lên» → bot đổi luôn cài đặt giọng điệu.",
			"/tl liệt kê các điều dặn (D1, D2…) · /tl bo d1: bỏ điều dặn D1. Tối đa 12 điều; điều dặn chỉ đổi cách nói, không đổi được luật về số liệu và thông tin khách.",
		},
	},
	{Ver: "2.146.2",
		Fixed: []string{
			"🗣 Bot nói ít tiếng Huế lại: mặc định nói tiếng phổ thông thân mật, chỉ pha tối đa 1 từ Huế khi chính câu đang trả lời có tiếng Huế, và không phải câu nào cũng pha. Bot vẫn hiểu tiếng Huế như cũ.",
		},
	},
	{Ver: "2.146.1",
		Fixed: []string{
			"🤝 Nhắn riêng «báo cáo xe», «tình hình xe» là anh muốn xem cho mình: bot trả lời thẳng số liệu như trước, không còn soạn tin gửi nhóm. Bot chỉ soạn tin gửi nhóm khi anh nhắc tới nhóm, anh em, mọi người hoặc bảo gửi, nhắn, thông báo, chúc, nhắc.",
		},
	},
	{Ver: "2.146.0",
		New: []string{
			"🚚 Mọi câu trả lời nhiều xe cùng một kiểu: 1 câu nói như đang trò chuyện, rồi mỗi xe 1 dòng «giờ · tuyến · còn bao lâu · thứ được hỏi» (kiện, tài xế, biển số). Áp dụng cho /xe, hỏi theo ca, nút ca, «xe sắp đến mấy kiện»…",
			"🚚 /kien và /taixe gõ trơn thì trả lời luôn mọi xe, không hỏi lại «anh muốn xem xe nào».",
			"Câu mở đầu do AI viết cho tự nhiên (bot kiểm mọi con số, giờ; lệch thì dùng câu tự ghép); các dòng xe bot tự ghép từ số liệu nên không sai số. Hỏi 1 xe vẫn trả lời bằng câu thường như cũ.",
		},
		Team: []string{"🚚 Hỏi xe gọn hơn: 1 câu trả lời rồi mỗi xe 1 dòng giờ, tuyến, còn bao lâu, số kiện hoặc tài xế. /kien, /taixe gõ trơn là có luôn."},
	},
	{Ver: "2.145.2",
		Fixed: []string{
			"🚚 /xe gọn lại: mỗi xe 1 dòng «giờ · tuyến · còn bao lâu», không lặp xe gần nhất 2 lần, bỏ mã chuyến dài (2 xe cùng tuyến mới kèm đuôi mã). Nút còn 2 hàng: các ca và Xem hết.",
			"🚚 Bấm nút dưới /xe thì bot sửa luôn tin đang có, không gửi thêm tin mới; có nút Tóm tắt để quay lại.",
			"Xe còn trên đường mà GHN chưa có số kiện: ghi «chưa có số kiện» 1 lần thay vì «0 kiện» ở từng xe.",
		},
		Team: []string{"🚚 /xe gọn hơn: mỗi xe 1 dòng giờ, tuyến, còn bao lâu. Bấm nút ca hay Xem hết thì bot sửa luôn tin đó, không gửi thêm tin."},
	},
	{Ver: "2.145.1",
		Fixed: []string{
			"Hỏi về chính bot («em viết bằng ngôn ngữ gì», «ai làm ra em») bot không còn đem đi tra web rồi trả lời chuyện website; bot trả lời về mình. Chi tiết kỹ thuật chỉ nói với chủ app trong chat riêng.",
			"Bỏ phần tham khảo cuối câu trả lời tra web (dòng «Nguồn: …», «Em đọc ở: …»).",
		},
	},
	{Ver: "2.145.0",
		New: []string{
			"🧠 Dạy trợ lý bằng phản hồi: dưới câu trợ lý trả lời có nút 👍 👎. Bấm 👎 (hoặc gõ /tl sai ngay sau câu bot hiểu sai) → bot hỏi «đúng ra em phải làm gì», anh nhắn 1 câu, bấm ✅ thì bot nhớ và áp dụng từ câu sau.",
			"🧠 Câu mẫu: bấm 👍 (hoặc /tl dung) để giữ «câu này làm vậy là đúng». /tl thu cho AI đọc lại mọi câu mẫu và báo câu nào giờ hiểu khác đi, không làm việc gì thật.",
			"/tl: xem các bài đã dạy và số câu mẫu · /tl bo 2: bỏ bài số 2. Chỉ chủ app, chỉ chat riêng; câu có số điện thoại thì không ghi.",
		},
	},
	{Ver: "2.144.0",
		New: []string{
			"🤝 Trợ lý hiểu mọi câu anh nhắn riêng, không còn bộ lọc «câu nào mới là ra lệnh»: nói tắt, nói trống không, nói tiếp chuyện đang dở đều được.",
			"🤝 Một câu làm được nhiều bước: «xem backlog, cái nào tồn quá 48h thì nhắc nhóm» → bot tự lấy backlog, tự soạn tin gửi nhóm. Bot tự xem được backlog, trạng thái đơn, tra web, nhịp xe trước khi làm.",
			"🤝 Dùng được gần hết lệnh của bot bằng lời và chạy thẳng, không hỏi lại. Nhớ 30 câu gần nhất của cuộc trò chuyện. Nhắn «ok» để gửi bản nháp không còn giới hạn 3 phút.",
			"Vẫn giữ: tin gửi nhóm phải qua anh duyệt; tên, số điện thoại khách không đưa cho AI và không vào nhóm; bot chỉ đọc trên GHN; lệnh cần PIN, cài bản mới, sao lưu, khoá bí mật anh tự gõ.",
		},
	},
	{Ver: "2.143.0",
		New: []string{
			"🤝 Trợ lý làm việc trong chat riêng của chủ app: anh nói bằng lời thường, bot hiểu ý rồi làm. «Chúc mừng năm mới mọi người bên nhóm đi em» → bot đưa bản nháp, bấm ✅ Gửi nhóm (hoặc nhắn «ok») mới gửi; nhắn «ngắn lại», «thêm lời cảm ơn» để sửa bản nháp.",
			"🤝 Chạy lệnh bằng lời: «xem backlog», «tắt xem số khách», «in lại GRL…». Lệnh chỉ xem thì chạy luôn, lệnh in và bật tắt thì bot hỏi lại bằng nút. Việc có giờ hẹn vẫn đi theo /viec.",
			"Giới hạn: chỉ chủ app, chỉ chat riêng; bot chỉ làm các việc có sẵn; lệnh cần PIN, cài bản mới, xem thông tin khách không chạy theo đường này; bản nháp có số điện thoại thì bot không gửi.",
		},
	},
	{Ver: "2.142.1",
		Fixed: []string{
			"📞 Bảng nổi xem số khách trình bày lại: số ở trên cùng, dưới là mã đơn kèm trạng thái, số tiền thu và dòng nhắc chỉ người bấm thấy.",
		},
	},
	{Ver: "2.142.0",
		New: []string{
			"📦 Thẻ 1 mã đơn giờ một kiểu cho mọi trường hợp: dòng đầu là mã và trạng thái, rồi tuyến, cân nặng, cuối cùng mới là kết quả in (đã in cho ai, mấy tờ). Chưa tra đơn thẻ cũng mở đầu bằng 📦 mã.",
			"🔄 Nút đầu hàng luôn có: 🔎 Tra, tra xong thành 📞 Số (khi được xem số), sau đó là 🔄 Tra lại để xem đơn đã đổi trạng thái chưa.",
		},
		Fixed: []string{
			"Trạng thái «Transiting» của GHN giờ hiện là «Đang luân chuyển».",
		},
		Team: []string{
			"📦 Thẻ mã đơn gọn lại: mã và trạng thái ở dòng đầu, kết quả in ở dòng cuối. Tra rồi có nút 🔄 Tra lại để xem đơn đã đổi chưa.",
		},
	},
	{Ver: "2.141.0",
		New: []string{
			"🔤 Chủ app dạy bot dạng mã đơn mới của GHN mà không cần bản cập nhật: gõ /ma MÃ_MẪU (ví dụ /ma GRLTST01_PR), bot nói nó hiểu thế nào rồi hỏi lại bằng nút, bấm ✅ mới nhớ. Dạy được đuôi chữ như _PR và đầu mã mới. Xem, bỏ, đổi: /ma · /ma bo PR · /ma doi PR (bỏ đuôi khi hỏi GHN).",
		},
		Fixed: []string{
			"Câu tìm trên mạng của trợ lý AI cũng xoá được mã đơn có đuôi chữ, không chỉ đuôi số.",
		},
	},
	{Ver: "2.140.6",
		Fixed: []string{
			"🖨 Gửi nhiều mã đơn để in: xuống dòng, cách nhau bằng dấu cách, dấu phẩy, hay trộn cả hai đều hiện thẻ in. Trước đây 1 dòng có 2 mã thì bot không coi là danh sách và chuyển cho trợ lý AI trả lời. Câu nói thường có lẫn mã đơn vẫn không bị coi là lệnh in.",
		},
		Team: []string{
			"🖨 Gửi nhiều mã đơn để in thì xuống dòng hay cách nhau bằng dấu cách đều được.",
		},
	},
	{Ver: "2.140.5",
		Fixed: []string{
			"📍 Xe ở đâu: bot đọc được thêm các kiểu GHN có thể trả vị trí (1 dòng đơn thay vì danh sách, tên mục lat / lng, toạ độ viết dạng chữ, toạ độ nằm trong mục con).",
			"📍 Khi không có vị trí, bot ghi rõ lý do vào nhật ký (GHN không có định vị của xe, GHN trả lời lạ, dữ liệu dạng lạ, hay có dòng mà thiếu toạ độ). Xem bằng /nhatky vị trí. GHN trả lời lạ thì tin cũng ghi rõ thay vì «chưa có vị trí».",
		},
	},
	{Ver: "2.140.3",
		Fixed: []string{
			"📦 Bảng /backlog thêm cột «<24h»: ba cột giờ (<24h, 24–48h, >48h) cộng lại đúng bằng cột Đơn. Nếu GHN trả các mốc cộng lại lệch tổng thì bot ghi rõ dưới bảng.",
		},
	},
	{Ver: "2.140.2",
		Fixed: []string{
			"📦 Bảng /backlog: cột trễ tách thành «24–48h» và «>48h» ngay trong bảng, bỏ mấy dòng trễ lặp lại bên dưới và bỏ cột Kg. Cân nặng xem ở /backlog full.",
		},
	},
	{Ver: "2.140.1",
		Fixed: []string{
			"📦 /backlog bản gọn hết rối: phần trễ gộp còn 2 mốc (24–48h và trên 48h) và nằm dòng riêng, không tràn xuống dòng nữa. Bảng cũng ghi 2 mốc này. Đủ từng mốc: /backlog full.",
		},
	},
	{Ver: "2.140.0",
		New: []string{
			"📦 /backlog gọn lại: mỗi loại 1 dòng, chỉ tách phần tồn từ 24 giờ. Bản từng mốc giờ như cũ: /backlog full.",
			"🎨 Nút có màu (cần Telegram bản mới): nút in màu xanh, nút bỏ và huỷ màu đỏ. Máy dùng Telegram cũ thì nút vẫn như trước.",
			"🧪 /caidat → Tính năng mới, cả hai đang tắt, thử trước rồi bật: «Bảng cho /backlog» (số liệu thành bảng thẳng cột, có nút xem thử) và «Ảnh tem hiện ngay trong nhóm» (bấm 👀 Tem thì ảnh hiện tại nhóm, chỉ người bấm thấy; Telegram phải xác nhận ảnh thử là tin riêng thì mới bật được, không xác nhận thì bot gỡ ảnh và quay về gửi chat riêng).",
		},
		Team: []string{
			"📦 /backlog gọn hơn, mỗi loại 1 dòng. Cần xem từng mốc giờ thì gõ /backlog full.",
		},
	},
	{Ver: "2.139.0",
		New: []string{
			"🧻 Cuộn giấy chỉ biết số mét: nhắn /in cuon 300m. Trạm in ước tính số tem trước, rồi tự học 1 cuộn ra được mấy tem sau khi đếm trọn một cuộn.",
			"🧻 Máy in báo hết giấy rồi in lại được thì trạm hỏi «Lắp cuộn mới?», ở cửa sổ trạm in và trong chat riêng. Bấm một bên là xong.",
		},
		Fixed: []string{
			"Danh sách từ máy kho đang in mà ngừng dưới 1 phút thì vẫn tính là một lần, không báo xong 2 lần. Đổi lại, tin «đã in xong» tới sau tem cuối chừng 1 phút. Cần trạm in 1.25.0, gõ /in tram để nâng.",
		},
	},
	{Ver: "2.138.3",
		Fixed: []string{
			"Trạm in 1.24.2: xử lý ảnh tem nhanh gấp đôi, cửa sổ không đứng khi đĩa hay máy in trả lời chậm, lúc ẩn thì tốn ít máy hơn, gặp lỗi lạ ở phần theo dõi hàng đợi thì tự chạy tiếp. Cài xong gõ /in tram để nâng trạm in.",
		},
	},
	{Ver: "2.138.2",
		Fixed: []string{
			"Trạm in 1.24.1: cửa sổ trạm in đang mở mà súng quét vẫn bắn được vào Chrome. Trước đây trạm in giữ bàn phím tới khi thu nhỏ hoặc bấm X. Cài xong gõ /in tram để nâng trạm in.",
		},
	},
	{Ver: "2.138.1",
		Fixed: []string{
			"Cài bản mới lúc mạng kho chập chờn: bước tự kiểm tra gọi Telegram được thử lại trong 1 phút thay vì hỏng ngay lần đầu, và nói rõ là do mạng.",
		},
	},
	{Ver: "2.138.0",
		New: []string{
			"📍 Tin báo xe sắp đến, đổi kiện, tăng mạnh, trễ có nút «Xe ở đâu»: bấm là hiện khoảng cách tới kho và nút bản đồ ngay trong tin đó. Xe vào kho thì nút tự mất.",
			"💬 Hỏi «xe trưa tới đâu rồi» thì câu trả lời kèm khoảng cách và link bản đồ.",
			"⏰ Tin xe trễ ghi luôn xe còn cách kho bao xa. Số km là đường chim bay, đường thật dài hơn.",
		},
		Team: []string{
			"📍 Dưới tin báo xe có nút Xe ở đâu, hoặc hỏi bot «xe trưa tới đâu rồi» là biết xe còn cách kho bao xa.",
		},
	},
	{Ver: "2.137.0",
		New: []string{
			"🏁 Xe biến mất khỏi Sắp đến: bot tra thêm mục Đã kết thúc của GHN. Chuyến GHN đã đóng thì báo rõ kết thúc lúc mấy giờ, không còn báo nhầm là «có thể bị huỷ». Chỉ gọi khi có xe biến mất, không tốn thêm lượt quét.",
		},
	},
	{Ver: "2.136.1",
		New: []string{
			"🔎 Thẻ 1 mã gọn hơn: 3 nút Tra, In, Tem chung 1 hàng; tra xong còn 3 dòng, tra rồi thì 🔎 đổi thành 📞 ngay tại chỗ. In xong thì «đã in» nằm luôn ở dòng trạng thái.",
			"🏬 Kho mình gọi bằng tên: Kho Phú Xuân. «Kho Phú Xuân ← Móng Cái» là hàng từ Móng Cái đã về, «Móng Cái → Kho Phú Xuân» là còn đang đi.",
			"👤 Chat riêng của chủ app: bấm Tra là tên khách hiện trong thẻ, bấm Số là số hiện trong thẻ, 10 phút sau tự ẩn.",
		},
	},
	{Ver: "2.136.0",
		New: []string{
			"⚙️ /caidat có trang 🔎 Tra đơn: bật tắt tra đơn cho nhóm, xem số khách, mở sổ xem số, lấy lại tên kho, đều bằng nút bấm.",
			"Bật tắt xong thì nút trên các thẻ mã gửi trong 1 giờ qua tự đổi theo, khỏi gửi lại mã.",
		},
	},
	{Ver: "2.135.1",
		New: []string{
			"📞 Số khách trong nhóm: xem được cả đơn đã giao, đang hoàn, để gọi khi có khiếu nại. GHN không cho xem thì bot báo rõ ở bảng nổi. Vẫn mỗi người 10 số 1 giờ và ghi sổ /don so.",
		},
	},
	{Ver: "2.135.0",
		New: []string{
			"🔎 Gửi trơn 1 mã: thẻ có thêm nút Tra đơn nằm trên nút In giấy. Bấm là thông tin đơn hiện ngay trong thẻ, in xong vẫn còn. Trong nhóm thì ai cũng bấm được (cần /don nhom bat).",
			"⚠️ Đơn đã xong hoặc giao ở kho khác thì thẻ nhắc trước khi in.",
			"📞 Số khách trong nhóm: hiện ở bảng nổi, chỉ người gửi mã và chủ app thấy. Mặc định tắt, bật: /don sdt bat. Chỉ đơn giao ở kho mình và chưa xong, mỗi người 10 số 1 giờ. Sổ ai xem: /don so.",
			"/don trong nhóm gọn lại: 1 đơn vài dòng, nhiều đơn mỗi đơn 1 dòng, bỏ khai giá và kích thước, trả lời thẳng vào tin người hỏi.",
		},
		Team: []string{
			"🔎 Gửi 1 mã đơn lên nhóm là có nút Tra đơn: hàng ở đâu, từ kho nào, thu khách bao nhiêu.",
		},
	},
	{Ver: "2.134.3",
		Fixed: []string{
			"/don bỏ chữ «đi xe tải»: đó là mã loại vận chuyển đường bộ của GHN, đơn nhỏ cũng có, dễ hiểu nhầm là phải giao bằng xe tải.",
		},
	},
	{Ver: "2.134.2",
		Fixed: []string{
			"/don: đơn đã giao hoặc đã trả shop không còn ghi «Đang ở kho»; kho mình hiện tên thay vì mã số.",
		},
	},
	{Ver: "2.134.1",
		Fixed: []string{
			"/don trong chat riêng của chủ app chụp màn hình được. Tin vẫn tự xoá sau 10 phút. /khach vẫn khoá như cũ.",
		},
	},
	{Ver: "2.134.0",
		New: []string{
			"🏬 Tên kho lấy thẳng từ danh sách kho của GHN, /don hiện tên thay cho mã số. Lấy 1 lần rồi nhớ, gặp mã lạ mới lấy lại, nhiều nhất 1 lần mỗi ngày.",
			"🔎 Tra kho: /kho 1119 hoặc /kho Phú Xuân, có link bản đồ.",
		},
		Fixed: []string{
			"Bot không đọc trang Thông tin đơn hàng để tìm tên kho nữa, vì trang đó có cả thông tin khách. Bỏ lệnh /don cautruc.",
			"AI nói sai giờ xe bằng cách đảo số (00:20 thành 20:00) thì bot chặn lại, dùng giờ đúng của GHN.",
		},
	},
	{Ver: "2.133.0",
		New: []string{
			"🏬 /don ghi rõ kho gửi, kho giao, đang ở đâu, mỗi ý 1 dòng, kèm tên kho. Bot tự học tên kho từ GHN rồi nhớ luôn; dạy hoặc sửa bằng /kho 1119 = tên kho.",
			"🧩 /don cautruc MÃ (chủ app, chat riêng): xem trang Thông tin đơn hàng của GHN trả những mục gì. Chỉ có tên mục, không có nội dung.",
		},
	},
	{Ver: "2.132.0",
		New: []string{
			"↩️ Trạm in 1.24.0: lúc máy rảnh cũng có dòng «In lại tem cuối» 1, 3 hoặc 5 tem, ngay dưới nút In thử. Bấm thì hỏi lại kèm các mã sẽ in, không hỏi PIN. Chỉ tính tem in qua bot trong 2 giờ gần nhất.",
		},
	},
	{Ver: "2.131.1",
		New: []string{
			"⚠️ Gửi lại danh sách vừa in xong chưa tới 10 phút thì bot nhắc rõ ai vừa in, lúc mấy giờ. Vẫn bấm In lại được như cũ.",
			"♻️ Tin kết quả của lượt in lần nữa ghi «In lại xong», nhìn vào là biết có tem ra 2 lần.",
		},
	},
	{Ver: "2.131.0",
		New: []string{
			"👤 /don MÃ trong chat riêng chủ app hiện luôn tên khách, bấm nút là số điện thoại hiện ngay trong tin đó. Tin tự xoá sau 10 phút. Trong nhóm không bao giờ có thông tin khách.",
		},
		Fixed: []string{
			"🧹 /don bỏ hẳn phần GHN không cho bot xem: nhân viên giao, chuyến, hành trình, nhắc token. Mục nào không có dữ liệu thì không ghi. Tra nhanh hơn vì bớt các lần gọi bị từ chối.",
			"Bỏ lệnh /tokentra và xoá token cũ đã lưu.",
		},
	},
	{Ver: "2.130.0",
		New: []string{
			"📞 Tra số điện thoại khách: sau /khach MÃ bấm nút «Hiện số điện thoại», hoặc nhắn «sđt khách MÃ». Chỉ chủ app, chỉ chat riêng, tin tự xoá sau 10 phút, bot không lưu số.",
		},
	},
	{Ver: "2.129.0",
		New: []string{
			"👤 Tra tên khách của 1 đơn: /khach MÃ hoặc nhắn «tên khách MÃ». Chỉ chủ app, chỉ trong chat riêng. Tin cấm chuyển tiếp, tự xoá sau 10 phút. Không hiện số điện thoại, không lưu lại.",
		},
	},
	{Ver: "2.128.0",
		New: []string{
			"🩹 Bot tự ghi câu bị chê, câu không biết, câu phải hỏi lại. Sau tổng kết mỗi ngày soạn tối đa 5 bài học gửi riêng chủ app, bấm ✅ mới nhớ. Chủ nhật báo tuần này khôn lên hay dở đi.",
			"🧠 Tự nhặt tối đa 3 điều mới trong đoạn chat nhóm mỗi ngày, chờ duyệt rồi mới ghi sổ tay. Bỏ số điện thoại, mã đơn. Xem, tắt: /tuhoc.",
			"📄 Gửi ảnh thông báo, PDF, Word kèm /nho thì bot đọc, tóm từng điều cho anh duyệt. Sổ tay chứa 300 mục, mỗi câu chỉ lấy phần liên quan.",
			"🔮 Học dần thói quen xe từ sổ xe: tuyến nào hay trễ bao lâu, ca nào hay off, thứ mấy nhiều hàng. Chỉ nói giờ đoán khi đã đoán sát hơn lịch GHN. Xem: /dudoan.",
			"🗓 Giao việc bằng lời: «thứ 7 17h nhắc dọn kho», «xe QB trên 300 kiện thì báo riêng anh». Xem, dừng, bỏ: /viec. Việc chưa làm được thì bot ghi lại.",
		},
		Fixed: []string{
			"Bài chờ duyệt không mất khi bot cập nhật hay bật lại, giữ 3 ngày.",
			"/quen xoá được nhiều mục một lần: /quen 3-9. /sotay từ khoá để tìm.",
		},
	},
	{Ver: "2.127.0",
		New: []string{
			"🚫 12:30 mà ca 2 vẫn không có xe nào thì bot tự báo nhóm «CA 2 HÔM NAY OFF», không chuông, mỗi ngày 1 lần. GHN trả thiếu hoặc xe vừa mất chưa chắc thì đợi, tới 14:30 vẫn chưa chắc thì thôi.",
			"🔔 Đã báo off mà sau đó có xe thì bot báo lại «CA 2 CÓ XE LẠI», có chuông.",
			"🎓 Anh em trong nhóm đề nghị dạy bot được bằng /day hoặc «bot ơi từ nay… thì…». Bot gửi chủ app duyệt bằng nút, duyệt xong mới nhớ và báo lại người đề nghị.",
		},
		Team: []string{
			"🚫 12:30 mà ca 2 không có xe thì em tự báo ca 2 off, có xe lại em báo ngay",
			"🎓 Em hiểu sai câu nào thì trả lời vào câu đó, gõ /day kèm ý đúng. Chủ app duyệt là em nhớ",
		},
	},
	{Ver: "2.126.0",
		New: []string{
			"🎓 Dạy bot bằng lời thường: gõ /day rồi nói sao cũng được, bot nói lại điều đã hiểu, bấm ✅ mới nhớ. Dạy được cả quy tắc «khi… thì…».",
			"Không cần lệnh: «bot ơi từ nay ai hỏi… thì…», «bot ơi dạy em nè: …». Trả lời vào câu bot nói sai rồi gõ /day cũng được.",
			"Anh em hỏi bằng câu khác mà cùng ý thì bot vẫn áp dụng bài đã dạy.",
		},
		Fixed: []string{
			"Dạy «đây không phải câu giỡn» không còn bị hiểu ngược thành câu giỡn.",
			"Lời dạy dài hoặc khó hiểu: bot hỏi lại, không báo «Đã học» khi chưa hiểu.",
		},
	},
	{Ver: "2.125.0",
		New: []string{
			"🚫 Qua đầu ca 1 tiếng mà không có xe nào thì bot nói thẳng «ca 2 hôm nay off». Hỏi «ca 2 off phải ko» thì trả lời đúng hay không ngay câu đầu.",
		},
		Fixed: []string{
			"Hỏi ca không có xe: trả lời gọn 1–2 dòng, chỉ nói xe kế tiếp và xe đã mất, bỏ mã chuyến dài.",
			"Gõ lệnh có dấu như «/dạy», «/đơn» vẫn nhận.",
		},
	},
	{Ver: "2.124.2",
		Fixed: []string{
			"❔ GHN báo mục «Đã rời kho» trống thì không coi là lỗi nữa: xe mất được báo ngay sau 2 lần quét, kèm chữ «chưa chắc».",
			"🛡 Tự bật lại: tài khoản Windows không có quyền admin vẫn có tác vụ canh mỗi 5 phút.",
			"🔎 Tra đơn: phần GHN không cho bot xem thì nghỉ hỏi 12 giờ; token tra cứu đã bị từ chối thì không gọi lại, có token mới là thử ngay.",
			"Hết báo nhầm lỗi chữ ký do bản phát hành đời cũ trên GitHub.",
		},
	},
	{Ver: "2.124.1",
		Fixed: []string{
			"❔ Xe mất khỏi danh sách bị báo trễ tới 2 tiếng vì GHN không trả lời mục Đã rời kho. Giờ quét 3 lần không thấy là báo, ghi rõ «chưa chắc».",
			"⏱ Gemini bận thì không bắt chờ 50 giây nữa: khoảng 14 giây là chuyển, thử Gemini bản nhẹ trước rồi mới tới Groq.",
			"💬 Tám chuyện: hiểu ai nhờ gì rồi mới đùa, bỏ chơi chữ gượng. Bị chê «hỏng rồi», «sai rồi» thì trả lời lại, không hỏi ngược. Gọi tên gọn «anh Hiếu».",
			"Bản cũ hơn trên GitHub không còn bị ghi nhầm là lỗi chữ ký.",
		},
	},
	{Ver: "2.124.0",
		New: []string{
			"💬 Dạy bot bằng cách trả lời: bot hiểu sai câu nào thì trả lời vào câu đó, gõ «/day đây là câu giỡn». Bot nhớ ý của cả câu; dạy là câu giỡn thì lần sau không tra xe, không tra web.",
			"Xem và xoá như cũ: /tudien, /boday kèm số mục.",
		},
	},
	{Ver: "2.123.0",
		New: []string{
			"✅ Xe từng báo mất mà GHN hiện lại thì bot nhắn «đã có lại» kèm giờ dự kiến.",
		},
		Fixed: []string{
			"Câu chửi đùa kiểu «rứa mả cha mi» không còn bị hiểu là mã đơn hay đem đi tra web. Chọc ghẹo, tám chuyện thì không tra; câu đáp vui không gắn nguồn.",
			"Bỏ tiếng đệm «rứa», «hí», «hỉ», «nờ», «chừ» đứng trơ ở cuối câu.",
		},
	},
	{Ver: "2.122.3",
		Fixed: []string{
			"❌ Xe mất khỏi danh sách mà dự kiến tới trong 3 tiếng thì báo ngay, dù thuộc ca sau. Xa hơn mới để tin đầu ca nhắc.",
			"❌ Xe ca sau vừa thêm rồi mất: trước đây im luôn, giờ tin đầu ca vẫn có dòng «Không còn».",
			"🚚 Hỏi theo ca: xe đã mất không còn bị đếm là «hiện có», ghi riêng một dòng. Mức kiện thường ngày ghi đúng nguyên văn, không để AI nói lại sai nghĩa.",
		},
	},
	{Ver: "2.122.2",
		Fixed: []string{
			"🚨 Hỏi tình hình mà sót chuyện lớn vừa xảy ra: giờ tìm riêng tin 24 giờ qua, đọc bài mới trước, chuyện lớn phải nói ngay câu đầu.",
			"📅 Ngày trong câu trả lời viết kiểu 28/12, mỗi ý 1 dòng có dấu chấm, nguồn chỉ ghi ở cuối.",
		},
	},
	{Ver: "2.122.1",
		Fixed: []string{
			"🔋 Bỏ giới hạn 15 câu tự tra web mỗi ngày.",
			"🔁 Hết lượt tra của Tavily thì lần lượt thử Gemini, Groq, Claude tự tra. Groq hết lượt model chính thì dùng model nhỏ. Không AI nào tra được thì trả lời theo hiểu biết chung và nói rõ là chưa tra được.",
		},
	},
	{Ver: "2.122.0",
		New: []string{
			"🧭 Trợ lý hiểu câu cụt: đọc tin đang được trả lời và đoạn chat để biết anh em hỏi gì, rồi tự quyết có cần tra web không.",
			"🔎 Bảo «tra đi», «tìm giúp», «search» là tra thật. Chuyện thời sự, giá cả, thể thao… tự tra dù không có chữ «tin tức». Chuyện nước ngoài tìm cả báo tiếng Việt lẫn tiếng Anh.",
			"📚 Câu cần tra: trả lời thẳng trước, rồi các ý chính kèm ngày, bối cảnh và nguồn. Viết tiếng phổ thông.",
			"🔋 Mỗi ngày bot tự tra tối đa 15 câu để không hết lượt miễn phí; bảo tra thẳng thì không tính vào đó.",
		},
		Fixed: []string{
			"Hết kiểu nói «em có thể tra cứu trên…» rồi không tra. AI tự nhận chưa có tin mới thì bot tra rồi trả lời lại.",
			"Câu có tra web trước đây quên mất tin đang được trả lời.",
		},
	},
	{Ver: "2.121.3",
		Fixed: []string{
			"▶️ Bỏ việc tự dừng danh sách khi 2 tem liền máy in chưa báo xong, tránh dừng nhầm. Máy in báo tắt, hết giấy, kẹt giấy thì vẫn dừng như trước.",
		},
	},
	{Ver: "2.121.2",
		Fixed: []string{
			"📏 Tem in đủ 80 × 80: dùng đúng khổ giấy có sẵn trong driver, không tự xin khổ khác làm tem bị co.",
			"🩺 /in driver ghi rõ vùng in của tem, thôi báo nhầm «có gì đó khác thường» khi máy in vẫn bình thường.",
			"⏸ Máy in không báo xong 2 tem liền thì dừng danh sách, không dồn hết vào hàng đợi.",
		},
	},
	{Ver: "2.121.1",
		Fixed: []string{
			"📦 Tin in xong gọn hơn: đơn nhiều tờ ghi số tờ ngay sau tên, danh sách gom còn một dòng.",
			"🖨 Nút In thêm 1 tem đổi thành In lại, vì đơn nhiều tờ thì in lại đủ mọi tờ.",
		},
	},
	{Ver: "2.121.0",
		New: []string{
			"📶 Mã vạch in ra đều nét: mỗi vạch rộng tròn chấm in, súng dễ quét hơn.",
			"⚡ In danh sách nhanh hơn: tem sau được gửi ngay khi tem trước xong, bớt tới 0,4 giây mỗi tờ.",
		},
	},
	{Ver: "2.120.2",
		Fixed: []string{
			"⚡ Lấy tem nhanh hơn nhiều: Chrome ẩn mở sẵn một lần rồi dùng lại, không mở lại cho từng tem. Có người gửi mã là máy chuẩn bị luôn.",
		},
	},
	{Ver: "2.120.1",
		Fixed: []string{
			"📐 Tem in ra giữ đúng cỡ và lề như in trên web GHN, không phóng chữ ra sát mép giấy nên không mất dòng đầu.",
		},
	},
	{Ver: "2.120.0",
		New: []string{
			"📄 In tem theo đúng cách GHN chia trang, như lúc bấm in trên web: GHN ra mấy trang thì in mấy tờ, bot không tự cắt nữa. Trang nào không chia được thì mới dùng cách cắt cũ.",
		},
	},
	{Ver: "2.119.2",
		Fixed: []string{
			"📦 Đơn nhiều kiện mà mỗi kiện 2 tờ: in đủ từng tờ một giấy, đúng cỡ. Trước đó 2 tờ bị dồn vào 1 giấy nên nhỏ và mờ.",
		},
	},
	{Ver: "2.119.1",
		Fixed: []string{
			"🗂 Bot khởi động lại hay cập nhật xong, thẻ mã chưa bấm vẫn dùng được nút In, Xem mã, Bỏ, khỏi gửi lại mã. Thẻ giữ 2 giờ từ lúc gửi như trước.",
		},
	},
	{Ver: "2.119.0",
		New: []string{
			"👀 Xem tem ở nhóm: ảnh vào chat riêng của người bấm, nhóm chỉ có một câu báo rồi tự xoá sau 2 phút. Dưới ảnh có nút 🖨 In giấy. Ai chưa mở bot thì bấm Start một lần là có ảnh.",
			"⚡ In trước: tin đang chờ và /in cho ghi rõ ai cho in trước.",
		},
	},
	{Ver: "2.118.1",
		Fixed: []string{
			"🔒 Gửi mã hay ảnh lên nhóm: nút In giấy, Xem tem, In thêm, Bỏ chỉ người gửi và chủ app bấm được. Người khác cần thì gửi lại mã.",
		},
	},
	{Ver: "2.118.0",
		New: []string{
			"⬆️ Ở trạm in có nút In trước cho lượt gấp. Máy đang dừng cũng bấm được, chạy lại là lượt đó đi trước.",
			"↩️ In lại tem cuối lúc kẹt giấy: không hỏi PIN nữa, ai đứng ở máy in cũng bấm được.",
		},
	},
	{Ver: "2.117.0",
		New: []string{
			"↩️ Kẹt giấy hỏng tem: đang tạm dừng thì ở trạm in có nút in lại 1, 3 hoặc 5 tem cuối, bấm Tiếp tục là in lại rồi chạy tiếp.",
			"🔖 Danh sách từ 20 tem có thêm 1 tờ ngăn ở đầu, ghi xấp của ai, mấy tem, mấy giờ. Tắt trong /caidat → 🖨 In tem, hoặc /in ngan tat",
		},
	},
	{Ver: "2.116.1",
		Fixed: []string{
			"👀 Xem tem: tem cao không còn bị Telegram cắt mất dòng đầu ở khung chat.",
			"📦 Đơn GHN trả nhiều tờ (như CK) thì ghi rõ «GHN trả 2 tờ», khỏi nhầm với số kiện 1/1 trên tem.",
		},
	},
	{Ver: "2.116.0",
		New: []string{
			"🗂 Trình quản lý in ở trạm hiện thêm lệnh in thẳng từ máy đó và danh sách máy kho đang ra giấy; dừng, chạy tiếp, xóa được cả hai.",
		},
		Fixed: []string{
			"⏸ Trạm in đang tạm dừng thì mọi lệnh đều đợi, kể cả lệnh in thẳng. Bấm In tiếp ở Telegram hay Tiếp tục ở trạm đều chạy lại cả máy.",
		},
	},
	{Ver: "2.115.0",
		New: []string{
			"🗂 Cửa sổ trạm in thành trình quản lý in: thấy đang in tới tem mấy, còn bao lâu, ai đang chờ; bấm Tạm dừng, Tiếp tục, Xóa, In lại ngay tại máy in.",
		},
		Fixed: []string{
			"⏸ Tạm dừng giờ là dừng cả máy: lượt sau không chen lên. Bấm In tiếp thì chạy nốt lượt đang dở rồi mới tới lượt sau.",
			"🖥 Đang tạm dừng thì danh sách mới từ máy kho cũng đợi, quá 30 phút thì bỏ và báo chủ app.",
		},
	},
	{Ver: "2.114.2",
		Fixed: []string{
			"✖️ Lượt đang tạm dừng: ai cũng bấm Tạm dừng, In tiếp được, nhưng chỉ người gửi hoặc chủ app mới Bỏ được phần còn lại.",
		},
	},
	{Ver: "2.114.1",
		Fixed: []string{
			"⏸ Đang in danh sách thì bấm Tạm dừng, muốn chạy tiếp thì bấm ▶️ In tiếp. Tin tạm dừng ghi ai bấm, còn bao nhiêu tem.",
			"🔄 Phần đang tạm dừng giữ tới hết ngày, bot khởi động lại hay cập nhật vẫn bấm In tiếp được.",
		},
	},
	{Ver: "2.114.0",
		New: []string{
			"🧩 Danh sách mã dài bị Telegram cắt thành nhiều tin: em tự nối lại thành một danh sách, mã bị đứt đôi cũng nối lại.",
			"📋 Mỗi lần in được tới 1.500 mã (trước là 300). Cả nhóm in được 1.500 tem mỗi giờ.",
			"🧹 In đủ hết danh sách thì em xoá tin mã đã gửi cho gọn. Còn mã lỗi, mã chưa chắc đã ra giấy thì giữ nguyên tin để dò. Em không có quyền xoá thì thả 👌.",
			"✅ Tin kết quả có nút Xem mã để coi lại danh sách vừa in, giữ được 3 ngày.",
		},
	},
	{Ver: "2.113.2",
		Fixed: []string{
			"👀 Nút Xem tem đổi icon, câu «chưa in qua em» đổi thành «Hôm nay bot chưa in mã này».",
			"🕐 Ảnh xem tem chừa trắng bên dưới, giờ gửi của Telegram không đè lên số kiện nữa. Tem in ra giấy giữ nguyên.",
		},
	},
	{Ver: "2.113.1",
		Fixed: []string{
			"👁 Xem tem: chữ chuyển lên trên ảnh, để ảnh không nằm sát dưới hàng nút và bị che mất phần đầu tem.",
		},
	},
	{Ver: "2.113.0",
		New: []string{
			"♻️ Thẻ in kể rõ mã nào hôm nay đã in, ai in, lúc mấy giờ, in mấy lần. Áp dụng cho cả thẻ 1 mã lẫn danh sách.",
			"📋 Danh sách có nút Xem mã: mở đủ các mã ngay trên thẻ, có đánh số, dài quá thì lật trang. Bấm Thu gọn là gọn lại, không gửi thêm tin.",
		},
	},
	{Ver: "2.112.1",
		Fixed: []string{
			"👁 Nút Xem ảnh đổi thành 👁 Xem tem, không còn bị cắt chữ. Thẻ 1 mã ghi rõ hôm nay đã in hay chưa.",
		},
	},
	{Ver: "2.112.0",
		New: []string{
			"📷 Ảnh chụp bị rung tay: em đoán hướng và độ dài vệt nhoè, gỡ nhoè rồi đọc lại, cả mã QR lẫn mã vạch. Chỉ làm khi cách thường không đọc được nên ảnh rõ vẫn nhanh như cũ. Cách làm lấy từ lõi quét của dự án ShipKey.",
		},
	},
	{Ver: "2.111.0",
		New: []string{
			"📷 Đọc thêm mã QR trên tem, lấy từ lõi quét của dự án ShipKey. Tem GHN in cùng một mã ở cả QR lẫn mã vạch, nên rách, loá hay nhăn mất cái này thì em đọc cái kia. QR rách một góc hay giấy nhăn nhẹ vẫn đọc được.",
		},
		Fixed: []string{
			"📷 Mã vạch bị loá đọc nhầm vài ký tự thì em bỏ, không hiện nút in mã sai. Có QR thì em lấy theo QR.",
		},
	},
	{Ver: "2.110.2",
		Fixed: []string{
			"🏷 Nhận mã đơn bắt đầu bằng GY (như GRLTST01 nhưng đầu GY) ở mọi chỗ: gửi trơn, danh sách, tra đơn, đọc từ ảnh. Trước đây gửi trơn 1 mã GY thì em không hiện nút, mã GY toàn chữ thì bị báo sai.",
			"🏷 Nhận thêm mã NVS + 9 số in trên tem của shop.",
			"📷 Bộ đọc mã trong ảnh làm lại: đọc được tem chụp xa, hơi nhoè, giấy nhăn, vạch in mờ, và nhanh hơn trước.",
		},
	},
	{Ver: "2.110.1",
		Fixed: []string{
			"⚙️ /caidat có thêm trang 🖨 In tem: bấm một cái là bật hoặc tắt cho nhóm in, đọc mã từ ảnh, điện thoại gửi là in, in thẳng, nhắc mất kết nối. Kèm nút Chỉnh tem, Ai đã in, Sổ in, Hàng chờ, Cuộn giấy, Khoá PIN.",
			"🖨 /in → ⚙️ Cài đặt mở cùng trang đó, dấu ✅ đổi ngay tại chỗ, không phải bấm qua tin thứ hai.",
		},
	},
	{Ver: "2.110.0",
		New: []string{
			"🔄 Hàng đợi in không mất khi bot tắt hay cập nhật. Mở lại em hỏi có in tiếp không; tem đang in dở thì em chỉ rõ mã để nhìn giấy, khỏi in trùng.",
			"📷 Tem rách, mờ: chụp mã vạch gửi vào nhóm, em đọc mã rồi hiện nút 🖨 In giấy. Gửi nhiều ảnh thì gom thành một danh sách. Ghi /in kèm ảnh thì in luôn. Ảnh đọc xong bỏ ngay. Tắt: /in chup tat",
			"📱 Danh sách từ app GHN trên điện thoại có thể tự in khi đủ mã, mặc định tắt. Bật: /in dt bat",
			"👤 /in ai: ai đã in mã nào, mã nào in nhiều lần. Tra 1 mã: /in ai MÃ. Chỉ chủ app xem, trong chat riêng.",
		},
		Fixed: []string{
			"🎚 /in chinh: dịch tem thì em tự thu nhỏ vừa đủ, không cắt mất mép bên kia nữa. Đang bị cắt thì bảng chỉnh báo cắt bao nhiêu mm.",
		},
	},
	{Ver: "2.109.3",
		Fixed: []string{
			"⚡ Trạm in 1.18.2: nhận Bluetooth nhanh hơn, xin gói dữ liệu to nhất, đọc mã ngay khi vừa nhận xong mỗi tem.",
			"⏱ Danh sách từ điện thoại ghi rõ gửi mất bao lâu, chậm do sóng hay do app nghỉ giữa các tem.",
		},
	},
	{Ver: "2.109.2",
		Fixed: []string{"📱 Danh sách nhận từ app GHN trên điện thoại chỉ gửi vào chat riêng của chủ app, không gửi vào nhóm."},
	},
	{Ver: "2.109.1",
		Fixed: []string{
			"📱 In từ app GHN: danh sách dài dần trên cùng một tin theo từng tem app gửi, không còn chốt sớm khi app chưa gửi xong.",
			"⚡ Trạm in 1.18.1: trả lời app ngay sau mỗi tem, và thôi phát Bluetooth khi điện thoại đã nối, để dành sóng cho dữ liệu.",
			"🔌 Bot tắt giữa lúc điện thoại đang gửi thì lúc mở lại vẫn nhận đủ mã.",
		},
	},
	{Ver: "2.109.0",
		New: []string{
			"📱 In từ app GHN trên điện thoại: chọn shop, bấm in sang máy trạm in. Em đọc mã vạch rồi hiện danh sách trong nhóm kèm nút 🖨, bấm là in tem gốc từ GHN theo hàng đợi.",
			"🔢 Nhiều tem gửi liền nhau được gom thành một danh sách. Tem nào em không đọc được mã thì báo số lượng để đếm lại.",
		},
	},
	{Ver: "2.108.3",
		New:   []string{"📱 /in tram kể luôn phần nhận in từ điện thoại: điện thoại nào vừa nối, nhận bao nhiêu, kiểu lệnh gì, vì sao chưa in."},
		Fixed: []string{"📱 Trạm in 1.17.1: điện thoại gửi sang mà không thấy hình tem thì em báo, không im lặng nữa. Nhận ở kênh nhiều app hay gọi."},
	},
	{Ver: "2.108.2",
		New: []string{"🏷 Đang in thì có thanh tiến độ với con tem chạy dần, mã vừa in và còn khoảng bao lâu. Gọn trong 3 dòng chữ, không kèm hình."},
	},
	{Ver: "2.107.2",
		Fixed: []string{"🔢 Mã kiện có đuôi _1, _2 (GHN không nhận): em tự bỏ đuôi, in đủ tem các kiện như trên web. Gửi nhiều kiện của cùng một đơn thì chỉ in một bộ."},
	},
	{Ver: "2.107.1",
		Fixed: []string{"📦 GHN trả về mấy tờ tem thì in đúng mấy tờ. Em gửi nguyên mã cho GHN, kể cả mã có đuôi _1, _2, không tự đoán đơn cồng kềnh hay chọn kiện nữa."},
	},
	{Ver: "2.107.0",
		New: []string{
			"📦 Đơn cồng kềnh (CK) tự in 2 tem. Em nhận ra từ chính trang tem của GHN, khỏi phải gửi mã 2 lần.",
			"🔢 Mã kiện có đuôi _1, _2… in đúng tem của kiện đó. Đơn nhiều kiện gửi mã không đuôi thì in đủ tem các kiện.",
			"🔎 Mã sai thì em nói sai ở đâu: thiếu, thừa ký tự, lẫn chữ trong dãy số, hoặc có ký tự dễ gõ nhầm.",
			"🏷 Gửi trơn 1 mã VNGH… hay ICT… cũng hiện nút In giấy, Xem ảnh như mã GR….",
		},
		Fixed: []string{"⚪ GHN trả về trang tem trắng thì em báo, không in tờ giấy trắng."},
	},
	{Ver: "2.106.0",
		New: []string{
			"📱 Trạm in 1.17.0: bấm «Bluetooth…» ở góc dưới là máy phát Bluetooth như một máy in. Ghép đôi điện thoại rồi chọn tên máy trong app GHN để in. Mặc định tắt, đang thử nghiệm.",
			"🔎 App gửi kiểu lệnh nào trạm in chưa đọc được thì em nhắn chủ app tên kiểu lệnh, không kèm nội dung tem.",
		},
	},
	{Ver: "2.105.0",
		New: []string{
			"📦 Gửi trơn mã đơn vào nhóm là có 2 nút: 🖨 In giấy và 🖼 Xem ảnh. Mã hôm nay in rồi thì nút đổi thành In lại.",
			"⏳ Hàng đợi in chung: nhiều người gửi cùng lúc thì em in lần lượt, xong phần ai em nhắn tên người đó. Cần gấp thì bấm ⚡ In trước.",
			"🖼 Ảnh tem trong nhóm chỉ gửi khi có người bấm, không chuyển tiếp được, tự xoá sau 10 phút.",
			"📋 /in cho xem được cả hàng đợi của nhóm.",
		},
		Fixed: []string{
			"🔁 Hai người cùng gửi một mã thì chỉ ra 1 tem.",
			"📚 Tem in lẻ trong nhóm không còn chen vào giữa danh sách của người khác.",
			"🧻 Máy in hết giấy hay mất kết nối thì cả hàng dừng, giữ nguyên thứ tự, bấm In tiếp là chạy lại.",
			"⚡ Xem ảnh rồi in, hoặc in thêm trong 10 phút thì khỏi lấy lại tem từ GHN, ra giấy nhanh hơn.",
		},
	},
	{Ver: "2.104.0",
		New: []string{
			"🖨 Gõ /in là hiện bảng nút: in tiếp, in lại, hàng chờ, sổ in, nhãn chữ to. Chat riêng của chủ app thêm Cài đặt và Sửa lỗi. Lệnh cũ vẫn gõ được.",
			"🔒 Trong nhóm gửi /in kèm mã là ra giấy luôn, không còn ảnh tem có tên, số điện thoại, địa chỉ khách. Tem hôm nay in rồi thì em hỏi lại bằng nút.",
			"💬 Câu nói thường trong nhóm như «GRL… in mã này» thì em hiện nút, bấm mới in.",
			"📋 In xong danh sách, em kể rõ mã nào trùng, mã nào bỏ qua, mã nào không lấy được tem và vì sao.",
		},
		Fixed: []string{"🔫 Gửi nhiều lệnh in liền nhau trong nhóm: em in lần lượt, không còn bắt chờ vài giây rồi gõ lại."},
	},
	{Ver: "2.103.6",
		Fixed: []string{
			"🔤 Mã đơn toàn chữ, không có số nào, trước đây bị báo «không phải mã đơn» khi in danh sách. Giờ in được bình thường.",
			"💬 Câu nói thường như «in giúp em đơn …», «… tới đâu rồi» cũng nhận mã toàn chữ.",
		},
	},
	{Ver: "2.103.5",
		New: []string{"🫥 Trạm in 1.16.0: cửa sổ để yên 1 phút thì tự ẩn xuống cạnh đồng hồ, vẫn in bình thường."},
	},
	{Ver: "2.103.4",
		New: []string{"🔒 Trạm in 1.15.0: hỏi PIN trước rồi mới cho gỡ hay đổi mã ghép nối; chưa đặt PIN thì ẩn hai mục đó. Đặt PIN: /in khoa 4821 trong chat riêng."},
	},
	{Ver: "2.103.3",
		Fixed: []string{"Trạm in 1.14.3: bỏ phần quét mã in lại, vì nó nhận nhầm mã đang quét vào Chrome rồi in ra tem. In lại hoặc in danh sách thì gửi mã ở Telegram."},
	},
	{Ver: "2.103.2",
		Fixed: []string{"Trạm in 1.14.2: bỏ hẳn việc dò hết giấy, chỉ còn đếm tem. Thay cuộn thì bấm «Đã thay cuộn giấy» ở trạm in hoặc nhắn /in cuon moi."},
	},
	{Ver: "2.103.1",
		Fixed: []string{"Trạm in 1.14.1: thôi mở cổng USB của máy in mỗi 5 giây, vì việc này chen vào lúc Chrome hay phần mềm khác đang in."},
	},
	{Ver: "2.103.0",
		New: []string{
			"📋 In theo danh sách: gửi mỗi dòng 1 mã đơn, bấm nút là in lần lượt ra trạm in, tối đa 300 mã. Gõ /in rồi dán danh sách thì in luôn.",
			"👥 Bật /in nhom bat thì cả nhóm kho xem và in tem được; cài đặt máy in vẫn chỉ chủ app đổi.",
		},
	},
	{Ver: "2.102.0",
		New: []string{"📡 GHN không trả danh sách xe sắp đến quá 5 phút thì em báo anh, xe vào kho vẫn báo bình thường."},
		Fixed: []string{
			"GHN lỗi hoặc trả thiếu danh sách: em giữ số cũ và ghi rõ là số liệu chưa đủ, không trả lời nhầm «0 xe» nữa.",
			"Chưa tra được «Đã rời kho» thì chưa báo xe biến mất; tra lại tới khi có, quá lâu mới báo và nói rõ là chưa chắc.",
			"Danh sách trong kho bị thiếu thì không tính nhầm xe đã bàn giao xong.",
		},
	},
	{Ver: "2.101.0",
		New: []string{
			"🩺 /in kiemtra: xem đường in từ máy kho ra máy in thông tới đâu, hỏng chỗ nào thì chỉ cách sửa; bấm nút in thử 1 tem từ xa.",
			"📎 Cài máy in trên máy kho mà hỏng thì tệp lỗi tự về chat riêng của anh.",
		},
	},
	{Ver: "2.100.0",
		New: []string{"🩺 cai-may-in-tem.exe chép luôn khổ giấy, độ đậm từ trạm in; có mục Kiểm tra in thử 1 tem và chỉ ra chỗ hỏng; bị kẹt driver thì tự dọn sạch rồi cài lại."},
	},
	{Ver: "2.99.0",
		New: []string{"🔄 Máy kho tự lấy driver máy in từ trạm in: chạy cai-may-in-tem.exe là nó chép bộ driver đang chạy tốt bên đó sang rồi cài, khỏi tải trên mạng."},
	},
	{Ver: "2.98.1",
		Fixed: []string{"Trạm in bớt thông báo: bong bóng trên máy đó chỉ còn báo sắp hết giấy và lệnh in nhiều hơn giấy còn lại, mỗi cuộn 1 lần."},
	},
	{Ver: "2.98.0",
		New: []string{
			"🔁 Quét mã ở máy có máy in là ra lại tem, khỏi mở Telegram. Tắt / bật: /in quet.",
			"✂️ /in doan 57 80: in lại một đoạn của danh sách từ máy kho (giữ trong bộ nhớ 30 phút).",
			"✅ In xong danh sách dài thì bot nhắn. Lệnh nhiều tem hơn số giấy còn lại thì bot báo trước khi in.",
			"🧻 Nhận ra hết giấy qua cờ chuẩn USB của máy in, không cần driver báo.",
		},
		Fixed: []string{"/in driver báo nhầm khổ giấy sai và kẹt giấy trong khi máy in bình thường."},
	},
	{Ver: "2.97.0",
		New: []string{"🩺 /in driver: đọc driver và máy in ở trạm in — khổ giấy đang đặt, có báo hết giấy không, bộ đếm của Windows và của máy in."},
	},
	{Ver: "2.96.0",
		New: []string{"🧻 Tự nhận ra lúc thay cuộn giấy nếu driver máy in báo hết giấy. Không chắc thì bot hỏi, không tự đếm lại bừa."},
	},
	{Ver: "2.95.0",
		New: []string{"🧻 /in cuon 500: khai cuộn giấy, bot nhắn khi còn khoảng 30 tem. Đếm cả tem in qua bot, in từ máy kho và in thẳng ở máy có máy in."},
	},
	{Ver: "2.94.2",
		Fixed: []string{
			"Máy tắt đột ngột không còn làm mất tin báo xe: tin được ghi xuống đĩa cùng lúc với việc ghi nhớ xe, mở máy lại là gửi tiếp.",
			"Tin chờ gửi chỉ bị xoá khi Telegram đã nhận. Mất mạng, cập nhật bot giữa chừng cũng không mất.",
			"Một nhóm bị lỗi không còn giữ chân tin của nơi khác; tin dài gửi dở thì gửi tiếp từ phần còn thiếu.",
			"Mất mạng lúc xe bàn giao xong: có mạng lại bot vẫn sửa tin thành ✅.",
			"Tin phải bỏ vì chờ quá 12 giờ, hoặc bị Telegram từ chối, thì bot báo anh.",
		},
	},
	{Ver: "2.94.1",
		Fixed: []string{
			"Token Telegram và SESSION trong config.json được mã hoá bằng tài khoản Windows của máy kho.",
			"Nhật ký không còn ghi token khi lỗi mạng; nhật ký cũ được dọn lúc khởi động.",
			"Bot không lưu nội dung tin nhắn cuối vào botstate.json nữa (có thể là PIN, key).",
			"Đặt giờ theo dõi từ 06:00 thì đúng 06:00, không bị đổi thành 05:00.",
			"Mã nguồn: thay tên, số điện thoại, mã đơn thật trong mẫu thử bằng dữ liệu giả.",
		},
	},
	{Ver: "2.94.0",
		New: []string{"🖥 In từ máy kho: /in so và /in cho đếm được số tem trong mỗi lệnh. Dữ liệu kiểu lạ thì bot ghi là không đếm được, không đoán."},
	},
	{Ver: "2.93.0",
		New: []string{"📒 /in so có thêm phần máy kho: hôm đó in mấy đợt, giờ nào, bao nhiêu lệnh, lệnh nào bị bỏ hoặc không chắc đã ra giấy. Chỉ đếm, không lưu nội dung tem."},
	},
	{Ver: "2.92.1",
		Fixed: []string{
			"In danh sách dài từ máy kho: phần mềm tách hơn 20 tem thành từng lệnh riêng thì bot bỏ bớt tem. Giờ nhận tới 1000 lệnh chờ, đầy thì Windows giữ hộ, không bỏ.",
			"Tem ra đúng thứ tự bấm in; bot đang in danh sách dài thì /in của người khác không phải đợi.",
			"Còn tem chờ in thì bot in xong mới cập nhật, khỏi mất tem.",
			"30 phút giữ lệnh tính từ lúc máy in kẹt, không tính lúc xếp hàng; bỏ nhiều lệnh thì báo gộp 1 tin.",
		},
	},
	{Ver: "2.92.0",
		New:   []string{"🖥 /in cho: xem các lệnh in từ máy kho đang chờ và lý do, có nút huỷ từng lệnh hoặc huỷ hết (/in cho bo)."},
		Fixed: []string{"Bấm bỏ đúng lúc bot đang thử in thì tem vẫn có thể ra; giờ đã huỷ là không in, còn lệnh đang gửi thì bot nói rõ không huỷ kịp."},
	},
	{Ver: "2.91.0",
		New: []string{"🖥 In từ mọi phần mềm trên máy kho: chạy cai-may-in-tem.exe một lần là có máy in «Tem GHN», bấm Ctrl+P cả danh sách là ra trạm in đúng thứ tự. Trạm in tắt hoặc hết giấy thì bot giữ lại 30 phút, có lại tự in và báo anh."},
	},
	{Ver: "2.90.1",
		New: []string{"🔄 /in chinh có nút Xoay 90°: đầu in bị sọc thì xoay tem cho mã vạch dễ quét hơn. Trang thử (/in tram thu) có mã vạch và mã QR thật, in ra quét là biết đạt chưa. Trạm in từ 1.1.0 tự nhận."},
	},
	{Ver: "2.90.0",
		New: []string{"🏷 /in chu: in nhãn chữ to 80×80 để dán kiện, kệ. Có mẫu bấm sẵn, hoặc gõ chữ riêng: /in chu KỆ B2, /in chu DỄ VỠ x3 (3 tờ). 6 kiểu vẽ, đổi kiểu và chọn số tờ ngay dưới ảnh, bấm 🖨 mới in."},
	},
	{Ver: "2.89.1",
		Fixed: []string{"Cập nhật bot không còn cửa sổ đen nháy lên trên máy kho."},
	},
	{Ver: "2.89.0",
		New: []string{"🔧 Có người đổi máy in, tạo mã ghép nối mới, gỡ hoặc tắt trạm in thì bot nhắn anh ngay. 🔐 /in khoa 4821 (chat riêng): các việc đó phải nhập PIN mới làm được; bỏ PIN: /in khoa tat."},
	},
	{Ver: "2.88.0",
		New: []string{"🖨 Trạm in có giao diện mới: thẻ tình trạng có màu, số tem hôm nay, danh sách tem gần đây kèm lý do khi hỏng. In hỏng lúc đang ẩn thì báo cạnh đồng hồ. Trạm in từ 1.1.0 tự nhận."},
	},
	{Ver: "2.87.1",
		Fixed: []string{"🖨 Trạm in: bấm X chỉ ẩn xuống cạnh đồng hồ, không tắt nữa; tắt hẳn bằng chuột phải biểu tượng → Thoát. Cửa sổ có nút bấm thay cho gõ số."},
	},
	{Ver: "2.87.0",
		New: []string{"🖨 Trạm in chạy ẩn: nằm ở biểu tượng máy in cạnh đồng hồ, bấm để mở cửa sổ, chuột phải để in thử hoặc tắt. Trạm in từ 1.1.0 tự nhận bản này."},
	},
	{Ver: "2.86.0",
		New: []string{"📒 Sổ in: /in so xem hôm nay in tem nào, mấy tờ, tem nào còn thiếu (ngày khác: /in so 24/12). /in tiep in các tem còn thiếu, /in lai in lại tem cuối."},
	},
	{Ver: "2.85.0",
		New: []string{"🔔 Trong giờ làm, trạm in đang chạy mà mất kết nối hoặc máy in hết giấy, tắt quá khoảng 10 phút thì bot nhắn anh, có lại cũng nhắn. Tắt: /in nhac tat."},
	},
	{Ver: "2.84.0",
		New: []string{"🎚 /in chinh: chỉnh tem bằng nút — xê trái phải lên xuống, đậm nhạt, cỡ tem, in thử ngay."},
	},
	{Ver: "2.83.0",
		New: []string{"⬆️ Trạm in tự lên bản: bản mới nằm sẵn trong bot, bot thấy trạm in cũ hơn thì gửi sang. Trạm in kiểm chữ ký, chạy thử rồi mới thay; không chạy được thì giữ bản cũ. Bản 1.0.0 phải mở tram-in.exe mới một lần."},
	},
	{Ver: "2.82.0",
		New: []string{"🖨 Có trạm in thì /in gửi ảnh kèm nút In giấy: xem ảnh trước, bấm mới ra giấy; nhiều mã thì in cả hoặc chọn từng tem. Chỉ chủ app bấm được. Muốn in thẳng như cũ: /in may bat."},
	},
	{Ver: "2.81.0",
		New: []string{"🖨 Trạm in: máy in tem cắm ở máy khác cùng Wi-Fi cũng in được, không cần chia sẻ máy in Windows. Mở tram-in.exe trên máy đó, gửi mã nó hiện ra: /in tram MÃ. Sau đó /in MÃĐƠN là ra giấy, bot báo lại khi máy in tắt, hết giấy, kẹt giấy. Xem: /in tram · in thử: /in tram thu."},
	},
	{Ver: "2.80.1",
		Fixed: []string{"/don: phần hành trình qua kho đọc đúng dữ liệu tra cứu nội bộ, thêm vài thao tác luân chuyển gần nhất (mã kiện, mã NV). Chỉ hiện khi GHN cho bot lấy được."},
	},
	{Ver: "2.80.0",
		New: []string{"🌙 10 phút trước giờ nghỉ, bot gửi chủ app xem trước lời bình tối nay: ✅ dùng câu này · 🔄 câu khác · ❌ tối nay không kèm. Không bấm gì thì bot tự gửi kèm tổng kết; có thêm xe sau đó thì viết lại theo số mới. Tắt: /loibinh duyet tat."},
	},
	{Ver: "2.79.0",
		New:   []string{"👍 /loibinh có nút Giọng này hay: câu nào bấm thì bot giữ làm mẫu (tối đa 6 câu), lần sau viết theo giọng đó. Xem: /loibinh mau · bỏ: /loibinh boqua 2. Câu mẫu có trong bản sao lưu."},
		Fixed: []string{"Lời bình không còn mở đầu bằng «Dạ»; chữ «chừ» không bị đặt gượng ở cuối câu («mỏi rồi chừ»), cả khi chat."},
	},
	{Ver: "2.78.1",
		Fixed: []string{
			"Lời bình: chờ Gemini lâu hơn (60 giây), chưa xong thì thử lại kiểu nghĩ ít trước khi nhờ AI khác. /loibinh ghi rõ vì sao Gemini không viết được.",
			"Lời bình cụt kiểu «Sáng dồn, tối ập. Ăn cơm nhé.» bị loại, bắt viết lại; không nói buổi nào dồn xe khi không có số liệu, không chúc «mai nghỉ».",
		},
	},
	{Ver: "2.78.0",
		New: []string{
			"📤 /loibinh có nút: Gửi vào nhóm · Câu khác · Thôi. Chỉ chủ app bấm được, trong chat riêng; chưa bấm gửi thì nhóm không thấy gì.",
			"🌦 Lời bình cuối ngày biết thời tiết trong ngày (mưa buổi nào, to hay nhẹ, nóng lạnh), chỉ nhắc khi ăn nhập.",
		},
	},
	{Ver: "2.77.0",
		New: []string{
			"💬 Lời bình cuối ngày do Gemini viết: được nghĩ kỹ và thử lại khi quá tải, chỉ nhờ AI khác khi Gemini hỏng hẳn. Lời văn nói nhịp của ngày thay vì đọc lại số, biết ngày lễ, ngày mai, nhóm trực, hàng tồn, và không viết lặp mấy bữa trước.",
			"/loibinh (chủ app, chat riêng): viết thử lời bình ngay, không gửi vào nhóm.",
		},
	},
	{Ver: "2.76.1",
		Fixed: []string{"Tiếng Huế: bot không còn tự gọi mình là «mi», không thả chữ «rứa» lạc lõng cuối câu, không trích lại chữ của người hỏi trong ngoặc kép. Câu nào lỡ sai thì bot tự sửa trước khi gửi."},
	},
	{Ver: "2.76.0",
		New: []string{"🗣 /day dạy được cả tiếng địa phương: /day ốt dột = xấu hổ. Bot tự nhận ra đây là từ địa phương (không phải tên xe), khớp đúng dấu (mô khác mơ), ưu tiên nghĩa anh dạy hơn nghĩa có sẵn. /tudien đánh dấu 🗣 các từ này."},
	},
	{Ver: "2.75.0",
		New:   []string{"🗣 Bot rành tiếng Huế hơn: «Cha là nhiều» hiểu là «trời ơi nhiều quá» (không phải nói về ba), hiểu thêm nớ, tê, ri, chộ, hung, mi, tau, bây, ốt dột, ngái… và chữ viết tắt a, m, t, ak. Ai nói tiếng Huế thì bot đáp lại pha chút tiếng Huế; ai nói phổ thông thì bot nói phổ thông."},
		Fixed: []string{"Bot không còn đổi nhầm «việc chi tiết» thành «việc gì tiết».", "Bot bớt đùa kiểu bẻ chữ trong ngoặc kép khi không hiểu câu."},
	},
	{Ver: "2.74.0",
		New: []string{"/don thêm thông tin hàng: ⚖️ cân nặng (kèm quy đổi nếu hàng kềnh), kích thước, nhãn (cồng kềnh, đi xe tải, dễ vỡ…); 🧩 đơn nhiều kiện ghi số kiện ở từng kho; ℹ️ khai giá, thao tác đang chờ (đơn chưa xong), tiền thu khi giao thất bại, kho hoàn (đơn giao lỗi/hoàn)."},
	},
	{Ver: "2.73.6",
		Fixed: []string{
			"/xe trơn: kể luôn từng xe (🟠 trong kho / 🔵 sắp đến, giờ, số kiện), nút hỏi nhanh vẫn ở dưới — không chỉ hỏi lại nữa.",
			"Xe đã rời kho: ghi «đã rời kho (vào kho lúc HH:MM)»; xe biến khỏi danh sách GHN mà không có giờ vào kho thì nói rõ như vậy thay cho «không còn trong danh sách nữa».",
		}},
	{Ver: "2.73.5",
		Fixed: []string{
			"Hỏi theo ca: ghi đúng giờ ca như /ca (vd. ca 2 11:00–14:00), không còn ghi 11:00–18:00. Xe tới trễ sau giờ ca vẫn tính vào ca đó như trước.",
			"Ca chưa hết mà số kiện còn ít: không còn nói «ít hơn mọi ngày khoảng 100%», chỉ nói ca chưa hết và mọi ngày ca này thường khoảng bao nhiêu kiện.",
		}},
	{Ver: "2.73.4",
		Fixed: []string{"Tra cứu nội bộ: GHN từ chối bot dù token trong Chrome dùng được → bot nghỉ dò 1 giờ (không gọi GHN vô ích bằng token thật) và báo đúng nguyên nhân thay vì «token hết hạn»."},
	},
	{Ver: "2.73.3",
		New: []string{"🔄 /tokentra quet [MÃĐƠN] (chủ app, chat riêng): dò lại token trong Chrome máy kho ngay, khỏi đợi 5 phút; kèm mã đơn thì thử tra luôn và báo kết quả."},
	},
	{Ver: "2.73.2",
		Fixed: []string{"Tra cứu nội bộ: khi GHN từ chối token (401), nhật ký ghi kèm lời GHN báo để tìm nguyên nhân."},
	},
	{Ver: "2.73.1",
		Fixed: []string{
			"Tự lấy token tra cứu nội bộ: đọc đúng khoá «token» trong trình duyệt dù không phải dạng UUID, thử tối đa 3 ứng viên; ghi nhật ký (/nhatky) tên khoá tìm thấy và lý do từ chối để chẩn đoán.",
			"Máy không có quyền admin: bỏ tác vụ «khi đăng nhập» (cần admin), vẫn giữ tác vụ canh mỗi 5 phút nên không còn báo «Access is denied».",
		}},
	{Ver: "2.73.0",
		New: []string{"/don thêm dòng 🗺 hành trình qua các kho (lấy ở tra cứu nội bộ, chỉ đọc). Đọc theo tài liệu nên có thể lệch trường — nếu thiếu, /nhatky don cho biết lý do."},
	},
	{Ver: "2.72.0",
		New: []string{"/don gộp 2 nguồn: nhanh.ghn.vn (trạng thái, kho, tiền) + tra cứu nội bộ (NV giao, 4 bước gần nhất: giờ · thao tác · NV · kho). Mọi đơn đều tra thêm nhật ký bước nếu đã có token tracuunoibo; lỗi token chỉ nhắc chủ app khi đơn đã tới bước giao."},
	},
	{Ver: "2.71.2",
		Fixed: []string{
			"/don: đơn \"Đang lưu kho\" (thường sau khi giao lỗi) giờ cũng tra NV giao qua tra cứu nội bộ.",
			"/don: API thông tin giao trả 401 → nghỉ gọi 1 giờ, không ghi nhật ký lặp.",
			"Máy không có quyền admin: tự bật lại dùng tác vụ theo tài khoản Windows thay vì báo \"Access is denied\" mỗi lần chạy.",
			"Nhật ký cập nhật: cùng một lỗi kiểm tra chỉ ghi 1 lần, không lặp mỗi giờ.",
		}},
	{Ver: "2.71.1",
		New: []string{"🔑 Tự lấy token tra cứu nội bộ: Chrome/Edge máy kho đã đăng nhập tracuunoibo.ghn.vn thì bot tự đọc token (như SESSION), thử dùng được mới lưu (mã hoá). Token hết hạn → tự lấy lại khi anh đăng nhập lại trên máy kho; không cần /tokentra nữa (vẫn dùng được)."},
	},
	{Ver: "2.71.0",
		New: []string{
			"🔑 /tokentra TOKEN (chủ app, chat riêng): lưu token trang tra cứu nội bộ (tracuunoibo.ghn.vn) — tin chứa token bị xoá ngay, token mã hoá trên máy kho. Xoá: /tokentra xoa.",
			"🚚 /don đơn đang giao / giao thất bại: có token thì bot tra cứu nội bộ → «Đã gán NV giao: mã NV (tên nếu đã biết) · giao lúc …». GHN che tên / SĐT nên bot chỉ có mã NV; tên tự nhớ dần từ các đơn đã giao xong. Token hết hạn → bot nhắc chủ app.",
		},
	},
	{Ver: "2.70.8",
		Fixed: []string{"🔎 /don: GHN từ chối lịch sử thao tác (401) → ghi kèm lời GHN báo vào nhật ký để tìm nguyên nhân, và nghỉ gọi API lịch sử 1 giờ cho khỏi gọi vô ích. Thông tin giao lỗi cũng ghi nhật ký."},
	},
	{Ver: "2.70.7",
		Fixed: []string{"🚚 /don đơn giao thất bại / đang giao không hiện nhân viên: giờ dò mã chuyến ở mọi chỗ trong lịch sử thao tác (kể cả phần mô tả «… vào chuyến đi 26C…»), ưu tiên chuyến của kho mình, rồi tra nhân viên cầm chuyến."},
	},
	{Ver: "2.70.6",
		Fixed: []string{"📦 /don: trạng thái FAIL_TO_DELIVER → «Giao thất bại»; thêm nhiều mã trạng thái nội bộ khác, mã lạ thì đoán theo từ khoá, không còn hiện chữ HOA có gạch dưới. Đơn không tìm được chuyến thì ghi nhật ký (/nhatky) để kiểm tra."},
	},
	{Ver: "2.70.5",
		Fixed: []string{"🚚 /don: bỏ mã chuyến, chỉ ghi «Đã gán NV giao: mã tên» (kèm giờ đi / xong)."},
	},
	{Ver: "2.70.4",
		Fixed: []string{"🚚 /don đơn đang giao: có mã chuyến thì tra luôn chi tiết chuyến → hiện mã + tên nhân viên đang cầm chuyến và giờ chuyến bắt đầu (không hiện SĐT nhân viên)."},
	},
	{Ver: "2.70.3",
		Fixed: []string{
			"📦 /don đơn đang giao: trước thiếu dòng 🚚 → giờ lấy chuyến gán gần nhất (ưu tiên kho mình) từ lịch sử thao tác, kèm giờ gán.",
			"🚚 Đơn đã giao xong: thêm mã nhân viên trước tên (vd 3000001 Lê Văn Mẫu) cho dễ đối chiếu trang Danh sách chuyến đi.",
		},
	},
	{Ver: "2.70.2",
		Fixed: []string{"📦 /don gọn 4 dòng theo anh chọn: trạng thái · kho lấy → giao, đang ở đâu · tiền người nhận trả · chuyến + nhân viên giao. Bỏ khối lượng và lịch sử (đỡ 1 lần gọi GHN)."},
	},
	{Ver: "2.70.1",
		New: []string{
			"📦 /don thêm: 💰 tiền người nhận trả (kèm thu hộ), 🚚 chuyến + nhân viên giao + giờ xong, 🕐 lịch sử thao tác (8 dòng gần nhất). Bỏ hẳn các dòng xem / sửa thông tin người nhận; không hiện SĐT nhân viên.",
		},
	},
	{Ver: "2.70.0",
		New: []string{
			"📦 /don MÃĐƠN: tra đơn — trạng thái (đã giao, đang giao…), kho lấy → kho giao, đang ở kho nào, khối lượng, cồng kềnh. KHÔNG hiện tên / SĐT / địa chỉ khách. Nói thường cũng được: «GRLTST01 tới đâu rồi», «tra GRLTST01».",
			"Chủ app luôn dùng được; cho cả nhóm: /don nhom bat (lệnh hiện trong menu «/» của nhóm). Hỏi lại cùng mã trong 10 phút không gọi GHN; cả nhóm tối đa 60 lần tra / giờ.",
			"🧠 AI dùng kết quả vừa tra: hỏi «mã này giao chưa» sau khi tra → AI trả lời đúng số liệu; chưa tra thì AI gợi ý /don MÃ.",
		},
	},
	{Ver: "2.69.2",
		Fixed: []string{"🖨 Chú thích ảnh tem: «🖨 Tem MÃ · 19:04 20/12» — giữ ngày, bỏ chữ «in lúc» (đa số chỉ gửi ảnh, không in giấy)."},
	},
	{Ver: "2.69.1",
		Fixed: []string{"🖨 Chú thích ảnh tem gọn 1 dòng: «🖨 Tem MÃ · in lúc 19:30» (bỏ ngày cho khỏi rớt dòng trên điện thoại)."},
	},
	{Ver: "2.69.0",
		New: []string{
			"🧠 AI bớt bịa: luôn được đưa giờ ca, khung theo dõi, danh sách việc bot làm / không làm được. Câu trả lời có giờ không có trong dữ liệu → bot bắt AI trả lời lại. Bỏ câu hứa hão kiểu «có cập nhật em sẽ báo ngay».",
			"🛠 AI dùng số liệu của bot: hỏi giờ xe hay đến → AI đọc nhịp xe đã học (/nhip); backlog vừa lấy → AI dùng luôn số đó (không gọi thêm GHN); nhắc mã đơn → AI nói thẳng là không tra được đơn và chỉ /in MÃ để xem tem.",
			"📡 Mất kết nối GHN quá 5 phút → báo vào NHÓM (trước là 1 giờ) để anh em xem web; có lại thì báo ✅. Lúc mất kết nối bot thử lại 2 phút/lần.",
		},
	},
	{Ver: "2.68.0",
		New: []string{
			"💬 Lấy tem bằng câu nói thường: «GRL7TST4 in mã này», «in lại tem grl7tst3», «in tem GRL7AAAA, GRL7BBBB» — bot hiểu như /in. Chat riêng chủ app: nói thẳng. Nhóm kho (đã /in nhom bat): không cần gọi «bot ơi». Câu phải có cả mã đơn (chữ + số) lẫn chữ «in» / «tem» / «phiếu».",
		},
		Fixed: []string{"🖨 Ảnh tem lại dùng biểu tượng máy in như trước: «🖨 Tem … · in lúc …»."},
	},
	{Ver: "2.67.0",
		New: []string{
			"🧾 /in nhiều mã một lần: /in MÃ1 MÃ2 MÃ3 (cách nhau dấu cách hoặc phẩy, tối đa 10) → gửi chung 1 album ảnh.",
			"🧹 Ảnh tem gửi trong nhóm tự xoá sau 24 giờ (kể cả khi «tự dọn tin cũ» đang tắt). Ảnh trong chat riêng giữ nguyên.",
			"📋 Bật /in nhom bat thì lệnh /in hiện trong menu «/» của nhóm; tắt thì ẩn đi.",
		},
	},
	{Ver: "2.66.1",
		Fixed: []string{
			"🧾 Ảnh tem hàng cồng kềnh (trang có 2–3 tờ giống nhau) giờ chỉ giữ 1 tờ. Ảnh tem không còn bị mất phần đầu (tên shop, người nhận).",
		},
	},
	{Ver: "2.66.0",
		New: []string{
			"👥 /in cho cả nhóm: chủ app gõ /in nhom bat → ai trong nhóm kho gõ /in MÃĐƠN thì ảnh tem gửi thẳng vào nhóm. Anh em chỉ lấy ảnh, không in giấy ở máy kho, không đổi được cài đặt; cả nhóm tối đa 40 tem/giờ. Tắt: /in nhom tat.",
		},
	},
	{Ver: "2.65.1",
		Fixed: []string{
			"🧾 /in MÃĐƠN giờ mặc định CHỈ gửi ảnh tem vào chat riêng của chủ app, không in giấy ở máy kho. Muốn in giấy thêm: /in may bat (tắt: /in may tat). Bỏ lệnh /in anh.",
		},
	},
	{Ver: "2.65.0",
		New: []string{
			"📷 /in xong, bot gửi ẢNH TEM vừa in vào chat riêng của chủ app (không gửi nhóm vì tem có thông tin khách). App chụp trang tem bằng Chrome chạy ẩn — chỉ chụp, không in thêm — rồi cắt lề trắng. Tắt / bật: /in anh tat · /in anh bat.",
		},
	},
	{Ver: "2.64.0",
		New: []string{
			"🖨 /in MÃĐƠN (chủ app): in tem nhiệt 80×80 ra máy in mặc định của máy kho — giống bấm «In nhiệt» trên trang In phiếu trả. App mở Chrome/Edge hồ sơ riêng ở chế độ in thẳng, cửa sổ tự đóng sau 20 giây. Tem có thông tin khách nên không gửi lên Telegram. Cùng mã trong 1 phút: gõ «/in MÃ lai» mới in thêm.",
		},
	},
	{Ver: "2.63.0",
		New: []string{
			"✍️ AI trả lời hiện dần từng chữ: trong chat riêng chữ chạy dần như ChatGPT (bản nháp động của Telegram), xong thì thành tin chính thức. Trong nhóm (Telegram chưa cho bản nháp): câu dài, AI viết lâu thì bot gửi trước rồi sửa dần, tối đa 8 lần, vẫn nhường tin báo xe; câu ngắn trả lời 1 lần như cũ.",
			"Câu cần tra web (giá vàng, tin tức…) vẫn trả lời 1 lần. Mạng hỏng giữa chừng thì tự hỏi lại kiểu cũ. Chủ app tắt / bật: /hiendan tat · /hiendan bat.",
		},
	},
	{Ver: "2.62.3",
		Fixed: []string{
			"📥 Tải tệp cập nhật / sao lưu khi mạng kho chập chờn: đứt giữa chừng thì lần sau tải TIẾP phần còn lại, không tải lại từ đầu; lần nào tải thêm được thì không tính là hỏng.",
			"🔁 Lỗi mạng báo bằng tiếng Việt dễ hiểu (vd «mạng ở kho bị ngắt giữa chừng») thay cho câu tiếng Anh «connection was forcibly closed».",
			"💬 Lời bình AI cuối ngày: bỏ bớt bộ lọc quá chặt (ngoặc kép giờ được gỡ chứ không loại cả câu, cho phép 3 con số, thử 3 lần) — mấy tối trước không có lời bình.",
		},
	},
	{Ver: "2.62.2",
		Fixed: []string{
			"⏳ Xe đã bị báo kẹt bàn giao mà sau đó bàn giao xong: trước đây bot chỉ âm thầm sửa tin xe đến kho cũ (kéo lên mới thấy), nên trông như bot không báo. Giờ bot gửi thêm 1 dòng «✅ MT_HU_01 (mã) hết kẹt: bàn giao xong 20:43 · 1h57p» và thêm dòng ✅ vào chính tin ⏳ kẹt.",
		},
	},
	{Ver: "2.62.1",
		Fixed: []string{
			"🔒 Các lệnh /checkin (đổi giờ, bot, lệnh gửi, tắt / bật, đăng xuất, lưu mã API) lưu cài đặt theo từng mục, không ghi đè cả tệp cấu hình như trước. Dọn 1 hàm không còn dùng; câu chữ nhận quà thống nhất.",
		},
	},
	{Ver: "2.62.0",
		New: []string{
			"🎁 Khôi phục tự nhận quà mỗi ngày (chủ app, chat riêng: /checkin) theo cách mới của bot Zaka: gửi /me rồi bấm đúng nút «Quà mỗi ngày» dưới tin trả lời, đọc câu bot báo rồi gửi anh. Chỉ bấm nút có đúng chữ đó — không bấm «Mua điểm» hay «Xóa hết»; nút mở trang / ứng dụng hoặc đòi mật khẩu thì không bấm và báo anh. Đổi chữ nút: /checkin nut <chữ> · chỉ gửi lệnh không bấm: /checkin nut -. Cần cài lại chương trình phụ (tệp .ghnchk, bản 1.1.0) và đăng nhập lại.",
		},
		Fixed: []string{
			"Bỏ phần tự xoá tệp phiên nhận quà lúc khởi động (thêm ở 2.56.2 khi gỡ tính năng).",
		},
	},
	{Ver: "2.61.0",
		New: []string{
			"🌦 Tin đầu ca có thêm 1 dòng thời tiết trong khung giờ của ca: nhiệt độ và khả năng mưa; mưa từ 60% thì ghi giờ mưa nhiều nhất và nhắc «che hàng cồng kềnh». Nguồn Open-Meteo như /thoitiet; lỗi mạng thì bỏ dòng. Chủ app tắt / bật: /thoitietca tat · /thoitietca bat.",
			"📌 Backlog theo ngày: tổng kết cuối ngày lưu số backlog lấy · giao · trả và thêm dòng «so hôm qua: lấy +8, giao −63, trả =». Không gọi GHN thêm lần nào (vẫn 1 lần lúc tổng kết).",
		},
		Team: []string{
			"🌦 Tin đầu ca giờ có dòng thời tiết trong ca, mưa thì bot nhắc che hàng.",
		},
	},
	{Ver: "2.60.1",
		Fixed: []string{
			"🛡 Tin «gửi bù» không còn trùng: hộp thư chờ giữ mã chuyến của tin xe đến kho, mỗi chuyến chỉ giữ 1 tin cho mỗi nơi nhận, và lúc gửi bù bỏ qua nơi đã nhận rồi.",
			"Gửi tin mà Telegram trả lời quá lâu: không gửi lại ngay trong vài giây nữa (Telegram có thể đã nhận) — đây là nguyên nhân tin xe đến kho bị lặp khi mạng kho chập chờn.",
		},
	},
	{Ver: "2.60.0",
		New: []string{
			"📜 Lệnh /nhatky (chỉ chủ app, chỉ trong chat riêng): xem nhật ký máy kho ngay trên điện thoại — /nhatky (40 dòng mới nhất), /nhatky loi (chỉ dòng lỗi), /nhatky <mã chuyến hoặc chữ bất kỳ>. Token bot, SESSION, key AI, mật khẩu được che trước khi gửi.",
		},
		Fixed: []string{
			"Tin bị Telegram từ chối định dạng: thử lại bỏ link gọi điện (giữ in đậm) trước, vẫn lỗi mới gửi dạng chữ thường; nhật ký ghi rõ lỗi và đoạn đầu tin để dò nguyên nhân.",
			"Gửi tin chờ Telegram trả lời tới 45 giây (trước 20 giây): mạng kho chậm làm app tưởng gửi lỗi rồi gửi lại — một nguyên nhân có thể của tin trùng.",
		},
	},
	{Ver: "2.59.10",
		Fixed: []string{
			"🛡 Sửa lỗi tin «xe đã đến kho» bị gửi lặp nhiều lần vào chat riêng của chủ app. Thêm 2 lớp chặn: (1) cùng 1 chuyến đã báo 🟠 trong 60 phút thì không báo lại, dù GHN trả dữ liệu chập chờn; (2) đã gửi tin xe đến kho của chuyến tới một nơi rồi thì lần gửi lại tới nơi đó bị bỏ. Tin phải gửi dạng chữ thường (do lỗi định dạng) nay vẫn được nhớ, nên vẫn sửa thành ✅ khi bàn giao xong và được thả cảm xúc; nhật ký ghi rõ lỗi định dạng để dò nguyên nhân.",
		},
	},
	{Ver: "2.59.9",
		Fixed: []string{
			"Tổng kết: lịch trực ngày mai dùng biểu tượng 🔔 (sáng màu, dễ thấy trên nền tối).",
		},
	},
	{Ver: "2.59.8",
		Fixed: []string{
			"Tổng kết: lịch trực ngày mai dùng biểu tượng 🔜 (sắp tới).",
		},
	},
	{Ver: "2.59.7",
		Fixed: []string{
			"Tổng kết: dòng loại kiện ghi «Cồng kềnh 637 · bao 72»; lịch trực ngày mai dùng 🌅 (bình minh) cho dễ phân biệt với 📅 hôm nay.",
		},
	},
	{Ver: "2.59.6",
		Fixed: []string{
			"Tổng kết: lịch trực dùng biểu tượng lịch — «📅 Trực hôm nay» và «🗓 Trực ngày mai».",
		},
	},
	{Ver: "2.59.5",
		Fixed: []string{
			"Tổng kết: lịch trực đổi biểu tượng — «👷 Trực hôm nay» và «🔜 Trực ngày mai» (thay cho 👥 ở cả hai dòng).",
		},
	},
	{Ver: "2.59.4",
		Fixed: []string{
			"📊 Tổng kết sắp lại bố cục: dòng đầu «🚚 5 xe · 📦 709 kiện», loại kiện gộp 1 dòng ngay dưới, phần chia ca có tiêu đề «🕐 Theo ca» riêng (không còn lẫn với loại kiện). «⏳ Chưa bàn giao» ghi tên tuyến thay vì mã dài bị rớt dòng.",
			"Đổi biểu tượng cho rõ trên Android: so sánh dùng 🔺 tăng / 🔻 giảm / ➖ ngang; Backlog dùng 📌.",
		},
	},
	{Ver: "2.59.3",
		Fixed: []string{
			"🕐 Tin đầu ca gọn lại: tiêu đề «BẮT ĐẦU CA 1 · 05–08h», bỏ dòng mã kho; mỗi xe 2 dòng ngắn — «• 06:25 QB_HU_01 · 164 kiện» rồi «mã chuyến · còn 33p / trạng thái». Kiểu này dùng chung cho /xe, tin xe mới sắp đến và danh sách xe trễ.",
			"⏰ Tin xe trễ gọn như tin xe đến: «⏰ XE TRỄ 45p · CHƯA VÀO KHO» / tuyến (mã chuyến) / giờ dự kiến / tài xế · số điện thoại / số kiện · bao · cồng kềnh / link vị trí xe.",
		},
	},
	{Ver: "2.59.2",
		Fixed: []string{
			"🟠 Tin xe đến kho rút gọn từ 10 dòng còn 6: tiêu đề có tổng kiện / tuyến (mã chuyến) / giờ đến · sớm hay trễ / tài xế · số điện thoại / bao · cồng kềnh / trạng thái bàn giao (xong thì thành ✅ như cũ). Bỏ biển số, tải trọng và chữ «hôm nay»; xe đến từ hôm trước vẫn ghi ngày.",
		},
	},
	{Ver: "2.59.1",
		Fixed: []string{
			"⏳ Tin xe kẹt bàn giao rút gọn còn 5 dòng: «⏳ KẸT BÀN GIAO · 1h35p» / tuyến (mã chuyến) / giờ vào kho · trạng thái / tài xế · số điện thoại / số kiện · bao · cồng kềnh. Bỏ biển số, tải trọng và tiêu đề dài bị rớt dòng.",
		},
	},
	{Ver: "2.59.0",
		New: []string{
			"😁 Bot thỉnh thoảng thả cảm xúc vào tin của anh em trong nhóm cho vui: 🤣 khi cười, 👏 khi xong việc, 🙏 khi cảm ơn, 🫡 khi than mệt, 🎉 khi có chuyện vui. Không nhắn chữ, không dùng AI (chỉ dò kiểu câu), câu hỏi hay câu phủ định («xong chưa?», «chưa xong») thì bỏ qua. Không phải lần nào cũng thả; mỗi người cách nhau ít nhất 30 phút, cả nhóm tối đa 8 lần/ngày; tự im khi nhóm đang 🤫 hỏi mới trả lời.",
			"Lệnh /camxuc xem trạng thái; chủ app tắt / bật bằng /camxuc tat · /camxuc bat.",
		},
		Team: []string{
			"😁 Từ nay bot thỉnh thoảng thả cảm xúc vào tin của anh em (cười, xong việc, cảm ơn…) cho vui — chỉ thả biểu tượng, không chen vào nói chuyện.",
		},
	},
	{Ver: "2.58.11",
		Fixed: []string{
			"🏆 Dòng «Nhiều nhất» ghi «QB_HU_DN_01 (204)» để không rớt chữ «kiện» xuống hàng.",
			"💬 Lời bình cuối ngày: bắt AI nói thật theo số liệu, ngắn hơn (tối đa 30 chữ), không tả cảnh, không ẩn dụ, không chữ trong ngoặc kép; các câu kiểu «không gian chật hơn», «hít thở trước khi tắt đèn» bị loại và bắt viết lại. AI được biết thêm tỉ lệ hàng cồng kềnh.",
		},
	},
	{Ver: "2.58.10",
		Fixed: []string{
			"Tổng kết: dòng Backlog chỉ còn «lấy, giao, trả» trên một dòng, bỏ mục ưu tiên. Lệnh /backlog vẫn hiện đủ chi tiết.",
		},
	},
	{Ver: "2.58.9",
		Fixed: []string{
			"📊 Tổng kết: các dòng dài được viết lại cho vừa màn hình điện thoại, không tự xuống hàng giữa chừng — dòng so sánh thành «📈 Kiện tăng 11% so với hôm qua (735)», vế «so với 7 ngày qua» chỉ hiện (ở dòng thụt bên dưới) khi hôm đó lệch rõ so với mức thường; Backlog tách 2 dòng ngắn (lấy · giao / ưu tiên · trả); khung giờ ca ghi gọn «Ca 1 (05–08h)».",
		},
	},
	{Ver: "2.58.8",
		Fixed: []string{
			"Tổng kết cuối ngày: dòng tồn đọng ghi là «🗂 Backlog: lấy · giao · ưu tiên · trả» cho khớp với lệnh /backlog.",
		},
	},
	{Ver: "2.58.7",
		Fixed: []string{
			"📊 Tổng kết đổi biểu tượng cho dễ nhìn: dòng so sánh dùng 📈 khi tăng, 📉 khi giảm, ➖ khi gần bằng; tồn đọng dùng 🗂 (không trùng 📦 của tổng kiện); lịch trực dùng 👥.",
			"🏆 Dòng «Nhiều nhất» chỉ ghi tên tuyến và số kiện cho vừa một dòng trên điện thoại (không có tên tuyến mới ghi mã chuyến đầy đủ).",
		},
	},
	{Ver: "2.58.6",
		Fixed: []string{
			"📊 Tổng kết: hai dòng so sánh gộp thành một — «↕️ Kiện: tăng 11% so với hôm qua (735 → 823) · cao hơn 8% so với 7 ngày qua». Thiếu số liệu vế nào thì bỏ vế đó.",
			"💬 Lời bình của AI chuyển lên trước dòng «😴 Bot nghỉ…», và dòng đó nằm ngay dưới lời bình, không còn dòng trống ở giữa.",
		},
	},
	{Ver: "2.58.5",
		New: []string{
			"📊 Tổng kết cuối ngày thêm dòng so với hôm qua: «↕️ So với hôm qua: kiện tăng 12% (735 → 823) · xe 6 → 5». Hôm qua bot không có số liệu (không chạy hoặc không có xe) thì bỏ dòng này. Dòng so với trung bình các ngày gần đây vẫn giữ.",
		},
	},
	{Ver: "2.58.4",
		Fixed: []string{
			"📊 Tổng kết cuối ngày gửi CÓ CHUÔNG, và bỏ dòng trống ngay dưới tiêu đề.",
			"💬 Lời bình cuối ngày của AI viết lại cách ra đề: chọn một chi tiết riêng của hôm đó (ca nào dồn xe, tuyến nào nặng, đông hay vắng hơn mọi ngày) để nói như người chứng kiến; câu sáo rỗng kiểu «cảm ơn anh em đã vất vả», «chúc ngủ ngon» bị loại và bắt viết lại. AI được biết thêm số xe theo ca và tuyến nặng nhất.",
		},
	},
	{Ver: "2.58.3",
		Fixed: []string{
			"/backlog: các dòng số giờ tồn xếp tăng dần (0–6, 6–12, 12–24…) thay vì lộn xộn theo thứ tự GHN trả về; «in_day» ghi thành «trong ngày»; cân nặng lớn có dấu ngăn nghìn (3.614,7 kg).",
		},
	},
	{Ver: "2.58.2",
		Fixed: []string{
			"Lệnh xem tồn đọng đổi tên thành /backlog (trong menu lệnh chỉ còn tên này; gõ /ton theo thói quen cũ vẫn được). Gọi «bot ơi backlog bao nhiêu» cũng hiểu.",
		},
		Team: []string{
			"📦 Lệnh xem tồn đọng giờ là /backlog.",
		},
	},
	{Ver: "2.58.1",
		Fixed: []string{
			"🔒 Lưu cài đặt theo từng mục: 31 chỗ trong lệnh bot và nút /caidat trước đây ghi nguyên cả tệp cấu hình, có thể đè mất thay đổi nơi khác vừa lưu (vd. SESSION mới do vòng quét lấy). Giờ chỉ mục thực sự đổi mới được ghi lên cấu hình mới nhất trên đĩa.",
			"🧹 /caidat → Tin vào nhóm: bỏ mục «🔄 Đổi số kiện», vì kể từ bản 2.57.0 chỉ còn tin tăng mạnh, và tên loại tin sticker cũ. Mục «🔥 Tăng mạnh số kiện» giữ nguyên trạng thái anh đã đặt.",
		},
	},
	{Ver: "2.58.0",
		New: []string{
			"🧠 Tự học nhịp xe của kho: bot ghi nhớ khung giờ xe thường ĐẾN và thường XONG / RỜI KHO (theo ô 30 phút, 28 ngày gần nhất; vốn ban đầu lấy từ sổ xe đã có). Vào giờ vắng theo thói quen, bot tự quét thưa gấp đôi (tối đa 30 phút một lần) để nhẹ tải GHN. Không giãn khi còn xe dự kiến trong 60 phút tới, xe đang trễ, hoặc xe trong kho chưa bàn giao xong. Chỉ làm thưa đi, không bao giờ quét dày hơn mức anh đặt.",
			"Lệnh /nhip: xem giờ xe hay đến, hay đi, giờ vắng và nhịp quét lúc này. Chủ app: /nhip tat · /nhip bat.",
		},
	},
	{Ver: "2.57.0",
		New: []string{
			"📅 Báo cáo trong ngày gọn lại: xe mới thêm và chuyến biến mất thuộc CA SAU không còn báo lẻ — tin đầu ca kế tiếp sẽ ghi «🆕 mới thêm» cạnh xe đó và dòng «❌ Không còn: tuyến (dự kiến giờ)». Xe của ca đang chạy, hoặc xe tới trước tin đầu ca kế, vẫn báo ngay như cũ.",
			"🔄 Đổi số kiện: chỉ báo khi TĂNG MẠNH (thêm từ 50 kiện hoặc 30 kiện cồng kềnh) tính từ con số đã báo gần nhất — tăng lắt nhắt nhiều lần được cộng dồn, đủ mức thì báo một tin «cũ → mới». Đổi nhỏ và giảm kiện không báo nữa.",
			"📊 Tổng kết cuối ngày thêm số xe và số kiện theo từng ca (theo giờ xe vào kho), và một dòng «📦 Tồn đọng: lấy · giao · ưu tiên · trả». Dòng tồn đọng là lần duy nhất bot tự hỏi GHN về tồn (1 lần/ngày, anh đã đồng ý); lấy không được thì bỏ dòng đó.",
		},
		Team: []string{
			"📅 Từ nay nhóm bớt tin lẻ: xe mới thêm / chuyến huỷ của ca sau được gom vào tin đầu ca; đổi số kiện chỉ báo khi tăng mạnh. Tổng kết cuối ngày có thêm số xe theo ca và tồn đọng.",
		},
	},
	{Ver: "2.56.2",
		Fixed: []string{
			"🧹 Gỡ hẳn tính năng tự gửi /checkin tới bot khác: bỏ lệnh /checkin, bỏ chương trình phụ. Lên bản này app tự xoá tệp phiên đăng nhập Telegram của anh (thư mục ckphien), ghn-checkin.exe và các khoá check-in trong config. Anh nên vào Telegram → Cài đặt → Thiết bị để kết thúc phiên đăng nhập cũ.",
			"🧹 Gỡ lệnh chẩn đoán /dohinh (đã xong việc tìm API tồn đọng) và dừng hẳn việc tra cứu đơn. /ton giữ nguyên.",
			"🧹 Dọn mã thừa: toàn bộ phần sticker xe tải (kèm tệp hình nhúng trong app), lệnh /stickergoc và 7 hàm không còn ai gọi. App nhẹ hơn, hành vi báo xe không đổi.",
		},
	},
	{Ver: "2.56.1",
		Fixed: []string{
			"🪶 Giảm tải cho máy chủ GHN: nhịp quét nhanh (khi có xe sắp tới trong 30 phút) mặc định 5 phút thay cho 2 phút; xe quá giờ dự kiến chỉ được quét nhanh thêm 30 phút thay cho 1 giờ. Thêm lệnh /quetnhanh N cho chủ app (2–30 phút, 0 = tắt). Nhịp thường vẫn đổi bằng /quet N.",
		},
	},
	{Ver: "2.56.0",
		New: []string{
			"📦 Lệnh /ton (hoặc gọi «bot ơi tồn bao nhiêu», «còn tồn không»): báo tồn đọng lấy · giao · giao ưu tiên · trả của kho — số đơn, cân nặng, chia theo số giờ đã tồn; nhóm tồn từ 24 giờ trở lên có dấu ⚠️. Chỉ hỏi GHN khi có người hỏi, tối đa 1 lần mỗi 2 phút (hỏi dồn thì dùng lại số vừa lấy, có ghi giờ). Không tự báo, không quét định kỳ.",
		},
		Team: []string{
			"📦 Gõ /ton hoặc «bot ơi tồn bao nhiêu» để xem tồn đọng lấy · giao · trả của kho.",
		},
	},
	{Ver: "2.55.10",
		Fixed: []string{
			"/dohinh: hiện đủ từng dòng của danh sách ngắn (tối đa 6 dòng) và đi sâu hơn vào cấu trúc; lời báo lỗi của GHN hiện dài hơn, không bị cắt mất tên trường; gõ nhầm «[{22127000}]» thay vì «[{kho}]» vẫn hiểu đúng.",
		},
	},
	{Ver: "2.55.9",
		New: []string{
			"🔎 Lệnh /dohinh (chỉ chủ app, chat riêng): gõ kèm địa chỉ API của GHN, app gọi ĐÚNG 1 lần bằng SESSION đã có rồi báo cấu trúc kết quả (tên trường, kiểu, số dòng), đã che token, SĐT, tên. Chỉ nhận máy chủ GHN đã biết, tối đa 1 lần mỗi 2 phút, không tự gọi, không lưu. Dùng để chốt API tồn đọng trước khi làm /ton.",
		},
	},
	{Ver: "2.55.8",
		Fixed: []string{
			"Bỏ hẳn sticker xe tải động gửi kèm tin xe đến kho (cả nhóm lẫn chat riêng), bỏ luôn mục cài đặt của nó.",
			"Câu trả lời khi hỏi về xe, lời hỏi lại của /xe và tổng kết ghi mã chuyến ĐẦY ĐỦ: «MT_HU_01 (E261209NAANUV66)» thay cho «(…UV66)». Riêng nút bấm chọn xe vẫn ghi ngắn vì Telegram giới hạn độ dài nút.",
		},
	},
	{Ver: "2.55.7",
		Fixed: []string{
			"Tin đổi số kiện ghi mã chuyến ĐẦY ĐỦ, không viết tắt kiểu «(…0I6J)»: dòng «🚚 Chuyến: E261211…0I6J» và dòng «🛣 Tuyến: QB_HU_01 (Giao)» như tin xe đến kho. Tin nhiều xe đổi cùng lúc cũng ghi mã đầy đủ.",
		},
	},
	{Ver: "2.55.6",
		Fixed: []string{
			"🔄 Làm lại tin đổi số kiện cho dễ nhìn, cùng kiểu với tin xe đến kho — mỗi ý một dòng ngắn, không còn bị xuống dòng giữa chừng: tiêu đề «TĂNG 34 KIỆN» / «🔥 TĂNG MẠNH 180 KIỆN» / «GIẢM 4 KIỆN» · 🚚 xe · 🕐 giờ dự kiến · 📦 tổng cũ → mới · từng dòng bao cần rã, cồng kềnh.",
		},
	},
	{Ver: "2.55.5",
		Fixed: []string{
			"Lỗi tiềm ẩn mất cài đặt: bot đọc cấu hình trước khi chờ tin (tới 50 giây), nên một lệnh / nút bấm lưu cài đặt có thể ghi đè mất thứ vừa được lưu trong lúc chờ — SESSION GHN vừa gia hạn, key AI vừa nhập, lần đăng nhập check-in. Giờ bot đọc lại cấu hình ngay trước khi xử lý từng tin.",
			"Ghi SESSION GHN và các lần sửa cấu hình chạy nền không còn chen ngang nhau.",
		},
	},
	{Ver: "2.55.4",
		Fixed: []string{
			"🧹 Dọn mã tiếp, không đổi cách bot chạy: tách main.go (1.500 dòng) thành kiểu dữ liệu GHN, cấu hình, kiểu dữ liệu Telegram, cài đặt lần đầu, menu máy kho.",
		},
	},
	{Ver: "2.55.3",
		Fixed: []string{
			"🧹 Dọn mã, không đổi cách bot chạy: tách tệp ai.go (1.300 dòng) thành các phần riêng — Gemini, Claude, ngữ cảnh, nhận tin và trả lời, trả lời nhanh từ số liệu, tải tệp Telegram, trả lời về xe.",
		},
	},
	{Ver: "2.55.2",
		Fixed: []string{
			"🎁 /checkin thu (gửi thử bằng tay) không còn tính là lần gửi của ngày — tới giờ hẹn máy vẫn tự gửi.",
			"Bot kia trả lời «đã nhận rồi» thì báo rõ «bot báo đã nhận rồi, lần này không có thêm điểm» thay vì báo như nhận thành công.",
			"🔐 Quanh lúc đăng nhập check-in (đang đăng nhập và 10 phút sau), chủ app lỡ gõ thứ trông như mật khẩu / mã khi bot chưa hỏi → bot xoá tin đó ngay và không đưa cho AI trả lời.",
		},
	},
	{Ver: "2.55.1",
		Fixed: []string{
			"🎁 Check-in: vừa đăng nhập xong gõ /checkin thu lại báo «Chưa đăng nhập» — bot đọc cấu hình cũ. Đã sửa.",
			"Bỏ nút «Bấm để đăng nhập» (Telegram điện thoại không cho đăng nhập kiểu này); hướng dẫn rõ: quét QR từ màn hình khác, hoặc /checkin sdt +84….",
			"Gõ /checkin sdt (hoặc /checkin dangnhap) khi đang đăng nhập dở thì bot bỏ lần cũ và làm lại ngay, không còn báo «đang bận». Gõ /checkin +84… quên chữ sdt cũng hiểu.",
		},
	},
	{Ver: "2.55.0",
		New: []string{
			"🎁 Tự check-in nhận điểm thưởng: mỗi ngày lúc 12:05, máy kho dùng TÀI KHOẢN Telegram của chủ app gửi /checkin cho @zakadeep3_bot, rồi báo vào chat riêng bot đó trả lời gì. Gửi hỏng thì tự thử lại (tối đa 3 lần/ngày); máy bật trễ vẫn gửi bù trong ngày.",
			"🔧 Cài 1 lần (chat riêng với bot): gửi tệp ghn-checkin-1.0.0.ghnchk → /checkin api (mã API lấy ở my.telegram.org) → /checkin dangnhap (bấm nút / quét QR, khỏi gõ mã; có mật khẩu 2 lớp thì bot hỏi).",
			"⚙️ /checkin xem tình trạng · /checkin thu gửi ngay · /checkin gio 12:05 · /checkin bot @ten_bot · /checkin noidung … · /checkin tat | bat · /checkin thoat đăng xuất.",
		},
		Fixed: []string{
			"Mã API và phiên đăng nhập được mã hoá trên máy kho; tin chứa mã, mật khẩu bị xoá ngay khỏi chat. Gói chương trình check-in có chữ ký như gói cập nhật, không cài nhầm thành bản cập nhật app.",
		},
	},
	{Ver: "2.54.4",
		Fixed: []string{
			"🔄 Tin đổi số kiện đẹp hơn, 3 dòng rõ ràng: tiêu đề (TĂNG MẠNH +180 KIỆN / CẬP NHẬT SỐ KIỆN / GIẢM SỐ KIỆN) · 🚚 xe + giờ dự kiến · 📦 số kiện cũ → mới, bao, kềnh.",
		},
	},
	{Ver: "2.54.3",
		Fixed: []string{
			"Gửi gói cập nhật lúc mạng kho chậm bị báo «context deadline exceeded»: bot chỉ chờ tải 60 giây. Giờ chờ tới 4 phút, hỏng thì tự thử lại tới 3 lần (có báo «em thử lại lần 2/3…»), lỗi thì báo bằng câu dễ hiểu.",
		},
	},
	{Ver: "2.54.2",
		Fixed: []string{
			"«Cho anh số coi» bị hiểu thành hỏi xe: bot chỉ nhận câu xin số khi có đúng cụm «cho số», «số đẹp»… Giờ hiểu cả «cho anh số coi», «xin em con số», «số đi bot», «số nào đẹp», «phán số» — trừ khi nói rõ số điện thoại, số kiện, biển số, số bao…",
			"Câu xin số luôn được trả lời bằng con số may mắn, không bao giờ rẽ sang báo tình hình xe.",
		},
	},
	{Ver: "2.54.1",
		Fixed: []string{
			"Ghi lại «Bao cần rã» như cũ trong tin xe đến / xe trễ (mỗi loại 1 dòng: bao cần rã, cồng kềnh, chuyển tiếp).",
			"Dòng đổi số kiện gọn cũng ghi số bao và cồng kềnh: «🔄 QB_HU_DN_01 (…LK14): 4 → 176 kiện (+172) · bao 29 · kềnh 147 · dự kiến 06:25».",
		},
	},
	{Ver: "2.54.0",
		New: []string{
			"🧹 Tin gọn: đổi số kiện chỉ còn 1 dòng — «🔄 QB_HU_DN_01 (…LK14): 4 → 176 kiện (+172) · bao 29 · kềnh 147 · dự kiến 06:25 (còn 44p)». Tài xế, SĐT, biển số đã có trong tin xe đến nên không lặp lại.",
			"🕐 Tin đầu ca chỉ kể xe trong ca; xe ca sau gom 1 dòng: «⏭ +3 xe ca sau (13:15, 19:30, 19:50)».",
		},
		Fixed: []string{
			"Bỏ tin «✅ bàn giao xong» riêng khi tin xe đến đã được sửa thêm dòng bàn giao xong — chỉ còn gửi riêng khi không có tin nào để sửa.",
			"Chuyến GHN chưa đặt tên tuyến: không ghi «Tuyến: chưa có tên (Giao)» nữa, chỉ ghi «Loại chuyến: Giao».",
			"Dòng xe tăng cường ở đầu ca dễ hiểu hơn («ca 1 thêm 1 xe (2 xe, thường 1)») và không nhắc lại ca đã qua.",
		},
		Team: []string{
			"🧹 Tin xe gọn hơn: đổi số kiện 1 dòng, đầu ca chỉ kể xe trong ca, bàn giao xong ghi ngay vào tin xe đến.",
		}},
	{Ver: "2.53.3",
		Fixed: []string{
			"Trả lời vào tin của bot («Theo bot» dưới tin con số may mắn) mà bot lại kể danh sách xe: AI không biết tin được trả lời nói gì. Giờ bot đưa kèm nội dung tin được trả lời cho AI và dặn hiểu câu ngắn là đáp lại tin đó.",
			"AI chỉ kể tình hình xe khi câu hỏi đúng là về xe, kiện, ca, tài xế; câu đùa, câu đáp lại thì trả lời ngắn đúng chuyện.",
		},
	},
	{Ver: "2.53.2",
		Fixed: []string{
			"Bot hiểu tiếng Huế: «Bót ngày ni số chi b» trước đây bị hiểu thành hỏi tình hình xe — giờ hiểu là xin con số may mắn. Bot đổi các cụm miền Trung sang phổ thông trước khi hiểu câu: chi → gì, ni → này/nay, răng → sao, mô → đâu/nào, rứa → vậy, chừ → giờ, mần → làm, tề → kia.",
			"Chỉ đổi theo cụm có từ đi kèm («số chi», «ngày ni», «răng rồi», «tới mô») nên «chi tiền», «đau răng», «mô hình», tên riêng… vẫn giữ nguyên.",
		},
	},
	{Ver: "2.53.1",
		Fixed: []string{
			"📅 Lịch trực trong tổng kết: tên nhóm để riêng 1 dòng («📅 Trực hôm nay: nhóm 2» rồi dòng dưới là tên) — nhóm 3–4 người vẫn gọn, không bị cắt ngang trên điện thoại.",
			"🔕 Bỏ tin nhắc trực riêng lúc 17:00: lịch trực chỉ báo trong tổng kết cuối ngày. Muốn nhắc riêng thêm thì tự bật: /truc nhac 17:00.",
			"📅 Tổng kết tuần (Chủ nhật) gọn lại như tổng kết ngày: bỏ «N ngày có xe» và thời gian bàn giao trung bình; «Xe trễ» chỉ hiện khi có. Thêm lịch trực 7 ngày tới, mỗi ngày 1 dòng ngắn.",
		},
	},
	{Ver: "2.53.0",
		New: []string{
			"📊 Viết lại tổng kết cuối ngày cho gọn: xe vào kho, tổng kiện (cồng kềnh / bao, kiện thường), xe nhiều kiện nhất (gọi theo tuyến), so với các ngày qua, và 📅 lịch trực hôm nay + ngày mai.",
			"📅 Tổng kết có mục Lịch trực (khi đã khai bằng /truc): «Hôm nay: nhóm 2: …» và «Ngày mai (thứ ba): nhóm 3: …».",
		},
		Fixed: []string{
			"Bỏ khỏi tổng kết: dòng giờ quét + mã kho, «Bàn giao xong N/N xe», thời gian bàn giao trung bình / nhanh nhất / lâu nhất. Lời bình của AI cũng không nhắc chuyện bàn giao nhanh chậm nữa.",
			"Chỉ còn nhắc khi có việc: «⏳ Chưa bàn giao xong: …» nếu cuối ngày còn xe chưa xong; «⏰ Xe trễ: N» nếu có xe đến trễ (bằng 0 thì không in).",
		},
		Team: []string{
			"📊 Tổng kết cuối ngày gọn hơn và có thêm lịch trực hôm nay, ngày mai.",
		}},
	{Ver: "2.52.0",
		New: []string{
			"📅 Lịch trực xoay vòng: khai các nhóm 1 lần, bot tự tính mỗi ngày nhóm nào trực (hết vòng quay lại nhóm 1). Khai: /truc nhom 1 = An, Bình, Cường (lần lượt từng nhóm) rồi /truc homnay 2 (hôm nay nhóm 2 trực).",
			"🔔 Nhắc trực cuối ngày: mỗi ngày lúc 17:00 bot nhắc vào nhóm «tối nay nhóm nào trực, gồm ai» kèm nhóm của ngày mai. Đổi giờ: /truc nhac 16:30 · tắt: /truc nhac tat. Tin nhắc vẫn vào nhóm kể cả khi đang 🤫 hỏi mới trả lời (tắt riêng được ở /caidat → Tin vào nhóm).",
			"💬 Hỏi tự nhiên: «tối nay ai trực», «mai nhóm nào trực», «thứ 7 ai trực», «ngày 10/12 ai trực», «bao giờ tới lượt anh Khoa», «nhóm 3 trực hôm nào». Bot tính từ lịch, không để AI đếm ngày.",
			"🔁 Đổi lẻ 1 ngày không làm lệch vòng: /truc doi 10/12 = 3 · bỏ đổi: /truc doi 10/12 = bo.",
			"📋 /truc: xem hôm nay + 7 ngày tới · /truc mai, /truc thứ 7, /truc Khoa, /truc nhóm 3. Ai cũng xem được; chỉ chủ app sửa.",
		},
		Fixed: []string{
			"Lịch trực có trong bản sao lưu /saoluu.",
		},
		Team: []string{
			"📅 Hỏi bot lịch trực: «tối nay ai trực», «bao giờ tới lượt anh …», hoặc gõ /truc để xem cả tuần.",
		}},
	{Ver: "2.51.5",
		Fixed: []string{
			"Hỏi «Ca2 báo cáo» bị chuyển cho AI nên trả lời lẫn xe ca khác và tự thêm «bình thường có 2 xe». Giờ các câu «ca 2 báo cáo», «báo cáo ca 2», «ca2», «ca 2 sao», «tình hình ca 2» đều được trả lời thẳng từ số liệu.",
			"Ca được hỏi chưa có xe: bot nói rõ «ca 2 (11:00–18:00) chưa có xe nào» và cho biết xe sắp đến gần nhất, thuộc ca nào — không kể lẫn xe của ca khác.",
			"Hỏi tổng quan không nhắc ca («báo cáo xe», «tình hình xe thế nào», «xe MT sao rồi») cũng trả lời thẳng từ số liệu.",
		},
	},
	{Ver: "2.51.4",
		Fixed: []string{
			"👋 Lời chào đăng 1 lần vào nhóm sau khi lên bản: dùng lại bản «nghỉ dưỡng xong, lên đời rồi» theo ý chủ app.",
		},
		Hello: "👋 Em bot nghỉ dưỡng xong, lên đời rồi ạ! Giờ anh em hỏi sao em hiểu vậy: «ca 2 thế nào», «xe MT ai lái», «hôm qua bao nhiêu kiện»… cứ nhắn tự nhiên, hoặc bấm /xe để em hỏi lại anh cần gì. Em trả lời trật thì mắng «sai, phải là…», em xin tiếp thu 😅",
	},
	{Ver: "2.51.3",
		Fixed: []string{
			"Nhận gói cập nhật không bao giờ im nữa: tin hỏi duyệt gửi lỗi thì bot thử lần lượt bản chữ trơn rút gọn → bản vài dòng có nút → bản không nút kèm hướng dẫn gõ /capnhat ngay. Gặp lỗi lạ giữa chừng cũng báo lý do.",
			"Tin «đang kiểm tra chữ ký và chạy thử» ghi rõ chờ tối đa 2 phút.",
		},
		New: []string{
			"👋 Viết lại lời chào đăng 1 lần vào nhóm sau khi lên bản.",
		},
		Hello: "👋 Em bot quay lại rồi ạ, lần này đầu óc sáng hơn hẳn! Anh em khỏi cần gõ đúng lệnh — hỏi như hỏi đồng nghiệp là em hiểu: «ca 2 thế nào», «xe MT ai lái», «hôm qua bao nhiêu kiện». Chưa biết hỏi gì thì bấm /xe, em gợi ý cho. Em trả lời sai cứ nhắn «sai, phải là…» — em sửa liền, không cãi 😄",
	},
	{Ver: "2.51.2",
		Fixed: []string{
			"Gửi gói cập nhật mà bot đứng im ở «đang kiểm tra chữ ký và chạy thử…»: khi nhảy nhiều bản một lúc, tin hỏi duyệt dài quá 4096 ký tự nên Telegram từ chối. Giờ phần «có gì mới» trong tin hỏi duyệt được rút gọn (mục mới nhất trước, còn lại ghi «… và N mục khác»); cài xong gõ /moi để xem đủ.",
		},
	},
	{Ver: "2.51.1",
		New: []string{
			"👋 Sau khi lên bản này, bot tự đăng 1 lời chào gọn vào nhóm (1 lần duy nhất) báo anh em là bot đã trở lại và hiểu câu hỏi tự nhiên — thay cho danh sách gạch đầu dòng «BOT VỪA ĐƯỢC NÂNG CẤP».",
		},
		Hello: "👋 Em bot nghỉ dưỡng xong, lên đời rồi ạ! Giờ anh em hỏi sao em hiểu vậy: «ca 2 thế nào», «xe MT ai lái», «hôm qua bao nhiêu kiện»… cứ nhắn tự nhiên, hoặc bấm /xe để em hỏi lại anh cần gì. Em trả lời trật thì mắng «sai, phải là…», em xin tiếp thu 😅",
	},
	{Ver: "2.51.0",
		New: []string{
			"🚚 Nút chọn từng xe: dưới câu hỏi lại của /xe, /kien, /taixe có thêm mỗi xe đang có 1 nút (tối đa 6 xe). Bấm là ra thông tin xe đó theo đúng lệnh: /xe → giờ tới, số kiện, tài xế, biển số; /kien → số kiện; /taixe → tài xế + SĐT.",
			"📚 Sổ xe nhiều ngày (90 ngày): sang ngày mới, bot cất sổ xe hôm trước (mã, tuyến, tài xế, SĐT, biển số, giờ đến, số kiện). Hỏi được «hôm qua ai lái xe MT», «hôm kia xe QB mấy giờ tới», «3 ngày trước ca 2 có những xe nào», «ngày 5/12 biển số xe MT».",
			"📅 Hỏi ca của ngày cũ giờ kể luôn từng xe trong ca đó, không chỉ con số tổng.",
		},
		Fixed: []string{
			"Sổ xe nhiều ngày bắt đầu ghi từ bản này — các ngày trước đó chỉ có số tổng.",
			"Sổ này có SĐT tài xế nên chỉ nằm trên máy kho, không đưa vào bản sao lưu /saoluu; chat lạ hỏi vẫn không được đưa SĐT.",
		},
		Team: []string{
			"🚚 Gõ /xe, /kien, /taixe giờ có nút cho từng xe — bấm là ra thông tin xe đó.",
			"📚 Hỏi bot được cả xe hôm trước: «hôm qua ai lái xe MT», «hôm kia xe QB mấy giờ tới».",
		}},
	{Ver: "2.50.0",
		New: []string{
			"⌨️ Thêm 3 lệnh hỏi về xe, cũng hỏi lại cho rõ như /xe: /kien (số kiện), /taixe (tài xế + SĐT), /caxe (xe theo ca). Gõ trơn thì bot hỏi «xe nào, ca nào ạ?» kèm nút bấm; gõ kèm («/kien MT», «/taixe 19h30», «/caxe 2») thì trả lời luôn bằng lời thường.",
			"💬 Sau khi bot hỏi lại, nhắn «MT» là bot trả lời đúng chủ đề của lệnh vừa gõ: sau /kien là số kiện xe MT, sau /taixe là tài xế xe MT.",
			"🎓 Dạy bot bằng nút bấm: tin gợi ý cuối ngày và /canday có nút «🎓 Dạy «cụm»» cho từng cụm → bot hỏi «là xe tuyến nào?» kèm nút các tuyến chạy hôm nay → bấm là học xong, khỏi gõ /day. Có nút «Không phải tên xe — bỏ qua».",
		},
		Fixed: []string{
			"Lệnh /ca vẫn là lệnh cài giờ ca của chủ app; lệnh hỏi xe theo ca đặt tên /caxe để không lẫn.",
			"Nút dạy còn bấm được 2 ngày (hoặc tới khi app khởi động lại) — hết hạn thì gõ /canday để lấy nút mới.",
		},
		Team: []string{
			"⌨️ Lệnh mới: /kien (số kiện), /taixe (tài xế), /caxe (xe theo ca) — gõ trơn là bot hỏi lại anh cần xe nào.",
		}},
	{Ver: "2.49.0",
		New: []string{
			"❓ Gõ /xe là bot hiểu đang hỏi về xe và HỎI LẠI cho rõ thay vì đổ cả bảng: «Dạ, hiện có 1 xe trong kho và 2 xe sắp đến (gần nhất MT_HU_01, dự kiến 19:30 tới). Anh muốn hỏi xe nào, chuyện gì ạ — giờ tới, số kiện hay tài xế?» kèm nút bấm nhanh: Trong kho · Sắp đến · Xe tiếp theo · Ca 1/2/3 · Xem hết.",
			"💬 Sau khi bot hỏi lại, anh em chỉ cần nhắn tiếp «MT», «ca 2», «tài xế» (trong 3 phút, khỏi gọi «bot ơi») là bot trả lời. Nhắn chuyện khác thì bot không chen vào.",
			"🗣 /xe kèm câu hỏi («/xe MT ai lái», «/xe ca 2», «/xe 19h30») → trả lời bằng lời thường như khi hỏi «bot ơi…», có dùng 📖 từ điển kho. Không khớp xe nào thì bot kể các xe đang có rồi hỏi lại.",
		},
		Fixed: []string{
			"Bảng đầy đủ kiểu cũ vẫn còn: bấm nút 📋 Xem hết dưới câu hỏi lại.",
		},
		Team: []string{
			"❓ Gõ /xe là bot hỏi lại anh cần gì, có nút bấm nhanh; hoặc gõ luôn «/xe MT ai lái», «/xe ca 2».",
		}},
	{Ver: "2.48.0",
		New: []string{
			"✍️ Anh em góp ý, anh duyệt: ai đó trả lời vào tin của bot «sai, phải là …» → bot cảm ơn trong nhóm và chuyển góp ý về chat riêng của anh kèm 2 nút ✅ Ghi nhớ / ❌ Thôi. Anh bấm ✅ mới ghi vào 📒 sổ tay. Mỗi người góp ý cách nhau ít nhất 1 phút.",
			"📝 Bot tự gợi ý từ cần dạy: anh em hỏi «xe Đà Nẵng mấy giờ tới» mà bot không biết «Đà Nẵng» là xe nào → bot ghi lại, cuối ngày (sau tin tổng kết) gửi anh danh sách cụm mới kèm câu hỏi gốc và người hỏi. Dạy bằng /day là mục đó tự mất.",
			"📋 /canday: xem các cụm đang chờ dạy · /canday xoa: bỏ hết.",
		},
		Team: []string{
			"✍️ Bot trả lời sai? Trả lời vào tin đó «sai, phải là …» — bot chuyển cho chủ app duyệt rồi nhớ luôn.",
		}},
	{Ver: "2.47.0",
		New: []string{
			"📖 Từ điển kho — dạy bot cách anh em gọi xe / tuyến / ca: gõ /day Quảng Bình = QB, sau đó hỏi «xe Quảng Bình mấy kiện» bot hiểu là xe tuyến QB. Không phân biệt dấu, hoa thường. /tudien để xem, /boday số để xoá. Chỉ chủ app dạy được. Trợ lý AI cũng đọc từ điển này.",
			"✍️ Sửa bot bằng cách trả lời vào tin của bot: anh nhắn «sai, phải là …» → bot hỏi có ghi vào 📒 sổ tay không (2 nút ✅ Ghi nhớ / ❌ Thôi). Bấm ✅ là lần sau bot trả lời theo đó. Chỉ chủ app; lời đề nghị chờ 1 ngày.",
		},
		Fixed: []string{
			"Từ điển có trong bản sao lưu /saoluu.",
		},
	},
	{Ver: "2.46.0",
		New: []string{
			"📅 Hỏi về ngày đã qua: «hôm qua ca 2 bao nhiêu kiện», «hôm kia mấy xe», «3 ngày trước ca tối mấy kiện», «ngày 5/12 mấy kiện» — bot trả lời từ sổ đã ghi, không qua AI đoán. Ngày chưa có số liệu thì chuyển AI trả lời như trước.",
			"🧠 Bot nhớ 90 ngày (trước là 30): tổng mỗi ngày và số xe, số kiện, cồng kềnh của từng ca.",
			"📈 Nhận định ít · vừa · nhiều của một ca giờ tính theo mức thường ngày của chính ca đó (đủ 3 ngày số liệu), không còn dùng một mốc chung. Chưa đủ ngày thì vẫn dùng mốc trong cài đặt.",
			"💬 Thêm công tắc «AI nói lại câu trả lời về xe» trong /caidat → Nhóm. Tắt thì bot trả lời tức thì bằng câu tự ghép.",
		},
		Fixed: []string{
			"Mức thường ngày tính bằng trung vị của 30 ngày gần nhất — một ngày hàng về đột biến không làm lệch câu so sánh.",
			"📊 Tổng kết cuối ngày cũng chỉ so với 30 ngày gần nhất.",
		},
		Team: []string{
			"📅 Hỏi bot được cả chuyện hôm trước: «hôm qua ca 2 bao nhiêu kiện», «hôm kia mấy xe».",
		}},
	{Ver: "2.45.0",
		New: []string{
			"🧵 Hỏi tiếp theo mạch: vừa hỏi về 1–3 xe, trong 5 phút hỏi tiếp «ai lái vậy», «mấy kiện?» mà không nhắc lại xe nào → bot hiểu vẫn là (các) xe đó.",
			"📈 Hỏi theo ca («ca 2 thế nào», «xe ca 2 nhiều không») bot so luôn với mọi ngày: «nhiều hơn mọi ngày khoảng 30% (thường khoảng 86 kiện)». Cần đủ 3 ngày số liệu của ca đó mới so; ca chưa hết giờ thì ghi rõ «tính tới giờ».",
			"💬 Hỏi chung chung về một ca / nhóm xe thì bot kèm luôn nhận định ít · vừa · nhiều.",
		},
		Fixed: []string{
			"Số kiện từng ca mỗi ngày được ghi vào cahist.json (giữ 30 ngày, có trong bản sao lưu /saoluu).",
		},
		Team: []string{
			"🧵 Hỏi bot về một xe rồi hỏi tiếp «ai lái?», «mấy kiện?» — khỏi nhắc lại xe nào.",
			"📈 Hỏi «ca 2 thế nào bot» là biết luôn hôm nay nhiều hay ít hơn mọi ngày.",
		}},
	{Ver: "2.44.1",
		Fixed: []string{
			"Hỏi chung về một ca mà không có chữ «xe» («ca 2 thế nào bot», «ca tối sao rồi», «tình hình ca 2») giờ bot hiểu là hỏi tình hình xe của ca đó: trả số xe, giờ đến, số kiện.",
		},
		Team: []string{
			"💬 Hỏi «ca 2 thế nào bot» là bot báo luôn xe và số kiện của ca đó.",
		}},
	{Ver: "2.44.0",
		New: []string{
			"💬 Hỏi tình hình xe, bot trả lời bằng lời nói thường thay cho kiểu thẻ có biểu tượng. Ví dụ: «Dạ, xe MT_HU_01 (…KG3Y) dự kiến 19:30 tới, còn khoảng 1 tiếng 27 phút nữa. Tài xế là Tú Minh Khang, số 0334…».",
			"🤖 Đang bật AI thì bot nhờ AI nói lại cho đúng giọng đã cài và gọi đúng tên người hỏi. Mọi con số, giờ, tên tài xế, số điện thoại phải khớp số liệu — AI lệch một số là bot bỏ câu đó, dùng câu tự ghép.",
			"⚡ AI chậm quá 6 giây, lỗi, hay đang bị hỏi dồn dập → bot trả lời ngay bằng câu tự ghép, không để anh em chờ.",
		},
		Fixed: []string{
			"Xe đã vào kho: nói «cần nhận N kiện» thay cho «xe chở N kiện».",
			"Số liệu quét đã quá 15 phút thì cuối câu ghi rõ giờ quét.",
		},
		Team: []string{
			"💬 Hỏi bot chuyện xe (mấy giờ tới, bao nhiêu kiện, ai lái…) giờ bot trả lời như người nhắn, không còn kiểu bảng biểu.",
		}},
	{Ver: "2.43.0",
		New: []string{
			"🤫 \"Hỏi mới trả lời\" giờ IM LẶNG HOÀN TOÀN trong nhóm: không tin xe, không tổng kết, không tin nâng cấp. Muốn giữ loại nào thì bật riêng ở /caidat → 📣 Tin vào nhóm. Chat riêng chủ app vẫn nhận đầy đủ",
			"Hỏi theo ca: \"xe ca 2 kiện ít hay nhiều\", \"xe ca 3 bao kiện\", \"ca tối tài xế là ai\", \"ca này mấy xe\" → bot trả số xe, tổng kiện, cồng kềnh từng xe",
			"Hỏi \"ít hay nhiều\" → bot nhận định 🔥 nhiều / ⚡ vừa / 😎 ít theo mốc nhiều kiện trong cài đặt (mặc định 150)",
			"Sổ xe trong ngày: xe đã rời kho vẫn hỏi lại được (số kiện, tài xế) đến hết ngày",
		},
		Team: []string{
			"Hỏi bot theo ca: \"bot ơi xe ca 2 kiện ít hay nhiều\"",
		}},
	{Ver: "2.42.0",
		New: []string{
			"🤫 Chế độ \"Hỏi mới trả lời\" (/caidat → 📣 Tin vào nhóm, mặc định tắt): bot vẫn ghi nhận xe nhưng không tự đăng vào nhóm; nhóm chỉ còn ⏰ xe trễ, 🤯 tăng mạnh số kiện, 📊 tổng kết và 1 dòng không chuông khi xe đến kho. Chat riêng chủ app vẫn nhận đầy đủ. Loại nào giữ lại thì bật / tắt ngay trang đó",
			"🔎 Hỏi bot thông tin xe được trả lời ngay từ số liệu (không qua AI, không bịa): \"bot ơi tài xế xe QB là ai\", \"xe 19h30 mấy kiện\", \"xe MT tới chưa\", \"xe tiếp theo biển số gì\". Chỉ rõ xe bằng 4 ký tự cuối mã, tên tuyến hoặc giờ; không chỉ rõ thì bot liệt kê các xe",
			"/xe QB · /xe 19h30 · /xe N64W: thẻ đầy đủ của 1 xe",
			"SĐT tài xế chỉ trả lời trong nhóm kho và chat riêng chủ app",
			"Tin 🤯 tăng mạnh số kiện thành loại riêng (bật / tắt riêng trong 📣 Tin vào nhóm)",
		},
		Team: []string{
			"Hỏi bot về xe là có ngay: \"bot ơi tài xế xe QB là ai\", \"xe 19h30 mấy kiện\", hoặc /xe QB",
		}},
	{Ver: "2.41.1",
		Fixed: []string{
			"Gửi gói cập nhật mà bot im lặng: tin xin duyệt có chữ \"<tên của mình>\" chưa thoát ký tự nên Telegram từ chối cả tin. Đã thoát ký tự đặc biệt trong mọi tin \"có gì mới\", có test kiểm tra mọi phiên bản",
			"Tin xin duyệt gửi lỗi vì bất kỳ lý do gì → bot gửi bản rút gọn (vẫn có nút ⚡ Cài ngay), không bao giờ im lặng",
		},
		Team: []string{},
	},
	{Ver: "2.41.0",
		New: []string{
			"🧹 Tự dọn tin cũ trong nhóm sau 12 / 24 / 36 giờ (mặc định tắt): xoá tin xe sắp đến, đổi kiện, trễ, kẹt, huỷ, đầu ca, nâng cấp, sticker, câu trả lời AI; GIỮ tin xe đã đến kho và tổng kết. /caidat → 📣 Tin vào nhóm",
			"📅 Tổng kết tuần gửi kèm tổng kết ngày Chủ nhật: tổng xe, kiện, cồng kềnh, trung bình mỗi ngày, ngày đông / vắng nhất, bàn giao trung bình, tuyến hay trễ nhất",
			"📊 Dòng 🏆 xe nhiều kiện nhất ghi thêm tuyến",
		},
		Team: []string{
			"Có tổng kết tuần mỗi tối Chủ nhật 📅",
		}},
	{Ver: "2.40.0",
		New: []string{
			"📊 Tổng kết cuối ngày làm lại: tiêu đề có ngày + thứ; tổng kiện tách Cồng kềnh / Bao, kiện thường; 🏆 xe nhiều kiện nhất; bàn giao trung bình + nhanh nhất + lâu nhất; 📈 so với các ngày trước (đông hơn / vắng hơn bao nhiêu %)",
			"Bỏ dòng thừa (\"Còn ở Sắp đến: 0\", \"App vẫn chạy\"); chỉ ghi xe chưa đến / chưa bàn giao khi có",
			"Lời bình AI: câu nói chuyện tiếng Việt nhận xét ngày làm việc, không đọc lại bảng số hay viết tắt tiếng Anh (viết chưa đạt thì AI viết lại)",
			"Lịch sử tổng 30 ngày (ngay.json, có trong bản sao lưu) để so sánh",
		},
		Team: []string{
			"Tổng kết cuối ngày rõ hơn: có cồng kềnh, xe nhiều kiện nhất, so với mọi ngày",
		}},
	{Ver: "2.39.0",
		Fixed: []string{
			"Gọi sai tên (\"anh Duẩn_0900000004\", \"anh Ttb\"): nguyên nhân là Telegram hiện tên theo DANH BẠ của người xem, còn bot chỉ thấy tên thật người đó tự đặt. Bot giờ lọc số điện thoại / mã NV khỏi tên và không bao giờ đọc nguyên tên thô",
		},
		New: []string{
			"🏷 /ten <tên>: mỗi người tự đặt tên bot gọi mình (vd. /ten Cửu); chủ app trả lời tin của ai bằng /ten <tên> để đặt cho người đó; /ten xem tên đang dùng, /ten - để xoá. Có trong bản sao lưu",
		},
		Team: []string{
			"Muốn bot gọi đúng tên: gõ /ten <tên của mình>, vd. /ten Cửu",
		}},
	{Ver: "2.38.1",
		Fixed: []string{
			"🎲 Xin \"con số đẹp\", \"hôm nay số gì\" (trước giờ quay) → bot bốc ngẫu nhiên 3 con số kèm lý do vui, không trả lời \"không tìm thấy kết quả xổ số\" nữa",
			"Hỏi kết quả xổ số sau giờ quay (miền Trung 17:15, miền Bắc 18:15) → bot tra web kết quả mới nhất; hỏi sớm thì bot báo giờ quay",
		},
		Team: []string{
			"Xin bot con số đẹp là có số liền 🎲",
		}},
	{Ver: "2.38.0",
		New: []string{
			"😀 Bot thả cảm xúc vào tin theo tình hình xe (nhỏ, có hiệu ứng động, không tin mới, không chuông): xe đến nhiều kiện 🔥 · vừa ⚡ · ít 😎 · 0 kiện 🥱 · tăng mạnh 🤯 · trễ 😴 · kẹt bàn giao 🙈 · chuyến huỷ 👏",
			"Bật/tắt và chọn mốc \"nhiều kiện\" (100/150/200/300): /caidat → 📣 Tin vào nhóm",
			"Sticker xe tải mặc định TẮT (to, chiếm chỗ) — muốn dùng thì bật trong 📣 Tin vào nhóm",
		},
		Team: []string{
			"Bot thả cảm xúc theo tình hình xe: nhiều kiện 🔥, ít kiện 😎, huỷ chuyến 👏…",
		}},
	{Ver: "2.37.4",
		New: []string{
			"🚚 Sticker xe tải động có sẵn trong app (tự vẽ: xe tải cam chạy, bánh xoay, có vệt gió) — gửi kèm tin xe đến kho, không cần tìm sticker",
			"Gửi sticker khác vào chat riêng để đổi; /stickergoc để quay về sticker có sẵn",
		},
		Team: []string{},
	},
	{Ver: "2.37.3",
		Fixed: []string{
			"Bot bớt nhắc \"hỏi anh Nhật Lê\": chỉ nhắc khi hỏi về cách bot chạy / đổi cài đặt; câu khác không có thông tin thì nói ngắn gọn là chưa có, không đẩy đi hỏi người khác hay xem trang khác",
		},
		Team: []string{},
	},
	{Ver: "2.37.2",
		Fixed: []string{
			"Bot gọi đúng tên khi tên Telegram có chữ viết tắt ở cuối (\"Hoàng phú thịnh Ggh\" → gọi Thịnh, không gọi \"Ggh\" hay chữ lạ); dặn AI viết đúng nguyên tên, không viết tắt",
		},
		Team: []string{},
	},
	{Ver: "2.37.1",
		New: []string{
			"Tin xe đến kho ghi số kiện ngay trên dòng tiêu đề: 🟠 XE ĐÃ ĐẾN KHO · 155 KIỆN",
		},
		Team: []string{
			"Tin xe đến kho ghi số kiện ngay dòng đầu",
		}},
	{Ver: "2.37.0",
		New: []string{
			"🚚 Xe đến kho: bot gửi kèm 1 sticker xe tải động (không chuông) ngay sau tin XE ĐÃ ĐẾN KHO; nhiều xe đến cùng lúc chỉ 1 sticker",
			"Đổi sticker: gửi sticker bất kỳ vào chat riêng với bot. Tắt: /caidat → 📣 Tin vào nhóm → 🚚 Sticker xe tải động",
		},
		Team: []string{
			"Xe đến kho có thêm sticker xe tải động 🚚",
		}},
	{Ver: "2.36.0",
		New: []string{
			"✅ Xe bàn giao xong: bot SỬA tin \"XE ĐÃ ĐẾN KHO\" của chuyến đó trong nhóm (dòng 📋 Chưa bàn giao → ✅ Đã bàn giao xong 13:20 · 49p) — không tin mới, không chuông",
			"Chủ app nhận thêm 1 dòng không chuông \"✅ MÃ · TUYẾN bàn giao xong 13:20 · 49p\"; muốn đăng cả vào nhóm: /caidat → 📨 Loại tin → ✅ Bàn giao xong",
		},
		Team: []string{
			"Tin xe đến kho tự cập nhật ✅ khi bàn giao xong",
		}},
	{Ver: "2.35.4",
		New: []string{
			"Tra web nhanh hơn: bỏ bước chờ công cụ tìm kiếm viết tóm tắt, AI chỉ đọc kết quả tìm + câu hỏi (không kèm dữ liệu kho, lịch sử chat), ưu tiên Groq là AI nhanh nhất",
			"Nhớ kết quả tìm 15 phút: hỏi lại cùng chủ đề trả lời ngay, không tốn lượt Tavily",
			"Giá vàng ghi theo triệu đồng/lượng",
		},
		Team: []string{
			"Bot tra giá vàng, tỷ giá, tin tức nhanh hơn",
		}},
	{Ver: "2.35.3",
		Fixed: []string{
			"Bot gọi đúng tên người hỏi: tên Telegram kiểu \"3000004 - DUY - NVPTTT-306 Lê Mẫu\" → gọi \"Duy\", không gọi bằng mã số nhân viên hay nhầm sang người khác; tên 3 chữ gọi bằng tên riêng (Đỗ Tiến Thành → Thành)",
		},
		Team: []string{
			"Bot gọi đúng tên anh em, không gọi bằng mã số",
		}},
	{Ver: "2.35.2",
		New: []string{
			"/traweb <câu> (chủ app, chat riêng): bot gửi nguyên kết quả tìm kiếm để kiểm tra bot đọc được gì",
			"Tra web kiểu kỹ hơn (lấy đúng đoạn có con số, 2 lượt/lần tìm); các chủ đề tìm song song cho nhanh",
		},
		Fixed: []string{
			"Gõ thiếu / sai dấu (\"gia xẮng\") vẫn nhận ra chủ đề cần tra",
		},
		Team: []string{},
	},
	{Ver: "2.35.1",
		Fixed: []string{
			"Hỏi nhiều thứ một câu (giá vàng + giá xăng) → bot tra riêng từng chủ đề rồi trả lời đủ",
			"Sau nửa đêm chưa có số của ngày mới: bot đưa số mới nhất và ghi rõ là số của ngày nào, không còn trả lời \"không tìm thấy\"",
			"Tra web lấy thêm bản tóm tắt của công cụ tìm kiếm và ưu tiên bài trong tuần",
		},
		Team: []string{},
	},
	{Ver: "2.35.0",
		New: []string{
			"📊 Tổng kết cuối ngày có thêm lời bình 2–3 câu do AI viết theo giọng đã chọn (số liệu vẫn do app tính; AI chỉ nhận xét, không thêm số)",
			"AI lỗi hoặc quá 25 giây → gửi tổng kết như cũ. Tắt / bật: /caidat → 🤖 Trợ lý AI → 📊 Tổng kết có lời bình AI",
		},
		Team: []string{
			"Tổng kết cuối ngày có thêm lời bình của bot",
		}},
	{Ver: "2.34.1",
		New: []string{
			"Tra web trả lời đúng loại hay hỏi: giá vàng → vàng miếng SJC + nhẫn 9999 (mua vào / bán ra); tỷ giá → USD/VND Vietcombank; giá xăng → RON 95, E5 RON 92",
			"Câu trả lời tra web ghi tên trang nguồn và ngày của số liệu",
		},
		Team: []string{},
	},
	{Ver: "2.34.0",
		New: []string{
			"🔎 Bot tự tra web bằng Tavily (miễn phí 1.000 lượt/tháng): hỏi giá vàng, tỷ giá, bóng đá, tin tức → bot tìm trên mạng, đưa kết quả cho AI đọc rồi trả lời kèm nguồn và ngày",
			"Nhập key trong chat riêng: /caidat → 🤖 Trợ lý AI → 🔎 Key tra web (Tavily); key mã hoá trên máy kho, có trong bản sao lưu",
			"Hết lượt tháng hoặc Tavily lỗi → bot nói thật là chưa tra được (không bịa số) và báo lý do cho chủ app",
		},
		Team: []string{
			"Bot tra được giá vàng, tỷ giá, bóng đá, tin tức trên mạng (khi quản lý đã bật)",
		}},
	{Ver: "2.33.2",
		Fixed: []string{
			"Bot không còn BỊA giá vàng / tỷ giá / tỉ số: câu cần số liệu trên mạng mà không AI nào tra web được thì bot nói thật là chưa tra được, không đưa con số",
			"Gemini báo 429 khi bật tra Google (gói miễn phí) không còn làm Gemini bị coi là hỏng 2 phút; bot nghỉ thử tra web 6 tiếng với AI không tra được để đỡ tốn lượt",
			"Bỏ dấu ** thừa trong câu trả lời của bot",
		},
		Team: []string{
			"Bot không đưa số liệu giá cả khi chưa tra được trên mạng",
		}},
	{Ver: "2.33.1",
		New: []string{
			"Claude tra web được (công cụ web search của Anthropic) — có key Claude là câu giá vàng, tỷ giá, tin tức trả lời bằng số liệu thật",
			"Groq thử cả compound-mini lẫn compound; AI nào trả lời mà không tra web thì bot chuyển AI kế tiếp",
			"Không AI nào tra web được → bot gửi riêng cho chủ app lý do của từng AI (tối đa 10 phút/lần) để biết chỗ hỏng",
		},
		Team: []string{},
	},
	{Ver: "2.33.0",
		Fixed: []string{
			"Hỏi giá vàng / tỷ giá / bóng đá / tin tức: Gemini không tra được Google thì bot chuyển sang Groq Compound (tự tra web, miễn phí trong hạn mức) thay vì trả lời \"không truy cập được\"",
			"Câu hỏi về xe / kho có chữ \"hôm nay\" không còn bị coi là câu cần tra web",
		},
		New: []string{
			"Nhật ký ghi rõ AI nào đã tra web, AI nào trả lời không tra",
		},
		Team: []string{
			"Bot tự tra web khi hỏi giá vàng, tỷ giá, bóng đá, tin tức",
		}},
	{Ver: "2.32.3",
		New: []string{
			"Danh sách nhiều xe chỉ ghi tổng kiện mỗi xe; mục chỉ có 1 xe thì ghi thêm chi tiết (cồng kềnh / chuyển tiếp / dễ vỡ)",
		},
		Team: []string{
			"Nhiều xe: mỗi xe chỉ ghi tổng kiện; 1 xe: ghi chi tiết",
		}},
	{Ver: "2.32.2",
		New: []string{
			"Danh sách xe (đầu ca, xe mới, /xe, nhiều xe vào kho / đổi kiện) bỏ số bao rã, chỉ ghi tổng kiện + cồng kềnh / chuyển tiếp / dễ vỡ — dòng ngắn, không bị ngắt trong nhóm",
		},
		Team: []string{
			"Danh sách xe gọn hơn: chỉ tổng kiện và cồng kềnh",
		}},
	{Ver: "2.32.1",
		Fixed: []string{
			"SĐT tài xế luôn bấm gọi được (gắn liên kết gọi điện), không còn lúc xanh lúc trắng",
			"Tin xe đến kho không còn ghi \"Tuyến: (Giao)\" trống: GHN thiếu tên tuyến thì lấy tuyến đã thấy lúc xe sắp đến; không có thì ghi \"chưa có tên\"",
		},
		Team: []string{
			"Số điện thoại tài xế trong mọi tin đều bấm gọi được",
		}},
	{Ver: "2.32.0",
		New: []string{
			"💾 /saoluu (chat riêng): gõ PIN → bot gửi tệp .ghnbak gồm cài đặt, key AI, PIN, lịch sử xe tăng cường, sổ tay /nho; khoá bằng PIN (AES-256), không chứa phiên GHN",
			"♻️ Khôi phục: chuyển tiếp tệp .ghnbak cho bot, gõ PIN → mọi cài đặt trở lại (giữ token bot + phiên GHN của máy đang chạy)",
			"Tự sao lưu 1 lần khi chưa có bản sao lưu nào (PIN đã đặt trước bản này: bot nhắc gõ /saoluu)",
			"/xe, tin nhiều xe vào kho, tin nhiều xe đổi kiện chuyển sang kiểu gọn như tin đầu ca (• mã — tuyến, 2 dòng/xe, không dòng trống); xe đến sớm ghi \"sớm …p\"",
		},
		Team: []string{
			"Danh sách xe (/xe, nhiều xe vào kho, đổi kiện) gọn lại giống tin đầu ca",
		}},
	{Ver: "2.31.1",
		Fixed: []string{
			"Đầu ca không còn gửi 2 tin gần giống nhau (\"XE MỚI SẮP ĐẾN\" + \"BẮT ĐẦU CA\") — tin đầu ca đã liệt kê đủ xe nên bỏ tin xe mới cùng vòng quét",
		},
		Team: []string{
			"Đầu ca chỉ còn 1 tin, không bị lặp danh sách xe",
		}},
	{Ver: "2.31.0",
		New: []string{
			"Tin đầu ca và tin xe mới sắp đến quay về kiểu gọn như bản cũ: mỗi xe 2 dòng \"• MÃ — TUYẾN / Dự kiến 06:25 · 5 kiện: rã 5\", không dòng trống",
			"Tổng kiện cạnh \"Sắp đến kho\"; \"(còn …)\" chỉ ghi cho xe tới trong 3 tiếng; chi tiết rã / kềnh / ctiếp / vỡ ngay trên dòng dự kiến",
		},
		Team: []string{
			"Tin đầu ca và tin xe mới sắp đến gọn lại như trước, có thêm tổng kiện và chi tiết bao rã, cồng kềnh",
		}},
	{Ver: "2.30.9",
		New: []string{
			"Sau khi cài bản mới mà không có thay đổi gì: không gửi \"▶️ TIẾP TỤC THEO DÕI\" vào nhóm nữa (đã có tin 🆕 nâng cấp), chỉ báo chủ app 1 dòng",
			"Có xe đổi / vào kho trong lúc khởi động lại, hoặc bật lại sau khi tắt máy / tạm dừng: vẫn báo nhóm như cũ",
		},
		Team: []string{
			"Bớt tin thừa sau mỗi lần nâng cấp bot",
		}},
	{Ver: "2.30.8",
		Fixed: []string{
			"Bot không còn mở đầu câu bằng \"ạ,\" — tự sửa thành \"Dạ,\" và viết hoa chữ đầu",
		},
		New: []string{
			"/caidat → 🤖 AI → 🎭 Giọng điệu: chọn Nghiêm túc / Vui đùa / Dễ thương, mỗi kiểu 3 mức (mặc định Vui đùa · Vừa)",
			"🧪 Hỏi thử AI chào theo đúng giọng đang chọn",
		},
		Team: []string{
			"Bot trả lời lễ phép hơn (\"Dạ\" thay vì \"ạ\")",
		}},
	{Ver: "2.30.7",
		New: []string{
			"Thời tiết có thêm dự báo 7 ngày (hôm nay, ngày mai, ngày kia…): trời, nhiệt độ thấp–cao, khả năng mưa, lượng mưa, gió",
			"Bot được dặn tự đi tìm số liệu rồi trả lời luôn, không bảo anh em tự xem app; Gemini bắt buộc tra Google trước với câu cần tin mới",
			"Nhật ký ghi lại Gemini đã tra Google những gì (để kiểm tra)",
		},
		Team: []string{
			"Hỏi bot thời tiết ngày mai, mấy ngày tới cũng có số liệu",
		}},
	{Ver: "2.30.6",
		New: []string{
			"Bot AI trả lời cả câu hỏi ngoài chuyện kho (kiến thức, đời sống, đố vui, chơi trò chơi…), không còn từ chối kiểu \"bot chỉ biết báo xe\"",
			"Hỏi thời tiết (mưa, tạnh, nóng, lạnh…) → bot lấy số liệu thật ở Huế (Open-Meteo, miễn phí) hiện tại + 12 giờ tới",
			"Câu cần tin mới (giá vàng, tỷ giá, bóng đá, tin tức…) → hỏi Gemini trước và cho Gemini tra Google; không tra được thì nói rõ là không chắc",
		},
		Team: []string{
			"Bot trả lời được nhiều thứ hơn: hỏi gì cũng được, hỏi mưa nắng có số liệu thật",
		}},
	{Ver: "2.30.5",
		New: []string{
			"Tin 1 xe trình bày lại có nhãn từng dòng: Chuyến · Tuyến · Dự kiến đến (kèm còn bao lâu) · Tài xế · 📞 SĐT bấm gọi được · Xe",
			"Xe chưa đến kho ghi \"📦 Số kiện\"; chỉ xe đã vào kho mới ghi \"📦 CẦN NHẬN\"",
			"Tin cập nhật số kiện: \"📦 Thay đổi:\" chỉ liệt kê loại có đổi, rồi \"📦 Tổng số kiện: cũ → mới\"",
		},
		Team: []string{
			"Tin từng xe ghi rõ nhãn từng dòng (Chuyến, Tuyến, Tài xế, Xe), SĐT tài xế bấm gọi được",
			"Tin cập nhật số kiện chỉ ghi loại có thay đổi + tổng",
		}},
	{Ver: "2.30.4",
		New: []string{
			"Danh sách nhiều xe: dòng chi tiết kiện đổi icon 🧱 → 📦",
		},
		Team: []string{
			"Danh sách nhiều xe: dòng chi tiết kiện dùng icon 📦",
		}},
	{Ver: "2.30.3",
		New: []string{
			"Tin 1 xe giữ kiểu mỗi loại 1 dòng (CẦN NHẬN); danh sách nhiều xe quay về kiểu gọn: tổng kiện trên dòng giờ, dòng 🧱 ghi thêm số Bao rã, mọi số in đậm",
			"Danh sách đổi kiện nhiều xe: \"14 → 21 kiện (+7)\" trên dòng giờ, dòng 🧱 ghi số mới từng loại",
		},
		Team: []string{
			"Tin 1 xe: số kiện ghi rõ từng loại, mỗi loại 1 dòng",
			"Danh sách nhiều xe: gọn lại, có thêm số bao rã",
		}},
	{Ver: "2.30.2",
		New: []string{
			"Phần kiện trình bày rõ nhất: \"📦 CẦN NHẬN: 163 kiện\" rồi mỗi loại 1 dòng (• Bao cần rã · • Cồng kềnh · • Bao chuyển tiếp · • Dễ vỡ), số in đậm — ở mọi tin và mọi danh sách",
			"Tin đổi kiện ghi từng loại cũ → mới; loại không đổi vẫn ghi số hiện tại",
			"Bỏ chữ \"chuẩn bị người\" trong tin tăng mạnh số kiện",
		},
		Team: []string{
			"Số kiện ghi rõ từng loại, mỗi loại 1 dòng: Bao cần rã · Cồng kềnh · Bao chuyển tiếp",
		}},
	{Ver: "2.30.1",
		New: []string{
			"Số kiện và cồng kềnh tách 2 dòng: \"📦 163 kiện — Bao cần rã 31\" rồi \"🧱 Cồng kềnh 132\" (danh sách xe cũng vậy)",
			"Tin hỏi duyệt bản mới hiện sẵn \"tin sẽ gửi nhóm\" — bấm ✏️ Sửa tin gửi nhóm để tự viết lại, hoặc 🔕 Không báo nhóm; bản mới cài xong gửi đúng nội dung anh đã duyệt",
			"Nội dung \"có gì mới\" lấy từ chính exe bản mới (không phải đoán), áp dụng cả khi gửi gói .ghnupd",
		},
		Team: []string{
			"Số kiện và cồng kềnh tách 2 dòng cho dễ nhìn",
		}},
	{Ver: "2.30.0",
		New: []string{
			"Duyệt trước khi cài: bản mới tự tải về + chạy thử, rồi bot gửi anh nội dung \"có gì mới\" kèm nút ⚡ Cài ngay / 🌙 Cài ngoài giờ / ⏭ Bỏ qua bản này — chưa bấm thì KHÔNG cài",
			"Bật/tắt trong /caidat → ⬆️ Cập nhật → Duyệt trước (mặc định bật)",
		}},
	{Ver: "2.29.2",
		New: []string{
			"Rút gọn mọi tin báo: danh sách xe bỏ dòng trống, mỗi xe 2 dòng (giờ · còn/trễ · số kiện, rồi mã · tuyến); chi tiết kiện chỉ ghi khi có cồng kềnh / chuyển tiếp / dễ vỡ",
			"Tin 1 xe gọn còn ~6 dòng: chuyến + tuyến 1 dòng, tài xế · SĐT · biển số 1 dòng, kiện 1 dòng",
			"Tổng kiện ghi ngay trên tiêu đề (\"2 XE ĐÃ ĐẾN KHO · 208 kiện\")",
		},
		Team: []string{
			"Tin báo gọn hơn nữa: mỗi xe 2 dòng, không còn khoảng trắng thừa",
		}},
	{Ver: "2.29.1",
		New: []string{
			"Danh sách xe đã đến ghi trễ gọn (\"trễ 20p\") giống dòng \"còn 1h22p\"; /xe có dòng trống trước giờ số liệu",
		}},
	{Ver: "2.29.0",
		New: []string{
			"Tin nhiều xe (🔵 xe mới, 🟠 xe đã đến, 🔄 đổi kiện, tin đầu ca, /xe) trình bày lại: giờ đến đứng đầu kèm đồng hồ, mỗi xe 1 khối, cách nhau 1 dòng, không bị xuống dòng lửng",
			"Xe chưa xếp hàng ghi \"chưa có kiện\" thay vì \"0 kiện\"; dòng tổng chỉ hiện khi từ 2 xe có kiện",
			"🔄 Tăng mạnh: thêm ≥ 50 kiện hoặc ≥ 30 kiện cồng kềnh → cùng tin 🔄 nhưng CÓ CHUÔNG, tiêu đề \"TĂNG MẠNH SỐ KIỆN (+N) — chuẩn bị người\"; tăng ít vẫn im lặng",
		},
		Team: []string{
			"Tin báo nhiều xe gọn, dễ đọc hơn: giờ đến đứng đầu, mỗi xe một khối",
			"Số kiện tăng mạnh (≥ 50 kiện hoặc ≥ 30 cồng kềnh) → tin 🔄 có chuông để kịp chuẩn bị người",
		}},
	{Ver: "2.28.3",
		New: []string{
			"Tin video tròn (bấm nhầm sang nút camera) bot cũng nghe phần tiếng như tin thoại",
		}},
	{Ver: "2.28.2",
		New: []string{
			"Báo xe kẹt bàn giao: máy đang để 60 phút được chuyển sang 90 phút (đổi lại bất cứ lúc nào trong /caidat → ⏳ Bàn giao)",
		}},
	{Ver: "2.28.1",
		New: []string{
			"Menu lệnh (nút /) gọn lại: mọi người chỉ thấy /xe /hoi /gioithieu /moi /app /lenh; chat riêng chủ app thấy thêm /caidat /capnhat /tat /bat (lệnh gõ tay cũ vẫn dùng được)",
			"/gioithieu không nói chi tiết cách bot lấy dữ liệu; dòng AI ghi đúng các dịch vụ đang dùng (Gemini, Groq, Claude)",
			"Tên liên hệ bỏ đuôi đơn vị: \"Nhật Lê _ BC 352 Lê Mẫu\" → \"anh Nhật Lê\"",
		}},
	{Ver: "2.28.0",
		New: []string{
			"🎤 Bot nghe tin nhắn thoại (tối đa 1 phút): Groq Whisper chép lời (nhanh, miễn phí), không có thì Gemini nghe. Có key Groq → tin thoại bắt đầu \"bot ơi…\" trong nhóm là bot trả lời; không có → trả lời tin bot bằng thoại / nhắn riêng",
			"Bot trả lời tin thoại kèm dòng 🎤 «lời em nghe được» để anh em biết bot nghe đúng không",
			"Tin báo xe luôn được ưu tiên: câu trả lời AI nhường tin xe gửi trước, giãn ≥ 3 giây/nhóm để không chiếm hạn mức Telegram",
			"Báo riêng chủ app nếu bot không nhận lệnh quá 5 phút (tin báo xe vẫn chạy)",
		},
		Fixed: []string{
			"Lỗi lạ ở trợ lý AI / nút bấm / lệnh bot không còn làm tắt cả app — chỉ hỏng đúng câu đó, báo xe vẫn chạy; vòng nghe lệnh tự chạy lại sau 10 giây",
			"Tin gây lỗi không bị xử lý lại mãi khi app bật lại",
			"Sắp xếp lại mã nguồn theo chủ đề cho dễ bảo trì (không đổi cách dùng)",
		},
		Team: []string{
			"🎤 Đang bận tay? Gửi tin thoại cho bot (tối đa 1 phút) — xem /gioithieu",
		}},
	{Ver: "2.27.0",
		New: []string{
			"⚡ Thêm Groq làm AI dự phòng (miễn phí, rất nhanh): /caidat → 🤖 Trợ lý AI → 🔑 Key Groq — tự chọn model tốt nhất, model bị gỡ thì tự dò lại",
			"Thứ tự: câu dễ Gemini → Groq → Claude · câu khó Claude → Gemini → Groq · có ảnh Claude → Gemini",
			"AI quá tải / giới hạn: chuyển ngay sang AI kế tiếp (không chờ thử lại); AI vừa lỗi bị xếp xuống cuối trong 2 phút để câu sau không phải chờ",
			"Gemini chờ tối đa 25 giây, Groq 25 giây, Claude 45 giây; lệnh /groq … để ép dùng Groq",
			"Thống kê AI và cảnh báo hết lượt có thêm Groq (mặc định 1000 lượt/ngày)",
		},
		Team: []string{
			"Bot trả lời ổn định và nhanh hơn — AI chính quá tải thì tự chuyển AI dự phòng",
		}},
	{Ver: "2.26.0",
		New: []string{
			"➕ Xe tăng cường: bot tự học mỗi ca thường có mấy xe (14 ngày, cần 5 ngày đầu để học); ca nào có thêm xe thì tin 🔵 ghi \"XE TĂNG CƯỜNG\" + tin đầu ca ghi số xe tăng cường",
			"Ca để đếm xe theo giờ bắt đầu các ca trong /caidat → Tin đầu ca (ca 1 từ giờ bắt đầu ca 1 tới giờ bắt đầu ca 2…)",
			"📒 Sổ tay kho (ẩn, chỉ chủ app biết): /nho … để dạy bot, /quen số để xoá, /sotay để xem — trợ lý AI trả lời theo sổ tay",
			"💓 Báo khi máy kho tắt: /caidat → 💓 Báo máy kho tắt — dán link healthchecks.io, máy mất điện/treo/mất mạng quá 15 phút thì healthchecks nhắn Telegram cho anh",
		},
		Team: []string{
			"➕ Ca nào có xe tăng cường (nhiều hơn mọi ngày), tin xe sắp đến ghi rõ để chuẩn bị người",
		}},
	{Ver: "2.25.1",
		New: []string{
			"Gọi bot linh hoạt hơn: \"bot ơi\" ở bất kỳ đâu trong câu, \"bot\" ở cuối câu, \", bot,\" giữa câu, hoặc câu có cả \"mày\" và \"bot\"",
			"Nhắc \"bot\" trong câu kể (vd. \"hôm qua bot báo sai\") thì bot không chen vào",
		},
		Team: []string{
			"Gọi bot dễ hơn: \"bot ơi\" đặt đâu trong câu cũng được, hoặc để \"bot\" cuối câu (vd. \"mai mấy xe vậy bot?\")",
		}},
	{Ver: "2.25.0",
		New: []string{
			"📊 Thống kê trợ lý AI: /caidat → 🤖 Trợ lý AI → 📊 Thống kê 7 ngày (lượt hỏi, token, ai hỏi nhiều nhất)",
			"Báo cáo AI mỗi ngày gửi riêng chủ app lúc qua nửa đêm",
			"Cảnh báo riêng chủ app khi Gemini/Claude dùng tới 80% lượt ngày và khi hết lượt",
		}},
	{Ver: "2.24.5",
		New: []string{
			"Tin nâng cấp gửi nhóm bỏ dòng \"Cách dùng bot\"",
			"/gioithieu, /app, tin app bị tắt: ghi \"liên hệ anh Nhật Lê\" (chỉ tên, không gắn link Telegram, bỏ mã nhân viên)",
		}},
	{Ver: "2.24.4",
		Fixed: []string{
			"Trợ lý AI trả lời nhanh hơn: Gemini chỉ \"nghĩ ít\" cho câu chat thường; chờ quá 40 giây thì thử lại / đổi model",
			"Hỏi liên tiếp không bị bỏ qua câu nào nữa — bot trả lời lần lượt (trước đây câu hỏi trong vòng 8 giây bị lờ đi)",
			"Nhiều người hỏi cùng lúc: bot xếp hàng trả lời thay vì báo \"đang trả lời mấy anh khác\"",
			"Gọi \"bot ơi\" trơn → chào ngay lập tức; trong lúc AI nghĩ, Telegram hiện \"đang nhập…\"",
		},
		New: []string{
			"Mỗi người tối đa 6 câu/phút (hỏi dồn quá thì bot nhắc 1 lần)",
		},
		Team: []string{
			"Bot trả lời nhanh hơn, hỏi liên tiếp không còn bị bỏ qua câu nào",
		}},
	{Ver: "2.24.3",
		Fixed: []string{
			"AI quá tải (lỗi 503 \"high demand\"): bot tự thử lại, rồi chuyển sang model Gemini dự phòng thay vì báo lag não",
		}},
	{Ver: "2.24.2",
		Fixed: []string{
			"Gemini đời mới \"suy nghĩ\" trước khi trả lời làm hết lượt chữ → trả lời rỗng; nay để đủ chỗ",
			"Gõ đúng \"bot ơi\" (không kèm câu hỏi) → bot chào lại, không gọi AI",
			"AI lỗi: chủ app (chat riêng) thấy luôn lý do lỗi dưới câu trả lời để biết cách xử lý",
		}},
	{Ver: "2.24.1",
		New: []string{
			"Giờ trong tin ghi gọn: \"17:19 hôm nay\", \"06:25 ngày mai\" thay cho ngày/tháng/năm",
			"Tin 🔄 có \"còn X phút\"; tin nhiều xe 🔄 ghi chi tiết bao / cồng kềnh sau khi đổi",
			"Tin nhiều xe 🔵 / 🟠 có dòng tổng kiện kèm chi tiết; xe đến trễ ghi \"(trễ 15 phút)\"",
			"Tin đầu ca ghi \"còn X phút\" / \"⏰ trễ\" cho từng xe sắp đến (giống /xe)",
			"/gioithieu chỉ giới thiệu những loại tin nhóm đang nhận; /lenh gọn hơn",
		},
		Fixed: []string{
			"/lenh không còn hiện PIN mặc định (1234) cho cả nhóm thấy",
		},
		Team: []string{
			"Tin báo xe dễ đọc hơn: giờ ghi \"hôm nay / ngày mai\", danh sách có tổng kiện, xe đến trễ ghi rõ trễ bao lâu",
		}},
	{Ver: "2.24.0",
		New: []string{
			"Cập nhật qua Telegram: gửi tệp ghn-tele-x.y.z.ghnupd vào chat riêng với bot → bot kiểm chữ ký, chạy thử, hỏi Cài ngay / Cài ngoài giờ / Huỷ",
			"Gói không đúng chữ ký phát hành bị từ chối — lỡ mất tài khoản Telegram cũng không ai cài được exe lạ",
			"Bấm Cài ngay: app cài trong vài giây (không phải chờ hết vòng quét)",
		}},
	{Ver: "2.23.1",
		New: []string{
			"Tin lên bản mới: nhóm nhận tóm tắt ngắn dễ hiểu, chủ app nhận bản chi tiết đầy đủ; /moi trong nhóm cũng ra bản tóm tắt",
		}},
	{Ver: "2.23.0",
		New: []string{
			"🤖 Trợ lý AI trong nhóm: nhắc tên bot, trả lời tin của bot hoặc gõ \"bot ơi …\" — vui vẻ, hay đùa",
			"Câu dễ do Gemini trả lời, câu khó / tính toán / có ảnh do Claude trả lời (vd. cộng các số viết tay trên ảnh)",
			"AI biết tình hình kho, các tin bot đã báo và trò chuyện trong ngày (sang ngày mới tự xoá)",
			"Cài mọi thứ trên điện thoại qua /caidat: nhập API key (tin chứa key tự xoá, key mã hoá trên máy kho), đổi PIN, người quản lý, nơi nhận tin",
		},
		Fixed: []string{
			"Mất mạng lâu (hàng đợi tin đầy): tin được cất lại để gửi bù, không bị bỏ",
		},
		Team: []string{
			"🤖 Bot biết trò chuyện rồi! Gõ <i>bot ơi …</i>, nhắc tên bot hoặc trả lời tin của bot để hỏi tình hình xe, nhờ tính toán, gửi ảnh nhờ đọc số",
		},
	},
	{Ver: "2.22.0",
		Fixed: []string{
			"Đặt khung giờ kết thúc 22:00 bằng /gio không còn bị tự đổi về 21:00",
		},
		New: []string{
			"Lệnh /caidat: chủ app chỉnh mọi cài đặt bằng nút bấm",
			"Chọn từng loại tin có được đăng vào nhóm hay không (🔵 🔄 ⏰ 🟠 ⏳ ❔ 🕐 📊 …)",
			"Tin kỹ thuật (lên bản mới, lỗi ngắn, khởi động lại) gửi riêng chủ app, không làm nhiễu nhóm kho; mất kết nối ≥ 1 giờ thì nhóm vẫn được báo",
			"Lệnh /kythuat: chuyển tin kỹ thuật sang một nhóm quản trị riêng",
		},
		Team: []string{
			"Nhóm bớt tin kỹ thuật, chỉ còn tin về xe",
		},
	},
	{Ver: "2.21.0",
		New: []string{
			"Mỗi lần lên bản mới, bot báo tóm tắt đã sửa gì / có gì mới — tự cập nhật hay chép exe bằng tay đều báo",
			"Lệnh /moi: xem bản đang chạy có gì mới",
		}},
	{Ver: "2.20.2",
		Fixed: []string{
			"Xe cùng mã quay lại kho lượt về (tuyến Giao và lấy) nay báo đủ 🔵 🔄 🟠, kể cả khi vào thẳng tab Đã đến",
			"Mất mạng / Telegram lỗi: tin không bị mất nữa, có mạng lại sẽ gửi bù (ghi rõ giờ gốc)",
			"Không báo ⏳ kẹt bàn giao 2 lần cho cùng một xe khi GHN trả thiếu dữ liệu",
			"Không lấy nhầm lượt hôm qua ở tab Đã rời kho để báo sai giờ",
			"Mất điện lúc đang lưu không làm hỏng cài đặt; tự gia hạn SESSION không ghi đè lệnh /bangiao, /gio…",
		},
		Team: []string{
			"Xe cùng mã quay lại kho lượt về không còn bị sót tin",
			"Mất mạng thì có mạng lại bot gửi bù tin, không mất tin",
		},
	},
	{Ver: "2.20.1",
		Fixed: []string{
			"Chuyến cùng mã quay lại kho lượt mới không bị bỏ qua nữa",
		}},
	{Ver: "2.20.0",
		Fixed: []string{
			"Chuyến từng bị báo ❔ (tạm biến khỏi Sắp đến) nay vẫn báo 🔄 khi đổi số kiện và 🟠 khi vào kho",
		},
		New: []string{
			"Tin đầu ca, /xe và tin nhiều xe ghi chi tiết: bao cần rã, kiện cồng kềnh, bao chuyển tiếp, dễ vỡ",
			"Tự cập nhật bản mới (có chữ ký, cài ngoài giờ theo dõi, lỗi thì tự quay về bản cũ) — lệnh /capnhat",
		},
		Team: []string{
			"Tin đầu ca và /xe ghi rõ bao cần rã, kiện cồng kềnh, bao chuyển tiếp, dễ vỡ",
		},
	},
}

// verLess: a < b theo số phiên bản (bản lạ coi như nhỏ nhất).
func verLess(a, b string) bool {
	x, e1 := semver(a)
	y, e2 := semver(b)
	if e1 != nil || e2 != nil {
		return e1 != nil && e2 == nil
	}
	for i := 0; i < 3; i++ {
		if x[i] != y[i] {
			return x[i] < y[i]
		}
	}
	return false
}

// notesBetween: các bản trong (from, to]. from rỗng = không rõ bản cũ → lấy tối đa 10 bản gần nhất.
func notesBetween(from, to string) []relNote {
	var out []relNote
	for _, r := range changelog {
		if verLess(to, r.Ver) {
			continue
		}
		if from != "" && !verLess(from, r.Ver) {
			continue
		}
		out = append(out, r)
		if from == "" && len(out) >= 10 {
			break
		}
	}
	return out
}

// notesText: gộp ghi chú nhiều bản thành 2 nhóm, tối đa maxEach dòng mỗi nhóm.
func notesText(list []relNote, maxEach int) string {
	var fixed, added []string
	for _, r := range list {
		fixed = append(fixed, r.Fixed...)
		added = append(added, r.New...)
	}
	var b strings.Builder
	part := func(title string, items []string) {
		if len(items) == 0 {
			return
		}
		b.WriteString("\n" + title + "\n")
		for i, s := range items {
			if i >= maxEach {
				b.WriteString("• … và " + strconv.Itoa(len(items)-i) + " mục khác\n")
				break
			}
			b.WriteString("• " + esc(s) + "\n")
		}
	}
	part("🛠 <b>Đã sửa:</b>", fixed)
	part("✨ <b>Mới:</b>", added)
	return strings.TrimRight(b.String(), "\n")
}

// updateNotice: tin báo đã lên bản mới. fallback = ghi chú từ GitHub khi exe không có mục cho bản này.
func updateNotice(from, to, fallback string) string {
	txt := "🆕 <b>ĐÃ LÊN BẢN v" + esc(to) + "</b>"
	if from != "" {
		txt += " (từ v" + esc(from) + ")"
	}
	if n := notesText(notesBetween(from, to), 50); n != "" {
		return txt + "\n" + n
	}
	if f := strings.TrimSpace(fallback); f != "" {
		return txt + "\n" + esc(truncate(f, 600))
	}
	return txt
}

const (
	approveDetailMax = 2400 // phần "có gì mới" trong tin hỏi duyệt dài tối đa (ký tự) — cả tin phải dưới 4096
	briefItemMax     = 220  // mỗi mục trong bản rút gọn dài tối đa
)

// updateNoticeBrief: như updateNotice nhưng gọn trong maxRunes ký tự — mục mới trước, bản mới trước;
// hết chỗ thì ghi "… và N mục khác". Dùng cho tin hỏi duyệt khi nhảy nhiều bản một lúc.
func updateNoticeBrief(from, to string, maxRunes int) string {
	head := "🆕 <b>ĐÃ LÊN BẢN v" + esc(to) + "</b>"
	if from != "" {
		head += " (từ v" + esc(from) + ")"
	}
	var added, fixed []string
	for _, r := range notesBetween(from, to) {
		added = append(added, r.New...)
		fixed = append(fixed, r.Fixed...)
	}
	const tail = 80 // chừa chỗ cho dòng "… và N mục khác"
	used := len([]rune(head))
	var b strings.Builder
	b.WriteString(head)
	left := len(added) + len(fixed)
	full := false
	part := func(title string, items []string) {
		if len(items) == 0 || full {
			return
		}
		wrote := false
		for _, s := range items {
			line := "• " + esc(clip(s, briefItemMax)) + "\n"
			need := len([]rune(line))
			if !wrote {
				need += len([]rune(title)) + 2
			}
			if used+need+tail > maxRunes {
				full = true
				return
			}
			if !wrote {
				b.WriteString("\n\n" + title + "\n")
				wrote = true
			}
			b.WriteString(line)
			used += need
			left--
		}
	}
	part("✨ <b>Mới:</b>", added)
	part("🛠 <b>Đã sửa:</b>", fixed)
	out := strings.TrimRight(b.String(), "\n")
	if left > 0 {
		out += "\n• … và " + strconv.Itoa(left) + " mục khác — cài xong gõ /moi để xem đủ"
	}
	return out
}

// whatsNew: lệnh /moi — có gì ở bản đang chạy (và 2 bản trước).
func whatsNew() string {
	list := notesBetween("", version)
	if len(list) == 0 {
		return "ℹ️ Đang chạy v" + version + " — chưa có ghi chú cho bản này."
	}
	return "🆕 <b>CÓ GÌ MỚI — đang chạy v" + version + "</b>" + "\n" + notesText(list, 50)
}

// teamNotice: tin ngắn cho nhóm kho — chỉ những gì anh em thấy/dùng được. "" = bản này không có gì cho nhóm.
func teamNotice(from, to string) string {
	for _, r := range notesBetween(from, to) {
		if strings.TrimSpace(r.Hello) != "" { // có lời chào viết sẵn (bản mới nhất trong khoảng) → đăng nguyên văn, gọn 1 tin
			return safeHTML(strings.TrimSpace(r.Hello))
		}
	}
	return teamList(from, to)
}

// teamList: danh sách gạch đầu dòng những điểm mới cho nhóm (dùng cho /moi và các bản không có lời chào).
func teamList(from, to string) string {
	seen := map[string]bool{}
	var items []string
	for _, r := range notesBetween(from, to) {
		for _, t := range r.Team {
			if !seen[t] {
				seen[t] = true
				items = append(items, t)
			}
		}
	}
	if len(items) == 0 {
		return ""
	}
	if len(items) > 5 {
		items = items[:5]
	}
	var b strings.Builder
	b.WriteString("🆕 <b>BOT VỪA ĐƯỢC NÂNG CẤP</b> (v" + esc(to) + ")\n")
	for _, t := range items {
		b.WriteString("• " + safeHTML(t) + "\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

// whatsNewTeam: /moi gõ trong nhóm.
func whatsNewTeam() string {
	if t := teamText(version, teamList("", version)); t != "" {
		return strings.Replace(t, "BOT VỪA ĐƯỢC NÂNG CẤP", "CÓ GÌ MỚI", 1)
	}
	return "ℹ️ Bot đang chạy v" + version + " — bản này chỉ sửa lỗi nhỏ bên trong."
}

// ---- nhận biết vừa đổi bản (kể cả chép exe bằng tay)

func lastVerPath() string { return filepath.Join(exeDir, "version.txt") }

func markVersion() { _ = writeFileAtomic(lastVerPath(), []byte(version)) }

// versionNotices: (tin chi tiết cho chủ app, tin tóm tắt cho nhóm, có báo không).
func versionNotices() (string, string, bool) {
	b, err := os.ReadFile(lastVerPath())
	prev := strings.TrimSpace(string(b))
	markVersion()
	switch {
	case err == nil && prev == version:
		return "", "", false
	case err == nil && prev != "" && verLess(version, prev):
		return "↩️ <b>Đang chạy v" + version + "</b> (trước đó v" + esc(prev) + ")", "", true
	case err != nil && !fileExists(seenFile()):
		return "", "", false // cài mới tinh → tin mở đầu đã đủ
	}
	return updateNotice(prev, version, ""), teamText(version, teamNotice(prev, version)), true
}

// prevVer: bản liền trước v trong nhật ký ("" nếu không có) — để lấy riêng ghi chú của v.
func prevVer(v string) string {
	for i, r := range changelog {
		if r.Ver == v {
			if i+1 < len(changelog) {
				return changelog[i+1].Ver
			}
			return "0.0.0"
		}
	}
	return v // không có mục cho v → notesBetween(v, v) rỗng
}

// safeHTML: chữ thường → HTML an toàn cho Telegram; chỉ giữ thẻ <b> <i> viết sẵn.
// (Lỗi cũ: "/ten <tên của mình>" làm Telegram từ chối cả tin → bot im lặng khi nhận gói cập nhật.)
func safeHTML(s string) string {
	s = esc(s)
	for _, t := range []string{"b", "i"} {
		s = strings.ReplaceAll(s, "&lt;"+t+"&gt;", "<"+t+">")
		s = strings.ReplaceAll(s, "&lt;/"+t+"&gt;", "</"+t+">")
	}
	return s
}
