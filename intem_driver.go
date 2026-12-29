package main

// 🩺 /in driver (2.97.0): trạm in đọc driver, khổ giấy, tình trạng, bộ đếm rồi gửi về. Lõi thuần: driverText.

import (
	"fmt"
	"strings"

	"ghn-tele/inproto"
	"ghn-tele/stationpkg"
)

const (
	driverMinVer = "1.11.0"
	// chuẩn máy in USB
	lptPaperEmpty, lptNoError = 0x20, 0x08
	// trả lời kiểu ESC/POS: 0x04 là chân ngăn kéo đựng tiền, không liên quan giấy
	escNormal, escDrawer = 0x12, 0x04
)

func driverCommand(cfg Config) string {
	if cfg.StationKey == "" {
		return "🖨 Chưa có trạm in. " + stationHelp
	}
	addr, key, r, err := stationOpen(cfg)
	if err != nil {
		return "⚠️ " + esc(err.Error())
	}
	if r.Ver == "" || stationpkg.Newer(driverMinVer, r.Ver) {
		stationUpgradeSoon(cfg, addr, key, r.Ver)
		return "⬆️ Trạm in là bản cũ, chưa biết khám driver. Em đang tự nâng lên, chừng 1 phút nữa anh gõ lại nha."
	}
	if r, err = stationCall(addr, key, inproto.Request{Op: inproto.OpDriver}, stationPrintWait); err != nil {
		return "⚠️ " + esc(err.Error())
	}
	if !r.OK || r.Probe == nil {
		return "⚠️ " + esc(upFirst(r.Msg))
	}
	return driverText(r.PC, r.Printer, *r.Probe)
}

func mm(tenth int) string {
	return strings.TrimSuffix(strings.Replace(fmt.Sprintf("%.1f", float64(tenth)/10), ".", ",", 1), ",0")
}

// escReply: máy in trả lời kiểu ESC/POS (byte luôn dạng 0xx1xx10), không phải TSPL.
func escReply(b int) bool { return b&0x93 == 0x12 }

// escFine: thuần — máy in kiểu ESC/POS đang bình thường. Có cờ ngăn kéo thì phải thêm cờ USB báo không lỗi mới tin.
func escFine(d inproto.DriverInfo) bool {
	usbOK := d.HasLPT && d.LPT&lptNoError != 0 && d.LPT&lptPaperEmpty == 0
	return d.TSPL == escNormal || d.TSPL == escNormal|escDrawer && usbOK
}

// tsplStatus: byte trả lời lệnh hỏi tình trạng TSPL.
func tsplStatus(b int) string {
	if b == 0 {
		return "sẵn sàng"
	}
	var l []string
	for _, f := range []struct {
		bit  int
		text string
	}{{0x01, "mở nắp"}, {0x02, "kẹt giấy"}, {0x04, "hết giấy"}, {0x08, "hết ruy băng"}, {0x10, "tạm dừng"}, {0x20, "đang in"}, {0x80, "lỗi khác"}} {
		if b&f.bit != 0 {
			l = append(l, f.text)
		}
	}
	if len(l) == 0 {
		return "không rõ"
	}
	return strings.Join(l, ", ")
}

func driverText(pc, printer string, d inproto.DriverInfo) string {
	l := []string{"🩺 <b>Driver máy in</b> · " + esc(pc), "Máy in: " + esc(printer)}
	name := esc(d.Name)
	if d.Ver != "" {
		name += " " + esc(d.Ver)
	}
	if d.Maker != "" {
		name += " · " + esc(d.Maker)
	}
	bidi := "một chiều"
	if d.Bidi {
		bidi = "hai chiều"
	}
	l = append(l, "Driver: "+name, "Cổng: "+esc(d.Port)+" · "+bidi, "", "📏 <b>Giấy</b>")

	switch {
	case d.Set.DPI == 0:
		l = append(l, "⚠️ Driver không trả lời khổ giấy.")
	default:
		mark := "⚠️"
		if d.Set.Is80() {
			mark = "✅"
		}
		s := fmt.Sprintf("%s Đang đặt %s × %s mm", mark, mm(d.Set.W), mm(d.Set.H))
		if d.Form != "" {
			s += " («" + esc(d.Form) + "»)"
		}
		l = append(l, s, fmt.Sprintf("Vùng in được %s × %s mm · %d dpi", mm(d.Set.InW), mm(d.Set.InH), d.Set.DPI))
		if !d.Set.Is80() {
			l = append(l, "In thẳng từ phần mềm sẽ theo khổ này. Tem 80 × 80 thì chỉnh lại trong Printing preferences.")
		}
	}
	if d.Got.DPI > 0 {
		s := fmt.Sprintf("Tem của em in trong vùng %s × %s mm", mm(d.Got.InW), mm(d.Got.InH))
		if d.Got.Is80() {
			s = "✅ " + s
		} else {
			s = "⚠️ " + s + ", không đúng cỡ tem 80 × 80."
		}
		l = append(l, s)
	}

	l = append(l, "", "🩺 <b>Tình trạng máy in</b>")
	if d.HasTSPL {
		said := tsplStatus(d.TSPL)
		if escReply(d.TSPL) {
			if said = "bình thường"; !escFine(d) {
				said = "có gì đó khác thường, xem giấy và nắp máy"
			}
		}
		l = append(l, fmt.Sprintf("✅ Hỏi thẳng máy in được: %s (%02X)", said, d.TSPL))
	} else if d.USBErr == "" {
		l = append(l, "Máy in không trả lời câu hỏi tình trạng.")
	}
	if d.HasLPT {
		s := "có giấy"
		if d.LPT&lptPaperEmpty != 0 {
			s = "hết giấy"
		}
		l = append(l, fmt.Sprintf("Cờ USB: %s (%02X)", s, d.LPT))
	}
	if d.USBErr != "" {
		l = append(l, "⚠️ Hỏi thẳng máy in: "+esc(d.USBErr))
	}

	l = append(l, "", "🔢 <b>Bộ đếm</b>")
	if d.Counted {
		l = append(l, fmt.Sprintf("Windows: %d trang, %d lệnh (từ lúc bật máy)", d.Pages, d.Jobs))
	} else {
		l = append(l, "Windows không cho số đếm.")
	}
	if d.Blind {
		l = append(l, "⚠️ Không đọc được hàng đợi in, tem in thẳng không đếm được.")
	} else {
		l = append(l, "✅ Đọc được hàng đợi in, đếm được tem in thẳng.")
	}
	if d.Miles != "" {
		l = append(l, "Máy in tự đếm quãng giấy: "+esc(d.Miles))
	} else {
		l = append(l, "Máy in không cho xem bộ đếm riêng.")
	}
	if d.Model != "" {
		l = append(l, "Tên máy in tự khai: "+esc(d.Model))
	}
	return strings.Join(l, "\n") + fmt.Sprintf("\n\nMã kiểm tra: %X", d.Status)
}
