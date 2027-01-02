package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

const khachSample = `{"code":200,"message":"Thao tác thành công","data":{"receiver_name":"Khách <Mẫu>","receiver_phone":"0900000001"},"status":"OK"}`

func TestKhachParse(t *testing.T) {
	if n, tel, err := khachParse(200, []byte(khachSample), false); err != nil || n != "Khách <Mẫu>" || tel != "" {
		t.Errorf("hỏi tên thì không đọc số: %q %q %v", n, tel, err)
	}
	if _, tel, _ := khachParse(200, []byte(khachSample), true); tel != "0900000001" {
		t.Error(tel)
	}
	if n, tel, err := khachParse(200, []byte(`{"code":200,"data":{"receiver_name":"A","receiver_phone":"090***001"}}`), true); err != nil || n != "A" || tel != "" {
		t.Error("số bị che thì bỏ:", tel, err)
	}
	for _, c := range []struct {
		st   int
		body string
	}{{401, `{}`}, {403, khachSample}, {200, `{"code":400,"message":"lỗi"}`}, {200, `{"code":200,"data":{"receiver_name":"*******"}}`}, {200, `<html>`}} {
		if n, tel, err := khachParse(c.st, []byte(c.body), true); err == nil || n+tel != "" {
			t.Errorf("%d %s → %q", c.st, c.body, n)
		}
	}
	for in, want := range map[string]int{"tên khách GRLTST01": 1, "GRLTST01 khách tên gì": 1, "tra GRLTST01": 0, "tên khách là gì": 0, "khách GRLTST01 tới chưa": 0} {
		if got, phone := khachIntent(in); len(got) != want || phone {
			t.Errorf("%q → %v", in, got)
		}
	}
	for _, in := range []string{"sđt khách GRLTST01", "số điện thoại khách GRLTST01", "GRLTST01 cho xin sdt người nhận"} {
		if got, phone := khachIntent(in); len(got) != 1 || !phone {
			t.Errorf("%q → %v %v", in, got, phone)
		}
	}
}

func TestKhachOwnerPrivateOnly(t *testing.T) {
	defer botTestDir(t)()
	var mu sync.Mutex
	var sent []map[string]interface{}
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.URL.Path == khachPath {
			hits++
			_, _ = w.Write([]byte(khachSample))
			return
		}
		if strings.HasSuffix(r.URL.Path, "/sendMessage") {
			var p map[string]interface{}
			b, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(b, &p)
			sent = append(sent, p)
		}
		_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":77}}`))
	}))
	defer srv.Close()
	oi, ot := intemBase, tgBase
	intemBase, tgBase = srv.URL, srv.URL
	khachHits = nil
	defer func() { intemBase, tgBase, khachHits = oi, ot, nil }()
	cfg := Config{Session: "S", LocationID: "22127000", TelegramToken: "T", TelegramChat: "-100", TelegramPersonal: "42"}
	_ = saveCfg(cfg)
	say := func(who, chat, typ, text string) map[string]interface{} {
		handleMessage(cfg, &tgIncoming{MessageID: 9, Text: text, From: user(who), Chat: tgChat{ID: json.RawMessage(chat), Type: typ}}, time.Now())
		aiWG.Wait()
		mu.Lock()
		defer mu.Unlock()
		return sent[len(sent)-1]
	}
	for _, c := range [][2]string{{"42", "-100"}, {"7", "-100"}} {
		for _, q := range []string{"/khach GRLTST01", "bot ơi tên khách GRLTST01", "bot ơi sđt khách GRLTST01"} {
			if p := say(c[0], c[1], "supergroup", q); p["text"] != khachPrivate {
				t.Errorf("%v %q: %v", c, q, p["text"])
			}
		}
	}
	if hits != 0 {
		t.Fatal("trong nhóm thì không được gọi GHN")
	}
	p := say("42", "42", "private", "/khach grltst01")
	txt := p["text"].(string)
	if hits != 1 || !strings.Contains(txt, "GRLTST01</b>: Khách &lt;Mẫu&gt;") || strings.Contains(txt, "0900") || p["protect_content"] != true {
		t.Fatalf("%d %v", hits, p)
	}
	if l := loadDelLocked(); len(l) != 1 || l[0].ID != 77 || l[0].Mins != 10 {
		t.Errorf("phải tự xoá sau 10 phút: %+v", l)
	}
	if p := say("42", "42", "private", "tên khách GRLTST01"); hits != 1 || !strings.Contains(p["text"].(string), "chờ vài giây") {
		t.Errorf("gọi dồn: %d %v", hits, p["text"])
	}
	press := func(who, chat string) string {
		khachMu.Lock()
		khachHits = nil
		khachMu.Unlock()
		handleCallback(cfg, &tgCallback{ID: "1", From: user(who), Data: khachPrefix + "GRLTST01", Message: &tgIncoming{MessageID: 77, Chat: tgChat{ID: json.RawMessage(chat)}}}, time.Now())
		aiWG.Wait()
		mu.Lock()
		defer mu.Unlock()
		return sent[len(sent)-1]["text"].(string)
	}
	if p["reply_markup"] == nil {
		t.Error("phải có nút hiện số")
	}
	if s := press("7", "-100") + press("42", "-100"); hits != 1 || strings.Contains(s, "0900") {
		t.Error("người khác / trong nhóm bấm thì không được gọi GHN", hits)
	}
	if s := press("42", "42"); hits != 2 || !strings.Contains(s, "0900000001") {
		t.Error(hits, s)
	}
	mu.Lock()
	if sent[len(sent)-1]["protect_content"] != true {
		t.Error("tin có số phải cấm chuyển tiếp")
	}
	mu.Unlock()
	if len(loadDelLocked()) != 2 {
		t.Error("tin có số phải tự xoá")
	}
	if s, _ := khachReply(cfg, []string{"GRLTST01", "GRLTST02"}, true, time.Now()); !strings.Contains(s, "Mỗi lần tra 1 mã") {
		t.Error(s)
	}
	_ = filepath.WalkDir(exeDir, func(path string, d os.DirEntry, _ error) error { // không để lại gì trên đĩa
		if b, err := os.ReadFile(path); err == nil && (strings.Contains(string(b), "Mẫu>") || strings.Contains(string(b), "0900000001")) {
			t.Error("lộ thông tin khách trong", path)
		}
		return nil
	})
}

// GHN che tên nhưng vẫn trả số: có số là đủ để gọi. Che cả hai thì báo rõ.
func TestKhachNameHidden(t *testing.T) {
	name, tel, err := khachParse(200, []byte(`{"code":200,"data":{"receiver_name":"***","receiver_phone":"0900000001"}}`), true)
	if err != nil || name != khachHidden || tel != "0900000001" {
		t.Error(name, tel, err)
	}
	if _, _, err = khachParse(200, []byte(`{"code":200,"data":{"receiver_name":"***","receiver_phone":"***"}}`), true); err == nil {
		t.Error("che cả hai phải báo")
	}
}
