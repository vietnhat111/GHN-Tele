package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestDonSettingsPage(t *testing.T) {
	r := newListRig(t)
	log := r.log
	reset := func() {
		donCardMu.Lock()
		donCards = map[string]*donCard{}
		donCardMu.Unlock()
	}
	reset()
	defer reset()
	press := func(who, chat, data string) string {
		n := len(log())
		handleCallback(loadCfg(), &tgCallback{ID: "1", From: user(who), Data: data, Message: &tgIncoming{MessageID: 5, Chat: tgChat{ID: json.RawMessage(chat)}}}, time.Now())
		aiWG.Wait()
		return log()[n:]
	}
	now := time.Now()
	card := kb([]btn{{"🖨 In giấy", "ds:x:in"}})
	cardSent("-100", 90, "GRLTST01", "7", "📦 <b>GRLTST01</b>", card, nil)
	cardSent("-100", 91, "GRLTST02", "7", "🖨 Đang in", nil, nil)
	cardSent("-100", 92, "GRLTST03", "7", "cũ", card, nil)
	donCards[donCardKey("-100", 92)].at = now.Add(-2 * time.Hour)
	cardSent("-100", 93, "GRLTST04", "7", "đã bỏ", card, nil)
	cardForget("-100", 93)

	if s := press("42", "42", "cd:main"); !strings.Contains(s, `"cd:don"`) {
		t.Fatal(s)
	}
	if s := press("7", "-100", "cd:don:sdt:1"); !strings.Contains(s, "Chỉ chủ app") || loadCfg().DonPhone {
		t.Error(s)
	}
	// bật: thẻ đang chờ trong nhóm tự có nút, thẻ cũ / đang in / đã bỏ thì để yên
	s := press("42", "42", "cd:don:nhom:1")
	if !loadCfg().DonGroup || !strings.Contains(s, "cd:don:nhom:0") || !strings.Contains(s, `"message_id":90`) || !strings.Contains(s, donCardLook) {
		t.Error(s)
	}
	for _, id := range []string{"91", "92", "93"} {
		if strings.Contains(s, `"message_id":`+id) {
			t.Error("không được sửa tin", id)
		}
	}
	d := donInfo{Code: "GRLTST01", Status: "storing", DeliverID: "1", CurrentID: "1"}
	donCards[donCardKey("-100", 90)].d = &d
	if s = press("42", "42", "cd:don:sdt:1"); !loadCfg().DonPhone || !strings.Contains(s, donCardTel) {
		t.Error("đã tra rồi thì hiện nút số khách:", s)
	}
	if s = press("42", "42", "cd:don:nhom:0"); loadCfg().DonGroup || !strings.Contains(s, "đang tắt nên chưa có nút") || strings.Contains(s, donCardTel) {
		t.Error(s)
	}
	_ = telLogAdd(telLine{At: now, Code: "GRLTST01", Who: "Mẫu", ID: "7"})
	if s = press("42", "42", "cd:don:so"); !strings.Contains(s, "Sổ xem số khách") || !strings.Contains(s, "Mẫu") {
		t.Error(s)
	}
	old := dsKhoBase
	dsKhoBase = "http://127.0.0.1:1" // GHN không trả lời
	defer func() { dsKhoBase = old }()
	if s = press("42", "42", "cd:don:kho"); !strings.Contains(s, "đang lấy") || !strings.Contains(s, "chưa trả danh sách mới") {
		t.Error(s)
	}
	if s = press("42", "-100", "cd:don:so"); strings.Contains(s, "Sổ xem số khách") || !strings.Contains(s, "chat riêng") {
		t.Error("sổ không hiện trong nhóm:", s)
	}
}
