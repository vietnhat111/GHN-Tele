package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// ------------------------------------------------------------------ tin Telegram

// ------------------------------------------------------------------ telegram

// tgPermanent: lỗi gửi lại cũng vô ích (chat not found, bot bị chặn, sai token...).
type tgPermanent struct{ error }

func isPermanent(err error) bool {
	var p tgPermanent
	return errors.As(err, &p)
}

func tgCall(token, method string, params map[string]interface{}) error {
	var last error
	for try := 0; try < tgRetries; try++ {
		code, data, err := httpJSON("POST", tgBase+"/bot"+token+"/"+method, nil, params)
		if err != nil {
			last = err
			time.Sleep(time.Duration(try+1) * 2 * time.Second)
			continue
		}
		var resp struct {
			Ok          bool   `json:"ok"`
			Description string `json:"description"`
			Parameters  struct {
				RetryAfter int `json:"retry_after"`
			} `json:"parameters"`
		}
		_ = json.Unmarshal(data, &resp)
		if code == 200 && resp.Ok {
			return nil
		}
		last = fmt.Errorf("Telegram: %s (http %d)", resp.Description, code)
		if code == 429 { // bị giới hạn tần suất → chờ đúng retry_after
			wait := resp.Parameters.RetryAfter
			if wait <= 0 {
				wait = 3
			}
			time.Sleep(time.Duration(wait) * time.Second)
			continue
		}
		if code >= 500 { // lỗi tạm thời của Telegram
			time.Sleep(time.Duration(try+1) * 2 * time.Second)
			continue
		}
		return tgPermanent{last} // 400/401/403: thử lại cũng vô ích
	}
	return last
}

// cutByte: vị trí cắt an toàn theo biên ký tự UTF-8 (không cắt giữa 1 chữ).
func cutByte(s string, n int) int {
	if n >= len(s) {
		return len(s)
	}
	for n > 0 && s[n]&0xC0 == 0x80 {
		n--
	}
	return n
}

// splitMsg: Telegram giới hạn 4096 ký tự/tin → cắt thành nhiều phần,
// ưu tiên cắt ở cuối dòng để không làm vỡ thẻ HTML.
func splitMsg(text string) []string {
	if len(text) <= tgMaxLen {
		return []string{text}
	}
	var out []string
	var cur strings.Builder
	for _, line := range strings.SplitAfter(text, "\n") {
		for len(line) > tgMaxLen {
			n := cutByte(line, tgMaxLen)
			if n == 0 {
				n = tgMaxLen
			}
			out = append(out, line[:n])
			line = line[n:]
		}
		if cur.Len() > 0 && cur.Len()+len(line) > tgMaxLen {
			out = append(out, cur.String())
			cur.Reset()
		}
		cur.WriteString(line)
	}
	if cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}

// tgSendParams: tham số sendMessage. Nhóm forum (Topics) cần message_thread_id
// để tin vào đúng topic thay vì rơi vào "General". quiet = không rung/chuông.
func tgSendParams(chat string, thread int, text string, quiet ...bool) map[string]interface{} {
	p := map[string]interface{}{
		"chat_id":                  chat,
		"text":                     text,
		"parse_mode":               "HTML",
		"disable_web_page_preview": true,
	}
	if thread > 0 {
		p["message_thread_id"] = thread
	}
	if len(quiet) > 0 && quiet[0] {
		p["disable_notification"] = true
	}
	return p
}

func sendTelegramAt(c Config, t chatTarget, text string, quiet bool) error {
	for i, part := range splitMsg(text) {
		if i > 0 {
			time.Sleep(tgGap)
		}
		err := tgCall(c.TelegramToken, "sendMessage", tgSendParams(t.chat, t.thread, part, quiet))
		if err != nil && isPermanent(err) {
			// HTML lỗi (vd. tên tài xế có ký tự lạ) → gửi lại dạng chữ thường thay vì mất tin
			if strings.Contains(strings.ToLower(err.Error()), "parse entities") {
				p := tgSendParams(t.chat, t.thread, htmlToPlain(part), quiet)
				delete(p, "parse_mode")
				err = tgCall(c.TelegramToken, "sendMessage", p)
			} else if t.thread > 0 && strings.Contains(strings.ToLower(err.Error()), "thread not found") {
				// topic bị xoá → gửi vào nhóm chung
				err = tgCall(c.TelegramToken, "sendMessage", tgSendParams(t.chat, 0, part, quiet))
			}
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// sendTelegramTo: gửi tới từng nơi; trả về những nơi lỗi (để chỉ gửi lại nơi đó,
// không làm nơi đã nhận bị trùng tin).
func sendTelegramTo(c Config, targets []chatTarget, text string, quiet bool) (failed []chatTarget, errs []error) {
	for _, t := range targets {
		if err := sendTelegramAt(c, t, text, quiet); err != nil {
			failed = append(failed, t)
			errs = append(errs, fmt.Errorf("gửi tới %s: %w", t.chat, err))
		}
	}
	return
}

func sendTelegram(c Config, text string) error {
	_, errs := sendTelegramTo(c, c.targets(), text, false)
	if len(errs) > 0 {
		return errs[0]
	}
	return nil
}
