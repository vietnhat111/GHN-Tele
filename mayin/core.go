package main

// Lõi thuần: không gọi mạng, không gọi Windows — test được trên mọi máy.

import (
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"net"
	"strings"
	"unicode/utf16"
)

const shareNameMax = 12 // tên chia sẻ ngắn để gõ tay được

// printer: 1 máy in trên máy đang chạy.
type printer struct {
	Name    string
	Driver  string
	Port    string
	Share   string
	Shared  bool
	Default bool
	Offline bool
}

// virtualPrinter: máy in ảo (PDF, OneNote, Fax…) — không phải máy in giấy.
func virtualPrinter(p printer) bool {
	s := strings.ToLower(p.Name + "|" + p.Driver + "|" + p.Port)
	for _, w := range []string{"pdf", "onenote", "xps", "fax", "portprompt:", "anydesk", "teamviewer"} {
		if strings.Contains(s, w) {
			return true
		}
	}
	return false
}

func realPrinters(ps []printer) []printer {
	var out []printer
	for _, p := range ps {
		if !virtualPrinter(p) {
			out = append(out, p)
		}
	}
	return out
}

// cleanShare: tên chia sẻ chỉ gồm chữ không dấu và số; rỗng → "" (gõ lại).
func cleanShare(s string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(strings.TrimSpace(s)) {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
		if b.Len() == shareNameMax {
			break
		}
	}
	return b.String()
}

// scanTargets: các IP cùng 3 số đầu với máy này (tối đa 254/mạng), bỏ chính nó.
func scanTargets(own []net.IP) []string {
	mine, seen := map[string]bool{}, map[string]bool{}
	for _, ip := range own {
		mine[ip.String()] = true
	}
	var out []string
	for _, ip := range own {
		v4 := ip.To4()
		if v4 == nil || !v4.IsPrivate() {
			continue
		}
		for i := 1; i < 255; i++ {
			s := net.IPv4(v4[0], v4[1], v4[2], byte(i)).String()
			if !mine[s] && !seen[s] {
				seen[s] = true
				out = append(out, s)
			}
		}
	}
	return out
}

// validHost: IP hoặc tên máy — chặn ký tự lạ lọt vào đường dẫn.
func validHost(s string) bool {
	if s == "" || len(s) > 63 {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '-' || r == '_') {
			return false
		}
	}
	return true
}

func unc(host, share string) string { return `\\` + host + `\` + share }

// psQuote: chuỗi PowerShell trong nháy đơn; PowerShell coi cả nháy cong là nháy đơn nên phải nhân đôi hết.
func psQuote(s string) string {
	var b strings.Builder
	b.WriteByte('\'')
	for _, r := range s {
		switch r {
		case '\'', '‘', '’', '‚', '‛':
			b.WriteRune(r)
		case '\r', '\n', 0:
			continue
		}
		b.WriteRune(r)
	}
	b.WriteByte('\'')
	return b.String()
}

// psEncode: mã hoá cho powershell -EncodedCommand (UTF-16LE + base64).
func psEncode(script string) string {
	u := utf16.Encode([]rune(script))
	buf := make([]byte, len(u)*2)
	for i, c := range u {
		binary.LittleEndian.PutUint16(buf[i*2:], c)
	}
	return base64.StdEncoding.EncodeToString(buf)
}

// Mã lỗi Windows hay gặp khi cài máy in qua mạng.
const (
	errAccess      = 5
	errBadPath     = 53
	errBadNetName  = 67
	errRPCPrivacy  = 0x11b
	errGuest       = 1272
	errTwoLogins   = 1219
	errLogon       = 1326
	errBlankPass   = 1327
	errRPCDown     = 1722
	errNoDriver    = 1797
	errPrinterName = 1801 // 0x709
	errLocked      = 1909
	errDriverNeed  = 3019 // 0xbcb
)

func needLogin(code uint32) bool {
	return code == errAccess || code == errLogon || code == errGuest
}

// needLocalPort: lỗi mà cách «cổng nội bộ + driver có sẵn» thường qua được.
func needLocalPort(code uint32) bool {
	return code == errRPCPrivacy || code == errPrinterName || code == errNoDriver || code == errDriverNeed
}

func explain(code uint32) string {
	msg := map[uint32]string{
		errAccess:      "Máy kia từ chối. Cần đăng nhập bằng tài khoản Windows của máy có máy in.",
		errBadPath:     "Không tới được máy kia. Kiểm tra máy đang bật, cùng Wi-Fi, đã chạy mục 1 trên máy đó.",
		errBadNetName:  "Sai tên chia sẻ, hoặc máy in chưa được chia sẻ.",
		errRPCPrivacy:  "Hai máy khác mức cập nhật Windows. Dùng cách «cổng nội bộ», hoặc cập nhật Windows cả hai máy.",
		errGuest:       "Windows chặn vào không tài khoản. Cần đăng nhập bằng tài khoản của máy có máy in.",
		errTwoLogins:   "Đang nối tới máy kia bằng tài khoản khác. Khởi động lại máy này rồi thử lại.",
		errLogon:       "Sai tài khoản hoặc mật khẩu (mã PIN mở máy không dùng được).",
		errBlankPass:   "Tài khoản máy kia không có mật khẩu nên Windows không cho vào qua mạng. Đặt mật khẩu cho tài khoản đó.",
		errRPCDown:     "Dịch vụ in trên máy kia không trả lời. Khởi động lại máy đó rồi thử lại.",
		errNoDriver:    "Máy này chưa có driver của máy in. Cài driver của hãng trước.",
		errPrinterName: "Windows không nhận tên máy in này. Kiểm tra tên chia sẻ, hoặc dùng cách «cổng nội bộ».",
		errLocked:      "Tài khoản bị khoá tạm vì nhập sai nhiều lần. Đợi khoảng 15 phút.",
		errDriverNeed:  "Windows không cho tự tải driver từ máy kia. Cài driver của hãng lên máy này trước.",
	}[code]
	if msg == "" {
		msg = "Lỗi chưa rõ, chụp màn hình này gửi em."
	}
	return fmt.Sprintf("%s (mã 0x%08x)", msg, code)
}

// pick: đọc lựa chọn «1»…«n» → chỉ số 0…n-1.
func pick(s string, n int) (int, bool) {
	var i int
	if _, err := fmt.Sscanf(strings.TrimSpace(s), "%d", &i); err != nil || i < 1 || i > n {
		return 0, false
	}
	return i - 1, true
}
