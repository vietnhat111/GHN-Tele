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
		b.WriteString("/in MÃĐƠN: ảnh tem nhiệt của đơn (cả nhóm dùng được; hoặc nói «MÃ in tem»)\n")
	} else {
		b.WriteString("/in MÃĐƠN: ảnh tem nhiệt của đơn (chỉ chủ app)\n")
	}
	b.WriteString("[BOT KHÔNG LÀM ĐƯỢC — hỏi tới thì nói thẳng là không tra được, không hứa hẹn]\n" +
		"Tra hành trình / trạng thái / người nhận của một mã đơn hàng. Tự theo dõi rồi báo lại sau cho một câu hỏi. " +
		"Biết chuyện ngoài các số liệu được đưa ở đây.\n")
	return b.String()
}

// aiGroundRules: thêm vào system prompt.
const aiGroundRules = "ĐÚNG SỰ THẬT: giờ ca, giờ xe, số xe, số kiện, backlog chỉ lấy từ các phần [THÔNG TIN CỐ ĐỊNH], [DỮ LIỆU KHO], " +
	"[CÔNG CỤ] bên dưới — tuyệt đối không tự nghĩ ra. Không có thì nói gọn «em không có số này» và gợi ý lệnh đúng " +
	"trong [BOT LÀM ĐƯỢC] nếu có. Mã đơn hàng (dạng GRL7EWCA): bạn KHÔNG tra được đơn — nói thẳng như vậy, " +
	"gợi ý «/in MÃ» nếu người hỏi cần xem tem. KHÔNG BAO GIỜ hứa «có cập nhật em sẽ báo», «em sẽ báo lại» — bot không tự theo dõi câu hỏi."

var (
	orderCodeRe = regexp.MustCompile(`\b[A-Za-z0-9]{6,16}\b`)
	timeTokRe   = regexp.MustCompile(`^\d+[HP]\d*$`)
)

// orderCodesIn: thuần — các chuỗi giống mã đơn GHN (có cả chữ lẫn số) trong câu.
func orderCodesIn(q string) []string {
	var out []string
	seen := map[string]bool{}
	for _, w := range orderCodeRe.FindAllString(q, -1) {
		c := strings.ToUpper(w)
		if !strings.ContainsAny(c, "0123456789") || !strings.ContainsAny(c, "ABCDEFGHIJKLMNOPQRSTUVWXYZ") || seen[c] {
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
		b.WriteString("Câu hỏi nhắc mã đơn " + strings.Join(codes, ", ") + ". Bot KHÔNG tra được hành trình đơn; " +
			"chỉ lấy được ảnh tem: gõ /in " + codes[0] + " (hoặc nói «" + codes[0] + " in tem»).\n")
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

var promiseRe = regexp.MustCompile(`(?i)(sẽ báo (ngay|lại|liền)|em sẽ báo|có cập nhật (mới )?(thì |là )?em|khi có (thông tin|cập nhật)|sẽ cập nhật (cho|ngay)|báo lại cho (anh|chị|bạn))`)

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
