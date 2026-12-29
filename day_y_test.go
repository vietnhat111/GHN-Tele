package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

const lessonJSON = `{"loai":"quytac","khi":"anh em hỏi chừng mô về","nghia":"hiểu là hỏi ca này còn xe nào chưa tới","hoi":"ca 2 có mấy xe","mau":["chừng mô về","khi mô được về","bao giờ về rứa","Chừng mô về?"],"thay":1,"hoilai":""}`

func TestTeachModeAndIntent(t *testing.T) {
	for text, want := range map[string]bool{
		"": false, "Quảng Bình = QB": false, "ốt dột = xấu hổ": false, "QB": false,
		"quá 12h mà không có xe ở ca = ca 2 off": true, "ai hỏi chừng mô về thì là hỏi hết ca": true,
	} {
		if teachMode(text, false) != want {
			t.Errorf("%q phải %v", text, want)
		}
	}
	for q, want := range map[string]string{
		"dạy em nè: xe Tí là xe QB":                        "xe Tí là xe QB",
		"Anh dạy mày này, ca 2 không có xe thì nói off":    "ca 2 không có xe thì nói off",
		"từ nay ai hỏi chừng mô về thì hiểu là hỏi hết ca": "từ nay ai hỏi chừng mô về thì hiểu là hỏi hết ca",
		"dạy em nấu ăn đi":                                 "",
		"dạy anh cách nấu phở":                             "",
		"lần sau xe QB tới thì mấy giờ?":                   "",
		"từ nay tới tết còn mấy ngày":                      "",
		"hôm nay mấy xe":                                   "",
	} {
		if got, ok := teachIntent(q); got != want || ok != (want != "") {
			t.Errorf("%q → %q %v", q, got, ok)
		}
	}
}

func TestTeachParse(t *testing.T) {
	old := []alias{{From: "chừng mô về", To: "hỏi hết ca"}}
	l, ok := teachParse("```json\n"+lessonJSON+"\n```", "", old)
	if !ok || !l.A.Say || !l.A.Rule || len(l.A.Asks) != 3 || l.Replace != "chừng mô về" {
		t.Fatalf("%+v %v", l, ok)
	}
	if s := teachText(l); !strings.Contains(s, "<b>Khi:</b>") || !strings.Contains(s, "• khi mô được về") || !strings.Contains(s, "Thay cho bài cũ") {
		t.Error(s)
	}
	if l, ok = teachParse(`{"loai":"cau","khi":"AI chép sai","nghia":"câu giỡn","mau":["hết nước chấm"]}`, "Hết nước chấm luôn", nil); !ok || l.A.From != "Hết nước chấm luôn" || !l.A.joke() {
		t.Errorf("phải giữ đúng câu người ta gõ: %+v", l)
	}
	if l, ok = teachParse(`{"loai":"tu","khi":"ốt dột","nghia":"xấu hổ","mau":["x"]}`, "", nil); !ok || l.A.Say || l.A.Asks != nil {
		t.Errorf("%+v", l)
	}
	if l, ok = teachParse(`{"hoilai":"Anh muốn nói ca nào ạ?"}`, "", nil); !ok || l.Back == "" {
		t.Errorf("%+v", l)
	}
	for _, s := range []string{"", "không hiểu", `{"loai":"la","khi":"a","nghia":"b"}`, `{"loai":"quytac","khi":"","nghia":"b"}`, `{"loai":"quytac","khi":"abc","nghia":""}`} {
		if _, ok := teachParse(s, "", nil); ok {
			t.Errorf("%q phải bị bỏ", s)
		}
	}
	if (alias{Say: true, From: "x", To: "hỏi thật, không phải câu giỡn"}).joke() {
		t.Error("không phải giỡn mà hiểu là giỡn")
	}
}

// Dạy → bot đọc lại → bấm ✅ → câu trùng mẫu và câu khác chữ cùng ý đều được trả lời như câu hỏi chuẩn.
func TestTeachThenUse(t *testing.T) {
	f, cfg := setupAI(t)
	webRig(t, &cfg)
	saveDict([]alias{{From: "chừng mô về", To: "hỏi hết ca"}})
	chat := tgChat{ID: json.RawMessage("-100"), Type: "supergroup"}
	now := time.Now()
	last := func() string {
		f.mu.Lock()
		defer f.mu.Unlock()
		if len(f.sent) == 0 {
			return ""
		}
		return f.sent[len(f.sent)-1]
	}
	say := func(who, text string) string {
		handleMessage(cfg, &tgIncoming{MessageID: 9, Text: text, From: user(who), Chat: chat}, now)
		aiWG.Wait()
		return last()
	}
	f.gemText = strings.ReplaceAll(lessonJSON, `"`, `\"`)
	if s := say("42", "/dạy ai hỏi chừng mô về thì là hỏi ca 2 mấy xe"); !strings.Contains(s, "Em hiểu vầy") {
		t.Fatal(s)
	}
	if d := loadDict(); len(d) != 1 || d[0].Say {
		t.Fatal("chưa duyệt thì chưa được nhớ")
	}
	var id string
	teachMu.Lock()
	for k := range teachPend {
		id = k
	}
	teachMu.Unlock()
	if toast, text, _ := teachCallback(teachPrefix+"ok:"+id, false, now); !strings.Contains(toast, "Chỉ chủ app") || text != "" {
		t.Error("người khác không duyệt được")
	}
	if _, text, _ := teachCallback(teachPrefix+"ok:"+id, true, now); !strings.Contains(text, "Đã học") {
		t.Fatal(text)
	}
	if _, text, _ := teachCallback(teachPrefix+"ok:"+id, true, now); text != teachNoCallback {
		t.Error("bấm 2 lần:", text)
	}
	d := loadDict()
	if len(d) != 1 || !d[0].Rule || d[0].Ask != "ca 2 có mấy xe" {
		t.Fatalf("bài mới phải thay bài cũ: %+v", d)
	}
	if !strings.Contains(dictAIText(), "KHI anh em hỏi chừng mô về THÌ") || !strings.Contains(dictList(), "📐") {
		t.Error(dictAIText())
	}

	// có số liệu xe: câu trùng mẫu trả lời thẳng, không cần AI đọc ý
	setSnapshotForTest(snapshot{At: now})
	t.Cleanup(func() { setSnapshotForTest(snapshot{}) })
	plans := 0
	planAsk = func(_ Config, p string, _ time.Time) (string, error) {
		plans++
		if !strings.Contains(p, "[CHỦ APP ĐÃ DẠY]") || !strings.Contains(p, "hỏi chuẩn: ca 2 có mấy xe") {
			t.Error("AI đọc ý phải thấy bài đã dạy:", p)
		}
		return `{"hoi":"ca 3 có mấy xe","tra":true,"vi":"giờ về","en":"","moi":"","day":1}`, nil
	}
	f.gemText = "xong"
	if say("7", "bot ơi khi mô được về"); plans != 0 || !strings.Contains(last(), "ca 2") && !strings.Contains(last(), "Ca 2") {
		t.Error("câu mẫu:", plans, last())
	}
	if say("7", "bot ơi ca tối nớ xong việc lúc mô"); plans != 1 || !strings.Contains(last(), "ca 3") && !strings.Contains(last(), "Ca 3") {
		t.Error("câu khác chữ cùng ý:", plans, last())
	}

	// quy tắc không có câu hỏi chuẩn: đưa AI trả lời kèm bài
	saveDict([]alias{{From: "có người than mệt", To: "khuyên nghỉ uống nước", Say: true, Rule: true, Asks: []string{"mệt quá"}}})
	planAsk = func(Config, string, time.Time) (string, error) { return `{"hoi":"","tra":false,"day":1}`, nil }
	say("7", "bot ơi rã rời tay chân")
	f.mu.Lock()
	if !strings.Contains(f.lastGem, "CHỦ APP ĐÃ DẠY ĐÚNG CHUYỆN NÀY") {
		t.Error(f.lastGem)
	}
	f.mu.Unlock()

	// AI bận: nói thật là chưa nhớ
	f.gemText = "em chịu"
	if s := say("42", "/day ai than nóng thì rủ uống trà đá"); !strings.Contains(s, "chưa nhớ gì") || len(loadDict()) != 1 {
		t.Error(s)
	}
	f.gemText = strings.ReplaceAll(`{"hoilai":"Anh muốn nói ca nào ạ?"}`, `"`, `\"`)
	if s := say("42", "bot ơi từ nay ca đó thì nói khác đi"); !strings.Contains(s, "ca nào ạ") {
		t.Error(s)
	}
}

func TestTeachPending(t *testing.T) {
	now := time.Now()
	id := teachPut(lesson{A: alias{From: "a", To: "b"}}, now)
	if _, ok := teachTake(id, now.Add(teachTTL+time.Minute)); ok {
		t.Error("quá hạn phải bỏ")
	}
	first := teachPut(lesson{}, now)
	for i := 1; i <= teachMaxWait; i++ {
		id = teachPut(lesson{}, now.Add(time.Duration(i)*time.Second))
	}
	if _, ok := teachTake(first, now); ok || len(teachPend) != teachMaxWait {
		t.Error("đầy thì bỏ bài cũ nhất")
	}
	if _, ok := teachTake(id, now); !ok {
		t.Error("bài mới nhất phải còn")
	}
	teachPend = map[string]lesson{}
}

// Anh em đề nghị → gửi chủ app kèm lời gốc → duyệt mới nhớ, có tin báo lại.
func TestTeachSuggest(t *testing.T) {
	f, cfg := setupAI(t)
	webRig(t, &cfg)
	teachPend, teachLast = map[string]lesson{}, map[string]time.Time{}
	t.Cleanup(func() { teachPend, teachLast = map[string]lesson{}, map[string]time.Time{} })
	now := time.Now()
	say := func(text string, at time.Time) []string {
		f.mu.Lock()
		f.sent = nil
		f.mu.Unlock()
		handleMessage(cfg, &tgIncoming{MessageID: 9, Text: text, From: user("7"), Chat: tgChat{ID: json.RawMessage("-100"), Type: "supergroup"}}, at)
		aiWG.Wait()
		f.mu.Lock()
		defer f.mu.Unlock()
		return append([]string(nil), f.sent...)
	}
	pend := func() (id string) {
		for k := range teachPend {
			id = k
		}
		return id
	}
	f.gemText = strings.ReplaceAll(strings.Replace(lessonJSON, `"thay":1`, `"thay":0`, 1), `"`, `\"`)
	s := say("bot ơi từ nay ai hỏi chừng mô về thì là hỏi ca 2 mấy xe", now)
	if len(s) != 2 || !strings.Contains(s[0], "đề nghị dạy em") || !strings.Contains(s[0], "«từ nay ai hỏi chừng mô về") || !strings.Contains(s[1], "gửi chủ app duyệt rồi") {
		t.Fatalf("%q", s)
	}
	if len(loadDict()) != 0 {
		t.Fatal("chưa duyệt mà đã nhớ")
	}
	if s := say("/day Quảng Bình = QB", now.Add(10*time.Second)); len(s) != 1 || !strings.Contains(s[0], "1 phút nữa") {
		t.Errorf("%q", s)
	}
	_, text, back := teachCallback(teachPrefix+"ok:"+pend(), true, now)
	if !strings.Contains(text, "Đã học") || back == nil || back.Ask.Msg != 9 || back.Ask.At.chat != "-100" || !strings.Contains(back.Text, "duyệt rồi") {
		t.Fatalf("%s %+v", text, back)
	}
	n := len(loadDict())
	if s := say("/day Quảng Bình = QB", now.Add(2*time.Minute)); len(s) != 2 || len(loadDict()) != n { // dạy từ cũng phải duyệt
		t.Errorf("%q", s)
	}
	if _, _, back = teachCallback(teachPrefix+"no:"+pend(), true, now); back == nil || !strings.Contains(back.Text, "chưa duyệt") || len(loadDict()) != n {
		t.Errorf("%+v", back)
	}
	for i := 0; i < teachPerUser; i++ {
		teachPut(lesson{Ask: &teachAsk{UID: "7"}}, now)
	}
	if teachAllow("7", now.Add(time.Hour)) == "" || teachAllow("8", now.Add(time.Hour)) != "" {
		t.Error("mỗi người chỉ được mấy bài chờ duyệt")
	}
	if s := say("/boday 1", now.Add(time.Hour)); !strings.Contains(s[0], "Chỉ chủ app") || len(loadDict()) != n {
		t.Errorf("anh em không xoá được bài: %q", s)
	}
}
