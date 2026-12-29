package main

// 🗓 Việc chủ app giao (2.128.0): nói bằng lời, AI đọc thành 1 trong 3 khuôn có sẵn, chủ app duyệt rồi bot tự làm.
//   nhac: tới giờ thì nhắn 1 câu · hoi: tới giờ thì tự trả lời 1 câu hỏi về xe · xe: có xe đúng điều kiện thì báo
//   /viec (xem) · /viec mỗi thứ 7 17h nhắc dọn kho · /viec dung 2 · /viec chay 2 · /viec bo 2
// Bot chỉ ghép từ khuôn có sẵn, không tự viết mã. Việc ngoài khuôn thì ghi vào danh sách «chưa làm được».
// Lõi thuần: taskIntent, taskParse, viec.text, viec.dueClock, viec.matchXe.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	taskNote  = "nhac"
	taskAsk   = "hoi"
	taskTruck = "xe"

	taskMax      = 30
	wishMax      = 20
	taskTextMax  = 300
	taskGrace    = 10 // phút: máy bận / vừa bật lại thì vẫn làm bù trong khoảng này
	taskTick     = 20 * time.Second
	taskFresh    = time.Hour          // số liệu xe cũ hơn thì không báo xe
	taskFireKeep = 3 * 24 * time.Hour // nhớ xe đã báo để khỏi báo lại
	taskShowXe   = 5
)

type viec struct {
	Kind string `json:"kind"`
	Text string `json:"text,omitempty"` // câu nhắn (nhac) hoặc câu hỏi (hoi)
	Days []int  `json:"days,omitempty"` // 0 = chủ nhật … 6 = thứ bảy; rỗng = mỗi ngày
	At   string `json:"at,omitempty"`   // "17:00"
	Once string `json:"once,omitempty"` // 2026-12-30: chỉ làm 1 lần

	Route  string `json:"route,omitempty"`  // tuyến / mã xe có chữ này; rỗng = xe nào cũng được
	Event  string `json:"event,omitempty"`  // sap | den | tre
	Before int    `json:"before,omitempty"` // sap: báo khi còn ≤ bấy nhiêu phút; 0 = thấy là báo
	Min    int    `json:"min,omitempty"`    // từ bấy nhiêu kiện

	Group bool             `json:"group,omitempty"` // true = nhắn nhóm, false = nhắn riêng chủ app
	Off   bool             `json:"off,omitempty"`
	Last  string           `json:"last,omitempty"`  // ngày đã làm gần nhất
	Fired map[string]int64 `json:"fired,omitempty"` // mã chuyến đã báo
}

type viecFile struct {
	Tasks []viec   `json:"tasks"`
	Wish  []string `json:"wish,omitempty"` // việc anh em muốn mà bot chưa làm được
}

const taskSystem = `Bạn đọc lời CHỦ APP giao việc cho một bot Telegram của kho giao hàng và đổi thành đúng 1 trong các khuôn. Trả về DUY NHẤT 1 đối tượng JSON:
{"kieu":"nhac|hoi|xe|khong","noi_dung":"","ngay":[],"gio":"","mot_lan":"","xe":"","su_kien":"","truoc":0,"tu_kien":0,"gui":"nhom|rieng","ly_do":""}
- kieu "nhac": tới giờ thì nhắn một câu. noi_dung = nguyên câu bot sẽ nhắn, ngắn, lịch sự.
- kieu "hoi": tới giờ thì tự trả lời một câu hỏi về số liệu xe. noi_dung = câu hỏi chuẩn: "hôm nay mấy xe", "ca 2 có mấy xe", "ca 3 bao nhiêu kiện", "xe QB tới chưa", "tối nay ai trực", "hôm qua ca 2 bao nhiêu kiện".
- kieu "xe": canh xe, có xe đúng điều kiện thì báo. xe = chữ có trong tên tuyến hoặc mã xe, vd. "QB", rỗng là mọi xe. su_kien: "sap" = xe có trong danh sách sắp đến, "den" = xe vừa vào kho, "tre" = xe quá giờ dự kiến mà chưa tới. truoc = báo khi xe còn mấy phút nữa tới (chỉ dùng với "sap"). tu_kien = từ bao nhiêu kiện trở lên.
- kieu "khong": việc không vừa khuôn nào (đổi cài đặt, gọi điện, in tem, sửa dữ liệu, tra tồn đọng, việc lặp nhiều lần trong ngày…), hoặc thiếu giờ, thiếu điều kiện. ly_do = 1 câu nói với chủ app (xưng em, gọi anh): thiếu gì hoặc vì sao chưa làm được.
- ngay: các thứ trong tuần: 2 = thứ hai … 7 = thứ bảy, 8 = chủ nhật. Mỗi ngày thì để [].
- gio: "HH:MM" 24 giờ. mot_lan: "YYYY-MM-DD" nếu chỉ làm 1 lần (tính từ ngày giờ hiện tại), không thì rỗng.
- gui: "nhom" khi nhắc anh em, nhắc cả kho, báo nhóm; "rieng" khi nói nhắc anh, báo anh, báo riêng, hoặc không nói rõ.
Giữ đúng con số chủ app nói, không tự thêm điều kiện.`

// taskIntentRe: nói thường mà là giao việc có giờ giấc hoặc canh xe.
var (
	taskVerbRe = regexp.MustCompile(`(?i)(^|[^\p{L}])(nhắc|nhắn|báo|canh)([^\p{L}]|$)`)
	taskWhenRe = regexp.MustCompile(`(?i)(^|[^\p{L}])(mỗi|hằng|hàng|cứ|đúng) (ngày|tuần|sáng|trưa|chiều|tối|đêm|thứ|chủ nhật|\d)|\d{1,2} ?(h|giờ|:)\d{0,2}|(^|[^\p{L}])(hễ|khi nào|khi mô|lúc nào|trước khi)( .*)? xe([^\p{L}]|$)`)
	taskHeadRe = regexp.MustCompile(`(?i)^(giúp anh |giúp em |giùm anh )?(nhắc|canh|mỗi|hằng|hàng|cứ|hễ|khi nào|khi mô|trước khi|thứ|chủ nhật|sáng|trưa|chiều|tối|mai|đúng|\d)`)
)

// taskIntent: thuần — câu này là giao việc: có động từ nhắc / báo / canh, có lúc nào, và mở đầu đúng kiểu ra lệnh.
func taskIntent(q string) bool {
	q = strings.TrimSpace(q)
	return !strings.HasSuffix(q, "?") && !strings.Contains(" "+foldVi(q)+" ", " chua ") &&
		taskHeadRe.MatchString(q) && taskVerbRe.MatchString(q) && taskWhenRe.MatchString(q)
}

// taskParse: thuần — đọc JSON AI trả về. why khác rỗng = chưa nhận được việc.
func taskParse(s string, now time.Time) (v viec, why string, ok bool) {
	from, to := strings.Index(s, "{"), strings.LastIndex(s, "}")
	if from < 0 || to < from {
		return v, "", false
	}
	var r struct {
		Kieu   string `json:"kieu"`
		Noi    string `json:"noi_dung"`
		Ngay   []int  `json:"ngay"`
		Gio    string `json:"gio"`
		MotLan string `json:"mot_lan"`
		Xe     string `json:"xe"`
		SuKien string `json:"su_kien"`
		Truoc  int    `json:"truoc"`
		TuKien int    `json:"tu_kien"`
		Gui    string `json:"gui"`
		LyDo   string `json:"ly_do"`
	}
	if json.Unmarshal([]byte(s[from:to+1]), &r) != nil {
		return v, "", false
	}
	v = viec{Kind: r.Kieu, Text: oneLine(r.Noi, taskTextMax), Group: r.Gui == "nhom"}
	switch r.Kieu {
	case "khong":
		if r.LyDo = oneLine(r.LyDo, taskTextMax); r.LyDo == "" {
			r.LyDo = "Việc này em chưa làm được."
		}
		return v, r.LyDo, true
	case taskNote, taskAsk:
		m := hhmmToMin(r.Gio)
		if m < 0 {
			return v, "Anh cho em biết mấy giờ thì làm nha.", true
		}
		if v.Text == "" {
			return v, "Anh cho em biết phải nhắn gì nha.", true
		}
		v.At = fmt.Sprintf("%02d:%02d", m/60, m%60)
		if r.MotLan != "" {
			day, err := time.ParseInLocation(dayFmtISO, r.MotLan, now.Location())
			if err != nil {
				return v, "", false
			}
			if day.Add(time.Duration(m) * time.Minute).Before(now) {
				return v, "Giờ đó qua rồi anh ơi, anh cho em giờ khác nha.", true
			}
			v.Once = r.MotLan
			return v, "", true
		}
		seen := map[int]bool{}
		for _, d := range r.Ngay {
			if d < 2 || d > 8 {
				return v, "", false
			}
			if w := (d - 1) % 7; !seen[w] {
				seen[w] = true
				v.Days = append(v.Days, w)
			}
		}
		if len(v.Days) == 7 {
			v.Days = nil
		}
		return v, "", true
	case taskTruck:
		if r.SuKien != "sap" && r.SuKien != "den" && r.SuKien != "tre" || r.Truoc < 0 || r.TuKien < 0 {
			return v, "", false
		}
		v.Text, v.Event, v.Route, v.Min = "", r.SuKien, oneLine(r.Xe, 40), r.TuKien
		if r.SuKien == "sap" {
			v.Before = r.Truoc
		}
		return v, "", true
	}
	return v, "", false
}

// when: «mỗi ngày lúc 17:00», «thứ bảy lúc 17:00», «1 lần, 30/12 lúc 17:00».
func (v viec) when() string {
	if v.Once != "" {
		if d, err := time.Parse(dayFmtISO, v.Once); err == nil {
			return "1 lần, " + d.Format("02/01") + " lúc " + v.At
		}
	}
	if len(v.Days) == 0 {
		return "mỗi ngày lúc " + v.At
	}
	days := append([]int(nil), v.Days...)
	sort.Slice(days, func(i, j int) bool { return (days[i]+6)%7 < (days[j]+6)%7 })
	var l []string
	for _, d := range days {
		l = append(l, weekShort[d])
	}
	return strings.Join(l, ", ") + " lúc " + v.At
}

// text: thuần — kể lại việc bằng lời để chủ app duyệt.
func (v viec) text() string {
	to := "nhắn riêng anh"
	if v.Group {
		to = "nhắn vào nhóm"
	}
	switch v.Kind {
	case taskNote:
		return "<b>Khi:</b> " + v.when() + "\n<b>Làm:</b> " + to + " «" + esc(v.Text) + "»"
	case taskAsk:
		return "<b>Khi:</b> " + v.when() + "\n<b>Làm:</b> trả lời câu «" + esc(v.Text) + "», " + to
	}
	xe := "xe bất kỳ"
	if v.Route != "" {
		xe = "xe " + esc(v.Route)
	}
	if v.Min > 0 {
		xe += fmt.Sprintf(" từ %d kiện", v.Min)
	}
	when := map[string]string{"sap": " có trong danh sách sắp đến", "den": " vừa vào kho", "tre": " quá giờ dự kiến mà chưa tới"}[v.Event]
	if v.Before > 0 {
		when = fmt.Sprintf(" còn %d phút nữa tới", v.Before)
	}
	return "<b>Khi:</b> " + xe + when + "\n<b>Làm:</b> " + to + ", mỗi chuyến 1 lần"
}

// dueClock: thuần — việc theo giờ này tới lúc làm chưa.
func (v viec) dueClock(now time.Time) bool {
	if v.Off || v.Kind != taskNote && v.Kind != taskAsk || v.Last == dayKey(now) {
		return false
	}
	if v.Once != "" && v.Once != dayKey(now) {
		return false
	}
	if len(v.Days) > 0 && v.Once == "" {
		hit := false
		for _, d := range v.Days {
			hit = hit || d == int(now.Weekday())
		}
		if !hit {
			return false
		}
	}
	at, m := hhmmToMin(v.At), minOfDay(now)
	return at >= 0 && m >= at && m < at+taskGrace
}

// matchXe: thuần — các xe đúng điều kiện mà chưa báo.
func (v viec) matchXe(s snapshot, now time.Time) (out []Transport) {
	if v.Off || v.Kind != taskTruck || s.At.IsZero() || now.Sub(s.At) > taskFresh {
		return nil
	}
	list := s.Up
	if v.Event == "den" {
		list = s.Arr
	}
	want := foldVi(v.Route)
	for _, it := range list {
		if _, told := v.Fired[it.PartnerTransportationCode]; told || it.PartnerTransportationCode == "" || totalPkg(it.WillDropOff) < v.Min {
			continue
		}
		if want != "" && !strings.Contains(foldVi(it.RouteScheduleName+" "+it.PartnerTransportationCode), want) {
			continue
		}
		eta, ok := parseISO(it.ExpectedArrivalTime)
		switch {
		case v.Event == "tre" && (!ok || !now.After(eta)):
			continue
		case v.Before > 0 && (!ok || eta.Sub(now) > time.Duration(v.Before)*time.Minute):
			continue
		case v.Event == "den" && !arrivedToday(it, now):
			continue
		}
		out = append(out, it)
	}
	return out
}

func arrivedToday(it Transport, now time.Time) bool {
	t, ok := parseISO(it.ArrivalTime)
	return !ok || dayKey(t.Local()) == dayKey(now)
}

// ---------------------------------------------------------------- lưu

var viecMu sync.Mutex

func viecPath() string { return filepath.Join(exeDir, "viec.json") }

func viecLoadLocked() (f viecFile) {
	if b, err := os.ReadFile(viecPath()); err == nil {
		_ = json.Unmarshal(b, &f)
	}
	return f
}

func viecSaveLocked(f viecFile) {
	if b, err := json.Marshal(f); err == nil {
		_ = writeFileAtomic(viecPath(), b)
	}
}

// viecAdd: nhận 1 việc đã duyệt.
func viecAdd(v viec, now time.Time) string {
	viecMu.Lock()
	defer viecMu.Unlock()
	f := viecLoadLocked()
	if len(f.Tasks) >= taskMax {
		return fmt.Sprintf("🗓 Đã đủ %d việc, anh bỏ bớt bằng /viec bo số nha.", taskMax)
	}
	if at := hhmmToMin(v.At); v.Kind != taskTruck && v.Once == "" && at >= 0 && minOfDay(now) >= at {
		v.Last = dayKey(now) // giờ hôm nay qua rồi: bắt đầu từ lần sau
	}
	f.Tasks = append(f.Tasks, v)
	viecSaveLocked(f)
	return "🗓 Đã nhận việc " + strconv.Itoa(len(f.Tasks)) + ":\n" + v.text() + "\n\n<i>Xem, dừng, bỏ: /viec</i>"
}

func wishAdd(text string) {
	viecMu.Lock()
	defer viecMu.Unlock()
	f := viecLoadLocked()
	text = scrubPII(text, 200)
	for _, w := range f.Wish {
		if sayKey(w) == sayKey(text) {
			return
		}
	}
	f.Wish = append(f.Wish, text)
	f.Wish = f.Wish[max(0, len(f.Wish)-wishMax):]
	viecSaveLocked(f)
}

func viecList() string {
	viecMu.Lock()
	f := viecLoadLocked()
	viecMu.Unlock()
	var b strings.Builder
	b.WriteString("🗓 <b>VIỆC EM TỰ LÀM</b>\n")
	if len(f.Tasks) == 0 {
		b.WriteString("Chưa có việc nào.\n")
	}
	for i, v := range f.Tasks {
		b.WriteString("\n<b>" + strconv.Itoa(i+1) + ".</b> ")
		if v.Off {
			b.WriteString("⏸ <i>đang dừng</i> ")
		}
		b.WriteString(v.text() + "\n")
	}
	b.WriteString("\nGiao việc bằng lời, vd.\n• <code>/viec thứ 7 17h nhắc anh em dọn kho</code>\n• <code>/viec xe QB trên 300 kiện thì báo riêng anh</code>\n• <code>/viec mỗi sáng 7h nói hôm nay mấy xe</code>\n" +
		"<i>/viec dung 1 · /viec chay 1 · /viec bo 1</i>")
	if len(f.Wish) > 0 {
		b.WriteString("\n\n🧩 <b>Việc em chưa làm được</b> (chép gửi người viết app)\n")
		for _, w := range f.Wish {
			b.WriteString("• " + esc(w) + "\n")
		}
		b.WriteString("<i>Xoá danh sách này: /viec xoauoc</i>")
	}
	return b.String()
}

// viecEdit: /viec dung|chay|bo số · /viec xoauoc. ok=false: không phải lệnh sửa.
func viecEdit(args []string) (string, bool) {
	if len(args) == 1 && args[0] == "xoauoc" {
		viecMu.Lock()
		defer viecMu.Unlock()
		f := viecLoadLocked()
		f.Wish = nil
		viecSaveLocked(f)
		return "🗑 Đã xoá danh sách việc chưa làm được.", true
	}
	if len(args) != 2 {
		return "", false
	}
	act := foldVi(args[0])
	i, err := strconv.Atoi(args[1])
	if err != nil || act != "dung" && act != "chay" && act != "bo" {
		return "", false
	}
	viecMu.Lock()
	defer viecMu.Unlock()
	f := viecLoadLocked()
	if i < 1 || i > len(f.Tasks) {
		return "❌ Không có việc " + strconv.Itoa(i) + " — xem /viec", true
	}
	msg := ""
	switch act {
	case "bo":
		msg = "🗑 Đã bỏ việc:\n" + f.Tasks[i-1].text()
		f.Tasks = append(f.Tasks[:i-1], f.Tasks[i:]...)
	case "dung":
		f.Tasks[i-1].Off = true
		msg = "⏸ Đã dừng việc:\n" + f.Tasks[i-1].text()
	case "chay":
		f.Tasks[i-1].Off = false
		msg = "▶️ Chạy lại việc:\n" + f.Tasks[i-1].text()
	}
	viecSaveLocked(f)
	return msg, true
}

// ---------------------------------------------------------------- giao việc

// handleViec: lệnh /viec, chỉ chủ app.
func handleViec(cfg Config, t chatTarget, m *tgIncoming, args []string, now time.Time) {
	say := func(s string) { _ = sendTelegramAt(cfg, t, s, true) }
	if !isOwner(cfg, m.From) {
		say("🔒 Chỉ chủ app giao việc cho bot được.")
		return
	}
	if len(args) == 0 {
		say(viecList())
		return
	}
	if s, ok := viecEdit(args); ok {
		say(s)
		return
	}
	startTask(cfg, t, m.MessageID, strings.Join(args, " "), now)
}

func startTask(cfg Config, t chatTarget, msg int, text string, now time.Time) {
	aiWG.Add(1)
	go func() {
		defer aiWG.Done()
		defer func() {
			if r := recover(); r != nil {
				logf("[viec] LỖI LẠ khi đọc việc (đã chặn): %v", r)
				aiReply(cfg, t, msg, taskBusy)
			}
		}()
		stop := aiTyping(cfg, t)
		defer close(stop)
		offerTask(cfg, t, msg, text, now)
	}()
}

const taskBusy = "🤕 AI đang bận nên em chưa đọc được việc này, em <b>chưa nhận</b>. Anh gửi lại sau 1 phút nha."

// offerTask: AI đọc lời giao việc rồi gửi lại cho chủ app duyệt. Gọi ở luồng nền.
func offerTask(cfg Config, t chatTarget, msg int, text string, now time.Time) {
	if !cfg.AIEnabled {
		aiReply(cfg, t, msg, "🗓 Giao việc bằng lời cần bật AI trong /caidat.")
		return
	}
	prompt := "Bây giờ: " + weekdayVi(now) + " " + now.Format("2006-01-02 15:04") + "\n[LỜI CHỦ APP]\n" + clip(text, teachInMax)
	ans, who, err := aiAnswer(cfg, aiRequest{System: taskSystem, Prompt: prompt, Short: prompt, MaxToken: teachTokens}, "", "", now)
	if err != nil {
		logf("[viec] AI: %v", err)
		aiReply(cfg, t, msg, taskBusy)
		return
	}
	v, why, ok := taskParse(ans, now)
	if !ok {
		logf("[viec] %s trả lời lạ khi đọc việc", who)
		aiReply(cfg, t, msg, taskBusy)
		return
	}
	if why == "" && v.Kind == taskAsk && !canAnswer(cfg, v.Text, now) {
		v.Kind, why = "khong", "Câu «"+v.Text+"» em chưa tự trả lời theo giờ được, em chỉ trả lời được chuyện xe, kiện, ca, lịch trực."
	}
	if why != "" {
		if v.Kind == "khong" {
			wishAdd(text)
			why += " Em ghi lại trong /viec để anh nhờ người viết app làm thêm."
		}
		aiReply(cfg, t, msg, "🤔 "+esc(why))
		return
	}
	l := lesson{Task: &v}
	id := teachPut(l, now)
	p := tgSendParams(t.chat, t.thread, teachText(l), true)
	p["reply_parameters"] = map[string]interface{}{"message_id": msg, "allow_sending_without_reply": true}
	p["reply_markup"] = kb([]btn{{"✅ Đúng, làm đi", teachPrefix + "ok:" + id}, {"❌ Chưa đúng", teachPrefix + "no:" + id}})
	if err := tgCall(cfg.TelegramToken, "sendMessage", p); err != nil {
		logf("[viec] Gửi việc chờ duyệt lỗi: %v", err)
		teachTake(id, now)
	}
}

// canAnswer: câu này bot tự trả lời được từ số liệu, không cần AI.
func canAnswer(cfg Config, q string, now time.Time) bool {
	if trucAnswer(loadRoster(), q, now) != "" {
		return true
	}
	if _, _, ok := pastDay(" "+foldVi(q)+" ", now); ok {
		return true
	}
	_, _, ok := xeMatch(cfg, q, snapshot{At: now}, now)
	return ok
}

// answerPlain: trả lời 1 câu hỏi chuẩn thẳng từ số liệu. "" = lúc này không có số liệu.
func answerPlain(cfg Config, q string, now time.Time) string {
	if s := trucAnswer(loadRoster(), q, now); s != "" {
		return s
	}
	if s := xePast(cfg, q, true, now); s != "" {
		return s
	}
	s := getSnapshot()
	if s.At.IsZero() || now.Sub(s.At) > taskFresh {
		return ""
	}
	a, sel, ok := xeMatch(cfg, q, s, now)
	if !ok {
		return ""
	}
	if e := xeEmptyShift(cfg, sel, s, now); e != "" {
		return e + lostLine(sel)
	}
	return xeNatural(a, sel, true, cfg.reactHot(), xeHistOf(cfg, sel, now), now) + lostLine(sel) + staleNote(s, now)
}

// ---------------------------------------------------------------- tự làm

// viecLoop: canh giờ và canh xe, chạy riêng nên đúng giờ dù vòng quét đang nghỉ.
func viecLoop(stop <-chan struct{}) {
	tick := time.NewTicker(taskTick)
	defer tick.Stop()
	for {
		select {
		case <-stop:
			return
		case <-tick.C:
			for _, m := range viecRun(loadCfg(), getSnapshot(), time.Now()) {
				enqueue(m)
			}
		}
	}
}

// viecRun: các tin phải gửi lúc này. Ghi trạng thái trước khi gửi: thà sót 1 lần còn hơn nhắn lặp.
func viecRun(cfg Config, s snapshot, now time.Time) (out []outMsg) {
	if cfg.Paused {
		return nil
	}
	viecMu.Lock()
	f := viecLoadLocked()
	var keep []viec
	type job struct {
		v  viec
		xe []Transport
	}
	var jobs []job
	for _, v := range f.Tasks {
		if v.dueClock(now) {
			v.Last = dayKey(now)
			jobs = append(jobs, job{v: v})
			if v.Once != "" {
				continue // việc 1 lần: xong là bỏ
			}
		} else if v.Once != "" && v.Once < dayKey(now) {
			continue // máy tắt đúng lúc đó, qua ngày rồi
		} else if xe := v.matchXe(s, now); len(xe) > 0 {
			fired := map[string]int64{}
			for c, at := range v.Fired {
				if now.Sub(time.UnixMilli(at)) < taskFireKeep {
					fired[c] = at
				}
			}
			for _, it := range xe {
				fired[it.PartnerTransportationCode] = now.UnixMilli()
			}
			v.Fired = fired
			jobs = append(jobs, job{v: v, xe: xe})
		}
		keep = append(keep, v)
	}
	if len(jobs) > 0 || len(keep) != len(f.Tasks) {
		f.Tasks = keep
		viecSaveLocked(f)
	}
	viecMu.Unlock()
	for _, j := range jobs {
		if m, ok := j.v.message(cfg, j.xe, now); ok {
			out = append(out, m)
		}
	}
	return out
}

func (v viec) message(cfg Config, xe []Transport, now time.Time) (outMsg, bool) {
	to := chatTarget{chat: cfg.TelegramPersonal}
	if v.Group {
		to = chatTarget{chat: cfg.TelegramChat, thread: cfg.TelegramThread}
	}
	if to.chat == "" {
		return outMsg{}, false
	}
	text := ""
	switch v.Kind {
	case taskNote:
		text = "🔔 " + esc(v.Text)
	case taskAsk:
		if text = answerPlain(cfg, v.Text, now); text == "" {
			text = "🗓 Tới giờ báo «" + esc(v.Text) + "» mà em chưa có số liệu xe mới."
		}
	case taskTruck:
		text = "🔔 <b>Xe anh dặn canh</b>"
		for i, it := range xe {
			if i >= taskShowXe {
				text += fmt.Sprintf("\n… và %d xe khác", len(xe)-i)
				break
			}
			text += "\n" + v.truckLine(it, now)
		}
	}
	return outMsg{Text: text, To: []chatTarget{to}}, true
}

func (v viec) truckLine(it Transport, now time.Time) string {
	s := "• <b>" + esc(routeName(it)) + "</b> · " + strconv.Itoa(totalPkg(it.WillDropOff)) + " kiện · "
	eta := fmtTimeShort(it.ExpectedArrivalTime)
	switch v.Event {
	case "den":
		return s + "vào kho " + fmtTimeShort(it.ArrivalTime)
	case "tre":
		return s + "dự kiến " + eta + ", quá giờ mà chưa tới"
	}
	if left := leftShort(it.ExpectedArrivalTime, now); left != "" {
		return s + "dự kiến " + eta + " (" + left + ")"
	}
	return s + "dự kiến " + eta
}
