package main

import (
	"strings"
	"testing"

	"ghn-tele/drvpack"
)

func TestScriptDriver(t *testing.T) {
	if s := scriptDriver(drvpack.Found{Path: `C:\Sea'g\a.inf`, Driver: "HPRT LPQ80"}, "l.txt", true); !strings.Contains(s, `'C:\Sea''g\a.inf'`) || !strings.Contains(s, "$fresh = $true") {
		t.Error(s)
	}
}

func TestExplain(t *testing.T) {
	if explain("lỗi khác", "x", false) != "lỗi khác" || guarded("lỗi 0x800704ec") {
		t.Error("lỗi khác giữ nguyên")
	}
	if s := explain("DRV 0x80070490", "/a/loi.txt", false); !strings.Contains(s, "0x80070490") || !strings.Contains(s, "loi.txt") {
		t.Error(s)
	}
	if s := explain("DRV 0x80070490", "/a/loi.txt", true); strings.Contains(s, "loi.txt") || !strings.Contains(s, "chat riêng") {
		t.Error(s)
	}
	if !guarded("DRV 0x80070490 0x800704ec") || guarded("DRV 0x80070490") {
		t.Error("chế độ in được bảo vệ")
	}
}
