package main

import (
	"strings"
	"testing"
	"time"
)

func TestOffTick(t *testing.T) {
	at := func(h, m int) time.Time { return time.Date(2026, 12, 29, h, m, 0, 0, time.Local) }
	iso := func(h, m int) string { return at(h, m).UTC().Format("2006-01-02T15:04:05Z") }
	next := Transport{PartnerTransportationCode: "E261229CCCC3333", RouteScheduleName: "MT_HU_01", ExpectedArrivalTime: iso(19, 30)}
	lost := Transport{PartnerTransportationCode: "E261229AAAA1111", RouteScheduleName: "QB_HU_01", ExpectedArrivalTime: iso(13, 15)}
	run := func(seen *SeenStore, s snapshot, h, m int) string {
		s.At = at(h, m)
		out := offTick(Config{}, seen, s, at(h, m))
		if len(out) == 0 {
			return ""
		}
		if out[0].Kind != "ca" || out[0].Quiet != strings.Contains(out[0].Text, "OFF</b>") {
			t.Errorf("%+v", out[0])
		}
		return plain(out[0].Text)
	}
	empty := snapshot{Up: []Transport{next}, Gone: []Transport{lost}}
	seen := newSeen()
	if g := run(seen, empty, 12, 29); g != "" {
		t.Error("chưa tới 12:30:", g)
	}
	want := "🚫 CA 2 HÔM NAY OFF\nTới 12:30 vẫn không có xe nào.\n🚚 Xe kế tiếp: MT_HU_01, dự kiến 19:30 (ca 3).\n❌ QB_HU_01 (13:15) đã mất khỏi danh sách GHN."
	if g := run(seen, empty, 12, 30); g != want {
		t.Error(g)
	}
	if g := run(seen, empty, 12, 45); g != "" {
		t.Error("mỗi ngày báo 1 lần:", g)
	}
	back := snapshot{Up: []Transport{lost, next}}
	if g := run(seen, back, 13, 0); g != "🔔 CA 2 CÓ XE LẠI, KHÔNG OFF NỮA\n• QB_HU_01, dự kiến 13:15" {
		t.Error(g)
	}
	if g := run(seen, back, 13, 10); g != "" {
		t.Error("có xe lại cũng báo 1 lần:", g)
	}

	seen = newSeen()
	if g := run(seen, back, 12, 30); g != "" {
		t.Error("có xe sắp tới thì không off:", g)
	}
	gap := empty
	gap.Gap = scanGap{Up: true}
	if g := run(seen, gap, 12, 30); g != "" {
		t.Error("GHN trả thiếu thì đợi:", g)
	}
	seen.Missing[lost.PartnerTransportationCode] = 1
	if g := run(seen, empty, 12, 31); g != "" {
		t.Error("xe vừa mất, chưa chắc thì đợi:", g)
	}
	delete(seen.Missing, lost.PartnerTransportationCode)
	seen.Arrived[lost.PartnerTransportationCode] = 1
	if g := run(seen, empty, 12, 32); g != "" {
		t.Error("xe đã tới rồi đi thì ca có xe:", g)
	}
	delete(seen.Arrived, lost.PartnerTransportationCode)
	if g := run(seen, empty, 14, 30); g != "" {
		t.Error("trễ quá thì thôi:", g)
	}
	if g := run(seen, empty, 13, 5); !strings.Contains(g, "Tới 13:05") {
		t.Error("báo bù:", g)
	}
	if out := offTick(Config{Shifts: "tắt"}, newSeen(), snapshot{At: at(12, 30)}, at(12, 30)); out != nil {
		t.Error("không chia ca thì không báo")
	}
}

func TestOffSleep(t *testing.T) {
	at := func(h, m int) time.Time { return time.Date(2026, 12, 29, h, m, 0, 0, time.Local) }
	for _, c := range []struct {
		now     time.Time
		d, want time.Duration
	}{
		{at(12, 20), 20 * time.Minute, 10*time.Minute + offWake},
		{at(12, 20), 5 * time.Minute, 5 * time.Minute},
		{at(12, 30), 20 * time.Minute, 20 * time.Minute},
	} {
		if got := offSleep(Config{}, c.d, c.now); got != c.want {
			t.Errorf("%v: %v", c.now, got)
		}
	}
}
