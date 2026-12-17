package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestDropRepeatArrivals(t *testing.T) {
	seen := newSeen()
	now := time.Date(2026, 12, 17, 19, 31, 0, 0, time.Local)
	a := Transport{PartnerTransportationCode: "E261216I2GSG2UI"}
	if got := dropRepeatArrivals(seen, []Transport{a}, now); len(got) != 1 {
		t.Fatal("lần đầu phải báo")
	}
	for _, d := range []time.Duration{30 * time.Second, 2 * time.Minute, 30 * time.Minute} {
		if got := dropRepeatArrivals(seen, []Transport{a}, now.Add(d)); len(got) != 0 {
			t.Errorf("sau %v không được báo lại", d)
		}
	}
	if got := dropRepeatArrivals(seen, []Transport{a}, now.Add(3*time.Hour)); len(got) != 1 {
		t.Error("lượt về thật (cách xa) vẫn báo")
	}
	if got := dropRepeatArrivals(seen, []Transport{a}, now.Add(30*time.Hour)); len(got) != 1 || len(seen.Said) != 1 {
		t.Error("mục cũ quá 1 ngày phải dọn")
	}
}

// Tin xe đến kho: lỗi định dạng → gửi dạng chữ thường vẫn nhớ mã tin; gửi lại cùng chuyến tới cùng nơi bị chặn.
func TestDeliverNoDuplicateArrival(t *testing.T) {
	defer botTestDir(t)()
	var sends int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if strings.Contains(r.URL.Path, "sendMessage") {
			if strings.Contains(string(b), "parse_mode") {
				w.WriteHeader(400)
				w.Write([]byte(`{"ok":false,"error_code":400,"description":"Bad Request: can't parse entities: test"}`))
				return
			}
			atomic.AddInt32(&sends, 1)
		}
		w.Write([]byte(`{"ok":true,"result":{"message_id":77}}`))
	}))
	defer srv.Close()
	old := tgBase
	tgBase = srv.URL
	defer func() { tgBase = old }()
	c := Config{TelegramToken: "x", TelegramPersonal: "9"}
	m := loud("🟠 XE ĐÃ ĐẾN KHO").as("den")
	m.Ref, m.To = "E1", []chatTarget{{chat: "9"}}
	deliver(c, m)
	deliver(c, m) // lần quét sau lại dựng đúng tin này
	if sends != 1 {
		t.Fatalf("chỉ được gửi 1 lần, gửi %d", sends)
	}
	if !sentRecently("E1", "9", time.Now()) {
		t.Error("gửi dạng chữ thường vẫn phải nhớ mã tin")
	}
}
