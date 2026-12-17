package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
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
	_, err := tgCallResult(token, method, params)
	return err
}

// tgCallResult: như tgCall, trả thêm phần "result" của Telegram (vd. tin vừa gửi → message_id).
func tgCallResult(token, method string, params map[string]interface{}) (json.RawMessage, error) {
	var last error
	for try := 0; try < tgRetries; try++ {
		code, data, err := httpJSONTimeout("POST", tgBase+"/bot"+token+"/"+method, nil, params, tgTimeout(method))
		if err != nil {
			last = err
			if tgTimeout(method) == tgSendTimeout && isTimeoutErr(err) {
				break // gửi tin mà quá hạn chờ: Telegram có thể ĐÃ nhận → không gửi lại ngay (tránh tin trùng)
			}
			time.Sleep(time.Duration(try+1) * 2 * time.Second)
			continue
		}
		var resp struct {
			Result      json.RawMessage `json:"result"`
			Ok          bool            `json:"ok"`
			Description string          `json:"description"`
			Parameters  struct {
				RetryAfter int `json:"retry_after"`
			} `json:"parameters"`
		}
		_ = json.Unmarshal(data, &resp)
		if code == 200 && resp.Ok {
			return resp.Result, nil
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
		return nil, tgPermanent{last} // 400/401/403: thử lại cũng vô ích
	}
	return nil, last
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
	_, err := sendTelegramAtID(c, t, text, quiet)
	return err
}

// sendTelegramAtID: gửi, trả về message_id (chỉ khi tin gửi nguyên 1 phần, HTML — để sửa lại sau; 0 = không sửa được).
func sendTelegramAtID(c Config, t chatTarget, text string, quiet bool) (int64, error) {
	parts := splitMsg(text)
	var id int64
	for i, part := range parts {
		if i > 0 {
			time.Sleep(tgGap)
		}
		res, err := tgCallResult(c.TelegramToken, "sendMessage", tgSendParams(t.chat, t.thread, part, quiet))
		plain := false
		if err != nil && isPermanent(err) {
			// HTML lỗi (vd. tên tài xế có ký tự lạ) → gửi lại dạng chữ thường thay vì mất tin
			if strings.Contains(strings.ToLower(err.Error()), "parse entities") {
				logf("[telegram] Tin lỗi định dạng (%v) — đoạn đầu: %q", err, truncate(part, 160))
				// 1) bỏ link gọi điện (thủ phạm hay gặp), giữ in đậm… 2) vẫn lỗi → chữ thường
				if nt := stripTelLinks(part); nt != part {
					res, err = tgCallResult(c.TelegramToken, "sendMessage", tgSendParams(t.chat, t.thread, nt, quiet))
				}
				if err != nil {
					p := tgSendParams(t.chat, t.thread, htmlToPlain(part), quiet)
					delete(p, "parse_mode")
					res, err = tgCallResult(c.TelegramToken, "sendMessage", p)
					plain = true
				}
			} else if t.thread > 0 && strings.Contains(strings.ToLower(err.Error()), "thread not found") {
				// topic bị xoá → gửi vào nhóm chung
				res, err = tgCallResult(c.TelegramToken, "sendMessage", tgSendParams(t.chat, 0, part, quiet))
			}
		}
		if err != nil {
			return 0, err
		}
		_ = plain
		if len(parts) == 1 { // cả khi gửi dạng chữ thường vẫn lấy mã tin — để nhớ, sửa, và không gửi trùng
			var m struct {
				ID int64 `json:"message_id"`
			}
			if json.Unmarshal(res, &m) == nil {
				id = m.ID
			}
		}
	}
	return id, nil
}

// sendTelegramTo: gửi tới từng nơi; trả về những nơi lỗi (để chỉ gửi lại nơi đó,
// không làm nơi đã nhận bị trùng tin).
func sendTelegramTo(c Config, targets []chatTarget, text string, quiet bool) (failed []chatTarget, errs []error) {
	return sendTelegramToRef(c, targets, text, quiet, "")
}

// sendTelegramToMsg: gửi tin + nhớ để sửa (Ref) + thả cảm xúc theo tình hình (Mood).
func sendTelegramToMsg(c Config, targets []chatTarget, m outMsg) (failed []chatTarget, errs []error) {
	for _, t := range targets {
		if m.Ref != "" && sentRecently(m.Ref, t.chat, time.Now()) {
			logf("[telegram] Bỏ tin trùng: xe %s đã báo tới %s", m.Ref, t.chat)
			continue // đã gửi tin "xe đến kho" của chuyến này tới nơi này rồi → không gửi lần nữa
		}
		text, quiet := m.Text, m.Quiet
		if c.AskOnly && m.Short != "" && t.chat == c.TelegramChat && t.chat != c.TelegramPersonal {
			text, quiet = m.Short, true // nhóm chỉ nhận 1 dòng, không chuông
		}
		id, err := sendTelegramAtID(c, t, text, quiet)
		if err != nil {
			failed = append(failed, t)
			errs = append(errs, fmt.Errorf("gửi tới %s: %w", t.chat, err))
			continue
		}
		if id > 0 {
			rememberDel(c, m.Kind, t.chat, id, time.Now())
			if m.Ref != "" {
				rememberSent(m.Ref, t, id, text, time.Now())
			}
			if e := c.moodEmoji(m.Mood, m.Kien); e != "" {
				reactTo(c, t.chat, id, e)
			}
		}
	}
	return
}

// sendTelegramToRef: ref = mã chuyến → nhớ tin đã gửi để sau sửa lại (vd. ✅ bàn giao xong).
func sendTelegramToRef(c Config, targets []chatTarget, text string, quiet bool, ref string) (failed []chatTarget, errs []error) {
	for _, t := range targets {
		id, err := sendTelegramAtID(c, t, text, quiet)
		if err != nil {
			failed = append(failed, t)
			errs = append(errs, fmt.Errorf("gửi tới %s: %w", t.chat, err))
			continue
		}
		if ref != "" && id > 0 {
			rememberSent(ref, t, id, text, time.Now())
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

var reTelLink = regexp.MustCompile(`<a href="tel:[^"]*">([^<]*)</a>`)

// stripTelLinks: thuần — bỏ thẻ link gọi điện, giữ số (Telegram tự nhận số điện thoại).
func stripTelLinks(html string) string { return reTelLink.ReplaceAllString(html, "$1") }

// tgSendTimeout: gửi tin chờ lâu hơn bình thường — mạng kho chậm, Telegram đã nhận tin nhưng trả lời
// muộn mà app tưởng lỗi rồi gửi lại thì nhóm / chat riêng nhận tin TRÙNG.
const tgSendTimeout = 45 * time.Second

func tgTimeout(method string) time.Duration {
	switch method {
	case "sendMessage", "editMessageText", "sendPhoto", "sendDocument":
		return tgSendTimeout
	}
	return httpTimeo
}

// isTimeoutErr: lỗi hết thời gian chờ trả lời (yêu cầu có thể đã tới nơi).
func isTimeoutErr(err error) bool {
	var ne interface{ Timeout() bool }
	if errors.As(err, &ne) && ne.Timeout() {
		return true
	}
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "timeout") || strings.Contains(s, "deadline exceeded")
}
