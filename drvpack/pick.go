// Package drvpack: chọn, tìm, đóng gói driver máy in. Dùng chung cho trạm in (gói gửi đi) và tiện ích cài máy in
// (nhận về rồi cài). Chỉ đụng tới tệp driver; chữ ký driver do Windows kiểm lúc cài.
package drvpack

import "strings"

const DefModel = "LPQ80"

// Esc: driver «(ESC)» nói ngôn ngữ khác với driver tem thường → không lẫn hai loại.
func Esc(d string) bool { return strings.Contains(strings.ToUpper(d), "(ESC)") }

// Model: mã máy trong tên driver, vd «HPRT LPQ80» → «LPQ80».
func Model(driver string) string {
	d := strings.ToUpper(driver)
	if i := strings.IndexByte(d, '('); i > 0 {
		d = d[:i]
	}
	best := ""
	for _, w := range strings.Fields(d) {
		if strings.ContainsAny(w, "0123456789") {
			best = w
		}
	}
	return best
}

// Pick: driver trong danh sách dùng được cho máy in đó. want = driver bên máy có máy in.
func Pick(have []string, want string) string {
	for _, d := range have {
		if strings.EqualFold(d, want) && want != "" {
			return d
		}
	}
	m := Model(want)
	if m == "" {
		m = DefModel
	}
	for _, d := range have {
		if Model(d) == m && Esc(d) == Esc(want) {
			return d
		}
	}
	return ""
}
