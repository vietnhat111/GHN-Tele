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
	var b assistBook
	b.addLesson(assistLesson{Q: "chốt sổ", Do: "chạy /in so"})
	b.addLesson(assistLesson{Q: "Chốt sổ!", Do: "chạy /backlog"}) // cùng câu: thay
	if len(b.Lessons) != 1 || b.Lessons[0].Do != "chạy /backlog" {
		t.Errorf("%+v", b)
	}
	for i := 0; i < assistLessonsMax+5; i++ {
		b.addLesson(assistLesson{Q: fmt.Sprint("câu ", i), Do: "x"})
	}
	if len(b.Lessons) != assistLessonsMax {
		t.Error(len(b.Lessons))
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
	lastDraft := func() (id int) {
		learnMu.Lock()
		defer learnMu.Unlock()
		for k := range assistDraft {
			id = k
		}
		return id
	}
	// dưới câu trợ lý trả lời chỉ có nút 👎
	r.ai = []string{`{"viec":[{"loai":"lenh","lenh":"/ma"}],"tra_loi":"Dạ đây anh."}`}
	r.say("cho anh xem các dạng mã")
	turn, _ := assistTurnOf(0)
	if !strings.Contains(r.log(), fmt.Sprintf("%sdn:%d", assistPrefix, turn.id)) || strings.Contains(r.log(), assistPrefix+"up:") || turn.sig != "lenh:/ma" {
		t.Fatalf("phải có nút 👎, không có 👍: %+v", turn)
	}
	// 👎 → anh nói cách đúng (câu này không đưa AI đọc) → ✅ mới nhớ → lượt sau AI thấy bài
	press(fmt.Sprintf("%sdn:%d", assistPrefix, turn.id), "7") // người lạ
	if strings.Contains(r.log(), "Đúng ra em phải làm gì anh?") {
		t.Fatal("người lạ bấm 👎 mà bot hỏi lại")
	}
	press(fmt.Sprintf("%sdn:%d", assistPrefix, turn.id), "42")
	if !strings.Contains(r.log(), "Đúng ra em phải làm gì anh?") || !strings.Contains(r.log(), "chạy /ma") {
		t.Fatal(r.log())
	}
	r.say("chạy /ma doi rồi gửi anh")
	if r.asked != 0 || len(assistBookGet().Lessons) != 0 || !strings.Contains(r.log(), "Em ghi bài này nha anh") {
		t.Fatal("câu sửa không được đưa AI đọc, chưa ✅ chưa nhớ:", r.asked)
	}
	press(fmt.Sprintf("%sly:%d", assistPrefix, lastDraft()), "42")
	if b := assistBookGet(); len(b.Lessons) != 1 || b.Lessons[0].Q != "cho anh xem các dạng mã" || b.Lessons[0].Do != "chạy /ma doi rồi gửi anh" {
		t.Fatalf("%+v", b)
	}
	r.say("cho anh xem các dạng mã")
	if last := r.prompts[len(r.prompts)-1]; !strings.Contains(last, "[ANH ĐÃ DẠY]\nKhi anh nói «cho anh xem các dạng mã» → chạy /ma doi rồi gửi anh") {
		t.Error("AI phải thấy bài đã dạy:", last)
	}
	// /tl sai rồi «thôi», ❌ bài, câu dạy có số điện thoại: không ghi gì
	cmd("/tl sai")
	r.say("thôi")
	cmd("/tl sai")
	r.say("gọi 0900000001")
	cmd("/tl sai")
	r.say("chạy /backlog")
	press(fmt.Sprintf("%sln:%d", assistPrefix, lastDraft()), "42")
	if len(assistBookGet().Lessons) != 1 {
		t.Errorf("%+v", assistBookGet().Lessons)
	}
	cmd("/tl")
	if !strings.Contains(r.log(), "Bài đã dạy: \\u003cb\\u003e1") || strings.Contains(r.log(), "Câu mẫu") {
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
