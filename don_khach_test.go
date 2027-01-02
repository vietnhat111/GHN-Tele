package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestDonCardWithKhach(t *testing.T) {
	defer botTestDir(t)()
	var mu sync.Mutex
	var out []map[string]interface{} // tin gửi, sửa, trả lời nút
	khachHit, khachBody := 0, khachSample
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch r.URL.Path {
		case khachPath:
			khachHit++
			_, _ = w.Write([]byte(khachBody))
			return
		case donCollectPath:
			_, _ = w.Write([]byte(donCollectSample))
			return
		case donPath:
			_, _ = w.Write([]byte(donSample))
			return
		}
		var p map[string]interface{}
		b, _ := io.ReadAll(r.Body)
		if _ = json.Unmarshal(b, &p); p["text"] != nil {
			p["_"] = r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
			out = append(out, p)
		}
		_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":88}}`))
	}))
	defer srv.Close()
	oi, ot, oo := intemBase, tgBase, dsKhoBase
	intemBase, tgBase, dsKhoBase = srv.URL, srv.URL, srv.URL
	reset := func() {
		khachMu.Lock()
		khachHits = nil
		khachMu.Unlock()
		donMu.Lock()
		donCache, donHits, donAny = map[string]donCached{}, nil, time.Time{}
		donMu.Unlock()
	}
	reset()
	defer func() { intemBase, tgBase, dsKhoBase = oi, ot, oo; reset() }()
	cfg := Config{Session: "S", LocationID: "22127000", TelegramToken: "T", TelegramChat: "-100", TelegramPersonal: "42", DonGroup: true}
	_ = saveCfg(cfg)
	last := func() map[string]interface{} {
		aiWG.Wait()
		mu.Lock()
		defer mu.Unlock()
		if len(out) == 0 {
			return map[string]interface{}{"text": ""}
		}
		return out[len(out)-1]
	}
	say := func(chat, text string) {
		handleMessage(cfg, &tgIncoming{MessageID: 9, Text: text, From: user("42"), Chat: tgChat{ID: json.RawMessage(chat)}}, time.Now())
	}
	press := func(who, chat string) map[string]interface{} {
		handleCallback(cfg, &tgCallback{ID: "1", From: user(who), Data: donKhachPrefix + "GRLTST01", Message: &tgIncoming{MessageID: 88, Chat: tgChat{ID: json.RawMessage(chat)}}}, time.Now())
		return last()
	}

	say("42", "/don GRLTST01")
	p := last()
	txt := htmlToPlain(p["text"].(string))
	if !strings.HasPrefix(txt, "📦 GRLTST01 · Đã giao\n👤 Khách <Mẫu>\n📤 ") || strings.Contains(txt, "0900") || p["protect_content"] == true || p["reply_markup"] == nil {
		t.Fatalf("%q %v", txt, p)
	}
	if l := loadDelLocked(); len(l) != 1 || l[0].Mins != 10 {
		t.Errorf("phải tự xoá: %+v", l)
	}
	if c := donCache["GRLTST01"]; strings.Contains(donPlain(c.d, "22127000"), "Khách") {
		t.Error("kết quả nhóm và AI đọc không được có tên khách")
	}
	khachMu.Lock()
	khachHits = nil
	khachMu.Unlock()
	if p = press("42", "42"); p["_"] != "editMessageText" || !strings.Contains(p["text"].(string), "0900000001") ||
		strings.Contains(fmt.Sprint(p["reply_markup"]), donKhachPrefix) || !strings.Contains(fmt.Sprint(p["reply_markup"]), khachAddrPre+"GRLTST01") { // còn lại nút địa chỉ
		t.Errorf("số phải hiện trong chính tin đó: %v", p)
	}
	n := khachHit
	for _, c := range [][2]string{{"7", "-100"}, {"42", "-100"}, {"7", "42"}} {
		if p = press(c[0], c[1]); strings.Contains(p["text"].(string), "0900") && p["_"] != "editMessageText" || khachHit != n {
			t.Errorf("%v không được xem: %v", c, p)
		}
	}

	// trong nhóm: chỉ thông tin đơn
	handleDon(cfg, chatTarget{chat: "-100"}, true, []string{"GRLTST01"}, 9)
	for i := 0; i < 100 && !strings.Contains(last()["text"].(string), "📦"); i++ {
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(50 * time.Millisecond)
	if p = last(); p["chat_id"] != "-100" || strings.Contains(p["text"].(string), "👤") || khachHit != n {
		t.Errorf("nhóm không được có tên khách: %v", p)
	}

	// không lấy được tên: vẫn có thông tin đơn, không báo lỗi
	reset()
	mu.Lock()
	khachBody = `{"code":400}`
	mu.Unlock()
	say("42", "/don GRLTST01")
	if p = last(); !strings.Contains(p["text"].(string), "Đã giao") || strings.Contains(p["text"].(string), "👤") || strings.Contains(p["text"].(string), "⚠️") || p["protect_content"] == true {
		t.Errorf("%v", p)
	}
	if donKhachCode(cfg, chatTarget{chat: "42"}, true, []string{"GRLTST01", "GRLTST02"}) != "" {
		t.Error("nhiều mã thì không kèm khách")
	}
}
