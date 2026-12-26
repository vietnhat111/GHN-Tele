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
	if s := rollCommand(cfg, nil); !strings.Contains(s, "Chưa thấy máy in báo hết giấy") {
		t.Error(s)
	}
	hello.Roll.Sensed = true
	if s := rollCommand(cfg, nil); !strings.Contains(s, "tự nhận ra lúc thay cuộn") {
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
