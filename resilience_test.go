package main

import (
	"testing"
	"time"
)

func TestSafeRunRecovers(t *testing.T) {
	old := logPath
	logPath = t.TempDir() + "/log"
	defer func() { logPath = old }()
	var m map[string]int
	if safeRun("thử", func() { m["x"] = 1 }) { // panic: ghi vào map nil
		t.Fatal("lỗi lạ phải bị chặn và báo false")
	}
	if !safeRun("thử", func() {}) {
		t.Fatal("chạy bình thường → true")
	}
}

func TestAISendSlotYieldsAndSpaces(t *testing.T) {
	oldGap, oldYield := aiGroupGap, aiYieldMax
	aiGroupGap, aiYieldMax = 150*time.Millisecond, 400*time.Millisecond
	defer func() { aiGroupGap, aiYieldMax = oldGap, oldYield }()
	t0 := time.Now()
	oldP := xePending
	xePending = func() bool { return time.Since(t0) < 200*time.Millisecond } // tin xe gửi xong sau 0.2s
	defer func() { xePending = oldP }()
	aiSendSlot("-100")
	if d := time.Since(t0); d < 180*time.Millisecond {
		t.Errorf("AI phải chờ tin xe đi trước: %v", d)
	}
	t1 := time.Now()
	aiSendSlot("-100")
	if d := time.Since(t1); d < 120*time.Millisecond {
		t.Errorf("2 câu AI liền trong nhóm phải giãn cách: %v", d)
	}
	t2 := time.Now()
	aiSendSlot("42") // chat riêng: không chờ
	if time.Since(t2) > 50*time.Millisecond {
		t.Error("chat riêng không giãn")
	}
}

func TestBotStale(t *testing.T) {
	now := time.Now()
	botAliveMark(now.Add(-6 * time.Minute))
	if !botStale(now) {
		t.Error("im 6 phút → báo")
	}
	botAliveMark(now)
	if botStale(now) {
		t.Error("vừa chạy → không báo")
	}
}
