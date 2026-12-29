package main

import (
	"bytes"
	"image/png"
	"os"
	"strings"
	"testing"
	"time"

	"ghn-tele/inproto"
)

// Kẹt giấy: dừng, lùi 3 rồi đổi ý lùi 2, bấm tiếp: in lại đúng 2 tem cuối rồi chạy nốt.
func TestBackAfterJam(t *testing.T) {
	r := newListRig(t)
	reached, free := r.holdAt("GRLA0004")
	defer free()
	listOpen(r.cfg, as("Nhật", "1"), listText{Codes: []string{"GRLA0001", "GRLA0002", "GRLA0003", "GRLA0004", "GRLA0005", "GRLA0006"}}, true, false, time.Now())
	<-reached
	back := func(n int) { stationOrder(r.cfg, inproto.Cmd{Do: inproto.DoBack, N: n}, time.Now()) }
	stationOrder(r.cfg, inproto.Cmd{Do: inproto.DoPause}, time.Now())
	if back(3); boardOf(time.Now()).Back != 0 || !strings.Contains(boardText, "dừng hẳn") {
		t.Error("tem còn đang ra thì chưa lùi được:", boardText)
	}
	free()
	listWG.Wait()
	if b := boardOf(time.Now()); b.Back != 4 {
		t.Error(b.Back)
	}
	back(3)
	back(2)
	b := boardOf(time.Now())
	if b.Now == nil || b.Now.Name != "In lại 2 tem cuối, từ GRLA0003" || names(b.Wait) != "Nhật" || !b.Paused {
		t.Fatalf("%+v %+v", b, b.Now)
	}
	n := len(r.log())
	stationOrder(r.cfg, inproto.Cmd{Do: inproto.DoResume}, time.Now())
	listWG.Wait()
	if r.got() != "GRLA0001 GRLA0002 GRLA0003 GRLA0004 GRLA0003 GRLA0004 GRLA0005 GRLA0006" || !listIdle() {
		t.Error(r.got())
	}
	if s := r.log()[n:]; strings.Contains(s, stationWho) || !strings.Contains(s, "In xong danh sách của Nhật") {
		t.Error("in lại thì không nhắn, danh sách vẫn báo xong:", s)
	}
	if back(99); boardOf(time.Now()).Now != nil {
		t.Error("đang chạy bình thường thì không lùi")
	}
}

func TestPastLast(t *testing.T) {
	newListRig(t)
	now := time.Now()
	for i, c := range []string{"A", "B", "C", "A"} {
		pastAdd(c, now.Add(time.Duration(i)*time.Second))
	}
	if s := strings.Join(pastLast(5, now), ""); s != "BCA" {
		t.Error("in lại thì tính lần mới nhất:", s)
	}
	if s := strings.Join(pastLast(2, now), ""); s != "CA" || pastLast(5, now.Add(pastLife+time.Hour)) != nil {
		t.Error(s)
	}
}

// Tem ngăn: 1 tờ đầu xấp từ 20 tem; dừng rồi chạy tiếp không in lần nữa; tắt thì thôi; không tính vào sổ in.
func TestSplitTag(t *testing.T) {
	r := newListRig(t)
	splitDraw = func(string, []string, time.Time) ([]byte, error) { return []byte("x"), nil }
	codes := codesN(25)
	reached, free := r.holdAt(codes[3])
	defer free()
	listOpen(r.cfg, as("Nhật", "1"), listText{Codes: codes}, true, false, time.Now())
	<-reached
	stationOrder(r.cfg, inproto.Cmd{Do: inproto.DoPause}, time.Now())
	free()
	listWG.Wait()
	stationOrder(r.cfg, inproto.Cmd{Do: inproto.DoResume}, time.Now())
	listWG.Wait()
	if r.got() != "ngăn xấp của Nhật "+strings.Join(codes, " ") {
		t.Error(r.got())
	}
	if n := len(loadSoIn()); n != 25 {
		t.Error("sổ in:", n)
	}
	r.printed = nil
	listOpen(r.cfg, as("Nam", "2"), listText{Codes: codesN(25)[:19]}, true, true, time.Now())
	listWG.Wait()
	if s := splitCommand(loadCfg(), []string{"tat"}); !strings.Contains(s, "đang tắt") {
		t.Error(s)
	}
	listOpen(loadCfg(), as("Nam", "2"), listText{Codes: codes}, true, true, time.Now())
	listWG.Wait()
	if strings.Contains(r.got(), "ngăn") || len(strings.Fields(r.got())) != 44 {
		t.Error(r.got())
	}
}

// Vẽ thật: GHN_TEST_CHROME=/usr/bin/google-chrome NHAN_OUT=/tmp/nhan go test -run SplitReal
func TestSplitReal(t *testing.T) {
	if os.Getenv("GHN_TEST_CHROME") == "" {
		t.Skip("chưa đặt GHN_TEST_CHROME")
	}
	defer botTestDir(t)()
	snapExtra = []string{"--no-sandbox"}
	defer func() { snapExtra = nil }()
	for i, n := range []string{"Nhật", "Nguyễn Thị Phương Uyên <b>"} {
		b, err := splitDraw(n, codesN(1100), time.Now())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := png.Decode(bytes.NewReader(b)); err != nil {
			t.Fatal(err)
		}
		_ = os.WriteFile(os.Getenv("NHAN_OUT")+"/ngan"+string(rune('0'+i))+".png", b, 0o600)
	}
}

// Máy rảnh: trạm bấm in lại 2 tem cuối thì in luôn, đúng mã, không nhắn nhóm; mã đã cũ thì bắt xem lại.
func TestBackWhenIdle(t *testing.T) {
	r := newListRig(t)
	listOpen(r.cfg, as("Nhật", "1"), listText{Codes: []string{"GRLA0001", "GRLA0002", "GRLA0003"}}, true, false, time.Now())
	listWG.Wait()
	b := boardOf(time.Now())
	if strings.Join(b.Last, " ") != "GRLA0001 GRLA0002 GRLA0003" || b.Back != 0 || b.Now != nil {
		t.Fatalf("%+v", b)
	}
	n := len(r.log())
	press := func(codes ...string) {
		stationOrder(r.cfg, inproto.Cmd{Do: inproto.DoBack, N: len(codes), ID: strings.Join(codes, inproto.BackSep)}, time.Now())
		listWG.Wait()
	}
	press("GRLA0001", "GRLA0002")
	press("GRLA0009")
	if len(strings.Fields(r.got())) != 3 || !strings.Contains(boardText, "xem lại") {
		t.Error("không phải các tem cuối thì không in:", r.got())
	}
	press("GRLA0002", "GRLA0003")
	if r.got() != "GRLA0001 GRLA0002 GRLA0003 GRLA0002 GRLA0003" || !listIdle() {
		t.Error(r.got())
	}
	if strings.Contains(r.log()[n:], "sendMessage") {
		t.Error("in lại ở trạm thì không nhắn nhóm")
	}
	if b := boardOf(time.Now().Add(pastLife + time.Hour)); b.Last != nil {
		t.Error("quá 2 giờ thì thôi", b.Last)
	}
}
