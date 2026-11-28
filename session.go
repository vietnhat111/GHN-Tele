package main

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// ------------------------------------------------------------------ jwt / session

// jwtExpiredAt: đọc hạn SESSION từ payload JWT.
// Trả về ok=false khi KHÔNG đọc được hạn (token rác / không phải JWT) —
// trước đây các nhánh lỗi trả về true nên menu hiện "hết hạn 01/01 00:00".
func jwtExpiredAt(session string) (time.Time, bool) {
	parts := strings.Split(session, ".")
	if len(parts) < 2 {
		return time.Time{}, false
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		payload, err = base64.StdEncoding.DecodeString(parts[1] + strings.Repeat("=", (4-len(parts[1])%4)%4))
		if err != nil {
			return time.Time{}, false
		}
	}
	var p struct {
		Expired json.RawMessage `json:"expired"`
		Exp     json.RawMessage `json:"exp"`
	}
	if err := json.Unmarshal(payload, &p); err != nil {
		return time.Time{}, false
	}
	raw := p.Expired
	if len(raw) == 0 {
		raw = p.Exp
	}
	if len(raw) == 0 {
		return time.Time{}, false
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02 15:04:05"} {
			if t, e := time.Parse(layout, s); e == nil {
				return t, true
			}
		}
	}
	var n int64
	if err := json.Unmarshal(raw, &n); err == nil {
		if n > 1e12 {
			return time.UnixMilli(n), true
		}
		if n > 1e9 {
			return time.Unix(n, 0), true
		}
	}
	return time.Time{}, false
}

func extendSession(c *Config) error {
	code, data, err := httpJSON("GET", apiBase+"/iam/v1/session/extended", map[string]string{
		"Authorization": "Bearer " + c.Session,
		"Origin":        "https://nhanh.ghn.vn",
	}, nil)
	if err != nil {
		return err
	}
	var resp struct {
		Status  string `json:"status"`
		Message string `json:"message"`
	}
	_ = json.Unmarshal(data, &resp)
	if code != 200 || resp.Status != "OK" || resp.Message == "" {
		return fmt.Errorf("extend session thất bại (http %d) %s", code, resp.Message)
	}
	c.Session = resp.Message
	if err := saveSession(c); err != nil {
		return err
	}
	logf("[session] Đã gia hạn SESSION")
	return nil
}

func ensureSession(c *Config) error {
	if c.Session == "" {
		if c.autoSessionOn() {
			if err := tryBrowserSession(c, false); err == nil {
				return nil
			}
		}
		return errors.New("chưa có SESSION")
	}
	exp, ok := jwtExpiredAt(c.Session)
	if !ok {
		return nil
	}
	left := time.Until(exp)
	if left > 4*time.Hour {
		return nil
	}
	logf("[session] Còn %.0f phút, thử gia hạn...", left.Minutes())
	err := extendSession(c)
	if err == nil {
		return nil
	}
	if c.autoSessionOn() {
		// GHN không cho gia hạn → thử lấy SESSION mới từ trình duyệt
		logf("[session] Gia hạn lỗi (%v) — thử lấy từ trình duyệt", err)
		if bErr := tryBrowserSession(c, false); bErr == nil {
			return nil
		}
	}
	if left > time.Minute {
		// SESSION vẫn còn hạn (gia hạn lỗi thường do mạng chập chờn) → dùng tiếp, vòng sau thử lại
		logf("[session] Chưa gia hạn được, SESSION còn %.0f phút — dùng tiếp", left.Minutes())
		return nil
	}
	return err
}

func isAuthErr(err error) bool {
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "token") || strings.Contains(s, "401") || strings.Contains(s, "403") || strings.Contains(s, "unauthorized")
}
