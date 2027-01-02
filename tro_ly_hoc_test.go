package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestAssistLearnPure(t *testing.T) {
	send := assistPlan{Steps: []assistStep{{Kind: assistSend, Text: "x"}, {Kind: assistRun, Cmd: "/In GRLTST01"}}}
	for _, c := range []struct {
		p      assistPlan
		looked bool
		want   string
	}{{assistPlan{Chat: true}, false, assistSigChat}, {assistPlan{Say: "Dạ"}, false, assistSigChat}, {assistPlan{Say: "Dạ"}, true, assistSigLook + assistSigSay},
		{send, false, "gui_nhom+lenh:/in"}, {send, true, "xem>gui_nhom+lenh:/in"}, {assistPlan{Steps: []assistStep{{Kind: assistWhen, Text: "x"}}}, false, assistWhen}} {
		if got := assistSig(c.p, c.looked); got != c.want {
			t.Errorf("%+v → %q", c.p, got)
		}
	}
	look := assistPlan{Look: []string{"backlog"}}
	for _, c := range []struct {
		want  string
		first assistPlan
		ok    bool
	}{{"gui_nhom+lenh:/in", send, true}, {"xem>gui_nhom+lenh:/in", send, true}, {"xem>gui_nhom", look, true}, {"gui_nhom", look, false},
		{assistSigChat, assistPlan{Chat: true}, true}, {assistSigChat, send, false}, {"xem>tra_loi", assistPlan{Say: "Dạ"}, false}, {"xem>tra_loi", look, true}} {
		if _, ok := assistGrade(c.want, c.first); ok != c.ok {
			t.Errorf("%q với %+v → %v", c.want, c.first, ok)
		}
	}
	var b assistBook
	b.addSample(assistSample{Q: "Xem backlog.", Sig: "lenh:/backlog"})
	b.addSample(assistSample{Q: "xem BACKLOG", Sig: assistSigChat}) // cùng câu: thay
	b.addLesson(assistLesson{Q: "chốt sổ", Do: "chạy /in so"})
	b.addLesson(assistLesson{Q: "Chốt sổ!", Do: "chạy /backlog"})
	if len(b.Samples) != 1 || b.Samples[0].Sig != assistSigChat || len(b.Lessons) != 1 || b.Lessons[0].Do != "chạy /backlog" {
		t.Errorf("%+v", b)
	}
	b.addLesson(assistLesson{Q: "xem backlog", Do: "chạy /backlog"}) // dạy lại thì câu mẫu cũ bỏ
	if len(b.Samples) != 0 {
		t.Error("câu mẫu cũ phải bỏ")
	}
	for i := 0; i < assistLessonsMax+assistSamplesMax+5; i++ {
		b.addLesson(assistLesson{Q: fmt.Sprint("câu ", i), Do: "x"})
		b.addSample(assistSample{Q: fmt.Sprint("mẫu ", i), Sig: "x"})
	}
	if len(b.Lessons) != assistLessonsMax || len(b.Samples) != assistSamplesMax {
		t.Error(len(b.Lessons), len(b.Samples))
	}
	if s := assistLessonText([]assistLesson{{Q: "chốt sổ", Do: "chạy /in so"}}); s != "[ANH ĐÃ DẠY]\nKhi anh nói «chốt sổ» → chạy /in so\n" || assistLessonText(nil) != "" {
		t.Error(s)
	}
	if s := assistSigVi("xem>gui_nhom+lenh:/in"); s != "xem số liệu rồi soạn tin gửi nhóm, chạy /in" {
		t.Error(s)
	}
}

func TestAssistLearnFlow(t *testing.T) {
	r := assistRig(t)
	learnMu.Lock()
	assistTurns, assistFix, assistDraft = nil, nil, map[int]assistLesson{}
	learnMu.Unlock()
	press := func(data, who string) {
		handleCallback(r.cfg, &tgCallback{ID: "1", From: user(who), Data: data, Message: &tgIncoming{MessageID: 500, Chat: tgChat{ID: json.RawMessage(`"42"`)}}}, time.Now())
		aiWG.Wait()
	}
	cmd := func(text string) {
		handleMessage(r.cfg, &tgIncoming{MessageID: 900, Date: time.Now().Unix(), Text: text, From: user("42"), Chat: tgChat{ID: json.RawMessage(`"42"`)}}, time.Now())
		aiWG.Wait()
	}
	// 👍: câu làm đúng thành câu mẫu
	r.ai = []string{`{"viec":[{"loai":"lenh","lenh":"/ma"}],"tra_loi":"Dạ đây anh."}`}
	r.say("cho anh xem các dạng mã")
	turn, _ := assistTurnOf(0)
	if !strings.Contains(r.log(), fmt.Sprintf("%sup:%d", assistPrefix, turn.id)) || turn.sig != "lenh:/ma" {
		t.Fatalf("phải có nút 👍 👎: %+v", turn)
	}
	press(fmt.Sprintf("%sup:%d", assistPrefix, turn.id), "7") // người lạ
	if len(assistBookGet().Samples) != 0 {
		t.Fatal("người lạ bấm mà ghi")
	}
	press(fmt.Sprintf("%sup:%d", assistPrefix, turn.id), "42")
	if b := assistBookGet(); len(b.Samples) != 1 || b.Samples[0].Q != "cho anh xem các dạng mã" || b.Samples[0].Sig != "lenh:/ma" {
		t.Fatalf("%+v", b)
	}
	// hiểu nhầm thành trò chuyện → /tl sai → anh nói cách đúng → ✅ mới nhớ → lượt sau AI thấy bài
	r.ai = []string{`{"chuyen":true}`}
	r.say("chốt sổ đi em")
	cmd("/tl sai")
	if !strings.Contains(r.log(), "Đúng ra em phải làm gì anh?") || !strings.Contains(r.log(), "trò chuyện, trả lời thường") {
		t.Fatal(r.log())
	}
	r.say("chạy /in so rồi gửi anh")
	if r.asked != 0 || len(assistBookGet().Lessons) != 0 || !strings.Contains(r.log(), "Em ghi bài này nha anh") {
		t.Fatal("câu sửa không được đưa AI đọc, chưa ✅ chưa nhớ:", r.asked)
	}
	var id int
	learnMu.Lock()
	for k := range assistDraft {
		id = k
	}
	learnMu.Unlock()
	press(fmt.Sprintf("%sly:%d", assistPrefix, id), "42")
	if b := assistBookGet(); len(b.Lessons) != 1 || b.Lessons[0].Q != "chốt sổ đi em" || b.Lessons[0].Do != "chạy /in so rồi gửi anh" {
		t.Fatalf("%+v", b)
	}
	r.say("chốt sổ đi em")
	if last := r.prompts[len(r.prompts)-1]; !strings.Contains(last, "[ANH ĐÃ DẠY]\nKhi anh nói «chốt sổ đi em» → chạy /in so rồi gửi anh") {
		t.Error("AI phải thấy bài đã dạy:", last)
	}
	// 👎 rồi «thôi», ❌ bài, câu dạy có số điện thoại: không ghi gì
	press(fmt.Sprintf("%sdn:%d", assistPrefix, turn.id), "42")
	r.say("thôi")
	press(fmt.Sprintf("%sdn:%d", assistPrefix, turn.id), "42")
	r.say("gọi 0900000001")
	press(fmt.Sprintf("%sdn:%d", assistPrefix, turn.id), "42")
	r.say("chạy /backlog")
	learnMu.Lock()
	for k := range assistDraft {
		id = k
	}
	learnMu.Unlock()
	press(fmt.Sprintf("%sln:%d", assistPrefix, id), "42")
	if len(assistBookGet().Lessons) != 1 {
		t.Errorf("%+v", assistBookGet().Lessons)
	}
	// /tl, /tl thu, /tl bo
	cmd("/tl")
	if !strings.Contains(r.log(), "Bài đã dạy: \\u003cb\\u003e1") || !strings.Contains(r.log(), "Câu mẫu: \\u003cb\\u003e1") {
		t.Error(r.log())
	}
	r.ai = []string{`{"viec":[{"loai":"lenh","lenh":"/ma"}]}`}
	cmd("/tl thu")
	if !strings.Contains(r.log(), "Hiểu đúng \\u003cb\\u003e1/1") || strings.Count(r.log(), "DẠNG MÃ ĐƠN BOT HIỂU") != 1 {
		t.Error("chạy thử: đúng 1/1 và không chạy lệnh thật:", r.log())
	}
	r.ai = []string{`{"chuyen":true}`}
	cmd("/tl thu")
	if !strings.Contains(r.log(), "Hiểu đúng \\u003cb\\u003e0/1") || !strings.Contains(r.log(), "Hiểu khác đi") {
		t.Error(r.log())
	}
	cmd("/tl bo 1")
	if len(assistBookGet().Lessons) != 0 {
		t.Error("bỏ bài")
	}
	// người khác, chỗ khác không dùng được
	handleMessage(r.cfg, &tgIncoming{MessageID: 901, Date: time.Now().Unix(), Text: "/tl", From: user("7"), Chat: tgChat{ID: json.RawMessage(`"-100"`)}}, time.Now())
	if !strings.Contains(r.log(), "chỉ chủ app dùng trong chat riêng") {
		t.Error("phải khoá /tl ngoài chat riêng")
	}
}

// «giảm tiếng Huế lại» → điều dặn chờ ✅ → đi kèm lời dặn AI; «nói nghiêm túc hơn» → đổi cài đặt giọng điệu.
func TestAssistStyleRules(t *testing.T) {
	r := assistRig(t)
	learnMu.Lock()
	assistRuleW = map[int]string{}
	learnMu.Unlock()
	press := func(data, who string) {
		handleCallback(r.cfg, &tgCallback{ID: "1", From: user(who), Data: data, Message: &tgIncoming{MessageID: 500, Chat: tgChat{ID: json.RawMessage(`"42"`)}}}, time.Now())
		aiWG.Wait()
	}
	last := func() (id int) {
		learnMu.Lock()
		defer learnMu.Unlock()
		for k := range assistRuleW {
			id = k
		}
		return id
	}
	if styleNote() != "" {
		t.Fatal("chưa dặn gì thì không thêm gì vào lời dặn AI")
	}
	r.ai = []string{`{"viec":[{"loai":"dan","noi_dung":"Nói tiếng phổ thông, không pha tiếng Huế."}],"tra_loi":"Dạ em hiểu."}`}
	r.say("giảm tiếng huế lại")
	if !strings.Contains(r.log(), "Em hiểu anh dặn em từ nay") || styleNote() != "" {
		t.Fatal("chưa ✅ thì chưa nhớ:", r.log())
	}
	press(fmt.Sprintf("%sry:%d", assistPrefix, last()), "7") // người lạ
	if styleNote() != "" {
		t.Fatal("người lạ bấm mà bot nhớ")
	}
	press(fmt.Sprintf("%sry:%d", assistPrefix, last()), "42")
	if n := styleNote(); !strings.Contains(n, "CHỦ APP DẶN VỀ CÁCH NÓI") || !strings.Contains(n, "- Nói tiếng phổ thông, không pha tiếng Huế.") {
		t.Fatal(n)
	}
	if !strings.HasSuffix(aiSystemPrompt(r.cfg), "không pha tiếng Huế.") || !strings.Contains(xePhraseReq(r.cfg, "x", "A", "q").System, "CHỦ APP DẶN VỀ CÁCH NÓI") {
		t.Error("điều dặn phải đi kèm lời dặn AI khi trả lời và khi nói lại tình hình xe")
	}
	r.say("giảm tiếng huế lại") // dặn trùng: không thêm lần 2
	press(fmt.Sprintf("%sry:%d", assistPrefix, last()), "42")
	r.ai = []string{`{"viec":[{"loai":"dan","noi_dung":"Trả lời ngắn, tối đa 2 câu."}]}`}
	r.say("nói ngắn thôi")
	press(fmt.Sprintf("%srn:%d", assistPrefix, last()), "42") // thôi
	r.say("nói ngắn thôi")
	press(fmt.Sprintf("%sry:%d", assistPrefix, last()), "42")
	if b := assistBookGet(); len(b.Rules) != 2 || b.Rules[1] != "Trả lời ngắn, tối đa 2 câu." {
		t.Fatalf("%+v", b.Rules)
	}
	cmd := func(text string) {
		handleMessage(r.cfg, &tgIncoming{MessageID: 900, Date: time.Now().Unix(), Text: text, From: user("42"), Chat: tgChat{ID: json.RawMessage(`"42"`)}}, time.Now())
		aiWG.Wait()
	}
	cmd("/tl")
	if !strings.Contains(r.log(), "D2.\\u003c/b\\u003e Trả lời ngắn") {
		t.Error(r.log())
	}
	cmd("/tl bo d1")
	if b := assistBookGet(); len(b.Rules) != 1 || b.Rules[0] != "Trả lời ngắn, tối đa 2 câu." {
		t.Errorf("%+v", b.Rules)
	}
	// điều dặn có số điện thoại, dài quá: không ghi
	r.ai = []string{`{"viec":[{"loai":"dan","noi_dung":"Gọi 0900000001 khi cần"}]}`}
	r.say("dặn em cái này")
	if last() != 0 && assistRuleW[last()] == "Gọi 0900000001 khi cần" {
		t.Error("điều dặn có số điện thoại")
	}
	// đổi giọng điệu: chạy thẳng, kiểu lạ thì bỏ
	r.ai = []string{`{"viec":[{"loai":"giong","noi_dung":"nghiem 2"}]}`}
	r.say("nói nghiêm túc hơn đi em")
	if c := loadCfg(); c.AITone != "nghiem" || c.AIToneLvl != 2 || !strings.Contains(r.log(), "Em đổi giọng sang") {
		t.Errorf("%q %d", c.AITone, c.AIToneLvl)
	}
	for s, ok := range map[string]bool{"vui 1": true, "Cute 3": true, "nghiem 4": false, "lầy": false, "vui": false, "": false} {
		if _, _, got := toneOf(s); got != ok {
			t.Errorf("toneOf(%q) = %v", s, got)
		}
	}
	var b assistBook
	for i := 0; i < assistRulesMax+3; i++ {
		b.addRule(fmt.Sprint("điều ", i))
	}
	if len(b.Rules) != assistRulesMax || b.Rules[0] != "điều 3" {
		t.Error(b.Rules)
	}
}
