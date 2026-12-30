package main

import (
	"testing"
	"time"

	"ghn-tele/inproto"
)

// Bấm nút lúc đĩa chậm: cửa sổ được trả lại ngay, việc vẫn làm xong, bấm chồng thì bỏ qua.
func TestPressAside(t *testing.T) {
	d := &slowDisk{gate: make(chan struct{})}
	s := newStation(d, settings{Printer: "XP"}, func(kind, string, string) {})
	start := time.Now()
	pressAside(s, inproto.Cmd{Do: inproto.DoPause})
	pressAside(s, inproto.Cmd{Do: inproto.DoResume}) // việc trước chưa xong
	if took := time.Since(start); took > 100*time.Millisecond {
		t.Error("cửa sổ phải đợi", took)
	}
	close(d.gate)
	for end := time.Now().Add(2 * time.Second); pressing.Load(); time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("việc không xong")
		}
	}
	if !s.desk.holding() || !d.saved.Held {
		t.Error("chưa dừng")
	}
	d.gate = nil
	pressAside(s, inproto.Cmd{Do: inproto.DoResume})
	for end := time.Now().Add(2 * time.Second); s.get().Held; time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("bấm Tiếp tục không ăn")
		}
	}
}

func TestSealOnce(t *testing.T) {
	a, err := sealOnce("MA-THU-1")
	b, _ := sealOnce("MA-THU-1")
	if err != nil || a != b || unseal(a) != "MA-THU-1" {
		t.Error(err, a == b)
	}
	if c, _ := sealOnce("MA-THU-2"); unseal(c) != "MA-THU-2" {
		t.Error("lẫn mã")
	}
}
