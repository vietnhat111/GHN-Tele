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
	if n, err := khachParse(200, []byte(khachSample)); err != nil || n != "Khách <Mẫu>" {
		t.Errorf("%q %v", n, err)
	}
	for _, c := range []struct {
		st   int
		body string
	}{{401, `{}`}, {403, khachSample}, {200, `{"code":400,"message":"lỗi"}`}, {200, `{"code":200,"data":{"receiver_name":"*******"}}`}, {200, `<html>`}} {
		if n, err := khachParse(c.st, []byte(c.body)); err == nil || n != "" {
			t.Errorf("%d %s → %q", c.st, c.body, n)
		}
	}
	for in, want := range map[string]int{"tên khách GRLTST01": 1, "GRLTST01 khách tên gì": 1, "tra GRLTST01": 0, "tên khách là gì": 0, "khách GRLTST01 tới chưa": 0} {
		if got := khachIntent(in); len(got) != want {
			t.Errorf("%q → %v", in, got)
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
		for _, q := range []string{"/khach GRLTST01", "bot ơi tên khách GRLTST01"} {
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
	if s, _ := khachReply(cfg, []string{"GRLTST01", "GRLTST02"}, time.Now()); !strings.Contains(s, "Mỗi lần tra 1 mã") {
		t.Error(s)
	}
	_ = filepath.WalkDir(exeDir, func(path string, d os.DirEntry, _ error) error { // không để lại gì trên đĩa
		if b, err := os.ReadFile(path); err == nil && (strings.Contains(string(b), "Mẫu>") || strings.Contains(string(b), "0900000001")) {
			t.Error("lộ thông tin khách trong", path)
		}
		return nil
	})
}
