package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"ghn-tele/inproto"
)

func TestJoinCodes(t *testing.T) {
	for _, c := range [][3]string{
		{"GRLTST01\nGY", "ETSTAB\nGRLTST02", "GRLTST01\nGYETSTAB\nGRLTST02"}, // đứt đôi
		{"GRLTST01\nG", "RLTST03", "GRLTST01\nGRLTST03"},
		{"GRLTST01\nGRLTST02", "GRLTST03\nGRLTST04", "GRLTST01\nGRLTST02\nGRLTST03\nGRLTST04"}, // cắt đúng chỗ xuống dòng
		{"GRLTST01\nVNGH0000", "0000001", "GRLTST01\nVNGH00000000001"},
		{"GRLTST01\nsai", "GRLTST02", "GRLTST01\nsai\nGRLTST02"},
		{"/in GRLTS", "T01\nGRLTST02", "/in GRLTST01\nGRLTST02"},
	} {
		if got := joinCodes(c[0], c[1]); got != c[2] {
			t.Errorf("%q + %q = %q", c[0], c[1], got)
		}
	}
}

// cutLikeTelegram: app cắt đúng 4096 ký tự, bỏ khoảng trắng 2 đầu.
func cutLikeTelegram(s string) (out []string) {
	for len(s) > 0 {
		n := min(len(s), 4096)
		out = append(out, strings.TrimSpace(s[:n]))
		s = s[n:]
	}
	return out
}

func longRig(t *testing.T) (*listRig, func(id int, from, text string)) {
	r := newListRig(t)
	old := longWait
	t.Cleanup(func() { longWG.Wait(); longWait = old })
	longWait = 80 * time.Millisecond
	return r, func(id int, from, text string) {
		handleMessage(r.cfg, &tgIncoming{MessageID: id, From: user(from), Text: text, Chat: tgChat{ID: json.RawMessage("-100")}}, time.Now())
	}
}

// 1.100 mã gửi 1 lần: Telegram cắt 3 tin, bot ra đúng 1 thẻ đủ mã; in đủ thì xoá cả 3 tin, xem lại được.
func TestLongListJoined(t *testing.T) {
	r, send := longRig(t)
	codes := make([]string, 1100)
	for i := range codes {
		codes[i] = fmt.Sprintf("GRLT%04d", i)
	}
	parts := cutLikeTelegram(strings.Join(codes, "\n"))
	if len(parts) != 3 {
		t.Fatal(len(parts))
	}
	for i, p := range parts {
		send(31+i, "42", p)
	}
	longWG.Wait()
	soon(t, "thẻ", func() bool { return r.lastKey(listGo) != "" })
	if s := r.log(); strings.Count(s, "sendMessage|") != 1 || !strings.Contains(s, "Danh sách 1100 tem") || strings.Contains(s, "không phải mã đơn") {
		t.Fatal(s)
	}
	r.left = 5000
	r.press(r.lastKey(listGo), "42", "-100")
	listWG.Wait()
	if r.got() != strings.Join(codes, " ") {
		t.Fatal("thiếu hoặc sai thứ tự")
	}
	s := r.log()
	for id := 31; id <= 33; id++ {
		if !strings.Contains(s, fmt.Sprintf(`"message_id":%d`, id)) {
			t.Error("chưa xoá tin", id)
		}
	}
	if strings.Count(s, "deleteMessage|") != 3 || !strings.Contains(s, doneView+"0") {
		t.Error(strings.Count(s, "deleteMessage|"))
	}
	key := r.lastKey(doneView + "0")
	if m := r.press(key, "99", "-100"); m != "" || !strings.Contains(lastText(r.log()), "Trang 1/22") || !strings.Contains(lastText(r.log()), "In xong") {
		t.Error(m, lastText(r.log()))
	}
	r.press(strings.TrimSuffix(key, "0")+"99", "99", "-100")
	if s := lastText(r.log()); !strings.Contains(s, "1100. ") {
		t.Error(s)
	}
	r.press(strings.TrimSuffix(key, "0")+listFold, "99", "-100")
	if s := lastText(r.log()); strings.Contains(s, "1. ") || !strings.Contains(s, "Xem mã") {
		t.Error(s)
	}
}

// Tin đầy nhưng không có tin sau; người khác nhắn xen giữa; câu nói thường xen giữa.
func TestLongListEdges(t *testing.T) {
	r, send := longRig(t)
	full := strings.Join(codesN(455), "\n")
	send(1, "42", full)
	if r.log() != "" {
		t.Error("phải đợi xem có tin sau không")
	}
	send(2, "99", "GRLTST01\nGRLTST02") // người khác: đi thẳng, không dính vào
	send(3, "42", "xong rồi nha anh em")
	longWG.Wait()
	soon(t, "thẻ 455 mã", func() bool { return strings.Contains(r.log(), "Danh sách 455 tem") })
	if s := r.log(); !strings.Contains(s, "Danh sách 455 tem") || !strings.Contains(s, "Danh sách 2 tem") {
		t.Error(s)
	}
	if longJoin(r.cfg, &tgIncoming{From: user("42"), Text: strings.Repeat("câu nói dài lắm ", 300), Chat: tgChat{ID: json.RawMessage("-100")}}) {
		t.Error("văn dài không phải danh sách")
	}
}

// Còn mã lỗi thì giữ tin. Hết giấy, thay giấy, in tiếp cho đủ thì mới xoá.
func TestSourceKeptUntilAllDone(t *testing.T) {
	r, send := longRig(t)
	send(5, "42", "/in\nGRLTST01\nGRLBAD02\nGRLTST03")
	soon(t, "in xong", func() bool { return strings.Contains(r.log(), "In còn thiếu") })
	listWG.Wait()
	if strings.Contains(r.log(), "deleteMessage") {
		t.Error("còn mã lỗi mà đã xoá tin")
	}
	r.mu.Lock()
	r.hookNext = func(c string) (inproto.Reply, error) {
		if c == "GRLTST06" {
			return inproto.Reply{Msg: "máy in hết giấy"}, nil
		}
		return inproto.Reply{OK: true}, nil
	}
	r.mu.Unlock()
	send(6, "42", "/in\nGRLTST05\nGRLTST06\nGRLTST07")
	soon(t, "hết giấy", func() bool { return strings.Contains(r.log(), "In tiếp 2 tem") })
	listWG.Wait()
	if strings.Contains(r.log(), "deleteMessage") {
		t.Error("chưa in đủ mà đã xoá tin")
	}
	r.mu.Lock()
	r.hookNext = nil
	r.mu.Unlock()
	r.press(r.lastKey(listResume), "42", "-100")
	listWG.Wait()
	if s := r.log(); strings.Count(s, "deleteMessage|") != 1 || !strings.Contains(s, `"message_id":6`) {
		t.Error("in đủ rồi phải xoá đúng tin 6")
	}
	r.press(r.lastKey(doneView+"0"), "42", "-100")
	if s := lastText(r.log()); !strings.Contains(s, "GRLTST05") || !strings.Contains(s, "3. ") {
		t.Error("xem lại phải đủ cả phần in trước lúc hết giấy:", s)
	}
}

func TestDoneListKeep(t *testing.T) {
	defer botTestDir(t)()
	now := time.Now()
	doneAdd(doneList{ID: "cu", At: now.AddDate(0, 0, -9), Codes: []string{"A", "B"}})
	for i := 0; i < doneKeep+5; i++ {
		doneAdd(doneList{ID: fmt.Sprint(i), At: now, Codes: []string{"A", "B"}})
	}
	l := loadDoneLocked()
	if len(l) != doneKeep || l[0].ID != fmt.Sprint(doneKeep+4) {
		t.Error(len(l), l[0].ID)
	}
	if m := doneCallback(Config{}, "cu", "kq0", chatTarget{}, 1); !strings.Contains(m, "cũ quá") {
		t.Error(m)
	}
}
