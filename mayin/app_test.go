package main

import (
	"bufio"
	"bytes"
	"errors"
	"net"
	"strings"
	"testing"
)

type fake struct {
	ps       []printer
	public   bool
	admin    []string
	adminErr error
	hosts    []string
	shares   map[string][]string
	locked   map[string]bool
	connect  []uint32 // kết quả lần lượt
	paths    []string
	def      string
	logins   int
	tested   string
}

func (f *fake) HostName() string             { return "KHO" }
func (f *fake) IPs() []string                { return []string{"192.168.1.5"} }
func (f *fake) Printers() ([]printer, error) { return f.ps, nil }
func (f *fake) Drivers() ([]string, error)   { return []string{"Xprinter XP-365B"}, nil }
func (f *fake) PublicNetwork() bool          { return f.public }
func (f *fake) Admin(s string) error         { f.admin = append(f.admin, s); return f.adminErr }
func (f *fake) Scan() []string               { return f.hosts }
func (f *fake) Shares(h string) ([]string, uint32) {
	if f.locked[h] {
		return nil, errAccess
	}
	if s, ok := f.shares[h]; ok {
		return s, 0
	}
	return nil, errBadPath
}
func (f *fake) Connect(p string) uint32 {
	f.paths = append(f.paths, p)
	c := f.connect[0]
	f.connect = f.connect[1:]
	return c
}
func (f *fake) SetDefault(n string) error { f.def = n; return nil }
func (f *fake) Login(h string)            { f.logins++; delete(f.locked, h) }
func (f *fake) TestPage(n string) error   { f.tested = n; return nil }
func (f *fake) Preferences(string) error  { return nil }

func play(f *fake, keys ...string) string {
	var out bytes.Buffer
	(&app{in: bufio.NewReader(strings.NewReader(strings.Join(keys, "\n") + "\n")), out: &out, sys: f}).run()
	return out.String()
}

var usb = printer{Name: "XP-365B", Driver: "Xprinter XP-365B", Port: "USB001"}

func TestShare(t *testing.T) {
	f := &fake{ps: []printer{{Name: "Microsoft Print to PDF"}, usb}, public: true}
	out := play(f, "1", "1", "tem kho", "c", "c", "0")
	if len(f.admin) != 1 || !strings.Contains(f.admin[0], "-NetworkCategory Private") ||
		!strings.Contains(f.admin[0], "'XP-365B' -Shared $true -ShareName 'TEMKHO'") {
		t.Fatalf("%q", f.admin)
	}
	if !strings.Contains(out, `\\192.168.1.5\TEMKHO`) || strings.Contains(out, "PDF") {
		t.Error(out)
	}
}

func TestShareRefusals(t *testing.T) {
	f := &fake{ps: []printer{usb}, public: true}
	play(f, "1", "1", "", "", "0") // không xác nhận mạng tin cậy
	play(f, "1", "1", "", "c", "", "0")
	if len(f.admin) != 0 {
		t.Error("chưa xác nhận mà đã đổi cài đặt")
	}
	f = &fake{ps: []printer{usb}, adminErr: errors.New("từ chối")}
	if out := play(f, "1", "1", "", "c", "0"); !strings.Contains(out, "CHƯA ĐƯỢC") || strings.Contains(out, "XONG") {
		t.Error(out)
	}
}

func TestFindInstall(t *testing.T) {
	f := &fake{hosts: []string{"192.168.1.20"}, shares: map[string][]string{"192.168.1.20": {"TEM"}}, connect: []uint32{0}}
	play(f, "2", "1", "c", "", "c", "0")
	if p := `\\192.168.1.20\TEM`; f.paths[0] != p || f.def != p || f.tested != p {
		t.Errorf("%+v", f)
	}
}

func TestFindLogin(t *testing.T) {
	f := &fake{hosts: []string{"192.168.1.20"}, locked: map[string]bool{"192.168.1.20": true},
		shares: map[string][]string{"192.168.1.20": {"TEM"}}, connect: []uint32{0}}
	out := play(f, "2", "192.168.1.20", "", "1", "c", "", "", "0")
	if f.logins != 1 || f.def == "" || !strings.Contains(out, "cần đăng nhập") {
		t.Errorf("%+v\n%s", f, out)
	}
}

func TestLocalPortFallback(t *testing.T) {
	f := &fake{hosts: []string{"h"}, shares: map[string][]string{"h": {"TEM"}}, connect: []uint32{errRPCPrivacy}}
	play(f, "2", "1", "c", "1", "c", "", "", "0")
	if len(f.admin) != 1 || !strings.Contains(f.admin[0], `'\\h\TEM'`) || f.def != "TEM (h)" {
		t.Errorf("%+v", f)
	}
	f = &fake{hosts: []string{"h"}, shares: map[string][]string{"h": {"TEM"}}, connect: []uint32{errBadPath}}
	if out := play(f, "2", "1", "0"); strings.Contains(out, "ĐÃ CÀI") || f.def != "" {
		t.Error(out)
	}
}

func TestNotFoundAndEOF(t *testing.T) {
	if out := play(&fake{}, "2", "10.0.0.9", "0"); !strings.Contains(out, "Không tới được") {
		t.Error(out)
	}
	play(&fake{}, "2", "a;b") // hết đầu vào thì thoát, không lặp mãi
}

func TestCore(t *testing.T) {
	own := []net.IP{net.ParseIP("192.168.1.5"), net.ParseIP("8.8.8.8")}
	if n := scanTargets(own); len(n) != 253 {
		t.Error(len(n))
	}
	if got := psQuote("a'b’c\n"); got != "'a''b’’c'" {
		t.Error(got)
	}
	if cleanShare(" tem-80 x ") != "TEM80X" || cleanShare("—") != "" {
		t.Error("cleanShare")
	}
	if validHost("a b") || validHost(`a\b`) || !validHost("MAY-IN.local") {
		t.Error("validHost")
	}
	ps := parsePrinters("A\tD\tUSB001\tTEM\t1\t0\t1\r\nhỏng\r\n")
	if len(ps) != 1 || !ps[0].Shared || ps[0].Default || !ps[0].Offline {
		t.Errorf("%+v", ps)
	}
	if !hasPublic("Kho\tPublic\r\n") || hasPublic("Kho\tPrivate\r\n") {
		t.Error("hasPublic")
	}
	if !strings.Contains(explain(errRPCPrivacy), "0x0000011b") {
		t.Error(explain(errRPCPrivacy))
	}
}

func TestScanOpen(t *testing.T) {
	got := scanOpen(scanTargets([]net.IP{net.ParseIP("10.0.0.1")}), func(h string) bool { return h == "10.0.0.7" || h == "10.0.0.3" })
	if strings.Join(got, ",") != "10.0.0.3,10.0.0.7" {
		t.Error(got)
	}
}
