package main

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// ---------------------------------------------------------------- so sánh 1 vòng quét

type pkgChange struct {
	It       Transport
	Old, New string
}

// scanDiff: việc cần báo sau một vòng quét.
type scanDiff struct {
	Arrived  []Transport       // vừa vào kho
	NewTrips []Transport       // lần đầu thấy ở Sắp đến
	Changes  []pkgChange       // số kiện đổi
	Late     []Transport       // quá giờ dự kiến > lateMin mà chưa vào kho
	LateMap  map[string]string // mã chuyến → link vị trí xe (điền trong pollLive)
	Departed []departedHit     // biến khỏi Sắp đến, tìm thấy ở "Đã rời kho" (sót lúc trong kho)
	Gone     []Transport       // biến mất, không thấy ở đâu (huỷ / đổi kho / đổi lịch)
	Stuck    []Transport       // trong kho quá handoverMin chưa bàn giao xong
	Done     []doneHit         // xe vừa bàn giao xong
	StuckMin int
	Surge    map[string]string // mã chuyến → dòng "➕ XE TĂNG CƯỜNG" (điền trong pollLive)
}

// isLate: xe đã quá giờ dự kiến hơn lateMin phút.
func isLate(it Transport, now time.Time, lateMin int) bool {
	if lateMin <= 0 {
		return false
	}
	eta, ok := parseISO(it.ExpectedArrivalTime)
	return ok && now.Sub(eta) >= time.Duration(lateMin)*time.Minute
}

// diffScan: hàm thuần — cập nhật seen và trả về những gì cần báo.
// silent = lần quét gốc (chỉ ghi nhớ, không báo).
func diffScan(seen *SeenStore, arr, up []Transport, now time.Time, silent bool, lateMin int) scanDiff {
	var d scanDiff
	ms := now.UnixMilli()

	inWarehouse := map[string]bool{}
	for _, it := range arr {
		code := it.PartnerTransportationCode
		if code == "" {
			continue
		}
		inWarehouse[code] = true
		at, was := seen.Arrived[code]
		if _, still := seen.InKho[code]; was && !still && isNewArrival(it, at, ms) {
			// cùng mã quay lại kho lượt mới mà không kịp thấy ở Sắp đến → vẫn báo 🟠
			was = false
			seen.Visit[code] = at
			delete(seen.Day.Done, code)
		}
		seen.Arrived[code] = ms
		delete(seen.Sig, code) // chốt: không báo số kiện nữa
		delete(seen.SigAt, code)
		delete(seen.Late, code)
		delete(seen.Last, code)
		delete(seen.Missing, code)
		delete(seen.Gone, code) // từng báo ❔ nhưng giờ vào kho thật → vẫn báo 🟠
		if !was && !silent {
			d.Arrived = append(d.Arrived, it)
			seen.Day.noteArrived(it)
		}
	}

	lateNow := 0
	for _, it := range up {
		code := it.PartnerTransportationCode
		if code == "" || inWarehouse[code] {
			continue
		}
		if at, done := seen.Arrived[code]; done {
			if !isNewVisit(it, at) {
				continue // đã báo vào kho rồi → không báo lại dù GHN còn để ở Sắp đến
			}
			// cùng mã chuyến quay lại kho lượt mới (tuyến "Giao và lấy" đi rồi về)
			// → theo dõi lại từ đầu như chuyến mới
			seen.Visit[code] = at
			delete(seen.Arrived, code)
			delete(seen.Gone, code)
			delete(seen.Sig, code)
			delete(seen.Day.Done, code)
		}
		sig := pkgSig(it.WillDropOff)
		if _, g := seen.Gone[code]; g {
			// từng báo ❔ rồi GHN hiện lại → theo dõi tiếp, không báo 🔵 lần nữa
			delete(seen.Gone, code)
			seen.Sig[code], seen.SigAt[code], seen.Last[code] = sig, ms, it
			continue
		}
		old, seenBefore := seen.Sig[code]
		seen.SigAt[code] = ms
		seen.Last[code] = it
		delete(seen.Missing, code)
		quiet := silent || !seenBefore // xe mới: tin 🔵 đã ghi "trễ N phút" rồi
		switch {
		case !seenBefore:
			seen.Sig[code] = sig
			if !silent {
				d.NewTrips = append(d.NewTrips, it)
			}
		case old != sig:
			seen.Sig[code] = sig
			if !silent {
				d.Changes = append(d.Changes, pkgChange{It: it, Old: old, New: sig})
			}
		}
		if isLate(it, now, lateMin) {
			lateNow++
			if _, told := seen.Late[code]; !told {
				seen.Late[code] = ms
				if !quiet {
					d.Late = append(d.Late, it)
					seen.Day.noteLate(it)
				}
			}
		}
	}
	seen.Day.LastUp = len(up)
	seen.Day.LateNow = lateNow
	return d
}

// revisitGap: giờ dự kiến đến phải sau lần cuối thấy xe trong kho ít nhất ngần này
// mới coi là lượt mới (tránh nhầm khi GHN còn để chuyến vừa đến ở tab Sắp đến).
const revisitGap = 60 * time.Minute

// isNewVisit: chuyến đã từng vào kho (lần cuối thấy trong kho lúc lastInKho) nay lại
// ở Sắp đến với giờ dự kiến muộn hơn hẳn → GHN dùng lại mã cho lượt về.
func isNewVisit(it Transport, lastInKho int64) bool {
	eta, ok := parseISO(it.ExpectedArrivalTime)
	return ok && eta.UnixMilli()-lastInKho >= revisitGap.Milliseconds()
}

// isNewArrival: xe đang ở tab Đã đến có giờ vào kho SAU lần cuối app thấy nó trong kho
// → lượt mới (xe ở liên tục trong kho thì giờ vào kho luôn trước lần thấy cuối).
func isNewArrival(it Transport, lastInKho, now int64) bool {
	t, ok := parseISO(it.ArrivalTime)
	if !ok || t.UnixMilli() > now+10*60000 {
		return false // không có giờ vào kho hoặc giờ lạ (sai múi giờ) → không đoán
	}
	return t.UnixMilli() > lastInKho
}

// departedFresh: dòng ở "Đã rời kho" thuộc lượt đang theo dõi, không phải lượt trước
// của cùng mã chuyến (GHN dùng lại mã cho lượt về).
func departedFresh(t DepartedTrip, prevVisit int64) bool {
	if prevVisit == 0 {
		return true
	}
	for _, s := range []flexTime{t.ArrivalTime, t.DepartureTime} {
		if tm, ok := parseISO(string(s)); ok {
			return tm.UnixMilli() > prevVisit
		}
	}
	return false
}

// departedHit: chuyến sót lúc trong kho, đã thấy ở "Đã rời kho".
type departedHit struct {
	It  Transport
	Dep DepartedTrip
}

// vanishAfter: số lần quét liên tiếp không thấy chuyến thì mới coi là biến mất
// (tránh báo nhầm khi GHN trả thiếu một lần).
const vanishAfter = 2

// findVanished: hàm thuần — chuyến đang theo dõi (có chữ ký) mà vanishAfter lần quét
// liên tiếp không có ở cả Sắp đến lẫn Đã đến. Chuyến trả về được chốt luôn (đánh dấu
// đã xử lý) để không báo lại dù sau này GHN hiện lại.
// Chỉ xét chuyến có giờ dự kiến trong hôm nay — giống bộ lọc ngày của tab Sắp đến,
// để chuyến đổi lịch sang ngày khác không bị báo nhầm.
func findVanished(seen *SeenStore, arr, up []Transport, now time.Time) []Transport {
	present := map[string]bool{}
	for _, it := range arr {
		present[it.PartnerTransportationCode] = true
	}
	for _, it := range up {
		present[it.PartnerTransportationCode] = true
	}
	y, m, dd := now.Date()
	var out []Transport
	for code := range seen.Sig {
		if present[code] {
			delete(seen.Missing, code)
			continue
		}
		last, ok := seen.Last[code]
		if !ok {
			continue // dữ liệu bản cũ chưa có thông tin chuyến → để cleanSeen tự dọn
		}
		if eta, ok := parseISO(last.ExpectedArrivalTime); ok {
			if ey, em, ed := eta.Date(); ey != y || em != m || ed != dd {
				continue
			}
		}
		seen.Missing[code]++
		if seen.Missing[code] < vanishAfter {
			continue
		}
		out = append(out, last)
		seen.Gone[code] = now.UnixMilli() // pollLive đổi thành Arrived nếu thấy ở Đã rời kho
		delete(seen.Sig, code)
		delete(seen.SigAt, code)
		delete(seen.Late, code)
		delete(seen.Last, code)
		delete(seen.Missing, code)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].PartnerTransportationCode < out[j].PartnerTransportationCode })
	return out
}

// departedMsg: xe đã vào rồi rời kho giữa 2 lần quét — vẫn là tin 🟠 (có chuông).
func departedMsg(h departedHit) string {
	it := h.It
	lines := []string{"🟠 <b>XE ĐÃ ĐẾN KHO" + titleKien(it.WillDropOff) + "</b>", tripShort(it)}
	t := ""
	if a := string(h.Dep.ArrivalTime); a != "" {
		t = "🕐 <b>" + clockShort(a) + "</b>"
	}
	if r := string(h.Dep.DepartureTime); r != "" {
		if t != "" {
			t += " · "
		}
		t += "🚪 rời " + clockShort(r)
	}
	if t != "" {
		lines = append(lines, t)
	}
	lines = append(lines, "<i>(vào rồi rời kho nhanh giữa 2 lần quét)</i>")
	if who := stuckWho(it); who != "" {
		lines = append(lines, who)
	}
	return strings.Join(append(lines, kindsLine(it.WillDropOff)+extraLines(it)), "\n")
}

// goneMsg: chuyến biến mất, không thấy ở Đã đến / Đã rời kho — tin im lặng.
func goneMsg(list []Transport) string {
	var b strings.Builder
	if len(list) == 1 {
		it := list[0]
		b.WriteString("❔ <b>CHUYẾN KHÔNG CÒN Ở \"SẮP ĐẾN KHO\"</b>\n")
		b.WriteString(tripHead(it) + "\n")
		b.WriteString("🕐 Dự kiến đến: " + fmtTime(it.ExpectedArrivalTime) + "\n")
		b.WriteString(fmt.Sprintf("📦 Cần nhận: %d kiện\n", totalPkg(it.WillDropOff)))
	} else {
		b.WriteString(fmt.Sprintf("❔ <b>%d CHUYẾN KHÔNG CÒN Ở \"SẮP ĐẾN KHO\"</b>\n", len(list)))
		for i, it := range list {
			if i >= 10 {
				b.WriteString(fmt.Sprintf("… và %d chuyến khác\n", len(list)-i))
				break
			}
			b.WriteString(listItem(it, "Dự kiến đến "+fmtTimeShort(it.ExpectedArrivalTime)))
		}
	}
	b.WriteString("Không thấy ở \"Đã đến kho\" lẫn \"Đã rời kho\" — có thể bị huỷ, đổi kho hoặc đổi lịch. Kiểm tra trên web nếu cần.")
	return b.String()
}

// arrivedGroupMin: từ ngần này xe vào kho cùng vòng thì gộp 1 tin
// (vd. sáng ra bù các xe vào trong đêm). Ít hơn thì vẫn báo chi tiết từng xe.
const arrivedGroupMin = 4

// diffMessages: dựng tin từ kết quả so sánh (gộp khi nhiều chuyến).
// Chuông: 🟠 xe vào kho, 🔵 xe mới, ⏰ xe trễ. Im lặng: 🔄 đổi số kiện.
func diffMessages(d scanDiff, now time.Time) []outMsg {
	var out []outMsg
	if len(d.Arrived) >= arrivedGroupMin {
		m := loud(arrivedListMsg(d.Arrived)).as("den")
		m.Short = arrivedListShort(d.Arrived)
		m.Mood, m.Kien = "den", totalPkg(sumPkg(d.Arrived))
		out = append(out, m)
	} else {
		for _, it := range d.Arrived {
			m := loud(arrivedMsg(it)).as("den")
			m.Ref = it.PartnerTransportationCode
			m.Short = arrivedShort(it)
			m.Mood, m.Kien = "den", totalPkg(it.WillDropOff)
			out = append(out, m)
		}
	}
	for _, h := range d.Departed {
		out = append(out, loud(departedMsg(h)).as("den"))
	}
	switch len(d.NewTrips) {
	case 0:
	case 1:
		out = append(out, loud(firstMsgNote(d.NewTrips[0], now, d.Surge[d.NewTrips[0].PartnerTransportationCode])).as("moi"))
	default:
		out = append(out, loud(newTripsMsgNote(d.NewTrips, now, d.Surge)).as("moi"))
	}
	switch len(d.Changes) {
	case 0:
	case 1:
		c := d.Changes[0]
		m := quiet(changesMsg(d.Changes, now))
		if bigIncrease(c.Old, c.New) {
			m = loud(m.Text) // tăng mạnh → có chuông
			m.Mood = "tangmanh"
		}
		if m.Mood == "tangmanh" {
			out = append(out, m.as("tangmanh"))
		} else {
			out = append(out, m.as("doikien"))
		}
	default:
		m := quiet(changesMsg(d.Changes, now))
		if anyBigIncrease(d.Changes) {
			m = loud(m.Text)
			m.Mood = "tangmanh"
		}
		if m.Mood == "tangmanh" {
			out = append(out, m.as("tangmanh"))
		} else {
			out = append(out, m.as("doikien"))
		}
	}
	switch len(d.Late) {
	case 0:
	case 1:
		m := loud(lateMsg(d.Late[0], now, d.LateMap[d.Late[0].PartnerTransportationCode])).as("tre")
		m.Mood = "tre"
		out = append(out, m)
	default:
		m := loud(lateListMsg(d.Late, now, d.LateMap)).as("tre")
		m.Mood = "tre"
		out = append(out, m)
	}
	switch len(d.Stuck) {
	case 0:
	case 1:
		m := loud(stuckMsg(d.Stuck[0], now, d.StuckMin)).as("bangiao")
		m.Mood = "ket"
		m.Ref = stuckRef(d.Stuck[0].PartnerTransportationCode) // nhớ để bàn giao xong thì thêm dòng ✅
		out = append(out, m)
	default:
		m := loud(stuckListMsg(d.Stuck, now, d.StuckMin)).as("bangiao")
		m.Mood = "ket"
		out = append(out, m)
	}
	if len(d.Gone) > 0 {
		m := quiet(goneMsg(d.Gone)).as("mat")
		m.Mood = "huy"
		out = append(out, m)
	}
	if len(d.Done) > 0 {
		out = append(out, outMsg{Done: d.Done, Kind: "den"}) // sửa tin xe đến kho (không tin mới, không chuông)
		if rest := doneNotice(d.Done); len(rest) > 0 {       // dòng riêng: xe không còn tin để sửa, hoặc xe từng bị báo kẹt
			out = append(out, quiet(doneMsg(rest)).as("xong"))
		}
	}
	return out
}

const (
	fastAhead = 30 * time.Minute // xe dự kiến tới trong khoảng này → quét nhanh
	fastLate  = 30 * time.Minute // xe đã quá giờ dự kiến chưa quá mức này → vẫn quét nhanh (trước 2.56.1 là 1 giờ)
)

// nextSleep: có xe dự kiến tới trong 30 phút tới (hoặc trễ dưới 30 phút)
// thì quét nhanh để báo 🟠 sớm; còn lại quét theo liveMin.
func nextSleep(cfg Config, up []Transport, now time.Time) time.Duration {
	normal := time.Duration(cfg.liveMin()) * time.Minute
	fast := cfg.fastMin()
	if fast <= 0 {
		return normal
	}
	for _, it := range up {
		eta, ok := parseISO(it.ExpectedArrivalTime)
		if !ok {
			continue
		}
		if d := eta.Sub(now); d <= fastAhead && d >= -fastLate {
			return time.Duration(fast) * time.Minute
		}
	}
	return normal
}

// pollLive: một vòng quét. Trả về các tin cần gửi (chưa gửi) — watch() quyết
// định thứ tự và tin mở đầu. ok=false khi không lấy được dữ liệu GHN.
func pollLive(cfg *Config, seen *SeenStore, silent bool) (arr, up []Transport, msgs []outMsg, ok bool) {
	if err := ensureSession(cfg); err != nil {
		lastErr = err.Error()
		logf("[watch] SESSION: %v", err)
		alert(*cfg, "session", "⚠️ <b>Không lấy được SESSION GHN</b>\n"+esc(err.Error())+"\nMở app → mục 7 để lấy lại.")
		return nil, nil, nil, false
	}
	now := time.Now()

	arrResp, err := fetchArrived(*cfg)
	if err != nil && isAuthErr(err) && cfg.autoSessionOn() {
		// GHN từ chối SESSION → lấy SESSION mới từ Chrome rồi thử lại ngay
		old := cfg.Session
		if bErr := tryBrowserSession(cfg, true); bErr == nil && cfg.Session != old {
			logf("[watch] SESSION bị từ chối → đã lấy SESSION mới từ trình duyệt, thử lại")
			arrResp, err = fetchArrived(*cfg)
		} else if bErr != nil {
			logf("[watch] SESSION bị từ chối, lấy từ trình duyệt lỗi: %v", bErr)
		}
	}
	if err != nil {
		lastErr = err.Error()
		logf("[watch] Lỗi đã đến: %v", err)
		if isAuthErr(err) {
			alert(*cfg, "auth", "⚠️ <b>SESSION GHN hết hạn</b>\n"+
				"App đã thử lấy SESSION mới từ Chrome nhưng không được.\n"+
				"Trên máy kho: mở Chrome → vào nhanh.ghn.vn → đăng nhập lại. App tự lấy ở lần quét sau.")
		} else if mins, due := netFailed(now); due {
			// lỗi mạng: chỉ báo khi kéo dài netAlertAfter lần quét liên tiếp — lỗi chớp nhoáng tự hết thì im
			alert(*cfg, "ghn", netAlertMsg(err, mins))
		}
		return nil, nil, nil, false
	}
	arr = arrResp.list()

	upOK := true
	if cfg.upcomingOn() {
		upResp, err := fetchUpcoming(*cfg)
		if err != nil {
			upOK = false
			lastErr = err.Error()
			logf("[watch] Lỗi sắp đến: %v", err)
		} else {
			up = upResp.list()
		}
	}

	if !seen.Day.Pending {
		seen.Day.Pending = true
		seen.Day.From = now.UnixMilli()
	}
	d := diffScan(seen, arr, up, now, silent, cfg.lateMin())
	// chống sót: chỉ khi đã có gốc, tab Sắp đến lấy đủ (không lỗi, không chạm trần)
	if !silent && upOK && cfg.upcomingOn() && len(up) < maxFetch {
		if gone := findVanished(seen, arr, up, now); len(gone) > 0 {
			dep, err := fetchDeparted(*cfg)
			if err != nil {
				logf("[watch] Lỗi tra Đã rời kho: %v", err)
			}
			for _, it := range gone {
				code := it.PartnerTransportationCode
				if t, ok := dep[code]; ok && departedFresh(t, seen.Visit[code]) {
					delete(seen.Gone, code)
					seen.Arrived[code] = now.UnixMilli()
					d.Departed = append(d.Departed, departedHit{It: it, Dep: t})
					seen.Day.noteArrived(it)
					// đã rời kho = bàn giao xong; thời gian = đến → rời (nếu GHN có)
					mins := -1
					a, okA := parseISO(string(t.ArrivalTime))
					dp, okD := parseISO(string(t.DepartureTime))
					if okA && okD && !dp.Before(a) {
						mins = int(dp.Sub(a).Minutes())
					}
					seen.Day.Done[code] = mins
				} else {
					d.Gone = append(d.Gone, it)
				}
			}
			logf("[watch] Chuyến biến mất: %d (thấy ở Đã rời kho: %d)", len(gone), len(d.Departed))
		}
	}
	d.Stuck = trackHandover(seen, arr, now, silent, cfg.handoverMin())
	d.Done, seen.JustDone = seen.JustDone, nil
	d.StuckMin = cfg.handoverMin()
	cleanSeen(seen)
	markScan()

	// Lần gốc phải lấy đủ cả 2 tab: nếu tab Sắp đến lỗi thì phần đã đến
	// được ghi nhớ im lặng, nhưng vẫn giữ "lần gốc" để vòng sau làm tiếp —
	// không thì mọi xe sắp đến sẽ bị coi là mới.
	if silent && !upOK {
		saveSeen(seen)
		return arr, up, nil, false
	}
	if upOK {
		lastErr = ""
	}
	if len(d.Late) > 0 {
		d.LateMap = map[string]string{}
		for i, it := range d.Late {
			if i >= 5 {
				break // tối đa 5 lệnh gọi / vòng
			}
			if u := fetchVehicleMap(*cfg, it.VehiclePlate); u != "" {
				d.LateMap[it.PartnerTransportationCode] = u
			}
		}
	}
	if upOK {
		d.Surge = surgeNotes(*cfg, arr, up, d.NewTrips, now) // học số xe mỗi ca + đánh dấu xe tăng cường
	}
	nhipNote(nhipTimes(d, now)) // 🧠 học giờ xe đến / đi
	if seen.Told == nil {
		seen.Told = map[string]string{}
	}
	d.Changes = bigChangesOnly(seen.Told, d.Changes)     // đổi kiện nhỏ: không báo, cộng dồn tới khi tăng mạnh
	holdOffShift(*cfg, seen, &d, now)                    // xe mới / xe huỷ của ca sau: để tin đầu ca nhắc
	d.Arrived = dropRepeatArrivals(seen, d.Arrived, now) // 🛡 không báo 🟠 cùng 1 chuyến 2 lần trong thời gian ngắn
	msgs = diffMessages(d, now)                          // chưa ghi trạng thái: watch() ghi cùng lúc với tin (commitMsgs)
	down := netRecovered(now)
	if alertsClear() && !silent {
		txt := "✅ <b>Đã kết nối lại GHN</b>"
		if down > 0 {
			txt += " sau " + durVi(down)
		}
		k := "kythuat"
		if down >= netGroupAfter {
			k = "loidai" // nhóm đã nhận tin mất kết nối → cũng báo đã có lại
		}
		msgs = append([]outMsg{quiet(txt + " — tiếp tục theo dõi, đã bù các thay đổi.").as(k)}, msgs...)
	}
	return arr, up, msgs, true
}

// pkgSig: chữ ký số kiện để phát hiện thay đổi.
func pkgSig(w WillDropOff) string {
	return fmt.Sprintf("%d %d %d %d", w.NumOfPkg, w.NumOfPkgBulky, w.NumOfPkgFwd, w.NumOfPkgFragile)
}

func sigToPkg(sig string) WillDropOff {
	var w WillDropOff
	fmt.Sscanf(sig, "%d %d %d %d", &w.NumOfPkg, &w.NumOfPkgBulky, &w.NumOfPkgFwd, &w.NumOfPkgFragile)
	return w
}
