package main

// Nhận mã đơn GHN trong tin nhắn: một chỗ duy nhất cho danh sách in, câu nói thường, tra đơn và AI.

import "strings"

const (
	codeLen    = 8    // mã toàn chữ thì phải đúng ngần này ký tự
	codePrefix = "GR" // đầu mã hay gặp; chữ tiếng Việt không bắt đầu như vậy
	letters    = "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	digits     = "0123456789"
)

// orderCode: thuần — chuỗi này là mã đơn thì trả về mã viết hoa, không thì rỗng.
// Mã có cả chữ lẫn số thì nhận ngay. Mã GHN cũng có khi toàn chữ (GRLTSTAB): nhận khi đủ 8 chữ và bắt đầu bằng GR.
// loose = người gửi đã nói rõ là danh sách mã (/in …): 8 chữ viết hoa nào cũng nhận, sai thì GHN báo không có tem.
func orderCode(raw string, loose bool) string {
	c := strings.ToUpper(raw)
	if !intemCodeRe.MatchString(c) || !strings.ContainsAny(c, letters) {
		return ""
	}
	if strings.ContainsAny(c, digits) {
		return c
	}
	if len(c) == codeLen && (strings.HasPrefix(c, codePrefix) || loose && raw == c) {
		return c
	}
	return ""
}
