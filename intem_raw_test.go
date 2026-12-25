package main

import (
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"ghn-tele/inproto"
)

// rawTestSetup: trạm in giả đổi được tình trạng; tin Telegram gom vào kênh.
func rawTestSetup(t *testing.T) (hello *inproto.Reply, got *[]string, fail *error, tele chan string) {
	t.Helper()
	tele = make(chan string, 20)
	tg := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		tele <- string(b)
		_, _ = w.Write([]byte(`{"ok":true,"result":{}}`))
	}))
	hello, got, fail = &inproto.Reply{OK: true, Ver: rawMinVer, PC: "MAY2", Driver: "HPRT LPQ80"}, &[]string{}, new(error)
	oldB, oldC, oldS, oldQ := tgBase, stationCall, stationScan, rawQ
	tgBase, rawQ = tg.URL, &rawQueue{wake: make(chan struct{}, 1)}
	stationScan = func() []string { return nil }
	var j inproto.RawJoin
	stationCall = func(_ string, _ inproto.Key, q inproto.Request, _ time.Duration) (inproto.Reply, error) {
		if q.Op != inproto.OpRaw {
			return *hello, nil
		}
		if *fail != nil {
			return inproto.Reply{}, *fail
		}
		data, done, err := j.Add(q.Job, q.Part, q.Last, q.Gz)
		if err != nil {
			t.Error(err)
		}
		if done {
			*got = append(*got, string(data))
		}
		return inproto.Reply{OK: true}, nil
	}
	t.Cleanup(func() { stationWG.Wait(); tg.Close(); tgBase, stationCall, stationScan, rawQ = oldB, oldC, oldS, oldQ })
	return
}

func rawTestCfg() Config {
	sealed, _ := sealSecret("ABCDEFGHJKLM")
	return Config{TelegramToken: "T", TelegramPersonal: "42", StationKey: sealed, StationAddr: "x:1"}
}

func TestRawServe(t *testing.T) {
	defer botTestDir(t)()
	_, got, _, _ := rawTestSetup(t)
	cfg := rawTestCfg()
	_ = saveCfg(cfg)
	dial := func(send string) string {
		a, b := net.Pipe()
		done := make(chan struct{})
		go func() { rawServe(b, time.Now()); close(done) }()
		_, _ = io.WriteString(a, send)
		var out []byte
		if send == inproto.RawAsk {
			out, _ = io.ReadAll(a)
		}
		a.Close()
		<-done
		return string(out)
	}
	var info inproto.RawInfo
	if err := json.Unmarshal([]byte(dial(inproto.RawAsk)), &info); err != nil || !info.OK || info.Driver != "HPRT LPQ80" || info.PC != "MAY2" {
		t.Errorf("%+v %v", info, err)
	}
	dial("") // Windows dò cổng rồi đóng: không tính là lệnh in
	dial("TEM 1\x00\xff")
	dial("TEM 2")
	for rawStep(cfg, time.Now()) == 0 {
	}
	if len(*got) != 2 || (*got)[0] != "TEM 1\x00\xff" || (*got)[1] != "TEM 2" {
		t.Errorf("%q", *got)
	}
}

func TestRawHold(t *testing.T) {
	defer botTestDir(t)()
	hello, got, fail, tele := rawTestSetup(t)
	cfg, now := rawTestCfg(), time.Now()
	rawTestTell := func(want string) {
		t.Helper()
		select {
		case s := <-tele:
			if !strings.Contains(s, want) {
				t.Errorf("cần %q: %s", want, s)
			}
		case <-time.After(3 * time.Second):
			t.Errorf("không báo %q", want)
		}
	}
	_ = saveCfg(cfg)
	// hết giấy: giữ lại, báo đúng 1 lần
	hello.OK, hello.Msg = false, "máy in hết giấy"
	rawQ.push(rawJob{data: []byte("A"), at: now})
	for i := 0; i < 3; i++ {
		if rawStep(cfg, now) != rawRetry {
			t.Fatal("phải đợi")
		}
	}
	rawTestTell("hết giấy")
	// có giấy lại: tự in, báo lại
	hello.OK = true
	if rawStep(cfg, now); len(*got) != 1 {
		t.Errorf("%q", *got)
	}
	rawTestTell("in tiếp")
	// mất liên lạc sau khi gửi khúc cuối: có thể đã in → không gửi lại
	*fail = inproto.ErrUnsure
	rawQ.push(rawJob{data: []byte("B"), at: now})
	if rawStep(cfg, now) != 0 {
		t.Error("phải bỏ")
	}
	rawTestTell("nhìn giấy")
	if _, ok := rawQ.first(); ok {
		t.Error("còn trong hàng → sẽ in trùng")
	}
	// lỗi trước khi in: giữ; quá hạn thì bỏ
	*fail = errors.New("x")
	rawQ.push(rawJob{data: []byte("C"), at: now})
	if rawStep(cfg, now) != rawRetry {
		t.Error("phải giữ")
	}
	rawTestTell("chưa in được")
	if rawStep(cfg, now.Add(rawKeep+time.Second)) != 0 {
		t.Error("quá hạn phải bỏ")
	}
	rawTestTell("bỏ 1 lệnh")
	if len(tele) != 0 {
		t.Error("báo thừa:", <-tele)
	}
}

func TestRawQueueLimit(t *testing.T) {
	q := &rawQueue{wake: make(chan struct{}, 1)}
	now := time.Now()
	for i := 0; i < rawQueueMax; i++ {
		if !q.push(rawJob{data: []byte("x"), at: now.Add(time.Duration(i))}) {
			t.Fatal(i)
		}
	}
	if q.push(rawJob{data: []byte("x"), at: now}) {
		t.Error("đầy phải từ chối")
	}
	j, _ := q.first()
	if n, left := q.cancel(0); n != rawQueueMax || left {
		t.Error(n, left)
	}
	if q.start(j) {
		t.Error("đã huỷ thì không được in")
	}
	if q.bytes != 0 {
		t.Error(q.bytes)
	}
}

func TestRawCancel(t *testing.T) {
	q := &rawQueue{wake: make(chan struct{}, 1)}
	now := time.Now()
	for _, d := range []string{"A", "B", "C"} { // cùng giờ nhận: vẫn phân biệt được
		q.push(rawJob{data: []byte(d), at: now})
	}
	l, _ := q.view()
	if n, _ := q.cancel(l[1].ID); n != 1 {
		t.Fatal(n)
	}
	a, _ := q.first()
	if !q.start(a) {
		t.Fatal("start")
	}
	if n, left := q.cancel(a.id); n != 0 || !left {
		t.Error("đang gửi thì không huỷ:", n, left)
	}
	if n, left := q.cancel(0); n != 1 || !left {
		t.Error(n, left)
	}
	if l, _ = q.view(); len(l) != 1 || !l[0].Busy || rawQueueKeys(l) != nil {
		t.Errorf("%+v", l)
	}
	q.done(a, false, "")
	if l, _ = q.view(); len(l) != 0 || q.bytes != 0 {
		t.Errorf("%+v %d", l, q.bytes)
	}
}

func TestRawCommand(t *testing.T) {
	defer botTestDir(t)()
	hello, _, _, tele := rawTestSetup(t)
	cfg, now := rawTestCfg(), time.Now()
	_ = saveCfg(cfg)
	me := ownerAt("42")
	if r := intemReply(cfg, me, []string{"cho"}, now); !strings.Contains(r, "Không có lệnh") {
		t.Error(r)
	}
	hello.OK, hello.Msg = false, "máy in hết giấy"
	rawQ.push(rawJob{data: []byte("A"), at: now})
	rawQ.push(rawJob{data: []byte("B"), at: now})
	rawStep(cfg, now)
	<-tele
	if r := intemReply(cfg, me, []string{"chờ"}, now); r != "" {
		t.Error(r)
	}
	if s := <-tele; !strings.Contains(s, "2 lệnh in") || !strings.Contains(s, "hết giấy") || !strings.Contains(s, "raw:2") || !strings.Contains(s, "raw:bo") {
		t.Error(s)
	}
	// nhóm: người khác không xem, không huỷ được
	if r := intemReply(cfg, intemWho{chat: chatTarget{chat: "-100"}, inTeam: true}, []string{"cho", "bo"}, now); strings.Contains(r, "huỷ") {
		t.Error(r)
	}
	if l, _ := rawQ.view(); len(l) != 2 {
		t.Fatal("người ngoài huỷ được lệnh in")
	}
	if r := intemReply(cfg, me, []string{"cho", "bo"}, now); !strings.Contains(r, "Đã huỷ 2") {
		t.Error(r)
	}
}
