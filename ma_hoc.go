package main

// 🔤 Dạy bot dạng mã đơn mới, không cần bản cập nhật (2.141.0). Chủ app gõ /ma MÃ_MẪU, bot đoán luật từ mẫu rồi hỏi
// lại bằng nút; bấm ✅ mới nhớ (mahoc.json). Hai loại luật:
//   - đuôi chữ: GRLTST01_PR → «_PR». Mặc định gửi GHN nguyên cả đuôi; GHN không nhận thì /ma doi PR để bỏ đuôi khi hỏi.
//   - đầu mã: mẫu ABC123456789 → «ABC», dài 12, sau đầu mã toàn số. Gửi trơn 1 mã cũng hiện nút in, sai độ dài thì báo.
// Luật được dùng ở một chỗ (ma_don.go) nên in, tra đơn, AI đều hiểu ngay.
// Lõi thuần: maGuess, maListText, tailFind.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

const (
	maPrefix   = "ma:" // ma:t:<đuôi> · ma:h:<đầu>:<dài>:<0|1> · ma:x
	maTailMax  = 4     // đuôi dài nhất
	maHeadMin  = 2
	maHeadMax  = 6
	maLenMin   = 6
	maLenMax   = 24
	maRulesMax = 20 // mỗi loại tối đa ngần này luật
	maTextMax  = 40
)

// maTail: đuôi chữ chủ app dạy. Strip = bỏ đuôi khi hỏi GHN.
type maTail struct {
	Tail  string `json:"t"`
	Strip bool   `json:"strip,omitempty"`
}

type maRules struct {
	Tails []maTail   `json:"tails,omitempty"`
	Heads []codeForm `json:"heads,omitempty"`
}

var (
	maMu     sync.Mutex
	maLoaded string
	maNow    maRules
)

func maPath() string { return filepath.Join(exeDir, "mahoc.json") }

func maLoadLocked() {
	if maLoaded == maPath() {
		return
	}
	maLoaded, maNow = maPath(), maRules{}
	if b, err := os.ReadFile(maPath()); err == nil {
		_ = json.Unmarshal(b, &maNow)
	}
}

// maGet: các luật đang nhớ (bản chép, đọc thoải mái).
func maGet() maRules {
	maMu.Lock()
	defer maMu.Unlock()
	maLoadLocked()
	return maRules{Tails: append([]maTail(nil), maNow.Tails...), Heads: append([]codeForm(nil), maNow.Heads...)}
}

// maEdit: đổi luật rồi ghi đĩa; ghi hỏng thì giữ luật cũ.
func maEdit(f func(r *maRules) error) error {
	maMu.Lock()
	defer maMu.Unlock()
	maLoadLocked()
	next := maRules{Tails: append([]maTail(nil), maNow.Tails...), Heads: append([]codeForm(nil), maNow.Heads...)}
	if err := f(&next); err != nil {
		return err
	}
	b, err := json.Marshal(next)
	if err != nil {
		return err
	}
	if err := writeFileAtomic(maPath(), b); err != nil {
		return err
	}
	maNow = next
	return nil
}

// tailFind: thuần — đuôi này đã dạy chưa.
func tailFind(tails []maTail, tail string) int {
	for i, t := range tails {
		if t.Tail == tail {
			return i
		}
	}
	return -1
}

// tailCut: mã có đuôi chữ đã dạy → lõi và luật của đuôi.
func tailCut(code string) (core string, t *maTail) {
	i := strings.LastIndexByte(code, '_')
	if i <= 0 || i == len(code)-1 {
		return code, nil
	}
	tails := maGet().Tails
	if k := tailFind(tails, code[i+1:]); k >= 0 {
		return code[:i], &tails[k]
	}
	return code, nil
}

// maIdea: bot đoán được gì từ 1 mã mẫu.
type maIdea struct {
	Tail string   // khác rỗng: dạy đuôi
	Head codeForm // Head.Head khác rỗng: dạy đầu mã
	Note string   // không dạy được / không cần dạy: vì sao
}

// maGuess: thuần với luật hiện có — đọc 1 mã mẫu.
func maGuess(sample string) maIdea {
	c := strings.ToUpper(strings.Trim(strings.TrimSpace(sample), ".,;"))
	switch {
	case c == "" || len(c) > maTextMax || strings.Trim(c, letters+digits+"_") != "":
		return maIdea{Note: "Mã mẫu chỉ gồm chữ, số và dấu gạch dưới, ví dụ <code>/ma GRLTST01_PR</code>."}
	case orderCode(c, false) != "" && codeSure(c):
		return maIdea{Note: "Mã <code>" + c + "</code> em hiểu sẵn rồi, không cần dạy."}
	}
	if i := strings.LastIndexByte(c, '_'); i >= 0 {
		core, tail := c[:i], c[i+1:]
		switch {
		case tail == "" || len(tail) > maTailMax || !strings.ContainsAny(tail, letters):
			return maIdea{Note: fmt.Sprintf("Đuôi phải có chữ và dài tối đa %d ký tự (đuôi toàn số như _1, _2 là số kiện, em hiểu sẵn).", maTailMax)}
		case strings.Contains(core, "_") || orderCode(core, false) == "":
			return maIdea{Note: "Phần trước đuôi, <code>" + core + "</code>, em chưa coi là mã đơn. Anh dạy phần đó trước: <code>/ma " + core + "</code>"}
		}
		return maIdea{Tail: tail}
	}
	n := 0
	for n < len(c) && strings.IndexByte(letters, c[n]) >= 0 {
		n++
	}
	switch f := formOf(c); {
	case len(c) < maLenMin || len(c) > maLenMax:
		return maIdea{Note: fmt.Sprintf("Mã dài %d ký tự, em chỉ học mã dài %d–%d.", len(c), maLenMin, maLenMax)}
	case f != nil:
		return maIdea{Note: fmt.Sprintf("Em đang biết mã bắt đầu bằng <b>%s</b> dài %d ký tự, mã mẫu dài %d. Nếu đúng là GHN có thêm độ dài này, anh báo người làm bot.", f.Head, f.Len, len(c))}
	case n < maHeadMin:
		return maIdea{Note: fmt.Sprintf("Em nhận dạng mã theo mấy chữ cái đầu (ít nhất %d chữ). Mã mẫu này không có nên em chưa học được.", maHeadMin)}
	case n == len(c) && len(c) != codeLen:
		return maIdea{Note: fmt.Sprintf("Mã toàn chữ em chỉ nhận khi dài đúng %d ký tự.", codeLen)}
	}
	n = min(n, maHeadMax, len(c)-1)
	return maIdea{Head: codeForm{Head: c[:n], Len: len(c), Numbers: strings.Trim(c[n:], digits) == ""}}
}

func formText(f codeForm) string {
	s := fmt.Sprintf("<b>%s</b> + %d ký tự (dài %d)", f.Head, f.Len-len(f.Head), f.Len)
	if f.Numbers {
		s = fmt.Sprintf("<b>%s</b> + %d số (dài %d)", f.Head, f.Len-len(f.Head), f.Len)
	}
	return s
}

func tailText(t maTail) string {
	if t.Strip {
		return "đuôi <b>_" + t.Tail + "</b> (bỏ đuôi khi hỏi GHN)"
	}
	return "đuôi <b>_" + t.Tail + "</b> (gửi GHN nguyên cả đuôi)"
}

// maListText: thuần — các dạng mã bot hiểu.
func maListText(r maRules) string {
	var known []string
	for _, f := range codeForms {
		known = append(known, formText(f))
	}
	l := []string{"🔤 <b>DẠNG MÃ ĐƠN BOT HIỂU</b>", "Có sẵn: " + strings.Join(known, " · ") + " · đuôi _1, _2… là số kiện", ""}
	if len(r.Tails)+len(r.Heads) == 0 {
		l = append(l, "Anh chưa dạy thêm dạng nào.")
	} else {
		l = append(l, "Anh đã dạy thêm:")
		for _, t := range r.Tails {
			l = append(l, "• "+tailText(t))
		}
		for _, f := range r.Heads {
			l = append(l, "• "+formText(f))
		}
	}
	return strings.Join(append(l, "", "Dạy dạng mới: <code>/ma MÃ_MẪU</code> (ví dụ <code>/ma GRLTST01_PR</code>)",
		"Bỏ: <code>/ma bo PR</code> · Đổi cách gửi đuôi cho GHN: <code>/ma doi PR</code>"), "\n")
}

// maCommand: /ma của chủ app.
func maCommand(args []string) (string, map[string]interface{}) {
	if len(args) == 0 {
		return maListText(maGet()), nil
	}
	if k := foldVi(args[0]); (k == "bo" || k == "xoa" || k == "doi") && len(args) == 2 {
		return maChange(k == "doi", strings.ToUpper(strings.TrimPrefix(args[1], "_"))), nil
	}
	if len(args) != 1 {
		return "Mỗi lần anh gửi 1 mã mẫu: <code>/ma GRLTST01_PR</code>", nil
	}
	idea := maGuess(args[0])
	c := strings.ToUpper(strings.Trim(strings.TrimSpace(args[0]), ".,;"))
	switch {
	case idea.Tail != "":
		return "🔤 Mã mẫu <code>" + c + "</code>\nEm hiểu là: mã đơn có thêm đuôi <b>_" + idea.Tail + "</b>. Nhớ rồi thì mã nào kèm đuôi này em cũng coi là mã đơn, và gửi GHN <b>nguyên cả đuôi</b>.\n" +
				"<i>Nếu sau đó GHN báo không có tem, gõ /ma doi " + idea.Tail + " để em bỏ đuôi khi hỏi GHN.</i>",
			kb([]btn{{"✅ Nhớ đuôi _" + idea.Tail, maPrefix + "t:" + idea.Tail}, {"❌ Thôi", maPrefix + "x"}})
	case idea.Head.Head != "":
		f := idea.Head
		return "🔤 Mã mẫu <code>" + c + "</code>\nEm hiểu là dạng: " + formText(f) + ".\nNhớ rồi thì gửi trơn 1 mã dạng này cũng hiện nút in, và mã sai độ dài em báo ngay.\n" +
				"<i>Nếu phần đầu mã em đoán chưa đúng, anh bấm Thôi rồi báo người làm bot.</i>",
			kb([]btn{{"✅ Nhớ dạng này", fmt.Sprintf("%sh:%s:%d:%d", maPrefix, f.Head, f.Len, map[bool]int{true: 1}[f.Numbers])}, {"❌ Thôi", maPrefix + "x"}})
	}
	return "🔤 " + idea.Note, nil
}

// maChange: bỏ 1 luật đã dạy, hoặc đổi cách gửi đuôi.
func maChange(flip bool, name string) string {
	out := ""
	err := maEdit(func(r *maRules) error {
		if i := tailFind(r.Tails, name); i >= 0 {
			if flip {
				r.Tails[i].Strip = !r.Tails[i].Strip
				out = "🔤 Đã đổi: " + tailText(r.Tails[i]) + "."
				return nil
			}
			r.Tails = append(r.Tails[:i], r.Tails[i+1:]...)
			out = "🔤 Đã bỏ đuôi <b>_" + esc(name) + "</b>."
			return nil
		}
		for i, f := range r.Heads {
			if f.Head == name && !flip {
				r.Heads = append(r.Heads[:i], r.Heads[i+1:]...)
				out = "🔤 Đã bỏ dạng mã <b>" + esc(name) + "</b>."
				return nil
			}
		}
		return fmt.Errorf("em chưa được dạy «%s»", clip(name, maTextMax))
	})
	if err != nil {
		return "⚠️ " + esc(upFirst(err.Error())) + ". Xem các dạng đã dạy: /ma"
	}
	return out
}

// maLearn: thuần trên r — thêm 1 luật từ nút ✅. data = phần sau maPrefix.
func maLearn(r *maRules, data string) (string, error) {
	p := strings.Split(data, ":")
	switch {
	case len(p) == 2 && p[0] == "t":
		tail := p[1]
		if tail == "" || len(tail) > maTailMax || strings.Trim(tail, letters+digits) != "" || !strings.ContainsAny(tail, letters) {
			break
		}
		if tailFind(r.Tails, tail) >= 0 {
			return "Đuôi _" + tail + " em nhớ rồi.", nil
		}
		if len(r.Tails) >= maRulesMax {
			return "", fmt.Errorf("đã dạy đủ %d đuôi, anh bỏ bớt bằng /ma bo", maRulesMax)
		}
		r.Tails = append(r.Tails, maTail{Tail: tail})
		return "✅ Đã nhớ đuôi _" + tail + ". Anh em gửi lại mã là in được.", nil
	case len(p) == 4 && p[0] == "h":
		n, _ := strconv.Atoi(p[2])
		f := codeForm{Head: p[1], Len: n, Numbers: p[3] == "1"}
		if len(f.Head) < maHeadMin || len(f.Head) > maHeadMax || strings.Trim(f.Head, letters) != "" || n < maLenMin || n > maLenMax || n <= len(f.Head) {
			break
		}
		for _, old := range append(append([]codeForm(nil), codeForms...), r.Heads...) {
			if strings.HasPrefix(f.Head, old.Head) || strings.HasPrefix(old.Head, f.Head) {
				return "", fmt.Errorf("đầu mã %s đụng với dạng %s em đang biết", f.Head, old.Head)
			}
		}
		if len(r.Heads) >= maRulesMax {
			return "", fmt.Errorf("đã dạy đủ %d dạng, anh bỏ bớt bằng /ma bo", maRulesMax)
		}
		r.Heads = append(r.Heads, f)
		return "✅ Đã nhớ dạng mã " + f.Head + "…", nil
	}
	return "", fmt.Errorf("nút này em không đọc được")
}

// maCallback: ✅ / ❌ dưới lời đề nghị. Chỉ chủ app bấm được.
func maCallback(cfg Config, cb *tgCallback, answer func(string)) {
	to := chatTarget{chat: rawIDString(cb.Message.Chat.ID), thread: cb.Message.MessageThreadID}
	if cb.From == nil || cfg.TelegramPersonal == "" || rawIDString(cb.From.ID) != cfg.TelegramPersonal {
		answer("🔒 Chỉ chủ app dạy bot dạng mã mới.")
		return
	}
	data := strings.TrimPrefix(cb.Data, maPrefix)
	if data == "x" {
		answer("Em không nhớ gì thêm.")
		listEdit(cfg, to, int64(cb.Message.MessageID), "🔤 Đã thôi, em không nhớ gì thêm.", nil)
		return
	}
	said := ""
	err := maEdit(func(r *maRules) (err error) {
		said, err = maLearn(r, data)
		return err
	})
	if err != nil {
		answer("⚠️ " + upFirst(err.Error()))
		return
	}
	logf("[mã] Chủ app dạy dạng mã: %s", data)
	answer(said)
	listEdit(cfg, to, int64(cb.Message.MessageID), "🔤 "+esc(said)+"\nXem các dạng đã dạy: /ma", nil)
}
