// Package temcheck: kiểm tra đường in: máy in «Tem GHN» → bot → trạm in → máy in tem. Phần thuần: đọc kết quả, nói chỗ hỏng.
// Dùng chung cho tiện ích cài máy in và lệnh /in kiemtra của bot.
package temcheck

import (
	"fmt"
	"strings"
	"time"

	"ghn-tele/inproto"
	"ghn-tele/winkit"
)

const (
	PrinterName = "Tem GHN"

	testWait  = 90 * time.Second
	testEvery = time.Second

	StepBot = 3 // vị trí chặng «Bot trên máy này» trong Walk

	labelTenth = 800 // tem 80 mm
	labelSlack = 20  // lệch dưới 2 mm coi như đúng
)

// Is80: vùng in được đúng cỡ tem, đơn vị 0,1 mm.
func Is80(w, h int) bool {
	near := func(n int) bool { return n >= labelTenth-labelSlack && n <= labelTenth+labelSlack }
	return near(w) && near(h)
}

// script: máy in «Tem GHN» đang đặt ra sao.
func script() string {
	return "$p = Get-Printer -Name " + winkit.Quote(PrinterName) + ` -ErrorAction SilentlyContinue
if ($p) { "drv=" + $p.DriverName; "port=" + $p.PortName; "jobs=" + $p.JobCount; "state=" + $p.PrinterStatus
  $q = Get-PrinterPort -Name $p.PortName -ErrorAction SilentlyContinue
  if ($q) { "to=" + $q.PrinterHostAddress + ":" + $q.PortNumber } }
"spooler=" + (Get-Service Spooler).Status
`
}

// Look: máy in «Tem GHN» trong Windows.
type Look struct{ Drv, Port, Jobs, State, To, Spooler string }

func parse(out string) (l Look) {
	for _, s := range winkit.Lines(out) {
		k, v, _ := strings.Cut(strings.TrimSpace(s), "=")
		switch k {
		case "drv":
			l.Drv = v
		case "port":
			l.Port = v
		case "jobs":
			l.Jobs = v
		case "state":
			l.State = v
		case "to":
			l.To = v
		case "spooler":
			l.Spooler = v
		}
	}
	return l
}

// Step: 1 chặng đã xem. Fix rỗng = tốt.
type Step struct{ Name, Fix string }

// Walk: xem các chặng trước khi in thử, theo thứ tự dữ liệu đi qua.
func Walk(l Look, w, h int, bot bool, info inproto.RawInfo) []Step {
	s := []Step{{Name: "Dịch vụ in của Windows"}, {Name: "Máy in «" + PrinterName + "»"}, {Name: "Khổ giấy"}, {Name: "Bot trên máy này"}, {Name: "Trạm in"}}
	if l.Spooler != "Running" {
		s[0].Fix = "Đang tắt. Khởi động lại máy."
	}
	switch {
	case l.Drv == "":
		s[1].Fix = "Không có. Chạy lại tiện ích để cài."
	case l.To != "127.0.0.1:"+inproto.RawPort:
		s[1].Fix = "Trỏ sai cổng. Chạy lại tiện ích, chọn No để cài lại."
	case info.Driver != "" && !strings.EqualFold(l.Drv, info.Driver):
		s[1].Fix = "Driver là " + l.Drv + ", bên trạm in là " + info.Driver + ". Chạy lại tiện ích, chọn No để cài lại."
	case strings.Contains(l.State, "Paused"):
		s[1].Fix = "Đang tạm dừng. Mở hàng đợi của máy in, bỏ dấu chọn Pause."
	case strings.Contains(l.State, "Offline"):
		s[1].Fix = "Đang ở chế độ ngoại tuyến. Mở hàng đợi của máy in, bỏ dấu chọn Use Printer Offline."
	}
	switch {
	case l.Drv == "":
		s[2].Fix = "Chưa xem được."
	case w == 0:
		s[2].Fix = "Driver không trả lời. Chạy lại tiện ích, chọn No để cài lại."
	case !Is80(w, h):
		s[2].Fix = fmt.Sprintf("Đang là %d x %d mm. Mở Printing preferences, chọn khổ 80 x 80.", (w+5)/10, (h+5)/10)
	}
	switch {
	case !bot:
		s[3].Fix = "Không thấy. Mở bot lên."
		s[4].Fix = "Chưa xem được."
	case !info.OK:
		s[4].Fix = winkit.UpFirst(info.Msg)
	case info.Msg != "":
		s[4].Fix = winkit.UpFirst(info.Msg)
	case !info.Stat:
		s[3].Fix = "Bản cũ, cập nhật lên 2.100.0 mới in thử được."
	}
	return s
}

// Good: chặng nào cũng tốt.
func Good(l []Step) bool {
	for _, s := range l {
		if s.Fix != "" {
			return false
		}
	}
	return true
}

// verdict: tem thử đi tới đâu. done = biết kết quả rồi, khỏi đợi nữa.
func verdict(from, now inproto.RawState) (s Step, done bool) {
	s.Name = "In thử"
	switch {
	case now.Done > from.Done:
		return s, true
	case now.Unsure > from.Unsure:
		s.Fix = "Mất liên lạc với trạm in giữa chừng, tem có thể đã ra. Xem mạng của máy có máy in."
		return s, true
	case now.Waiting > from.Waiting && now.Why != "":
		s.Fix = "Bot đã nhận nhưng chưa in được: " + now.Why + ". Bot giữ lại, in được là tự in."
		return s, true
	case now.Waiting > from.Waiting:
		s.Fix = "Bot đã nhận nhưng trạm in chưa trả lời. Xem máy in có đang bận không."
		return s, false
	}
	s.Fix = "Windows chưa gửi được dữ liệu tới bot. Mở hàng đợi của máy in, xoá lệnh kẹt rồi chạy lại tiện ích, chọn No để cài lại."
	return s, false
}

// Follow: in thử rồi theo lệnh đó tới máy in. tem = số tem bot đếm được trong lệnh, 0 = không đếm được.
func Follow(state func() (inproto.RawState, bool), print func() error) (last Step, tem int) {
	return follow(state, print, testWait, testEvery)
}

func follow(state func() (inproto.RawState, bool), print func() error, wait, every time.Duration) (Step, int) {
	last := Step{Name: "In thử"}
	from, ok := state()
	if !ok {
		last.Fix = "Mất liên lạc với bot."
		return last, 0
	}
	if err := print(); err != nil {
		last.Fix = winkit.UpFirst(err.Error())
		return last, 0
	}
	last.Fix = "Mất liên lạc với bot."
	for end := time.Now().Add(wait); ; time.Sleep(every) {
		if now, ok := state(); ok {
			var done bool
			if last, done = verdict(from, now); done {
				return last, now.Tem
			}
		}
		if time.Now().After(end) {
			return last, 0
		}
	}
}
