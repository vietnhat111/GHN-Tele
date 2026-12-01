package main

import (
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPBKDF2Vector(t *testing.T) {
	// RFC 7914 §11: PBKDF2-HMAC-SHA256("passwd", "salt", 1, 64)
	got := hex.EncodeToString(pbkdf2SHA256([]byte("passwd"), []byte("salt"), 1, 64))
	if !strings.HasPrefix(got, "55ac046e56e3089fec1691c22544b605f94185216dde0465e68b9d57c20dacbc") {
		t.Fatalf("PBKDF2 sai: %s", got)
	}
}

func TestBackupRoundTrip(t *testing.T) {
	defer botTestDir(t)()
	g, _ := sealSecret("AIza-gemini-123")
	c, _ := sealSecret("sk-ant-claude-456")
	cfg := Config{Session: "PHIEN-CU", LocationID: "22127000", TelegramToken: "tok", TelegramChat: "-100", TelegramPersonal: "42",
		GeminiKey: g, ClaudeKey: c, PinHash: hashPIN("2468"), AITone: "cute", AIToneLvl: 3}
	_ = os.WriteFile(filepath.Join(exeDir, "sotay.json"), []byte(`[{"text":"cổng 2 khoá"}]`), 0600)
	key, salt := newBackupKey("2468")
	file, err := buildBackup(cfg, key, salt, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for _, leak := range []string{"AIza", "sk-ant", "PHIEN-CU", "cổng 2"} {
		if strings.Contains(string(file), leak) {
			t.Fatalf("tệp sao lưu lộ %q dạng chữ", leak)
		}
	}
	if _, err := openBackup(file, "1111"); err == nil {
		t.Fatal("sai PIN phải không mở được")
	}
	b, err := openBackup(file, "2468")
	if err != nil {
		t.Fatal(err)
	}
	if b.Cfg.Session != "" || b.Keys["gemini"] != "AIza-gemini-123" || b.Keys["claude"] != "sk-ant-claude-456" {
		t.Fatalf("nội dung sao lưu sai: %+v", b.Keys)
	}
	// máy mới: chỉ có token + chat chủ app, phiên GHN mới
	_ = os.Remove(filepath.Join(exeDir, "sotay.json"))
	_ = saveCfg(Config{TelegramToken: "tok-moi", TelegramPersonal: "42", Session: "PHIEN-MOI"})
	msg := applyBundle(b, "2468", time.Now())
	n := loadCfg()
	if !strings.Contains(msg, "Đã khôi phục") || n.Session != "PHIEN-MOI" || n.TelegramToken != "tok-moi" ||
		n.LocationID != "22127000" || n.TelegramChat != "-100" || n.AITone != "cute" || !pinOK(n, "2468") {
		t.Fatalf("khôi phục sai: %s\n%+v", msg, n)
	}
	if k, _ := openSecret(n.GeminiKey); k != "AIza-gemini-123" {
		t.Error("key Gemini không khôi phục")
	}
	if s, _ := os.ReadFile(filepath.Join(exeDir, "sotay.json")); !strings.Contains(string(s), "cổng 2") {
		t.Error("sổ tay không khôi phục")
	}
	if loadBackupState().LastAt == 0 {
		t.Error("khôi phục xong coi như đã có bản sao lưu")
	}
}

func TestAutoBackupOnlyWhenNone(t *testing.T) {
	defer botTestDir(t)()
	sent := 0
	old := tgSendDoc
	tgSendDoc = func(token, chat, name string, data []byte, caption string) error {
		sent++
		if chat != "42" || !strings.HasSuffix(name, backupExt) || !strings.Contains(caption, "Tự sao lưu lần đầu") {
			t.Errorf("gửi sai: %s %s %s", chat, name, caption)
		}
		if _, err := openBackup(data, defaultPIN); err != nil {
			t.Errorf("PIN mặc định phải mở được: %v", err)
		}
		return nil
	}
	defer func() { tgSendDoc = old }()
	cfg := Config{TelegramToken: "t", TelegramPersonal: "42"}
	autoBackup(cfg, time.Now())
	autoBackup(cfg, time.Now())
	if sent != 1 {
		t.Fatalf("chưa có bản nào → tự gửi đúng 1 lần, được %d", sent)
	}
	// PIN riêng mà chưa nhớ khoá → không tự mã hoá được
	c2 := Config{PinHash: hashPIN("9999")}
	if _, _, ok := storedBackupKey(&c2); ok {
		t.Error("PIN riêng chưa nhớ khoá thì không có khoá")
	}
	rememberBackupKey(&c2, "9999")
	c2.BackupPin = c2.PinHash
	k, s, ok := storedBackupKey(&c2)
	if !ok {
		t.Fatal("đã nhớ khoá thì tự sao lưu được")
	}
	f, _ := buildBackup(c2, k, s, time.Now())
	if _, err := openBackup(f, "9999"); err != nil {
		t.Errorf("khoá nhớ phải mở bằng đúng PIN: %v", err)
	}
	c2.PinHash = hashPIN("1111") // đổi PIN ngoài luồng → khoá cũ không dùng nữa
	if _, _, ok := storedBackupKey(&c2); ok {
		t.Error("đổi PIN thì khoá cũ hết hiệu lực")
	}
}
