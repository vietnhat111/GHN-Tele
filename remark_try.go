package main

// 💬 /loibinh (chủ app, chat riêng): viết thử lời bình, bấm 🔄 lấy câu khác, bấm 📤 mới gửi vào nhóm.
// Lõi thuần: remarkSample, remarkCard, remarkGroupMsg; các hàm còn lại gọi AI / Telegram.

import (
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	remarkPrefix = "lb:"          // tiền tố dữ liệu nút bấm
	remarkTTL    = 12 * time.Hour // nút dùng được trong bấy lâu
	remarkMax    = 20             // số câu chờ chọn tối đa
	remarkBusy   = "Câu này đã xử lý hoặc hết hạn — gõ /loibinh để viết câu mới."
)

// remarkDay: ngày được bình + dữ kiện đưa AI.
type remarkDay struct {
	Day   time.Time
	Label string // "hôm nay (tính tới giờ)" / "ngày 23/12"
	Facts string
	Avoid []string // câu đã gửi mấy bữa trước + câu vừa bị bỏ
}

// remarkDraft: 1 câu đang chờ chủ app chọn.
type remarkDraft struct {
	remarkDay
	Text, Who string
	Why       string // Gemini hỏng vì sao (AI khác viết thay)
	Night     string // giờ hết khung ("21:00") nếu là câu chờ duyệt cho tổng kết tối nay
	At        time.Time
}

var (
	remarkMu   sync.Mutex
	remarkSeq  int
	remarkWait = map[string]remarkDraft{}
)

func remarkPut(d remarkDraft, now time.Time) string {
	remarkMu.Lock()
	defer remarkMu.Unlock()
	d.At = now
	for k, w := range remarkWait {
		if now.Sub(w.At) > remarkTTL || len(remarkWait) >= remarkMax {
			delete(remarkWait, k)
		}
	}
	remarkSeq++
	id := strconv.FormatInt(now.Unix(), 36) + "-" + strconv.Itoa(remarkSeq) // app khởi động lại thì nút cũ không trúng câu mới
	remarkWait[id] = d
	return id
}

// remarkTake: lấy ra và xoá → bấm 2 lần không gửi trùng.
func remarkTake(id string, now time.Time) (remarkDraft, bool) {
	remarkMu.Lock()
	defer remarkMu.Unlock()
	d, ok := remarkWait[id]
	delete(remarkWait, id)
	return d, ok && now.Sub(d.At) <= remarkTTL
}

// remarkSample: ngày đang chạy; đã tổng kết rồi thì lấy ngày gần nhất trong lịch sử. Facts rỗng = chưa có ngày nào.
func remarkSample(cfg Config, d DayStats, now time.Time) remarkDay {
	if len(d.Arrived) > 0 {
		day := dayOf(d, now)
		past := pastTotals(day)
		return remarkDay{day, "hôm nay (tính tới giờ)", summaryFacts(cfg, d, now, past) + remarkMood(day, nil, nil, loadRoster()), recentRemarks(past)}
	}
	past := pastTotals(now.AddDate(0, 0, 1)) // tính cả hôm nay
	if len(past) == 0 {
		return remarkDay{}
	}
	t := past[len(past)-1]
	day, err := time.ParseInLocation("2006-01-02", t.Day, time.Local)
	if err != nil {
		return remarkDay{}
	}
	facts := t.Facts
	if facts == "" { // ngày lưu trước bản 2.77.0
		facts = fmt.Sprintf("Ngày: %s %s\nXe vào kho: %d · Tổng kiện: %d · Cồng kềnh: %d\n", weekdayVi(day), day.Format("02/01/2006"), t.Xe, t.Kien, t.Bulky)
		if y := yesterdayLine(t, day, past[:len(past)-1]); y != "" {
			facts += htmlToPlain(y) + "\n"
		}
		facts += shiftLoadText(cfg, dayShiftLoads(day)) + remarkMood(day, nil, nil, loadRoster())
	}
	return remarkDay{day, "ngày " + day.Format("02/01"), facts, recentRemarks(past)}
}

// shiftLoadText: thuần — tải từng ca đã lưu ("" nếu không có số liệu).
func shiftLoadText(cfg Config, loads map[string]caLoad) string {
	var b strings.Builder
	for _, seg := range surgeSegs(cfg) {
		if l, ok := loads[caKey(seg)]; ok {
			b.WriteString(fmt.Sprintf("- %s: %d xe, %d kiện\n", seg.label(), l.Xe, l.Kien))
		}
	}
	if b.Len() == 0 {
		return ""
	}
	return "Chia theo ca:\n" + b.String()
}

// remarkCard: tin xem thử + nút.
func remarkCard(d remarkDraft, id, note string) (string, map[string]interface{}) {
	text := "💬 <b>Lời bình thử</b> — " + d.Label + ", " + esc(d.Who) + " viết\n\n<i>" + esc(d.Text) + "</i>"
	if d.Why != "" && d.Who != "Gemini" {
		text += "\n\n🔧 <i>Gemini không viết được: " + esc(clip(d.Why, 200)) + "</i>"
	}
	if note == "" && d.Night != "" {
		note = nightNote(d)
	}
	if note != "" {
		text += "\n\n" + note
	}
	if d.Night != "" {
		return strings.Replace(text, "Lời bình thử</b> — "+d.Label, "Lời bình tối nay</b> — duyệt giúp em", 1),
			kb([]btn{{"✅ Dùng câu này", remarkPrefix + "use:" + id}},
				[]btn{{"👍 Giọng này hay", remarkPrefix + "like:" + id}, {"🔄 Câu khác", remarkPrefix + "next:" + id}},
				[]btn{{"❌ Tối nay không kèm", remarkPrefix + "skip:" + id}})
	}
	return text, kb([]btn{{"📤 Gửi vào nhóm", remarkPrefix + "send:" + id}},
		[]btn{{"👍 Giọng này hay", remarkPrefix + "like:" + id}, {"🔄 Câu khác", remarkPrefix + "next:" + id}},
		[]btn{{"❌ Thôi", remarkPrefix + "no:" + id}})
}

// remarkGroupMsg: tin gửi vào nhóm; ngày cũ thì ghi rõ ngày nào.
func remarkGroupMsg(d remarkDraft, now time.Time) string {
	head := ""
	if d.Day.Format("2006-01-02") != now.Format("2006-01-02") {
		head = "<b>Ngày " + d.Day.Format("02/01") + "</b> · "
	}
	return "💬 " + head + "<i>" + esc(d.Text) + "</i>"
}

// remarkTry: viết 1 câu và gửi tin xem thử vào chat riêng.
func remarkTry(cfg Config, t chatTarget, now time.Time) {
	if !cfg.AIEnabled {
		_ = sendTelegramAt(cfg, t, "🤖 Trợ lý AI đang tắt — bật trong /caidat rồi thử lại.", true)
		return
	}
	rd := remarkSample(cfg, loadSeen().Day, now)
	if rd.Facts == "" {
		_ = sendTelegramAt(cfg, t, "💬 Chưa có ngày nào để bình.", true)
		return
	}
	rd.Facts = withDayWx(cfg, rd.Facts, rd.Day, now)
	r, who, why := writeRemark(cfg, rd.Facts, rd.Avoid, now)
	if r == "" {
		msg := "🤕 Chưa viết được lời bình (AI bận hoặc viết chưa đạt). Gõ /loibinh thử lại, xem thêm: /nhatky lời bình"
		if why != "" {
			msg += "\n\n🔧 <i>" + esc(clip(why, 200)) + "</i>"
		}
		_ = sendTelegramAt(cfg, t, msg, true)
		return
	}
	d := remarkDraft{remarkDay: rd, Text: r, Who: who, Why: why}
	text, markup := remarkCard(d, remarkPut(d, now), "")
	p := tgSendParams(t.chat, t.thread, text, true)
	p["reply_markup"] = markup
	if err := tgCall(cfg.TelegramToken, "sendMessage", p); err != nil {
		logf("[ai] Gửi lời bình thử lỗi: %v", err)
	}
}

// remarkCallback: bấm nút dưới tin xem thử. answer phải được gọi đúng 1 lần.
func remarkCallback(cfg Config, cb *tgCallback, answer func(string), now time.Time) {
	chat := rawIDString(cb.Message.Chat.ID)
	if !isOwner(cfg, cb.From) || chat != cfg.TelegramPersonal {
		answer("🔒 Chỉ chủ app dùng được.")
		return
	}
	act, id, _ := strings.Cut(strings.TrimPrefix(cb.Data, remarkPrefix), ":")
	d, ok := remarkTake(id, now)
	if !ok {
		answer(remarkBusy)
		return
	}
	edit := func(text string, markup map[string]interface{}) {
		p := map[string]interface{}{"chat_id": chat, "message_id": cb.Message.MessageID, "text": text, "parse_mode": "HTML"}
		if markup != nil {
			p["reply_markup"] = markup
		}
		if err := tgCall(cfg.TelegramToken, "editMessageText", p); err != nil {
			logf("[ai] Sửa tin lời bình thử lỗi: %v", err)
		}
	}
	again := func(d remarkDraft, note string) { edit(remarkCard(d, remarkPut(d, now), note)) }
	key := dayKey(d.Day)
	if d.Night != "" {
		remarkMu.Lock()
		late := night.Key != key || night.SummaryOK
		remarkMu.Unlock()
		if late { // tổng kết đi rồi → thành câu thường, muốn gửi thì bấm 📤
			d.Night = ""
			if act == "use" || act == "skip" {
				answer("Tổng kết tối nay gửi rồi anh.")
				again(d, "⌛ Tổng kết đã gửi rồi. Muốn nhóm thấy câu này thì bấm 📤.")
				return
			}
		}
	}
	switch act {
	case "use":
		nightSet(key, nightOK, d.Text, d.Avoid)
		answer("Tối nay em dùng câu này")
		again(d, "✅ <b>Đã chọn.</b> Em gửi kèm tổng kết, sau "+d.Night+".")
	case "skip":
		nightSet(key, nightSkip, "", d.Avoid)
		answer("Tối nay không kèm lời bình")
		edit("👌 Tối nay tổng kết không kèm lời bình.", kb([]btn{{"↩️ Vẫn dùng câu đó", remarkPrefix + "use:" + remarkPut(d, now)}}))
	case "send":
		if cfg.TelegramChat == "" {
			answer("Chưa cài nhóm nhận tin.")
			again(d, "⚠️ Chưa cài nhóm nhận tin.")
			return
		}
		msg := remarkGroupMsg(d, now)
		if err := sendTelegramAt(cfg, chatTarget{chat: cfg.TelegramChat, thread: cfg.TelegramThread}, msg, true); err != nil {
			logf("[ai] Gửi lời bình vào nhóm lỗi: %v", err)
			answer("Gửi chưa được, thử lại nha anh.")
			again(d, "⚠️ Gửi vào nhóm chưa được, anh bấm lại giúp em.")
			return
		}
		answer("Đã gửi vào nhóm")
		chatAdd(cfg.TelegramChat, chatLine{Name: "🤖 Bot", Text: htmlToPlain(msg), Bot: true}, now)
		setDayRemark(d.Day, d.Text)
		edit("✅ <b>Đã gửi vào nhóm</b>\n\n<i>"+esc(d.Text)+"</i>", nil)
	case "like":
		editLiked(func(l []string) []string { return addLiked(l, d.Text) })
		answer("Em nhớ giọng này rồi")
		again(d, "👍 <i>Đã giữ làm câu mẫu (xem: /loibinh mau). Vẫn chưa gửi vào nhóm.</i>")
	case "next":
		answer("Em viết câu khác, chờ chút nha…")
		edit("✍️ Em đang viết câu khác…", nil)
		aiWG.Add(1)
		safeGo("viết lời bình khác", func() { // AI có thể mất cả phút → không chặn vòng nghe lệnh
			defer aiWG.Done()
			nd := d
			nd.Avoid = append([]string{d.Text}, d.Avoid...) // câu vừa bỏ → đừng viết lại
			if d.Night != "" {
				nightSet(key, nightWriting, "", nd.Avoid)
			}
			settle := func(x *remarkDraft) { // viết xong mà tổng kết đã đi → thành câu thường
				if x.Night != "" && !nightSet(key, nightWait, x.Text, x.Avoid) {
					x.Night = ""
				}
			}
			r, who, why := writeRemark(cfg, nd.Facts, nd.Avoid, now)
			if r == "" {
				settle(&d)
				again(d, "🤕 Chưa viết được câu khác, em giữ câu này.")
				return
			}
			nd.Text, nd.Who, nd.Why = r, who, why
			settle(&nd)
			again(nd, "")
		})
	default:
		answer("Dạ, em bỏ câu này.")
		edit("👌 Dạ, em không gửi câu này.", nil)
	}
}
