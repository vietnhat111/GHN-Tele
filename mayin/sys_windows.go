package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

const (
	utf8CodePage   = 65001
	psTimeout      = 45 * time.Second
	shareTypeMask  = 0xff
	shareTypePrint = 1
	maxPreferred   = 0xffffffff
	noWindow       = 0x08000000
)

var (
	kernel32       = syscall.NewLazyDLL("kernel32.dll")
	netapi32       = syscall.NewLazyDLL("netapi32.dll")
	winspool       = syscall.NewLazyDLL("winspool.drv")
	pSetOutCP      = kernel32.NewProc("SetConsoleOutputCP")
	pSetInCP       = kernel32.NewProc("SetConsoleCP")
	pShareEnum     = netapi32.NewProc("NetShareEnum")
	pBufferFree    = netapi32.NewProc("NetApiBufferFree")
	pAddConn       = winspool.NewProc("AddPrinterConnectionW")
	pSetDefPrinter = winspool.NewProc("SetDefaultPrinterW")
)

type winSystem struct{}

func newSystem() system {
	pSetOutCP.Call(utf8CodePage)
	pSetInCP.Call(utf8CodePage)
	return winSystem{}
}

func (winSystem) HostName() string { h, _ := os.Hostname(); return h }

func (winSystem) IPs() []string {
	var out []string
	for _, ip := range ownIPs() {
		out = append(out, ip.String())
	}
	return out
}

func psRun(script string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), psTimeout)
	defer cancel()
	full := "$ErrorActionPreference='Stop'; $ProgressPreference='SilentlyContinue'; [Console]::OutputEncoding=New-Object Text.UTF8Encoding $false\n" + script
	c := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-EncodedCommand", psEncode(full))
	c.SysProcAttr = &syscall.SysProcAttr{CreationFlags: noWindow}
	out, err := c.Output()
	return string(out), err
}

func (winSystem) Printers() ([]printer, error) {
	out, err := psRun(psPrinters)
	return parsePrinters(out), err
}

func (winSystem) Drivers() ([]string, error) {
	out, err := psRun(psDrivers)
	return lines(out), err
}

func (winSystem) PublicNetwork() bool {
	out, _ := psRun(psNetworks)
	return hasPublic(out)
}

func (winSystem) Admin(script string) error {
	dir, err := os.MkdirTemp("", "mayin")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	res := filepath.Join(dir, "ketqua.txt")
	inner := psEncode(wrapAdmin(script, res))
	// không đặt giới hạn thời gian: đang chờ người bấm hộp hỏi quyền
	c := exec.Command("powershell.exe", "-NoProfile", "-EncodedCommand", psEncode(
		"$ErrorActionPreference='Stop'\nStart-Process powershell.exe -Verb RunAs -Wait -WindowStyle Hidden -ArgumentList '-NoProfile -NonInteractive -EncodedCommand "+inner+"'"))
	c.SysProcAttr = &syscall.SysProcAttr{CreationFlags: noWindow}
	runErr := c.Run()
	b, err := os.ReadFile(res)
	if err != nil {
		if runErr != nil {
			return errors.New("chưa được cấp quyền quản trị (anh cần bấm Yes ở hộp hỏi của Windows)")
		}
		return errors.New("không nhận được kết quả từ Windows")
	}
	if r := strings.TrimSpace(string(b)); r != "OK" {
		return errors.New(r)
	}
	return nil
}

func (winSystem) Scan() []string { return scanOpen(scanTargets(ownIPs()), dialSMB) }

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
