package main

// Hộp thư chờ: tin Telegram chưa gửi được (mất mạng, Telegram bị chặn) được cất
// xuống đĩa rồi gửi bù ở vòng quét sau — kể cả khi app khởi động lại.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// outboxKeep: tin chờ quá lâu thì bỏ (đã hết giá trị, tránh dội tin cũ).
const outboxKeep = 12 * time.Hour

type outboxTarget struct {
	Chat   string `json:"chat"`
	Thread int    `json:"thread,omitempty"`
}

type outboxItem struct {
	Text  string         `json:"text"`
	Quiet bool           `json:"quiet,omitempty"`
	To    []outboxTarget `json:"to"`
	At    int64          `json:"at"`
	Ref   string         `json:"ref,omitempty"`  // mã chuyến (tin xe đến kho) — chặn gửi trùng
	Kind  string         `json:"kind,omitempty"` // loại tin
}

var outboxMu sync.Mutex

func outboxPath() string { return filepath.Join(exeDir, "outbox.json") }

func outboxLoad() []outboxItem {
	var items []outboxItem
	if b, err := os.ReadFile(outboxPath()); err == nil {
		_ = json.Unmarshal(b, &items)
	}
	return items
}

func outboxSave(items []outboxItem) {
	if len(items) == 0 {
		_ = os.Remove(outboxPath())
		return
	}
	if b, err := json.Marshal(items); err == nil {
		_ = writeFileAtomic(outboxPath(), b)
	}
}

func outboxAdd(m outMsg) {
	outboxMu.Lock()
	defer outboxMu.Unlock()
	it := outboxItem{Text: m.Text, Quiet: m.Quiet, At: m.At, Ref: m.Ref, Kind: m.Kind}
	for _, t := range m.To {
		it.To = append(it.To, outboxTarget{t.chat, t.thread})
	}
	items := outboxLoad()
	if it.Ref != "" {
		for _, old := range items {
			if old.Ref == it.Ref && sameTargets(old.To, it.To) {
				return // tin xe đến kho của chuyến này đã nằm trong hộp thư chờ rồi
			}
		}
	}
	items = append(items, it)
	if len(items) > 200 {
		items = items[len(items)-200:]
	}
	outboxSave(items)
}

// outboxTake: lấy hết tin chờ còn hạn (xoá khỏi đĩa) để đưa lại vào hàng đợi.
// Tin gửi bù có dòng đầu ghi rõ giờ gốc.
func outboxTake(now time.Time) []outMsg {
	outboxMu.Lock()
	defer outboxMu.Unlock()
	items := outboxLoad()
	if len(items) == 0 {
		return nil
	}
	outboxSave(nil)
	var out []outMsg
	dropped := 0
	for _, it := range items {
		at := time.UnixMilli(it.At)
		if now.Sub(at) > outboxKeep {
			dropped++
			continue
		}
		m := outMsg{Text: it.Text, Quiet: true, At: it.At, Ref: it.Ref, Kind: it.Kind} // gửi bù: không rung chuông dồn dập; giữ Ref để không gửi trùng
		if len(it.Text) < 3 || it.Text[:3] != "⌛" {
			m.Text = "⌛ <i>Gửi bù — tin lúc " + at.Format("15:04 02/01") + " (mất kết nối Telegram)</i>\n" + it.Text
		}
		for _, t := range it.To {
			m.To = append(m.To, chatTarget{t.Chat, t.Thread})
		}
		out = append(out, m)
	}
	if dropped > 0 {
		logf("[telegram] Bỏ %d tin chờ quá %v", dropped, outboxKeep)
	}
	return out
}

// outboxFlush: hàng đợi đang rảnh thì gửi bù tin chờ.
func outboxFlush(now time.Time) {
	if len(liveQueue) > 0 {
		return
	}
	for _, m := range outboxTake(now) {
		enqueue(m)
	}
}

// writeFileAtomic: ghi ra file tạm rồi đổi tên — mất điện giữa chừng không làm hỏng file cũ.
func writeFileAtomic(path string, b []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		// Windows: file đang bị tiến trình khác mở đọc → ghi thẳng
		_ = os.Remove(tmp)
		return os.WriteFile(path, b, 0600)
	}
	return nil
}

func sameTargets(a, b []outboxTarget) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
