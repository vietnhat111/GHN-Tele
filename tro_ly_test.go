package main

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestAssistPure(t *testing.T) {
	for q, want := range map[string]bool{"Báo cáo xe": false, "tình hình xe sao rồi": false, "backlog nhiêu": false, "bao xe chưa": false,
		"báo cáo xe cho nhóm": true, "Chúc mừng năm mới mọi người đi em": true, "gửi bên đó đi": true, "nhắc anh em dọn kho": true, "báo cho thằng Tí mai nghỉ": true, "thông báo mai nghỉ": true} {
		if assistSendish(q) != want {
			t.Errorf("assistSendish(%q) = %v", q, !want)
		}
	}
	for q, want := range map[string]bool{"tắt xem số khách": true, "bật tra đơn cho nhóm": true, "xem backlog": true, "giảm tiếng huế lại": true, "nói ngắn thôi": true,
		"từ nay đừng gọi anh là sếp": true, "bớt biểu tượng": true, "chúc cả nhà năm mới": true, "hôm nay mấy xe": false, "ăn cơm chưa": false, "giá vàng hôm nay": false, "E viết bằng ngôn ngữ gì bot": false} {
		if assistWants(q) != want {
			t.Errorf("assistWants(%q) = %v", q, !want)
		}
	}
	if !assistFits("hôm nay mấy xe") || assistFits("/xe") || assistFits("  ") || assistFits(strings.Repeat("a", assistInMax+1)) {
		t.Error("assistFits")
	}
	for q, want := range map[string][2]bool{"ok": {true, false}, "Gửi đi em.": {true, false}, "OK gửi": {true, false}, "thôi": {false, true}, "Huỷ đi": {false, true},
		"ok anh hiểu rồi": {false, false}, "ngắn lại": {false, false}, "gửi cho anh file": {false, false}} {
		if yes, no := assistWord(q); yes != want[0] || no != want[1] {
			t.Errorf("%q → %v %v", q, yes, no)
		}
	}
	p, ok := assistParse(`ừ {"xem":[" backlog ","","don GRLTST01","a","b","c"],"viec":[{"loai":"gui_nhom","noi_dung":" Chúc cả nhà vui! "},{"loai":"xoa_het"},{"loai":"lenh"},{"loai":"lenh","lenh":"/in so"},{"loai":"hen_gio","noi_dung":""}],"tra_loi":" Dạ "} nhé`)
	if !ok || len(p.Look) != assistTools || p.Look[0] != "backlog" || len(p.Steps) != 2 || p.Steps[0].Text != "Chúc cả nhà vui!" || p.Steps[1].Cmd != "/in so" || p.Say != "Dạ" {
		t.Errorf("%+v", p)
	}
	if p, ok := assistParse(`{"chuyen":true}`); !ok || !p.Chat || len(p.Steps) != 0 {
		t.Error("chuyen")
	}
	for _, bad := range []string{``, `chịu`, `{"viec":"x"}`} {
		if _, ok := assistParse(bad); ok {
			t.Error("phải bỏ:", bad)
		}
	}
	if p, _ := assistParse(`{"viec":[{"loai":"gui_nhom","noi_dung":"` + strings.Repeat("a", assistTextMax+1) + `"}]}`); len(p.Steps) != 0 {
		t.Error("câu quá dài")
	}
	for raw, want := range map[string]string{
		"/backlog": "/backlog", "/Backlog  full": "/backlog full", "/xe ca 2": "/xe ca 2", "/don GRLTST01": "/don GRLTST01", "/in GRLTST01": "/in GRLTST01",
		"/don sdt tat": "/don sdt tat", "/in cuon 30m": "/in cuon 30m", "/gio 12:30": "/gio 12:30", "/caidat": "/caidat", "/khach GRLTST01": "/khach GRLTST01", "/nhatky": "/nhatky",
		// không bao giờ chạy bằng lời: PIN, cài bản mới, sao lưu, khoá, chữ lạ
		"/tat 1234": "", "/capnhat": "", "/saoluu": "", "/kythuat": "", "/tokentra abc": "", "/hoi gì đó": "", "/caidat x": "", "backlog": "", "": "",
		"/backlog; /tat 1": "", "/in GRLTST01\n/tat 1": "", "/don <b>": "", "/traweb tvly-ABCDEFGHIJKLMNOPQRSTUVWX": "",
	} {
		if cmd, ok := assistCmd(raw); cmd != want || ok != (want != "") {
			t.Errorf("%q → %q %v", raw, cmd, ok)
		}
	}
	for raw, want := range map[string][2]string{"backlog": {assistToolTon, ""}, "/ton": {assistToolTon, ""}, "don grltst01": {assistToolDon, "GRLTST01"}, "don": {}, "don a b": {},
		"web giá vàng hôm nay": {assistToolWeb, "giá vàng hôm nay"}, "web": {}, "nhip": {assistToolNhip, ""}, "khach GRLTST01": {}, "": {}} {
		if k, a := assistToolOf(raw); k != want[0] || a != want[1] {
			t.Errorf("%q → %q %q", raw, k, a)
		}
	}
	menu := assistMenu()
	for _, c := range []string{"/tat:", "/capnhat:", "/saoluu:"} {
		if strings.Contains(menu, c) {
			t.Error("bảng lệnh không được có", c)
		}
	}
	if !strings.Contains(menu, "/backlog") || !strings.Contains(menu, "/don:") {
		t.Error(menu)
	}
	s := assistPrompt("[LỆNH]\n/x: y\n", "3 xe", "[ANH ĐÃ DẠY]\nbài\n", []chatLine{{Name: "Bot", Text: "Dạ chúc anh…", Bot: true}}, "bản cũ", "· backlog:\n12 đơn\n", "gửi bên nhóm", time.Date(2027, 1, 1, 0, 29, 0, 0, time.Local))
	for _, w := range []string{"[LỆNH]\n/x: y", "[SỐ LIỆU KHO]\n3 xe", "[ANH ĐÃ DẠY]\nbài\n[ĐOẠN CHAT]", "Dạ chúc anh…", "[BẢN NHÁP]\nbản cũ", "[ĐÃ XEM]\n· backlog:\n12 đơn", "[CÂU NHẮN MỚI NHẤT CỦA CHỦ APP]\ngửi bên nhóm", "01/01/2027 00:29"} {
		if !strings.Contains(s, w) {
			t.Errorf("thiếu %q", w)
		}
	}
}

// assistRig: chat riêng chủ app (42), nhóm -100. AI giả trả lần lượt các câu trong *ai (hết thì lặp câu cuối).
type assistFake struct {
	*privRig
	ai      []string
	asked   int
	prompts []string
	looked  []string
	say     func(string)
}

func assistRig(t *testing.T) *assistFake {
	f := &assistFake{privRig: newPrivRig(t), ai: []string{`{"chuyen":true}`}}
	_ = updateCfg(func(c *Config) { c.AIEnabled = true })
	f.cfg = loadCfg()
	oldAI, oldLook, oldData := assistAI, assistLook, assistData
	assistAI = func(_ Config, prompt string, _ time.Time) (string, error) {
		f.mu.Lock()
		defer f.mu.Unlock()
		a := f.ai[min(f.asked, len(f.ai)-1)]
		f.asked++
		f.prompts = append(f.prompts, prompt)
		if a == "lỗi" {
			return "", errors.New("AI bận")
		}
		return a, nil
	}
	assistLook = func(_ Config, kind, arg string, _ time.Time) string {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.looked = append(f.looked, strings.TrimSpace(kind+" "+arg))
		return "Giao: 12 đơn, 3 đơn quá 48h"
	}
	assistData = func(Config, time.Time) string { return "Đang trong kho: 2 xe" }
	assistMu.Lock()
	assistNow = nil
	assistMu.Unlock()
	t.Cleanup(func() { assistAI, assistLook, assistData = oldAI, oldLook, oldData })
	id := 100
	f.say = func(text string) {
		id++
		f.mu.Lock()
		f.asked = 0
		f.mu.Unlock()
		m := &tgIncoming{MessageID: id, Date: time.Now().Unix(), Text: text, From: user("42"), Chat: tgChat{ID: json.RawMessage(`"42"`)}}
		if !assistTake(f.cfg, m, text, time.Now()) {
			t.Errorf("trợ lý không nhận %q", text)
		}
		aiWG.Wait()
	}
	return f
}

func TestAssistSendGroup(t *testing.T) {
	r := assistRig(t)
	press := func(data string, who string) {
		handleCallback(r.cfg, &tgCallback{ID: "1", From: user(who), Data: data, Message: &tgIncoming{MessageID: 500, Chat: tgChat{ID: json.RawMessage(`"42"`)}}}, time.Now())
		aiWG.Wait()
	}
	toGroup := func() int { return strings.Count(r.log(), `sendMessage|{"chat_id":"-100"`) }

	// hỏi han, trò chuyện: trợ lý không nhận, không tốn lượt đọc ý (2.147.1)
	for _, q := range []string{"hôm nay mấy xe", "ăn cơm chưa em", "giá vàng hôm nay", "Báo cáo tình hình hôm nay"} {
		if assistTake(r.cfg, &tgIncoming{MessageID: 1, Text: q, From: user("42"), Chat: tgChat{ID: json.RawMessage(`"42"`)}}, q, time.Now()) {
			t.Errorf("%q không phải sai bảo mà trợ lý nhận", q)
		}
	}
	aiWG.Wait()
	if r.asked != 0 || toGroup() != 0 {
		t.Fatal("không được tốn lượt đọc ý")
	}
	r.ai = []string{`{"viec":[{"loai":"gui_nhom","noi_dung":"Em chúc cả nhà năm mới an khang <3"}],"tra_loi":"Dạ em soạn rồi nè anh."}`}
	r.say("Chúc mừng năm mới mọi người đi em")
	s := r.log()
	if toGroup() != 0 || !strings.Contains(s, "Em gửi vào nhóm câu này nha anh") || !strings.Contains(s, "an khang \\u0026lt;3") || !strings.Contains(s, assistPrefix+"ok:") || !strings.Contains(s, "Dạ em soạn rồi nè anh.") {
		t.Fatal("phải đưa bản nháp, chưa gửi nhóm:", s)
	}
	press(assistPrefix+"ok:"+assistPending(time.Now()).id, "7") // người khác bấm
	if toGroup() != 0 || assistPending(time.Now()) == nil {
		t.Fatal("người lạ bấm mà bot gửi")
	}
	r.ai = []string{`{"viec":[{"loai":"gui_nhom","noi_dung":"Chúc cả nhà năm mới vui!"}]}`}
	r.say("ngắn lại chút")
	if j := assistPending(time.Now()); j == nil || j.text != "Chúc cả nhà năm mới vui!" || toGroup() != 0 || !strings.Contains(r.log(), "xem bản mới bên dưới") {
		t.Fatalf("%+v", j)
	}
	if last := r.prompts[len(r.prompts)-1]; !strings.Contains(last, "[BẢN NHÁP]\nEm chúc cả nhà năm mới an khang") || !strings.Contains(last, "em đưa anh bản nháp gửi nhóm") {
		t.Error("AI phải thấy bản nháp cũ và việc bot vừa làm:", last)
	}
	assistMu.Lock()
	assistNow.at = time.Now().Add(-20 * time.Minute) // để lâu vẫn «ok» được
	assistMu.Unlock()
	r.say("ok")
	if toGroup() != 1 || !strings.Contains(r.log(), `"text":"Chúc cả nhà năm mới vui!"`) || !strings.Contains(r.log(), "Em đã gửi vào nhóm lúc") || assistPending(time.Now()) != nil {
		t.Fatal(r.log())
	}
	r.ai = []string{`{"chuyen":true}`}
	_ = assistTake(r.cfg, &tgIncoming{MessageID: 2, Text: "ok", From: user("42"), Chat: tgChat{ID: json.RawMessage(`"42"`)}}, "ok", time.Now()) // hết bản nháp rồi: «ok» không gửi gì nữa
	aiWG.Wait()
	if toGroup() != 1 {
		t.Error("gửi 2 lần")
	}
	// thôi bằng lời, thôi bằng nút, nút cũ
	r.ai = []string{`{"viec":[{"loai":"gui_nhom","noi_dung":"Mai kho nghỉ nha cả nhà"},{"loai":"gui_nhom","noi_dung":"bản thứ hai"}]}`}
	r.say("báo nhóm mai nghỉ")
	old := assistPending(time.Now())
	if old.text != "Mai kho nghỉ nha cả nhà" {
		t.Error("mỗi câu chỉ 1 bản nháp:", old.text)
	}
	r.say("thôi")
	press(assistPrefix+"ok:"+old.id, "42")
	if toGroup() != 1 || assistPending(time.Now()) != nil {
		t.Error("đã thôi mà vẫn gửi")
	}
	r.say("báo nhóm mai nghỉ")
	press(assistPrefix+"no:"+assistPending(time.Now()).id, "42")
	if toGroup() != 1 || assistPending(time.Now()) != nil {
		t.Error("bấm Thôi")
	}
	r.say("báo nhóm mai nghỉ")
	press(assistPrefix+"ok:"+assistPending(time.Now()).id, "42")
	if toGroup() != 2 {
		t.Error("bấm nút thì gửi")
	}
	// có số điện thoại thì không gửi; AI bận / trả lời lạ / không có việc thì không tự làm gì
	r.ai = []string{`{"viec":[{"loai":"gui_nhom","noi_dung":"Gọi khách 0900000001 giúp em"}]}`}
	r.say("nhắn nhóm gọi khách")
	if assistPending(time.Now()) != nil || !strings.Contains(r.log(), "có số điện thoại") {
		t.Error("bản nháp có số điện thoại")
	}
	// «báo cáo xe»: anh xin số liệu cho mình. AI có đòi soạn tin gửi nhóm thì bot cũng bỏ
	r.ai = []string{`{"viec":[{"loai":"gui_nhom","noi_dung":"Báo cáo tình hình xe hôm nay"}],"tra_loi":"Em soạn sẵn rồi, anh duyệt nhé."}`}
	r.say("xem báo cáo tình hình hôm nay")
	if assistPending(time.Now()) != nil || toGroup() != 2 || strings.Contains(r.log(), "anh duyệt nhé") {
		t.Error("anh không nhắc tới nhóm mà bot soạn tin gửi nhóm")
	}
	for _, a := range []string{"lỗi", "chịu", `{"chuyen":true}`, `{"tra_loi":"Dạ 5 xe"}`, `{"viec":[{"loai":"bay"}]}`} {
		r.ai = []string{a}
		r.say("báo nhóm mai nghỉ")
		if assistPending(time.Now()) != nil || toGroup() != 2 || strings.Contains(r.log(), "Dạ 5 xe") {
			t.Error("không được tự làm khi", a)
		}
	}
}

func TestAssistManySteps(t *testing.T) {
	r := assistRig(t)
	// xem backlog rồi mới soạn tin: 2 lượt AI, 1 lần xem, bản nháp có số lấy từ thứ đã xem
	r.ai = []string{`{"xem":["backlog","backlog","khach GRLTST01"]}`, `{"viec":[{"loai":"gui_nhom","noi_dung":"Cả nhà ơi còn 3 đơn giao quá 48h, mình xử lý giúp em nha"}],"tra_loi":"Dạ có 3 đơn quá 48h, em soạn tin rồi."}`}
	r.say("xem backlog, cái nào quá 48h thì nhắc nhóm")
	if r.asked != 2 || len(r.looked) != 1 || r.looked[0] != assistToolTon {
		t.Fatalf("asked=%d looked=%v", r.asked, r.looked)
	}
	if !strings.Contains(r.prompts[1], "[ĐÃ XEM]\n· backlog:\nGiao: 12 đơn, 3 đơn quá 48h") || !strings.Contains(r.prompts[1], "[SỐ LIỆU KHO]\nĐang trong kho: 2 xe") {
		t.Error(r.prompts[1])
	}
	if j := assistPending(time.Now()); j == nil || !strings.Contains(j.text, "3 đơn giao quá 48h") || !strings.Contains(r.log(), "Dạ có 3 đơn quá 48h") {
		t.Fatal(r.log())
	}
	r.say("thôi")
	// đã tự đi xem thì trợ lý tự trả lời, không cần việc nào
	r.ai = []string{`{"xem":["don GRLTST01"]}`, `{"tra_loi":"Dạ đơn đang ở kho mình."}`}
	r.say("đơn GRLTST01 sao rồi, coi giúp anh")
	if r.looked[len(r.looked)-1] != "don GRLTST01" || !strings.Contains(r.log(), "Dạ đơn đang ở kho mình.") {
		t.Error(r.log())
	}
	// AI cứ đòi xem hoài: dừng sau assistRounds lượt, không xem lại thứ đã xem
	n := len(r.looked)
	r.ai = []string{`{"xem":["nhip"]}`}
	r.say("coi nhịp xe")
	if r.asked != assistRounds || len(r.looked) != n+1 {
		t.Errorf("asked=%d looked=%v", r.asked, r.looked[n:])
	}
	// nhiều lệnh trong 1 câu, chạy thẳng; lệnh cấm thì từ chối riêng lệnh đó
	r.ai = []string{`{"viec":[{"loai":"lenh","lenh":"/don sdt bat"},{"loai":"lenh","lenh":"/tat 1234"},{"loai":"lenh","lenh":"/ma"}],"tra_loi":"Dạ em làm liền."}`}
	r.say("bật xem số khách cho nhóm rồi cho anh xem các dạng mã")
	s := r.log()
	if !loadCfg().DonPhone || !strings.Contains(s, "DẠNG MÃ ĐƠN BOT HIỂU") || !strings.Contains(s, "không làm bằng lời được") || !strings.Contains(s, "Dạ em làm liền.") {
		t.Error(s)
	}
	if last := chatRecent("42", 5, 2000, time.Now()); len(last) == 0 || !strings.Contains(last[len(last)-1].Text, "em chạy lệnh /ma") {
		t.Errorf("phải ghi lại việc đã làm: %+v", last)
	}
}
