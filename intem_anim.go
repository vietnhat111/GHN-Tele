package main

// 🎞 Hình động «đang in» cho danh sách dài (2.108.0). Telegram chỉ cho sửa chữ vài giây một lần, nên phần chuyển động là 1
// đoạn hình lặp do điện thoại tự chạy, bot chỉ sửa dòng chữ dưới hình. In xong thì xoá hình, nhắn kết quả.
// Hình vẽ bằng anim/ve.py. Gửi hình không được thì quay về tin chữ như cũ.

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"mime/multipart"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	animMin   = 10 // danh sách từ ngần này đơn mới có hình
	animLife  = 3 * time.Hour
	barCells  = 10
	etaAfter  = 3 // in xong ngần này đơn mới đoán được giờ
	animWait  = 60 * time.Second
	animField = "animation"
)

//go:embed anim/dangin.mp4
var animFile []byte

var (
	animMu sync.Mutex
	animID string // mã tệp Telegram trả về lần gửi đầu, dùng lại khỏi tải lên nữa
)

// printBar: thuần — thanh tiến độ. Chưa xong thì không bao giờ đầy, đã in 1 đơn thì không bao giờ trống.
func printBar(done, total int) string {
	n := 0
	if total > 0 {
		n = done * barCells / total
	}
	if done > 0 {
		n = max(n, 1)
	}
	if n = min(n, barCells); done < total {
		n = min(n, barCells-1)
	}
	return strings.Repeat("🟧", n) + strings.Repeat("⬜", barCells-n)
}

// printEta: thuần — còn khoảng bao lâu, làm tròn. "" = chưa đoán được.
func printEta(done, total int, spent time.Duration) string {
	if done < etaAfter || done >= total {
		return ""
	}
	left := spent / time.Duration(done) * time.Duration(total-done)
	if left < time.Minute {
		return "còn chưa tới 1 phút"
	}
	return fmt.Sprintf("còn khoảng %d phút", int(math.Ceil(left.Minutes())))
}

// printProgress: thuần — chữ của lượt đang in.
func printProgress(name string, done, total int, last string, spent time.Duration) string {
	l := []string{
		"🖨 <b>Đang in cho " + esc(name) + "</b>",
		fmt.Sprintf("%s <b>%d/%d</b> đơn", printBar(done, total), done, total),
	}
	if last != "" {
		l = append(l, "Vừa in: <code>"+esc(last)+"</code>")
	}
	if eta := printEta(done, total, spent); eta != "" {
		l = append(l, "⏱ "+upFirst(eta))
	}
	return strings.Join(l, "\n")
}

// animSend: gửi hình kèm chữ, trả số tin.
func animSend(cfg Config, to chatTarget, text string, keys map[string]interface{}) (int64, error) {
	animMu.Lock()
	defer animMu.Unlock()
	if animID != "" {
		p := map[string]interface{}{"chat_id": to.chat, animField: animID, "caption": text, "parse_mode": "HTML", "disable_notification": true}
		if to.thread > 0 {
			p["message_thread_id"] = to.thread
		}
		if keys != nil {
			p["reply_markup"] = keys
		}
		if r, err := tgCallResult(cfg.TelegramToken, "sendAnimation", p); err == nil {
			return firstID(r), nil
		}
		animID = "" // mã cũ hỏng: tải lên lại
	}
	r, err := animUpload(cfg.TelegramToken, to, text, keys)
	if err != nil {
		return 0, err
	}
	var m struct {
		Animation struct {
			ID string `json:"file_id"`
		} `json:"animation"`
	}
	_ = json.Unmarshal(r, &m)
	animID = m.Animation.ID
	return firstID(r), nil
}

func animUpload(token string, to chatTarget, text string, keys map[string]interface{}) (json.RawMessage, error) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	f := map[string]string{"chat_id": to.chat, "caption": text, "parse_mode": "HTML", "disable_notification": "true", "width": "640", "height": "360", "duration": "3"}
	if to.thread > 0 {
		f["message_thread_id"] = fmt.Sprint(to.thread)
	}
	if keys != nil {
		kj, _ := json.Marshal(keys)
		f["reply_markup"] = string(kj)
	}
	for k, v := range f {
		_ = w.WriteField(k, v)
	}
	fw, _ := w.CreateFormFile(animField, "dang-in.mp4")
	_, _ = fw.Write(animFile)
	_ = w.Close()
	req, _ := http.NewRequest("POST", tgBase+"/bot"+token+"/sendAnimation", &buf)
	req.Header.Set("Content-Type", w.FormDataContentType())
	resp, err := (&http.Client{Timeout: animWait}).Do(req)
	if err != nil {
		return nil, errors.New(friendlyNetErr(hideErr(err)))
	}
	defer resp.Body.Close()
	var r struct {
		Ok          bool            `json:"ok"`
		Description string          `json:"description"`
		Result      json.RawMessage `json:"result"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&r)
	if !r.Ok {
		return nil, fmt.Errorf("Telegram: %s (http %d)", r.Description, resp.StatusCode)
	}
	return r.Result, nil
}

// animStart: đổi tin của lượt này sang tin có hình. false = giữ tin chữ.
func (j *printJob) animStart(cfg Config, text string, keys map[string]interface{}) bool {
	j.msg.Lock()
	defer j.msg.Unlock()
	id, err := animSend(cfg, j.to, text, keys)
	if err != nil || id == 0 {
		logf("[in] Gửi hình đang in: %v", err)
		return false
	}
	rememberDelAfter(j.to.chat, id, animLife, time.Now()) // bot tắt giữa chừng thì hình cũng không quay mãi
	if j.msgID != 0 {
		listEdit(cfg, j.to, j.msgID, "🖨 Tới lượt của "+esc(j.Name)+", xem ở tin dưới 👇", nil)
	}
	j.msgID, j.anim = id, true
	return true
}

// animStop: xoá tin có hình; xoá không được thì ghi là đã xong. Trả về true nếu lượt này có hình.
func (j *printJob) animStop(cfg Config) bool {
	j.msg.Lock()
	defer j.msg.Unlock()
	if !j.anim {
		return false
	}
	if err := tgCall(cfg.TelegramToken, "deleteMessage", map[string]interface{}{"chat_id": j.to.chat, "message_id": j.msgID}); err != nil {
		logf("[in] Xoá hình đang in: %v", err)
		j.sayLocked(cfg, "🖨 Tem của "+esc(j.Name)+": kết quả ở tin dưới 👇", nil)
	}
	j.anim, j.msgID = false, 0
	return true
}
