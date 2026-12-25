package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
)

// ------------------------------------------------------------------ config

// cleanChatID: bỏ khoảng trắng / dấu nháy khi dán Chat ID.
// Telegram trả ID nhóm dạng số âm (-1001234567890); nếu lưu kèm dấu nháy
// thì sendMessage báo "chat not found".
func cleanChatID(s string) string {
	s = strings.TrimSpace(s)
	s = strings.Trim(s, "\"'")
	return strings.TrimSpace(s)
}

func loadCfg() Config {
	var c Config
	b, err := os.ReadFile(cfgPath)
	if err == nil {
		_ = json.Unmarshal(b, &c)
	}
	c.unsealLogin()
	if c.Limit <= 0 {
		c.Limit = 50
	}
	c.Session = strings.TrimSpace(c.Session)
	c.LocationID = strings.TrimSpace(c.LocationID)
	c.TelegramToken = strings.TrimSpace(c.TelegramToken)
	c.TelegramChat = cleanChatID(c.TelegramChat)
	c.TelegramPersonal = cleanChatID(c.TelegramPersonal)
	return c
}

func saveCfg(c Config) error {
	c.Session = strings.TrimSpace(c.Session)
	c.LocationID = strings.TrimSpace(c.LocationID)
	c.TelegramToken = strings.TrimSpace(c.TelegramToken)
	c.TelegramChat = cleanChatID(c.TelegramChat)
	c.TelegramPersonal = cleanChatID(c.TelegramPersonal)
	if c.Limit <= 0 {
		c.Limit = 50
	}
	rememberSecrets(c)
	if sealReady() {
		c.sealLogin()
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	cfgMu.Lock()
	defer cfgMu.Unlock()
	return writeFileAtomic(cfgPath, b) // ghi dở không làm hỏng config (bot đọc cùng lúc / mất điện)
}

var cfgMu sync.Mutex

// freshCfg: cấu hình mới nhất trên đĩa; đọc hỏng (tệp trống / đang lỗi) thì giữ bản đang có.
func freshCfg(old Config) Config {
	c := loadCfg()
	if c.TelegramToken == "" && old.TelegramToken != "" {
		return old
	}
	return c
}

// cfgEditMu: mỗi lần chỉ 1 nơi làm "đọc → sửa → ghi" cấu hình (updateCfg).
var cfgEditMu sync.Mutex

// updateCfg: sửa cấu hình an toàn giữa các luồng — đọc bản mới nhất, sửa, ghi, không chen ngang nhau.
func updateCfg(edit func(c *Config)) error {
	cfgEditMu.Lock()
	defer cfgEditMu.Unlock()
	c := loadCfg()
	edit(&c)
	return saveCfg(c)
}

// saveSession: chỉ ghi SESSION (và mã kho nếu trước đó trống) vào config trên đĩa —
// không ghi đè thay đổi khác mà lệnh bot vừa lưu (/bangiao, /gio…) trong lúc đang quét.
func saveSession(c *Config) error {
	cfgEditMu.Lock()
	defer cfgEditMu.Unlock()
	disk := loadCfg()
	disk.Session = c.Session
	if disk.LocationID == "" {
		disk.LocationID = c.LocationID
	}
	if disk.TelegramToken == "" && disk.TelegramChat == "" {
		disk = *c // chưa có config (đang cài) → ghi nguyên bản
	}
	return saveCfg(disk)
}

func cfgReady(c Config) bool {
	if c.LocationID == "" || c.TelegramToken == "" {
		return false
	}
	if c.TelegramChat == "" && c.TelegramPersonal == "" {
		return false
	}
	return c.Session != "" || c.autoSessionOn()
}

func ask(label, def string) string {
	if def != "" {
		fmt.Printf("%s [%s]: ", label, def)
	} else {
		fmt.Printf("%s: ", label)
	}
	line, _ := stdin.ReadString('\n')
	line = strings.TrimSpace(line)
	if line == "" {
		return def
	}
	return line
}

func askYes(label, def string) bool {
	v := strings.ToLower(ask(label, def))
	if v == "" {
		v = strings.ToLower(def)
	}
	return strings.HasPrefix(v, "y")
}

func waitEnter() {
	fmt.Println()
	fmt.Print("(Nhấn Enter để tiếp tục...)")
	_, _ = stdin.ReadString('\n')
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}

// esc: escape ký tự HTML cho parse_mode=HTML của Telegram.
// Thiếu bước này, tên tài xế / tuyến / biển số có & hoặc < sẽ làm Telegram
// trả 400 "can't parse entities" và TOÀN BỘ tin bị mất.
// htmlToPlain: bỏ thẻ HTML, trả lại ký tự gốc — dùng khi Telegram không đọc được HTML.
func htmlToPlain(s string) string {
	var b strings.Builder
	in := false
	for _, r := range s {
		switch {
		case r == '<':
			in = true
		case r == '>' && in:
			in = false
		case !in:
			b.WriteRune(r)
		}
	}
	out := b.String()
	out = strings.ReplaceAll(out, "&lt;", "<")
	out = strings.ReplaceAll(out, "&gt;", ">")
	out = strings.ReplaceAll(out, "&quot;", "\"")
	return strings.ReplaceAll(out, "&amp;", "&")
}

func esc(s string) string {
	s = strings.ReplaceAll(s, "&", "&amp;")
	s = strings.ReplaceAll(s, "<", "&lt;")
	s = strings.ReplaceAll(s, ">", "&gt;")
	return s
}
