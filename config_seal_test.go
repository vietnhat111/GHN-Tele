package main

import (
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	sentinelTok = "123456789:AATESTtoken-sentinel-000000000000000"
	sentinelSes = "SENTINEL-session-000"
)

func sealTestOn(t *testing.T) {
	t.Helper()
	old, was := sealLoginOn, sealedOnce.Load()
	sealLoginOn = true
	sealedOnce.Store(false)
	t.Cleanup(func() { sealLoginOn = old; sealedOnce.Store(was); knownSecrets.Store(nil) })
}

func cfgOnDisk(t *testing.T) (string, Config) {
	t.Helper()
	b, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	var c Config
	if err := json.Unmarshal(b, &c); err != nil {
		t.Fatal(err)
	}
	return string(b), c
}

func TestConfigSealed(t *testing.T) {
	defer botTestDir(t)()
	sealTestOn(t)
	// config bản cũ dạng rõ
	b, _ := json.Marshal(Config{Session: sentinelSes, TelegramToken: sentinelTok, TelegramChat: "-1", LocationID: "9"})
	_ = os.WriteFile(cfgPath, b, 0o600)
	if c := loadCfg(); c.Session != sentinelSes || c.TelegramToken != sentinelTok {
		t.Fatal("phải đọc được config cũ")
	}
	sealOldConfig()
	raw, d := cfgOnDisk(t)
	if strings.Contains(raw, sentinelSes) || strings.Contains(raw, sentinelTok) || d.SessionEnc == "" || d.TokenEnc == "" {
		t.Error("còn bí mật dạng rõ")
	}
	c := loadCfg()
	if c.Session != sentinelSes || c.TelegramToken != sentinelTok || c.SessionEnc != "" || c.TokenEnc != "" || c.LocationID != "9" {
		t.Errorf("đọc lại sai")
	}
	// sửa mục khác, gia hạn SESSION, sửa tay token
	_ = updateCfg(func(c *Config) { c.LocationID = "10" })
	c.Session = "NEW-session-1111"
	_ = saveSession(&c)
	if c = loadCfg(); c.Session != "NEW-session-1111" || c.TelegramToken != sentinelTok || c.LocationID != "10" {
		t.Error("mất dữ liệu khi sửa")
	}
	_, d = cfgOnDisk(t)
	d.TelegramToken = "typed-by-hand-token"
	b, _ = json.Marshal(d)
	_ = os.WriteFile(cfgPath, b, 0o600)
	if loadCfg().TelegramToken != "typed-by-hand-token" {
		t.Error("giá trị sửa tay phải thắng")
	}
}

func TestConfigSealUnreadable(t *testing.T) { // chạy bằng tài khoản Windows khác: không được xoá bí mật
	defer botTestDir(t)()
	sealTestOn(t)
	_ = os.WriteFile(cfgPath, []byte(`{"sessionEnc":"dpapi:AAAA","telegramTokenEnc":"dpapi:BBBB","locationId":"9"}`), 0o600)
	_ = updateCfg(func(c *Config) { c.LocationID = "10" })
	if _, d := cfgOnDisk(t); d.SessionEnc != "dpapi:AAAA" || d.TokenEnc != "dpapi:BBBB" || d.LocationID != "10" {
		t.Errorf("%q %q", d.SessionEnc, d.TokenEnc)
	}
}

func TestConfigSealRollback(t *testing.T) {
	defer botTestDir(t)()
	sealTestOn(t)
	_ = saveCfg(Config{Session: sentinelSes, TelegramToken: sentinelTok})
	// đang thử việc, bản trước chưa hiểu → giữ dạng rõ
	saveUpdateState(updateState{From: "2.94.0", To: version, At: time.Now().UnixMilli()})
	_ = updateCfg(func(c *Config) {})
	if _, d := cfgOnDisk(t); d.TelegramToken != sentinelTok {
		t.Error("đang thử việc phải để bản cũ đọc được")
	}
	sealOldConfig()
	if sealedOnce.Load() {
		t.Error("chưa hết thử việc")
	}
	saveUpdateState(updateState{From: sealSince, To: version})
	if !sealReady() {
		t.Error("bản trước đã hiểu thì mã hoá luôn")
	}
	saveUpdateState(updateState{From: "2.94.0", To: version, Confirmed: true})
	sealOldConfig()
	if _, d := cfgOnDisk(t); d.TelegramToken != "" {
		t.Error("hết thử việc phải mã hoá")
	}
	plainForOld("2.94.0")
	if _, d := cfgOnDisk(t); d.TelegramToken != sentinelTok || d.Session != sentinelSes || d.TokenEnc != "" {
		t.Error("quay về bản cũ phải còn đăng nhập")
	}
}

func TestNoSecretLeaks(t *testing.T) {
	defer botTestDir(t)()
	old := logPath
	logPath = filepath.Join(exeDir, "t.log")
	defer func() { logPath = old; knownSecrets.Store(nil) }()
	rememberSecrets(Config{Session: sentinelSes})
	// lỗi mạng thật: địa chỉ có token
	ln, _ := net.Listen("tcp4", "127.0.0.1:0")
	addr := ln.Addr().String()
	ln.Close()
	_, _, err := httpJSON("POST", "http://"+addr+"/bot"+sentinelTok+"/sendMessage", nil, nil)
	if err == nil || strings.Contains(err.Error(), sentinelTok) {
		t.Error("lỗi mạng lộ token")
	}
	var op *net.OpError
	if !errors.As(err, &op) {
		t.Error("phải giữ kiểu lỗi để biết là lỗi mạng")
	}
	logf("thử %v và %s · bot%s/x", err, sentinelSes, sentinelTok)
	b, _ := os.ReadFile(logPath)
	if s := string(b); strings.Contains(s, sentinelTok) || strings.Contains(s, sentinelSes) || !strings.Contains(s, "thử") {
		t.Error("nhật ký lộ bí mật")
	}
	// nhật ký bản cũ
	_ = os.WriteFile(logPath+".old", []byte("dòng 1\nPost https://api.telegram.org/bot"+sentinelTok+"/getMe\ndòng 3\n"), 0o600)
	cleanOldLogs()
	b, _ = os.ReadFile(logPath + ".old")
	if s := string(b); strings.Contains(s, sentinelTok) || !strings.HasPrefix(s, "dòng 1\n") || !strings.HasSuffix(s, "\ndòng 3\n") {
		t.Error("dọn nhật ký cũ sai")
	}
	// trạng thái bot
	st := botState{}
	rememberChat(&st, &tgIncoming{Chat: tgChat{ID: json.RawMessage("42"), Type: "private"}, Text: "PIN 987654 AIza-sentinel"})
	saveBotState(st)
	b, _ = os.ReadFile(botStatePath())
	if strings.Contains(string(b), "987654") || !strings.Contains(string(b), "42") {
		t.Error("botstate lưu nội dung tin")
	}
	_ = os.WriteFile(botStatePath(), []byte(`{"offset":7,"chats":[{"id":"42","last":"PIN 987654"}]}`), 0o600)
	st = loadBotState()
	saveBotState(st)
	b, _ = os.ReadFile(botStatePath())
	if strings.Contains(string(b), "987654") || st.Offset != 7 {
		t.Error("chưa dọn nội dung bản cũ lưu")
	}
}

func TestWatchFromSix(t *testing.T) {
	for _, x := range []struct {
		from string
		set  bool
		want string
	}{{"", false, "05:00"}, {"06:00", false, "05:00"}, {"06:00", true, "06:00"}, {"05:00", true, "05:00"}, {"22:00", true, "22:00"}} {
		if g := (Config{WatchFrom: x.from, WatchSet: x.set}).watchFrom(); g != x.want {
			t.Errorf("%+v → %s", x, g)
		}
	}
}
