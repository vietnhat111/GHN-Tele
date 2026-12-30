package main

// 📦👥 Tra đơn trong nhóm (2.135.0): tin ngắn, chỉ ghi thứ giúp xử lý kiện hàng. Không khai giá, không có gì về khách.
// Lõi thuần: donTeam, donTeamRow, donWarn.

import (
	"regexp"
	"strconv"
	"strings"
)

const arrowFrom, arrowTo = " ← ", " → "

// donReturning: đơn đang hoàn về shop → không còn thu tiền khách.
func donReturning(status string) bool { return strings.Contains(strings.ToLower(status), "return") }

func hubKnown(id string) bool { return id != "" && id != "0" }

// hubName: tên kho, chưa biết tên thì mã.
func hubName(id string) string {
	if n := tenKhoName(id); n != "" {
		return n
	}
	return id
}

// donElsewhere: đơn giao ở kho khác mà cũng không phải hàng kho mình gửi đi hay nhận hoàn → dễ là lạc kho.
func donElsewhere(d donInfo, mine string) bool {
	return hubKnown(d.DeliverID) && d.DeliverID != mine && d.PickID != mine && d.ReturnID != mine && !donFinished(d.Status)
}

// khoTagRe: mã tỉnh đứng đầu tên kho, «(HUE) ».
var khoTagRe = regexp.MustCompile(`^\([^)]*\)\s*`)

// mineName: kho của mình gọi bằng tên, «Kho Phú Xuân». Chưa có tên thì «Kho mình».
func mineName(id string) string {
	n := khoTagRe.ReplaceAllString(tenKhoName(id), "")
	switch f := foldVi(n); {
	case n == "":
		return "Kho mình"
	case strings.HasPrefix(f, "kho ") || strings.HasPrefix(f, "buu cuc "):
		return n
	}
	return "Kho " + n
}

// hubSay: tên kho, kho mình thì gọi theo mineName.
func hubSay(id, mine string) string {
	if id == mine {
		return mineName(id)
	}
	return hubName(id)
}

// donWarn: dòng ⚠️ cần thấy trước khi in. "" = không có gì phải nhắc.
func donWarn(d donInfo, mine string) string {
	switch {
	case donFinished(d.Status):
		return "⚠️ Đơn này xong rồi, xem lại có cần in không."
	case donElsewhere(d, mine):
		return "⚠️ Đơn này giao ở kho khác: " + hubName(d.DeliverID)
	}
	return ""
}

// donWhere: hàng đang ở đâu, chỉ 1 mũi tên cho gọn: «← từ kho nào» khi đã tới nơi, «→ giao ở kho nào» khi còn đi.
// "" = không rõ hoặc đơn đã xong.
func donWhere(d donInfo, mine string) string {
	if donFinished(d.Status) {
		return ""
	}
	from := hubKnown(d.PickID) && d.PickID != d.CurrentID
	if !hubKnown(d.CurrentID) {
		if from {
			return "từ " + hubSay(d.PickID, mine)
		}
		return ""
	}
	s := hubSay(d.CurrentID, mine)
	switch {
	case hubKnown(d.DeliverID) && d.DeliverID != d.CurrentID && !donElsewhere(d, mine) && !donReturning(d.Status):
		return s + arrowTo + hubSay(d.DeliverID, mine)
	case from:
		return s + arrowFrom + hubSay(d.PickID, mine)
	}
	return s
}

// donCollect: tiền phải thu của khách, 0 = không thu hoặc không còn phải thu.
func donCollect(d donInfo) int64 {
	if donFinished(d.Status) || donReturning(d.Status) {
		return 0
	}
	if d.ReceiverPay > 0 {
		return d.ReceiverPay
	}
	return d.COD
}

func donHead(d donInfo) string {
	h := "📦 <b>" + esc(d.Code) + "</b>"
	if d.Status != "" {
		h += " · " + esc(donStatusVi(d.Status))
	}
	return h
}

// donTeam: 1 đơn, tối đa 4 dòng: trạng thái, ⚠️, đang ở đâu, tiền và cân nặng. warnDone = nhắc cả khi đơn đã xong (thẻ còn nút in).
func donTeam(d donInfo, mine string, warnDone bool) string {
	l := []string{donHead(d)}
	if w := donWarn(d, mine); w != "" && (warnDone || !donFinished(d.Status)) {
		l = append(l, esc(w))
	}
	if donFinished(d.Status) {
		return strings.Join(l, "\n")
	}
	if w := donWhere(d, mine); w != "" {
		l = append(l, "📍 "+esc(w))
	}
	var g []string
	icon := "⚖️ "
	if n := donCollect(d); n > 0 {
		icon = "💰 "
		g = append(g, "<b>"+vndVi(n)+"</b>")
	}
	var w []string
	if kg := kgVi(d.Weight); kg != "" {
		w = append(w, kg)
	}
	if t := donTags(d); t != "" {
		w = append(w, t)
	}
	if n := len(d.Items); n > 1 {
		w = append(w, strconv.Itoa(n)+" kiện")
	}
	if len(w) > 0 {
		g = append(g, esc(strings.Join(w, ", ")))
	}
	if len(g) > 0 {
		l = append(l, icon+strings.Join(g, " · "))
	}
	return strings.Join(l, "\n")
}

// donTeamRow: hỏi nhiều đơn thì mỗi đơn 1 dòng.
func donTeamRow(d donInfo, mine string) string {
	p := []string{donHead(d)}
	if donElsewhere(d, mine) {
		p = append(p, "⚠️ giao ở "+esc(hubName(d.DeliverID)))
	} else if !donFinished(d.Status) && hubKnown(d.CurrentID) {
		p = append(p, esc(hubSay(d.CurrentID, mine)))
	}
	if n := donCollect(d); n > 0 {
		p = append(p, "thu "+vndVi(n))
	}
	return strings.Join(p, " · ")
}
