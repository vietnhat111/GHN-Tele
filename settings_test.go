package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

func chats(ts []chatTarget) string {
	var s []string
	for _, t := range ts {
		s = append(s, t.chat)
	}
	return strings.Join(s, ",")
}

func TestTargetsForRouting(t *testing.T) {
	c := Config{TelegramChat: "-100", TelegramPersonal: "42", NotifyMode: "group"}
	if got := chats(c.targetsFor("den")); got != "-100" {
		t.Errorf("🟠 → nhóm, được %s", got)
	}
	if got := chats(c.targetsFor("capnhat")); got != "42" {
		t.Errorf("🆕 mặc định chỉ chat riêng, được %s", got)
	}
	if got := chats(c.targetsFor("loidai")); got != "-100,42" {
		t.Errorf("mất kết nối ≥1h → nhóm + chủ app, được %s", got)
	}
	c.GroupMsg = map[string]bool{"tre": false, "capnhat": true}
	if got := chats(c.targetsFor("tre")); got != "" {
		t.Errorf("tắt 🔄 cho nhóm → không gửi, được %s", got)
	}
	if got := chats(c.targetsFor("capnhat")); got != "-100,42" {
		t.Errorf("bật 🆕 cho nhóm, được %s", got)
	}
	c.TechChat = "-200"
	if got := chats(c.targetsFor("kythuat")); got != "-200" {
		t.Errorf("/kythuat → nhóm kỹ thuật, được %s", got)
	}
	both := Config{TelegramChat: "-100", TelegramPersonal: "42", NotifyMode: "both", GroupMsg: map[string]bool{"tre": false}}
	if got := chats(both.targetsFor("tre")); got != "42" {
		t.Errorf("chế độ cả hai: tắt nhóm thì chat riêng vẫn nhận, được %s", got)
	}
	noPersonal := Config{TelegramChat: "-100"}
	if got := chats(noPersonal.targetsFor("kythuat")); got != "-100" {
		t.Errorf("chưa có chat riêng → tin kỹ thuật vẫn vào nhóm, được %s", got)
	}
}

func TestAlertKindLongOutage(t *testing.T) {
	now := time.Now()
	if alertKind("ghn", now.Add(-6*time.Minute), now) != "loidai" {
		t.Error("mất kết nối GHN (đã ≥ 5 phút mới báo) → nhóm biết")
	}
	if alertKind("auth", now.Add(-20*time.Minute), now) != "kythuat" || alertKind("auth", now.Add(-61*time.Minute), now) != "loidai" {
		t.Error("SESSION hết hạn: ngắn → kỹ thuật, ≥1 giờ → nhóm cũng biết")
	}
}

func TestSettingsCallbacks(t *testing.T) {
	var mu sync.Mutex
	var calls []string
	var lastText string
	tg := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var p map[string]interface{}
		_ = json.Unmarshal(b, &p)
		mu.Lock()
		calls = append(calls, r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:])
		if s, ok := p["text"].(string); ok {
			mk, _ := json.Marshal(p["reply_markup"])
			lastText = s + string(mk)
		}
		mu.Unlock()
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer tg.Close()
	old, oldCfg := tgBase, cfgPath
	tgBase, cfgPath = tg.URL, t.TempDir()+"/config.json"
	defer func() { tgBase, cfgPath = old, oldCfg }()
	logPath = t.TempDir() + "/log"

	_ = saveCfg(Config{TelegramToken: "t", TelegramChat: "-100", TelegramPersonal: "42", LocationID: "22127000"})
	owner := &tgUser{ID: json.RawMessage(`42`), FirstName: "Nhật"}
	other := &tgUser{ID: json.RawMessage(`7`), FirstName: "Khách"}
	msg := &tgIncoming{MessageID: 5, Chat: tgChat{ID: json.RawMessage(`42`)}}
	click := func(u *tgUser, data string) {
		handleCallback(loadCfg(), &tgCallback{ID: "x", From: u, Message: msg, Data: data}, time.Now())
	}

	click(other, "cd:g:tre")
	if !loadCfg().groupAllows("tre") {
		t.Fatal("người khác không được đổi cài đặt")
	}
	click(owner, "cd:g:tre")
	if loadCfg().groupAllows("tre") {
		t.Fatal("chủ app bấm → tắt ⏰ cho nhóm")
	}
	if !strings.Contains(lastText, "⬜ ⏰ Xe trễ") {
		t.Errorf("trang phải hiện trạng thái mới: %s", lastText)
	}
	click(owner, "cd:set:bangiao:90")
	if loadCfg().handoverMin() != 90 {
		t.Error("chọn 90 phút bàn giao")
	}
	click(owner, "cd:set:gio:04:00-22:00")
	if c := loadCfg(); c.watchFrom() != "04:00" || c.watchTo() != "22:00" {
		t.Errorf("khung giờ: %s–%s", c.watchFrom(), c.watchTo())
	}
	click(owner, "cd:set:dung:1")
	if !loadCfg().Paused {
		t.Error("tạm dừng bằng nút")
	}
	click(owner, "cd:set:dung:0")
	if loadCfg().Paused {
		t.Error("báo lại bằng nút")
	}
	click(owner, "cd:g:reset")
	if !loadCfg().groupAllows("tre") {
		t.Error("về mặc định")
	}
	for _, page := range []string{"main", "nhom", "gio", "ca", "tre", "bangiao", "quet", "capnhat", "kythuat", "dung", "ai", "noinhan", "hb", "in", donPage, donPageLog} {
		txt, markup := settingsView(loadCfg(), page)
		b, _ := json.Marshal(markup)
		if txt == "" || len(b) < 20 {
			t.Errorf("trang %s rỗng", page)
		}
		var m struct {
			Rows [][]struct {
				Data string `json:"callback_data"`
			} `json:"inline_keyboard"`
		}
		_ = json.Unmarshal(b, &m)
		for _, r := range m.Rows {
			for _, x := range r {
				if len(x.Data) > 64 {
					t.Errorf("callback_data quá 64 byte: %s", x.Data)
				}
			}
		}
	}
}

// cấu hình đọc trước lúc chờ tin đã cũ → phải lấy bản mới, không ghi đè mất thứ luồng khác vừa lưu
func TestFreshCfgKeepsBackgroundSaves(t *testing.T) {
	defer botTestDir(t)()
	stale := Config{TelegramToken: "t", TelegramPersonal: "42", Session: "cũ"}
	_ = saveCfg(stale)
	_ = updateCfg(func(c *Config) { c.Session, c.WeatherPlace = "mới", "Nhật Lê" }) // luồng nền lưu trong lúc bot chờ tin
	cfg := freshCfg(stale)
	cfg.Paused = true // lệnh /tat lưu cấu hình
	_ = saveCfg(cfg)
	if c := loadCfg(); c.Session != "mới" || c.WeatherPlace != "Nhật Lê" || !c.Paused {
		t.Errorf("mất dữ liệu luồng nền vừa lưu: %+v", c)
	}
	_ = os.WriteFile(cfgPath, nil, 0644) // tệp đọc hỏng → giữ bản đang có
	if freshCfg(stale).TelegramToken != "t" {
		t.Error("đọc hỏng phải giữ bản cũ")
	}
}
