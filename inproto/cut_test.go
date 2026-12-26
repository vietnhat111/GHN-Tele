package inproto

import (
	"fmt"
	"strings"
	"testing"
)

func TestCutLabels(t *testing.T) {
	head := "SIZE 80 mm,80 mm\r\nGAP 2.5 mm,0\r\n"
	page := func(i int) string { // ảnh tình cờ chứa lệnh in
		img := fmt.Sprintf("\r\nPRINT 9\r\n%03d\x00", i)
		return fmt.Sprintf("CLS\r\nBITMAP 0,0,%d,1,0,%s\r\nPRINT 1,1\r\n", len(img), img)
	}
	var b strings.Builder
	b.WriteString(head)
	for i := 1; i <= 120; i++ {
		b.WriteString(page(i))
	}
	data := []byte(b.String())
	want := func(from, to int) string {
		s := head
		for i := from; i <= to; i++ {
			s += page(i)
		}
		return s
	}
	for _, r := range [][2]int{{1, 1}, {57, 80}, {120, 120}, {1, 120}, {2, 3}} {
		out, n, err := CutLabels(data, r[0], r[1])
		if err != nil || n != r[1]-r[0]+1 {
			t.Fatal(r, n, err)
		}
		if g, w := strings.ReplaceAll(string(out), "\n\nCLS", "\nCLS"), want(r[0], r[1]); strings.ReplaceAll(g, "\r\n", "\n") != strings.ReplaceAll(w, "\r\n", "\n") {
			t.Errorf("%v: khác dữ liệu gốc\n%q\n%q", r, g[:min(len(g), 160)], w[:min(len(w), 160)])
		}
		var c LabelCount
		_, _ = c.Write(out)
		if k, ok, why := c.Done(); !ok || k != n {
			t.Error(r, k, why)
		}
	}
	// nhiều bản trong 1 lệnh PRINT: lấy cả lệnh
	if out, n, err := CutLabels([]byte(head+"CLS\r\nPRINT 1\r\nCLS\r\nPRINT 1,3\r\nCLS\r\nPRINT 1\r\n"), 3, 3); err != nil || n != 3 || strings.Count(string(out), "PRINT") != 1 {
		t.Errorf("%d %v %q", n, err, out)
	}
	for _, r := range [][2]int{{0, 1}, {5, 4}, {1, 121}} {
		if _, _, err := CutLabels(data, r[0], r[1]); err == nil {
			t.Error(r)
		}
	}
	if _, _, err := CutLabels([]byte("\x1b@abc"), 1, 1); err == nil {
		t.Error("kiểu lạ thì không cắt")
	}
}

func FuzzCutLabels(f *testing.F) {
	f.Add([]byte("SIZE 1,1\r\nCLS\r\nBITMAP 0,0,1,1,0,x\r\nPRINT 1,1\r\nCLS\r\nPRINT 2\r\n"), 1, 2)
	f.Fuzz(func(t *testing.T, b []byte, from, to int) {
		if out, n, err := CutLabels(b, from, to); err == nil && (n < to-from+1 || len(out) > 2*len(b)) {
			t.Error(n, from, to)
		}
	})
}
