package main

import (
	"strings"
	"testing"

	"ghn-tele/drvpack"
)

func TestScriptDriver(t *testing.T) {
	if s := scriptDriver(drvpack.Found{Path: `C:\Sea'g\a.inf`, Driver: "HPRT LPQ80"}, "l.txt"); !strings.Contains(s, `'C:\Sea''g\a.inf'`) {
		t.Error(s)
	}
}

func TestExplain(t *testing.T) {
	if explain("lỗi khác", "x") != "lỗi khác" {
		t.Error("lỗi khác giữ nguyên")
	}
	s := explain("DRV 0x80070490 0x800704ec", "/a/"+"loi.txt")
	if !strings.Contains(s, "0x80070490") || !strings.Contains(s, "được bảo vệ") || !strings.Contains(s, "loi.txt") {
		t.Error(s)
	}
}
