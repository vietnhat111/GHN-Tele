package main

import (
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"ghn-tele/inproto"
)

const testStationCode = "ABCD-EFGH-JKLM"

// stationTestSetup: trạm in thật (giao thức thật) chạy ở máy test; bot chỉ «dò thấy» nó.
func stationTestSetup(t *testing.T) (got *[]inproto.Request, reply *inproto.Reply) {
	got, reply = &[]inproto.Request{}, &inproto.Reply{OK: true, PC: "MAY2", Printer: "XP-365B"}
	s := &inproto.Server{Handle: func(q inproto.Request) inproto.Reply {
		if q.Op != inproto.OpHello {
			*got = append(*got, q)
		}
		return *reply
	}}
	s.SetKey(inproto.NewKey(testStationCode))
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	real := strings.TrimPrefix(srv.URL, "http://")
	oldC, oldS := stationCall, stationScan
	stationScan = func() []string { return []string{"10.0.0.7"} }
	stationCall = func(addr string, k inproto.Key, q inproto.Request, d time.Duration) (inproto.Reply, error) {
		if addr != "10.0.0.7:"+inproto.Port {
			return inproto.Reply{}, errors.New("không có ai ở " + addr)
		}
		return inproto.Call(real, k, q, d)
	}
	t.Cleanup(func() { stationWG.Wait(); stationCall, stationScan = oldC, oldS })
	return
}

func TestStationPairAndPrint(t *testing.T) {
	defer botTestDir(t)()
	opened, photos, _ := intemTestSetup(t)
	got, reply := stationTestSetup(t)
	me := ownerAt("42")
	tgTap(t)
	base := Config{TelegramToken: "T", TelegramPersonal: "42", Session: "S", LocationID: "1"}

	if r := intemReply(base, me, []string{"tram"}, time.Now()); !strings.Contains(r, "Chưa có trạm in") {
		t.Error(r)
	}
	if r := intemReply(base, ownerAt("-100"), []string{"tram", testStationCode}, time.Now()); !strings.Contains(r, "CHAT RIÊNG") || loadCfg().StationKey != "" {
		t.Error("nhóm không được ghép nối:", r)
	}
	if r := intemReply(base, me, []string{"tram", "ABCD-EFGH-JKLN"}, time.Now()); !strings.Contains(r, "không khớp") || loadCfg().StationKey != "" {
		t.Error("sai mã:", r)
	}
	r := intemReply(base, me, []string{"tram", "abcd", "efgh", "jklm"}, time.Now())
	c := loadCfg()
	if !strings.Contains(r, "Đã ghép nối") || c.StationAuto || c.StationKey == "" || strings.Contains(r, "ABCD") || strings.Contains(c.StationKey, "ABCDEFGH") {
		t.Fatalf("%q %+v", r, c.StationKey)
	}
	cfg := base
	cfg.StationKey, cfg.StationAuto, cfg.StationAddr = c.StationKey, true, "10.0.0.99:1" // IP cũ → tự dò lại

	now := time.Now()
	r = intemReply(cfg, me, []string{"GRL7AAAA", "GRL7BBBB"}, now)
	if len(*got) != 2 || (*got)[0].Label != "GRL7AAAA" || len((*got)[0].PNG) == 0 || !strings.Contains(r, "Đã in giấy") || len(*opened) != 0 {
		t.Fatalf("%q %d %v", r, len(*got), *opened)
	}
	if loadCfg().StationAddr != "10.0.0.7:"+inproto.Port {
		t.Error("phải nhớ địa chỉ mới")
	}
	<-photos
	if r = intemReply(cfg, me, []string{"GRL7AAAA"}, now.Add(10*time.Second)); len(*got) != 2 || !strings.Contains(r, "lai") {
		t.Error("in trùng:", r)
	}
	<-photos
	// anh em trong nhóm (đã /in nhom bat) in giấy như chủ app
	team := intemWho{chat: chatTarget{chat: "-100"}, inTeam: true}
	intemReply(cfg, team, []string{"GRL7CCCC"}, now.Add(20*time.Second))
	if listWG.Wait(); len(*got) != 3 {
		t.Error("nhóm phải in được")
	}
	if len(photos) != 0 {
		t.Error("ảnh tem không được vào nhóm")
	}
	// hết giấy → dừng, ảnh vẫn gửi
	*reply = inproto.Reply{PC: "MAY2", Msg: "máy in hết giấy"}
	r = intemReply(cfg, me, []string{"GRL7DDDD", "GRL7EEEE"}, now.Add(30*time.Second))
	if len(*got) != 4 || !strings.Contains(r, "hết giấy") || !strings.Contains(r, "còn 1 tem") {
		t.Errorf("%q %d", r, len(*got))
	}
	<-photos
	if r = intemReply(cfg, me, []string{"tram"}, now); !strings.Contains(r, "MAY2") || !strings.Contains(r, "hết giấy") {
		t.Error(r)
	}
	*reply = inproto.Reply{OK: true, Queued: true}
	if r = intemReply(cfg, me, []string{"tram", "thu"}, now); !strings.Contains(r, "nhìn giấy") {
		t.Error(r)
	}
	if r = intemReply(cfg, me, []string{"tram", "xoa"}, now); loadCfg().StationKey != "" || loadCfg().PrintPaper {
		t.Error(r)
	}
}

func TestStationUnsureNeedsAgain(t *testing.T) {
	defer botTestDir(t)()
	_, photos, _ := intemTestSetup(t)
	oldC, oldS := stationCall, stationScan
	defer func() { stationWG.Wait(); stationCall, stationScan = oldC, oldS }()
	prints := 0
	stationCall = func(_ string, _ inproto.Key, q inproto.Request, _ time.Duration) (inproto.Reply, error) {
		if q.Op == inproto.OpHello {
			return inproto.Reply{OK: true}, nil
		}
		prints++
		return inproto.Reply{}, inproto.ErrUnsure
	}
	sealed, _ := sealSecret("ABCDEFGHJKLM")
	cfg := Config{TelegramPersonal: "42", Session: "S", LocationID: "1", StationKey: sealed, StationAddr: "x:1", StationAuto: true}
	now := time.Now()
	intemReply(cfg, ownerAt("42"), []string{"GRL7AAAA"}, now)
	<-photos
	if r := intemReply(cfg, ownerAt("42"), []string{"GRL7AAAA"}, now.Add(10*time.Second)); prints != 1 || !strings.Contains(r, "lai") {
		t.Errorf("có thể đã in thì không tự in lại: %d %q", prints, r)
	}
	<-photos
	// không thấy trạm in
	stationCall = func(string, inproto.Key, inproto.Request, time.Duration) (inproto.Reply, error) {
		return inproto.Reply{}, errors.New("x")
	}
	stationScan = func() []string { return nil }
	if r := intemReply(cfg, ownerAt("42"), []string{"GRL7BBBB"}, now.Add(20*time.Second)); !strings.Contains(r, "không thấy trạm in") {
		t.Error(r)
	}
	<-photos
}

func TestStationArgHasCode(t *testing.T) {
	for in, want := range map[string]bool{"tram": false, "tram thu": false, "tram xoa": false, "tram ABCD-EFGH-JKLM": true, "trạm abcd": true, "GRL7AAAA": false} {
		if got := stationArgHasCode(strings.Fields(in)); got != want {
			t.Errorf("%q → %v", in, got)
		}
	}
}
