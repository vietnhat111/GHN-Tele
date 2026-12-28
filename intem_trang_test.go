package main

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/png"
	"os"
	"strings"
	"testing"
	"time"
)

func TestPdfPages(t *testing.T) {
	doc := func(n int, box string) []byte {
		return []byte("<< /Type /Pages /Count 9 >>" + strings.Repeat("<< /Type /Page\n/MediaBox ["+box+"] >>", n))
	}
	n, w, h, err := pdfPages(doc(4, "0 0 227.03999 227.03999"))
	if err != nil || n != 4 || int(w+.5) != 80 || int(h+.5) != 80 {
		t.Error(n, w, h, err)
	}
	for _, b := range [][]byte{nil, []byte("%PDF"), doc(99, "0 0 227 227"), doc(1, "0 0 3000 3000"), append(doc(1, "0 0 227 227"), doc(1, "0 0 612 792")...)} {
		if _, _, _, err := pdfPages(b); err == nil {
			t.Errorf("phải từ chối %.40q", b)
		}
	}
}

func TestPaperSize(t *testing.T) {
	if !paperSize(80.1, 80.1) || paperSize(216, 279) || paperSize(80, 100) {
		t.Error("chỉ khổ 80 × 80 mới in nguyên trang")
	}
}

func TestOneSheet(t *testing.T) {
	r := func(w, h int) image.Rectangle { return image.Rect(0, 0, w, h) }
	for _, c := range []struct {
		l  []image.Rectangle
		ok bool
	}{
		{[]image.Rectangle{r(1200, 1240)}, true}, {[]image.Rectangle{r(1200, 1240), r(1190, 1000)}, true},
		{[]image.Rectangle{r(1200, 2500)}, false},              // 2 tờ dính 1 trang
		{[]image.Rectangle{r(1200, 1240), r(1200, 90)}, false}, // mẩu tràn trang
		{[]image.Rectangle{r(1200, 1240), r(300, 300)}, false}, // trang lạ
	} {
		if err := oneSheet(c.l); (err == nil) != c.ok {
			t.Error(c.l, err)
		}
	}
}

// GHN chia trang được thì theo GHN; không được thì tự cắt; hỏng liền 3 đơn thì nghỉ thử 1 giờ.
func TestTemSheets(t *testing.T) {
	r := newListRig(t)
	r.pages(t, map[string][]byte{"GRLTSTKK": pageOf(1, 1, 2, 2)})
	calls := 0
	var fail error
	one, _ := png.Decode(bytes.NewReader(pageOf(1)))
	ghnSheets = func(string) ([]image.Image, error) {
		calls++
		if fail != nil {
			return nil, fail
		}
		return []image.Image{one, one, one}, nil
	}
	if s, err := temLoad(r.cfg, "GRLTSTKK"); err != nil || len(s.pages()) != 3 {
		t.Error("theo GHN:", err, len(s.pages()))
	}
	fail = errors.New("x")
	now := time.Now()
	for i := 0; i < 5; i++ {
		if l, err := temSheets("x?token=GRLTSTKK", now); err != nil || len(l) != 4 {
			t.Error("tự cắt:", err, len(l))
		}
	}
	if calls != 1+trangFails {
		t.Error("phải nghỉ thử:", calls)
	}
	fail = nil
	if l, _ := temSheets("x?token=GRLTSTKK", now.Add(trangRest+time.Minute)); len(l) != 3 {
		t.Error("hết giờ nghỉ thì thử lại")
	}
}

// Chrome thật, trang giả: GHN_TEST_CHROME=/usr/bin/google-chrome go test -run TrangReal
func TestTrangReal(t *testing.T) {
	if os.Getenv("GHN_TEST_CHROME") == "" {
		t.Skip("chưa đặt GHN_TEST_CHROME")
	}
	defer botTestDir(t)()
	snapExtra = []string{"--no-sandbox"}
	defer func() { snapExtra = nil; tabDrop(false) }()
	write := func(css string, n int) string {
		doc := `<!doctype html><meta charset="utf-8"><style>body{margin:0;font:12px Arial}.t{box-sizing:border-box;width:70mm;height:71mm;margin:4mm 5mm;border:2px solid;padding:3mm;position:relative}` + css + `</style>`
		for i := 1; i <= n; i++ {
			doc += fmt.Sprintf(`<div class="t"><b style="font-size:%dpx">TỜ %d</b><p>Phường Thử, Huế</p><hr></div>`, 20+i, i)
		}
		p := t.TempDir() + "/t.html"
		_ = os.WriteFile(p, []byte(doc), 0o600)
		return fileURL(p)
	}
	for _, c := range []struct {
		name, css string
		n, want   int
	}{
		{"khổ 80, ngắt trang", "@page{size:80mm 80mm;margin:0}.t{break-after:page}", 4, 4},
		{"1 tờ", "@page{size:80mm 80mm;margin:0}", 1, 1},
		{"nhiều hơn 1 lần chụp", "@page{size:80mm 80mm;margin:0}.t{break-after:page}", 13, 13},
		{"không ghi khổ, có ngắt trang", ".t{break-after:page}", 4, 4},
		{"không ngắt trang", ".t{margin:0 5mm}", 4, 0},
	} {
		for way, get := range map[string]func(string) ([]image.Image, error){"nhanh": func(p string) ([]image.Image, error) {
			l, w, h, err := tabSheets(p)
			if err != nil {
				t.Fatal("Chrome mở sẵn: ", err)
			}
			return pickSheets(l, w, h)
		}, "từng lần": slowSheets} {
			if way == "nhanh" && c.want == 0 {
				continue // khổ giấy đặt sẵn 80 × 80 như hộp thoại in: Chrome chia trang giống lúc in trên web
			}
			start := time.Now()
			l, err := get(write(c.css, c.n))
			if len(l) != c.want || (err == nil) != (c.want > 0) {
				t.Errorf("%s: %d tờ, %v", c.name, len(l), err)
				continue
			}
			seen := map[int]bool{}
			for _, s := range l { // chữ số to dần: không tờ nào trùng hay mất
				ink, _ := rowInk(s)
				n := 0
				for _, k := range ink {
					n += k
				}
				seen[n] = true
				in, b := inkBox(s), s.Bounds()
				if in.Dx() < 1110 || in.Dy() < 1125 {
					t.Error(c.name, "tờ bị cụt hay nhỏ:", in)
				}
				if whole := strings.Contains(c.css, "@page") || way == "nhanh"; whole && (b.Dx() < 1279 || b.Dx() > 1283 || b.Dy() != b.Dx() || in.Min.X < 70 || in.Min.Y < 55) || !whole && in.Min.X != snapPad {
					t.Error(c.name, "khổ 80 phải giữ lề của GHN:", b, in)
				}
			}
			if len(seen) != c.want {
				t.Error(c.name, "có tờ trùng:", len(seen))
			}
			fmt.Println(c.name, way, time.Since(start).Round(100*time.Millisecond))
		}
	}
}

// Chrome mở sẵn bị tắt ngang, bot tắt mở: tự mở lại; trang tem hiện hộp thoại hay không mở được thì không treo.
func TestTabReal(t *testing.T) {
	if os.Getenv("GHN_TEST_CHROME") == "" {
		t.Skip("chưa đặt GHN_TEST_CHROME")
	}
	defer botTestDir(t)()
	snapExtra = []string{"--no-sandbox"}
	defer func() { tabDrop(false); snapExtra = nil }()
	p := t.TempDir() + "/t.html"
	_ = os.WriteFile(p, []byte(`<style>@page{size:80mm 80mm;margin:0}body{margin:4mm;font-size:30px}div{height:70mm;border:2px solid}</style><script>alert(1);window.print()</script><div id=d></div><script>setTimeout(()=>d.textContent='TEM',150)</script>`), 0o600)
	link := fileURL(p)
	get := func(what string) {
		start := time.Now()
		l, _, _, err := tabSheets(link)
		if err != nil || len(l) != 1 {
			t.Fatal(what, err)
		}
		ink, _ := rowInk(l[0])
		if inkBox(l[0]).Empty() || ink[150] < 10 {
			t.Error(what, "chụp trước khi trang vẽ xong", ink[150])
		}
		fmt.Println(what, time.Since(start).Round(10*time.Millisecond))
	}
	get("lần đầu")
	get("lần hai")
	_ = tab.c.cmd.Process.Kill()
	get("Chrome bị tắt ngang")
	left := tab.c
	tab.c = nil // như bot bị tắt ngang: Chrome cũ còn chạy
	get("bot mở lại")
	done := make(chan struct{})
	go func() { _ = left.cmd.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Error("Chrome cũ còn sót")
	}
	if _, _, _, err := tabSheets("file:///khong/co.html"); err == nil {
		t.Error("trang không có mà không báo lỗi")
	}
	tabDrop(true)
	if _, _, _, err := tabSheets(link); err == nil {
		t.Error("bot dừng rồi thì không mở lại Chrome")
	}
	tab.closed = false
}

func TestToGray(t *testing.T) {
	src := image.NewNRGBA(image.Rect(3, 2, 9, 6))
	for i := range src.Pix {
		src.Pix[i] = uint8(i * 37)
		if i%4 == 3 {
			src.Pix[i] = 255
		}
	}
	rgba := image.NewRGBA(src.Bounds())
	copy(rgba.Pix, src.Pix)
	for _, img := range []image.Image{src, rgba} {
		g := toGray(img)
		for y := 2; y < 6; y++ {
			for x := 3; x < 9; x++ {
				if a, b := grayAt(g, x, y), grayAt(img, x, y); max(a, b)-min(a, b) > 1 {
					t.Fatal(x, y, a, b)
				}
			}
		}
	}
	src.Pix[3] = 0
	if toGray(src).Pix[0] != 255 {
		t.Error("chỗ trong suốt phải là giấy trắng")
	}
}
