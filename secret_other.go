//go:build !windows

package main

// Ngoài Windows (chỉ dùng khi chạy test): không có DPAPI → lưu dạng base64.
func protectBytes(plain []byte) ([]byte, string, error) { return plain, "b64", nil }

func unprotectBytes(kind string, data []byte) ([]byte, error) { return unprotectPlain(kind, data) }
