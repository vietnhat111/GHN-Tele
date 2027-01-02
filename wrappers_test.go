package main

// Hàm gói mỏng chỉ kiểm thử dùng (2.148.3 dời khỏi mã chạy thật): mỗi hàm gọi thẳng vào phần lõi đang chạy.

import "time"

// deliver: gửi ngay 1 tin, đợi tới khi xong ở mọi nơi hoặc hết các lần thử.
func deliver(c Config, m outMsg) {
	o := newOutbox()
	o.mem = true
	o.add(newOutboxItem(m))
	for tries := 0; ; {
		did, wait := o.step(c, time.Now())
		if did {
			continue
		}
		if tries++; wait >= outboxIdle || tries > len(sendBackoff) {
			break
		}
		time.Sleep(wait)
	}
	for _, it := range o.items {
		outQ.add(it)
	}
}

func needCommand(args []string, owner bool) string {
	s, _ := needCommandItems(args, owner)
	return s
}

func fetchVehicleMap(c Config, plate string) string {
	if blank(plate) {
		return ""
	}
	if p, _, err := carLocate(c, plate, time.Now()); err == nil && p.OK {
		return p.link()
	}
	return ""
}

func listSpend(owner bool, n int, now time.Time) string {
	listMu.Lock()
	defer listMu.Unlock()
	return listSpendLocked(owner, n, now)
}

func tonReply(cfg Config, now time.Time) string {
	groups, at, stale, note := tonLook(cfg, now)
	return tonJoin(tonMsg, groups, at, stale, note)
}

func quickXe(cfg Config, q string, s snapshot, phoneOK bool, now time.Time) string {
	a, sel, ok := xeMatch(cfg, q, s, now)
	if !ok {
		return ""
	}
	ans := xeAnswer(a, sel, phoneOK, cfg.reactHot(), now)
	if age := now.Sub(s.At); age > 15*time.Minute {
		ans += "\n<i>Số liệu lúc " + s.At.Format("15:04") + "</i>"
	}
	return ans
}
