package main

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// pageOf: trang tem giả, mỗi tờ 600×560, cách nhau 40; mark khác nhau = số kiện khác nhau (chỉ lệch 1 ô nhỏ như 1 chữ số).
func pageOf(marks ...int) []byte { return pageGap(0, 560, marks...) }

// pageGap: như pageOf, tờ cao h, giữa 2 kiện (mark đổi) cách thêm extra.
func pageGap(extra, h int, marks ...int) []byte {
	const w, gap = 600, 40
	img := image.NewRGBA(image.Rect(0, 0, w+100, len(marks)*(h+gap+extra)+200))
	draw.Draw(img, img.Bounds(), image.White, image.Point{}, draw.Src)
	fill := func(x, y, dx, dy int) {
		draw.Draw(img, image.Rect(x, y, x+dx, y+dy), image.Black, image.Point{}, draw.Src)
	}
	y := 100 - h - gap
	for i, m := range marks {
		x := 50
		if y += h + gap; i > 0 && marks[i-1] != m {
			y += extra
		}
		fill(x, y, w, 3)
		fill(x, y+h-3, w, 3)
		fill(x+30, y+40, 300, 40)
		fill(x+60, y+110, 420, 90)
		for k := 0; k < 60; k++ {
			fill(x+40+k*8, y+250, 1+k%4, 120)
		}
		fill(x+20, y+420, 180, 60)
		fill(x+420+m*14, y+440, 9, 16) // chỗ ghi số kiện
	}
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}

func TestSheetSplit(t *testing.T) {
	for _, marks := range [][]int{{1}, {1, 1}, {1, 1, 1}, {1, 2}, {1, 2, 3}, {1, 1, 2, 2}, {1, 2, 3, 4, 5, 6, 7, 8}} {
		img, _ := png.Decode(bytes.NewReader(pageOf(marks...)))
		if n := len(sheetSplit(img)); n != len(marks) {
			t.Errorf("%v: cắt được %d tờ", marks, n)
		}
	}
	// đơn nhiều kiện, mỗi kiện 2 tờ, khoảng cách giữa 2 kiện khác khoảng cách giữa 2 tờ (28/12/2026: 4 tờ ra 2 giấy)
	for _, h := range []int{560, 700} {
		for _, extra := range []int{-20, 7, 90} {
			for _, marks := range [][]int{{1, 1, 2}, {1, 1, 2, 2}, {1, 1, 1, 2, 2, 2}} {
				img, _ := png.Decode(bytes.NewReader(pageGap(extra, h, marks...)))
				l := sheetSplit(img)
				if len(l) != len(marks) {
					t.Errorf("tờ cao %d, cách thêm %d, %v: cắt được %d tờ", h, extra, marks, len(l))
					continue
				}
				for i, s := range l {
					if in := inkBox(s); in.Dy() != h || in.Dx() != 600 {
						t.Errorf("tờ cao %d, cách thêm %d, %v: tờ %d còn %v", h, extra, marks, i+1, in)
					}
				}
			}
		}
	}
	if img, _ := png.Decode(bytes.NewReader(pageGap(30, 560, 1, 1, 2, 2, 3, 3, 4, 4, 5, 5))); len(sheetSplit(img)) != 10 {
		t.Error("5 kiện, mỗi kiện 2 tờ")
	}
	// các tờ khác hẳn nhau: không có khoảng lặp, cắt ở khe trắng
	img := image.NewRGBA(image.Rect(0, 0, 640, 1900))
	draw.Draw(img, img.Bounds(), image.White, image.Point{}, draw.Src)
	for _, r := range []image.Rectangle{image.Rect(20, 20, 620, 300), image.Rect(20, 320, 200, 560), image.Rect(20, 640, 120, 1190), image.Rect(20, 1290, 620, 1310), image.Rect(20, 1500, 620, 1840)} {
		draw.Draw(img, r, image.Black, image.Point{}, draw.Src)
	}
	l := sheetSplit(img)
	if len(l) != 3 {
		t.Fatal(len(l))
	}
	for i, h := range []int{540, 550, 550} {
		if got := inkBox(l[i]).Dy(); got != h {
			t.Errorf("tờ %d cao %d, muốn %d", i+1, got, h)
		}
	}
}

func TestCodeForms(t *testing.T) {
	for in, want := range map[string]string{ // tin danh sách
		"GRLTST01": "GRLTST01", "GRLTSTAB_1": "GRLTSTAB", "grltst01_12": "GRLTST01", "VNGH80000000001": "VNGH80000000001",
		"ICT26TEST01": "ICT26TEST01", "ICT26TEST01_2": "ICT26TEST01", "kiemtra_1": "", "0900000001": "", "GRLTST01_123": "", "GRLTST01_": "",
	} {
		if got := orderCode(in, true); got != want {
			t.Errorf("orderCode(%q) = %q", in, got)
		}
	}
	for in, want := range map[string]string{"GRLTST01": "", "GRLTST01_2": "", "GRLTST": "thiếu 2 ký tự", "GRLTST0123": "thừa 2 ký tự",
		"VNGH8000000000": "thiếu 1 ký tự", "VNGH8000000000A": "lẫn chữ", "GRLTST-1": "ký tự lạ", "ABC12345": "", "ICT26TEST0": "thiếu 1"} {
		if got := codeFault(in); (want == "") != (got == "") || !strings.Contains(got, want) {
			t.Errorf("codeFault(%q) = %q", in, got)
		}
	}
	for in, want := range map[string]bool{"VNGH80000000001": true, "ICT26TEST01": true, "GRLTST01_1": true, "29H12345": false, "26C12250001ABC": false, "ICT12": false} {
		if got := oneCode(in) != ""; got != want {
			t.Errorf("oneCode(%q) = %v", in, got)
		}
	}
	l, ok := listParse("GRLTSTAB\nVNGH80000000001\n\n\nICT26TEST01\nGRLTSTAC_1\nGRLTSTAC_2\nVNGH8000000000\nGRLTSTAB", false)
	if !ok || strings.Join(l.Codes, " ") != "GRLTSTAB VNGH80000000001 ICT26TEST01 GRLTSTAC" || l.Dup != 1 || len(l.Bad) != 1 || len(l.Parts) != 1 {
		t.Errorf("%+v", l)
	}
	if s := strings.Join(listSkipped(l), "\n"); !strings.Contains(s, "thiếu 1 ký tự") || !strings.Contains(s, "đủ các kiện của đơn: <code>GRLTSTAC</code>") {
		t.Error(s)
	}
	if got := orderCodesIn("GRLTST01_2 tới đâu rồi"); len(got) != 1 || got[0] != "GRLTST01" {
		t.Error("tra đơn bỏ số kiện:", got)
	}
	if got := intemIntent("in giúp GRLTST01_2"); len(got) != 1 || got[0] != "GRLTST01" {
		t.Error("câu in bỏ số kiện:", got)
	}
	if s := strings.Join(listBadText([]string{"GRLTST0O", "GRLXYXYX"}, []string{"x", "x"}), "\n"); !strings.Contains(s, "Xem lại <code>GRLTST0O</code>:") {
		t.Error(s)
	}
}

// pages: GHN giả — mỗi mã 1 trang tem. Mã không có trong bảng: GHN từ chối.
func (r *listRig) pages(t *testing.T, m map[string][]byte) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		var b map[string]string
		raw, _ := io.ReadAll(q.Body)
		_ = json.Unmarshal(raw, &b)
		if m[b["order_codes"]] == nil {
			_, _ = w.Write([]byte(`{"code":400,"message":"Đơn không tồn tại"}`))
			return
		}
		_, _ = w.Write([]byte(`{"code":0,"data":"https://online-gateway.ghn.vn/a5/public-api/print80x80?token=` + b["order_codes"] + `","status":"OK"}`))
	}))
	t.Cleanup(srv.Close)
	intemBase = srv.URL
	intemSnap = func(link string) ([]byte, error) { return m[link[strings.LastIndex(link, "=")+1:]], nil }
}

// GHN trả mấy tờ in mấy tờ. Mã có đuôi: gửi mã đơn, mỗi đơn 1 bộ.
func TestListPrintsWhatGHNReturns(t *testing.T) {
	r := newListRig(t)
	r.pages(t, map[string][]byte{"GRLTSTAA": pageOf(1), "GRLTSTCK": pageOf(1, 1, 1), "GRLTSTKK": pageOf(1, 2),
		"GRLTSTTT": pngOf(300, 300, image.Rectangle{})})
	who := teamWho()
	who.text = "/in GRLTSTAA\nGRLTSTCK\nGRLTSTKK_2\nGRLTSTKK_1\nGRLTSTTT\nGRLTSTKK_2"
	r.wait(intemReply(r.cfg, who, strings.Fields(who.text)[1:], time.Now()))
	if g := r.got(); g != "GRLTSTAA GRLTSTCK GRLTSTCK GRLTSTCK GRLTSTKK GRLTSTKK" {
		t.Error(g)
	}
	s := r.log()
	for _, w := range []string{"3/4 đơn", "GRLTSTCK\\u003c/code\\u003e (3)", "GRLTSTKK\\u003c/code\\u003e (2)", "6 tờ", "trang tem trắng", "Mã có số kiện", "dòng trùng"} {
		if !strings.Contains(s, w) {
			t.Errorf("thiếu %q", w)
		}
	}
	if n := len(loadSoIn()); n != 6 {
		t.Error("sổ in ghi từng tờ:", n)
	}
}

func TestTallPageRetake(t *testing.T) {
	r := newListRig(t)
	full := pageOf(1, 2, 3, 4)
	img, _ := png.Decode(bytes.NewReader(full))
	cutImg := image.NewRGBA(image.Rect(0, 0, img.Bounds().Dx(), 1500)) // khung chụp thấp: cụt đáy
	draw.Draw(cutImg, cutImg.Bounds(), img, image.Point{}, draw.Src)
	cutImg.Set(300, 1499, color.Black)
	var b bytes.Buffer
	_ = png.Encode(&b, cutImg)
	r.pages(t, map[string][]byte{"GRLTSTAA": b.Bytes()})
	old := intemSnapTall
	intemSnapTall = func(string) ([]byte, error) { return full, nil }
	defer func() { intemSnapTall = old }()
	if s, err := temGet(r.cfg, "GRLTSTAA"); err != nil || len(s.pages()) != 4 {
		t.Error(err, len(s.pages()))
	}
}
