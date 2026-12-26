package main

import (
	"strings"
	"testing"
	"time"

	"ghn-tele/inproto"
)

func TestPaperWatch(t *testing.T) {
	ok, out, door, off := paperState{Known: true}, paperState{Known: true, Out: true}, paperState{Known: true, Door: true}, paperState{}
	for name, c := range map[string]struct {
		seq  []paperState // mỗi bước 4 giây
		want paperEvent
	}{
		"bình thường":          {[]paperState{ok, ok}, paperNone},
		"thay cuộn":            {[]paperState{ok, out, out, ok}, paperLoaded},
		"thay cuộn, mở nắp":    {[]paperState{out, {Known: true, Out: true, Door: true}, door, ok}, paperLoaded},
		"tắt máy để thay":      {[]paperState{out, off, off, ok}, paperLoaded},
		"cảm biến chớp":        {[]paperState{ok, out, ok}, paperNone},
		"mở nắp":               {[]paperState{ok, door, ok}, paperOpened},
		"máy in tắt rồi bật":   {[]paperState{ok, off, ok}, paperNone},
		"vẫn đang hết":         {[]paperState{out, out, out}, paperNone},
		"nắp còn mở":           {[]paperState{out, out, door}, paperNone},
		"chớp khi đang mở nắp": {[]paperState{door, out, ok}, paperOpened},
	} {
		var w paperWatch
		at, last := time.Now(), paperNone
		for _, p := range c.seq {
			if e := w.update(p, at); e != paperNone {
				last = e
			}
			at = at.Add(4 * time.Second)
		}
		if last != c.want {
			t.Errorf("%s: %v, cần %v", name, last, c.want)
		}
	}
	if p := paperOf(prnPaperOut|prnDoorOpen, 0); !p.Known || !p.Out || !p.Door || paperOf(prnOffline, 0).Known || paperOf(0, attrWorkOffline).Known {
		t.Error("paperOf")
	}
}

func TestRollReload(t *testing.T) {
	now := time.Now()
	r, tell, auto := roll{Size: 500, Used: 487, Low: true}.reload(paperLoaded, now)
	if !auto || r.left() != 500 || r.Low || !strings.Contains(tell, "cuộn cũ ra khoảng 487") {
		t.Errorf("%+v %q", r, tell)
	}
	// danh sách 120 tem in dở qua cuộn mới
	if r, _, auto = (roll{Size: 500, Used: 580, Low: true, Out: true}).reload(paperLoaded, now); !auto || r.left() != 420 {
		t.Errorf("%+v", r)
	}
	// báo hết lúc còn nhiều: kẹt giấy hay thay thật? hỏi, 1 lần
	r, tell, auto = roll{Size: 500, Used: 100}.reload(paperLoaded, now)
	if auto || r.left() != 400 || !strings.Contains(tell, "/in cuon moi") {
		t.Errorf("%+v %q", r, tell)
	}
	if _, tell, _ = r.reload(paperLoaded, now); tell != "" {
		t.Error("hỏi lại:", tell)
	}
	// mở nắp: gần hết mới hỏi, không tự đếm lại
	if _, tell, _ = (roll{Size: 500, Used: 100}).reload(paperOpened, now); tell != "" {
		t.Error("mở nắp giữa cuộn:", tell)
	}
	if r, tell, auto = (roll{Size: 500, Used: 480}).reload(paperOpened, now); auto || tell == "" || r.left() != 20 {
		t.Errorf("%+v %q", r, tell)
	}
	for _, r := range []roll{{}, {Size: 500}} { // chưa khai; vừa thay chưa in tem nào
		if n, tell, _ := r.reload(paperLoaded, now); tell != "" || n != r {
			t.Errorf("%+v %q", n, tell)
		}
	}
}

func TestStationPaper(t *testing.T) {
	m := &fakeMachine{}
	s := newStation(m, settings{Printer: "XP", Paired: true, Roll: roll{Size: 500, Used: 495}}, func(kind, string, string) {})
	var w paperWatch
	at := time.Now()
	for _, p := range []paperState{{Known: true}, {Known: true, Out: true}, {Known: true, Out: true}, {Known: true}, {Known: true}} {
		s.paper(&w, p, at)
		at = at.Add(4 * time.Second)
	}
	r := s.handle(inproto.Request{Op: inproto.OpRoll})
	if r.Roll.Left != 500 || !r.Roll.Sensed || len(m.notices) != 1 || !strings.Contains(m.notices[0].Text, "tự nhận ra") {
		t.Errorf("%+v %+v", r.Roll, m.notices)
	}
}
