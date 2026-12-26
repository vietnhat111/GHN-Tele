package drvpack

import (
	"os"
	"path/filepath"
	"testing"
	"time"
	"unicode/utf16"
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
	if f := Find([]string{filepath.Join(hang, "khong-co"), tai}, "HPRT LPQ80"); f.Path != "" {
		t.Error(f)
	}
	dl := put(filepath.Join(tai, "a", "HPRT.INF"), sampleInf, now)
	if f := Find([]string{hang, tai}, "HPRT LPQ80"); f.Path != dl {
		t.Error(f)
	}
	put(filepath.Join(hang, "HPRT_2018.3", "HPRT.inf"), sampleInf, now.Add(-time.Hour))
	moi := put(filepath.Join(hang, "HPRT_12.9", "HPRT.inf"), sampleInf, now.Add(-time.Minute))
	put(filepath.Join(hang, "Khac", "x.inf"), "Class=Printer\r\n\"Zebra ZD220\"=x", now)
	if f := Find([]string{hang, tai}, "HPRT LPQ80"); f.Path != moi || f.Driver != "HPRT LPQ80" {
		t.Error("thư mục của hãng, bản mới nhất:", f)
	}
}

func TestPick(t *testing.T) {
	have := []string{"Microsoft Print To PDF", "LPQ80(ESC)", "HPRT LPQ80", "HP LaserJet 1020"}
	for want, exp := range map[string]string{"HPRT LPQ80": "HPRT LPQ80", "LPQ80": "HPRT LPQ80", "LPQ80(ESC)": "LPQ80(ESC)", "": "HPRT LPQ80", "Xprinter XP-365B": ""} {
		if got := Pick(have, want); got != exp {
			t.Errorf("%q → %q, cần %q", want, got, exp)
		}
	}
	if got := Pick([]string{"LPQ80(ESC)"}, "HPRT LPQ80"); got != "" {
		t.Error("khác ngôn ngữ máy in thì không dùng thay:", got)
	}
}
