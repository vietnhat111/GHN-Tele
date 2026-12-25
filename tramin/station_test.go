package main

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"errors"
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
	instErr error
}

func (f *fakeMachine) PC() string                          { return "MAY2" }
func (f *fakeMachine) Printers() ([]winkit.Printer, error) { return nil, nil }
func (f *fakeMachine) Trouble(string) string               { return f.trouble }
func (f *fakeMachine) Save(s settings) error               { f.saved = s; return nil }
func (f *fakeMachine) Print(_, title string, _ image.Image) error {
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
	s := newStation(m, settings{Printer: "XP", Code: "ABCDEFGHJKLM", Paired: true}, func(string, ...interface{}) {})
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
	s := newStation(m, settings{Printer: "XP", Code: "ABCD-EFGH-JKLM"}, func(string, ...interface{}) {})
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
	if r := call(inproto.Request{Op: inproto.OpPrint, Label: "GRL7EUWE", PNG: onePNG()}); !r.OK || r.Queued || m.titles[0] != "Tem GRL7EUWE" {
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
		ink := blackWhite(img, w, h)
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
