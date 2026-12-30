package main

import (
	"strings"
	"testing"

	"ghn-tele/inproto"
)

func TestRollArgs(t *testing.T) {
	for in, want := range map[string]struct {
		act  string
		size int
		ok   bool
	}{"": {"", 0, true}, "500": {"moi", 500, true}, "moi": {"moi", 0, true}, "mới 300": {"moi", 300, true}, "còn 0": {"con", 0, true},
		"con 120": {"con", 120, true}, "tắt": {"tat", 0, true}, "0": {"", 0, false}, "-5": {"", 0, false}, "con": {"", 0, false}, "999999": {"", 0, false}, "abc": {"", 0, false}} {
		act, size, ok := rollArgs(strings.Fields(in))
		if ok != want.ok || ok && (act != want.act || size != want.size) {
			t.Errorf("%q → %q %d %v", in, act, size, ok)
		}
	}
}

func TestRollCommand(t *testing.T) {
	defer botTestDir(t)()
	hello, _, _, _ := rawTestSetup(t)
	cfg := rawTestCfg()
	if s := rollCommand(cfg, nil); !strings.Contains(s, "bản cũ") {
		t.Error("trạm in cũ:", s)
	}
	stationWG.Wait()
	hello.Ver = rollMinVer
	hello.Roll = &inproto.RollInfo{Size: 500, Left: 380, Today: 120, Direct: 20, Guess: 2, At: 1, Blind: true}
	if s := rollCommand(cfg, nil); !strings.Contains(s, "<b>380</b>/500") || !strings.Contains(s, "120 tem, trong đó 20 tem in thẳng") || !strings.Contains(s, "2 lệnh không rõ") || !strings.Contains(s, "không được đếm") {
		t.Error(s)
	}
	if s := rollCommand(cfg, nil); !strings.Contains(s, "Đã thay cuộn giấy") {
		t.Error(s)
	}
	if s := rollCommand(cfg, []string{"xyz"}); !strings.Contains(s, "Cách dùng") {
		t.Error(s)
	}
	if s := rollCommand(Config{}, nil); !strings.Contains(s, "Chưa có trạm in") {
		t.Error(s)
	}
	if text, _, ok := intemTools(cfg, []string{"cuộn", "500"}, true, timeNow()); !ok || !strings.Contains(text, "380") {
		t.Error(text)
	}
}

func TestRollLen(t *testing.T) {
	for in, want := range map[string]int{"300m": 3614, "300 mét": 3614, "mới 50m": 602, "300M": 3614, "300": 0, "m": 0, "0m": 0, "-3m": 0, "9999m": 0, "moi": 0, "": 0} {
		if n, ok := rollLen(strings.Fields(in)); n != want || ok != (want > 0) {
			t.Errorf("%q → %d %v", in, n, ok)
		}
	}
	if s := rollText(inproto.RollInfo{Size: 3614, Left: 3614, Auto: true, Est: true}, inproto.RollNew); !strings.Contains(s, "ước tính") {
		t.Error(s)
	}
	n := inproto.Notice{Kind: inproto.NoticeRoll, Text: "vừa hết giấy, giờ in lại được rồi"}
	if s := noticeText("MAY", n); !strings.Contains(s, "cuộn mới không anh?") || noticeKeys(n) == nil || noticeKeys(inproto.Notice{}) != nil {
		t.Error(s)
	}
	for _, id := range []string{"cuonco", "cuoncu"} {
		if act, _, ok := rollArgs(strings.Fields(menuActs[id].Args)[1:]); !ok || act != inproto.RollYes && act != inproto.RollKeep {
			t.Error(id, act)
		}
	}
}
