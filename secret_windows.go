//go:build windows

package main

// Mã hoá API key bằng DPAPI của Windows (theo tài khoản Windows đang chạy app):
// chép config.json sang máy khác / tài khoản khác thì không giải mã được.

import "ghn-tele/winkit"

var secretEntropy = []byte("ghn-tele:ai-key:v1")

func protectBytes(plain []byte) ([]byte, string, error) {
	b, err := winkit.Protect(plain, secretEntropy)
	return b, "dpapi", err
}

func unprotectBytes(kind string, data []byte) ([]byte, error) {
	if kind != "dpapi" {
		return unprotectPlain(kind, data)
	}
	return winkit.Unprotect(data, secretEntropy)
}
