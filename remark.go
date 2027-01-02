package main

// 💬 Lời bình cuối ngày (2.77.0): Gemini viết, nghĩ kỹ và được thử lại; AI khác chỉ thay khi Gemini hỏng hẳn.
// /loibinh (viết thử, chọn câu, gửi nhóm): remark_try.go · thời tiết trong ngày: remark_wx.go.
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

// Mỗi tối đổi cách mở và cách chốt (2.149.4): trước đây khuôn cố định «nhận xét + câu chốt lúc sắp về» nên tối nào
// cũng ra kiểu «hàng kềnh… thôi về ăn gì nóng». Số cách mở và cách chốt nguyên tố cùng nhau: 28 tối mới lặp 1 cặp.
var (
	remarkOpens = []string{
		"Mở đầu bằng chuyện LẠ NHẤT của hôm nay so với mọi bữa, nói thẳng vào.",
		"Mở đầu bằng một tiếng cảm thán ngắn kiểu người Huế (Chà, Ủa, Rứa là) rồi vào chuyện.",
		"Mở đầu với chủ ngữ là cả nhóm hoặc anh em, nói hôm nay cả nhóm đã trải qua chuyện gì.",
		"Mở đầu bằng thời điểm đáng nhớ nhất trong ngày (ca nào, lúc nào) nếu dữ kiện có chia theo ca; không có thì mở bằng cảm giác chung của cả ngày.",
	}
	remarkCloses = []string{
		"Chốt bằng một câu ngó sang ngày mai (chưa biết nặng nhẹ, cứ để mai tính), không chúc nghỉ.",
		"Chốt bằng một câu trêu nhẹ cả nhóm, không nhắm vào ai.",
		"Chốt bằng một câu hỏi vui ném cho cả nhóm.",
		"Chốt bằng một lời ghi nhận cụ thể cho việc khó nhất trong dữ kiện hôm nay.",
		"Chốt bằng chuyện đời thường lúc tan ca.",
		"Chỉ viết MỘT câu dài vừa phải, gói cả nhận xét lẫn thái độ, không có câu chốt riêng.",
		"Chốt bằng một nhận xét tỉnh queo, nói ít mà buồn cười.",
	}
)

// remarkFrame: thuần — cách mở và cách chốt của lượt viết này. turn đổi theo ngày và theo số câu đã bỏ.
func remarkFrame(turn int) (open, closing string) {
	turn = max(turn, 0)
	return remarkOpens[turn%len(remarkOpens)], remarkCloses[turn%len(remarkCloses)]
}

// remarkThemes: ý hay bị lặp → lời dặn khi ý đó vừa được dùng.
var remarkThemes = []struct {
	words []string // đã bỏ dấu
	ban   string
}{
	{[]string{"com nong", "chao", " hup ", "an mieng", "bua toi", "an com", "bat bun", "ve nha"}, "chuyện ăn uống hay về nhà ăn gì"},
	{[]string{"kenh"}, "lấy hàng cồng kềnh làm ý chính (dữ kiện còn chuyện khác: số xe, nhịp các ca, so với hôm qua, ngày trong tuần, thời tiết)"},
	{[]string{"mot luot", "ap ve", "don ve", "don dap"}, "chuyện xe về dồn một lượt"},
}

// remarkWorn: thuần — các ý vừa dùng ở câu gần nhất, hoặc đã dùng từ 2 lần trong mấy câu gần đây.
func remarkWorn(avoid []string) (out []string) {
	for _, th := range remarkThemes {
		n, latest := 0, false
		for i, a := range avoid {
			if hasAnyFold(" "+foldVi(a)+" ", th.words...) {
				n++
				latest = latest || i == 0
			}
		}
		if latest || n >= 2 {
			out = append(out, th.ban)
		}
	}
	return out
}

func remarkPrompt(facts string, avoid, samples []string, turn int) string {
	open, closing := remarkFrame(turn)
	p := "[HÔM NAY Ở KHO — bảng số đã hiện ngay phía trên lời bình, anh em đọc rồi]\n" + facts +
		"\nViết lời bình cuối ngày, 1–2 câu, tổng cộng 20–40 chữ.\n" +
		"CÓ HỒN là: đọc lên nghe được giọng một người đã đứng ở kho cả ngày, không phải máy đọc số. " +
		"Câu đầu: MỘT nhận xét riêng của hôm nay, có thái độ — thấy thương, thấy nhẹ người, ngạc nhiên, hay trêu nhẹ cả nhóm. " +
		"Nói NHỊP của ngày (sáng dồn chiều thưa, cả ngày êm rồi tối ập về, hàng kềnh đi đâu cũng vướng…) thay vì đọc số. " +
		"CÁCH VIẾT TỐI NAY (mỗi tối một kiểu, làm đúng kiểu này): " + open + " " + closing + "\n" +
		"Trước khi trả lời, nghĩ thầm 4 câu theo 4 hướng khác nhau (thương, hóm, nhẹ nhõm, ngó sang ngày mai), chọn câu nghe thật nhất; chỉ xuất ra câu đã chọn.\n" +
		"Kho ở Huế: được pha một hai chữ Huế (chừ, hí, chi, bữa ni) khi thật tự nhiên, không ép. «chừ» nghĩa là «bây giờ», đặt đầu câu hoặc trước động từ (chừ về thôi); không để cuối câu («mỏi rồi chừ» là sai).\n" +
		"Học GIỌNG của mấy câu này (của ngày khác — không chép ý, không chép chữ):\n" +
		"- " + strings.Join(samples, "\n- ") + "\n" +
		"THỜI TIẾT (nếu có ở trên) chỉ nhắc khi ăn nhập với chuyện trong ngày (mưa mà xe vẫn dồn, trời khô ráo nên đỡ cực); không thì bỏ qua, không đọc nhiệt độ.\n" +
		"VIẾT CÂU TRỌN VẸN, có chủ ngữ vị ngữ như đang nói chuyện; không viết kiểu điện tín («Sáng dồn, tối ập. Ăn cơm nhé.» là KHÔNG ĐẠT).\n" +
		"SỰ THẬT: không có phần chia theo ca thì không nói buổi nào dồn, buổi nào thưa; mai anh em vẫn đi làm, đừng chúc nghỉ. Chỉ dựa vào dữ kiện ở trên, không thêm số hay sự việc không có ở trên, không bịa ai nói gì làm gì. KHÔNG nhắc chuyện bàn giao nhanh hay chậm. Nhắc tối đa 1 con số, tốt nhất là không nhắc số nào.\n" +
		"KHÔNG: câu dùng ngày nào cũng được («cảm ơn anh em đã vất vả», «chúc ngủ ngon», «cố gắng lên», «một ngày tuyệt vời», «chịu tải nặng», «nghỉ ngơi nhé»); " +
		"tả không gian, ánh đèn, hơi thở; văn thơ; giọng quảng cáo hay giọng sếp; chê trách hay nêu tên cá nhân; " +
		"mở đầu bằng \"Dạ\" hay \"Hôm nay\"; ngoặc kép, **, gạch đầu dòng, viết tắt tiếng Anh; quá một biểu tượng cảm xúc."
	if len(avoid) > 0 {
		p += "\nMẤY BỮA TRƯỚC EM ĐÃ VIẾT (viết khác hẳn: khác ý chính, khác cách mở đầu, khác câu chốt, không dùng lại hình ảnh nào trong đó):\n- " + strings.Join(avoid, "\n- ")
	}
	if worn := remarkWorn(avoid); len(worn) > 0 {
		p += "\nÝ ĐÃ DÙNG NHIỀU MẤY BỮA NAY, lần này KHÔNG dùng: " + strings.Join(worn, "; ") + "."
	}
	return p
}

func summaryRemark(cfg Config, facts string, avoid []string, now time.Time) string {
	r, _, _ := writeRemark(cfg, facts, avoid, now)
	return r
}

// writeRemark: lời bình + tên AI đã viết ("" nếu không viết được) + lý do Gemini không viết được (nếu có).
func writeRemark(cfg Config, facts string, avoid []string, now time.Time) (text, who, why string) {
	sys := tonePrompt(cfg) + "\n\nBạn là một người trong nhóm kho GHN ở Huế, đứng cùng anh em cả ngày, tinh ý, thương anh em và có duyên. " +
		"Nhiệm vụ lúc này: viết lời bình cuối ngày gửi vào nhóm. Quy tắc trong yêu cầu bên dưới quan trọng hơn phần giọng điệu ở trên."
	turn := now.YearDay() + len(avoid) // đổi theo ngày; bấm «Câu khác» thì avoid dài thêm 1 → đổi kiểu
	prompt := remarkPrompt(facts, avoid, remarkSamples(loadLiked(), turn), turn)
	patient := true
	for try := 0; try < remarkTries; try++ {
		var diag []string
		ans, by, err := aiAnswer(cfg, aiRequest{System: sys, Prompt: prompt, MaxToken: 400, Usage: &aiUsage{}, Patient: patient, Diag: &diag}, "", "", now)
		if why == "" && by != "Gemini" {
			why = strings.Join(diag, " · ")
		}
		patient = by == "Gemini" // Gemini vừa hỏng → các lượt viết lại không bắt chờ nó nữa
		if err != nil {
			logf("[ai] Lời bình tổng kết lỗi: %v", err)
			return "", "", why
		}
		ans = cleanRemark(ans)
		if remarkOK(ans) {
			logf("[ai] %s viết lời bình tổng kết (%d ký tự)", by, len(ans))
			return clip(ans, 400), by, why
		}
		logf("[ai] Lời bình tổng kết của %s chưa đạt (%q) → viết lại", by, clip(ans, 80))
		prompt += "\nLần trước bạn viết chưa đạt («" + clip(ans, 120) + "»): cụt quá, liệt kê số, viết tắt hoặc dùng câu sáo rỗng. Viết lại 1–2 câu trọn vẹn, 20–40 chữ."
	}
	return "", "", why
}
