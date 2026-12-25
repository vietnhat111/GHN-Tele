package inproto

import (
	"fmt"
	"strings"
	"testing"
)

func countLabels(s string, piece int) (int, bool, string) {
	var c LabelCount
	for len(s) > 0 {
		k := min(piece, len(s))
		_, _ = c.Write([]byte(s[:k]))
		s = s[k:]
	}
	return c.Done()
}

func TestLabelCount(t *testing.T) {
	trap := "\r\nPRINT 9,9\r\n\x00\x1b\xff\x01\r" // ảnh tình cờ chứa lệnh in: 16 byte
	img := func(s string) string { return fmt.Sprintf("BITMAP 0,0,%d,1,0,%s\r\n", len(s), s) }
	head := "SIZE 80 mm,80 mm\r\nGAP 3 mm,0 mm\r\nDIRECTION 1\r\n"
	one := "CLS\r\n" + img(trap) + "PRINT 1,1\r\n"
	for name, c := range map[string]struct {
		in   string
		want int
	}{
		"1 tem":               {head + one, 1},
		"120 tem":             {head + strings.Repeat(one, 120), 120},
		"nhiều bản":           {head + "CLS\nPRINT 2,3\nCLS\nPRINT 4\n", 10},
		"không xuống dòng":    {head + "CLS\r\nprint 1,1", 1},
		"chữ PRINT trong tem": {head + "CLS\r\nTEXT 1,1,\"3\",0,1,1,\"PRINT 5,5 Nguyễn\"\r\nPRINT 1\r\n", 1},
		"tải ảnh":             {"DOWNLOAD F,\"A.BMP\",7,\r\nPRINT\r\n" + head + "CLS\r\nPRINT 1\r\n", 1},
		"tải ảnh, thiếu F":    {"DOWNLOAD \"A.BMP\",7,\r\nPRINT\r\n" + head + "CLS\r\nPRINT 1\r\n", 1},
	} {
		for _, piece := range []int{1, 7, 1 << 20} { // cắt khúc kiểu gì cũng ra 1 số
			if n, ok, why := countLabels(c.in, piece); !ok || n != c.want {
				t.Errorf("%s (khúc %d): %d %v %s", name, piece, n, ok, why)
			}
		}
	}
	for name, in := range map[string]string{
		"ESC/POS":  "\x1b@\x1dv0\x00PRINT 1\n",
		"ảnh nén":  head + "CLS\r\nBITMAP 0,0,80,640,3,abc\r\nPRINT 1\r\n",
		"cụt":      head + "CLS\r\nBITMAP 0,0,80,640,0,abc",
		"rỗng":     "",
		"PCL":      "@PJL SET\r\nPRINT 1\r\n",
		"số lạ":    head + "PRINT -1\r\n",
		"tràn số":  head + "BITMAP 0,0,99999999999,99999999999,0,x\r\nPRINT 1\r\n",
		"nhị phân": head + "\x02\x03PRINT 1\r\n",
	} {
		if n, ok, why := countLabels(in, 5); ok || n != 0 || why == "" {
			t.Errorf("%s: không được đoán: %d %v %q", name, n, ok, why)
		}
	}
}

func FuzzLabelCount(f *testing.F) {
	f.Add([]byte("SIZE 1,1\r\nBITMAP 0,0,1,1,0,x\r\nPRINT 1,1\r\n"))
	f.Fuzz(func(t *testing.T, b []byte) {
		n1, ok1, _ := countLabels(string(b), 1)
		n2, ok2, _ := countLabels(string(b), 1<<20)
		if n1 != n2 || ok1 != ok2 {
			t.Error(n1, ok1, n2, ok2)
		}
	})
}

func BenchmarkLabelCount(b *testing.B) {
	d := []byte("SIZE 80 mm,80 mm\r\nCLS\r\nBITMAP 0,0,80,640,0," + strings.Repeat("\x01", 80*640) + "\r\nPRINT 1,1\r\n")
	b.SetBytes(int64(len(d)))
	for i := 0; i < b.N; i++ {
		var c LabelCount
		_, _ = c.Write(d)
	}
}
