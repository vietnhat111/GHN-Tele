package winkit

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

const (
	utf8CodePage        = 65001
	psTimeout           = 45 * time.Second
	noWindow            = 0x08000000
	cryptUIForbidden    = 0x1
	enableQuickEdit     = 0x40
	enableExtendedFlags = 0x80
)

var (
	kernel32       = syscall.NewLazyDLL("kernel32.dll")
	crypt32        = syscall.NewLazyDLL("crypt32.dll")
	pSetOutCP      = kernel32.NewProc("SetConsoleOutputCP")
	pSetInCP       = kernel32.NewProc("SetConsoleCP")
	pSetMode       = kernel32.NewProc("SetConsoleMode")
	pLocalFree     = kernel32.NewProc("LocalFree")
	pProtectData   = crypt32.NewProc("CryptProtectData")
	pUnprotectData = crypt32.NewProc("CryptUnprotectData")
)

// ConsoleUTF8: hiện đúng tiếng Việt.
func ConsoleUTF8() {
	pSetOutCP.Call(utf8CodePage)
	pSetInCP.Call(utf8CodePage)
}

// ConsoleNoFreeze: tắt kiểu bôi đen bằng chuột (lỡ bấm vào cửa sổ là chương trình đứng).
func ConsoleNoFreeze() {
	h, err := syscall.GetStdHandle(syscall.STD_INPUT_HANDLE)
	if err != nil {
		return
	}
	var mode uint32
	if syscall.GetConsoleMode(h, &mode) == nil {
		pSetMode.Call(uintptr(h), uintptr(mode&^enableQuickEdit|enableExtendedFlags))
	}
}

// RunPS: chạy PowerShell không cửa sổ, trả chữ UTF-8.
func RunPS(script string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), psTimeout)
	defer cancel()
	full := "$ErrorActionPreference='Stop'; $ProgressPreference='SilentlyContinue'; [Console]::OutputEncoding=New-Object Text.UTF8Encoding $false\n" + script
	c := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-EncodedCommand", Encode(full))
	c.SysProcAttr = &syscall.SysProcAttr{CreationFlags: noWindow}
	out, err := c.Output()
	return string(out), err
}

// Printers: máy in đang cài.
func Printers() ([]Printer, error) {
	out, err := RunPS(ScriptPrinters)
	return ParsePrinters(out), err
}

// Admin: chạy đoạn cần quyền quản trị — Windows hiện hộp hỏi, người dùng bấm Yes.
func Admin(script string) error {
	dir, err := os.MkdirTemp("", "winkit")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	res := filepath.Join(dir, "ketqua.txt")
	inner := Encode(WrapAdmin(script, res))
	// không đặt giới hạn thời gian: đang chờ người bấm hộp hỏi quyền
	c := exec.Command("powershell.exe", "-NoProfile", "-EncodedCommand", Encode(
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

type dataBlob struct {
	n uint32
	p *byte
}

func newBlob(b []byte) *dataBlob {
	if len(b) == 0 {
		return &dataBlob{}
	}
	return &dataBlob{n: uint32(len(b)), p: &b[0]}
}

func dpapi(proc *syscall.LazyProc, in, entropy []byte) ([]byte, error) {
	var out dataBlob
	r, _, err := proc.Call(uintptr(unsafe.Pointer(newBlob(in))), 0,
		uintptr(unsafe.Pointer(newBlob(entropy))), 0, 0, cryptUIForbidden, uintptr(unsafe.Pointer(&out)))
	if r == 0 {
		return nil, err
	}
	defer pLocalFree.Call(uintptr(unsafe.Pointer(out.p)))
	return append([]byte{}, unsafe.Slice(out.p, out.n)...), nil
}

// Protect / Unprotect: DPAPI theo tài khoản Windows — chép sang máy / tài khoản khác thì không mở được.
func Protect(plain, entropy []byte) ([]byte, error)  { return dpapi(pProtectData, plain, entropy) }
func Unprotect(data, entropy []byte) ([]byte, error) { return dpapi(pUnprotectData, data, entropy) }
