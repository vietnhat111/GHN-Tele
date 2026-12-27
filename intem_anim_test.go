package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestPrintProgressText(t *testing.T) {
	for _, c := range []struct{ done, total, full int }{{0, 40, 0}, {1, 300, 1}, {20, 40, 5}, {39, 40, 9}, {40, 40, 10}, {0, 0, 0}} {
		b := printBar(c.done, c.total)
		if strings.Count(b, "🟧") != c.full || strings.Count(b, "🟧")+strings.Count(b, "⬜") != barCells {
			t.Errorf("%d/%d: %s", c.done, c.total, b)
		}
	}
	for want, got := range map[string]string{
		"":                      printEta(2, 40, time.Minute),
		"còn khoảng 3 phút":     printEta(10, 40, time.Minute),
		"còn chưa tới 1 phút":   printEta(38, 40, 4*time.Minute),
		"còn khoảng 2 phút":     printEta(10, 21, time.Minute),
		printEta(40, 40, 99999): "",
	} {
		if got != want {
			t.Errorf("%q ≠ %q", got, want)
		}
	}
	if s := printProgress("<b>x", 12, 40, "GRLTST12", 2*time.Minute); !strings.Contains(s, "12/40") || !strings.Contains(s, "&lt;b&gt;x") || !strings.Contains(s, "GRLTST12") || !strings.Contains(s, "Còn khoảng 5 phút") {
		t.Error(s)
	}
}

// animTap: Telegram giả, kể lại tên các lệnh. bad = từ chối hình.
func animTap(t *testing.T, bad bool) func() string {
	var mu sync.Mutex
	var l []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		m := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
		if m == "sendAnimation" {
			if strings.Contains(string(b), "dang-in.mp4") {
				m += ":tải"
			} else if strings.Contains(string(b), "TEP1") {
				m += ":mã"
			}
			if bad {
				_, _ = w.Write([]byte(`{"ok":false,"description":"không được gửi hình"}`))
				return
			}
			_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":88,"animation":{"file_id":"TEP1"}}}`))
		} else {
			_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":77}}`))
		}
		if m == "deleteMessage" && strings.Contains(string(b), "88") {
			m += ":hình"
		}
		if m == "sendMessage" && strings.Contains(string(b), "In xong") {
			m += ":xong"
		}
		mu.Lock()
		l = append(l, m)
		mu.Unlock()
	}))
	old := tgBase
	tgBase = srv.URL
	animMu.Lock()
	animID = ""
	animMu.Unlock()
	t.Cleanup(func() { tgBase = old; srv.Close() })
	return func() string { mu.Lock(); defer mu.Unlock(); s := strings.Join(l, " "); l = nil; return s }
}

func TestAnimOnLongList(t *testing.T) {
	r := newListRig(t)
	log := animTap(t, false)
	run := func(n int, tag string) string {
		codes := codesN(n)
		for i := range codes {
			codes[i] = strings.Replace(codes[i], "GRLT", "GRL"+tag, 1)
		}
		listOpen(r.cfg, as("Nam", "2"), listText{Codes: codes}, true, false, time.Now())
		listWG.Wait()
		return log()
	}
	if s := run(animMin, "A"); s != "sendAnimation:tải deleteMessage:hình sendMessage:xong" {
		t.Error("lần đầu:", s)
	}
	if s := run(animMin, "B"); s != "sendAnimation:mã deleteMessage:hình sendMessage:xong" {
		t.Error("lần sau dùng lại mã tệp:", s)
	}
	if s := run(animMin-1, "C"); strings.Contains(s, "Animation") {
		t.Error("danh sách ngắn thì không có hình:", s)
	}
	delMu.Lock()
	l := loadDelLocked()
	delMu.Unlock()
	if due, _ := dueDeletes(ownTTL(l), 0, time.Now().Add(animLife+time.Minute)); len(due) == 0 {
		t.Error("phải hẹn xoá phòng khi bot tắt giữa chừng")
	}
}

func TestAnimRefused(t *testing.T) {
	r := newListRig(t)
	log := animTap(t, true)
	listOpen(r.cfg, as("Nam", "2"), listText{Codes: codesN(animMin)}, true, false, time.Now())
	listWG.Wait()
	if s := log(); len(strings.Fields(r.got())) != animMin || strings.Contains(s, "deleteMessage") || !strings.Contains(s, "sendMessage") || !strings.Contains(s, "editMessageText") {
		t.Error("không gửi được hình vẫn phải in và báo bằng chữ:", s)
	}
}
