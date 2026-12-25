package main

// Lõi thuần: không gọi mạng, không gọi Windows — test được trên mọi máy.

import (
	"fmt"
	"strings"
)

const shareNameMax = 12 // tên chia sẻ ngắn để gõ tay được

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
