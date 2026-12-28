package main

// 📒 Sổ in (2.86.0, soin.json): mã đơn nào ra giấy lúc nào, tem nào in hỏng còn thiếu. Chỉ có mã đơn, không có
// thông tin khách. /in so [ngày] · /in tiep · /in lai. Lõi thuần: soInTrim, soInMissing, soInText.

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
	soInDays = 30
	soInMax  = 8000 // vài ngày in dồn dập, mỗi ngày cả nghìn tem
	soInShow = 40   // số mã hiện trong 1 lần xem
)

type soInLine struct {
	At   time.Time `json:"at"`
	Code string    `json:"code"`
	Fail bool      `json:"fail,omitempty"` // chưa ra giấy
	Who  string    `json:"who,omitempty"`  // ai in (tên gọi)
}

var soInMu sync.Mutex

func soInPath() string { return filepath.Join(exeDir, "soin.json") }

func loadSoInLocked() []soInLine {
	var l []soInLine
	if b, err := os.ReadFile(soInPath()); err == nil {
		_ = json.Unmarshal(b, &l)
	}
	return l
}

func loadSoIn() []soInLine {
	soInMu.Lock()
	defer soInMu.Unlock()
	return loadSoInLocked()
}

func soInAdd(add []soInLine, now time.Time) {
	if len(add) == 0 {
		return
	}
	soInMu.Lock()
	defer soInMu.Unlock()
	b, err := json.Marshal(soInTrim(append(loadSoInLocked(), add...), now))
	if err == nil {
		err = writeFileAtomic(soInPath(), b)
	}
	if err != nil {
		logf("[in] Không ghi được sổ in: %v", err)
	}
}

// soInTrim: bỏ dòng quá cũ, giữ tối đa soInMax dòng mới nhất.
func soInTrim(l []soInLine, now time.Time) []soInLine {
	var out []soInLine
	for _, x := range l {
		if now.Sub(x.At) < soInDays*24*time.Hour {
			out = append(out, x)
		}
	}
	if n := len(out); n > soInMax {
		out = out[n-soInMax:]
	}
	return out
}

func soInDay(l []soInLine, day time.Time) []soInLine {
	var out []soInLine
	for _, x := range l {
		if dayKey(x.At.In(time.Local)) == dayKey(day) {
			out = append(out, x)
		}
	}
	return out
}

// soInMissing: các mã in hỏng trong ngày mà sau đó chưa in được.
func soInMissing(l []soInLine, day time.Time) []string {
	last := map[string]bool{}
	var order []string
	for _, x := range soInDay(l, day) {
		if _, ok := last[x.Code]; !ok {
			order = append(order, x.Code)
		}
		last[x.Code] = x.Fail
	}
	var out []string
	for _, c := range order {
		if last[c] {
			out = append(out, c)
		}
	}
	return out
}

func soInText(l []soInLine, day time.Time, today bool) string {
	label := "hôm nay"
	if !today {
		label = "ngày " + day.Format("02/01")
	}
	n, sheets := map[string]int{}, 0
	at := map[string]time.Time{}
	var order []string
	for _, x := range soInDay(l, day) {
		if x.Fail {
			continue
		}
		if n[x.Code] == 0 {
			order = append(order, x.Code)
		}
		n[x.Code]++
		sheets++
		at[x.Code] = x.At
	}
	miss := soInMissing(l, day)
	if sheets == 0 && len(miss) == 0 {
		return "📒 Sổ in " + label + ": chưa in tem nào ở trạm in."
	}
	lines := []string{fmt.Sprintf("📒 <b>Sổ in %s</b>: %d tem, %d tờ", label, len(order), sheets)}
	if k := len(order) - soInShow; k > 0 {
		order = order[k:]
		lines = append(lines, fmt.Sprintf("(%d tem mới nhất)", soInShow))
	}
	for i := len(order) - 1; i >= 0; i-- {
		c := order[i]
		s := at[c].In(time.Local).Format("15:04") + " <code>" + esc(c) + "</code>"
		if n[c] > 1 {
			s += fmt.Sprintf(" · %d tờ", n[c])
		}
		lines = append(lines, s)
	}
	if len(miss) > 0 {
		lines = append(lines, fmt.Sprintf("⚠️ Còn thiếu %d: <code>%s</code>", len(miss), esc(strings.Join(miss, " "))))
		if today {
			lines = append(lines, "In các tem thiếu: /in tiep")
		}
	}
	return strings.Join(lines, "\n")
}

// soInDate: thuần — "24/12", "hom qua" → ngày; năm lấy lần gần nhất đã qua.
func soInDate(s string, now time.Time) (time.Time, bool) {
	switch foldVi(strings.TrimSpace(s)) {
	case "", "nay", "hom nay":
		return now, true
	case "qua", "hom qua":
		return now.AddDate(0, 0, -1), true
	}
	for _, y := range []int{now.Year(), now.Year() - 1} {
		if d, err := time.ParseInLocation("2/1/2006", fmt.Sprintf("%s/%d", strings.TrimSpace(s), y), time.Local); err == nil && !d.After(now) {
			return d, true
		}
	}
	return now, false
}

// intemTools: tiện ích in của chủ app. ok=false: không phải lệnh tiện ích. codes khác rỗng: in các mã này.
func intemTools(cfg Config, args []string, private bool, now time.Time) (text string, codes []string, ok bool) {
	switch foldVi(args[0]) {
	case "so":
		d, valid := soInDate(strings.Join(args[1:], " "), now)
		if !valid {
			return "Cách dùng: /in so · /in so hom qua · /in so 24/12", nil, true
		}
		tem, kho := loadSoIn(), khoText(loadKho(), d)
		text := soInText(tem, d, dayKey(d) == dayKey(now))
		switch {
		case kho == "":
			return text, nil, true
		case len(soInDay(tem, d)) == 0: // ngày đó chỉ in từ máy kho
			return "📒 " + kho, nil, true
		}
		return text + "\n\n" + kho, nil, true
	case "ai": // 👤 ai đã in mã nào
		return whoCommand(args[1:], private, now), nil, true
	case "dt", "dienthoai": // 📱 danh sách từ điện thoại tự in
		return phoneAutoCommand(cfg, args[1:]), nil, true
	case "chup": // 📷 đọc mã trong ảnh chụp
		return photoCommand(cfg, args[1:]), nil, true
	case "ngan": // 🔖 tem ngăn đầu xấp
		return splitCommand(cfg, args[1:]), nil, true
	case "cho": // 🖥 lệnh in từ máy kho đang chờ
		return queueCommand(args[1:], private, now), nil, true
	case "doan": // ✂️ in lại một đoạn danh sách máy kho
		return keepCommand(args[1:], now), nil, true
	case "kiemtra", "kiem", "check": // 🩺 đường in từ máy kho
		return checkCommand(cfg, args[1:], private), nil, true
	case "driver", "kham": // 🩺 khám driver máy in
		return driverCommand(cfg), nil, true
	case "cuon", "giay": // 🧻 cuộn giấy
		return rollCommand(cfg, args[1:]), nil, true
	case "khoa", "pin":
		return lockCommand(cfg, args[1:], private), nil, true
	case "nhac":
		return watchCommand(cfg, args[1:]), nil, true
	case "chinh":
		if cfg.StationKey == "" {
			return "🖨 Chưa có trạm in. " + stationHelp, nil, true
		}
		if !private {
			return "🎚 Anh chỉnh tem trong chat riêng với em nha.", nil, true
		}
		return tuneSend(cfg), nil, true
	case "tiep":
		if miss := soInMissing(loadSoIn(), now); len(miss) > 0 {
			return "", miss, true
		}
		return "👌 Hôm nay không còn tem nào in hỏng.", nil, true
	case "lai":
		if len(args) > 1 {
			return "", nil, false
		}
		l := loadSoIn()
		for i := len(l) - 1; i >= 0; i-- {
			if !l[i].Fail {
				return "", []string{l[i].Code, "lai"}, true
			}
		}
		return "📒 Sổ in chưa có tem nào.", nil, true
	}
	return "", nil, false
}
