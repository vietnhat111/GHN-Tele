package inproto

import "testing"

func TestTunePack(t *testing.T) {
	for _, x := range []Tune{{}, {DX: -30, DY: 20, Ink: -2, Zoom: 92, Rot: 3}, {DX: 100, Zoom: 75}} {
		got, ok := UnpackTune(PackTune(x))
		if !ok || got != x.Clamp() {
			t.Errorf("%+v → %q → %+v %v", x, PackTune(x), got, ok)
		}
	}
	for _, bad := range []string{"", "1,2,3,4", "1,2,3,4,5,6", "a,0,0,100,0", "1;2;3;4;5"} {
		if _, ok := UnpackTune(bad); ok {
			t.Error("phải từ chối:", bad)
		}
	}
	if got, _ := UnpackTune("9999,-9999,99,5,7"); got != (Tune{DX: TuneMove, DY: -TuneMove, Ink: TuneInk, Zoom: TuneZoomMin, Rot: 3}) {
		t.Errorf("số quá mức phải kéo về: %+v", got)
	}
}

func TestTuneApplyAndText(t *testing.T) {
	x := Tune{}
	for _, a := range []string{TuneLeft, TuneLeft, TuneDown, TuneDark, TuneTurn} {
		x, _ = TuneApply(x, a)
	}
	if x.DX != -20 || x.DY != 10 || x.Ink != 1 || x.Rot != 1 || x.Zoom != TuneRoom(x) || TuneCut(x) != "" {
		t.Errorf("%+v cắt %q", x, TuneCut(x))
	}
	l := TuneLines(x)
	if l[0][1] != "sang trái 2 mm" || l[1][1] != "xuống 1 mm" || l[2][1] != "đậm 1 nấc" || l[3][1] != "95%" || l[4][1] != "xoay 90°" {
		t.Errorf("%v", l)
	}
	if _, ok := TuneApply(x, "xyz"); ok {
		t.Error("nút lạ")
	}
	if x, _ = TuneApply(x, TuneReset); x != (Tune{Zoom: 100}) {
		t.Errorf("về gốc: %+v", x)
	}
	if got := TuneCut(Tune{DX: -30, DY: 20, Zoom: 100}); got != "3 mm mép trái, 2 mm mép dưới" {
		t.Error(got)
	}
	if l := TuneLines(Tune{}); l[0][1] != "giữa" || l[2][1] != "vừa" || l[3][1] != "100%" || l[4][1] != "thẳng" {
		t.Errorf("%v", l)
	}
}
