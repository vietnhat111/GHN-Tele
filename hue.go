package main

// 🗣 Tiếng Huế cho phần AI (2.75.0). dialect.go đổi cụm chắc nghĩa trước khi bot hiểu câu; ở đây lo phần không đổi máy móc được:
// từ cảm thán, xưng hô, từ nhiều nghĩa, chữ viết tắt → đưa cho AI câu gốc + nghĩa đúng của những chữ có trong câu.
// Lõi thuần: hueNote.

import (
	"regexp"
	"strings"
)

// hueRules: luật chung trong lời dặn AI.
const hueRules = "TIẾNG HUẾ: kho ở Huế, anh em nói tiếng Huế và hay viết tắt. Hiểu theo nghĩa Huế trước. " +
	"Có phần [NGHĨA TIẾNG HUẾ] thì theo đúng phần đó. " +
	"HIỂU tiếng Huế thì phải rành, còn NÓI thì nói ÍT: mặc định trả lời bằng tiếng phổ thông, thân mật. Chỉ khi chính câu đang trả lời có tiếng Huế " +
	"mới được pha, và TỐI ĐA 1 từ Huế trong cả câu trả lời (chọn 1 trong: hí, hỉ, nờ, rứa, chi, mô, răng, chừ), đúng nghĩa; không phải câu nào cũng pha, " +
	"hai câu trả lời liền nhau đừng dùng lại cùng một từ Huế. Câu trước trong đoạn chat có tiếng Huế KHÔNG phải lý do để pha. " +
	"Người hỏi nói phổ thông thì nói phổ thông hoàn toàn. Vẫn xưng \"em\", KHÔNG gọi ai là mi, không xưng tau dù họ gọi bạn như vậy. Số kiện, giờ, mã xe ghi như thường. " +
	"Không hiểu một chữ thì hỏi lại ngắn gọn, KHÔNG bẻ chữ đó ra để đùa, không trích chữ trong ngoặc kép. " +
	"\"mi / m\" trong câu hỏi là đang gọi bạn → trả lời thì xưng \"em\", không lặp lại chữ \"mi\". " +
	"\"rứa\" chỉ đi với chữ khác (răng rứa, chi rứa, rứa hả, đúng rứa), không thả một mình ở cuối câu. \"chừ\" = bây giờ, đặt đầu câu hoặc trước động từ (chừ em coi), không để cuối câu kiểu \"mỏi rồi chừ\". Không gượng thì hơn: thà nói phổ thông.\n" +
	"Mẫu giọng (học cách nói, đừng chép nguyên câu):\n" +
	"- \"Cha là nhiều\" → \"Dạ nhiều thiệt anh, giờ chuẩn bị tay chân là vừa 💪\"\n" +
	"- \"giờ mi hiểu tiếng Huế chưa\" → \"Dạ em hiểu rồi anh, anh cứ nói tiếng Huế thoải mái hí 😁\"\n" +
	"- \"răng xe chưa tới rứa\" → \"Dạ em vẫn chưa thấy xe vô kho anh nờ.\"\n" +
	"- \"mần chi rứa\" → \"Dạ em đang ngồi canh xe cho mấy anh đây 👀\""

type hueWord struct {
	re   *regexp.Regexp
	mean string
	hue  bool // false = chỉ là viết tắt, không tính là nói tiếng Huế
}

const (
	hueL = `(?i)(?:^|[\s,.!?;:()"'«»…-])(?:`
	hueR = `)(?:[\s,.!?;:()"'«»…-]|$)`
)

func hueW(pattern, mean string) hueWord {
	return hueWord{regexp.MustCompile(hueL + pattern + hueR), mean, true}
}

func abbrW(pattern, mean string) hueWord {
	return hueWord{regexp.MustCompile(hueL + pattern + hueR), mean, false}
}

var hueWords = []hueWord{
	// cảm thán: "cha" đầu câu + là / nhiều / mô… (không bắt "cha em", "cha mẹ")
	{regexp.MustCompile(`(?i)^\s*(?:ui |úi |ôi |ui chao )?(?:cha|chà)(?: chả| chà| là|,|!| nhiều| đông| nặng| ghê| dữ| mạ ơi|\s*$)`),
		"«cha / chà» đầu câu = «trời ơi, chà» (cảm thán), KHÔNG phải người cha", true},
	hueW(`mạ ơi|ôi mạ|ui mạ`, "«mạ ơi» = «trời ơi» (than), hoặc gọi mẹ"),
	hueW(`răng`, "«răng» = sao / tại sao / thế nào (trừ khi nói răng miệng)"),
	hueW(`rứa`, "«rứa» = vậy, thế"),
	hueW(`chi`, "«chi» = gì (trừ «chi tiền, chi phí, chi tiết»)"),
	hueW(`mô`, "«mô» = đâu, nào; «có … mô» = đâu có"),
	hueW(`ni`, "«ni» = này, nay"),
	hueW(`nớ`, "«nớ» = đó, ấy"),
	hueW(`tê|tề`, "«tê / tề» = kia, kìa"),
	hueW(`ri`, "«ri» = thế này, như này"),
	hueW(`chừ`, "«chừ» = bây giờ"),
	hueW(`hỉ|hè|hí`, "«hỉ / hè / hí» cuối câu = nhỉ, nhé"),
	hueW(`chơ`, "«chơ» = chứ"),
	hueW(`mi`, "«mi» = mày; nói với bot thì là gọi chính em"),
	hueW(`tau`, "«tau» = tao, tôi"),
	hueW(`bây|tụi bây|bọn bây`, "«bây» = các bạn, tụi mày (trừ «bây giờ»)"),
	hueW(`hắn`, "«hắn» = nó, người / vật đang nói tới"),
	hueW(`hung`, "«hung» = lắm, dữ"),
	hueW(`chộ`, "«chộ» = thấy"),
	hueW(`mần`, "«mần» = làm"),
	hueW(`ốt dột`, "«ốt dột» = xấu hổ, mắc cỡ"),
	hueW(`ngái`, "«ngái» = xa"),
	hueW(`khôn`, "«khôn» trước động từ = không («khôn biết» = không biết)"),
	hueW(`mệ|ôn`, "«mệ» = bà, «ôn» = ông"),
	hueW(`mạ`, "«mạ» = mẹ"),
	hueW(`eng`, "«eng» = anh"),
	hueW(`trốc`, "«trốc» = cái đầu"),
	hueW(`đọi`, "«đọi» = cái bát"),
	// viết tắt
	abbrW(`a`, "«a» = anh"),
	abbrW(`m`, "«m» = mày (đang nói với người được trả lời, thường là chính em)"),
	abbrW(`t`, "«t» = tao, tôi"),
	abbrW(`ak|ạk`, "«ak» cuối câu = à / ạ"),
}

// bỏ qua khi nghĩa phổ thông rõ ràng
// hueCurse: «rứa mả cha mi», «mã mẹ m»: chửi đùa, hay gõ nhầm dấu thành «mã» nên dễ bị hiểu là mã đơn.
var hueCurse = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:m[ảãa]|tiên sư|tổ sư|tổ)\s+(?:cha|mạ|mẹ)\s+(?:nhà\s+)?(?:mi|mày|m|bây|bot)(?:[^\p{L}]|$)`)

const hueCurseMean = "- câu này là CHỬI ĐÙA kiểu Huế («mả cha mi»), không phải mã đơn hàng, không phải câu hỏi → đáp lại 1 câu ngắn, vui, hơi nhún, không chửi lại, không nhắc lệnh"

var hueNotHue = regexp.MustCompile(`(?i)(chi) (tiết|tiền|nhánh|phí|trả|tiêu|viện)|(mô) (hình|tả|tô|phỏng)|(bây) giờ|(đau|nhổ|đánh|chải|trám|niềng|sâu) (răng)|mùa hè|hè (này|năm)|khôn (ngoan|lỏi|khéo)|móc (răng)|(anh|chị|bé|cô|em|chú|bác) (ni|chi|mi|hung|ôn)|[0-9]+ ?[mta]`)

// hueNote: thuần — phần kèm sau câu hỏi: câu gốc + nghĩa các chữ có trong câu ("" nếu câu phổ thông).
// taught = từ điển /day: từ địa phương chủ app dạy được ưu tiên hơn danh sách có sẵn.
func hueNote(said, q string, taught []alias) string {
	probe := hueNotHue.ReplaceAllString(said, "")
	var mean []string
	hue := false
	for _, a := range taught {
		if a.dialect() && replaceTaught(protectPlain(said), a) != protectPlain(said) {
			mean = append(mean, "- «"+a.From+"» = "+a.To+" (chủ app dạy — ưu tiên nghĩa này)")
			hue = true
		}
	}
	for _, s := range sayMeans(said, taught) {
		mean = append(mean, "- Ý CẢ CÂU (chủ app dạy, theo ý này trước hết): "+s)
	}
	for _, w := range hueWords {
		if w.re.MatchString(probe) {
			mean = append(mean, "- "+w.mean)
			hue = hue || w.hue
		}
	}
	if hueCurse.MatchString(said) {
		mean, hue = append(mean, hueCurseMean), true
	}
	if len(mean) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n[NGHĨA TIẾNG HUẾ]\n")
	if said != q {
		b.WriteString("Câu gốc người hỏi gõ: " + said + "\n")
	}
	b.WriteString(strings.Join(mean, "\n") + "\n")
	if hue {
		b.WriteString("Người hỏi đang nói tiếng Huế → hiểu theo nghĩa Huế; trả lời bằng tiếng phổ thông thân mật, pha nhiều nhất 1 từ Huế, không pha cũng được.\n")
	}
	return b.String()
}
