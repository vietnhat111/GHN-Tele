package main

// Bảo vệ bí mật trên đĩa (2.94.1): SESSION + token bot trong config.json được mã hoá bằng DPAPI (chỉ tài khoản Windows
// đang chạy app mở được); mọi dòng nhật ký và lỗi mạng được che bí mật trước khi ghi.

import (
	"errors"
	"net/url"
	"os"
	"runtime"
	"sync"
	"sync/atomic"
)

// sealSince: bản đầu tiên đọc được config đã mã hoá.
const sealSince = "2.94.1"

// sealLoginOn: chỉ nơi có mã hoá thật. Ngoài Windows sealSecret chỉ là base64 — không phải bảo vệ, không giả vờ.
var sealLoginOn = runtime.GOOS == "windows"

// sealReady: bản này còn đang thử việc mà bản trước chưa hiểu config mã hoá → khoan, lỡ phải quay về.
func sealReady() bool {
	if !sealLoginOn {
		return false
	}
	st := loadUpdateState()
	return !(st.To == version && !st.Confirmed && isNewer(sealSince, st.From))
}

// sealLogin: chuyển bí mật sang dạng mã hoá trước khi ghi. Mã hoá lỗi thì giữ nguyên: thà lưu rõ còn hơn mất đăng nhập.
func (c *Config) sealLogin() {
	for _, p := range []struct{ plain, enc *string }{{&c.Session, &c.SessionEnc}, {&c.TelegramToken, &c.TokenEnc}} {
		if *p.plain == "" {
			continue // có enc mà không mở được: giữ enc, không xoá
		}
		if s, err := sealSecret(*p.plain); err == nil && s != "" {
			*p.plain, *p.enc = "", s
		}
	}
}

var sealWarn sync.Once

// unsealLogin: sau khi đọc đĩa. Giá trị rõ (người dùng vừa sửa tay, bản cũ) được ưu tiên.
func (c *Config) unsealLogin() {
	for _, p := range []struct{ plain, enc *string }{{&c.Session, &c.SessionEnc}, {&c.TelegramToken, &c.TokenEnc}} {
		if *p.enc == "" {
			continue
		}
		if *p.plain == "" {
			s, err := openSecret(*p.enc)
			if err != nil || s == "" {
				sealWarn.Do(func() {
					logf("[config] Không mở được SESSION / token đã mã hoá — app đang chạy bằng tài khoản Windows khác? (%v)", err)
				})
				continue
			}
			*p.plain = s
		}
		*p.enc = "" // trong bộ nhớ chỉ có 1 bản
	}
	rememberSecrets(*c)
}

// sealOldConfig: config còn bí mật dạng rõ → ghi lại dạng mã hoá. Gọi sau mỗi lần quét tốt, xong rồi thì thôi.
func sealOldConfig() {
	if sealedOnce.Load() || !sealReady() {
		return
	}
	if err := updateCfg(func(*Config) {}); err != nil {
		logf("[config] Chưa mã hoá được config: %v", err)
		return
	}
	sealedOnce.Store(true)
}

var sealedOnce atomic.Bool

// plainForOld: sắp quay về bản chưa hiểu config mã hoá → trả config về dạng cũ, không thì bản đó mất đăng nhập.
func plainForOld(from string) {
	if !sealLoginOn || !isNewer(sealSince, from) {
		return
	}
	sealLoginOn = false
	if err := updateCfg(func(*Config) {}); err != nil {
		logf("[config] Không trả được config về dạng cũ: %v", err)
	}
}

// ---------------------------------------------------------------- che bí mật

const secretMin = 8 // ngắn hơn thì che nhầm chữ thường

var knownSecrets atomic.Pointer[[]string]

// rememberSecrets: SESSION, token đang dùng → hideSecrets che cả khi không đúng khuôn mẫu.
func rememberSecrets(c Config) {
	var l []string
	for _, s := range []string{c.Session, c.TelegramToken} {
		if len(s) >= secretMin {
			l = append(l, s)
		}
	}
	if len(l) > 0 {
		knownSecrets.Store(&l)
	}
}

func hideSecrets(s string) string {
	var l []string
	if p := knownSecrets.Load(); p != nil {
		l = *p
	}
	return redactLine(s, l)
}

// hideErr: lỗi mạng của Go kèm nguyên địa chỉ (có token bot / key) → che trong chính lỗi, giữ nguyên kiểu lỗi.
func hideErr(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		ue.URL = hideSecrets(ue.URL)
	}
	return err
}

// cleanOldLogs: nhật ký do bản cũ ghi có thể còn token → che lại 1 lần lúc khởi động.
func cleanOldLogs() {
	logMu.Lock()
	defer logMu.Unlock()
	for _, p := range []string{logPath, logPath + ".old"} {
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		if s := hideSecrets(string(b)); s != string(b) {
			_ = writeFileAtomic(p, []byte(s))
		}
	}
}
