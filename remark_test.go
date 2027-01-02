package main

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestRemarkMood(t *testing.T) {
	day := time.Date(2026, 12, 23, 21, 0, 0, 0, time.Local)
	m := remarkMood(day, &blTotals{Deliver: 923}, &blTotals{Deliver: 914}, roster{})
	for _, w := range []string{"Ngày mai: ", "đêm Noel", "so với hôm qua: gần như nhau"} {
		if !strings.Contains(m, w) {
			t.Errorf("thiếu %q:\n%s", w, m)
		}
	}
	if strings.Contains(m, "Nhóm trực") || strings.Contains(m, "923") {
		t.Errorf("chưa khai lịch trực thì không nhắc; không đưa số tồn:\n%s", m)
	}
	if moreLess(100, 500) != "nhiều hơn" || moreLess(-100, 500) != "vơi bớt" || moreLess(5, 0) != "gần như nhau" {
		t.Error("moreLess")
	}
	if specialDay(day) != "" || specialDay(day.AddDate(0, 0, 8)) != "ngày cuối cùng của năm" {
		t.Error("specialDay")
	}
}

func TestRecentRemarksInPrompt(t *testing.T) {
	past := []dayTotals{{Remark: "cũ nhất"}, {}, {Remark: "b"}, {Remark: "c"}, {Remark: "d"}, {Remark: "e"}, {Remark: "mới nhất"}}
	r := recentRemarks(past)
	if len(r) != remarkAvoid || r[0] != "mới nhất" {
		t.Fatal(r)
	}
	if p := remarkPrompt("X", r, remarkSamples(nil, 0), 0); !strings.Contains(p, "- mới nhất") || strings.Contains(p, "cũ nhất") {
		t.Error("nhắc đúng mấy câu gần nhất")
	}
	if strings.Contains(remarkPrompt("X", nil, remarkSamples(nil, 0), 0), "MẤY BỮA TRƯỚC") {
		t.Error("chưa có câu cũ thì không nhắc")
	}
	// câu mẫu phải tự qua được bộ lọc
	for _, l := range strings.Split(remarkPrompt("X", nil, remarkSamples(nil, 0), 0), "\n") {
		if strings.HasPrefix(l, "- ") && !remarkOK(cleanRemark(l[2:])) {
			t.Errorf("câu mẫu không đạt: %s", l)
		}
	}
}

func TestRemarkUsesGeminiEvenWhenMarkedBad(t *testing.T) {
	f, cfg := setupAI(t)
	cfg.GeminiKey, _ = sealSecret("AIzaGEMINI-test-key-1234567890")
	cfg.ClaudeKey, _ = sealSecret("sk-ant-CLAUDE-test-key-1234567890")
	cfg.GeminiModel = "gemini-3.8-flash"
	f.gemText = remarkGood
	aiMarkBad("gemini", time.Now()) // vừa lỗi tạm lúc chat
	r, who, _ := writeRemark(cfg, "Xe vào kho: 4", nil, time.Now())
	if who != "Gemini" || r == "" || f.gemini != 1 || f.claude != 0 {
		t.Fatalf("lời bình phải do Gemini viết: who=%q r=%q gemini=%d claude=%d", who, r, f.gemini, f.claude)
	}
	if !strings.Contains(f.lastGem, `"thinkingLevel":"medium"`) {
		t.Error("lời bình được nghĩ kỹ hơn:", clip(f.lastGem, 200))
	}
	// Gemini hỏng hẳn → AI khác thay
	cfg.GeminiKey, _ = sealSecret("AIzaSAI-KEY-000000000000000000")
	if _, who, why := writeRemark(cfg, "Xe vào kho: 4", nil, time.Now()); who == "Gemini" || f.claude == 0 || !strings.Contains(why, "Gemini lỗi") {
		t.Errorf("Gemini hỏng thì hỏi AI khác: %q claude=%d", who, f.claude)
	}
}

func TestRemarkSample(t *testing.T) {
	defer botTestDir(t)()
	now := time.Date(2026, 12, 23, 21, 40, 0, 0, time.Local)
	if remarkSample(Config{}, DayStats{}, now).Facts != "" {
		t.Error("chưa có ngày nào")
	}
	recordDay(now.AddDate(0, 0, -1), dayTotals{Xe: 3, Kien: 389, Remark: "câu hôm qua"})
	recordDay(now, dayTotals{Xe: 4, Kien: 571, Bulky: 500}) // lưu bởi bản cũ: không có Facts
	r := remarkSample(Config{}, DayStats{}, now)
	if r.Label != "ngày 23/12" || !strings.Contains(r.Facts, "Tổng kiện: 571") || !strings.Contains(r.Facts, "đêm Noel") || len(r.Avoid) != 1 {
		t.Errorf("sau tổng kết: %+v", r)
	}
	recordDay(now, dayTotals{Xe: 4, Kien: 571, Facts: "DỮ KIỆN LƯU"})
	if f := remarkSample(Config{}, DayStats{}, now).Facts; f != "DỮ KIỆN LƯU" {
		t.Error("dùng lại dữ kiện đã lưu:", f)
	}
	d := DayStats{From: now.UnixMilli(), Arrived: map[string]int{"E1": 50}}
	if l := remarkSample(Config{}, d, now).Label; !strings.Contains(l, "hôm nay") {
		t.Error("đang trong ngày thì bình ngày đang chạy:", l)
	}
}

func TestDayWxText(t *testing.T) {
	day := time.Date(2026, 12, 23, 0, 0, 0, 0, time.Local)
	mk := func(rain map[int]float64, temp float64) []hourWx {
		var h []hourWx
		for i := 0; i < 24; i++ {
			h = append(h, hourWx{At: day.Add(time.Duration(i) * time.Hour), Temp: temp + float64(i%3), Rain: rain[i]})
		}
		return h
	}
	end := day.Add(21 * time.Hour)
	for _, c := range []struct {
		rain map[int]float64
		temp float64
		want string
	}{
		{nil, 22, "22–24°C, khô ráo"},
		{map[int]float64{2: 9}, 22, "22–24°C, khô ráo"}, // mưa lúc 2h đêm: kho chưa làm
		{map[int]float64{19: 5}, 14, "14–16°C, trời lạnh, mưa to buổi tối"},
		{map[int]float64{6: 0.6, 7: 0.6, 12: 3}, 33, "33–35°C, nắng nóng, mưa nhẹ buổi sáng, mưa to buổi trưa chiều"},
	} {
		if g := dayWxText(mk(c.rain, c.temp), end); g != c.want {
			t.Errorf("dayWxText = %q, muốn %q", g, c.want)
		}
	}
	if g := dayWxText(mk(map[int]float64{19: 5}, 22), day.Add(12*time.Hour)); strings.Contains(g, "tối") {
		t.Error("giờ chưa tới thì không tính:", g)
	}
	if dayWxText(nil, end) != "" {
		t.Error("không có số liệu")
	}
}

func TestWithDayWx(t *testing.T) {
	old := dayWxFetch
	defer func() { dayWxFetch, dayWxKey = old, "" }()
	dayWxKey = ""
	n := 0
	day := time.Date(2026, 12, 23, 12, 0, 0, 0, time.Local)
	dayWxFetch = func(Config, time.Time) []hourWx { n++; return []hourWx{{At: day, Temp: 20, Rain: 3}} }
	now := day.Add(9 * time.Hour)
	f := withDayWx(Config{}, "Xe: 4\n", day, now)
	if f != "Xe: 4\nThời tiết trong ngày: 20–20°C, mưa to buổi trưa chiều\n" {
		t.Errorf("%q", f)
	}
	if withDayWx(Config{}, f, day, now) != f || withDayWx(Config{}, "Xe: 5", day, now) == "Xe: 5" || n != 1 {
		t.Error("đã có thì không thêm; gọi mạng 1 lần rồi nhớ:", n)
	}
	dayWxKey = ""
	dayWxFetch = func(Config, time.Time) []hourWx { return nil }
	if withDayWx(Config{}, "Xe: 4", day, now) != "Xe: 4" {
		t.Error("lỗi mạng → giữ nguyên")
	}
}

func TestRemarkButtons(t *testing.T) {
	f, cfg := setupAI(t)
	cfg.GeminiKey, _ = sealSecret("AIzaGEMINI-test-key-1234567890")
	cfg.GeminiModel = "gemini-3.8-flash"
	f.gemText = remarkGood
	now := time.Now()
	recordDay(now, dayTotals{Xe: 4, Kien: 571})
	d := remarkDraft{remarkDay: remarkDay{Day: now, Label: "hôm nay", Facts: "Xe: 4"}, Text: "Câu <thử> nè", Who: "Gemini"}
	press := func(uid, chat, data string) string {
		toast := ""
		remarkCallback(cfg, &tgCallback{From: &tgUser{ID: json.RawMessage(uid)}, Data: data,
			Message: &tgIncoming{MessageID: 7, Chat: tgChat{ID: json.RawMessage(chat)}}}, func(s string) { toast = s }, now)
		return toast
	}
	sent := func() int { f.mu.Lock(); defer f.mu.Unlock(); return len(f.sent) }
	id := remarkPut(d, now)
	if s := press("77", "42", remarkPrefix+"send:"+id); !strings.Contains(s, "Chỉ chủ app") || sent() != 0 {
		t.Fatal("người khác không gửi được:", s)
	}
	if s := press("42", "-100", remarkPrefix+"send:"+id); !strings.Contains(s, "Chỉ chủ app") || sent() != 0 {
		t.Fatal("bấm trong nhóm không được:", s)
	}
	if s := press("42", "42", remarkPrefix+"send:"+id); s != "Đã gửi vào nhóm" || sent() != 1 || f.sent[0] != "💬 <i>Câu &lt;thử&gt; nè</i>" {
		t.Fatalf("chủ app gửi: %q %v", s, f.sent)
	}
	if s := press("42", "42", remarkPrefix+"send:"+id); s != remarkBusy || sent() != 1 {
		t.Fatal("bấm 2 lần không gửi trùng:", s)
	}
	if x, _ := dayTotalOf(now); x.Remark != d.Text || x.Kien != 571 {
		t.Errorf("nhớ câu đã gửi, không mất số liệu: %+v", x)
	}
	// 👍 giữ làm mẫu: không gửi nhóm, tin vẫn còn nút, câu mẫu tới tay AI
	id = remarkPut(d, now)
	if s := press("42", "42", remarkPrefix+"like:"+id); s != "Em nhớ giọng này rồi" || sent() != 1 || len(loadLiked()) != 1 || loadLiked()[0] != d.Text {
		t.Fatalf("👍: %q %v", s, loadLiked())
	}
	if !strings.Contains(remarkPrompt("X", nil, remarkSamples(loadLiked(), 0), 0), "- "+d.Text) {
		t.Error("câu đã thích phải là câu mẫu")
	}
	remarkMu.Lock()
	remarkWait = map[string]remarkDraft{}
	remarkMu.Unlock()
	// 🔄 câu khác: AI được dặn tránh câu vừa bỏ, không gửi nhóm
	id = remarkPut(d, now)
	press("42", "42", remarkPrefix+"next:"+id)
	waitFor(t, f, func() bool { return strings.Contains(f.lastGem, "Câu \\u003cthử\\u003e nè") })
	for i := 0; i < 200; i++ {
		remarkMu.Lock()
		n := len(remarkWait)
		remarkMu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if sent() != 1 {
		t.Error("câu khác không được tự gửi vào nhóm")
	}
	if g := remarkGroupMsg(d, now.AddDate(0, 0, 1)); !strings.Contains(g, "<b>Ngày "+now.Format("02/01")) {
		t.Error("gửi câu của ngày cũ phải ghi ngày:", g)
	}
}

const remarkGood = "Cả ngày thong thả, ai dè tối xe về một lượt. Thôi xong rồi, về ăn miếng cơm nóng đã anh em."

func TestRemarkRejectsTelegram(t *testing.T) {
	for _, bad := range []string{"Sáng dồn, tối ập, kềnh vướng. Ăn cơm nhé.", "Sáng thong, tối kềnh dồn. Về ăn nhé 🥰", "Chiều dồn, tối xe vội. Mai nghỉ nhé 😊",
		"Tối nay xe về dồn dập một lượt mà anh em xử gọn hết, mai nghỉ cho khoẻ nha."} {
		if remarkOK(bad) {
			t.Errorf("phải bị loại: %q", bad)
		}
	}
	if !remarkOK(remarkGood) {
		t.Error("câu trọn vẹn phải đạt")
	}
}

// Gemini quá tải: lần đầu nghĩ kỹ, các lần sau nghĩ ít; vẫn hỏng thì báo lý do trên tin xem thử
func TestRemarkGeminiOverloaded(t *testing.T) {
	f, cfg := setupAI(t)
	cfg.GeminiKey, _ = sealSecret("AIzaGEMINI-test-key-1234567890")
	cfg.GeminiModel = "gemini-3.8-flash"
	f.gemCode = 503
	r, _, why := writeRemark(cfg, "Xe: 4", nil, time.Now())
	if r != "" || !strings.Contains(why, "Gemini lỗi") || !strings.Contains(why, "503") {
		t.Fatalf("r=%q why=%q", r, why)
	}
	if !strings.Contains(f.lastGem, `"thinkingLevel":"low"`) || f.gemini < 3 {
		t.Errorf("thử lại phải nghĩ ít, có model dự phòng: %d lần", f.gemini)
	}
	card, _ := remarkCard(remarkDraft{Text: "x", Who: "Groq", Why: why}, "1", "")
	if !strings.Contains(card, "Gemini không viết được") {
		t.Error(card)
	}
	if card, _ := remarkCard(remarkDraft{Text: "x", Who: "Gemini", Why: why}, "1", ""); strings.Contains(card, "không viết được") {
		t.Error("Gemini viết được thì không ghi lý do")
	}
}

func TestShiftLoadText(t *testing.T) {
	cfg := Config{Shifts: "05:00-08:00,11:00-14:00,18:00-21:00"}
	g := shiftLoadText(cfg, map[string]caLoad{"300": {Xe: 1, Kien: 233}, "1080": {Xe: 2, Kien: 232}})
	if g != "Chia theo ca:\n- ca 1 (05:00–08:00): 1 xe, 233 kiện\n- ca 3 (18:00–21:00): 2 xe, 232 kiện\n" {
		t.Errorf("%q", g)
	}
	if shiftLoadText(cfg, nil) != "" {
		t.Error("không có số liệu")
	}
}

func TestLiked(t *testing.T) {
	defer botTestDir(t)()
	var l []string
	for i := 0; i < likedMax+2; i++ {
		l = addLiked(l, "câu "+strconv.Itoa(i))
	}
	if l = addLiked(l, "câu 5"); len(l) != likedMax || l[0] != "câu 5" || l[1] != "câu 7" {
		t.Fatal("mới nhất lên đầu, không trùng, giữ có hạn:", l)
	}
	if s := remarkSamples([]string{"a"}, 0); len(s) != remarkSampleN || s[0] != "a" || s[1] != remarkDefaults[0] {
		t.Error("thiếu thì bù câu viết sẵn:", s)
	}
	if s := remarkSamples(l, 0); len(s) != remarkSampleN || s[0] != l[0] {
		t.Error("đủ rồi thì chỉ dùng câu đã thích:", s)
	}
	if a, b := remarkSamples(l, 0), remarkSamples(l, 1); a[0] == b[0] || remarkSamples(nil, 0)[0] == remarkSamples(nil, 1)[0] {
		t.Error("mỗi lượt phải xoay sang câu mẫu khác")
	}
	for turn := -1; turn < 2*len(remarkDefaults); turn++ {
		s := remarkSamples(nil, turn)
		if len(s) != remarkSampleN || s[0] == s[1] || s[1] == s[2] || s[0] == s[2] {
			t.Error("câu mẫu trùng hoặc thiếu:", turn, s)
		}
	}
	for _, d := range remarkDefaults { // câu viết sẵn phải tự qua được bộ lọc
		if !remarkOK(cleanRemark(d)) {
			t.Error("câu viết sẵn không đạt:", d)
		}
	}
	editLiked(func([]string) []string { return []string{"một", "hai", "ba"} })
	if r, ok := likedCommand([]string{"mẫu"}); !ok || !strings.Contains(r, "2. <i>hai</i>") {
		t.Error(r)
	}
	if r, _ := likedCommand([]string{"boqua", "2"}); !strings.Contains(r, "hai") || strings.Join(loadLiked(), ",") != "một,ba" {
		t.Error(r, loadLiked())
	}
	if r, _ := likedCommand([]string{"boqua", "9"}); !strings.Contains(r, "Không có câu") || len(loadLiked()) != 2 {
		t.Error(r)
	}
	if _, ok := likedCommand(nil); ok {
		t.Error("/loibinh trơn → viết thử")
	}
}

func TestRemarkNoDaNoChu(t *testing.T) {
	for in, want := range map[string]string{
		"Dạ năm trăm cái kiện cồng kềnh": "Năm trăm cái kiện cồng kềnh",
		"Dạ, bữa ni xe dồn":              "Bữa ni xe dồn",
		"Dạo này xe đông":                "Dạo này xe đông",
	} {
		if g := cleanRemark(in); g != want {
			t.Errorf("cleanRemark(%q) = %q", in, g)
		}
	}
	if remarkOK("Năm trăm cái kiện cồng kềnh bủa vây thế này thì tối nay anh em mỏi nhừ tay chân rồi chừ.") {
		t.Error("«rồi chừ» phải viết lại")
	}
	if !remarkOK("Kềnh về cả đống mà cũng xong hết, chừ về làm tô bún bò cho lại sức nha anh em.") {
		t.Error("«chừ về» đúng thì phải đạt")
	}
}

// Mỗi tối một kiểu mở và chốt; ý vừa dùng thì dặn tránh.
func TestRemarkVaries(t *testing.T) {
	seen := map[string]bool{}
	for turn := 0; turn < len(remarkOpens)*len(remarkCloses); turn++ {
		o, c := remarkFrame(turn)
		if !strings.Contains(remarkPrompt("X", nil, remarkSamples(nil, turn), turn), o+" "+c) {
			t.Fatal("lời nhờ AI thiếu kiểu viết của lượt", turn)
		}
		seen[o+c] = true
	}
	if len(seen) != len(remarkOpens)*len(remarkCloses) {
		t.Errorf("chỉ có %d cặp mở–chốt khác nhau", len(seen))
	}
	if o1, c1 := remarkFrame(5); func() bool { o2, c2 := remarkFrame(6); return o1 == o2 || c1 == c2 }() {
		t.Error("2 lượt liền nhau phải khác cả cách mở lẫn cách chốt")
	}
	if o, _ := remarkFrame(-3); o != remarkOpens[0] {
		t.Error("số âm không được làm hỏng")
	}
	last := "Đám hàng cồng kềnh chiếm gần hết chỗ. Thôi dọn dẹp rồi về nhà húp bát cháo nóng nha anh em."
	worn := strings.Join(remarkWorn([]string{last}), "|")
	if !strings.Contains(worn, "ăn uống") || !strings.Contains(worn, "cồng kềnh") || strings.Contains(worn, "dồn một lượt") {
		t.Error("câu gần nhất:", worn)
	}
	old := []string{"Bữa ni êm ru.", "Cả ngày thong thả, tối xe về một lượt.", "Hàng kềnh nhiều ghê.", "Kềnh chi mà kềnh dữ rứa."}
	if w := strings.Join(remarkWorn(old), "|"); !strings.Contains(w, "cồng kềnh") || strings.Contains(w, "ăn uống") || strings.Contains(w, "dồn một lượt") {
		t.Error("dùng từ 2 lần mới tính, trừ câu gần nhất:", w)
	}
	if remarkWorn(nil) != nil || remarkWorn([]string{"Bữa ni êm ru, mai tính tiếp."}) != nil {
		t.Error("không có ý lặp thì không dặn")
	}
	if p := remarkPrompt("X", []string{last}, remarkSamples(nil, 0), 0); !strings.Contains(p, "lần này KHÔNG dùng: chuyện ăn uống") {
		t.Error(p)
	}
	if strings.Contains(remarkPrompt("X", []string{"Bữa ni êm ru."}, remarkSamples(nil, 0), 0), "Ý ĐÃ DÙNG NHIỀU") {
		t.Error("không lặp thì không có dòng dặn")
	}
}
