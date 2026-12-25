package main

// 🏷 Nhãn chữ to (2.90.0): /in chu HÀNG DỄ VỠ → nhãn 80×80 dán kiện, kệ. Lõi thuần: chữ gõ vào → nội dung nhãn.
// Vẽ: nhan_html.go. Nút bấm và in: nhan_card.go.

import (
	"regexp"
	"strconv"
	"strings"
)

const (
	nhanTextMax = 60 // ký tự
	nhanCopyMax = 20 // số tờ 1 lần in
	nhanKho     = "KHO PHÚ XUÂN"
)

// nhanLabel: nội dung 1 nhãn, chưa kể kiểu vẽ.
type nhanLabel struct {
	Big  string    // chữ to
	Cap  [2]string // dòng nhắc nhỏ
	Icon string    // khoá trong nhanIcons
	Warn bool      // cảnh báo: vạch chéo, biển tam giác
	Mood string    // mặt thùng hàng ở kiểu Vui vẻ: buon · vui · ngu
	Say  string    // câu thùng hàng nói
	Tick []int     // ô đánh dấu sẵn ở kiểu Phiếu kho (chỉ số trong nhanTicks)
}

var nhanTicks = [4]string{"Nhẹ tay", "Không chồng", "Hàng kềnh", "Chờ xử lý"}

// nhanPresets: mẫu có nút bấm sẵn.
var nhanPresets = []nhanLabel{
	{"DỄ VỠ", [2]string{"CẨN THẬN", "NHẸ TAY"}, "ly", true, "buon", "Nhẹ tay với em nha!", []int{0, 1}},
	{"KHÔNG CHỒNG", [2]string{"KHÔNG ĐẶT HÀNG", "PHÍA TRÊN"}, "chong", true, "buon", "Đừng đè lên em nha!", []int{1}},
	{"HÀNG KỀNH", [2]string{"CẦN 2 NGƯỜI", "KHIÊNG"}, "kenh", true, "vui", "Em hơi nặng, khiêng 2 người nha!", []int{2}},
	{"CHỜ XỬ LÝ", [2]string{"CHƯA ĐƯỢC", "XUẤT KHO"}, "cho", false, "ngu", "Em đang chờ, đừng chở đi nha!", []int{3}},
	{"HÀNG HOÀN", [2]string{"TRẢ LẠI", "NGƯỜI GỬI"}, "hoan", false, "vui", "Cho em về nhà với!", nil},
	{"GIAO GẤP", [2]string{"ƯU TIÊN", "ĐI TRƯỚC"}, "gap", true, "vui", "Cho em đi trước nha!", nil},
}

// nhanPlaces: «KỆ B2», «TUYẾN 03»… → phần sau là chữ to, phần đầu thành dòng nhắc.
var nhanPlaces = map[string]nhanLabel{
	"ke":    {Cap: [2]string{"VỊ TRÍ", "KỆ HÀNG"}, Icon: "ke"},
	"tuyen": {Cap: [2]string{"TUYẾN", "GIAO HÀNG"}, Icon: "xe"},
	"long":  {Cap: [2]string{"LỒNG HÀNG", "SỐ"}, Icon: "ke"},
	"khu":   {Cap: [2]string{"KHU VỰC", "TRONG KHO"}, Icon: "ke"},
	"ca":    {Cap: [2]string{"CA", "LÀM VIỆC"}, Icon: "cho"},
}

const nhanPlaceMax = 6 // phần sau ngắn cỡ này mới coi là số kệ / tuyến

// nhanWords: có cụm từ này (có dấu) thì mượn hình và lời của mẫu tương ứng.
var nhanWords = []struct {
	word   string
	preset int
}{{"VỠ", 0}, {"NHẸ TAY", 0}, {"CHỒNG", 1}, {"ĐÈ", 1}, {"KỀNH", 2}, {"NẶNG", 2}, {"CHỜ", 3}, {"HOÀN", 4}, {"TRẢ LẠI", 4}, {"GẤP", 5}, {"ƯU TIÊN", 5}, {"HỎA TỐC", 5}}

var nhanCopies = regexp.MustCompile(`^[xX×](\d{1,3})$`)

// nhanParse: các chữ sau «/in chu» → nhãn và số tờ. «x5» ở cuối = 5 tờ.
func nhanParse(args []string) (l nhanLabel, copies int, ok bool) {
	copies = 1
	if n := len(args); n > 1 {
		if m := nhanCopies.FindStringSubmatch(args[n-1]); m != nil {
			k, _ := strconv.Atoi(m[1])
			copies, args = min(max(k, 1), nhanCopyMax), args[:n-1]
		}
	}
	text := strings.ToUpper(strings.Join(args, " "))
	if text == "" || len([]rune(text)) > nhanTextMax {
		return l, copies, false
	}
	return nhanOf(text), copies, true
}

func nhanOf(text string) nhanLabel {
	plainText := foldVi(text)
	for _, p := range nhanPresets { // gõ không dấu vẫn ra mẫu có dấu
		if k := foldVi(p.Big); plainText == k || plainText == "hang "+k {
			if plainText != k {
				p.Big = "HÀNG " + p.Big
			}
			return p
		}
	}
	if f := strings.Fields(text); len(f) > 1 {
		if p, ok := nhanPlaces[foldVi(f[0])]; ok {
			if rest := strings.Join(f[1:], " "); len([]rune(rest)) <= nhanPlaceMax && strings.ContainsAny(rest, "0123456789") || len(f) == 2 && len([]rune(f[1])) <= 2 {
				p.Big, p.Mood, p.Say = rest, "vui", strings.Join(f, " ")+" ở đây nha!"
				return p
			}
		}
	}
	for _, w := range nhanWords {
		if strings.Contains(" "+text+" ", " "+w.word+" ") {
			p := nhanPresets[w.preset]
			p.Big = text
			return p
		}
	}
	if strings.HasPrefix(text, "KHÔNG ") || strings.HasPrefix(text, "CẤM ") {
		return nhanLabel{Big: text, Cap: [2]string{"LƯU Ý", ""}, Icon: "cam", Warn: true, Mood: "buon", Say: "Anh chị nhớ giúp em nha!"}
	}
	return nhanLabel{Big: text, Cap: [2]string{"GHI CHÚ", ""}, Icon: "hop", Mood: "vui", Say: "Để ý em chút nha!"}
}
