package main

// 📦👥 Tra đơn trong nhóm (2.135.0): tin ngắn, chỉ ghi thứ giúp xử lý kiện hàng. Không khai giá, không có gì về khách.
// Lõi thuần: donTeam, donTeamRow, donWarn.

import (
	"strconv"
	"strings"
)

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

// donWhere: hàng đang ở đâu, từ kho nào tới. "" = không rõ hoặc đơn đã xong.
func donWhere(d donInfo, mine string) string {
	if donFinished(d.Status) {
		return ""
	}
	var p []string
	switch {
	case !hubKnown(d.CurrentID):
	case d.CurrentID == mine && d.DeliverID == mine:
		p = append(p, "Đã về kho mình")
	case d.CurrentID == mine:
		p = append(p, "Đang ở kho mình")
	case d.CurrentID == d.PickID:
		p = append(p, "Còn ở "+hubName(d.CurrentID))
	default:
		p = append(p, "Đang ở "+hubName(d.CurrentID))
	}
	if hubKnown(d.PickID) && d.PickID != mine && d.PickID != d.CurrentID {
		p = append(p, "từ "+hubName(d.PickID))
	}
	return strings.Join(p, " · ")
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

// donTeam: 1 đơn, tối đa 5 dòng. warnDone = nhắc cả khi đơn đã xong (thẻ còn nút in).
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
	if hubKnown(d.DeliverID) && d.DeliverID != mine && !donElsewhere(d, mine) && !donReturning(d.Status) {
		l = append(l, "📥 Giao ở "+esc(hubName(d.DeliverID)))
	}
	if n := donCollect(d); n > 0 {
		l = append(l, "💰 Thu khách "+vndVi(n))
	}
	var g []string
	if kg := kgVi(d.Weight); kg != "" {
		g = append(g, kg)
	}
	if t := donTags(d); t != "" {
		g = append(g, t)
	}
	if n := len(d.Items); n > 1 {
		g = append(g, strconv.Itoa(n)+" kiện")
	}
	if len(g) > 0 {
		l = append(l, "⚖️ "+esc(strings.Join(g, " · ")))
	}
	return strings.Join(l, "\n")
}

// donTeamRow: hỏi nhiều đơn thì mỗi đơn 1 dòng.
func donTeamRow(d donInfo, mine string) string {
	p := []string{donHead(d)}
	if donElsewhere(d, mine) {
		p = append(p, "⚠️ giao ở "+esc(hubName(d.DeliverID)))
	} else if !donFinished(d.Status) && hubKnown(d.CurrentID) {
		if d.CurrentID == mine {
			p = append(p, "kho mình")
		} else {
			p = append(p, "ở "+esc(hubName(d.CurrentID)))
		}
	}
	if n := donCollect(d); n > 0 {
		p = append(p, "thu "+vndVi(n))
	}
	return strings.Join(p, " · ")
}
