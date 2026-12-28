package main

import (
	"os"
	"strings"
	"testing"
	"time"
)

// Gửi mã, chưa bấm, bot khởi động lại: nút cũ vẫn in được, đúng quyền; bấm rồi, bỏ rồi, quá hạn thì không sống lại.
func TestCardsSurviveRestart(t *testing.T) {
	r := newListRig(t)
	now := time.Now()
	who := as("Nhật", "1")
	who.msgs = []int64{9}
	listOpen(r.cfg, who, listText{Codes: codesN(5), Bad: []string{"xx"}}, false, false, now)
	list := strings.TrimSuffix(r.lastKey(listGo), listGo)
	listOpen(r.cfg, as("Nam", "2"), listText{Codes: []string{"GRLB0001"}}, false, false, now)
	one := r.lastKey(listGo)
	listOpen(r.cfg, as("Tí", "3"), listText{Codes: []string{"GRLC0001"}}, false, false, now)
	gone := r.lastKey(listGo)
	r.press(strings.TrimSuffix(gone, listGo)+listDrop, "3", "-100")
	cardsSave(now)
	soInAdd([]soInLine{{At: now, Code: "GRLT0001", Who: "Hùng"}}, now)
	n := len(r.log())
	r.restart()
	if r.log()[n:] != "" || !listIdle() {
		t.Error("thẻ chưa bấm thì không hỏi, không cản cập nhật:", r.log()[n:])
	}
	if m := r.press(gone, "3", "-100"); m != listOld {
		t.Error("thẻ đã bỏ sống lại:", m)
	}
	if m := r.press(one, "1", "-100"); m != notYours {
		t.Error("quyền sau khi mở lại:", m)
	}
	if m := r.press(list+"xem0", "4", "-100"); m != "" || !strings.Contains(lastText(r.log()), "GRLT0001\\u003c/code\\u003e ♻️") {
		t.Error("xem mã:", m, lastText(r.log()))
	}
	r.press(list+listRest, "1", "-100")
	listWG.Wait()
	r.press(one, "2", "-100")
	listWG.Wait()
	if r.got() != "GRLT0000 GRLT0002 GRLT0003 GRLT0004 GRLB0001" {
		t.Error(r.got())
	}
	cardsSave(time.Now())
	if fileExists(cardsPath()) {
		t.Error("bấm hết rồi thì không còn gì để nhớ")
	}
	r.restart()
	if m := r.press(one, "2", "-100"); m != listOld {
		t.Error("in rồi mà thẻ sống lại:", m)
	}
}

func TestCardsExpireAndBroken(t *testing.T) {
	r := newListRig(t)
	now := time.Now()
	listOpen(r.cfg, as("Nhật", "1"), listText{Codes: []string{"GRLTST01"}}, false, false, now)
	cardsSave(now)
	b, _ := os.ReadFile(cardsPath())
	listMu.Lock()
	listJobs = map[string]*printJob{}
	listMu.Unlock()
	if cardsLoad(r.cfg, now.Add(listTTL+time.Minute)); len(listJobs) != 0 {
		t.Error("quá 2 giờ thì bỏ")
	}
	_ = os.WriteFile(cardsPath(), b[:len(b)/2], 0o600)
	if cardsLoad(r.cfg, now); len(listJobs) != 0 {
		t.Error("tệp hỏng")
	}
	if cardsSave(now); fileExists(cardsPath()) {
		t.Error("tệp hỏng phải được dọn")
	}
}
