package main

import (
	"strings"
	"testing"
	"time"

	"ghn-tele/inproto"
)

var noon = time.Date(2026, 12, 25, 12, 0, 0, 0, time.Local)

// hit: nút dưới con trỏ.
func hit(shapes []shape, x, y int) action { return hitShape(shapes, x, y).Act }

func texts(l []shape) string {
	var b strings.Builder
	for _, s := range l {
		b.WriteString(s.Text + "\n")
	}
	return b.String()
}

func TestHeadline(t *testing.T) {
	ok := settings{Printer: "XP", Paired: true, Opened: true}
	for _, c := range []struct {
		v    view
		k    kind
		head string
	}{
		{view{}, kWarn, "Chưa chọn máy in"},
		{view{St: settings{Printer: "XP", Paired: true}}, kWarn, "Bot chưa vào được máy này"},
		{view{St: ok, Trouble: "máy in hết giấy"}, kBad, "Máy in hết giấy"},
		{view{St: settings{Printer: "XP", Opened: true}}, kWarn, "Chờ ghép nối với bot"},
		{view{St: ok}, kGood, "Sẵn sàng in"},
	} {
		if k, h, _ := c.v.headline(); k != c.k || h != c.head {
			t.Error(k, h, "≠", c.head)
		}
	}
}

func TestCompose(t *testing.T) {
	var ev []event
	for i := 0; i < 20; i++ {
		ev = addEvent(ev, event{noon.Add(time.Duration(i) * time.Minute), kGood, "Tem GRL" + string(rune('A'+i)), "Đã in"})
	}
	ev = addEvent(ev, event{noon.Add(time.Hour), kBad, "Tem GRLX", "Máy in hết giấy"})
	paired := settings{Printer: "XP-365B", Code: "ABCDEFGHJKLM", Paired: true, Opened: true, Day: "2026-12-25", Count: 7}
	fresh := settings{Code: "ABCDEFGHJKLM"}
	for name, v := range map[string]view{
		"mới":  {St: fresh, Today: "2026-12-25"},
		"đủ":   {St: paired, Events: ev, Today: "2026-12-25"},
		"cuộn": {St: paired, Events: ev, Scroll: 999, Today: "2026-12-25"},
		"bận":  {St: paired, Events: ev, Busy: true, Today: "2026-12-25"},
	} {
		l := v.compose()
		var btns []shape
		for _, s := range l {
			if s.R.X < 0 || s.R.Y < 0 || s.R.W <= 0 || s.R.H <= 0 || s.R.X+s.R.W > viewW || s.R.Y+s.R.H > viewH {
				t.Errorf("%s: ra ngoài cửa sổ: %+v", name, s)
			}
			if s.Type == shButton {
				for _, b := range btns {
					if s.R.X < b.R.X+b.R.W && b.R.X < s.R.X+s.R.W && s.R.Y < b.R.Y+b.R.H && b.R.Y < s.R.Y+s.R.H {
						t.Errorf("%s: nút đè nhau: %+v %+v", name, s, b)
					}
				}
				btns = append(btns, s)
				if hit(l, s.R.X+s.R.W/2, s.R.Y+s.R.H/2) != s.Act {
					t.Errorf("%s: bấm giữa nút %q không trúng", name, s.Text)
				}
			}
		}
	}
	s := texts(view{St: paired, Events: ev, Today: "2026-12-25"}.compose())
	if !strings.Contains(s, "7 tem") || !strings.Contains(s, "12:19 · GRLT") || !strings.Contains(s, "Máy in hết giấy") || strings.Contains(s, "ABCD") {
		t.Error("đã ghép nối: có số tem, tem cuối in được, lý do hỏng, không lộ mã:\n", s)
	}
	if s = texts(view{St: paired, Today: "2026-12-26"}.compose()); !strings.Contains(s, "0 tem") {
		t.Error("sang ngày mới phải đếm lại từ 0")
	}
	if s = texts(view{St: fresh}.compose()); !strings.Contains(s, "/in tram ABCD-EFGH-JKLM") || !strings.Contains(s, "Chọn máy in") {
		t.Error(s)
	}
	v := view{St: paired, Events: ev}
	if _, n := v.rows(); v.clampScroll(999) != len(ev)-n || v.clampScroll(-5) != 0 || n < 4 {
		t.Error("cuộn", n)
	}
	if (view{St: paired}).clampScroll(3) != 0 {
		t.Error("ít dòng thì không cuộn")
	}
}

func TestDailyCount(t *testing.T) {
	m := &fakeMachine{}
	s := newStation(m, settings{Printer: "XP", Paired: true, Day: "2000-01-01", Count: 99}, func(kind, string, string) {})
	s.count("Tem A")
	s.count("Tem B")
	s.count(testTitle)
	if m.saved.Count != 2 || m.saved.Day != dayOf(time.Now()) {
		t.Errorf("%+v", m.saved)
	}
}

func TestTuckNow(t *testing.T) {
	ok := settings{Printer: "XP", Opened: true, Paired: true}
	if !tuckNow(ok, false, idleHide) || tuckNow(ok, false, idleHide-time.Second) || tuckNow(ok, true, time.Hour) {
		t.Error("để yên đủ lâu mới ẩn, đang mở menu thì không")
	}
	for _, st := range []settings{{}, {Printer: "XP", Paired: true}, {Opened: true, Paired: true}, {Printer: "XP", Opened: true}} {
		if tuckNow(st, false, time.Hour) {
			t.Errorf("còn việc phải làm thì để cửa sổ hiện: %+v", st)
		}
	}
}

func TestTunePad(t *testing.T) {
	for _, p := range []tunePad{{T: inproto.Tune{}}, {T: inproto.Tune{DX: -100, DY: 100, Ink: -4, Zoom: 100, Rot: 3}, Unsent: true, Busy: true}} {
		l := p.compose()
		seen := map[action]bool{}
		for _, s := range l {
			if s.R.X < 0 || s.R.Y < 0 || s.R.W <= 0 || s.R.H <= 0 || s.R.X+s.R.W > viewW || s.R.Y+s.R.H > viewH {
				t.Errorf("ra ngoài cửa sổ: %+v", s)
			}
			if s.Type != shButton {
				continue
			}
			if seen[s.Act] || hit(l, s.R.X+s.R.W/2, s.R.Y+s.R.H/2) != s.Act {
				t.Errorf("nút trùng hoặc bị che: %+v", s)
			}
			seen[s.Act] = true
		}
		if len(seen) != 12 { // 9 nút chỉnh, In thử, Về mặc định, Xong
			t.Errorf("thiếu nút: %d", len(seen))
		}
	}
	want := []string{inproto.TuneLeft, inproto.TuneRight, inproto.TuneUp, inproto.TuneDown, inproto.TuneLight, inproto.TuneDark, inproto.TuneSmall, inproto.TuneBig, "", inproto.TuneTurn, inproto.TuneReset, ""}
	for i, w := range want {
		if got := tuneActOf(actTune + action(i)); got != w {
			t.Errorf("nút %d: %q ≠ %q", i, got, w)
		}
	}
	if tuneActOf(actTuneTest) != "" || tuneActOf(actTuneClose) != "" || tuneActOf(actRow) != "" {
		t.Error("nút khác không phải nút chỉnh")
	}
	s := texts(tunePad{T: inproto.Tune{DX: -30, Zoom: 100}}.compose())
	if !strings.Contains(s, "Sang trái 3 mm") || !strings.Contains(s, "Đang bị cắt 3 mm mép trái") || !strings.Contains(s, "Đã lưu") {
		t.Error(s)
	}
	if s := texts(tunePad{Unsent: true, Busy: true}.compose()); !strings.Contains(s, "Đang gửi cho bot") || !strings.Contains(s, "Chờ chút") {
		t.Error(s)
	}
	if l := (view{Tune: &tunePad{}}).compose(); !strings.Contains(texts(l), "Chỉnh tem") || strings.Contains(texts(l), "Gần đây") {
		t.Error("bảng chỉnh phải che cả cửa sổ")
	}
}
