//go:build windows

package main

// Mã hoá API key bằng DPAPI của Windows (theo tài khoản Windows đang chạy app):
// chép config.json sang máy khác / tài khoản khác thì không giải mã được.

import (
	"syscall"
	"unsafe"
)

var (
	crypt32          = syscall.NewLazyDLL("crypt32.dll")
	procProtectData  = crypt32.NewProc("CryptProtectData")
	procUnprotect    = crypt32.NewProc("CryptUnprotectData")
	kernel32Secret   = syscall.NewLazyDLL("kernel32.dll")
	procLocalFreeSec = kernel32Secret.NewProc("LocalFree")
)

type dataBlob struct {
	cbData uint32
	pbData *byte
}

func newBlob(b []byte) *dataBlob {
	if len(b) == 0 {
		return &dataBlob{}
	}
	return &dataBlob{cbData: uint32(len(b)), pbData: &b[0]}
}

func (b *dataBlob) bytes() []byte {
	out := make([]byte, b.cbData)
	copy(out, unsafe.Slice(b.pbData, b.cbData))
	return out
}

const cryptprotectUIForbidden = 0x1

var secretEntropy = []byte("ghn-tele:ai-key:v1")

func protectBytes(plain []byte) ([]byte, string, error) {
	var out dataBlob
	r, _, err := procProtectData.Call(uintptr(unsafe.Pointer(newBlob(plain))), 0,
		uintptr(unsafe.Pointer(newBlob(secretEntropy))), 0, 0, cryptprotectUIForbidden, uintptr(unsafe.Pointer(&out)))
	if r == 0 {
		return nil, "", err
	}
	defer procLocalFreeSec.Call(uintptr(unsafe.Pointer(out.pbData)))
	return out.bytes(), "dpapi", nil
}

func unprotectBytes(kind string, data []byte) ([]byte, error) {
	if kind != "dpapi" {
		return unprotectPlain(kind, data)
	}
	var out dataBlob
	r, _, err := procUnprotect.Call(uintptr(unsafe.Pointer(newBlob(data))), 0,
		uintptr(unsafe.Pointer(newBlob(secretEntropy))), 0, 0, cryptprotectUIForbidden, uintptr(unsafe.Pointer(&out)))
	if r == 0 {
		return nil, err
	}
	defer procLocalFreeSec.Call(uintptr(unsafe.Pointer(out.pbData)))
	return out.bytes(), nil
}
