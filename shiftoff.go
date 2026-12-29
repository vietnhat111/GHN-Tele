package main

// 🚫 Tự báo ca 2 off (2.127.0): 12:30 mà ca 2 vẫn không có xe nào thì nhắn nhóm 1 lần, không chuông.
// Báo off rồi mà sau đó lại có xe → nhắn «ca 2 có xe lại», có chuông, vì có thể anh em đã nghỉ.
// Lõi thuần: offTick, offSleep.

import "time"

const (
	offCa     = 1           // ca 2 (đếm từ 0)
	offSayAt  = 12*60 + 30  // chủ app chọn 12:30
	offSayEnd = 14*60 + 30  // lúc 12:30 mất mạng / GHN trả thiếu thì báo bù tới giờ này, trễ hơn thì thôi
	offWake   = time.Second // thức dậy ngay sau 12:30:00 cho chắc
)

// offSaid: hôm nay đã báo gì.
type offSaid struct {
	Day  string `json:"day,omitempty"`  // ngày đã báo off
	Back bool   `json:"back,omitempty"` // đã báo có xe lại
}

func minOfDay(t time.Time) int { return t.Hour()*60 + t.Minute() }

// offTick: sau mỗi lần quét được — có cần báo gì về ca 2 không. Đổi trạng thái trong seen.Off.
func offTick(cfg Config, seen *SeenStore, s snapshot, now time.Time) []outMsg {
	segs := surgeSegs(cfg)
	if len(segs) <= offCa {
		return nil
	}
	o := &seen.Off
	seg, m := segs[offCa], minOfDay(now)
	have, lost := shiftTrucks(segs, offCa, s, now)
	if o.Day == dayKey(now) {
		if o.Back || len(have) == 0 || m >= seg.End {
			return nil
		}
		o.Back = true
		return []outMsg{loud("🔔 <b>CA 2 CÓ XE LẠI, KHÔNG OFF NỮA</b>\n" + offTrucks(have)).as("ca")}
	}
	if m < offSayAt || m >= min(offSayEnd, seg.End) || !shiftOff(segs, offCa, s, now) {
		return nil
	}
	for _, it := range lost {
		code := it.PartnerTransportationCode
		if seen.Missing[code] > 0 { // vừa mất, lần quét sau mới kết luận → đợi
			return nil
		}
		if _, came := seen.Arrived[code]; came { // tới rồi đi luôn giữa 2 lần quét: ca này có xe
			return nil
		}
	}
	*o = offSaid{Day: dayKey(now)}
	text := "🚫 <b>CA 2 HÔM NAY OFF</b>\nTới " + now.Format("15:04") + " vẫn không có xe nào."
	if next := nextTruck(segs, offCa, s, now); next != "" {
		text += "\n🚚 " + next
	}
	return []outMsg{quiet(text + lostLine(xeSel{Lost: lost})).as("ca")}
}

// offTrucks: thuần — mỗi xe 1 dòng.
func offTrucks(l []Transport) (out string) {
	for i, it := range l {
		if i > 0 {
			out += "\n"
		}
		when := "dự kiến " + fmtTimeShort(it.ExpectedArrivalTime)
		if !blank(it.ArrivalTime) {
			when = "đã tới " + fmtTimeShort(it.ArrivalTime)
		}
		out += "• <b>" + esc(routeName(it)) + "</b>, " + when
	}
	return out
}

// offSleep: thuần — vòng quét kế tiếp mà vượt qua 12:30 thì dậy sớm để báo đúng giờ.
func offSleep(cfg Config, d time.Duration, now time.Time) time.Duration {
	at := dayStart(now).Add(offSayAt * time.Minute)
	if cfg.shiftsOff() || !now.Before(at) || !now.Add(d).After(at) {
		return d
	}
	return at.Sub(now) + offWake
}
