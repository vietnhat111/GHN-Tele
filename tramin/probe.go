package main

// Khám driver và máy in (OpDriver): khổ giấy, tình trạng, bộ đếm. Phần thuần: đọc kết quả. Phần gọi Windows ở
// probe_windows.go. Chỉ đọc, không đổi cài đặt nào, không in ra giấy.

import (
	"fmt"
	"strconv"
	"strings"

	"ghn-tele/inproto"
	"ghn-tele/winkit"
)

// psProbe: thông tin driver, cổng, bộ đếm của Windows (đếm từ lúc dịch vụ in khởi động).
func psProbe(name string) string {
	return `$n = ` + winkit.Quote(name) + `
$p = Get-CimInstance Win32_Printer | Where-Object { $_.Name -eq $n }
if ($p) { "port=" + $p.PortName; "bidi=" + [int][bool]$p.EnableBIDI
  try { $d = Get-PrinterDriver -Name $p.DriverName -ErrorAction Stop | Select-Object -First 1; "maker=" + $d.Manufacturer; "ver=" + $d.DriverVersion } catch { } }
try { $c = Get-CimInstance Win32_PerfRawData_Spooler_PrintQueue -ErrorAction Stop | Where-Object { $_.Name -eq $n }; if ($c) { "pages=" + $c.TotalPagesPrinted; "jobs=" + $c.TotalJobsPrinted } } catch { }
`
}

// parseProbe: đọc các dòng khoá=giá trị.
func parseProbe(out string, d *inproto.DriverInfo) {
	for _, l := range strings.Split(out, "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(l), "=")
		if !ok || v == "" {
			continue
		}
		n, err := strconv.ParseUint(v, 10, 64)
		switch k {
		case "port":
			d.Port = v
		case "maker":
			d.Maker = v
		case "bidi":
			d.Bidi = v == "1"
		case "ver":
			if err == nil && n > 0 { // 4 số 16 bit ghép lại
				v = fmt.Sprintf("%d.%d.%d.%d", n>>48, n>>32&0xffff, n>>16&0xffff, n&0xffff)
			}
			d.Ver = v
		case "pages":
			if err == nil {
				d.Pages, d.Counted = int(n), true
			}
		case "jobs":
			if err == nil {
				d.Jobs = int(n)
			}
		}
	}
}

// usbName: cổng «USB001» → 1. Không phải cổng USB thì 0.
func usbName(port string) int {
	n, err := strconv.Atoi(strings.TrimPrefix(strings.ToUpper(port), "USB"))
	if err != nil || !strings.HasPrefix(strings.ToUpper(port), "USB") {
		return 0
	}
	return n
}

// usbPath: tên khoá trong registry → đường dẫn mở thiết bị.
func usbPath(key string) (string, bool) {
	if !strings.HasPrefix(key, `##?#`) {
		return "", false
	}
	return `\\?\` + strings.TrimPrefix(key, `##?#`), true
}

// cleanReply: chữ máy in trả về, bỏ ký tự điều khiển.
func cleanReply(b []byte) string {
	s := strings.Map(func(r rune) rune {
		if r < ' ' || r > '~' {
			return -1
		}
		return r
	}, string(b))
	return s[:min(len(s), 60)]
}

// escStatus: byte tình trạng kiểu ESC/POS luôn có dạng 0xx1xx10.
func escStatus(b byte) bool { return b&0x93 == 0x12 }
