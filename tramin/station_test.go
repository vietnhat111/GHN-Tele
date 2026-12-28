package main

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"ghn-tele/inproto"
	"ghn-tele/stationpkg"
	"ghn-tele/winkit"
)

type fakeMachine struct {
	trouble string
	err     error
	titles  []string
	saved   settings
	exe     string
	tune    inproto.Tune
	raw     string
	notices []inproto.Notice
	instErr error
	pack    string
	imgs    []image.Image
	ctl     []string
	ctlErr  error
}

func (f *fakeMachine) PC() string                           { return "MAY2" }
func (f *fakeMachine) Printers() ([]winkit.Printer, error)  { return nil, nil }
func (f *fakeMachine) Trouble(string) string                { return f.trouble }
func (f *fakeMachine) SaveNotices(l []inproto.Notice) error { f.notices = l; return nil }
func (f *fakeMachine) Probe(string) *inproto.DriverInfo {
	return &inproto.DriverInfo{Name: "HPRT LPQ80"}
}
func (f *fakeMachine) Driver(string) string { return "HPRT LPQ80" }
func (f *fakeMachine) Mode(string) ([]byte, inproto.Area, error) {
	if f.pack == "" {
		return nil, inproto.Area{}, errors.New("không đọc được")
	}
	return []byte("cài đặt"), inproto.Area{W: 800, H: 825}, nil
}
func (f *fakeMachine) PackDriver(string) (string, error) {
	if f.pack == "" {
		return "", errors.New("không thấy")
	}
	return f.pack, nil
}
func (f *fakeMachine) Raw(_, title string, data []byte) error {
	f.titles, f.raw = append(f.titles, title), string(data)
	return f.err
}
func (f *fakeMachine) Control(_ string, id uint32, cmd uintptr) error {
	f.ctl = append(f.ctl, fmt.Sprint(id, ":", cmd))
	return f.ctlErr
}
func (f *fakeMachine) Who() string           { return "kho" }
func (f *fakeMachine) Save(s settings) error { f.saved = s; return nil }
func (f *fakeMachine) Print(_, title string, img image.Image, t inproto.Tune) error {
	f.imgs = append(f.imgs, img)
	f.tune = t
	f.titles = append(f.titles, title)
	return f.err
}

func (f *fakeMachine) Install(exe []byte, _ string) error {
	if f.instErr == nil {
		f.exe = string(exe)
	}
	return f.instErr
}

func TestUpgrade(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(nil)
	pack := func(ver, exe string) inproto.Request {
		p, err := stationpkg.Make(priv, ver, []byte(exe))
		if err != nil {
			t.Fatal(err)
		}
		return inproto.Request{Op: inproto.OpNew, Ver: p.Version, Sig: p.Sig, Gz: p.Gz}
	}
	m := &fakeMachine{}
	s := newStation(m, settings{Printer: "XP", Code: "ABCDEFGHJKLM", Paired: true}, func(kind, string, string) {})
	restarted := make(chan bool, 9)
	s.restart = func() { restarted <- true }
	if r := s.handle(pack("9.0.0", "lạ")); r.OK || m.exe != "" {
		t.Error("ký bằng khoá khác phải bị từ chối")
	}
	s.pubKey = base64.StdEncoding.EncodeToString(pub)
	if r := s.handle(pack("1.0.0", "cũ")); r.OK || m.exe != "" {
		t.Error("không cho lùi bản")
	}
	m.instErr = errors.New("chạy thử hỏng")
	if r := s.handle(pack("9.0.0", "mới")); r.OK || r.Msg != "chạy thử hỏng" {
		t.Errorf("%+v", r)
	}
	if r := s.handle(inproto.Request{Op: inproto.OpTest}); !r.OK {
		t.Error("cài hỏng thì vẫn in được bằng bản cũ")
	}
	m.instErr = nil
	if r := s.handle(pack("9.0.0", "mới")); !r.OK || r.Ver != version || m.exe != "mới" {
		t.Fatalf("%+v %q", r, m.exe)
	}
	<-restarted
	n := len(m.titles)
	if r := s.handle(inproto.Request{Op: inproto.OpTest}); r.OK || r.Msg != msgUpgrading || len(m.titles) != n {
		t.Error("đang đổi bản thì không nhận in")
	}
	s.stay() // bản mới không lên được
	if r := s.handle(inproto.Request{Op: inproto.OpTest}); !r.OK {
		t.Errorf("%+v", r)
	}
	if r := s.handle(pack("9.0.0", "mới")); r.OK {
		t.Error("bản đã hỏng thì không thử lại mãi")
	}
}

func onePNG() []byte {
	var b bytes.Buffer
	_ = png.Encode(&b, testLabel())
	return b.Bytes()
}

func TestStationOverHTTP(t *testing.T) {
	m := &fakeMachine{}
	s := newStation(m, settings{Printer: "XP", Code: "ABCD-EFGH-JKLM"}, func(kind, string, string) {})
	srv := httptest.NewServer(&s.srv)
	defer srv.Close()
	addr := strings.TrimPrefix(srv.URL, "http://")
	k := inproto.NewKey("ABCD-EFGH-JKLM")
	call := func(q inproto.Request) inproto.Reply {
		t.Helper()
		r, err := inproto.Call(addr, k, q, 5*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	if r := call(inproto.Request{Op: inproto.OpHello}); !r.OK || r.PC != "MAY2" || r.Printer != "XP" || !m.saved.Paired {
		t.Errorf("%+v %+v", r, m.saved)
	}
	if r := call(inproto.Request{Op: inproto.OpPrint, Label: "GRL7TST3", PNG: onePNG()}); !r.OK || r.Queued || m.titles[0] != "Tem GRL7TST3" {
		t.Errorf("%+v %v", r, m.titles)
	}
	if r := call(inproto.Request{Op: inproto.OpPrint, PNG: []byte("x")}); r.OK || len(m.titles) != 1 {
		t.Errorf("ảnh hỏng: %+v", r)
	}
	m.err = errQueued
	if r := call(inproto.Request{Op: inproto.OpTest}); !r.OK || !r.Queued {
		t.Errorf("%+v", r)
	}
	m.err = errors.New("kẹt")
	if r := call(inproto.Request{Op: inproto.OpTest}); r.OK || r.Msg != "kẹt" {
		t.Errorf("%+v", r)
	}
	m.trouble = "máy in hết giấy"
	n := len(m.titles)
	if r := call(inproto.Request{Op: inproto.OpTest}); r.OK || r.Msg != "máy in hết giấy" || len(m.titles) != n {
		t.Errorf("hết giấy thì không gửi vào hàng đợi: %+v", r)
	}
	// đổi mã → bot cũ hết quyền
	if _, err := s.renew(); err != nil || m.saved.Paired {
		t.Error("đổi mã", err)
	}
	if _, err := inproto.Call(addr, k, inproto.Request{Op: inproto.OpHello}, time.Second); err != inproto.ErrKey {
		t.Error(err)
	}
}

func TestFit(t *testing.T) {
	// máy in 203 dpi, giấy 80×80: đầu in 576 điểm
	if w, h := fit(1400, 1400, page{576, 640, 203, 203}); w != 576 && w != 575 || h != w {
		t.Error(w, h)
	}
	// máy in A4: vẫn chỉ in khổ 80 mm
	if w, h := fit(1000, 500, page{4700, 6800, 600, 600}); w < 1885 || w > 1890 || h != w/2 && h != w/2+1 {
		t.Error(w, h)
	}
	if w, _ := fit(0, 5, page{1, 1, 1, 1}); w != 0 {
		t.Error("ảnh rỗng")
	}
}

func TestBlackWhite(t *testing.T) {
	img := image.NewGray(image.Rect(0, 0, 40, 20))
	for y := 0; y < 20; y++ {
		for x := 20; x < 40; x++ {
			img.SetGray(x, y, color.Gray{Y: 255})
		}
	}
	for _, size := range [][2]int{{10, 5}, {80, 40}, {13, 7}} {
		w, h := size[0], size[1]
		ink := blackWhite(img, w, h, inkLevel)
		if !ink[0] || ink[w-1] || !ink[(h-1)*w] || ink[h*w-1] {
			t.Error("trái đen, phải trắng", size)
		}
	}
	d := dib24([]bool{true, false, false, true, true, true}, 3, 2) // hàng dưới (đen hết) nằm trước
	if len(d) != 24 || d[0] != 0 || d[12] != 0 || d[15] != 255 {
		t.Error(d)
	}
}

func TestAutoPick(t *testing.T) {
	hp, xp, pdf := winkit.Printer{Name: "HP LaserJet"}, winkit.Printer{Name: "XP-365B"}, winkit.Printer{Name: "Microsoft Print to PDF"}
	if n, ok := autoPick([]winkit.Printer{pdf, hp, xp}); !ok || n != "XP-365B" {
		t.Error(n, ok)
	}
	if n, ok := autoPick([]winkit.Printer{pdf, hp}); !ok || n != "HP LaserJet" {
		t.Error(n, ok)
	}
	if _, ok := autoPick([]winkit.Printer{hp, {Name: "Canon"}}); ok {
		t.Error("không chắc thì để người chọn")
	}
	if _, ok := autoPick([]winkit.Printer{pdf}); ok {
		t.Error("chỉ có máy in ảo")
	}
}

func TestStates(t *testing.T) {
	if printerTrouble(0, 0) != "" || printerTrouble(prnPaperOut, 0) != "máy in hết giấy" || printerTrouble(0, attrWorkOffline) == "" {
		t.Error("printerTrouble")
	}
	if d, e := jobState(0x10); d || e != "" { // đang in
		t.Error(d, e)
	}
	if d, _ := jobState(jobPrinted); !d {
		t.Error("in xong")
	}
	if d, e := jobState(jobError | jobPaperOut); d || e != "máy in hết giấy" {
		t.Error(d, e)
	}
}

func TestFirewallScript(t *testing.T) {
	s := scriptOpen(`C:\Kho 'A'\tram-in.exe`)
	if !strings.Contains(s, "-RemoteAddress LocalSubnet") || !strings.Contains(s, "''A''") || !strings.Contains(s, inproto.Port) {
		t.Error(s)
	}
}

func TestRender(t *testing.T) {
	img := image.NewGray(image.Rect(0, 0, 100, 100)) // đen hết
	p := page{800, 800, 254, 254}                    // 1 mm = 10 điểm
	at := func(tn inproto.Tune, x, y int) bool { ink, w, _ := render(img, p, tn); return ink[y*w+x] }
	if _, w, h := render(img, p, inproto.Tune{}); w < 799 || h != w {
		t.Fatal(w, h)
	}
	if at(inproto.Tune{DX: 20}, 19, 400) || !at(inproto.Tune{DX: 20}, 21, 400) { // phải 2 mm
		t.Error("dịch ngang")
	}
	if !at(inproto.Tune{DY: -30}, 400, 760) || at(inproto.Tune{DY: -30}, 400, 772) { // lên 3 mm
		t.Error("dịch dọc")
	}
	if at(inproto.Tune{Zoom: 80}, 75, 400) || !at(inproto.Tune{Zoom: 80}, 85, 400) {
		t.Error("thu nhỏ giữa khung")
	}
	render(img, p, inproto.Tune{DX: 99999, DY: -99999, Zoom: 5, Ink: 99}) // số lạ không được sập
	for i := range img.Pix {
		img.Pix[i] = 180 // xám nhạt
	}
	if at(inproto.Tune{}, 400, 400) || !at(inproto.Tune{Ink: 2}, 400, 400) {
		t.Error("đậm lên thì chữ xám phải ra mực")
	}
}

func TestTunePassedToPrinter(t *testing.T) {
	m := &fakeMachine{}
	s := newStation(m, settings{Printer: "XP", Paired: true}, func(kind, string, string) {})
	s.handle(inproto.Request{Op: inproto.OpPrint, PNG: onePNG(), Tune: inproto.Tune{DX: 5, Ink: 1}})
	if m.tune.DX != 5 || m.tune.Ink != 1 {
		t.Error(m.tune)
	}
}

func TestNoPrinterChosen(t *testing.T) {
	m := &fakeMachine{}
	s := newStation(m, settings{Paired: true}, func(kind, string, string) {})
	if r := s.handle(inproto.Request{Op: inproto.OpHello}); r.OK || r.Msg != msgNoPrinter {
		t.Errorf("%+v", r)
	}
	if r := s.handle(inproto.Request{Op: inproto.OpTest}); r.OK || len(m.titles) != 0 {
		t.Errorf("%+v", r)
	}
}

func TestTurn(t *testing.T) {
	img := image.NewGray(image.Rect(5, 5, 8, 7)) // 3×2, gốc lệch
	img.SetGray(5, 5, color.Gray{Y: 200})        // góc trên trái
	for n, want := range map[int]image.Point{0: {5, 5}, 1: {1, 0}, 2: {2, 1}, 3: {0, 2}, -1: {0, 2}, 5: {1, 0}} {
		r := turn(img, n)
		if g := r.At(want.X, want.Y).(color.Gray).Y; g != 200 {
			t.Errorf("xoay %d: %v", n, g)
		}
		if b := r.Bounds(); n%2 != 0 && (b.Dx() != 2 || b.Dy() != 3) {
			t.Error("cỡ sau khi xoay", b)
		}
	}
}

func TestTestPage(t *testing.T) {
	if b := testLabel().Bounds(); b.Dx() != b.Dy() || b.Dx() < 1000 {
		t.Error(b)
	}
	ink, w, h := render(testLabel(), page{640, 640, 203, 203}, inproto.Tune{Rot: 1})
	top, right := 0, 0
	for i := 0; i < w; i++ {
		if ink[10*w+i] {
			top++
		}
		if ink[(h/2)*w+w-10] && ink[i*w+w-10] {
			right++
		}
	}
	if right < w*9/10 || top > w/2 {
		t.Error("xoay 90° thì vạch đen trên cùng phải sang mép phải", top, right)
	}
}

func TestRawPrint(t *testing.T) {
	m := &fakeMachine{}
	s := newStation(m, settings{Printer: "XP", Paired: true}, func(kind, string, string) {})
	send := func(data string) (r inproto.Reply) {
		parts, _ := inproto.RawSplit([]byte(data))
		for i, p := range parts {
			r = s.handle(inproto.Request{Op: inproto.OpRaw, Job: "j", Part: i, Last: i == len(parts)-1, Gz: p})
		}
		return
	}
	if r := s.handle(inproto.Request{Op: inproto.OpHello}); r.Driver != "HPRT LPQ80" {
		t.Errorf("%+v", r)
	}
	if r := send("SIZE 80 mm\x00\xffPRINT 1"); !r.OK || m.raw != "SIZE 80 mm\x00\xffPRINT 1" || m.titles[0] != rawTitle {
		t.Errorf("phải nguyên vẹn từng byte: %+v %q", r, m.raw)
	}
	m.err = errQueued
	if r := send("x"); !r.OK || !r.Queued {
		t.Errorf("%+v", r)
	}
	m.err = fmt.Errorf("%w (dây lỏng)", errPartial)
	if r := send("x"); r.OK || !r.Queued {
		t.Errorf("in dở thì phải báo có thể đã ra giấy: %+v", r)
	}
	m.trouble, m.titles = "máy in hết giấy", nil
	if r := send("x"); r.OK || r.Queued || len(m.titles) != 0 {
		t.Errorf("%+v", r)
	}
	if r := s.handle(inproto.Request{Op: inproto.OpRaw, Job: "k", Part: 2, Last: true}); r.OK || r.Queued {
		t.Errorf("%+v", r)
	}
}
