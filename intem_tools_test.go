package main

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"ghn-tele/inproto"
)

func TestTuneApply(t *testing.T) {
	x := inproto.Tune{}
	for _, a := range []string{"phai", "phai", "len", "dam"} {
		x, _ = inproto.TuneApply(x, a)
	}
	if x != (inproto.Tune{DX: 20, DY: -10, Ink: 1, Zoom: 95}) { // dịch 2 mm: thu còn 95%
		t.Error(x)
	}
	if s := plain(tuneText(x)); !strings.Contains(s, "sang phải 2 mm") || !strings.Contains(s, "lên 1 mm") || !strings.Contains(s, "95%") {
		t.Error(s)
	}
	for i := 0; i < 50; i++ {
		x, _ = inproto.TuneApply(x, "nho")
	}
	if x.Zoom != inproto.TuneZoomMin {
		t.Error("phải có mức cuối", x)
	}
	if _, ok := inproto.TuneApply(x, "xyz"); ok {
		t.Error("nút lạ")
	}
	for i, want := range []string{"xoay 90°", "xoay 180°", "xoay 270°", "thẳng"} {
		if x, _ = inproto.TuneApply(x, "xoay"); !strings.Contains(tuneText(x), "<b>"+want) {
			t.Error(i, x.Rot)
		}
	}
	if x, _ = inproto.TuneApply(x, "goc"); x != (inproto.Tune{Zoom: 100}) {
		t.Error(x)
	}
}

func TestTuneFlow(t *testing.T) {
	defer botTestDir(t)()
	got, reply := stationTestSetup(t)
	reply.Ver = "1.7.0"
	oldP := stationPack
	defer func() { stationWG.Wait(); stationPack = oldP }()
	stationPack = noPack
	log := tgTap(t)
	sealed, _ := sealSecret("ABCDEFGHJKLM")
	cfg := Config{TelegramToken: "T", TelegramPersonal: "42", StationKey: sealed, StationAddr: "10.0.0.7:" + inproto.Port}
	_ = saveCfg(cfg)
	if r := intemReply(cfg, ownerAt("42"), []string{"chỉnh"}, time.Now()); r != "" || !strings.Contains(log(), "chinh:thu") {
		t.Fatal(r, log())
	}
	press := func(act, from string) (toast string) {
		tuneCallback(cfg, &tgCallback{From: user(from), Data: tunePrefix + act, Message: &tgIncoming{MessageID: 5, Chat: tgChat{ID: json.RawMessage("42")}}},
			func(s string) { toast = s })
		return
	}
	if m := press("dam", "99"); !strings.Contains(m, "Chỉ chủ app") || loadCfg().StationTune.Ink != 0 {
		t.Error(m)
	}
	press("dam", "42")
	press("phai", "42")
	if c := loadCfg().StationTune; c.Ink != 1 || c.DX != 10 {
		t.Fatal(c)
	}
	press("thu", "42")
	soon(t, "in thử", func() bool { return strings.Contains(log(), "Đã in trang thử") })
	if len(*got) != 1 || (*got)[0].DX != 10 || (*got)[0].Ink != 1 {
		t.Errorf("%+v", *got)
	}
	reply.Ver = "1.1.0" // bản cũ: không in thử vô ích
	if s := tuneTry(loadCfg()); !strings.Contains(s, "bản cũ") || len(*got) != 1 {
		t.Error(s)
	}
}

func TestWatchStep(t *testing.T) {
	var s watchState
	if a, _ := s.step("tắt"); a {
		t.Error("sáng chưa bật máy thì không nhắc")
	}
	s.step("tắt")
	s.step("tắt")
	if a, b := s.step(""); a || b {
		t.Error("lần đầu thấy chạy")
	}
	if a, _ := s.step("tắt"); a {
		t.Error("chập chờn 1 lần chưa nhắc")
	}
	if a, _ := s.step("tắt"); !a {
		t.Error("2 lần liền phải nhắc")
	}
	if a, _ := s.step("tắt"); a {
		t.Error("chỉ nhắc 1 lần")
	}
	if a, b := s.step(""); a || !b {
		t.Error("có lại phải báo")
	}
}

func TestStationTick(t *testing.T) {
	defer botTestDir(t)()
	log := tgTap(t)
	oldC, oldS, oldP := stationCall, stationScan, stationPack
	defer func() { stationCall, stationScan, stationPack = oldC, oldS, oldP }()
	stationPack = noPack
	why, scans := "", 0
	stationScan = func() []string { scans++; return nil }
	stationCall = func(string, inproto.Key, inproto.Request, time.Duration) (inproto.Reply, error) {
		if why == "mất" {
			return inproto.Reply{}, errors.New("x")
		}
		return inproto.Reply{OK: why == "", Msg: why}, nil
	}
	sealed, _ := sealSecret("ABCDEFGHJKLM")
	cfg := Config{TelegramToken: "T", TelegramPersonal: "42", StationKey: sealed, StationAddr: "x:1", WatchFrom: "05:00", WatchTo: "21:00"}
	now := time.Date(2026, 12, 25, 10, 0, 0, 0, time.Local)
	var st watchState
	var looked time.Time
	tick := func() { now = now.Add(watchEvery); stationTick(cfg, &st, &looked, now) }
	tick()
	why = "mất"
	for i := 0; i < 5; i++ {
		tick()
	}
	if strings.Count(log(), "đang hỏng") != 1 || scans != 1 {
		t.Fatalf("nhắc 1 lần, dò mạng 1 lần: %d %s", scans, log())
	}
	soInAdd([]soInLine{{At: now, Code: "GRL7AAAA", Fail: true}}, now)
	why = ""
	tick()
	if !strings.Contains(log(), "chạy lại rồi") || !strings.Contains(log(), "/in tiep") {
		t.Error(log())
	}
	why = "máy in hết giấy"
	tick()
	tick()
	if !strings.Contains(log(), "hết giấy") {
		t.Error("hết giấy cũng phải nhắc")
	}
	n := strings.Count(log(), "sendMessage|")
	now = time.Date(2026, 12, 25, 22, 0, 0, 0, time.Local)
	why = "mất"
	tick()
	tick()
	if strings.Count(log(), "sendMessage|") != n || st.Seen {
		t.Error("ngoài giờ không nhắc")
	}
	if r := watchCommand(cfg, []string{"tắt"}); !strings.Contains(r, "đang tắt") || !loadCfg().NoStationWatch {
		t.Error(r)
	}
}

func TestSoIn(t *testing.T) {
	now := time.Date(2026, 1, 2, 10, 0, 0, 0, time.Local)
	at := func(m int) time.Time { return now.Add(time.Duration(m) * time.Minute) }
	l := []soInLine{{now.AddDate(0, 0, -40), "CU", false, ""}, {now.AddDate(0, 0, -1), "HOMQUA", true, ""},
		{at(1), "A", false, ""}, {at(2), "B", true, ""}, {at(3), "C", true, ""}, {at(4), "A", false, ""}, {at(5), "B", false, ""}}
	if n := len(soInTrim(l, now)); n != 6 {
		t.Error(n)
	}
	if m := soInMissing(l, now); len(m) != 1 || m[0] != "C" {
		t.Error("B đã in lại được, chỉ còn C:", m)
	}
	s := htmlToPlain(soInText(l, now, true))
	if !strings.Contains(s, "2 tem, 3 tờ") || !strings.Contains(s, "A · 2 tờ") || !strings.Contains(s, "Còn thiếu 1: C") {
		t.Error(s)
	}
	for in, want := range map[string]string{"": "2026-01-02", "hôm qua": "2026-01-01", "24/12": "2025-12-24", "1/1": "2026-01-01"} {
		if d, ok := soInDate(in, now); !ok || d.Format("2006-01-02") != want {
			t.Errorf("%q → %v %v", in, d, ok)
		}
	}
	if _, ok := soInDate("abc", now); ok {
		t.Error("ngày lạ")
	}
}

func TestPrintMissingAndAgain(t *testing.T) {
	defer botTestDir(t)()
	_, photos, _ := intemTestSetup(t)
	got, reply := stationTestSetup(t)
	sealed, _ := sealSecret("ABCDEFGHJKLM")
	cfg := Config{TelegramPersonal: "42", Session: "S", LocationID: "1", StationKey: sealed, StationAddr: "10.0.0.7:" + inproto.Port, StationAuto: true}
	me, now := ownerAt("42"), time.Now()
	if r := intemReply(cfg, me, []string{"lai"}, now); !strings.Contains(r, "chưa có tem") {
		t.Error(r)
	}
	*reply = inproto.Reply{Msg: "máy in hết giấy"}
	if r := intemReply(cfg, me, []string{"GRL7AAAA", "GRL7BBBB"}, now); !strings.Contains(r, "/in tiep") {
		t.Error(r)
	}
	<-photos
	*reply = inproto.Reply{OK: true}
	*got = nil
	intemReply(cfg, me, []string{"tiếp"}, now.Add(10*time.Second))
	<-photos
	if len(*got) != 2 {
		t.Fatalf("phải in đủ 2 tem thiếu: %+v", *got)
	}
	if r := intemReply(cfg, me, []string{"tiep"}, now.Add(20*time.Second)); !strings.Contains(r, "không còn") {
		t.Error(r)
	}
	intemReply(cfg, me, []string{"lai"}, now.Add(30*time.Second))
	<-photos
	if len(*got) != 3 || (*got)[2].Label != "GRL7BBBB" {
		t.Errorf("%d", len(*got))
	}
	// nhóm đã mở quyền: xem được sổ in (chỉ có mã đơn), cài đặt vẫn khoá; chưa mở quyền thì không xem được gì
	team := intemWho{chat: chatTarget{chat: "-100"}, inTeam: true}
	if r := intemReply(cfg, team, []string{"so"}, now); !strings.Contains(r, "Sổ in") {
		t.Error(r)
	}
	for _, c := range []string{"tram", "may bat", "nhom tat", "chinh", "khoa 1234", "nhac tat", "cho bo"} {
		if r := intemReply(cfg, team, strings.Fields(c), now); !strings.Contains(r, "hỉ chủ app") {
			t.Errorf("%s: %q", c, r)
		}
	}
	if r := intemReply(cfg, intemWho{chat: chatTarget{chat: "-100"}}, []string{"so"}, now); strings.Contains(r, "Sổ in") {
		t.Error(r)
	}
}
