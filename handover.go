package main

// Theo dõi bàn giao — lấy từ trạng thái ở tab "Đã đến kho" (ARRIVED → TRANSFERRING →
// TRANSFERRED) mà app vẫn quét, không gọi thêm GHN.
//   ⏳ Xe trong kho quá handoverMin phút chưa bàn giao xong → báo 1 lần (có chuông).
//   📊 Tổng kết: bàn giao xong X/Y · trung bình N phút/xe · xe chưa bàn giao xong.

import (
	"fmt"
	"strings"
	"time"
)

// inKho: một xe đang ở tab Đã đến kho.
type inKho struct {
	ArrivedAt int64     `json:"arrivedAt"` // ms
	Status    string    `json:"status"`
	DoneAt    int64     `json:"doneAt"`           // ms lúc thấy TRANSFERRED; -1 = đã xong từ trước khi app thấy
	Stuck     bool      `json:"stuck"`            // đã báo ⏳
	MissAt    int64     `json:"missAt,omitempty"` // lần đầu không thấy ở Đã đến (chờ thêm 1 lần cho chắc)
	Last      Transport `json:"last"`
}

const statusDone = "TRANSFERRED"

func (c Config) handoverMin() int {
	if c.HandoverMin == nil {
		return 90
	}
	if *c.HandoverMin < 0 {
		return 0
	}
	return *c.HandoverMin
}

// trackHandover: hàm thuần — cập nhật trạng thái bàn giao, trả về xe vừa bị kẹt.
// silent = lần quét gốc: chỉ ghi nhớ. full = danh sách đủ: xe không có trong đó mới tính là đã rời.
func trackHandover(seen *SeenStore, arr []Transport, now time.Time, silent bool, handoverMin int, full bool) []Transport {
	ms := now.UnixMilli()
	present := map[string]bool{}
	var stuck []Transport
	for _, it := range arr {
		code := it.PartnerTransportationCode
		if code == "" {
			continue
		}
		present[code] = true
		k, known := seen.InKho[code]
		if !known {
			k.ArrivedAt = ms
			if t, ok := parseISO(it.ArrivalTime); ok {
				k.ArrivedAt = t.UnixMilli()
			}
			if it.StopSessionStatus == statusDone {
				k.DoneAt = -1 // xong trước khi app thấy → không tính thời gian
			}
		}
		k.Status, k.Last, k.MissAt = it.StopSessionStatus, it, 0
		if it.StopSessionStatus == statusDone && k.DoneAt == 0 {
			k.DoneAt = ms
			if !silent {
				seen.JustDone = append(seen.JustDone, newDoneHit(it, k))
			}
		}
		if k.DoneAt != 0 {
			recordDone(seen, code, k)
		} else if handoverMin > 0 && !k.Stuck && ms-k.ArrivedAt >= int64(handoverMin)*60000 {
			k.Stuck = true
			if !silent {
				stuck = append(stuck, it)
				seen.Day.Stuck++
			}
		}
		seen.InKho[code] = k
	}
	if !full {
		return stuck
	}
	// rời tab Đã đến kho = đã bàn giao xong và rời kho
	for code, k := range seen.InKho {
		if present[code] {
			continue
		}
		// GHN đôi khi trả thiếu 1 lần → chỉ coi là rời kho khi 2 lần quét liên tiếp
		// không thấy (không thì xe hiện lại sẽ bị báo ⏳ lần nữa)
		if k.MissAt == 0 {
			k.MissAt = ms
			seen.InKho[code] = k
			continue
		}
		if k.DoneAt == 0 {
			k.DoneAt = k.MissAt
			if !silent {
				seen.JustDone = append(seen.JustDone, newDoneHit(k.Last, k))
			}
		}
		recordDone(seen, code, k)
		delete(seen.InKho, code)
	}
	return stuck
}

// recordDone: ghi thời gian bàn giao vào số liệu ngày (chỉ xe đến trong phiên này).
func recordDone(seen *SeenStore, code string, k inKho) {
	if _, today := seen.Day.Arrived[code]; !today {
		return
	}
	if _, done := seen.Day.Done[code]; done {
		return
	}
	mins := -1
	if k.DoneAt > 0 && k.ArrivedAt > 0 && k.DoneAt >= k.ArrivedAt {
		mins = int((k.DoneAt - k.ArrivedAt) / 60000)
	}
	seen.Day.Done[code] = mins
}

// stuckMsg: ⏳ một xe kẹt bàn giao — gọn 5 dòng, mỗi dòng vừa màn hình điện thoại:
//
//	⏳ KẸT BÀN GIAO · 1h35p
//	🚚 MT_HU_01 (E261213WFCEQ6T0)
//	🕐 Vào kho 19:21 · Đang bàn giao
//	👤 Năm Thắng Minh Khang · 📞 0900000012
//	📦 232 kiện · bao 20 · cồng kềnh 212
func stuckMsg(it Transport, now time.Time, handoverMin int) string {
	head := fmt.Sprintf("⏳ <b>KẸT BÀN GIAO</b> · quá %dp", handoverMin)
	if t, ok := parseISO(it.ArrivalTime); ok {
		head = "⏳ <b>KẸT BÀN GIAO</b> · <b>" + shortDur(int(now.Sub(t).Round(time.Minute).Minutes())) + "</b>"
	}
	lines := []string{head, "🚚 " + xeName(it),
		"🕐 Vào kho " + clockShortAt(it.ArrivalTime, now) + " · " + esc(statusVi(it.StopSessionStatus))}
	if who := stuckWho(it); who != "" {
		lines = append(lines, who)
	}
	lines = append(lines, stuckCargo(it.WillDropOff))
	return strings.Join(lines, "\n")
}

// stuckWho: "👤 Tên · 📞 số" (thiếu phần nào bỏ phần đó; cả hai trống → "").
func stuckWho(it Transport) string {
	var p []string
	if !blank(it.DriverName) {
		p = append(p, "👤 "+esc(strings.TrimSpace(it.DriverName)))
	}
	if !blank(it.DriverPhone) {
		p = append(p, "📞 "+phoneLink(it.DriverPhone))
	}
	return strings.Join(p, " · ")
}

// stuckCargo: "📦 232 kiện · bao 20 · cồng kềnh 212" (+ chuyển tiếp, dễ vỡ nếu có).
func stuckCargo(w WillDropOff) string {
	n := totalPkg(w)
	if n == 0 {
		return "📦 chưa có kiện"
	}
	s := fmt.Sprintf("📦 <b>%d</b> kiện", n)
	for _, r := range []struct {
		label string
		v     int
	}{{"bao", w.NumOfPkg}, {"cồng kềnh", w.NumOfPkgBulky}, {"chuyển tiếp", w.NumOfPkgFwd}, {"⚠️ dễ vỡ", w.NumOfPkgFragile}} {
		if r.v > 0 && r.v != n {
			s += fmt.Sprintf(" · %s %d", r.label, r.v)
		}
	}
	return s
}

func stuckListMsg(list []Transport, now time.Time, handoverMin int) string {
	var b strings.Builder
	b.WriteString(fmt.Sprintf("⏳ <b>%d XE KẸT BÀN GIAO</b> · quá %dp\n", len(list), handoverMin))
	for i, it := range list {
		if i >= 10 {
			b.WriteString(fmt.Sprintf("… và %d xe khác\n", len(list)-i))
			break
		}
		d := "Đến kho lúc " + fmtTimeShort(it.ArrivalTime) + " · " + esc(statusVi(it.StopSessionStatus))
		if !blank(it.DriverPhone) {
			d += "\n   📞 SĐT: " + esc(strings.TrimSpace(it.DriverPhone))
		}
		b.WriteString(listItem(it, d))
	}
	return strings.TrimRight(b.String(), "\n")
}

// durVi: 1 giờ 25 phút / 45 phút.
func durVi(d time.Duration) string {
	m := int(d.Round(time.Minute).Minutes())
	if m < 60 {
		return fmt.Sprintf("%d phút", m)
	}
	if m%60 == 0 {
		return fmt.Sprintf("%d giờ", m/60)
	}
	return fmt.Sprintf("%d giờ %d phút", m/60, m%60)
}
