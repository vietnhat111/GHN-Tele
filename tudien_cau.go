package main

// 💬 Dạy ý của cả câu (2.124.0): chủ app trả lời vào câu bot hiểu sai, gõ «/day đây là câu giỡn, không phải hỏi mã đơn».
// Bot nhớ câu đó cùng ý của nó, gặp lại thì đưa AI đọc; là câu giỡn thì không tra xe, không tra web.
// Lõi thuần: sayMatch, sayMeans, sayJoke.

import (
	"fmt"
	"regexp"
	"strings"
)

const (
	sayMaxRunes = 120 // câu và ý, mỗi bên dài tối đa
	sayPartMin  = 3   // câu mẫu từ bấy nhiêu chữ thì nằm trong câu dài hơn cũng nhận; ngắn hơn phải trùng cả câu
)

var sayPunct = regexp.MustCompile(`[^\p{L}\p{N}_]+`)

// sayKey: thuần — bỏ dấu câu, biểu tượng, dấu tiếng Việt, hoa thường để so 2 câu.
func sayKey(s string) string {
	return strings.TrimSpace(sayPunct.ReplaceAllString(foldVi(s), " "))
}

func (a alias) sayMatch(said string) bool {
	if !a.Say {
		return false
	}
	in := sayKey(cleanQ(said))
	for _, m := range a.samples() {
		key := sayKey(m)
		if key != "" && (key == in || len(strings.Fields(key)) >= sayPartMin && strings.Contains(" "+in+" ", " "+key+" ")) {
			return true
		}
	}
	return false
}

// samples: thuần — các câu mẫu của 1 bài. Quy tắc thì From là lời tả tình huống, không phải câu người ta gõ.
func (a alias) samples() []string {
	switch {
	case !a.Say:
		return nil
	case a.Rule:
		return a.Asks
	}
	return append([]string{a.From}, a.Asks...)
}

// sayMeans: thuần — ý của các câu đã dạy có trong said.
func sayMeans(said string, d []alias) (out []string) {
	for _, a := range d {
		if a.sayMatch(said) {
			out = append(out, a.To)
		}
	}
	return out
}

var (
	sayJokeRe    = regexp.MustCompile(`(?i)giỡn|đùa|chọc|ghẹo|tám|chửi|trêu|cho vui|nói chơi`)
	sayNotJokeRe = regexp.MustCompile(`(?i)(không|ko|chẳng|chứ) (phải |phải là |có )?(câu |nói |chuyện )?(giỡn|đùa|chọc|ghẹo|tám|chửi|trêu)`) // «hỏi thật, không phải giỡn»
)

func (a alias) joke() bool {
	return a.Say && !a.Rule && a.Ask == "" && sayJokeRe.MatchString(sayNotJokeRe.ReplaceAllString(a.To, " "))
}

// sayJoke: thuần — câu này chủ app đã dạy là câu giỡn.
func sayJoke(said string, d []alias) bool {
	for _, a := range d {
		if a.joke() && a.sayMatch(said) {
			return true
		}
	}
	return false
}

// sayTeach: chủ app trả lời vào câu said, dạy ý mean. byBot = câu đó là của bot.
func sayTeach(said, mean string, byBot, owner bool) string {
	said, mean = strings.Join(strings.Fields(said), " "), strings.Join(strings.Fields(mean), " ")
	switch {
	case !owner:
		return "🔒 Chỉ chủ app dạy được bot. Xem: /tudien"
	case byBot:
		return "Đây là câu của em rồi. Anh trả lời vào <b>câu của anh em</b> mà em hiểu sai, rồi gõ <code>/day</code> kèm ý đúng nha."
	case sayKey(said) == "":
		return "Câu này không có chữ nên em không nhớ được."
	case len([]rune(said)) > sayMaxRunes || len([]rune(mean)) > sayMaxRunes:
		return fmt.Sprintf("Dài quá em nhớ không nổi: câu và ý, mỗi bên tối đa %d ký tự.", sayMaxRunes)
	}
	return dictPut(loadDict(), alias{From: said, To: mean, Say: true})
}
