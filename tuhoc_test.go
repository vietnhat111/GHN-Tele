package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

func esq(s string) string { return strings.ReplaceAll(s, `"`, `\"`) }

func TestVapNotes(t *testing.T) {
	botTestDir(t)
	now := time.Date(2026, 12, 29, 15, 0, 0, 0, time.Local)
	lines := []chatLine{{Name: "A", Text: "ca 2 có xe không"}, {Name: "🤖 Bot", Text: "Dạ, ca 2 chưa có xe nào.", Bot: true}, {Name: "A", Text: "trả lời vòng vo thế"}}
	if q := askedBefore(lines, "Dạ, ca 2 chưa có xe nào."); q != "ca 2 có xe không" {
		t.Error(q)
	}
	for _, l := range lines {
		chatAdd("-100", l, now)
	}
	noteAsk("-100", "7", "trả lời vòng vo thế", lines[1].Text, true, now)
	noteAsk("-100", "7", "dép để đâu bot", "", false, now)
	noteDunno("dép để đâu, gọi 0900000001 đơn GRLTST01", "Dạ em chưa có thông tin về chỗ để dép.", now)
	noteAsk("-100", "7", "dép để đâu bot", "", false, now.Add(30*time.Second))
	noteDunno("mấy giờ", "Dạ 3 giờ.", now)
	it := vapTake(now, 10)
	if len(it) != 3 || it[0].Kind != vapGripe || it[0].Q != "ca 2 có xe không" || it[1].Kind != vapDunno || it[2].Kind != vapAskAgain {
		t.Fatalf("%+v", it)
	}
	if strings.Contains(it[1].Q, "0900") || strings.Contains(it[1].Q, "GRLTST") {
		t.Error("không được ghi số điện thoại, mã đơn:", it[1].Q)
	}
	if len(vapTake(now, 10)) != 0 {
		t.Error("đã xem thì thôi")
	}
	vapUndo(now, it)
	if len(vapTake(now, 10)) != 3 {
		t.Error("AI bận thì phải xem lại được")
	}
	if s := vapReport(now); !strings.Contains(s, "<b>3</b> câu hỏi · 1 câu bị chê · 1 câu em không biết · 1 câu phải hỏi lại") {
		t.Error(s)
	}
	if s := vapText(vapSum{Asked: 100, Gripe: 5}, vapSum{Asked: 100, Gripe: 9}); !strings.Contains(s, "khá hơn") {
		t.Error(s)
	}
	if complains("sai rồi", false) || !complains("sai rồi", true) || complains("ok em", true) {
		t.Error("nhận lời chê")
	}
}

func TestReviewAndFactsParse(t *testing.T) {
	items := []vapItem{{Kind: vapGripe, Q: "chừng mô về"}, {Kind: vapDunno, Q: "dép để đâu"}}
	ls, need, ok := reviewParse(`{"bai":[{"vi":1,"loai":"quytac","khi":"hỏi chừng mô về","nghia":"hỏi còn xe không","mau":["khi mô về"]},{"vi":9,"loai":"tu","khi":"a b","nghia":"c"},{"vi":2,"loai":"viec"}],"can":[2,2,7]}`, items, nil)
	if !ok || len(ls) != 1 || !strings.Contains(ls[0].Why, "chừng mô về") || len(need) != 1 || need[0].Q != "dép để đâu" {
		t.Fatalf("%+v %+v", ls, need)
	}
	if s := teachText(ls[0]); !strings.Contains(s, "Em tự soạn bài học này") || !strings.Contains(s, "<b>Khi:</b>") {
		t.Error(s)
	}
	have := []note{{Text: "Hàng cồng kềnh để khu B"}}
	fs, ok := chatFactsParse(`{"dieu":[{"y":"hàng cồng kềnh để ở khu B","tu":"x"},{"y":"Cổng sau khoá lúc 22h, gọi 0900000001","tu":"cổng sau khoá 22h nha"},{"y":"a1 b1 c1"},{"y":"a2 b2 c2"},{"y":"a3 b3 c3"}]}`, have, time.Now())
	if !ok || len(fs) != factsMax || strings.Contains(fs[0].Notes[0].Text, "0900") || fs[0].Notes[0].Src != srcChat {
		t.Fatalf("%+v", fs)
	}
	if _, ok := chatFactsParse("không có", nil, time.Now()); ok {
		t.Error("trả lời lạ")
	}
}

// Tối: đọc câu dở + đoạn chat → gửi riêng chủ app → bấm ✅ mới nhớ; bật lại app vẫn còn bài.
func TestNightLearn(t *testing.T) {
	f, cfg := setupAI(t)
	webRig(t, &cfg)
	nightGap = 0
	now := time.Now()
	teachPend, teachLoaded = map[string]lesson{}, true
	for i := 0; i < factsMinLines; i++ {
		chatAdd(cfg.TelegramChat, chatLine{Name: "Tí", Text: fmt.Sprintf("câu số %d cổng sau khoá 22h nha", i)}, now)
	}
	f.gemText = esq(`{"dieu":[{"y":"Cổng sau khoá lúc 22h","tu":"cổng sau khoá 22h nha"}]}`)
	if s := nightLearn(cfg, now, now); !strings.Contains(s, "soạn 1 bài") {
		t.Fatal(s)
	}
	f.mu.Lock()
	last, prompt := f.sent[len(f.sent)-1], f.lastGem
	f.mu.Unlock()
	if !strings.Contains(last, "Em nghe được trong nhóm") || strings.Contains(prompt, "Tí:") {
		t.Error(last, prompt)
	}
	if len(loadNotes()) != 0 {
		t.Error("chưa duyệt mà đã ghi")
	}
	id := ""
	for k := range teachPend {
		id = k
	}
	teachPend, teachLoaded = map[string]lesson{}, false // như vừa bật lại app
	if _, s, _ := teachCallback(teachPrefix+"ok:"+id, true, now); !strings.Contains(s, "Đã ghi 1 mục") || len(loadNotes()) != 1 {
		t.Error(s)
	}
	cfg.NoLearn = true
	if s := nightLearn(cfg, now, now); !strings.Contains(s, "đang tắt") {
		t.Error(s)
	}
}

func TestNotesPick(t *testing.T) {
	botTestDir(t)
	var n []note
	for i := 0; i < 120; i++ {
		n = append(n, note{Text: fmt.Sprintf("Quy định số %d về việc chung", i), Src: "nội quy"})
	}
	n[50].Text = "Dép để ở kệ cạnh cửa sau"
	n = append(n, note{Text: "ghi tay mới"})
	got := notesFor(n, "bot ơi dép để đâu")
	if len(got) > notesHit+notesFresh || got[0].Text != n[50].Text || got[len(got)-1].Text != "ghi tay mới" {
		t.Errorf("%d %+v", len(got), got)
	}
	if len(notesFor(n[:notesAll], "x")) != notesAll {
		t.Error("sổ ít thì đưa hết")
	}
	if s := notesHintText(n, "dép ở kệ nào"); !strings.Contains(s, "cạnh cửa sau") {
		t.Error(s)
	}
	if notesHintText(n, "giá vàng") != "" {
		t.Error("không liên quan")
	}
	saveNotes(n)
	if s := notesAdd([]note{{Text: "Bản mới của nội quy", Src: "Nội quy"}}); !strings.Contains(s, "Bỏ 120 mục của bản cũ") || len(loadNotes()) != 2 {
		t.Error(s, len(loadNotes()))
	}
	saveNotes([]note{{Text: "a"}, {Text: "b"}, {Text: "c"}, {Text: "d"}})
	if s := noteCommand("quen", []string{"2-3"}, true); !strings.Contains(s, "2 mục") || len(loadNotes()) != 2 || loadNotes()[1].Text != "d" {
		t.Error(s)
	}
	for _, bad := range []string{"0", "3", "2-1", "x", "-1"} {
		if s := noteCommand("quen", []string{bad}, true); !strings.Contains(s, "❌") {
			t.Error(bad, s)
		}
	}
}

func TestDocRead(t *testing.T) {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	w, _ := z.Create("word/document.xml")
	_, _ = w.Write([]byte(`<w:document xmlns:w="x"><w:p><w:r><w:t>Cổng sau</w:t></w:r><w:r><w:t xml:space="preserve"> khoá 22h</w:t></w:r></w:p><w:p><w:r><w:t>Dòng 2</w:t></w:r></w:p></w:document>`))
	_ = z.Close()
	if s, err := docxText(buf.Bytes()); err != nil || s != "Cổng sau khoá 22h\nDòng 2" {
		t.Errorf("%q %v", s, err)
	}
	if _, err := docxText([]byte("hỏng")); err == nil {
		t.Error("tệp hỏng")
	}
	if docKind("a.PDF", "") != docPDF || docKind("a.docx", "") != docWord || docKind("a.exe", "application/x-msdownload") != docNone || docKind("", "image/png") != docImage {
		t.Error("loại tệp")
	}
	if _, why, ok := docParse(`{"tieude":"x","muc":["a"],"bo":"Ảnh có thông tin khách nên em không ghi."}`, "", time.Now()); !ok || why == "" {
		t.Error("có thông tin khách thì bỏ")
	}

	f, cfg := setupAI(t)
	webRig(t, &cfg)
	teachPend, teachLoaded = map[string]lesson{}, true
	f.gemText = esq(`{"tieude":"Thông báo cổng","muc":["Cổng sau khoá lúc 22h","Ai về trễ gọi bảo vệ"],"bo":""}`)
	send := func(who string, m tgIncoming) string {
		m.MessageID, m.From = 9, user(who)
		m.Chat = tgChat{ID: json.RawMessage("-100"), Type: "supergroup"}
		handleMessage(cfg, &m, time.Now())
		aiWG.Wait()
		f.mu.Lock()
		defer f.mu.Unlock()
		return f.sent[len(f.sent)-1]
	}
	photo := []tgPhoto{{FileID: "x", FileSize: 10, Width: 100}}
	if s := send("7", tgIncoming{Photo: photo, Caption: "/nho"}); !strings.Contains(s, "chỉ chủ app") {
		t.Error(s)
	}
	if s := send("42", tgIncoming{Photo: photo, Caption: "/nho"}); !strings.Contains(s, "Thông báo cổng") || !strings.Contains(s, "• Ai về trễ gọi bảo vệ") {
		t.Error(s)
	}
	if s := send("42", tgIncoming{Text: "bot ơi nhớ thông báo này", ReplyTo: &tgIncoming{MessageID: 8, Photo: photo, From: user("7")}}); !strings.Contains(s, "Thông báo cổng") {
		t.Error(s)
	}
	if s := send("42", tgIncoming{Document: &tgDoc{FileID: "x", FileName: "a.xlsx"}, Caption: "/nho"}); !strings.Contains(s, "em chỉ đọc được") {
		t.Error(s)
	}
	if len(loadNotes()) != 0 {
		t.Error("chưa duyệt")
	}
}

func habitLog(late func(i int) int, n int) map[string][]xeRec {
	log := map[string][]xeRec{}
	for i := 0; i < n; i++ {
		d := time.Date(2026, 11, 2+i, 13, 0, 0, 0, time.Local)
		log[dayKey(d)] = []xeRec{{Code: fmt.Sprint("X", i), Route: "QB_HU_01", ETA: d.Format(time.RFC3339),
			Arr: d.Add(time.Duration(late(i)) * time.Minute).Format(time.RFC3339), Pkg: WillDropOff{NumOfPkg: 100}}}
	}
	return log
}

func TestHabits(t *testing.T) {
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.Local)
	up := Transport{PartnerTransportationCode: "N1", RouteScheduleName: "QB_HU_01", ExpectedArrivalTime: now.Add(time.Hour).Format(time.RFC3339)}
	hs := learnHabits(habitLog(func(i int) int { return 20 + i%3 }, 12))
	h := hs["QB_HU_01"]
	if h.N != 12 || h.Late != 21 || !h.useful() || h.ErrBot > 2 || h.ErrGHN < 19 {
		t.Fatalf("%+v", h)
	}
	at, _, ok := guessArrive(up, hs, now)
	if !ok || at.Format("15:04") != "13:21" {
		t.Error(at, ok)
	}
	if s := guessLine(xeAsk{Time: true}, xeSel{List: []Transport{up}}, hs, now); !strings.Contains(s, "trễ khoảng 21 phút") || !strings.Contains(s, "13:21") {
		t.Error(s)
	}
	if s := guessLine(xeAsk{Driver: true}, xeSel{List: []Transport{up}}, hs, now); s != "" {
		t.Error("hỏi tài xế thì đừng đoán giờ")
	}
	if _, _, ok := guessArrive(up, learnHabits(habitLog(func(int) int { return 20 }, 7)), now); ok {
		t.Error("ít chuyến thì chưa đoán")
	}
	wild := learnHabits(habitLog(func(i int) int { return []int{60, -60, 5, 0, -5}[i%5] }, 30))["QB_HU_01"]
	if wild.useful() {
		t.Errorf("giờ thất thường thì không đoán: %+v", wild)
	}
	if s := habitText(nil, nil, nil); !strings.Contains(s, "chưa có ngày số liệu") {
		t.Error(s)
	}
}

func TestOffHabits(t *testing.T) {
	log := habitLog(func(int) int { return 0 }, 28) // xe 13:00 mỗi ngày: ca 2 có xe, ca 1 và ca 3 không
	segs := surgeSegs(Config{})
	for d := range log {
		if day, _ := time.ParseInLocation(dayFmtISO, d, time.Local); day.Weekday() == time.Sunday { // chủ nhật xe chạy buổi tối
			at := time.Date(day.Year(), day.Month(), day.Day(), 20, 0, 0, 0, time.Local).Format(time.RFC3339)
			log[d] = []xeRec{{Code: "C", Route: "MT", ETA: at, Arr: at, Pkg: WillDropOff{NumOfPkg: 400}}}
		}
	}
	o := offHabits(log, segs)
	if c := o[1][time.Sunday]; !c.offOften() || c.Hit != 4 {
		t.Errorf("%+v", c)
	}
	if o[1][time.Monday].offOften() {
		t.Error("thứ hai ca 2 có xe")
	}
	s := habitText(log, learnHabits(log), segs)
	if !strings.Contains(s, "ca 2 chủ nhật: off 4/4 ngày") || !strings.Contains(s, "• chủ nhật: khoảng 400 kiện") {
		t.Error(s)
	}
}

func TestTaskIntent(t *testing.T) {
	for q, want := range map[string]bool{
		"thứ 7 17h nhắc anh em dọn kho":            true,
		"mỗi ngày 8h nhắc nhóm điểm danh":          true,
		"nhắc anh 15h gọi khách":                   true,
		"khi nào xe QB tới thì báo anh":            true,
		"trước khi xe QB tới 30 phút thì nhắc anh": true,
		"nhắc tới xe QB là mệt":                    false,
		"xe QB mấy giờ tới":                        false,
		"khi nào xe QB tới báo chưa":               false,
		"17h nhắc chưa?":                           false,
		"hôm qua bot báo sai xe 17h":               false,
	} {
		if taskIntent(q) != want {
			t.Errorf("%q phải %v", q, want)
		}
	}
}

func TestTaskParseAndClock(t *testing.T) {
	now := time.Date(2026, 12, 29, 14, 0, 0, 0, time.Local) // thứ ba
	p := func(s string) viec {
		v, why, ok := taskParse(s, now)
		if !ok || why != "" {
			t.Fatalf("%s → %q %v", s, why, ok)
		}
		return v
	}
	v := p(`{"kieu":"nhac","noi_dung":"Dọn kho nha anh em","ngay":[7,8],"gio":"17:00","gui":"nhom"}`)
	if s := plain(v.text()); s != "Khi: thứ bảy, chủ nhật lúc 17:00\nLàm: nhắn vào nhóm «Dọn kho nha anh em»" {
		t.Error(s)
	}
	at := func(d, h, m int) time.Time { return time.Date(2027, 1, d, h, m, 0, 0, time.Local) } // 2/1/2027 là thứ bảy
	if !v.dueClock(at(2, 17, 0)) || !v.dueClock(at(3, 17, 9)) || v.dueClock(at(2, 16, 59)) || v.dueClock(at(2, 17, 10)) || v.dueClock(at(1, 17, 0)) {
		t.Error("giờ làm việc")
	}
	v.Last = dayKey(at(2, 0, 0))
	if v.dueClock(at(2, 17, 1)) {
		t.Error("mỗi ngày 1 lần")
	}
	if o := p(`{"kieu":"nhac","noi_dung":"Gọi thợ","gio":"15:00","mot_lan":"2026-12-29","gui":"rieng"}`); !o.dueClock(now.Add(time.Hour)) || o.dueClock(now.AddDate(0, 0, 1).Add(time.Hour)) {
		t.Error("việc 1 lần")
	}
	for _, s := range []string{`{"kieu":"nhac","noi_dung":"x","gio":""}`, `{"kieu":"nhac","noi_dung":"x","gio":"13:00","mot_lan":"2026-12-29"}`, `{"kieu":"khong","ly_do":"chịu"}`} {
		if _, why, ok := taskParse(s, now); !ok || why == "" {
			t.Error("phải hỏi lại:", s)
		}
	}
	for _, s := range []string{"", `{"kieu":"xoahet"}`, `{"kieu":"xe","su_kien":"bay"}`, `{"kieu":"nhac","noi_dung":"x","gio":"07:00","ngay":[1]}`} {
		if _, _, ok := taskParse(s, now); ok {
			t.Error("phải bị bỏ:", s)
		}
	}
}

func TestTaskRun(t *testing.T) {
	botTestDir(t)
	now := time.Date(2026, 12, 29, 14, 0, 0, 0, time.Local)
	cfg := Config{TelegramChat: "-100", TelegramPersonal: "42"}
	xe := func(code, route string, kien int, eta time.Time) Transport {
		return Transport{PartnerTransportationCode: code, RouteScheduleName: route, ExpectedArrivalTime: eta.Format(time.RFC3339), WillDropOff: WillDropOff{NumOfPkg: kien}}
	}
	s := snapshot{At: now, Up: []Transport{xe("A1", "QB_HU_01", 350, now.Add(50*time.Minute)), xe("A2", "QB_HU_01", 100, now.Add(50*time.Minute)), xe("A3", "MT_HU_01", 900, now.Add(-20*time.Minute))}}
	viecAdd(viec{Kind: taskTruck, Event: "sap", Route: "qb", Min: 300}, now)
	viecAdd(viec{Kind: taskTruck, Event: "sap", Route: "QB", Before: 30, Group: true}, now)
	viecAdd(viec{Kind: taskTruck, Event: "tre"}, now)
	viecAdd(viec{Kind: taskNote, Text: "Uống nước <đi>", At: "14:00", Once: "2026-12-29", Group: true}, now.Add(-time.Hour))
	viecAdd(viec{Kind: taskNote, Text: "đã qua giờ", At: "13:55"}, now)
	out := viecRun(cfg, s, now)
	if len(out) != 3 {
		t.Fatalf("%+v", out)
	}
	if !strings.Contains(out[0].Text, "350 kiện") || strings.Contains(out[0].Text, "100 kiện") || out[0].To[0].chat != "42" {
		t.Error(out[0])
	}
	if !strings.Contains(out[1].Text, "MT_HU_01") || out[2].Text != "🔔 Uống nước &lt;đi&gt;" || out[2].To[0].chat != "-100" {
		t.Error(out[1:])
	}
	if out = viecRun(cfg, s, now.Add(time.Minute)); len(out) != 0 {
		t.Errorf("không được nhắn lặp: %+v", out)
	}
	s.At = now.Add(25 * time.Minute)
	if out = viecRun(cfg, s, now.Add(25*time.Minute)); len(out) != 1 || out[0].To[0].chat != "-100" || strings.Count(out[0].Text, "•") != 2 {
		t.Errorf("còn 25 phút thì báo nhóm: %+v", out)
	}
	if l := viecList(); strings.Contains(l, "Uống nước") || !strings.Contains(l, "còn 30 phút nữa tới") {
		t.Error("việc 1 lần xong phải tự bỏ:", l)
	}
	if m, ok := viecEdit([]string{"dừng", "1"}); !ok || !strings.Contains(m, "Đã dừng") {
		t.Error(m)
	}
	if m, _ := viecEdit([]string{"bo", "9"}); !strings.Contains(m, "❌") {
		t.Error(m)
	}
	cfg.Paused = true
	if out = viecRun(cfg, s, now.AddDate(0, 0, 1)); out != nil {
		t.Error("đang tạm dừng thì thôi")
	}
}

func TestTaskOffer(t *testing.T) {
	f, cfg := setupAI(t)
	webRig(t, &cfg)
	teachPend, teachLoaded = map[string]lesson{}, true
	now := time.Now()
	say := func(who, text string) string {
		handleMessage(cfg, &tgIncoming{MessageID: 9, Text: text, From: user(who), Chat: tgChat{ID: json.RawMessage("-100"), Type: "supergroup"}}, now)
		aiWG.Wait()
		f.mu.Lock()
		defer f.mu.Unlock()
		return f.sent[len(f.sent)-1]
	}
	if s := say("7", "/viec 17h nhắc dọn kho"); !strings.Contains(s, "Chỉ chủ app") {
		t.Error(s)
	}
	f.gemText = esq(`{"kieu":"nhac","noi_dung":"Dọn kho nha","ngay":[7],"gio":"17:00","gui":"nhom"}`)
	if s := say("42", "bot ơi thứ 7 17h nhắc anh em dọn kho"); !strings.Contains(s, "Em nhận việc này nha") || !strings.Contains(s, "thứ bảy lúc 17:00") {
		t.Error(s)
	}
	if strings.Contains(viecList(), "Dọn kho nha") {
		t.Error("chưa duyệt")
	}
	id := ""
	for k := range teachPend {
		id = k
	}
	if _, s, _ := teachCallback(teachPrefix+"ok:"+id, true, now); !strings.Contains(s, "Đã nhận việc 1") || !strings.Contains(viecList(), "Dọn kho nha") {
		t.Error(s)
	}
	f.gemText = esq(`{"kieu":"khong","ly_do":"Em không gọi điện được."}`)
	if s := say("42", "/viec 8h gọi điện cho tài xế"); !strings.Contains(s, "không gọi điện được") || !strings.Contains(viecList(), "8h gọi điện cho tài xế") {
		t.Error(s)
	}
	f.gemText = esq(`{"kieu":"hoi","noi_dung":"giá vàng hôm nay","gio":"08:00","gui":"rieng"}`)
	if s := say("42", "/viec 8h báo giá vàng"); !strings.Contains(s, "chưa tự trả lời") {
		t.Error(s)
	}
}
