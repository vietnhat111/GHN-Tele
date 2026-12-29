package main

// 📋 Thẻ in kể rõ mã nào hôm nay đã in, ai in, lúc mấy giờ; nút Xem mã mở đủ danh sách ngay trên thẻ (2.113.0).
// Lõi thuần: printedOf, justPrinted, printedLines, codePage.

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

const (
	listView = "xem" // xem0, xem1…: mở trang thứ mấy
	listFold = "thu"

	justPrintedFor = 10 * time.Minute // in xong chưa quá chừng này thì nhắc đậm

	printedShow = 10 // số mã đã in kể tên
	pageCodes   = 50
	pageNarrow  = 14 // nhiều mã hơn thế thì xếp 2 mã 1 hàng
)

// printedCode: 1 mã hôm nay đã ra giấy.
type printedCode struct {
	Code, Who string // Who rỗng = sổ cũ không ghi ai in
	At        time.Time
	Times     int
}

// printedOf: thuần — các mã trong danh sách mà hôm nay đã in, đúng thứ tự danh sách, kèm lần in gần nhất.
func printedOf(codes []string, log []soInLine, now time.Time) (out []printedCode) {
	last := map[string]*printedCode{}
	for _, t := range printTimes(soInDay(log, now)) {
		p := last[t.Code]
		if p == nil {
			p = &printedCode{Code: t.Code}
			last[t.Code] = p
		}
		if p.Times++; !t.At.Before(p.At) {
			p.At, p.Who = t.At, t.Who
		}
		if p.Who == whoUnknown {
			p.Who = ""
		}
	}
	for _, c := range codes {
		if p := last[c]; p != nil {
			out = append(out, *p)
		}
	}
	return out
}

// setPrinted: ghi vào thẻ mã nào còn, mã nào đã in (thẻ đang hiện thì giữ listMu).
func (j *printJob) setPrinted(log []soInLine, now time.Time) {
	j.Rest, j.Printed = listLeft(j.L.Codes, log, now), printedOf(j.L.Codes, log, now)
}

func (p printedCode) when() string { return p.At.In(time.Local).Format("15:04") }

// justPrinted: thuần — cả danh sách vừa ra giấy xong ít phút trước: nhắc rõ để khỏi bấm in lại theo quán tính. "" = không phải.
func justPrinted(l []printedCode, total int, now time.Time) string {
	if total == 0 || len(l) != total {
		return ""
	}
	last := l[0]
	for _, p := range l[1:] {
		if p.At.After(last.At) {
			last.At = p.At
		}
		if p.Who != last.Who {
			last.Who = ""
		}
	}
	if now.Sub(last.At) > justPrintedFor {
		return ""
	}
	what := "Mã này"
	if total > 1 {
		what = "Cả danh sách này"
	}
	who := ""
	if last.Who != "" {
		who = " <b>" + esc(last.Who) + "</b>"
	}
	return "⚠️ " + what + who + " vừa in xong lúc <b>" + last.when() + "</b>. Tem mờ hoặc kẹt giấy mới cần in lại."
}

// printedLines: thuần — dòng ♻️ của thẻ. one = thẻ chỉ có 1 mã.
func printedLines(l []printedCode, one bool) []string {
	if len(l) == 0 {
		return nil
	}
	if one {
		p := l[0]
		if p.Times > 1 {
			return []string{fmt.Sprintf("♻️ Hôm nay in %d lần, gần nhất %s.", p.Times, strings.TrimSpace(esc(p.Who)+" lúc "+p.when()))}
		}
		if p.Who == "" {
			return []string{"♻️ Hôm nay đã in rồi, lúc " + p.when() + "."}
		}
		return []string{"♻️ Hôm nay " + esc(p.Who) + " đã in lúc " + p.when() + "."}
	}
	out := []string{fmt.Sprintf("♻️ %d mã hôm nay đã in rồi:", len(l))}
	for i, p := range l {
		if i == printedShow {
			out = append(out, fmt.Sprintf("… và %d mã nữa", len(l)-i))
			break
		}
		s := "<code>" + esc(p.Code) + "</code> · " + strings.TrimSpace(esc(p.Who)+" "+p.when())
		if p.Times > 1 {
			s += fmt.Sprintf(", in %d lần", p.Times)
		}
		out = append(out, s)
	}
	return out
}

func pagesOf(n int) int { return (n + pageCodes - 1) / pageCodes }

// codePage: thuần — trang thứ page của danh sách, đánh số từ đầu, mã in rồi có dấu ♻️.
func codePage(codes []string, printed []printedCode, page int) string {
	done := map[string]bool{}
	for _, p := range printed {
		done[p.Code] = true
	}
	from := page * pageCodes
	part := codes[from:min(from+pageCodes, len(codes))]
	var rows []string
	for i, c := range part {
		s := fmt.Sprintf("%d. <code>%s</code>", from+i+1, esc(c))
		if done[c] {
			s += " ♻️"
		}
		if i%2 == 1 && len(part) > pageNarrow {
			rows[len(rows)-1] += "   " + s
		} else {
			rows = append(rows, s)
		}
	}
	return strings.Join(rows, "\n")
}

// viewRow: nút lật trang, chỉ có khi danh sách dài hơn 1 trang.
func (j *printJob) viewRow() []btn {
	n := pagesOf(len(j.L.Codes))
	if !j.open || n < 2 {
		return nil
	}
	return pageRow(j.page, n, func(p int) string { return listPrefix + j.ID + ":" + listView + strconv.Itoa(p) })
}

// pageRow: ◀️ Trang x/n ▶️, hết thì quay vòng.
func pageRow(page, n int, data func(p int) string) []btn {
	return []btn{{"◀️", data((page - 1 + n) % n)}, {fmt.Sprintf("Trang %d/%d", page+1, n), data(page)}, {"▶️", data((page + 1) % n)}}
}

// viewCard: bấm Xem mã, lật trang, Thu gọn: sửa ngay trên thẻ, không gửi thêm tin. Trả câu nhắc nếu không làm được.
func viewCard(cfg Config, j *printJob, act string, msgID int64, now time.Time) string {
	if j == nil {
		return listOld
	}
	log := loadSoIn()
	j.msg.Lock()
	defer j.msg.Unlock()
	listMu.Lock()
	if j.state != jobCard || j.taken {
		listMu.Unlock()
		return "Lượt này đã đưa đi in rồi."
	}
	page, err := strconv.Atoi(strings.TrimPrefix(act, listView))
	j.open = act != listFold && err == nil && page >= 0
	j.page = 0
	if j.open {
		j.page = min(page, pagesOf(len(j.L.Codes))-1)
	}
	j.setPrinted(log, now) // trong lúc chờ có thể người khác vừa in
	text, keys := listCardText(j), listCardKeys(j)
	listMu.Unlock()
	if j.msgID == 0 {
		j.msgID = msgID
	}
	j.sayLocked(cfg, text, keys)
	return ""
}
