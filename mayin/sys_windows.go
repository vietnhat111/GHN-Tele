package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"unsafe"

	"ghn-tele/lan"
	"ghn-tele/winkit"
)

const (
	smbPort        = "445"
	shareTypeMask  = 0xff
	shareTypePrint = 1
	maxPreferred   = 0xffffffff
)

var (
	netapi32       = syscall.NewLazyDLL("netapi32.dll")
	winspool       = syscall.NewLazyDLL("winspool.drv")
	pShareEnum     = netapi32.NewProc("NetShareEnum")
	pBufferFree    = netapi32.NewProc("NetApiBufferFree")
	pAddConn       = winspool.NewProc("AddPrinterConnectionW")
	pSetDefPrinter = winspool.NewProc("SetDefaultPrinterW")
)

type winSystem struct{}

func newSystem() system {
	winkit.ConsoleUTF8()
	return winSystem{}
}

func (winSystem) HostName() string { h, _ := os.Hostname(); return h }

func (winSystem) IPs() []string {
	var out []string
	for _, ip := range lan.OwnIPs() {
		out = append(out, ip.String())
	}
	return out
}

func (winSystem) Printers() ([]winkit.Printer, error) {
	return winkit.Printers()
}

func (winSystem) Drivers() ([]string, error) {
	out, err := winkit.RunPS(psDrivers)
	return winkit.Lines(out), err
}

func (winSystem) PublicNetwork() bool {
	out, _ := winkit.RunPS(psNetworks)
	return hasPublic(out)
}

func (winSystem) Admin(script string) error { return winkit.Admin(script) }

func (winSystem) Scan() []string {
	own := map[string]bool{}
	for _, ip := range lan.OwnIPs() {
		own[ip.String()] = true
	}
	return lan.Find(lan.Targets(lan.OwnIPs()), func(h string) bool { return !own[h] && lan.Open(h, smbPort) })
}

type shareInfo1 struct {
	Name   *uint16
	Type   uint32
	Remark *uint16
}

func (winSystem) Shares(host string) ([]string, uint32) {
	server, err := syscall.UTF16PtrFromString(`\\` + host)
	if err != nil {
		return nil, errBadPath
	}
	var (
		buf                 *shareInfo1
		read, total, resume uint32
	)
	r, _, _ := pShareEnum.Call(uintptr(unsafe.Pointer(server)), 1, uintptr(unsafe.Pointer(&buf)), maxPreferred,
		uintptr(unsafe.Pointer(&read)), uintptr(unsafe.Pointer(&total)), uintptr(unsafe.Pointer(&resume)))
	if buf != nil {
		defer pBufferFree.Call(uintptr(unsafe.Pointer(buf)))
	}
	if r != 0 {
		return nil, uint32(r)
	}
	var out []string
	if buf != nil {
		for _, s := range unsafe.Slice(buf, read) {
			if s.Type&shareTypeMask == shareTypePrint {
				out = append(out, utf16Str(s.Name))
			}
		}
	}
	return out, 0
}

func utf16Str(p *uint16) string {
	if p == nil {
		return ""
	}
	var u []uint16
	for ; *p != 0; p = (*uint16)(unsafe.Add(unsafe.Pointer(p), 2)) {
		u = append(u, *p)
	}
	return syscall.UTF16ToString(u)
}

// lastErr: mã lỗi của lời gọi vừa hỏng; Windows quên đặt mã thì trả 1 (không coi là thành công).
func lastErr(e error) uint32 {
	var n syscall.Errno
	if errors.As(e, &n) && n != 0 {
		return uint32(n)
	}
	return 1
}

func (winSystem) Connect(path string) uint32 {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return errPrinterName
	}
	if ok, _, e := pAddConn.Call(uintptr(unsafe.Pointer(p))); ok == 0 {
		return lastErr(e)
	}
	return 0
}

func (winSystem) SetDefault(name string) error {
	// tắt «Let Windows manage my default printer» của tài khoản đang dùng
	reg := exec.Command("reg.exe", "add", `HKCU\Software\Microsoft\Windows NT\CurrentVersion\Windows`,
		"/v", "LegacyDefaultPrinterMode", "/t", "REG_DWORD", "/d", "1", "/f")
	if err := reg.Run(); err != nil {
		return fmt.Errorf("không tắt được chế độ Windows tự chọn máy in: %w", err)
	}
	p, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return err
	}
	if ok, _, e := pSetDefPrinter.Call(uintptr(unsafe.Pointer(p))); ok == 0 {
		return errors.New(explain(lastErr(e)))
	}
	return nil
}

func (winSystem) Login(host string) { _ = exec.Command("explorer.exe", `\\`+host).Start() }

func printUI(flag, name string) error {
	c := exec.Command("rundll32.exe")
	// rundll32 tự đọc dòng lệnh → phải tự ghép, tên máy in không chứa dấu nháy kép
	c.SysProcAttr = &syscall.SysProcAttr{CmdLine: `rundll32.exe printui.dll,PrintUIEntry ` + flag + ` /n "` + strings.ReplaceAll(name, `"`, "") + `"`}
	return c.Start()
}

func (winSystem) TestPage(name string) error    { return printUI("/k", name) }
func (winSystem) Preferences(name string) error { return printUI("/e", name) }
