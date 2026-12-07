package main

// 📅 Lịch trực xoay vòng (truc.json): N nhóm, mỗi ngày 1 nhóm, hết vòng quay lại nhóm 1.
//   /truc                      xem hôm nay + 7 ngày tới
//   /truc nhom 1 = A, B, C     khai / sửa thành viên nhóm 1 (để trống sau dấu = là xoá nhóm cuối)
//   /truc homnay 2             mốc: hôm nay nhóm 2 trực
//   /truc doi 10/12 = 3        đổi riêng ngày 10/12 sang nhóm 3 (không làm lệch vòng) · /truc doi 10/12 = bo
//   /truc nhac 17:00 | tat     giờ nhắc mỗi ngày
// Hỏi tự nhiên: "tối nay ai trực", "mai nhóm nào trực", "thứ 7 ai trực", "bao giờ tới lượt anh B".
// Lõi thuần: (*roster).groupOn, trucDay, trucAnswer, trucReminder, rosterEdit.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	trucMaxGroups  = 12
	trucMaxMembers = 12
	trucNameMax    = 30
	trucAhead      = 7  // /truc xem trước bấy nhiêu ngày
	trucSwapKeep   = 60 // ngày đổi lẻ cũ hơn mức này thì dọn
	dayFmt         = "2006-01-02"
)

type roster struct {
	Groups      [][]string     `json:"groups"`              // nhóm 1, 2, … → thành viên
	Anchor      string         `json:"anchor,omitempty"`    // ngày mốc (yyyy-mm-dd)
	AnchorGroup int            `json:"anchorGroup"`         // nhóm trực ngày mốc (1..N)
	Swaps       map[string]int `json:"swaps,omitempty"`     // ngày → nhóm (đổi lẻ)
	RemindAt    string         `json:"remindAt"`            // "17:00"; "" = không nhắc riêng (lịch trực đã có trong tổng kết cuối ngày)
	RemindSet   bool           `json:"remindSet,omitempty"` // chủ app tự bật nhắc riêng bằng /truc nhac (từ 2.53.1) — chưa thì coi như tắt
	LastRemind  string         `json:"lastRemind,omitempty"`
}

var rosterMu sync.Mutex

func rosterPath() string { return filepath.Join(exeDir, "truc.json") }

func loadRoster() roster {
	rosterMu.Lock()
	defer rosterMu.Unlock()
	var r roster
	if b, err := os.ReadFile(rosterPath()); err == nil {
		_ = json.Unmarshal(b, &r)
	}
	if !r.RemindSet { // bản 2.52–2.53.0 mặc định nhắc 17:00 → nay mặc định KHÔNG nhắc riêng, trừ khi chủ app tự bật
		r.RemindAt = ""
	}
	return r
}

func saveRoster(r roster) {
	rosterMu.Lock()
	defer rosterMu.Unlock()
	if b, err := json.Marshal(r); err == nil {
		_ = writeFileAtomic(rosterPath(), b)
	}
}

func dayStart(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}

// ready: đã khai nhóm và mốc chưa.
func (r roster) ready() bool {
	return len(r.Groups) > 0 && r.Anchor != "" && r.AnchorGroup >= 1 && r.AnchorGroup <= len(r.Groups)
}

// groupOn: nhóm trực ngày day (1..N); 0 = chưa khai đủ.
func (r roster) groupOn(day time.Time) int {
	if !r.ready() {
		return 0
	}
	if g, ok := r.Swaps[day.Format(dayFmt)]; ok && g >= 1 && g <= len(r.Groups) {
		return g
	}
	a, err := time.ParseInLocation(dayFmt, r.Anchor, day.Location())
	if err != nil {
		return 0
	}
	// đếm ngày theo lịch (không theo giờ) để không lệch khi đổi giờ
	d := int(dayStart(day).Sub(dayStart(a)).Round(24*time.Hour).Hours() / 24)
	n := len(r.Groups)
	return ((r.AnchorGroup-1+d)%n+n)%n + 1
}

func (r roster) members(g int) string {
	if g < 1 || g > len(r.Groups) || len(r.Groups[g-1]) == 0 {
		return "chưa khai tên"
	}
	return strings.Join(r.Groups[g-1], ", ")
}

// groupLine: "nhóm 2: D, E, F, G".
func (r roster) groupLine(g int) string {
	return "<b>nhóm " + strconv.Itoa(g) + "</b>: " + esc(r.members(g))
}

// ---------------------------------------------------------------- hiểu ngày được hỏi

var (
	trucDateRe = regexp.MustCompile(`(?:^| )(\d{1,2})[/\-.](\d{1,2})(?: |$|[?,.!])`)
	trucThuRe  = regexp.MustCompile(` thu (\d|hai|ba|tu|nam|sau|bay)(?: |$|[?,.!])`)
	trucAgoRe  = regexp.MustCompile(`(\d{1,2}) (?:ngay|hom) (truoc|nua|toi|sau)`)
)

var thuNames = map[string]time.Weekday{"2": time.Monday, "hai": time.Monday, "3": time.Tuesday, "ba": time.Tuesday, "4": time.Wednesday, "tu": time.Wednesday,
	"5": time.Thursday, "nam": time.Thursday, "6": time.Friday, "sau": time.Friday, "7": time.Saturday, "bay": time.Saturday}

// trucDay: câu hỏi nhắc ngày nào (mặc định hôm nay). f = câu đã bỏ dấu, có khoảng trắng 2 đầu.
func trucDay(f string, now time.Time) (time.Time, string) {
	today := dayStart(now)
	nextWeekday := func(w time.Weekday, name string) (time.Time, string) {
		d := (int(w) - int(today.Weekday()) + 7) % 7
		if strings.Contains(f, "tuan sau") || strings.Contains(f, "tuan toi") {
			d += 7
		}
		return today.AddDate(0, 0, d), name
	}
	if m := trucAgoRe.FindStringSubmatch(f); m != nil {
		n, _ := strconv.Atoi(m[1])
		if m[2] == "truoc" {
			return today.AddDate(0, 0, -n), m[1] + " ngày trước"
		}
		return today.AddDate(0, 0, n), m[1] + " ngày nữa"
	}
	if m := trucDateRe.FindStringSubmatch(f); m != nil {
		d, _ := strconv.Atoi(m[1])
		mo, _ := strconv.Atoi(m[2])
		if d >= 1 && d <= 31 && mo >= 1 && mo <= 12 {
			t := time.Date(now.Year(), time.Month(mo), d, 0, 0, 0, 0, now.Location())
			if t.Day() == d {
				if t.Before(today.AddDate(0, -6, 0)) { // quá xa về trước → hiểu là năm sau
					t = t.AddDate(1, 0, 0)
				}
				return t, "ngày"
			}
		}
	}
	switch {
	case hasAnyFold(f, " hom qua", " toi qua", " dem qua"):
		return today.AddDate(0, 0, -1), "hôm qua"
	case hasAnyFold(f, " hom kia"):
		return today.AddDate(0, 0, -2), "hôm kia"
	case hasAnyFold(f, " ngay kia", " ngay mot", " mot ", " toi mot"):
		return today.AddDate(0, 0, 2), "ngày kia"
	case hasAnyFold(f, " ngay mai", " mai ", " toi mai", " dem mai", " sang mai"):
		return today.AddDate(0, 0, 1), "ngày mai"
	case hasAnyFold(f, " chu nhat", " cn "):
		return nextWeekday(time.Sunday, "Chủ nhật")
	}
	if m := trucThuRe.FindStringSubmatch(f); m != nil {
		if w, ok := thuNames[m[1]]; ok {
			return nextWeekday(w, weekdayVi(time.Date(2026, 12, 6+int(w), 0, 0, 0, 0, time.UTC))) // 06/12/2026 là Chủ nhật
		}
	}
	return today, "hôm nay"
}

func trucWhen(day time.Time, label string) string {
	if label == "ngày" {
		return strings.ToLower(weekdayVi(day)) + " " + day.Format("02/01")
	}
	return lowerFirst(label) + " (" + strings.ToLower(weekdayVi(day)) + " " + day.Format("02/01") + ")"
}

// ---------------------------------------------------------------- trả lời câu hỏi

var trucGroupRe = regexp.MustCompile(` nhom (\d{1,2})(?: |$|[?,.!])`)

// memberHit: câu hỏi nhắc tên ai trong lịch trực → (tên, nhóm). Khớp cả họ tên, hoặc tên gọi (từ cuối) khi không trùng ai.
func (r roster) memberHit(f string) (string, int) {
	type hit struct {
		name string
		g    int
	}
	var full, last []hit
	lastCount := map[string]int{}
	for _, g := range r.Groups {
		for _, name := range g {
			if w := strings.Fields(foldVi(name)); len(w) > 0 {
				lastCount[w[len(w)-1]]++
			}
		}
	}
	for gi, g := range r.Groups {
		for _, name := range g {
			fn := foldVi(name)
			w := strings.Fields(fn)
			if len(w) == 0 {
				continue
			}
			if strings.Contains(f, " "+fn+" ") {
				full = append(full, hit{name, gi + 1})
			} else if l := w[len(w)-1]; len([]rune(l)) >= 2 && lastCount[l] == 1 && strings.Contains(f, " "+l+" ") {
				last = append(last, hit{name, gi + 1})
			}
		}
	}
	switch {
	case len(full) > 0:
		return full[0].name, full[0].g
	case len(last) == 1:
		return last[0].name, last[0].g
	}
	return "", 0
}

// nextTurn: ngày gần nhất (từ from trở đi) nhóm g trực.
func (r roster) nextTurn(g int, from time.Time) (time.Time, bool) {
	for i := 0; i <= len(r.Groups)*2+trucSwapKeep; i++ {
		if d := dayStart(from).AddDate(0, 0, i); r.groupOn(d) == g {
			return d, true
		}
	}
	return time.Time{}, false
}

func turnText(d, now time.Time) string {
	switch n := int(dayStart(d).Sub(dayStart(now)).Round(24*time.Hour).Hours() / 24); n {
	case 0:
		return "hôm nay (" + d.Format("02/01") + ")"
	case 1:
		return "ngày mai (" + d.Format("02/01") + ")"
	default:
		return strings.ToLower(weekdayVi(d)) + " " + d.Format("02/01") + fmt.Sprintf(", còn %d ngày nữa", n)
	}
}

// trucAnswer: câu hỏi về lịch trực → câu trả lời ("" = không phải / chưa khai lịch → để AI lo).
func trucAnswer(r roster, q string, now time.Time) string {
	f := " " + foldVi(q) + " "
	f = strings.NewReplacer("?", " ", ",", " ", ".", " ", "!", " ").Replace(f)
	if !r.ready() || len([]rune(q)) > 120 || !hasAnyFold(f, " truc", " luot ", " lich truc") {
		return ""
	}
	// "trục xe", "trúc" bỏ dấu cũng thành "truc" → phải đúng chữ "trực" (hoặc gõ không dấu "truc"), hay "lượt"
	if low := strings.ToLower(q); !strings.Contains(low, "trực") && !strings.Contains(low, "truc") && !hasAnyFold(f, " luot ") {
		return ""
	}
	if a := parseXeAsk(q); a.Pkg || a.Plate || a.Handover || (a.Driver && !hasAnyFold(f, " ai truc", " truc la ai")) { // "ca trực tối nay bao nhiêu kiện" là hỏi xe, không phải hỏi ai trực
		return ""
	}
	// "bao giờ tới lượt anh B", "B trực hôm nào"
	if name, g := r.memberHit(f); g > 0 && hasAnyFold(f, " luot", " khi nao", " bao gio", " hom nao", " ngay nao", " nhom nao", " nhom may") {
		d, ok := r.nextTurn(g, now)
		if !ok {
			return "Dạ, " + esc(name) + " ở nhóm " + strconv.Itoa(g) + ", nhưng em chưa tính được lượt trực kế."
		}
		return "Dạ, " + esc(name) + " ở " + r.groupLine(g) + ". Lượt trực gần nhất là " + turnText(d, now) + "."
	}
	// "nhóm 3 trực hôm nào", "nhóm 3 gồm ai"
	if m := trucGroupRe.FindStringSubmatch(f); m != nil && !hasAnyFold(f, " hom nay", " toi nay", " mai ", " thu ", " chu nhat") {
		g, _ := strconv.Atoi(m[1])
		if g < 1 || g > len(r.Groups) {
			return fmt.Sprintf("Dạ, lịch trực chỉ có %d nhóm thôi ạ.", len(r.Groups))
		}
		s := "Dạ, " + r.groupLine(g) + "."
		if d, ok := r.nextTurn(g, now); ok {
			s += " Lượt trực gần nhất là " + turnText(d, now) + "."
		}
		return s
	}
	day, label := trucDay(f, now)
	g := r.groupOn(day)
	if g == 0 {
		return ""
	}
	verb := "trực"
	if day.Before(dayStart(now)) {
		verb = "đã trực"
	}
	s := "Dạ, " + trucWhen(day, label) + " " + verb + " là " + r.groupLine(g) + "."
	if _, swapped := r.Swaps[day.Format(dayFmt)]; swapped {
		s += " (ngày này đã đổi lịch)"
	}
	return s
}

// trucOverview: /truc — hôm nay + các ngày tới.
func trucOverview(r roster, owner bool, now time.Time) string {
	if !r.ready() {
		s := "📅 <b>LỊCH TRỰC</b> — chưa khai."
		if owner {
			s += "\n" + trucHelp
		}
		return s
	}
	var b strings.Builder
	b.WriteString("📅 <b>LỊCH TRỰC</b> — xoay vòng " + strconv.Itoa(len(r.Groups)) + " nhóm\n")
	for i := 0; i <= trucAhead; i++ {
		d := dayStart(now).AddDate(0, 0, i)
		mark := "•"
		if i == 0 {
			mark = "👉"
		}
		line := fmt.Sprintf("%s %s %s — %s", mark, weekdayVi(d), d.Format("02/01"), r.groupLine(r.groupOn(d)))
		if _, sw := r.Swaps[d.Format(dayFmt)]; sw {
			line += " <i>(đổi)</i>"
		}
		b.WriteString(line + "\n")
	}
	if r.RemindAt != "" {
		b.WriteString("\n🔔 Nhắc mỗi ngày lúc " + esc(r.RemindAt))
	} else {
		b.WriteString("\n📊 Lịch trực được báo trong tổng kết cuối ngày")
	}
	if owner {
		b.WriteString("\n<i>Sửa: /truc nhom 1 = tên, tên · /truc homnay 2 · /truc doi 10/12 = 3 · nhắc riêng: /truc nhac 17:00 | tat</i>")
	}
	return b.String()
}

const trucHelp = "Khai 1 lần (chủ app):\n" +
	"1️⃣ <code>/truc nhom 1 = An, Bình, Cường</code> — lần lượt từng nhóm\n" +
	"2️⃣ <code>/truc homnay 2</code> — hôm nay nhóm 2 trực (bot tự xoay vòng các ngày sau)\n" +
	"Lịch trực sẽ hiện trong 📊 tổng kết cuối ngày. Đổi lẻ 1 ngày: <code>/truc doi 10/12 = 3</code> · Muốn nhắc riêng thêm: <code>/truc nhac 17:00</code>"

// ---------------------------------------------------------------- sửa lịch (chủ app)

var (
	trucSetGroupRe = regexp.MustCompile(`(?i)^nh[oó]m\s*(\d{1,2})\s*=(.*)$`)
	trucSwapRe     = regexp.MustCompile(`^doi\s+(\d{1,2})[/\-.](\d{1,2})\s*=\s*(\d{1,2}|bo|xoa)$`)
	trucClockRe    = regexp.MustCompile(`^(\d{1,2})(?::|h|g)(\d{2})?$`)
)

// rosterEdit: áp 1 lệnh sửa vào lịch. Trả lịch mới + câu báo; changed=false khi lệnh sai (câu báo là hướng dẫn).
func rosterEdit(r roster, arg string, now time.Time) (roster, string, bool) {
	arg = strings.TrimSpace(arg)
	fa := strings.Join(strings.Fields(foldVi(arg)), " ")
	if m := trucSetGroupRe.FindStringSubmatch(arg); m != nil {
		g, _ := strconv.Atoi(m[1])
		var names []string
		for _, n := range strings.FieldsFunc(m[2], func(c rune) bool { return c == ',' || c == ';' || c == '\n' }) {
			if n = strings.Join(strings.Fields(n), " "); n != "" {
				names = append(names, clip(n, trucNameMax))
			}
		}
		switch {
		case g < 1 || g > trucMaxGroups || g > len(r.Groups)+1:
			return r, fmt.Sprintf("❌ Đang có %d nhóm — khai lần lượt, nhóm kế tiếp là nhóm %d (tối đa %d nhóm).", len(r.Groups), len(r.Groups)+1, trucMaxGroups), false
		case len(names) > trucMaxMembers:
			return r, fmt.Sprintf("❌ Mỗi nhóm tối đa %d người.", trucMaxMembers), false
		case len(names) == 0 && g == len(r.Groups) && g > 0: // xoá nhóm cuối
			r.Groups = r.Groups[:g-1]
			if r.AnchorGroup > len(r.Groups) {
				r.Anchor, r.AnchorGroup = "", 0
			}
			return r, fmt.Sprintf("🗑 Đã xoá nhóm %d — còn %d nhóm.", g, len(r.Groups)), true
		case len(names) == 0:
			return r, "❌ Thiếu tên. Ví dụ: <code>/truc nhom 1 = An, Bình, Cường</code> (chỉ xoá được nhóm cuối bằng cách để trống).", false
		}
		groups := append([][]string{}, r.Groups...)
		if g == len(groups)+1 {
			groups = append(groups, names)
		} else {
			groups[g-1] = names
		}
		r.Groups = groups
		msg := "📅 Đã ghi " + r.groupLine(g) + fmt.Sprintf(" (%d người). Đang có %d nhóm.", len(names), len(groups))
		if !r.ready() {
			msg += "\nKhai đủ nhóm rồi thì gõ <code>/truc homnay 1</code> (số nhóm trực hôm nay) để bot bắt đầu xoay vòng."
		}
		return r, msg, true
	}
	if w := strings.Fields(fa); len(w) == 2 && (w[0] == "homnay" || w[0] == "nay") || len(w) == 3 && w[0] == "hom" && w[1] == "nay" {
		g, err := strconv.Atoi(w[len(w)-1])
		if err != nil || g < 1 || g > len(r.Groups) {
			return r, fmt.Sprintf("❌ Đang có %d nhóm — gõ số nhóm trực hôm nay, ví dụ <code>/truc homnay 1</code>.", len(r.Groups)), false
		}
		r.Anchor, r.AnchorGroup = dayStart(now).Format(dayFmt), g
		tm := dayStart(now).AddDate(0, 0, 1)
		return r, "📅 Đã đặt mốc: hôm nay " + r.groupLine(g) + ".\nNgày mai tới " + r.groupLine(r.groupOn(tm)) + ". Xem cả tuần: /truc", true
	}
	if m := trucSwapRe.FindStringSubmatch(fa); m != nil {
		if !r.ready() {
			return r, "❌ Chưa khai lịch — gõ /truc để xem hướng dẫn.", false
		}
		d, _ := strconv.Atoi(m[1])
		mo, _ := strconv.Atoi(m[2])
		day := time.Date(now.Year(), time.Month(mo), d, 0, 0, 0, 0, now.Location())
		if mo < 1 || mo > 12 || day.Day() != d {
			return r, "❌ Ngày không hợp lệ. Ví dụ: <code>/truc doi 10/12 = 3</code>", false
		}
		if day.Before(dayStart(now).AddDate(0, 0, -1)) {
			day = day.AddDate(1, 0, 0)
		}
		key := day.Format(dayFmt)
		swaps := map[string]int{}
		cut := dayStart(now).AddDate(0, 0, -trucSwapKeep).Format(dayFmt)
		for k, v := range r.Swaps { // chép + dọn ngày đổi lẻ đã quá cũ
			if k >= cut {
				swaps[k] = v
			}
		}
		if m[3] == "bo" || m[3] == "xoa" {
			delete(swaps, key)
			r.Swaps = swaps
			return r, "📅 Đã bỏ đổi lịch ngày " + day.Format("02/01") + " — trở lại " + r.groupLine(r.groupOn(day)) + ".", true
		}
		g, _ := strconv.Atoi(m[3])
		if g < 1 || g > len(r.Groups) {
			return r, fmt.Sprintf("❌ Chỉ có %d nhóm.", len(r.Groups)), false
		}
		swaps[key] = g
		r.Swaps = swaps
		return r, "📅 Đã đổi: " + strings.ToLower(weekdayVi(day)) + " " + day.Format("02/01") + " " + r.groupLine(g) + " trực. Các ngày khác vẫn xoay vòng như cũ.", true
	}
	if w := strings.Fields(fa); len(w) == 2 && w[0] == "nhac" {
		if w[1] == "tat" || w[1] == "off" || w[1] == "khong" {
			r.RemindAt, r.RemindSet = "", false
			return r, "🔕 Đã tắt tin nhắc riêng. Lịch trực vẫn có trong 📊 tổng kết cuối ngày.", true
		}
		if m := trucClockRe.FindStringSubmatch(w[1]); m != nil {
			h, _ := strconv.Atoi(m[1])
			mi := 0
			if m[2] != "" {
				mi, _ = strconv.Atoi(m[2])
			}
			if h <= 23 && mi <= 59 {
				r.RemindAt, r.RemindSet = fmt.Sprintf("%02d:%02d", h, mi), true
				r.LastRemind = ""
				return r, "🔔 Mỗi ngày lúc " + r.RemindAt + " bot nhắc nhóm trực vào nhóm chat (ngoài mục lịch trực trong 📊 tổng kết cuối ngày).", true
			}
		}
		return r, "❌ Gõ giờ kiểu <code>/truc nhac 17:00</code>, hoặc <code>/truc nhac tat</code>.", false
	}
	return r, "❓ Em chưa hiểu lệnh này.\n" + trucHelp, false
}

// trucArgQuery: phần gõ sau /truc là câu HỎI (ngày / tên người / nhóm) chứ không phải lệnh sửa → câu hỏi đầy đủ; không phải → "".
func trucArgQuery(r roster, arg string, now time.Time) string {
	if !r.ready() || strings.Contains(arg, "=") {
		return ""
	}
	f := " " + foldVi(arg) + " "
	if w := strings.Fields(f); len(w) > 0 && (w[0] == "homnay" || w[0] == "nhac" || w[0] == "doi") {
		return ""
	}
	if _, g := r.memberHit(f); g > 0 {
		return "bao giờ tới lượt " + arg
	}
	if trucGroupRe.MatchString(f) {
		return "lịch trực " + arg
	}
	if _, label := trucDay(f, now); label != "hôm nay" || hasAnyFold(f, " hom nay ", " toi nay ", " nay ") {
		return "trực " + arg
	}
	return ""
}

// trucCommand: /truc [lệnh sửa]. Xem thì ai cũng được; sửa chỉ chủ app.
func trucCommand(args []string, owner bool, now time.Time) string {
	r := loadRoster()
	arg := strings.TrimSpace(strings.Join(args, " "))
	if arg == "" {
		return trucOverview(r, owner, now)
	}
	if q := trucArgQuery(r, arg, now); q != "" { // "/truc mai", "/truc thứ 7", "/truc Khoa", "/truc nhóm 3"
		if a := trucAnswer(r, q, now); a != "" {
			return a
		}
	}
	if !owner {
		return "🔒 Chỉ chủ app sửa lịch trực. Xem: /truc"
	}
	nr, msg, changed := rosterEdit(r, arg, now)
	if changed {
		saveRoster(nr)
	}
	return msg
}

// ---------------------------------------------------------------- nhắc cuối ngày

// trucReminder: tin nhắc lúc now. due=false: chưa tới giờ / đã nhắc hôm nay / chưa khai / đang tắt.
func trucReminder(r roster, now time.Time) (string, bool) {
	if !r.ready() || r.RemindAt == "" || r.LastRemind == dayStart(now).Format(dayFmt) {
		return "", false
	}
	if now.Format("15:04") < r.RemindAt {
		return "", false
	}
	today, tm := dayStart(now), dayStart(now).AddDate(0, 0, 1)
	s := "🔔 <b>NHẮC LỊCH TRỰC</b>\n" +
		"👉 Tối nay (" + strings.ToLower(weekdayVi(today)) + " " + today.Format("02/01") + "): " + r.groupLine(r.groupOn(today)) + "\n" +
		"• Ngày mai (" + strings.ToLower(weekdayVi(tm)) + " " + tm.Format("02/01") + "): " + r.groupLine(r.groupOn(tm))
	return s, true
}

// trucRemindTick: gọi mỗi vòng theo dõi — tới giờ thì gửi nhắc 1 lần/ngày.
func trucRemindTick(now time.Time) {
	r := loadRoster()
	msg, due := trucReminder(r, now)
	if !due {
		return
	}
	r.LastRemind = dayStart(now).Format(dayFmt)
	saveRoster(r)
	enqueue(outMsg{Text: msg, Kind: "nhactruc"})
}

// trucAIText: lịch trực cho trợ lý AI (hôm nay, ngày mai, các nhóm).
func trucAIText(now time.Time) string {
	r := loadRoster()
	if !r.ready() {
		return ""
	}
	var b strings.Builder
	b.WriteString("[LỊCH TRỰC — xoay vòng " + strconv.Itoa(len(r.Groups)) + " nhóm, mỗi ngày 1 nhóm; đã tính sẵn, dùng đúng như dưới]\n")
	for i := 0; i <= trucAhead; i++ {
		d := dayStart(now).AddDate(0, 0, i)
		b.WriteString("- " + weekdayVi(d) + " " + d.Format("02/01") + ": nhóm " + strconv.Itoa(r.groupOn(d)) + " (" + r.members(r.groupOn(d)) + ")\n")
	}
	return b.String()
}
