package main

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeGHN: server giả trả 2 tab theo dữ liệu test đặt sẵn.
type fakeGHN struct {
	mu      sync.Mutex
	arrived []Transport
	upcom   []Transport
	fail    bool
}

func (f *fakeGHN) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail {
		w.WriteHeader(502)
		_, _ = w.Write([]byte("bad gateway"))
		return
	}
	var body struct {
		Offset int `json:"offset"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	list := f.arrived
	if strings.Contains(r.URL.Path, "upcoming") {
		list = f.upcom
	}
	if body.Offset > 0 {
		list = nil
	}
	_ = json.NewEncoder(w).Encode(ArrivedResp{Status: "OK", Data: []ArrivedData{{List: list}}})
}

func (f *fakeGHN) set(arr, up []Transport) {
	f.mu.Lock()
	f.arrived, f.upcom, f.fail = arr, up, false
	f.mu.Unlock()
}

func TestPollLiveOverHTTP(t *testing.T) {
	old := exeDir
	exeDir = t.TempDir()
	logPath = exeDir + "/test.log"
	defer func() { exeDir = old }()

	ghn := &fakeGHN{}
	srv := httptest.NewServer(ghn)
	defer srv.Close()

	var tgMu sync.Mutex
	var sent []string
	tg := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var p map[string]interface{}
		_ = json.Unmarshal(b, &p)
		tgMu.Lock()
		sent = append(sent, plain(p["text"].(string)))
		tgMu.Unlock()
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer tg.Close()

	oa, ot := apiBase, tgBase
	apiBase, tgBase = srv.URL, tg.URL
	defer func() { apiBase, tgBase = oa, ot }()

	exp := `{"expired":"` + time.Now().Add(48*time.Hour).Format(time.RFC3339) + `"}`
	cfg := Config{
		Session:    "h." + base64.RawURLEncoding.EncodeToString([]byte(exp)) + ".s",
		LocationID: "1", TelegramToken: "t", TelegramChat: "-1",
		AutoSession: boolPtr(false),
		Shifts:      "off", // không chia ca → không dồn tin theo ca, test không phụ thuộc giờ chạy
	}
	seen := newSeen()
	alertsClear()
	netRecovered(time.Now())
	now := time.Now()

	// 1. gốc: im lặng
	ghn.set([]Transport{trip("OLD", 1)}, []Transport{tripAt("A", now.Add(time.Hour))})
	_, _, msgs, ok := pollLive(&cfg, seen, true)
	if !ok || len(msgs) != 0 {
		t.Fatalf("lần gốc: ok=%v msgs=%v", ok, msgs)
	}

	// 2. xe B mới + A đổi kiện
	a2 := tripAt("A", now.Add(time.Hour))
	a2.WillDropOff.NumOfPkg = 63
	ghn.set([]Transport{trip("OLD", 1)}, []Transport{a2, tripAt("B", now.Add(2*time.Hour))})
	_, _, msgs, ok = pollLive(&cfg, seen, false)
	joined := strings.Join(texts(msgs), "\n---\n")
	if !ok || len(msgs) != 2 || !strings.Contains(joined, "XE SẮP ĐẾN KHO") || !strings.Contains(joined, "TĂNG MẠNH 60 KIỆN</b>\n🚚 Chuyến: <b>A</b>\n") || !strings.Contains(joined, "📦 Tổng: 3 → <b>63</b> kiện\n   • Bao cần rã: <b>63</b>") {
		t.Fatalf("vòng 2 sai:\n%s", joined)
	}

	// 3. GHN lỗi → 1 cảnh báo, vòng sau lỗi tiếp → không cảnh báo nữa
	ghn.mu.Lock()
	ghn.fail = true
	ghn.mu.Unlock()
	count := func() int {
		tgMu.Lock()
		defer tgMu.Unlock()
		n := 0
		for _, m := range sent {
			if strings.Contains(m, "mất kết nối GHN") {
				n++
			}
		}
		return n
	}
	_, _, _, ok = pollLive(&cfg, seen, false)
	_, _, _, ok2 := pollLive(&cfg, seen, false)
	if ok || ok2 || count() != 0 {
		t.Fatalf("lỗi 2 lần (chớp nhoáng) chưa được báo: ok=%v,%v báo=%d", ok, ok2, count())
	}
	netMu.Lock()
	netSince = netSince.Add(-6 * time.Minute) // giả như đã lỗi 6 phút
	netMu.Unlock()
	pollLive(&cfg, seen, false) // lỗi ≥ 5 phút → báo
	pollLive(&cfg, seen, false) // → không báo lại (1 lần/giờ)
	if count() != 1 {
		t.Fatalf("lỗi ≥ 5 phút phải báo đúng 1 lần, được %d", count())
	}
	tgMu.Lock()
	last := sent[len(sent)-1]
	tgMu.Unlock()
	if !strings.Contains(last, "máy chủ GHN đang lỗi") || strings.Contains(last, "http://") {
		t.Errorf("tin lỗi phải dễ hiểu, không có link kỹ thuật:\n%s", last)
	}

	snap, _ := json.Marshal(seen)
	before := newSeen()
	_ = json.Unmarshal(snap, before)

	// 4. khỏi lỗi: A vào kho → tin "kết nối lại" + 🟠
	ghn.set([]Transport{trip("OLD", 1), a2}, []Transport{tripAt("B", now.Add(2*time.Hour))})
	_, _, msgs, ok = pollLive(&cfg, seen, false)
	joined = strings.Join(texts(msgs), "\n---\n")
	if !ok || !strings.Contains(joined, "Đã kết nối lại") || !strings.Contains(joined, "ĐÃ ĐẾN KHO") {
		t.Fatalf("vòng 4 sai:\n%s", joined)
	}
	if seen.Day.Arrived["A"] != 63 || !seen.Day.Pending {
		t.Errorf("số liệu tổng kết sai: %+v", seen.Day)
	}

	// 5a. tắt máy TRƯỚC khi tin được ghi: bật lại quét tiếp thì vẫn báo xe A đã đến
	if err := os.Remove(seenFile()); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if before.Arrived["A"] != 0 {
		t.Fatal("ảnh chụp sai")
	}
	saveSeen(before)
	crashed := loadSeen()
	_, _, again, _ := pollLive(&cfg, crashed, false)
	if !strings.Contains(strings.Join(texts(again), "\n"), "ĐÃ ĐẾN KHO") {
		t.Errorf("mất tin xe đến khi tắt máy giữa chừng: %q", texts(again))
	}
	// 5b. ghi cùng lúc trạng thái + tin → tin nằm trên đĩa, seen.json đọc lại được để tiếp tục
	commitMsgs(seen, msgs)
	if n := len(outboxPeek()); n != len(msgs) {
		t.Errorf("hàng đợi có %d tin, cần %d", n, len(msgs))
	}
	re := loadSeen()
	if _, ok := re.Arrived["A"]; !ok || re.Sig["B"] == "" || !re.Day.Pending {
		t.Errorf("seen.json đọc lại thiếu dữ liệu: %+v", re)
	}
	if !canResume(re, lastScanTime(), time.Now()) {
		t.Error("vừa quét xong thì bật lại phải được tiếp tục")
	}
}

func texts(m []outMsg) []string {
	var out []string
	for _, x := range m {
		out = append(out, x.Text)
	}
	return out
}
