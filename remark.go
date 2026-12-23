package main

// 💬 Lời bình cuối ngày (2.77.0): Gemini viết, nghĩ kỹ và được thử lại; AI khác chỉ thay khi Gemini hỏng hẳn.
// /loibinh (chủ app, chat riêng): viết thử lời bình ngay, không gửi vào nhóm.
// Lõi thuần: remarkMood, specialDay, recentRemarks, remarkPrompt.

import (
	"fmt"
	"strings"
	"time"
)

const remarkAvoid = 5 // nhắc AI mấy lời bình gần nhất để không viết lặp

// specialDay: ngày đáng nhắc trong lời bình ("" nếu ngày thường).
func specialDay(d time.Time) string {
	switch d.Format("02/01") {
	case "24/12":
		return "đêm Noel"
	case "25/12":
		return "Noel"
	case "31/12":
		return "ngày cuối cùng của năm"
	case "01/01":
		return "ngày đầu năm mới"
	case "30/04":
		return "lễ 30/4"
	case "01/05":
		return "lễ 1/5"
	case "02/09":
		return "lễ Quốc khánh"
	}
	return ""
}

// remarkMood: thuần — bối cảnh ngoài số xe: ngày đặc biệt, ngày mai, nhóm trực, hàng tồn so với hôm qua.
func remarkMood(day time.Time, bl, prev *blTotals, r roster) string {
	var b strings.Builder
	next := day.AddDate(0, 0, 1)
	if s := specialDay(day); s != "" {
		b.WriteString("Hôm nay là " + s + "\n")
	}
	b.WriteString("Ngày mai: " + weekdayVi(next))
	if s := specialDay(next); s != "" {
		b.WriteString(", " + s)
	}
	b.WriteString("\n")
	if r.ready() {
		b.WriteString(fmt.Sprintf("Nhóm trực hôm nay: nhóm %d · mai: nhóm %d\n", r.groupOn(day), r.groupOn(next)))
	}
	if bl != nil && prev != nil {
		b.WriteString("Hàng chờ giao trong kho so với hôm qua: " + moreLess(bl.Deliver-prev.Deliver, prev.Deliver) + "\n")
	}
	return b.String()
}

// moreLess: lệch dưới 5% coi như nhau.
func moreLess(diff, base int) string {
	switch {
	case base <= 0 || diff*diff*400 < base*base:
		return "gần như nhau"
	case diff > 0:
		return "nhiều hơn"
	}
	return "vơi bớt"
}

func recentRemarks(past []dayTotals) []string {
	var out []string
	for i := len(past) - 1; i >= 0 && len(out) < remarkAvoid; i-- {
		if past[i].Remark != "" {
			out = append(out, past[i].Remark)
		}
	}
	return out
}

func remarkPrompt(facts string, avoid []string) string {
	p := "[HÔM NAY Ở KHO — bảng số đã hiện ngay phía trên lời bình, anh em đọc rồi]\n" + facts +
		"\nViết lời bình cuối ngày, 2 câu, tổng cộng 20–40 chữ.\n" +
		"CÓ HỒN là: đọc lên nghe được giọng một người đã đứng ở kho cả ngày, không phải máy đọc số. " +
		"Câu đầu: MỘT nhận xét riêng của hôm nay, có thái độ — thấy thương, thấy nhẹ người, ngạc nhiên, hay trêu nhẹ cả nhóm. " +
		"Nói NHỊP của ngày (sáng dồn chiều thưa, cả ngày êm rồi tối ập về, hàng kềnh đi đâu cũng vướng…) thay vì đọc số. " +
		"Câu sau: một câu chốt đời thường, ấm hoặc hóm, tự nhiên như nhắn trong nhóm lúc sắp về.\n" +
		"Trước khi trả lời, nghĩ thầm 4 câu theo 4 hướng khác nhau (thương, hóm, nhẹ nhõm, ngó sang ngày mai), chọn câu nghe thật nhất; chỉ xuất ra câu đã chọn.\n" +
		"Kho ở Huế: được pha một hai chữ Huế (chừ, hí, chi, bữa ni) khi thật tự nhiên, không ép.\n" +
		"Học GIỌNG của mấy câu này (của ngày khác — không chép ý, không chép chữ):\n" +
		"- Cả ngày thong thả, ai dè tối xe về một lượt. Thôi xong rồi, về ăn miếng cơm nóng đã anh em.\n" +
		"- Bao thì ít mà kềnh thì nhiều, mai ai đi chậm một nhịp em cũng hiểu.\n" +
		"- Lâu lắm mới có bữa vắng xe như ri, cứ tận hưởng đi hí. Mai đầu tuần em báo xe tới tấp cho coi.\n" +
		"SỰ THẬT: chỉ dựa vào dữ kiện ở trên, không thêm số hay sự việc không có ở trên, không bịa ai nói gì làm gì. KHÔNG nhắc chuyện bàn giao nhanh hay chậm. Nhắc tối đa 1 con số, tốt nhất là không nhắc số nào.\n" +
		"KHÔNG: câu dùng ngày nào cũng được («cảm ơn anh em đã vất vả», «chúc ngủ ngon», «cố gắng lên», «một ngày tuyệt vời», «chịu tải nặng», «nghỉ ngơi nhé»); " +
		"tả không gian, ánh đèn, hơi thở; văn thơ; giọng quảng cáo hay giọng sếp; chê trách hay nêu tên cá nhân; " +
		"mở đầu bằng \"Dạ\" hay \"Hôm nay\"; ngoặc kép, **, gạch đầu dòng, viết tắt tiếng Anh; quá một biểu tượng cảm xúc."
	if len(avoid) > 0 {
		p += "\nMẤY BỮA TRƯỚC EM ĐÃ VIẾT (viết khác hẳn: khác cách mở đầu, khác câu chốt):\n- " + strings.Join(avoid, "\n- ")
	}
	return p
}

func summaryRemark(cfg Config, facts string, avoid []string, now time.Time) string {
	r, _ := writeRemark(cfg, facts, avoid, now)
	return r
}

// writeRemark: lời bình + tên AI đã viết ("" nếu không viết được).
func writeRemark(cfg Config, facts string, avoid []string, now time.Time) (string, string) {
	sys := tonePrompt(cfg) + "\n\nBạn là một người trong nhóm kho GHN ở Huế, đứng cùng anh em cả ngày, tinh ý, thương anh em và có duyên. " +
		"Nhiệm vụ lúc này: viết lời bình cuối ngày gửi vào nhóm. Quy tắc trong yêu cầu bên dưới quan trọng hơn phần giọng điệu ở trên."
	prompt := remarkPrompt(facts, avoid)
	for try := 0; try < remarkTries; try++ {
		ans, who, err := aiAnswer(cfg, aiRequest{System: sys, Prompt: prompt, MaxToken: 400, Usage: &aiUsage{}, Patient: true}, "", "", now)
		if err != nil {
			logf("[ai] Lời bình tổng kết lỗi: %v", err)
			return "", ""
		}
		ans = cleanRemark(ans)
		if remarkOK(ans) {
			logf("[ai] %s viết lời bình tổng kết (%d ký tự)", who, len(ans))
			return clip(ans, 400), who
		}
		logf("[ai] Lời bình tổng kết chưa đạt (%q) → viết lại", clip(ans, 80))
		prompt += "\nLần trước bạn viết chưa đạt (liệt kê số, viết tắt hoặc dùng câu sáo rỗng). Viết lại theo đúng yêu cầu."
	}
	return "", ""
}

// remarkSample: dữ kiện để viết thử — ngày đang chạy; đã tổng kết rồi thì lấy ngày gần nhất trong lịch sử.
func remarkSample(cfg Config, d DayStats, now time.Time) (label, facts string, avoid []string) {
	if len(d.Arrived) > 0 {
		day := dayOf(d, now)
		past := pastTotals(day)
		return "hôm nay (tính tới giờ)", summaryFacts(cfg, d, now, past) + remarkMood(day, nil, nil, loadRoster()), recentRemarks(past)
	}
	past := pastTotals(now.AddDate(0, 0, 1)) // tính cả hôm nay
	if len(past) == 0 {
		return "", "", nil
	}
	t := past[len(past)-1]
	day, err := time.ParseInLocation("2006-01-02", t.Day, time.Local)
	if err != nil {
		return "", "", nil
	}
	facts = t.Facts
	if facts == "" { // ngày lưu trước bản 2.77.0
		facts = fmt.Sprintf("Ngày: %s %s\nXe vào kho: %d · Tổng kiện: %d · Cồng kềnh: %d\n", weekdayVi(day), day.Format("02/01/2006"), t.Xe, t.Kien, t.Bulky)
		if y := yesterdayLine(t, day, past[:len(past)-1]); y != "" {
			facts += htmlToPlain(y) + "\n"
		}
		facts += remarkMood(day, nil, nil, loadRoster())
	}
	return "ngày " + day.Format("02/01"), facts, recentRemarks(past)
}

// remarkCommand: /loibinh — viết thử, chỉ trả lời trong chat riêng của chủ app.
func remarkCommand(cfg Config, now time.Time) string {
	if !cfg.AIEnabled {
		return "🤖 Trợ lý AI đang tắt — bật trong /caidat rồi thử lại."
	}
	label, facts, avoid := remarkSample(cfg, loadSeen().Day, now)
	if facts == "" {
		return "💬 Chưa có ngày nào để bình."
	}
	r, who := writeRemark(cfg, facts, avoid, now)
	if r == "" {
		return "🤕 Chưa viết được lời bình (AI bận hoặc viết chưa đạt). Xem lý do: /nhatky lời bình"
	}
	return "💬 <b>Lời bình thử</b> — " + label + ", " + esc(who) + " viết\n\n<i>" + esc(r) + "</i>\n\nGõ /loibinh lần nữa để xem câu khác. Không gửi vào nhóm."
}
