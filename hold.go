package main

// Bớt tin lẻ trong ngày (2.57.0):
//   - Đổi số kiện: chỉ báo khi TĂNG MẠNH so với con số đã báo gần nhất (cộng dồn các lần tăng nhỏ).
//   - Xe mới thêm / xe biến mất mà giờ dự kiến thuộc CA SAU: không báo lẻ, gộp vào tin đầu ca kế tiếp
//     (🆕 mới thêm · ❌ huỷ). Xe của ca đang chạy (hoặc tới trước tin đầu ca kế) vẫn báo ngay.
//   - Xe biến mất mà dự kiến tới trong goneSoon thì báo ngay dù thuộc ca nào (2.122.3).
// Phần quyết định là hàm thuần; trạng thái chờ nằm trong SeenStore (ghi đĩa, sống qua khởi động lại).

import (
	"sort"
	"time"
)

const (
	heldMaxAge = 36 * time.Hour // mục chờ quá lâu (bot tắt qua ngày…) thì bỏ
	goneSoon   = 3 * time.Hour  // xe sắp tới mà mất thì anh em cần biết ngay
)

// heldGone: chuyến biến mất đang chờ báo ở tin đầu ca.
type heldGone struct {
	Code  string `json:"code"`
	Route string `json:"route,omitempty"`
	ETA   string `json:"eta,omitempty"`
	At    int64  `json:"at"`
}

// nextShiftStart: giờ bắt đầu của ca kế tiếp (sau now) — lúc bot gửi tin đầu ca tới. ok=false: không chia ca.
func nextShiftStart(now time.Time, cfg Config) (time.Time, bool) {
	if cfg.shiftsOff() {
		return time.Time{}, false
	}
	var best time.Time
	for _, sh := range parseShifts(cfg.shiftsRaw()) {
		st := dayStart(now).Add(time.Duration(sh.Start) * time.Minute)
		if !st.After(now) {
			st = st.AddDate(0, 0, 1)
		}
		if best.IsZero() || st.Before(best) {
			best = st
		}
	}
	return best, !best.IsZero()
}

// waitsForShift: xe dự kiến tới từ giờ bắt đầu ca kế trở đi → tin đầu ca sẽ nhắc kịp, khỏi báo lẻ.
func waitsForShift(it Transport, next time.Time, hasNext bool) bool {
	if !hasNext {
		return false
	}
	eta, ok := parseISO(it.ExpectedArrivalTime)
	return ok && !eta.Before(next)
}

// goneWaits: thuần — xe biến mất này để tin đầu ca nhắc (true) hay báo ngay.
func goneWaits(it Transport, now, next time.Time, hasNext bool) bool {
	eta, ok := parseISO(it.ExpectedArrivalTime)
	return ok && eta.Sub(now) > goneSoon && waitsForShift(it, next, hasNext)
}

// bigChangesOnly: lọc các lần đổi kiện — chỉ giữ lần tăng mạnh so với con số ĐÃ BÁO (told).
// told được cập nhật: lần đầu bị bỏ qua thì nhớ số cũ làm mốc; khi báo thì mốc = số mới.
func bigChangesOnly(told map[string]string, changes []pkgChange) []pkgChange {
	var out []pkgChange
	for _, c := range changes {
		code := c.It.PartnerTransportationCode
		base, ok := told[code]
		if !ok {
			base = c.Old
		}
		if bigIncrease(base, c.New) {
			told[code] = c.New
			c.Old = base
			out = append(out, c)
			continue
		}
		told[code] = base
		if totalPkg(sigToPkg(c.New)) < totalPkg(sigToPkg(base)) {
			told[code] = c.New // số giảm → lấy mốc mới thấp hơn, lần tăng mạnh sau tính từ đây
		}
	}
	return out
}

// holdOffShift: tách xe mới / xe biến mất thuộc ca sau ra khỏi d, cất vào seen để tin đầu ca báo.
func holdOffShift(cfg Config, seen *SeenStore, d *scanDiff, now time.Time) {
	next, hasNext := nextShiftStart(now, cfg)
	if seen.HeldNew == nil {
		seen.HeldNew = map[string]int64{}
	}
	if seen.HeldGone == nil {
		seen.HeldGone = map[string]heldGone{}
	}
	ms := now.UnixMilli()
	keepNew := d.NewTrips[:0:0]
	for _, it := range d.NewTrips {
		if waitsForShift(it, next, hasNext) {
			seen.HeldNew[it.PartnerTransportationCode] = ms
			continue
		}
		keepNew = append(keepNew, it)
	}
	d.NewTrips = keepNew
	keepGone := d.Gone[:0:0]
	for _, it := range d.Gone {
		code := it.PartnerTransportationCode
		delete(seen.HeldNew, code) // chưa kịp báo là xe mới thì vẫn phải nói là mất: anh em có thể đã thấy nó khi hỏi bot
		if goneWaits(it, now, next, hasNext) {
			seen.HeldGone[code] = heldGone{Code: code, Route: it.RouteScheduleName, ETA: it.ExpectedArrivalTime, At: ms}
			continue
		}
		keepGone = append(keepGone, it)
	}
	d.Gone = keepGone
	keepBack := d.Back[:0:0]
	for _, it := range d.Back { // chưa kịp nói là mất thì cũng khỏi nói là có lại
		if _, untold := seen.HeldGone[it.PartnerTransportationCode]; untold {
			delete(seen.HeldGone, it.PartnerTransportationCode)
			continue
		}
		keepBack = append(keepBack, it)
	}
	d.Back = keepBack
	for _, it := range d.Arrived { // đã vào kho thì hết "mới thêm" / "huỷ"
		delete(seen.HeldNew, it.PartnerTransportationCode)
		delete(seen.HeldGone, it.PartnerTransportationCode)
	}
	cut := now.Add(-heldMaxAge).UnixMilli()
	for k, at := range seen.HeldNew {
		if at < cut {
			delete(seen.HeldNew, k)
		}
	}
	for k, g := range seen.HeldGone {
		if g.At < cut {
			delete(seen.HeldGone, k)
		}
	}
	for k := range seen.Told {
		if _, ok := seen.Sig[k]; !ok {
			delete(seen.Told, k)
		}
	}
}

// heldView: việc tin đầu ca cần nhắc — mã xe mới thêm (còn trong danh sách) + chuyến huỷ (không xuất hiện lại).
func heldView(seen *SeenStore, arr, up []Transport) (fresh map[string]bool, gone []heldGone) {
	here := map[string]bool{}
	for _, it := range arr {
		here[it.PartnerTransportationCode] = true
	}
	inUp := map[string]bool{}
	for _, it := range up {
		here[it.PartnerTransportationCode] = true
		inUp[it.PartnerTransportationCode] = true
	}
	fresh = map[string]bool{}
	for code := range seen.HeldNew {
		if inUp[code] {
			fresh[code] = true
		}
	}
	for code, g := range seen.HeldGone {
		if !here[code] {
			gone = append(gone, g)
		}
	}
	sort.Slice(gone, func(i, j int) bool { return gone[i].ETA < gone[j].ETA })
	return fresh, gone
}

// heldClear: tin đầu ca đã nhắc xong.
func heldClear(seen *SeenStore) {
	seen.HeldNew, seen.HeldGone = map[string]int64{}, map[string]heldGone{}
}

// arrivalRepeatGap: cùng 1 chuyến đã báo 🟠 trong khoảng này thì không báo lại (lượt về thật của
// tuyến "Giao và lấy" luôn cách xa hơn — xem revisitGap). Chặn báo trùng khi GHN trả dữ liệu chập chờn.
const arrivalRepeatGap = revisitGap

// dropRepeatArrivals: bỏ các xe vừa báo 🟠 gần đây; ghi nhớ xe sắp báo. Dọn mục cũ quá 1 ngày.
func dropRepeatArrivals(seen *SeenStore, list []Transport, now time.Time) []Transport {
	if seen.Said == nil {
		seen.Said = map[string]int64{}
	}
	ms := now.UnixMilli()
	out := list[:0:0]
	for _, it := range list {
		code := it.PartnerTransportationCode
		if at, ok := seen.Said[code]; ok && ms-at < arrivalRepeatGap.Milliseconds() {
			logf("[watch] Bỏ báo trùng xe đến kho %s (đã báo lúc %s)", code, time.UnixMilli(at).Format("15:04"))
			continue
		}
		seen.Said[code] = ms
		out = append(out, it)
	}
	for k, at := range seen.Said {
		if ms-at > (24 * time.Hour).Milliseconds() {
			delete(seen.Said, k)
		}
	}
	return out
}
