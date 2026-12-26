package winkit

import (
	"strings"
	"testing"
)

func TestCore(t *testing.T) {
	if got := Quote("a'b’c\n"); got != "'a''b’’c'" {
		t.Error(got)
	}
	if UpFirst("đang in") != "Đang in" || UpFirst("") != "" {
		t.Error("viết hoa")
	}
	ps := ParsePrinters("A\tD\tUSB001\tTEM\t1\t0\t1\r\nMicrosoft Print to PDF\tx\tPORTPROMPT:\t\t0\t1\t0\r\nhỏng\r\n")
	if len(ps) != 2 || !ps[0].Shared || ps[0].Default || !ps[0].Offline || len(Real(ps)) != 1 {
		t.Errorf("%+v", ps)
	}
}

func TestLoadChecked(t *testing.T) {
	s := LoadChecked(`C:\a'b\viec.txt`, []byte("abc"))
	if !strings.Contains(s, `'C:\a''b\viec.txt'`) || !strings.Contains(s, "BA7816BF8F01CFEA414140DE5DAE2223B00361A396177A9CB410FF61F20015AD") {
		t.Error(s)
	}
}
