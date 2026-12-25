package main

// 📒 Sổ in máy kho (2.93.0, soinkho.json): đếm lệnh in từ phần mềm trên máy kho. Chỉ có giờ và số lệnh, không có nội dung tem.
// Tách khỏi soin.json vì không biết mã đơn: /in tiep, /in lai không dùng được. Lõi thuần: khoAdd, khoTrim, khoText.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	khoGap  = 5 * time.Minute // các lệnh cách nhau ít hơn thế này là cùng một đợt in
	khoMax  = 2000
	khoShow = 15
)

// khoRun: 1 đợt in.
type khoRun struct {
	From   time.Time `json:"from"`
	To     time.Time `json:"to"`
	Sent   int       `json:"sent,omitempty"`   // đã chuyển ra máy in
	Unsure int       `json:"unsure,omitempty"` // mất liên lạc giữa chừng, có thể đã ra giấy
	Lost   int       `json:"lost,omitempty"`   // bị huỷ hoặc chờ quá lâu, không in
}

// khoAdd: cộng vào đợt đang in, hoặc mở đợt mới. Qua ngày thì luôn là đợt mới.
func khoAdd(l []khoRun, add khoRun, now time.Time) []khoRun {
	if n := len(l); n > 0 {
		if r := &l[n-1]; !now.Before(r.To) && now.Sub(r.To) <= khoGap && dayKey(r.To.In(time.Local)) == dayKey(now.In(time.Local)) {
			r.To, r.Sent, r.Unsure, r.Lost = now, r.Sent+add.Sent, r.Unsure+add.Unsure, r.Lost+add.Lost
			return l
		}
	}
	add.From, add.To = now, now
	return append(l, add)
}

func khoTrim(l []khoRun, now time.Time) []khoRun {
	for len(l) > 0 && (len(l) > khoMax || now.Sub(l[0].To) >= soInDays*24*time.Hour) {
		l = l[1:]
	}
	return l
}

// khoText: phần máy kho trong /in so. "" = ngày đó không in gì.
func khoText(l []khoRun, day time.Time) string {
	var runs []khoRun
	var sum khoRun
	for _, r := range l {
		if dayKey(r.From.In(time.Local)) == dayKey(day) {
			runs = append(runs, r)
			sum.Sent, sum.Unsure, sum.Lost = sum.Sent+r.Sent, sum.Unsure+r.Unsure, sum.Lost+r.Lost
		}
	}
	if len(runs) == 0 {
		return ""
	}
	lines := []string{fmt.Sprintf("🖥 <b>Từ phần mềm máy kho</b>: %d đợt, %s", len(runs), khoCount(sum))}
	if k := len(runs) - khoShow; k > 0 {
		runs = runs[k:]
		lines = append(lines, fmt.Sprintf("(%d đợt mới nhất)", khoShow))
	}
	for i := len(runs) - 1; i >= 0; i-- {
		r := runs[i]
		from, to := r.From.In(time.Local).Format("15:04"), r.To.In(time.Local).Format("15:04")
		if to != from {
			from += "–" + to
		}
		lines = append(lines, from+" · "+khoCount(r))
	}
	return strings.Join(append(lines, "(1 lệnh có thể gồm nhiều tem)"), "\n")
}

func khoCount(r khoRun) string {
	s := fmt.Sprintf("%d lệnh in", r.Sent)
	if r.Unsure > 0 {
		s += fmt.Sprintf(" · ⚠️ %d không chắc đã ra giấy", r.Unsure)
	}
	if r.Lost > 0 {
		s += fmt.Sprintf(" · 🗑 %d bỏ, không in", r.Lost)
	}
	return s
}

var khoMu sync.Mutex

func khoPath() string { return filepath.Join(exeDir, "soinkho.json") }

func loadKhoLocked() []khoRun {
	var l []khoRun
	if b, err := os.ReadFile(khoPath()); err == nil {
		_ = json.Unmarshal(b, &l)
	}
	return l
}

func loadKho() []khoRun {
	khoMu.Lock()
	defer khoMu.Unlock()
	return loadKhoLocked()
}

// khoLog: ghi thêm vào sổ. Hỏng thì chỉ ghi nhật ký, không cản việc in.
func khoLog(add khoRun, now time.Time) {
	if add.Sent+add.Unsure+add.Lost == 0 {
		return
	}
	khoMu.Lock()
	defer khoMu.Unlock()
	b, err := json.Marshal(khoTrim(khoAdd(loadKhoLocked(), add, now), now))
	if err == nil {
		err = writeFileAtomic(khoPath(), b)
	}
	if err != nil {
		logf("[in] Không ghi được sổ in máy kho: %v", err)
	}
}
