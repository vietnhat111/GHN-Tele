package main

// ✅ In đủ hết 1 danh sách thì xoá tin mã người dùng đã gửi, tin kết quả có nút 📋 Xem mã để coi lại (2.114.0).
// Còn mã nào lỗi, chưa chắc hay bị bỏ qua thì giữ nguyên tin để dò. Bot không có quyền xoá thì thả 👌.
// Danh sách của tin kết quả ghi ở ketquain.json (chỉ mã đơn), bot khởi động lại vẫn xem được.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	doneView = "kq" // kq0, kq1…: mở trang; kqthu: thu gọn
	doneKeep = 20   // số tin kết quả nhớ được
	doneDays = 3
	doneMark = "👌"
)

type doneList struct {
	ID    string    `json:"id"`
	At    time.Time `json:"at"`
	Text  string    `json:"text"` // chữ của tin kết quả
	Codes []string  `json:"codes"`
}

var doneMu sync.Mutex

func donePath() string { return filepath.Join(exeDir, "ketquain.json") }

func loadDoneLocked() (l []doneList) {
	if b, err := os.ReadFile(donePath()); err == nil {
		_ = json.Unmarshal(b, &l)
	}
	return l
}

func doneAdd(d doneList) {
	doneMu.Lock()
	defer doneMu.Unlock()
	keep := []doneList{d}
	for _, x := range loadDoneLocked() { // mới nhất đứng đầu
		if len(keep) < doneKeep && d.At.Sub(x.At) < doneDays*24*time.Hour {
			keep = append(keep, x)
		}
	}
	b, err := json.Marshal(keep)
	if err == nil {
		err = writeFileAtomic(donePath(), b)
	}
	if err != nil {
		logf("[in] Không ghi được danh sách đã in: %v", err)
	}
}

// doneCard: thuần — chữ và nút của tin kết quả. page < 0 = đang thu gọn.
func doneCard(d doneList, page int) (string, map[string]interface{}) {
	data := func(act string) string { return listPrefix + d.ID + ":" + doneView + act }
	if page < 0 {
		return d.Text, kb([]btn{{"📋 Xem mã", data("0")}})
	}
	n := pagesOf(len(d.Codes))
	page = min(page, n-1)
	var rows [][]btn
	if n > 1 {
		rows = append(rows, pageRow(page, n, func(p int) string { return data(strconv.Itoa(p)) }))
	}
	rows = append(rows, []btn{{"🔼 Thu gọn", data(listFold)}})
	return d.Text + "\n\n" + codePage(d.Codes, nil, page), kb(rows...)
}

func doneCallback(cfg Config, id, act string, to chatTarget, msgID int64) string {
	doneMu.Lock()
	l := loadDoneLocked()
	doneMu.Unlock()
	for _, d := range l {
		if d.ID != id || len(d.Codes) == 0 {
			continue
		}
		page, err := strconv.Atoi(strings.TrimPrefix(act, doneView))
		if err != nil || page < 0 {
			page = -1
		}
		text, keys := doneCard(d, page)
		listEdit(cfg, to, msgID, text, keys)
		return ""
	}
	return "Danh sách này cũ quá, em không còn giữ. Xem sổ in: /in so"
}

// clean: thuần — cả danh sách đã ra giấy, không còn gì phải dò lại.
func (r listResult) clean() bool {
	return !r.Old && !r.Cut && len(r.Rest)+len(r.Bad)+len(r.Unsure)+r.Queued == 0
}

// sourceDone: xoá các tin chứa danh sách; không xoá được thì thả 👌 vào tin cuối.
func sourceDone(cfg Config, to chatTarget, ids []int64) {
	failed := int64(0)
	for _, id := range ids {
		if err := tgCall(cfg.TelegramToken, "deleteMessage", map[string]interface{}{"chat_id": to.chat, "message_id": id}); err != nil {
			logf("[in] Không xoá được tin danh sách đã in: %v", err)
			failed = id
		}
	}
	if failed == 0 {
		return
	}
	if err := tgCall(cfg.TelegramToken, "setMessageReaction", map[string]interface{}{"chat_id": to.chat, "message_id": failed,
		"reaction": []map[string]string{{"type": "emoji", "emoji": doneMark}}}); err != nil {
		logf("[in] Không thả được 👌: %v", err)
	}
}
