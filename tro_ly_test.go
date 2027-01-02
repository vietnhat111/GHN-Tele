package main

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestAssistIntent(t *testing.T) {
	for q, want := range map[string]bool{
		"Chúc mừng năm mới mọi người bên nhóm đi em": true, "gửi bên nhóm": true, "nhắc anh em dọn kho giúp anh": true,
		"báo nhóm mai nghỉ": true, "tắt xem số khách đi em": true, "bật tra đơn cho nhóm": true, "xem backlog": true,
		"nhóm có mấy người?": false, "hôm nay mấy xe": false, "giá vàng hôm nay": false, "/backlog": false, "": false,
		"anh em hôm nay mệt ghê": false, "xe QB tới chưa": false, "em ăn cơm chưa": false,
	} {
		if got := assistIntent(q, false); got != want {
			t.Errorf("%q → %v", q, got)
		}
	}
	if !assistIntent("ngắn lại chút", true) || assistIntent("/xe", true) || assistIntent(strings.Repeat("a ", 300), true) {
		t.Error("đang có bản nháp")
	}
	for q, want := range map[string][2]bool{"ok": {true, false}, "Gửi đi em.": {true, false}, "OK gửi": {true, false}, "thôi": {false, true}, "Huỷ đi": {false, true},
		"ok anh hiểu rồi": {false, false}, "ngắn lại": {false, false}, "gửi cho anh file": {false, false}} {
		if yes, no := assistWord(q); yes != want[0] || no != want[1] {
			t.Errorf("%q → %v %v", q, yes, no)
		}
	}
}

func TestAssistParseAndCmd(t *testing.T) {
	if p, ok := assistParse(`ừ {"viec":"gui_nhom","noi_dung":" Chúc cả nhà năm mới vui! "} nhé`); !ok || p.Kind != assistSend || p.Text != "Chúc cả nhà năm mới vui!" {
		t.Errorf("%+v", p)
	}
	for _, bad := range []string{``, `{}`, `{"viec":"xoa_het"}`, `{"viec":"gui_nhom","noi_dung":""}`, `{"viec":"lenh"}`, `{"viec":"gui_nhom","noi_dung":"` + strings.Repeat("a", assistTextMax+1) + `"}`} {
		if _, ok := assistParse(bad); ok {
			t.Error("phải bỏ:", clip(bad, 40))
		}
	}
	if p, ok := assistParse(`{"viec":"khong"}`); !ok || p.Kind != assistNone {
		t.Error("khong")
	}
	type r struct {
		cmd     string
		ask, ok bool
	}
	for raw, want := range map[string]r{
		"/backlog": {"/backlog", false, true}, "/Backlog  full": {"/backlog full", false, true}, "/xe ca 2": {"/xe ca 2", false, true},
		"/don GRLTST01": {"/don GRLTST01", false, true}, "/don so": {"/don so", false, true}, "/in so": {"/in so", false, true}, "/in": {"/in", false, true},
		"/caidat": {"/caidat", false, true}, "/viec": {"/viec", false, true}, "/ma": {"/ma", false, true},
		"/in GRLTST01": {"/in GRLTST01", true, true}, "/don sdt tat": {"/don sdt tat", true, true}, "/don nhom bat": {"/don nhom bat", true, true},
		"/in nhom tat": {"/in nhom tat", true, true}, "/viec bo 2": {"/viec bo 2", true, true}, "/ma bo PR": {"/ma bo PR", true, true}, "/loibinh": {"/loibinh", true, true},
		// không bao giờ chạy bằng lời: cần PIN, cài bản mới, thông tin khách, nhật ký, lệnh lạ, chữ lạ
		"/tat 1234": {}, "/capnhat": {}, "/khach GRLTST01": {}, "/nhatky": {}, "/caidat x": {}, "/xoahet": {}, "backlog": {}, "": {},
		"/backlog; /tat 1": {}, "/in GRLTST01\n/tat 1": {"/in GRLTST01 /tat 1", false, false}, "/don <b>": {},
	} {
		cmd, ask, ok := assistCmd(raw)
		if ok != want.ok || ok && (cmd != want.cmd || ask != want.ask) {
			t.Errorf("%q → %q ask=%v ok=%v", raw, cmd, ask, ok)
		}
	}
	p := assistPrompt([]chatLine{{Name: "Lê", Text: "chúc mừng năm mới"}, {Name: "Bot", Text: "Dạ chúc anh…", Bot: true}}, "bản cũ", "gửi bên nhóm", time.Date(2027, 1, 1, 0, 29, 0, 0, time.Local))
	for _, w := range []string{"[LỆNH]", "[ĐOẠN CHAT]", "Dạ chúc anh…", "[BẢN NHÁP]\nbản cũ", "[CÂU NHẮN MỚI NHẤT CỦA CHỦ APP]\ngửi bên nhóm", "01/01/2027 00:29"} {
		if !strings.Contains(p, w) {
			t.Errorf("thiếu %q", w)
		}
	}
}

// assistRig: chat riêng chủ app (42), nhóm -100, AI giả trả lời theo ý bài thử.
func assistRig(t *testing.T) (r *privRig, say func(string), ai *string, asked *int) {
	r = newPrivRig(t)
	_ = updateCfg(func(c *Config) { c.AIEnabled = true })
	r.cfg = loadCfg()
	reply, n := `{"viec":"khong"}`, 0
	old := assistAI
	assistAI = func(_ Config, prompt string, _ time.Time) (string, error) {
		n++
		if reply == "lỗi" {
			return "", errors.New("AI bận")
		}
		return reply, nil
	}
	assistMu.Lock()
	assistNow = nil
	assistMu.Unlock()
	t.Cleanup(func() { assistAI = old })
	id := 100
	say = func(text string) {
		id++
		m := &tgIncoming{MessageID: id, Date: time.Now().Unix(), Text: text, From: user("42"), Chat: tgChat{ID: json.RawMessage(`"42"`)}}
		if !assistTake(r.cfg, m, text, time.Now()) {
			r.mu.Lock()
			r.lines = append(r.lines, "KHÔNG NHẬN|"+text)
			r.mu.Unlock()
		}
		aiWG.Wait()
	}
	return r, say, &reply, &n
}

func TestAssistSendGroup(t *testing.T) {
	r, say, ai, asked := assistRig(t)
	press := func(data string, who string) {
		handleCallback(r.cfg, &tgCallback{ID: "1", From: user(who), Data: data, Message: &tgIncoming{MessageID: 500, Chat: tgChat{ID: json.RawMessage(`"42"`)}}}, time.Now())
		aiWG.Wait()
	}
	toGroup := func() int { return strings.Count(r.log(), `sendMessage|{"chat_id":"-100"`) }

	say("hôm nay mấy xe") // không phải ra lệnh: không tốn lượt AI đọc ý
	if *asked != 0 || !strings.Contains(r.log(), "KHÔNG NHẬN|hôm nay mấy xe") {
		t.Fatal("câu hỏi thường mà trợ lý nhận:", r.log())
	}
	*ai = `{"viec":"gui_nhom","noi_dung":"Em chúc cả nhà năm mới an khang <3"}`
	say("Chúc mừng năm mới mọi người bên nhóm đi em")
	s := r.log()
	if *asked != 1 || toGroup() != 0 || !strings.Contains(s, "Em gửi vào nhóm câu này nha anh") || !strings.Contains(s, "an khang \\u0026lt;3") || !strings.Contains(s, assistPrefix+"ok:") {
		t.Fatal("phải đưa bản nháp, chưa gửi nhóm:", s)
	}
	press(assistPrefix+"ok:"+assistPending(time.Now()).id, "7") // người khác bấm
	if toGroup() != 0 || assistPending(time.Now()) == nil {
		t.Fatal("người lạ bấm mà bot gửi")
	}
	*ai = `{"viec":"sua","noi_dung":"Chúc cả nhà năm mới vui!"}`
	say("ngắn lại chút")
	if j := assistPending(time.Now()); j == nil || j.text != "Chúc cả nhà năm mới vui!" || toGroup() != 0 || !strings.Contains(r.log(), "xem bản mới bên dưới") {
		t.Fatalf("%+v", j)
	}
	say("ok")
	if toGroup() != 1 || !strings.Contains(r.log(), `"text":"Chúc cả nhà năm mới vui!"`) || !strings.Contains(r.log(), "Em đã gửi vào nhóm lúc") || assistPending(time.Now()) != nil {
		t.Fatal(r.log())
	}
	say("ok") // hết bản nháp rồi: «ok» không gửi gì nữa
	if toGroup() != 1 {
		t.Error("gửi 2 lần")
	}
	// thôi bằng lời, thôi bằng nút, nút cũ
	*ai = `{"viec":"gui_nhom","noi_dung":"Mai kho nghỉ nha cả nhà"}`
	say("báo nhóm mai nghỉ")
	old := assistPending(time.Now()).id
	say("thôi")
	if toGroup() != 1 || assistPending(time.Now()) != nil {
		t.Error("thôi mà vẫn còn")
	}
	press(assistPrefix+"ok:"+old, "42")
	if toGroup() != 1 {
		t.Error("nút của bản đã bỏ mà vẫn gửi")
	}
	say("báo nhóm mai nghỉ")
	press(assistPrefix+"no:"+assistPending(time.Now()).id, "42")
	if toGroup() != 1 || assistPending(time.Now()) != nil {
		t.Error("bấm Thôi")
	}
	// bản nháp để lâu: «ok» bằng lời không tính, phải bấm nút
	say("báo nhóm mai nghỉ")
	assistMu.Lock()
	assistNow.at = time.Now().Add(-assistWordFor - time.Second)
	id := assistNow.id
	assistMu.Unlock()
	say("ok")
	if toGroup() != 1 || !strings.Contains(r.log(), "bấm nút ✅") {
		t.Error("«ok» muộn mà vẫn gửi")
	}
	press(assistPrefix+"ok:"+id, "42")
	if toGroup() != 2 {
		t.Error("bấm nút thì gửi")
	}
	// có số điện thoại thì không gửi; AI bận / trả lời lạ / không chắc thì không làm gì
	*ai = `{"viec":"gui_nhom","noi_dung":"Gọi khách 0900000001 giúp em"}`
	say("nhắn nhóm gọi khách")
	if assistPending(time.Now()) != nil || !strings.Contains(r.log(), "có số điện thoại") {
		t.Error("bản nháp có số điện thoại")
	}
	for _, a := range []string{"lỗi", "chịu", `{"viec":"khong"}`, `{"viec":"sua","noi_dung":"x"}`} {
		*ai = a
		say("báo nhóm mai nghỉ")
		if assistPending(time.Now()) != nil || toGroup() != 2 {
			t.Error("không được tự làm khi", a)
		}
	}
}

func TestAssistRunCommand(t *testing.T) {
	r, say, ai, _ := assistRig(t)
	*ai = `{"viec":"lenh","lenh":"/ma"}`
	say("xem các dạng mã em hiểu")
	if !strings.Contains(r.log(), "DẠNG MÃ ĐƠN BOT HIỂU") || assistPending(time.Now()) != nil {
		t.Fatal("lệnh chỉ xem thì chạy luôn:", r.log())
	}
	*ai = `{"viec":"lenh","lenh":"/don sdt bat"}`
	say("bật xem số khách cho nhóm")
	if loadCfg().DonPhone || !strings.Contains(r.log(), "/don sdt bat") || assistPending(time.Now()) == nil {
		t.Fatal("lệnh đổi cài đặt phải hỏi trước")
	}
	say("ok")
	if !loadCfg().DonPhone {
		t.Error("đồng ý rồi mà chưa chạy:", r.log())
	}
	*ai = `{"viec":"lenh","lenh":"/tat 1234"}`
	say("tắt bot đi em")
	if !strings.Contains(r.log(), "chưa làm bằng lời được") || assistPending(time.Now()) != nil {
		t.Error("lệnh cần PIN không được chạy bằng lời")
	}
}
