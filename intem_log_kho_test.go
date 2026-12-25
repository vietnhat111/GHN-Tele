package main

import (
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"ghn-tele/inproto"
)

func TestKhoRuns(t *testing.T) {
	now := time.Date(2026, 1, 2, 9, 0, 0, 0, time.Local)
	var l []khoRun
	for i := 0; i < 150; i++ { // cả danh sách in rời = 1 đợt
		l = khoAdd(l, khoRun{Sent: 1}, now.Add(time.Duration(i)*2*time.Second))
	}
	l = khoAdd(l, khoRun{Lost: 3}, now.Add(time.Hour))
	l = khoAdd(l, khoRun{Unsure: 1}, now.Add(time.Hour+time.Minute))
	if len(l) != 2 || l[0].Sent != 150 {
		t.Fatalf("%+v", l)
	}
	s := htmlToPlain(khoText(l, now))
	for _, w := range []string{"2 đợt, 150 lệnh in", "09:00–09:04 · 150 lệnh", "1 không chắc", "3 bỏ"} {
		if !strings.Contains(s, w) {
			t.Errorf("thiếu %q: %s", w, s)
		}
	}
	if khoText(l, now.AddDate(0, 0, 1)) != "" {
		t.Error("ngày khác")
	}
	night := time.Date(2026, 1, 2, 23, 59, 0, 0, time.Local)
	if l := khoAdd(khoAdd(nil, khoRun{Sent: 1}, night), khoRun{Sent: 1}, night.Add(2*time.Minute)); len(l) != 2 {
		t.Error("qua ngày phải tách đợt")
	}
	if l := khoTrim(l, now.AddDate(0, 0, soInDays+1)); len(l) != 0 {
		t.Error(len(l))
	}
}

func TestKhoLogged(t *testing.T) {
	defer botTestDir(t)()
	hello, _, fail, _ := rawTestSetup(t)
	cfg, me, now := rawTestCfg(), ownerAt("42"), time.Now()
	_ = saveCfg(cfg)
	if r := intemReply(cfg, me, []string{"so"}, now); strings.Contains(r, "máy kho") {
		t.Error("chưa in từ máy kho thì không nhắc tới:", r)
	}
	rawQ.push(rawTestJob("TEM KHACH", now))
	rawStep(cfg, now)
	*fail = inproto.ErrUnsure
	rawQ.push(rawTestJob("B", now))
	rawStep(cfg, now)
	*fail, hello.OK, hello.Msg = nil, false, "máy in hết giấy"
	rawQ.push(rawTestJob("C", now))
	rawStep(cfg, now)
	intemReply(cfg, me, []string{"cho", "bo"}, now)
	var sum khoRun
	for _, r := range loadKho() {
		sum.Sent, sum.Unsure, sum.Lost = sum.Sent+r.Sent, sum.Unsure+r.Unsure, sum.Lost+r.Lost
	}
	if sum.Sent != 1 || sum.Unsure != 1 || sum.Lost != 1 {
		t.Errorf("%+v", sum)
	}
	if r := intemReply(cfg, me, []string{"so"}, time.Now()); !strings.Contains(r, "1 lệnh in") || strings.Contains(r, "chưa in tem nào") {
		t.Error(r)
	}
	if r := intemReply(cfg, me, []string{"lai"}, now); !strings.Contains(r, "chưa có tem") {
		t.Error("/in lai không được lấy lệnh máy kho:", r)
	}
}

func TestKhoLabels(t *testing.T) {
	defer botTestDir(t)()
	_, _, _, _ = rawTestSetup(t)
	cfg, now := rawTestCfg(), time.Now()
	_ = saveCfg(cfg)
	send := func(data string) {
		a, b := net.Pipe()
		go func() { _, _ = io.WriteString(a, data); a.Close() }()
		rawServe(b, now)
	}
	send("SIZE 80 mm,80 mm\r\n" + strings.Repeat("CLS\r\nBITMAP 0,0,1,3,0,\r\n\x00\r\nPRINT 1,1\r\n", 120))
	if l, _ := rawQ.view(now); len(l) != 1 || !strings.Contains(rawQueueText(l, "", now), "120 tem") {
		t.Errorf("%+v", l)
	}
	rawStep(cfg, now)
	if s := khoText(loadKho(), now); !strings.Contains(s, "120 tem (1 lệnh in)") || strings.Contains(s, "không đếm") {
		t.Error(s)
	}
	send("\x1b@KHACH") // kiểu lạ: vẫn in, chỉ không đếm
	rawStep(cfg, now)
	if s := khoText(loadKho(), now); !strings.Contains(s, "120 tem (2 lệnh in) · 1 lệnh không đếm được tem") {
		t.Error(s)
	}
}
