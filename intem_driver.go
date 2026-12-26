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
	labelTenthMM = 800 // tem 80 mm
	labelSlack   = 20  // lệch dưới 2 mm coi như đúng

	lptPaperEmpty = 0x20 // chuẩn máy in USB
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

// is80: vùng in được đúng cỡ tem. Khổ giấy của driver thường tính cả khe giữa hai tem nên hay dài hơn.
func is80(a inproto.Area) bool {
	near := func(n int) bool { return n >= labelTenthMM-labelSlack && n <= labelTenthMM+labelSlack }
	return near(a.InW) && near(a.InH)
}

// escReply: máy in trả lời kiểu ESC/POS (byte luôn dạng 0xx1xx10), không phải TSPL.
func escReply(b int) bool { return b&0x93 == 0x12 }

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
		if is80(d.Set) {
			mark = "✅"
		}
		s := fmt.Sprintf("%s Đang đặt %s × %s mm", mark, mm(d.Set.W), mm(d.Set.H))
		if d.Form != "" {
			s += " («" + esc(d.Form) + "»)"
		}
		l = append(l, s, fmt.Sprintf("Vùng in được %s × %s mm · %d dpi", mm(d.Set.InW), mm(d.Set.InH), d.Set.DPI))
		if !is80(d.Set) {
			l = append(l, "In thẳng từ phần mềm sẽ theo khổ này. Tem 80 × 80 thì chỉnh lại trong Printing preferences.")
		}
	}
	if d.Got.DPI > 0 && !is80(d.Got) {
		l = append(l, fmt.Sprintf("⚠️ Em xin khổ 80 × 80 mà driver đưa %s × %s mm.", mm(d.Got.W), mm(d.Got.H)))
	}

	l = append(l, "", "🧻 <b>Báo hết giấy</b>")
	switch {
	case d.Sensed:
		l = append(l, "✅ Driver có báo cho Windows.")
	default:
		l = append(l, "Driver chưa báo lần nào.")
	}
	if d.HasTSPL {
		said := tsplStatus(d.TSPL)
		if escReply(d.TSPL) {
			if said = "bình thường"; d.TSPL != 0x12 {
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
