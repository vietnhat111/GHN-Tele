package main

// 🗣 /day cho từ địa phương (2.76.0): "/day ốt dột = xấu hổ". Dùng chung tudien.json với tên xe / tuyến,
// phân loại từ nội dung nên mục cũ cũng tự đúng loại. Lõi thuần: alias.dialect, applyTaught.

import (
	"sort"
	"strings"
	"unicode"
)

// dictKhoWords: có một trong các chữ này → mục nói về xe / tuyến / ca, không phải từ địa phương.
var dictKhoWords = map[string]bool{"xe": true, "ca": true, "tuyến": true, "chuyến": true, "kho": true}

// dialect: thuần — mục này là từ địa phương? (không có mã, số, tên riêng, chữ xe / ca / tuyến…)
func (a alias) dialect() bool {
	if a.Say {
		return false
	}
	for _, side := range []string{a.From, a.To} {
		for i, w := range strings.Fields(side) {
			if dictKhoWords[strings.ToLower(w)] {
				return false
			}
			upper := 0
			for _, r := range w {
				if unicode.IsDigit(r) || r == '_' {
					return false
				}
				if unicode.IsUpper(r) {
					upper++
				}
			}
			if upper > 1 || (upper == 1 && i > 0) { // mã "QB" hoặc tên riêng; chữ đầu câu viết hoa thì bỏ qua
				return false
			}
		}
	}
	return true
}

func taughtHint(a alias) string {
	if a.Rule {
		return "\n<i>📐 Lần sau gặp chuyện này em làm theo, kể cả khi hỏi bằng câu khác.</i>"
	}
	if a.Say {
		return "\n<i>💬 Lần sau gặp câu này em hiểu theo ý đó.</i>"
	}
	if a.dialect() {
		return "\n<i>🗣 Em hiểu đây là từ địa phương, khớp đúng dấu.</i>"
	}
	return ""
}

// protectPlain: dính tạm các từ phổ thông ("chi tiết", "đau răng", "bây giờ") để không bị đổi.
func protectPlain(q string) string {
	return hueNotHue.ReplaceAllStringFunc(q, func(s string) string { return strings.ReplaceAll(s, " ", dialectGlue) })
}

// applyTaught: đổi từ địa phương đã dạy sang phổ thông (nguyên từ, đúng dấu, không phân biệt hoa thường; cụm dài trước).
func applyTaught(q string, d []alias) string {
	var list []alias
	for _, a := range d {
		if a.dialect() {
			list = append(list, a)
		}
	}
	if len(list) == 0 || strings.TrimSpace(q) == "" {
		return q
	}
	sort.SliceStable(list, func(i, j int) bool { return len([]rune(list[i].From)) > len([]rune(list[j].From)) })
	q = protectPlain(q)
	for _, a := range list {
		q = replaceTaught(q, a)
	}
	return strings.ReplaceAll(q, dialectGlue, " ")
}

// replaceTaught: đổi 1 mục trong câu đã qua protectPlain.
func replaceTaught(q string, a alias) string {
	lower := func(s string) []rune {
		rs := []rune(s)
		for i, r := range rs {
			rs[i] = unicode.ToLower(r)
		}
		return rs
	}
	inWord := func(r rune) bool { return isWordRune(r) || string(r) == dialectGlue }
	orig, low, key := []rune(q), lower(q), lower(a.From)
	var out []rune
	for i := 0; i < len(low); {
		end := i + len(key)
		if len(key) > 0 && end <= len(low) && string(low[i:end]) == string(key) &&
			(i == 0 || !inWord(low[i-1])) && (end == len(low) || !inWord(low[end])) {
			out = append(out, []rune(a.To)...)
			i = end
			continue
		}
		out = append(out, orig[i])
		i++
	}
	return string(out)
}
