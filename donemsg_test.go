package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestDoneEditsArrivedMessage(t *testing.T) {
	defer botTestDir(t)()
	sentRefs = nil
	editDelay = 0
	var calls []map[string]interface{}
	var methods []string
	tg := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var p map[string]interface{}
		_ = json.Unmarshal(b, &p)
		calls = append(calls, p)
		methods = append(methods, r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:])
		_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":777}}`))
	}))
	defer tg.Close()
	ot := tgBase
	tgBase = tg.URL
	defer func() { tgBase = ot }()
	cfg := Config{TelegramToken: "t", TelegramChat: "-100"}

	t0 := time.Date(2026, 12, 3, 12, 31, 0, 0, time.Local)
	a := inWarehouse("E261202", t0, "ARRIVED")
	a.RouteScheduleName = "MT_HU_01"
	// 1) gửi tin xe đến kho → nhớ message_id
	m := diffMessages(scanDiff{Arrived: []Transport{a}}, t0)[0]
	if m.Ref != "E261202" {
		t.Fatalf("tin xe đến phải mang mã chuyến: %+v", m)
	}
	deliver(cfg, outMsg{Text: m.Text, Ref: m.Ref, To: []chatTarget{{chat: "-100"}}})
	if !strings.Contains(m.Text, "\n📋 Chưa bàn giao") {
		t.Fatalf("tin xe đến thiếu dòng trạng thái:\n%s", m.Text)
	}
	// 2) quét: đang bàn giao → chưa xong
	s := newSeen()
	s.Day.Arrived["E261202"] = 10
	trackHandover(s, []Transport{a}, t0.Add(5*time.Minute), false, 90, true)
	b := a
	b.StopSessionStatus = "TRANSFERRED"
	trackHandover(s, []Transport{b}, t0.Add(49*time.Minute), false, 90, true)
	if len(s.JustDone) != 1 || s.JustDone[0].Mins != 49 {
		t.Fatalf("phải thấy xe vừa bàn giao xong sau 49 phút: %+v", s.JustDone)
	}
	out := diffMessages(scanDiff{Done: s.JustDone}, t0)
	if len(out) != 1 || len(out[0].Done) != 1 {
		t.Fatalf("còn tin xe đến để sửa → chỉ sửa, không gửi dòng bàn giao xong riêng: %+v", out)
	}
	if l := doneMsg(s.JustDone); !strings.Contains(l, "✅ <b>MT_HU_01</b> (E261202) bàn giao xong 13:20 · 49p") {
		t.Fatalf("dòng bàn giao xong: %s", l)
	}
	// 3) sửa tin cũ
	calls, methods = nil, nil
	deliver(cfg, out[0])
	if len(methods) != 1 || methods[0] != "editMessageText" || calls[0]["message_id"].(float64) != 777 {
		t.Fatalf("phải sửa đúng tin đã gửi: %v %v", methods, calls)
	}
	txt := calls[0]["text"].(string)
	if strings.Contains(txt, "Chưa bàn giao") || !strings.HasSuffix(txt, "\n✅ Đã bàn giao xong 13:20 · 49p") || !strings.Contains(txt, "XE ĐÃ ĐẾN KHO · 10 KIỆN</b>") {
		t.Errorf("nội dung sửa sai:\n%s", txt)
	}
	// 4) không sửa 2 lần; lần quét gốc không báo
	calls = nil
	deliver(cfg, out[0])
	if len(calls) != 0 {
		t.Error("đã sửa rồi thì thôi")
	}
	s2 := newSeen()
	trackHandover(s2, []Transport{b}, t0, true, 90, true)
	if len(s2.JustDone) != 0 {
		t.Error("lần quét gốc / xe xong trước khi app thấy → không báo")
	}
}
