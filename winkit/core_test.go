package winkit

import "testing"

func TestCore(t *testing.T) {
	if got := Quote("a'b’c\n"); got != "'a''b’’c'" {
		t.Error(got)
	}
	ps := ParsePrinters("A\tD\tUSB001\tTEM\t1\t0\t1\r\nMicrosoft Print to PDF\tx\tPORTPROMPT:\t\t0\t1\t0\r\nhỏng\r\n")
	if len(ps) != 2 || !ps[0].Shared || ps[0].Default || !ps[0].Offline || len(Real(ps)) != 1 {
		t.Errorf("%+v", ps)
	}
}
