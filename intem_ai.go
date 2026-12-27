package main

// 👤 /in ai (2.110.0): ai đã in mã nào, mã nào in nhiều lần. Đọc từ sổ in, chỉ chủ app xem, trong chat riêng.
// Bot không tự gửi tin này. Lõi thuần: printTimes, whoText, whoCode.

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

const (
	whoPeople  = 10
	whoCodes   = 12 // số mã kể tên mỗi người
	whoRepeats = 8
	whoTimes   = 6          // số lần in kể giờ
	whoUnknown = "không rõ" // in trước bản 2.110.0
	whoUsage   = "Cách dùng: /in ai · /in ai hom qua · /in ai 24/12 · <code>/in ai MÃ</code>"
)

// printTime: 1 lần in 1 mã. Sổ ghi mỗi tờ 1 dòng, các tờ của cùng 1 lần có cùng giờ.
type printTime struct {
	Code, Who string
	At        time.Time
	Sheets    int
}

func printTimes(l []soInLine) (out []printTime) {
	for _, x := range l {
		if x.Fail {
			continue
		}
		who := x.Who
		if who == "" {
			who = whoUnknown
		}
		if n := len(out); n > 0 && out[n-1].Code == x.Code && out[n-1].Who == who && out[n-1].At.Equal(x.At) {
			out[n-1].Sheets++
			continue
		}
		out = append(out, printTime{x.Code, who, x.At, 1})
	}
	return out
}

func whoText(l []soInLine, day time.Time, today bool) string {
	label := "hôm nay"
	if !today {
		label = "ngày " + day.Format("02/01")
	}
	times := printTimes(soInDay(l, day))
	if len(times) == 0 {
		return "👤 Ai đã in " + label + ": chưa ai in tem nào qua em."
	}
	type person struct {
		name        string
		tem, sheets int
		codes       []string
	}
	by, people := map[string]*person{}, []*person(nil)
	code, order := map[string][]printTime{}, []string(nil)
	for _, t := range times {
		p := by[t.Who]
		if p == nil {
			p = &person{name: t.Who}
			by[t.Who], people = p, append(people, p)
		}
		p.tem, p.sheets = p.tem+1, p.sheets+t.Sheets
		p.codes = append(p.codes, t.Code)
		if code[t.Code] == nil {
			order = append(order, t.Code)
		}
		code[t.Code] = append(code[t.Code], t)
	}
	sort.SliceStable(people, func(i, k int) bool { return people[i].tem > people[k].tem })
	out := []string{"👤 <b>Ai đã in " + label + "</b>"}
	for i, p := range people {
		if i == whoPeople {
			out = append(out, fmt.Sprintf("… và %d người nữa", len(people)-i))
			break
		}
		s := fmt.Sprintf("\n<b>%s</b>: %d lần in", esc(p.name), p.tem)
		if p.sheets > p.tem {
			s += fmt.Sprintf(", %d tờ", p.sheets)
		}
		codes, more := p.codes, ""
		if k := len(codes) - whoCodes; k > 0 { // giữ các mã mới nhất
			codes, more = codes[k:], fmt.Sprintf("%d mã trước đó, ", k)
		}
		out = append(out, s, more+"<code>"+esc(strings.Join(codes, " "))+"</code>")
	}
	var again []string
	for _, c := range order {
		if t := code[c]; len(t) > 1 {
			again = append(again, "• <code>"+esc(c)+"</code> "+fmt.Sprintf("%d lần: ", len(t))+whoWhen(t, "15:04"))
		}
	}
	if len(again) > 0 {
		out = append(out, "\n♻️ <b>In nhiều lần</b>")
		if k := len(again) - whoRepeats; k > 0 {
			again = append(again[:whoRepeats], fmt.Sprintf("… và %d mã nữa", k))
		}
		out = append(out, again...)
	}
	return strings.Join(out, "\n")
}

func whoWhen(l []printTime, layout string) string {
	var s []string
	if k := len(l) - whoTimes; k > 0 {
		s, l = append(s, "…"), l[k:]
	}
	for _, t := range l {
		s = append(s, esc(t.Who)+" "+t.At.In(time.Local).Format(layout))
	}
	return strings.Join(s, ", ")
}

// whoCode: 1 mã đã được ai in, trong soInDays ngày.
func whoCode(l []soInLine, code string) string {
	var hit []printTime
	for _, t := range printTimes(l) {
		if t.Code == code {
			hit = append(hit, t)
		}
	}
	if len(hit) == 0 {
		return fmt.Sprintf("👤 <b>%s</b>: %d ngày qua chưa in qua em lần nào.", esc(code), soInDays)
	}
	return fmt.Sprintf("👤 <b>%s</b> đã in %d lần: %s", esc(code), len(hit), whoWhen(hit, "15:04 02/01"))
}

func whoCommand(args []string, private bool, now time.Time) string {
	if !private {
		return "👤 Mục này anh xem trong chat riêng với em nha."
	}
	if len(args) == 1 {
		if c := orderCode(args[0], true); c != "" {
			return whoCode(loadSoIn(), c)
		}
	}
	d, ok := soInDate(strings.Join(args, " "), now)
	if !ok {
		return whoUsage
	}
	return whoText(loadSoIn(), d, dayKey(d) == dayKey(now))
}
