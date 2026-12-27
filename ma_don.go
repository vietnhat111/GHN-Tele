package main

// Nhận mã đơn GHN trong tin nhắn: một chỗ duy nhất cho danh sách in, câu nói thường, tra đơn và AI.
// Các dạng gặp ở kho: GRLTST01, GYETST01 (GR, GY + 6) · VNGH + 11 số · ICT + 8 · NVS + 9 số · đuôi _1, _2… là số thứ tự kiện của đơn nhiều kiện.
// GHN không nhận mã có đuôi: bỏ đuôi rồi gửi thì GHN trả tem của mọi kiện, y như in trên web.

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

const (
	codeLen    = 8    // mã toàn chữ thì phải đúng ngần này ký tự
	codePrefix = "GR" // đầu mã hay gặp; chữ tiếng Việt không bắt đầu như vậy
	letters    = "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	digits     = "0123456789"
	codeRare   = "IJOSZ0125" // chưa thấy trong mã GR: có mấy ký tự này thường là gõ hay đọc nhầm
)

// codeForm: dạng mã đã biết chắc độ dài.
type codeForm struct {
	Head    string
	Len     int
	Numbers bool // sau phần đầu toàn là số
}

var (
	codeForms  = []codeForm{{codePrefix, codeLen, false}, {"GY", codeLen, false}, {"NVS", 12, true}, {"VNGH", 15, true}, {"ICT", 11, false}}
	codePartRe = regexp.MustCompile(`^(.+)_([0-9]{1,2})$`)
)

// codeSplit: thuần — tách mã đơn và số thứ tự kiện (0 = không có đuôi).
func codeSplit(code string) (base string, part int) {
	if m := codePartRe.FindStringSubmatch(code); m != nil {
		part, _ = strconv.Atoi(m[2])
		return m[1], part
	}
	return code, 0
}

func formOf(base string) *codeForm {
	for i, f := range codeForms {
		if strings.HasPrefix(base, f.Head) {
			return &codeForms[i]
		}
	}
	return nil
}

// orderCode: thuần — chuỗi này là mã đơn thì trả về mã viết hoa, đã bỏ đuôi số kiện; không thì rỗng.
// Mã có cả chữ lẫn số thì nhận ngay. Mã GHN cũng có khi toàn chữ (GRLTSTAB): nhận khi đủ 8 chữ và bắt đầu bằng GR hay GY.
// loose = người gửi đã nói rõ là danh sách mã (/in …): 8 chữ viết hoa nào cũng nhận, sai thì GHN báo không có tem.
func orderCode(raw string, loose bool) string {
	c := strings.ToUpper(raw)
	base, _ := codeSplit(c)
	if !intemCodeRe.MatchString(c) || !strings.ContainsAny(base, letters) {
		return ""
	}
	if strings.ContainsAny(base, digits) {
		return base
	}
	if len(base) == codeLen && (formOf(base) != nil && codeFault(base) == "" || loose && raw == c) {
		return base
	}
	return ""
}

// codeFault: thuần — nhìn là biết mã sai ở đâu. Rỗng = đúng dạng, hoặc dạng lạ thì để GHN trả lời.
func codeFault(raw string) string {
	base, _ := codeSplit(strings.ToUpper(raw))
	if len(base) > 0 && strings.Trim(base, letters+digits) != "" {
		return "có ký tự lạ"
	}
	f := formOf(base)
	if f == nil {
		return ""
	}
	switch d := len(base) - f.Len; {
	case d < 0:
		return fmt.Sprintf("thiếu %d ký tự", -d)
	case d > 0:
		return fmt.Sprintf("thừa %d ký tự", d)
	case f.Numbers && strings.Trim(base[len(f.Head):], digits) != "":
		return "lẫn chữ trong dãy số"
	}
	return ""
}

// codeSure: thuần — đúng một dạng đã biết, đủ độ dài. Dùng khi tin chỉ có 1 mã trơn: biển số, mã chuyến không lọt vào.
func codeSure(code string) bool {
	base, _ := codeSplit(code)
	return formOf(base) != nil && codeFault(code) == ""
}

// codeDoubt: thuần — mã GR có ký tự ít khi gặp.
func codeDoubt(code string) bool {
	base, _ := codeSplit(code)
	return strings.HasPrefix(base, codePrefix) && strings.ContainsAny(base, codeRare)
}
