package main

// 🩹 Bot biết mình dở chỗ nào (2.128.0): ghi lại câu bị chê, câu trả lời «không biết», câu phải hỏi lại (vap.json, giữ 30 ngày).
// Cuối ngày hocdem.go đọc để soạn bài học. Không ghi số điện thoại, mã đơn.
// Lõi thuần: scrubPII, dunno, complains, askedBefore, vapWeek.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

const (
	vapKeepDays  = 30
	vapPerDay    = 40
	vapTextMax   = 220
	vapGripeMax  = 14 // câu chê dài hơn mức này (chữ) thường là chuyện khác
	vapRepeat    = 2 * time.Minute
	vapAskedMax  = 200 // nhớ câu gần nhất của tối đa bấy nhiêu người
	vapGripe     = "che"
	vapDunno     = "khongbiet"
	vapAskAgain  = "hoilai"
	vapFindLines = 60 // tìm câu hỏi gốc trong bấy nhiêu dòng chat gần nhất
)

type vapItem struct {
	Kind string `json:"kind"`
	Q    string `json:"q"`             // anh em hỏi gì
	A    string `json:"a,omitempty"`   // bot đã trả lời gì
	Say  string `json:"say,omitempty"` // lời chê
	Done bool   `json:"done,omitempty"`
}

type vapDay struct {
	Asked int       `json:"asked"`
	Items []vapItem `json:"items,omitempty"`
	Learn int       `json:"learn,omitempty"` // số bài được duyệt trong ngày
}

var (
	vapMu   sync.Mutex
	vapLast = map[string]vapAsked{}
)

type vapAsked struct {
	Key string
	At  time.Time
}

func vapPath() string { return filepath.Join(exeDir, "vap.json") }

func vapLoadLocked() map[string]*vapDay {
	m := map[string]*vapDay{}
	if b, err := os.ReadFile(vapPath()); err == nil {
		_ = json.Unmarshal(b, &m)
	}
	return m
}

// vapEdit: sửa sổ của 1 ngày.
func vapEdit(now time.Time, fn func(*vapDay)) {
	vapMu.Lock()
	defer vapMu.Unlock()
	m := vapLoadLocked()
	k := dayKey(now)
	if m[k] == nil {
		m[k] = &vapDay{}
	}
	fn(m[k])
	cut := dayKey(now.AddDate(0, 0, -vapKeepDays))
	for d := range m {
		if d < cut {
			delete(m, d)
		}
	}
	if b, err := json.Marshal(m); err == nil {
		_ = writeFileAtomic(vapPath(), b)
	}
}

// scrubPII: thuần — bỏ số điện thoại, mã đơn, gộp khoảng trắng.
func scrubPII(s string, n int) string {
	s = phoneRe.ReplaceAllString(s, "…")
	return oneLine(shipRe.ReplaceAllString(s, "…"), n)
}

// dunnoRe: bot tự nhận là không biết.
var dunnoRe = regexp.MustCompile(`(?i)em (?:thật sự |cũng )?(?:chưa|không|ko) (?:có thông tin|biết|rõ|nắm|tìm thấy|hiểu|có số liệu|có dữ liệu)`)

func dunno(ans string) bool { return dunnoRe.MatchString(ans) }

// complainRe: chê bot, rộng hơn gripeRe vì chỉ để ghi lại chứ không đổi cách trả lời.
var complainRe = regexp.MustCompile(`(?i)(^|[^\p{L}])(sai|trật|nhầm|không đúng|ko đúng|vòng vo|tào lao|xàm|nhảm|không hiểu|ko hiểu|khó hiểu|ngu|dở|trả lời (?:gì|chi|kiểu))([^\p{L}]|$)`)

func complains(said string, byBot bool) bool {
	return byBot && len(strings.Fields(said)) <= vapGripeMax && complainRe.MatchString(said)
}

// askedBefore: thuần — câu của người ngay trước tin botSaid của bot. "" = không tìm thấy.
func askedBefore(lines []chatLine, botSaid string) string {
	key := clip(sayKey(botSaid), 60)
	if key == "" {
		return ""
	}
	for i := len(lines) - 1; i > 0; i-- {
		if !lines[i].Bot || !strings.HasPrefix(sayKey(lines[i].Text), strings.TrimSuffix(key, "…")) {
			continue
		}
		for j := i - 1; j >= 0; j-- {
			if !lines[j].Bot && strings.TrimSpace(lines[j].Text) != "" {
				return lines[j].Text
			}
		}
	}
	return ""
}

// noteAsk: có người vừa hỏi bot → đếm, ghi lời chê, câu hỏi lại. Gọi ở luồng nghe lệnh, việc ghi đĩa nhẹ.
func noteAsk(chatID, uid, said, replied string, byBot bool, now time.Time) {
	key := sayKey(cleanQ(said))
	if key == "" {
		return
	}
	var it *vapItem
	if complains(said, byBot) {
		it = &vapItem{Kind: vapGripe, Q: askedBefore(chatRecent(chatID, vapFindLines, aiChatContextChar, now), replied), A: replied, Say: said}
	}
	vapMu.Lock()
	last, seen := vapLast[uid]
	if len(vapLast) >= vapAskedMax {
		vapLast = map[string]vapAsked{}
	}
	vapLast[uid] = vapAsked{Key: key, At: now}
	vapMu.Unlock()
	if it == nil && seen && last.Key == key && now.Sub(last.At) < vapRepeat && len(strings.Fields(key)) > 2 {
		it = &vapItem{Kind: vapAskAgain, Q: said}
	}
	vapEdit(now, func(d *vapDay) {
		d.Asked++
		if it != nil {
			d.add(*it)
		}
	})
}

// noteDunno: bot vừa trả lời là không biết.
func noteDunno(said, ans string, now time.Time) {
	if dunno(ans) {
		vapEdit(now, func(d *vapDay) { d.add(vapItem{Kind: vapDunno, Q: said, A: ans}) })
	}
}

func (d *vapDay) add(it vapItem) {
	it.Q, it.A, it.Say = scrubPII(it.Q, vapTextMax), scrubPII(it.A, vapTextMax), scrubPII(it.Say, vapTextMax)
	if len(d.Items) >= vapPerDay || it.Q == "" && it.A == "" {
		return
	}
	for _, x := range d.Items {
		if x.Kind == it.Kind && sayKey(x.Q) == sayKey(it.Q) && x.Q != "" {
			return
		}
	}
	d.Items = append(d.Items, it)
}

// vapTake: các câu chưa xem của hôm nay, đánh dấu đã xem.
func vapTake(now time.Time, limit int) (out []vapItem) {
	vapEdit(now, func(d *vapDay) {
		for pass := 0; pass < 2; pass++ { // câu bị chê xem trước
			for i := range d.Items {
				if len(out) < limit && !d.Items[i].Done && (d.Items[i].Kind == vapGripe) == (pass == 0) {
					d.Items[i].Done = true
					out = append(out, d.Items[i])
				}
			}
		}
	})
	return out
}

// vapSum: số liệu 7 ngày kết thúc ở end.
type vapSum struct{ Asked, Gripe, Dunno, Again, Learn int }

func vapWeek(m map[string]*vapDay, end time.Time) (s vapSum) {
	for i := 0; i < 7; i++ {
		d := m[dayKey(end.AddDate(0, 0, -i))]
		if d == nil {
			continue
		}
		s.Asked += d.Asked
		s.Learn += d.Learn
		for _, it := range d.Items {
			switch it.Kind {
			case vapGripe:
				s.Gripe++
			case vapDunno:
				s.Dunno++
			case vapAskAgain:
				s.Again++
			}
		}
	}
	return s
}

// bad: số câu trả lời dở trên 100 câu hỏi.
func (s vapSum) bad() int {
	if s.Asked == 0 {
		return 0
	}
	return (s.Gripe + s.Dunno + s.Again) * 100 / s.Asked
}

// vapText: thuần — báo cáo 7 ngày, so với 7 ngày trước đó.
func vapText(cur, prev vapSum) string {
	if cur.Asked == 0 {
		return "7 ngày qua chưa có câu hỏi nào được ghi."
	}
	s := fmt.Sprintf("7 ngày qua: <b>%d</b> câu hỏi · %d câu bị chê · %d câu em không biết · %d câu phải hỏi lại\nHọc thêm <b>%d</b> bài anh duyệt",
		cur.Asked, cur.Gripe, cur.Dunno, cur.Again, cur.Learn)
	if prev.Asked == 0 {
		return s + "\nTuần sau có số để so xem em khôn lên không."
	}
	a, b := cur.bad(), prev.bad()
	switch {
	case a < b:
		return s + fmt.Sprintf("\n📉 Cứ 100 câu thì dở %d câu, tuần trước %d câu: <b>khá hơn</b>", a, b)
	case a > b:
		return s + fmt.Sprintf("\n📈 Cứ 100 câu thì dở %d câu, tuần trước %d câu: <b>dở hơn</b>", a, b)
	}
	return s + fmt.Sprintf("\nCứ 100 câu thì dở %d câu, bằng tuần trước", a)
}

func vapReport(now time.Time) string {
	vapMu.Lock()
	m := vapLoadLocked()
	vapMu.Unlock()
	return vapText(vapWeek(m, now), vapWeek(m, now.AddDate(0, 0, -7)))
}
