package main

// 🔎 Chọn mục sổ tay liên quan tới câu hỏi (2.128.0): sổ có thể vài trăm mục, đưa AI hết thì chậm và tốn lượt.
// Chấm điểm theo chữ trùng, chữ càng hiếm trong sổ càng nặng điểm. Toàn bộ là hàm thuần.

import (
	"math"
	"sort"
	"strings"
)

const (
	notesAll    = 40 // sổ ít hơn mức này thì đưa AI hết
	notesHit    = 20 // nhiều hơn thì đưa bấy nhiêu mục liên quan nhất…
	notesFresh  = 10 // …và bấy nhiêu mục ghi tay mới nhất
	notesHint   = 3  // số mục đưa cho AI đọc ý câu hỏi
	noteSamePct = 75 // trùng từ mức này (%) số chữ thì coi là đã có trong sổ
	srcChat     = "đoạn chat nhóm"
)

var noteStop = map[string]bool{}

func init() {
	for _, w := range strings.Fields("bot oi em anh chi cho la thi ma co khong ko k va voi cua o tai nay do kia mot cac nhung duoc dc bi " +
		"nao gi sao the vay a ha nhi nha nhe roi chua hay hoac khi neu ai minh toi ni to phai de ra vao len xuong") {
		noteStop[w] = true
	}
}

// noteWords: các chữ có nghĩa trong câu, đã bỏ dấu.
func noteWords(s string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.Fields(sayKey(s)) {
		if !noteStop[w] {
			out[w] = true
		}
	}
	return out
}

// notesRank: vị trí các mục khớp câu hỏi, điểm cao trước.
func notesRank(n []note, q string, limit int) []int {
	want := noteWords(q)
	words := make([]map[string]bool, len(n))
	df := map[string]int{}
	for i, x := range n {
		words[i] = noteWords(x.Text + " " + x.Src)
		for w := range words[i] {
			df[w]++
		}
	}
	score := make([]float64, len(n))
	var out []int
	for i := range n {
		for w := range want {
			if words[i][w] {
				score[i] += math.Log(1 + float64(len(n))/float64(df[w]))
			}
		}
		if score[i] > 0 {
			out = append(out, i)
		}
	}
	sort.SliceStable(out, func(a, b int) bool { return score[out[a]] > score[out[b]] })
	return out[:min(len(out), limit)]
}

// notesFor: các mục đưa AI cho câu hỏi này, giữ thứ tự trong sổ.
func notesFor(n []note, q string) []note {
	if len(n) <= notesAll {
		return n
	}
	keep := map[int]bool{}
	for _, i := range notesRank(n, q, notesHit) {
		keep[i] = true
	}
	for i, left := len(n)-1, notesFresh; i >= 0 && left > 0; i-- {
		if n[i].Src == "" {
			keep[i] = true
			left--
		}
	}
	var out []note
	for i := range n {
		if keep[i] {
			out = append(out, n[i])
		}
	}
	return out
}

// notesHintText: vài mục sát câu hỏi (trùng từ 2 chữ) để AI đọc ý biết là sổ đã có, khỏi tra web.
func notesHintText(n []note, q string) string {
	want, s := noteWords(q), ""
	for _, i := range notesRank(n, q, notesHint) {
		hit := 0
		for w := range noteWords(n[i].Text) {
			if want[w] {
				hit++
			}
		}
		if hit >= 2 {
			s += "- " + n[i].Text + "\n"
		}
	}
	if s == "" {
		return ""
	}
	return "[SỔ TAY KHO]\n" + s
}

// noteKnown: điều này đã có trong sổ chưa (gần như trùng chữ).
func noteKnown(n []note, text string) bool {
	w := noteWords(text)
	if len(w) == 0 {
		return true
	}
	for _, x := range n {
		have, same := noteWords(x.Text), 0
		for k := range w {
			if have[k] {
				same++
			}
		}
		if same*100 >= max(len(w), len(have))*noteSamePct {
			return true
		}
	}
	return false
}
