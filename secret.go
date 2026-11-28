package main

import (
	"encoding/base64"
	"errors"
	"strings"
)

// sealSecret: "dpapi:<base64>" trên Windows. Không bao giờ ghi key dạng chữ thường ra đĩa.
func sealSecret(plain string) (string, error) {
	if plain == "" {
		return "", nil
	}
	b, kind, err := protectBytes([]byte(plain))
	if err != nil {
		return "", err
	}
	return kind + ":" + base64.StdEncoding.EncodeToString(b), nil
}

func openSecret(sealed string) (string, error) {
	if sealed == "" {
		return "", nil
	}
	kind, rest, ok := strings.Cut(sealed, ":")
	if !ok {
		return "", errors.New("key hỏng")
	}
	data, err := base64.StdEncoding.DecodeString(rest)
	if err != nil {
		return "", err
	}
	b, err := unprotectBytes(kind, data)
	return string(b), err
}

func unprotectPlain(kind string, data []byte) ([]byte, error) {
	if kind == "b64" {
		return data, nil
	}
	return nil, errors.New("key được mã hoá trên máy/tài khoản Windows khác — nhập lại key")
}

// maskKey: chỉ hiện đầu–cuối.
func maskKey(k string) string {
	if len(k) <= 10 {
		return "••••"
	}
	return k[:4] + "…" + k[len(k)-4:]
}
