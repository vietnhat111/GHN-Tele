package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"ghn-tele/winkit"
)

const sampleInf = "[Version]\r\nClass=Printer\r\n[HPRT]\r\n\"HPRT LPQ58\" = A,X\r\n\"HPRT LPQ80(ESC)\" = B,X\r\n\"HPRT LPQ80\" = C,USBPRINT\\HPRTLPQ80\r\n"

func utf16le(s string) []byte {
	b := []byte{0xFF, 0xFE}
	for _, u := range utf16.Encode([]rune(s)) {
		b = append(b, byte(u), byte(u>>8))
	}
	return b
}

func TestInfDriver(t *testing.T) {
	for _, b := range [][]byte{[]byte(sampleInf), utf16le(sampleInf)} {
		if n := infDriver(infText(b), "HPRT LPQ80"); n != "HPRT LPQ80" {
			t.Errorf("%q", n)
		}
	}
	if infDriver("Class=Printer\r\n\"HPRT LPQ80(ESC)\" = B", "HPRT LPQ80") != "" {
		t.Error("khác ngôn ngữ thì không lấy")
	}
	if infDriver("Class=Net\r\n\"LPQ80\"=x", "HPRT LPQ80") != "" {
		t.Error("không phải driver máy in")
	}
}

func TestFindInf(t *testing.T) {
	hang, tai := t.TempDir(), t.TempDir()
	put := func(p, s string, at time.Time) string {
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		_ = os.WriteFile(p, utf16le(s), 0o644)
		_ = os.Chtimes(p, at, at)
		return p
	}
	now := time.Now()
	if f := findInf([]string{filepath.Join(hang, "khong-co"), tai}, "HPRT LPQ80"); f.path != "" {
		t.Error(f)
	}
	dl := put(filepath.Join(tai, "a", "HPRT.INF"), sampleInf, now)
	if f := findInf([]string{hang, tai}, "HPRT LPQ80"); f.path != dl {
		t.Error(f)
	}
	put(filepath.Join(hang, "HPRT_2018.3", "HPRT.inf"), sampleInf, now.Add(-time.Hour))
	moi := put(filepath.Join(hang, "HPRT_12.9", "HPRT.inf"), sampleInf, now.Add(-time.Minute))
	put(filepath.Join(hang, "Khac", "x.inf"), "Class=Printer\r\n\"Zebra ZD220\"=x", now)
	if f := findInf([]string{hang, tai}, "HPRT LPQ80"); f.path != moi || f.driver != "HPRT LPQ80" {
		t.Error("thư mục của hãng, bản mới nhất:", f)
	}
	if s := scriptDriver(infFound{path: `C:\Sea'g\a.inf`, driver: "HPRT LPQ80"}, "l.txt"); !strings.Contains(s, `'C:\Sea''g\a.inf'`) {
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

// Windows giới hạn 32767 ký tự mỗi dòng lệnh; đoạn cài bị mã hoá 2 lần (xem winkit.Admin) nên phình ra khoảng 7 lần.
func TestScriptFits(t *testing.T) {
	long := `C:\Users\nguoi dung ten kha dai\Downloads\HPRT_2024.3_M-0\Seagull\HPRT_2024.3_M-0\HPRT.inf`
	s := scriptDriver(infFound{path: long, driver: "HPRT LPQ80"}, `C:\Users\nguoi dung ten kha dai\OneDrive\Desktop\`+logName) + scriptInstall("HPRT LPQ80")
	inner := winkit.Encode(winkit.WrapAdmin(s, `C:\Users\nguoi dung ten kha dai\AppData\Local\Temp\winkit123456789\ketqua.txt`))
	if n := len(winkit.Encode(inner)) + 500; n > 32000 {
		t.Errorf("lệnh dài %d ký tự", n)
	} else {
		t.Log(n)
	}
}
