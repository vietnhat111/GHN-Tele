package main

import (
	"fmt"
	"regexp"
	"strings"
	"time"
)

// Giữ AI nói đúng (2.69.0):
//   1. [THÔNG TIN CỐ ĐỊNH]: giờ ca, khung theo dõi, những việc bot làm / không làm được + lệnh tương ứng
//      → AI khỏi phải đoán giờ ca, biết gợi ý đúng lệnh.
//   2. «Công cụ» theo câu hỏi: hỏi giờ xe hay đến → kèm nhịp đã học; nhắc mã đơn → kèm ghi chú chỉ lấy được tem;
//      backlog đã lấy gần đây → kèm số (không gọi thêm GHN).
//   3. Kiểm tra câu trả lời: giờ HH:MM không có trong dữ liệu → hỏi lại AI 1 lần; bỏ câu hứa hão
//      («có cập nhật em sẽ báo ngay» — bot không tự theo dõi câu hỏi).

const blFreshForAI = 3 * time.Hour // backlog lấy trong khoảng này thì đưa cho AI (kèm giờ lấy)

// aiFactsBlock: sự thật cố định của kho + việc bot làm được.
func aiFactsBlock(cfg Config) string {
	var b strings.Builder
	b.WriteString("[THÔNG TIN CỐ ĐỊNH — chỉ dùng đúng các giờ này, không tự nghĩ ra giờ ca]\n")
	if cfg.shiftsOff() {
		b.WriteString("Ca làm: bot không chia ca (tin đầu ca đang tắt).\n")
	} else {
		for i, s := range parseShifts(cfg.shiftsRaw()) {
			b.WriteString(fmt.Sprintf("Ca %d: %02d:%02d–%02d:%02d\n", i+1, s.Start/60, s.Start%60, s.End/60, s.End%60))
		}
	}
	b.WriteString("Bot theo dõi xe từ " + cfg.watchFrom() + " đến " + cfg.watchTo() + ".\n")
	b.WriteString("[BOT LÀM ĐƯỢC — khi câu hỏi cần thì gợi ý đúng lệnh này, đừng đoán thay]\n")
	for _, c := range botCommands {
		switch c.cmd {
		case "hoi", "lenh", "ten", "nhatky", "moi":
			continue
		}
		b.WriteString("/" + c.cmd + ": " + c.desc + "\n")
	}
	if cfg.PrintGroup {
		b.WriteString("/in MÃĐƠN: in tem ra giấy ở trạm in (cả nhóm dùng được; gửi trơn mã đơn thì hiện nút Tra (xem đơn ở đâu, thu bao nhiêu), In và Tem, mỗi dòng 1 mã thì in theo danh sách; nhiều người gửi thì in lần lượt). Gõ /in để mở bảng nút\n")
	} else {
		b.WriteString("/in MÃĐƠN: xem và in tem của đơn (chỉ chủ app)\n")
	}
	b.WriteString("Hỏi «xe … tới đâu rồi» hoặc bấm nút 📍 dưới tin báo xe: xem xe đang ở đâu\n")
	b.WriteString("/don MÃĐƠN: tra trạng thái, kho lấy / đang ở / giao, khối lượng của đơn (hoặc nói «MÃ tới đâu rồi»)\n")
	b.WriteString("[BOT KHÔNG LÀM ĐƯỢC — hỏi tới thì nói thẳng là không tra được, không hứa hẹn]\n" +
		"Lịch sử hành trình từng giờ của đơn. Tên / SĐT / địa chỉ người nhận (không bao giờ cung cấp). " +
		"Tự theo dõi rồi báo lại sau cho một câu hỏi. Biết chuyện ngoài các số liệu được đưa ở đây.\n")
	return b.String()
}

// aiGroundRules: thêm vào system prompt.
const aiGroundRules = "ĐÚNG SỰ THẬT: giờ ca, giờ xe, số xe, số kiện, backlog chỉ lấy từ các phần [THÔNG TIN CỐ ĐỊNH], [DỮ LIỆU KHO], " +
	"[CÔNG CỤ] bên dưới — tuyệt đối không tự nghĩ ra. Không có thì nói gọn «em không có số này» và gợi ý lệnh đúng " +
	"trong [BOT LÀM ĐƯỢC] nếu có. Mã đơn hàng (dạng GRL7TST4): chỉ nói theo dòng «Đơn …» trong [CÔNG CỤ]; không có thì " +
	"gợi ý «/don MÃ» để tra, «/in MÃ» để xem tem. KHÔNG BAO GIỜ hứa «có cập nhật em sẽ báo», «em sẽ báo lại» — bot không tự theo dõi câu hỏi."

var (
	orderCodeRe = regexp.MustCompile(`\b[A-Za-z0-9]{6,24}(?:_[A-Za-z0-9]{1,4})?\b`)
	timeTokRe   = regexp.MustCompile(`^\d+[HP]\d*$`)
)

// orderCodesIn: thuần — các chuỗi giống mã đơn GHN trong câu.
func orderCodesIn(q string) []string {
	var out []string
	seen := map[string]bool{}
	for _, w := range orderCodeRe.FindAllString(q, -1) {
		c := orderCode(w, false)
		if c == "" || seen[c] {
			continue
		}
		if timeTokRe.MatchString(c) { // "19H30", "45P" là giờ / phút, không phải mã
			continue
		}
		seen[c] = true
		out = append(out, c)
	}
	return out
}

// nhipAsk: thuần — hỏi giờ xe hay đến / đi.
func nhipAsk(q string) bool {
	f := " " + foldVi(q) + " "
	for _, k := range []string{" hay den ", " thuong den ", " hay toi ", " thuong toi ", " hay di ", " hay chay ",
		" gio nao xe ", " khung gio xe ", " nhip ", " xe hay ", " may gio xe "} {
		if strings.Contains(f, k) {
			return true
		}
	}
	return false
}

// aiToolBlock: dữ liệu thêm theo câu hỏi (không gọi GHN).
func aiToolBlock(cfg Config, q string, now time.Time) string {
	var b strings.Builder
	if codes := orderCodesIn(q); len(codes) > 0 {
		var miss []string
		for _, c := range codes {
			if d, ok := donCachedOnly(c, now); ok {
				b.WriteString("Đơn (bot vừa tra): " + donPlain(d, cfg.LocationID) + "\n")
			} else {
				miss = append(miss, c)
			}
		}
		if len(miss) > 0 {
			b.WriteString("Mã " + strings.Join(miss, ", ") + ": bot chưa tra. Gợi ý gõ /don " + miss[0] +
				" để tra trạng thái, /in " + miss[0] + " để xem tem.\n")
		}
	}
	if nhipAsk(q) {
		seen := loadSeen()
		snap := getSnapshot()
		b.WriteString("Nhịp xe bot đã học:\n" + htmlToPlain(nhipReport(cfg, nhipSnapshot(), pendingHandover(seen), snap.Up, now)) + "\n")
	}
	tonMu.Lock()
	groups, at := tonCache, tonAt
	tonMu.Unlock()
	if !at.IsZero() && now.Sub(at) < blFreshForAI && len(groups) > 0 {
		b.WriteString("Backlog lấy lúc " + at.Format("15:04") + ": " + htmlToPlain(tonShort(groups)) +
			" (muốn số mới nhất thì gõ /backlog)\n")
	}
	if b.Len() == 0 {
		return ""
	}
	return "[CÔNG CỤ — số liệu bot vừa tra cho câu này]\n" + b.String()
}

var clockRe = regexp.MustCompile(`\b([01]?\d|2[0-3])[:hH]([0-5]\d)\b`)

// clocksIn: thuần — các giờ HH:MM trong chữ ("5:00", "05h00", "18h30" → "05:00", "18:30").
func clocksIn(s string) []string {
	var out []string
	for _, m := range clockRe.FindAllStringSubmatch(s, -1) {
		h := m[1]
		if len(h) == 1 {
			h = "0" + h
		}
		out = append(out, h+":"+m[2])
	}
	return out
}

// ungroundedClocks: thuần — giờ trong câu trả lời mà dữ liệu / câu hỏi không hề có.
func ungroundedClocks(ans, ground string) []string {
	have := map[string]bool{}
	for _, c := range clocksIn(ground) {
		have[c] = true
	}
	var bad []string
	for _, c := range clocksIn(ans) {
		if !have[c] {
			bad = append(bad, c)
		}
	}
	return bad
}

var promiseRe = regexp.MustCompile(`(?i)(sẽ báo (ngay|lại|liền)|em sẽ báo|có cập nhật (mới )?(thì |là )?em|khi có (thông tin|cập nhật)|sẽ cập nhật (cho|ngay)|báo lại cho (anh|chị|bạn)|em có thể (tra|tìm)[^.!?\n]*(mạng|web|trang|báo|cập nhật|thêm)|nếu [^.!?\n]{0,12}muốn (biết|xem|tìm hiểu) (thêm|chi tiết|tin))`)

// dropPromises: thuần — bỏ câu hứa hão. Bỏ hết thì giữ nguyên câu cũ.
func dropPromises(ans string) string {
	parts := regexp.MustCompile(`[^.!?\n]+[.!?]*\s*`).FindAllString(ans, -1)
	var keep []string
	dropped := false
	for _, p := range parts {
		if promiseRe.MatchString(p) {
			dropped = true
			continue
		}
		keep = append(keep, p)
	}
	out := strings.TrimSpace(strings.Join(keep, ""))
	if !dropped || out == "" {
		return ans
	}
	return out
}

// recheckClocks: câu trả lời có giờ không có trong dữ liệu → hỏi lại AI 1 lần, kèm lời nhắc. Lần sau tốt hơn mới dùng.
func recheckClocks(cfg Config, req aiRequest, q, force string, start time.Time, ans string) string {
	ground := req.System + "\n" + req.Prompt + "\n" + q
	bad := ungroundedClocks(ans, ground)
	if len(bad) == 0 {
		return ans
	}
	logf("[ai] Câu trả lời có giờ không có trong dữ liệu (%s) → hỏi lại", strings.Join(bad, ", "))
	fix := "\n[SỬA LẠI] Câu trả lời trước của bạn có giờ " + strings.Join(bad, ", ") +
		" — các giờ này KHÔNG có trong dữ liệu. Trả lời lại câu hỏi, chỉ dùng giờ có trong dữ liệu; không có thì nói là không có.\n"
	req.Prompt, req.Short, req.OnText = req.Prompt+fix, req.Short+fix, nil
	again, _, err := aiAnswer(cfg, req, q, force, start)
	if err != nil {
		return ans
	}
	if len(ungroundedClocks(again, ground)) < len(bad) {
		return again
	}
	return ans
}

// selfRe: câu hỏi về chính bot — phải có chữ chỉ bot (em, e, bot, mi, mày, app) đi với chuyện viết bằng gì, ai làm ra.
var selfRe = regexp.MustCompile(`(^| )(em|e|bot|mi|may|app)( |$).*(viet bang|code bang|lap trinh bang|lam bang|ngon ngu (lap trinh )?(gi|nao)|ai viet|ai tao|ai lam ra|ai lap trinh)|` +
	`(viet bang|code bang|lap trinh bang|ngon ngu (lap trinh )?(gi|nao)|ai viet|ai tao|ai lam ra|ai lap trinh).*( |^)(em|e|bot|mi|may|app)( |$)`)

// selfAsk: thuần — «E viết bằng ngôn ngữ gì bot», «ai làm ra em» (không phải «website viết bằng ngôn ngữ gì»).
func selfAsk(q string) bool {
	return selfRe.MatchString(strings.Join(strings.Fields(strings.Trim(foldVi(q), " ?.!")), " "))
}

// selfNote: thuần — điều bot biết về chính mình. Chi tiết kỹ thuật chỉ nói với chủ app trong chat riêng.
func selfNote(ownerPrivate bool) string {
	if !ownerPrivate {
		return "[VỀ CHÍNH BOT — người này đang hỏi về bot, không phải chuyện trên mạng, KHÔNG tra web]\nEm là bot báo xe của kho, do anh chủ app làm ra để báo xe, in tem, tra đơn và trò chuyện với anh em. Chi tiết kỹ thuật bên trong thì không nói.\n"
	}
	return "[VỀ CHÍNH BOT — anh chủ app đang hỏi về bot, không phải chuyện trên mạng, KHÔNG tra web]\nEm là app ghn-tele bản " + version +
		", viết bằng ngôn ngữ Go (chỉ dùng thư viện chuẩn), đóng thành 1 tệp EXE chạy trên máy Windows ở kho; trạm in cũng viết bằng Go. " +
		"Phần hiểu và trả lời câu hỏi em nhờ các AI Gemini, Groq, Claude; tra web bằng Tavily. Anh Nhật là chủ app, mã nguồn do anh cùng trợ lý AI viết.\n"
}
