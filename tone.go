package main

// Giọng điệu bot: 3 kiểu × 3 mức, chỉnh trong /caidat → AI → 🎭 Giọng điệu.

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

type toneInfo struct {
	Key, Label string
	Lvl        [3]string // tên mức
	Desc       [3]string // dặn AI
}

var tones = []toneInfo{
	{"nghiem", "🎩 Nghiêm túc", [3]string{"Lịch sự", "Chuyên nghiệp", "Rất gọn"}, [3]string{
		"Lịch sự, thân thiện, đàng hoàng; không pha trò; tối đa 1 emoji.",
		"Chuyên nghiệp, rõ ràng, đúng trọng tâm; không đùa, không emoji.",
		"Cực kỳ ngắn gọn như báo cáo: chỉ nêu thông tin cần thiết, 1–3 dòng, không đùa, không emoji, không lời chào hỏi.",
	}},
	{"vui", "😄 Vui đùa", [3]string{"Nhẹ", "Vừa", "Lầy"}, [3]string{
		"Vui vẻ, thân thiện, thỉnh thoảng đùa nhẹ một câu; emoji vừa phải.",
		"Vui vẻ, hay đùa, dí dỏm kiểu anh em trong kho; có thể chèn emoji vừa phải.",
		"Tấu hài, lầy lội, chơi chữ, cà khịa thân thiện kiểu bạn thân (vẫn tôn trọng, không xúc phạm); emoji thoải mái.",
	}},
	{"cute", "🥰 Dễ thương", [3]string{"Nhẹ", "Vừa", "Siêu cute"}, [3]string{
		"Nhẹ nhàng, ngọt ngào, ấm áp; thêm chữ \"nha\", \"nè\" đôi chỗ; emoji dễ thương vừa phải.",
		"Dễ thương, đáng yêu, hay dùng \"nha\", \"nè\", \"hihi\"; emoji cute (🥰✨🌸💕) vừa phải.",
		"Siêu dễ thương, nũng nịu đáng yêu, kéo dài chữ (nhaaa, hihi), nhiều emoji cute (🥰🥺✨🌸💕🐣); vẫn trả lời đủ ý.",
	}},
}

func toneByKey(k string) toneInfo {
	for _, t := range tones {
		if t.Key == k {
			return t
		}
	}
	return tones[1] // mặc định: vui
}

func (c Config) tone() (toneInfo, int) {
	l := c.AIToneLvl
	if l < 1 || l > 3 {
		l = 2
	}
	return toneByKey(c.AITone), l
}

func (c Config) toneLabel() string {
	t, l := c.tone()
	return t.Label + " · " + t.Lvl[l-1]
}

// tonePrompt: phần GIỌNG ĐIỆU trong lời dặn AI.
func tonePrompt(cfg Config) string {
	t, l := cfg.tone()
	return "GIỌNG ĐIỆU (" + strings.TrimSpace(strings.TrimLeftFunc(t.Label, func(r rune) bool { return !unicode.IsLetter(r) })) +
		", mức " + t.Lvl[l-1] + "): tiếng Việt, xưng \"em\", gọi \"anh/chị\" hoặc \"các anh\". " + t.Desc[l-1] + " " +
		"Chuyện tám, chọc nhau: 1–3 dòng. Câu hỏi kiến thức, tin tức, cần giải thích: trả lời cho đủ ý, tối đa khoảng 10 dòng. Viết hoa chữ cái đầu câu. Muốn dạ thưa thì mở đầu bằng \"Dạ\" (viết hoa), " +
		"TUYỆT ĐỐI không mở đầu câu trả lời bằng \"ạ\". Không châm chọc cá nhân, không đùa về tai nạn, bệnh tật, kỷ luật, " +
		"lương thưởng, tôn giáo, chính trị. Câu hỏi nghiêm túc thì trả lời nghiêm túc trước."
}

// fixReplyStart: "ạ, em hiểu rồi" → "Dạ, em hiểu rồi"; chữ đầu viết hoa.
func fixReplyStart(s string) string {
	s = strings.TrimSpace(s)
	low := strings.ToLower(s)
	for _, p := range []string{"ạ,", "ạ ", "ạ.", "ạ!"} {
		if strings.HasPrefix(low, p) {
			s = "Dạ" + s[len("ạ"):]
			break
		}
	}
	if r, n := utf8.DecodeRuneInString(s); unicode.IsLower(r) {
		s = string(unicode.ToUpper(r)) + s[n:]
	}
	return s
}

// friendlyName: tên hiển thị Telegram kiểu "3000004 - DUY - NVPTTT-306 Lê Mẫu" → "Duy";
// "3000001_ Nhật Lê" → "Nhật Lê". Bỏ mã nhân viên, chức danh, địa chỉ bưu cục.
func friendlyName(full string) string {
	full = strings.TrimSpace(full)
	if full == "" || full == "?" || strings.HasPrefix(full, "@") {
		return full
	}
	parts := strings.FieldsFunc(full, func(r rune) bool {
		return r == '-' || r == '–' || r == '—' || r == '_' || r == '|' || r == '/' || r == '(' || r == ')'
	})
	// mảnh đầu tiên không có số và có ít nhất 1 từ đọc được: bỏ qua mã NV, chữ viết tắt («TTB», «NVPTTT»);
	// các mảnh sau tên người («306 Lê Mẫu») là tên bưu cục
	best := ""
	for _, p := range parts {
		if p = strings.TrimSpace(p); p == "" || strings.ContainsAny(p, "0123456789") || !slices.ContainsFunc(strings.Fields(p), hasVowel) {
			continue
		}
		best = p
		break
	}
	if best == "" { // không tách được → bỏ các từ có số
		var w []string
		for _, f := range strings.Fields(full) {
			if !strings.ContainsAny(f, "0123456789") {
				w = append(w, strings.Trim(f, "-_|"))
			}
		}
		best = strings.Join(w, " ")
	}
	if best == "" {
		return full
	}
	var words []string
	for _, w := range strings.Fields(best) { // bỏ chữ viết tắt không có nguyên âm: "Ggh", "GHN", "BC"
		if hasVowel(w) {
			words = append(words, w)
		}
	}
	if len(words) == 0 {
		return full
	}
	for i, w := range words { // "DUY" → "Duy"
		r := []rune(strings.ToLower(w))
		r[0] = unicode.ToUpper(r[0])
		words[i] = string(r)
	}
	return strings.Join(words, " ")
}

var familyNames = map[string]bool{"nguyễn": true, "trần": true, "lê": true, "phạm": true, "hoàng": true, "huỳnh": true, "phan": true, "vũ": true, "võ": true,
	"đặng": true, "bùi": true, "đỗ": true, "hồ": true, "ngô": true, "dương": true, "lý": true, "đinh": true, "trương": true, "lương": true, "mai": true, "tôn": true, "cao": true}

// givenName: thuần — tên gọi: từ cuối («Đỗ Tiến Thành» → Thành), trừ khi viết tên trước họ («Hiếu Nguyễn» → Hiếu).
func givenName(n string) string {
	w := strings.Fields(n)
	if len(w) < 2 {
		return n
	}
	first, last := strings.ToLower(w[0]), strings.ToLower(w[len(w)-1])
	if familyNames[last] && !familyNames[first] {
		return w[0]
	}
	return w[len(w)-1]
}

// callName: cách gọi — tên riêng (từ cuối) với tên 3 chữ trở lên: "Đỗ Tiến Thành" → "anh/chị Thành".
func callName(full string) string {
	n := friendlyName(full)
	if n == "" || n == "?" || strings.HasPrefix(n, "@") {
		return "anh/chị"
	}
	n = givenName(n)
	return "anh/chị " + n + " (viết ĐÚNG NGUYÊN chữ \"" + n + "\", không viết tắt, không đổi chữ; biết chắc là nam thì gọi anh " + n + ", nữ thì chị " + n + ")"
}

func hasVowel(w string) bool {
	return strings.ContainsAny(foldVi(w), "aeiouy")
}
