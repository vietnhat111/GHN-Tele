package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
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
	tgBase, rawQ = tg.URL, newRawQueue()
	oldSleep := stationSleep
	stationSleep = func(time.Duration) {}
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
	t.Cleanup(func() {
		stationWG.Wait()
		rawTellWG.Wait()
		tg.Close()
		tgBase, stationCall, stationScan, rawQ = oldB, oldC, oldS, oldQ
		stationSleep = oldSleep
	})
	return
}

func rawTestCfg() Config {
	sealed, _ := sealSecret("ABCDEFGHJKLM")
	return Config{TelegramToken: "T", TelegramPersonal: "42", StationKey: sealed, StationAddr: "x:1"}
}

func rawTestJob(data string, at time.Time) rawJob {
	parts, _ := inproto.RawSplit([]byte(data))
	return rawJob{gz: parts[0], size: len(data), at: at}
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
	rawQ.push(rawTestJob("A", now))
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
	rawQ.push(rawTestJob("B", now))
	if rawStep(cfg, now) != 0 {
		t.Error("phải bỏ")
	}
	rawTestTell("nhìn giấy")
	if _, ok := rawQ.first(); ok {
		t.Error("còn trong hàng → sẽ in trùng")
	}
	// lỗi trước khi in: giữ; quá hạn thì bỏ
	*fail = errors.New("x")
	rawQ.push(rawTestJob("C", now))
	if rawStep(cfg, now) != rawRetry {
		t.Error("phải giữ")
	}
	rawTestTell("chưa in được")
	rawQ.push(rawTestJob("D", now))
	rawQ.push(rawTestJob("E", now.Add(time.Minute))) // tới sau, chưa quá hạn
	rawStep(cfg, now.Add(rawKeep+time.Second))
	if l, _ := rawQ.view(now); len(l) != 1 {
		t.Error("quá hạn phải bỏ, mới tới phải giữ:", len(l))
	}
	rawTestTell("bỏ 2 lệnh")
	if len(tele) != 0 {
		t.Error("báo thừa:", <-tele)
	}
}

func TestRawQueueLimit(t *testing.T) {
	q := newRawQueue()
	now := time.Now()
	for i := 0; i < rawQueueMax; i++ {
		if !q.push(rawTestJob("x", now.Add(time.Duration(i)))) {
			t.Fatal(i)
		}
	}
	if q.push(rawTestJob("x", now)) {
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
	q := newRawQueue()
	now := time.Now()
	for _, d := range []string{"A", "B", "C"} { // cùng giờ nhận: vẫn phân biệt được
		q.push(rawTestJob(d, now))
	}
	l, _ := q.view(now)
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
	if l, _ = q.view(now); len(l) != 1 || !l[0].Busy || rawQueueKeys(l) != nil {
		t.Errorf("%+v", l)
	}
	q.done(a)
	if l, _ = q.view(now); len(l) != 0 || q.bytes != 0 {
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
	rawQ.push(rawTestJob("A", now))
	rawQ.push(rawTestJob("B", now))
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
	if l, _ := rawQ.view(now); len(l) != 2 {
		t.Fatal("người ngoài huỷ được lệnh in")
	}
	if r := intemReply(cfg, me, []string{"cho", "bo"}, now); !strings.Contains(r, "Đã huỷ 2") {
		t.Error(r)
	}
}

// Danh sách dài thật qua TCP: 150 lệnh rời và 1 lệnh 150 tem, đúng thứ tự, không thiếu, không trùng.
func TestRawLongList(t *testing.T) {
	defer botTestDir(t)()
	hello, got, _, _ := rawTestSetup(t)
	_ = saveCfg(rawTestCfg())
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	old := rawAddr
	rawAddr = ln.Addr().String()
	ln.Close()
	defer func() { rawAddr = old }()
	var up sync.WaitGroup
	stop := make(chan struct{})
	up.Add(1)
	go func() { defer up.Done(); _ = rawAccept() }()
	send := func(data []byte) {
		t.Helper()
		var c net.Conn
		for i := 0; i < 50; i++ {
			if c, err = net.Dial("tcp4", rawAddr); err == nil {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		if err != nil {
			t.Fatal(err)
		}
		if _, err := c.Write(data); err != nil {
			t.Fatal(err)
		}
		c.Close()
	}
	const n = 150
	label := func(i int) []byte { // 640×640 điểm + phần đầu, khó nén vừa phải
		b := bytes.Repeat([]byte{byte(i), 0xff, 0, byte(i * 7)}, 640*640/8/4)
		return append([]byte(fmt.Sprintf("TEM %03d;", i)), b...)
	}
	for i := 0; i < n; i++ {
		send(label(i))
	}
	var all []byte
	for i := 0; i < n; i++ {
		all = append(all, label(i)...)
	}
	send(all)
	for i := 0; ; i++ {
		if l, _ := rawQ.view(time.Now()); len(l) == n+1 {
			break
		} else if i > 500 {
			t.Fatal("nhận thiếu:", len(l))
		}
		time.Sleep(10 * time.Millisecond)
	}
	if ok, left, first := rawQ.pause(); ok || left < n+1 || !first {
		t.Error("còn tem thì chưa được cập nhật:", ok, left, first)
	}
	up.Add(1)
	go func() { defer up.Done(); rawWork(stop) }()
	for i := 0; ; i++ {
		if ok, _, _ := rawQ.pause(); ok {
			break
		} else if i > 1000 {
			t.Fatal("in không hết")
		}
		time.Sleep(10 * time.Millisecond)
	}
	close(stop)
	up.Wait() // pause đã đóng cổng nên rawAccept cũng phải dừng
	if len(*got) != n+1 || (*got)[n] != string(all) {
		t.Fatal(len(*got))
	}
	for i := 0; i < n; i++ {
		if (*got)[i] != string(label(i)) {
			t.Fatalf("tem %d sai hoặc sai thứ tự", i)
		}
	}
	if rawQ.enter() {
		t.Error("đang cập nhật mà vẫn nhận")
	}
	if rawQ.resume(); !rawQ.enter() {
		t.Error("cập nhật hỏng thì phải nhận lại")
	}
	_ = hello
}

func TestRawTooBig(t *testing.T) {
	a, b := net.Pipe()
	res := make(chan error, 1)
	go func() { _, _, err := rawTake(b); res <- err }()
	chunk := make([]byte, 1<<20)
	for i := 0; i < inproto.RawMax>>20+2; i++ {
		if _, err := a.Write(chunk); err != nil {
			t.Fatal("phải đọc cho hết, không đóng ngang:", err)
		}
	}
	a.Close()
	if err := <-res; !errors.Is(err, inproto.ErrRawBig) {
		t.Error(err)
	}
}

func TestRawCrash(t *testing.T) {
	q := newRawQueue()
	q.push(rawTestJob("A", time.Now()))
	if q.crashed() {
		t.Error("chưa gửi thì giữ lại")
	}
	j, _ := q.first()
	q.start(j)
	if !q.crashed() {
		t.Error("đang gửi mà hỏng thì bỏ, khỏi in trùng")
	}
	if _, ok := q.first(); ok {
		t.Error("còn")
	}
}

func TestRawQueueTextLong(t *testing.T) {
	now := time.Now()
	l := make([]rawView, 300)
	if s := rawQueueText(l, "", now); !strings.Contains(s, "300 lệnh") || !strings.Contains(s, "290 lệnh nữa") || len(s) > 3000 {
		t.Error(len(s))
	}
}

// Chạy tay: TRAM_ADDR = trạm in thật (mã ABCDEFGHJKLM). Đo 150 lệnh rời + 1 lệnh 150 tem.
func TestRawStation(t *testing.T) {
	addr := os.Getenv("TRAM_ADDR")
	if addr == "" {
		t.Skip("không có TRAM_ADDR")
	}
	defer botTestDir(t)()
	old := rawQ
	defer func() { rawQ = old }()
	rawQ = newRawQueue()
	cfg := rawTestCfg()
	cfg.TelegramPersonal, cfg.StationAddr = "", addr
	_ = saveCfg(cfg)
	body := bytes.Repeat([]byte{1, 0xff, 0, 7}, 640*640/8/4)
	var all []byte
	for i := 0; i < 150; i++ {
		one := append([]byte(fmt.Sprintf("TEM %03d;", i)), body...)
		rawQ.push(rawTestJob(string(one), time.Now()))
		all = append(all, one...)
	}
	rawQ.push(rawTestJob(string(all), time.Now()))
	begin := time.Now()
	for {
		switch w := rawStep(cfg, time.Now()); w {
		case 0:
			continue
		case rawIdleWait:
			t.Logf("xong sau %v", time.Since(begin))
			return
		default:
			t.Fatal("kẹt")
		}
	}
}
