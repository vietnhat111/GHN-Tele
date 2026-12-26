package main

// Kiểm tra đường in: máy in «Tem GHN» → bot → trạm in → máy in tem. Phần thuần: đọc kết quả, nói chỗ hỏng.

import (
	"fmt"
	"strings"

	"ghn-tele/inproto"
	"ghn-tele/winkit"
)

const (
	labelTenth = 800 // tem 80 mm
	labelSlack = 20  // lệch dưới 2 mm coi như đúng
)

// is80: vùng in được đúng cỡ tem, đơn vị 0,1 mm.
func is80(w, h int) bool {
	near := func(n int) bool { return n >= labelTenth-labelSlack && n <= labelTenth+labelSlack }
	return near(w) && near(h)
}

// psLook: máy in «Tem GHN» đang đặt ra sao.
func psLook() string {
	return "$p = Get-Printer -Name " + winkit.Quote(printerName) + ` -ErrorAction SilentlyContinue
if ($p) { "drv=" + $p.DriverName; "port=" + $p.PortName; "jobs=" + $p.JobCount; "state=" + $p.PrinterStatus
  $q = Get-PrinterPort -Name $p.PortName -ErrorAction SilentlyContinue
  if ($q) { "to=" + $q.PrinterHostAddress + ":" + $q.PortNumber } }
"spooler=" + (Get-Service Spooler).Status
`
}

type look struct{ drv, port, jobs, state, to, spooler string }

func parseLook(out string) (l look) {
	for _, s := range winkit.Lines(out) {
		k, v, _ := strings.Cut(strings.TrimSpace(s), "=")
		switch k {
		case "drv":
			l.drv = v
		case "port":
			l.port = v
		case "jobs":
			l.jobs = v
		case "state":
			l.state = v
		case "to":
			l.to = v
		case "spooler":
			l.spooler = v
		}
	}
	return l
}

// step: 1 chặng đã xem. fix rỗng = tốt.
type step struct{ name, fix string }

// walk: xem các chặng trước khi in thử, theo thứ tự dữ liệu đi qua.
func walk(l look, w, h int, bot bool, info inproto.RawInfo) []step {
	s := []step{{name: "Dịch vụ in của Windows"}, {name: "Máy in «" + printerName + "»"}, {name: "Khổ giấy"}, {name: "Bot trên máy này"}, {name: "Trạm in"}}
	if l.spooler != "Running" {
		s[0].fix = "Đang tắt. Khởi động lại máy."
	}
	switch {
	case l.drv == "":
		s[1].fix = "Không có. Chạy lại tiện ích để cài."
	case l.to != "127.0.0.1:"+inproto.RawPort:
		s[1].fix = "Trỏ sai cổng. Chạy lại tiện ích, chọn No để cài lại."
	case info.Driver != "" && !strings.EqualFold(l.drv, info.Driver):
		s[1].fix = "Driver là " + l.drv + ", bên trạm in là " + info.Driver + ". Chạy lại tiện ích, chọn No để cài lại."
	case strings.Contains(l.state, "Paused"):
		s[1].fix = "Đang tạm dừng. Mở hàng đợi của máy in, bỏ dấu chọn Pause."
	case strings.Contains(l.state, "Offline"):
		s[1].fix = "Đang ở chế độ ngoại tuyến. Mở hàng đợi của máy in, bỏ dấu chọn Use Printer Offline."
	}
	switch {
	case l.drv == "":
		s[2].fix = "Chưa xem được."
	case w == 0:
		s[2].fix = "Driver không trả lời. Chạy lại tiện ích, chọn No để cài lại."
	case !is80(w, h):
		s[2].fix = fmt.Sprintf("Đang là %d x %d mm. Mở Printing preferences, chọn khổ 80 x 80.", (w+5)/10, (h+5)/10)
	}
	switch {
	case !bot:
		s[3].fix = "Không thấy. Mở bot lên."
		s[4].fix = "Chưa xem được."
	case !info.OK:
		s[4].fix = winkit.UpFirst(info.Msg)
	case info.Msg != "":
		s[4].fix = winkit.UpFirst(info.Msg)
	case !info.Stat:
		s[3].fix = "Bản cũ, cập nhật lên 2.100.0 mới in thử được."
	}
	return s
}

func good(l []step) bool {
	for _, s := range l {
		if s.fix != "" {
			return false
		}
	}
	return true
}

func walkText(l []step) string {
	var b strings.Builder
	for _, s := range l {
		if s.fix == "" {
			b.WriteString("[Tốt]  " + s.name + "\n")
		} else {
			b.WriteString("[HỎNG]  " + s.name + ": " + s.fix + "\n")
		}
	}
	return strings.TrimSpace(b.String())
}

// verdict: tem thử đi tới đâu. done = biết kết quả rồi, khỏi đợi nữa.
func verdict(from, now inproto.RawState) (s step, done bool) {
	s.name = "In thử"
	switch {
	case now.Done > from.Done:
		return s, true
	case now.Unsure > from.Unsure:
		s.fix = "Mất liên lạc với trạm in giữa chừng, tem có thể đã ra. Xem mạng của máy có máy in."
		return s, true
	case now.Waiting > from.Waiting && now.Why != "":
		s.fix = "Bot đã nhận nhưng chưa in được: " + now.Why + ". Bot giữ lại, in được là tự in."
		return s, true
	case now.Waiting > from.Waiting:
		s.fix = "Bot đã nhận nhưng trạm in chưa trả lời. Xem máy in có đang bận không."
		return s, false
	}
	s.fix = "Windows chưa gửi được dữ liệu tới bot. Mở hàng đợi của máy in, xoá lệnh kẹt rồi chạy lại tiện ích, chọn No để cài lại."
	return s, false
}
