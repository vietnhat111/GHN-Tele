package main

// 🗣 Soát câu trả lời khi người hỏi nói tiếng Huế (2.76.1): AI hay nói gượng ("mi đã “hiểu tiếng Huế” rồi, rứa!").
// Lõi thuần: hueClean.

import (
	"regexp"
	"strings"
	"time"
)

var (
	// bot nói "mi / mày / tau / tao": sai xưng hô (chỉ bắt chữ thường, "chị Mi" là tên người)
	huePronoun = regexp.MustCompile(`(?:^|[\s,.!?;:(«“"])(?:[Mm]ày|[Tt]au|[Tt]ao|mi)(?:[\s,.!?;:)»”"]|$)`)
	hueTailRua = regexp.MustCompile(`(?i),\s*rứa(\s*[.!…]*\s*)$`)
	hueSegRe   = regexp.MustCompile(`[^.!?…\n\p{So}]+[.!?…\s\p{So}\x{FE0F}\x{200D}]*`)
	hueQuoteRe = regexp.MustCompile(`[“"]([^“”"\n]{1,40})[”"]`)
	// hỏi nghĩa của từ → được phép nhắc "mi", "tau", trích chữ
	hueAskMean = regexp.MustCompile(`(?i)nghĩa|dịch|là gì|là chi|nói răng|nói sao`)
)

// hueClean: thuần — bỏ câu xưng hô sai, "rứa" lạc cuối câu, ngoặc kép trích lại chữ người hỏi.
// ok = false: câu nào cũng xưng hô sai, không cắt được → cần hỏi lại AI.
func hueClean(ans, said string) (string, bool) {
	if hueAskMean.MatchString(said) {
		return ans, true
	}
	asked := foldVi(said)
	ans = hueQuoteRe.ReplaceAllStringFunc(ans, func(s string) string {
		in := hueQuoteRe.FindStringSubmatch(s)[1]
		if f := strings.TrimSpace(foldVi(in)); f != "" && strings.Contains(asked, f) {
			return in
		}
		return s
	})
	if huePronoun.MatchString(ans) {
		cut := hueSegRe.ReplaceAllStringFunc(ans, func(seg string) string {
			if huePronoun.MatchString(seg) {
				return ""
			}
			return seg
		})
		if len(strings.Fields(cut)) < 3 { // còn lại quá ngắn ("Dạ!")
			return ans, false
		}
		ans = strings.TrimSpace(cut)
	}
	return strings.TrimSpace(hueTailRua.ReplaceAllString(ans, "$1")), true
}

// hueRecheck: soát câu trả lời; không cắt được thì hỏi lại AI 1 lần, vẫn sai thì dùng câu đầu.
func hueRecheck(cfg Config, req aiRequest, q, said, force string, start time.Time, ans string) string {
	out, ok := hueClean(ans, said)
	if ok {
		return out
	}
	logf("[ai] Câu trả lời xưng hô sai tiếng Huế → hỏi lại")
	fix := "\n[SỬA LẠI] Câu trước của bạn dùng \"mi / mày / tau / tao\". Trả lời lại: xưng \"em\", gọi \"anh/chị\", không gượng ép tiếng Huế.\n"
	req.Prompt, req.Short, req.OnText = req.Prompt+fix, req.Short+fix, nil
	if again, _, err := aiAnswer(cfg, req, q, force, start); err == nil {
		if o, ok := hueClean(again, said); ok {
			return o
		}
	}
	return ans
}
