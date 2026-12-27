package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// Mỗi mục: bấm là lưu, dấu đổi ngay trên tin; bấm 2 lần liền cùng nút không lật ngược lại.
func TestInSettingsPage(t *testing.T) {
	r := newListRig(t)
	click := func(from, chat, data string) string {
		n := len(r.log())
		handleCallback(loadCfg(), &tgCallback{ID: "x", From: user(from), Data: data, Message: &tgIncoming{MessageID: 5, Chat: tgChat{ID: json.RawMessage(chat)}}}, time.Now())
		menuWG.Wait()
		return r.log()[n:]
	}
	if _, keys := settingsView(loadCfg(), "main"); !strings.Contains(strings.Join(keyData(keys), " "), "cd:in") {
		t.Fatal("trang chính thiếu nút In tem")
	}
	for _, s := range inSwitches {
		was := s.On(loadCfg())
		to := map[bool]string{true: "0", false: "1"}[was]
		if !strings.Contains(click("42", "42", "cd:in"), "cd:in:"+s.Key+":"+to) {
			t.Error("thiếu nút", s.Key)
		}
		for i := 0; i < 2; i++ {
			if out := click("42", "42", "cd:in:"+s.Key+":"+to); s.On(loadCfg()) == was || !strings.Contains(out, "cd:in:"+s.Key+":"+map[bool]string{true: "1", false: "0"}[was]) {
				t.Error(s.Key, "bấm mà không đổi:", out)
			}
		}
		if click("99", "-100", "cd:in:"+s.Key+":"+map[bool]string{true: "1", false: "0"}[was]); s.On(loadCfg()) == was {
			t.Error("người khác đổi được", s.Key)
		}
	}
	if out := click("42", "42", "cd:in:la:1"); !strings.Contains(out, "cũ rồi") {
		t.Error(out)
	}
	if out := click("42", "42", "inm:@dat"); !strings.Contains(out, "CÀI ĐẶT IN TEM") {
		t.Error("/in → Cài đặt phải ra cùng trang:", out)
	}
	if out := click("42", "42", "inm:ai"); !strings.Contains(out, "Ai đã in") {
		t.Error(out)
	}
	_, keys := inSettingsView(Config{})
	for _, d := range keyData(keys) {
		id, ok := strings.CutPrefix(d, menuPrefix)
		if _, _, page := menuScreen(id); ok && menuActs[id].Args == "" && !page {
			t.Error("nút không làm gì:", d)
		}
	}
}
