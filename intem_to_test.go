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
func pageOf(marks ...int) []byte {
	const w, h, gap = 600, 560, 40
	img := image.NewRGBA(image.Rect(0, 0, w+100, len(marks)*(h+gap)+200))
	draw.Draw(img, img.Bounds(), image.White, image.Point{}, draw.Src)
	fill := func(x, y, dx, dy int) {
		draw.Draw(img, image.Rect(x, y, x+dx, y+dy), image.Black, image.Point{}, draw.Src)
	}
	for i, m := range marks {
		x, y := 50, 100+i*(h+gap)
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

func pickOf(t *testing.T, page []byte, part int) (n int, ck bool, parts int, note string) {
	t.Helper()
	img, err := png.Decode(bytes.NewReader(page))
	if err != nil {
		t.Fatal(err)
	}
	out, ck, parts, note := sheetPick(sheetSplit(img), part)
	return len(out), ck, parts, note
}

func TestSheetPick(t *testing.T) {
	for _, c := range []struct {
		name  string
		page  []byte
		part  int
		n     int
		ck    bool
		parts int
	}{
		{"thường", pageOf(1), 0, 1, false, 1},
		{"CK 2 tờ", pageOf(1, 1), 0, 2, true, 1},
		{"CK 3 tờ vẫn in 2", pageOf(1, 1, 1), 0, 2, true, 1},
		{"2 kiện", pageOf(1, 2), 0, 2, false, 2},
		{"3 kiện", pageOf(1, 2, 3), 0, 3, false, 3},
		{"8 kiện", pageOf(1, 2, 3, 4, 5, 6, 7, 8), 0, 8, false, 8},
		{"kiện thứ 2 / 3", pageOf(1, 2, 3), 2, 1, false, 3},
		{"2 kiện CK", pageOf(1, 1, 2, 2), 0, 4, true, 2},
		{"kiện 2 của đơn CK", pageOf(1, 1, 2, 2), 2, 2, true, 2},
		{"kiện quá số", pageOf(1, 2), 3, 0, false, 2},
		{"không tách kiện", pageOf(1), 2, 1, false, 1},
	} {
		n, ck, parts, note := pickOf(t, c.page, c.part)
		if n != c.n || ck != c.ck || parts != c.parts || (n == 0) != (note != "") {
			t.Errorf("%s: %d tờ, CK %v, %d kiện, %q", c.name, n, ck, parts, note)
		}
	}
	// lấy đúng tờ của kiện 2, không phải kiện khác
	img, _ := png.Decode(bytes.NewReader(pageOf(1, 2, 3)))
	all := sheetSplit(img)
	got, _, _, _ := sheetPick(all, 2)
	if !sheetEqual(got[0], all[1]) || sheetEqual(got[0], all[0]) || sheetEqual(got[0], all[2]) {
		t.Error("lấy nhầm tờ")
	}
}

func TestCodeForms(t *testing.T) {
	for in, want := range map[string]string{ // tin danh sách
		"GRLTST01": "GRLTST01", "GRLTSTAB_1": "GRLTSTAB_1", "grltst01_12": "GRLTST01_12", "VNGH80000000001": "VNGH80000000001",
		"ICT26TEST01": "ICT26TEST01", "ICT26TEST01_2": "ICT26TEST01_2", "kiemtra_1": "", "0900000001": "", "GRLTST01_123": "", "GRLTST01_": "",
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
	if !ok || strings.Join(l.Codes, " ") != "GRLTSTAB VNGH80000000001 ICT26TEST01 GRLTSTAC_1 GRLTSTAC_2" || l.Dup != 1 || len(l.Bad) != 1 {
		t.Errorf("%+v", l)
	}
	if s := strings.Join(listSkipped(l), "\n"); !strings.Contains(s, "thiếu 1 ký tự") {
		t.Error(s)
	}
	if got := orderCodesIn("GRLTST01_2 tới đâu rồi"); len(got) != 1 || got[0] != "GRLTST01" {
		t.Error("tra đơn bỏ số kiện:", got)
	}
	if got := intemIntent("in giúp GRLTST01_2"); len(got) != 1 || got[0] != "GRLTST01_2" {
		t.Error("câu in giữ số kiện:", got)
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

func TestListPrintsByKind(t *testing.T) {
	r := newListRig(t)
	r.pages(t, map[string][]byte{"GRLTSTAA": pageOf(1), "GRLTSTCK": pageOf(1, 1, 1), "GRLTSTKK": pageOf(1, 2, 3), "GRLTSTMM": pageOf(1), "GRLTSTBB_2": pageOf(5),
		"GRLTSTTT": pngOf(300, 300, image.Rectangle{})})
	who := teamWho()
	who.text = "/in GRLTSTAA\nGRLTSTCK\nGRLTSTKK_2\nGRLTSTKK\nGRLTSTMM_1\nGRLTSTBB_2\nGRLTSTTT\nGRLTSTKK_9"
	r.wait(intemReply(r.cfg, who, strings.Fields(who.text)[1:], time.Now()))
	if g := r.got(); g != "GRLTSTAA GRLTSTCK GRLTSTCK GRLTSTKK_2 GRLTSTKK GRLTSTKK GRLTSTKK GRLTSTMM_1 GRLTSTBB_2" {
		t.Error(g)
	}
	s := r.log()
	for _, w := range []string{"6/8 đơn", "CK in 2 tem", "3 kiện", "9 tờ", "không tách tem kiện 1", "trang tem trắng", "đơn chỉ có 3 kiện"} {
		if !strings.Contains(s, w) {
			t.Errorf("thiếu %q", w)
		}
	}
	if strings.Contains(s, "GRLTSTBB_2\\u003c/b\\u003e: GHN không tách") {
		t.Error("GHN nhận mã kiện thì không cảnh báo")
	}
	if n := len(loadSoIn()); n != 9+0 {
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
	if s, err := temGet(r.cfg, "GRLTSTAA"); err != nil || len(s.pages()) != 4 || s.part != 4 {
		t.Error(err, len(s.pages()), s.part)
	}
}

// Chrome vẽ lệch 1 điểm ở vài dòng thì vẫn là cùng 1 tem; khác 1 nét chữ số thì không.
func TestSheetEqualDrift(t *testing.T) {
	sheet := func(drift, extra int) image.Image {
		img := image.NewRGBA(image.Rect(0, 0, 300, 300))
		draw.Draw(img, img.Bounds(), image.White, image.Point{}, draw.Src)
		for i, r := range []image.Rectangle{image.Rect(20, 20, 200, 40), image.Rect(20, 80, 280, 160), image.Rect(40, 200, 52, 216)} {
			draw.Draw(img, r.Add(image.Pt(0, drift*(i%2))), image.Black, image.Point{}, draw.Src)
		}
		draw.Draw(img, image.Rect(60, 200, 60+extra, 212), image.Black, image.Point{}, draw.Src)
		return img
	}
	if !sheetEqual(sheet(0, 0), sheet(1, 0)) || !sheetEqual(sheet(0, 0), sheet(-1, 0)) {
		t.Error("lệch 1 điểm là do Chrome vẽ")
	}
	if sheetEqual(sheet(0, 0), sheet(0, 3)) || sheetEqual(sheet(0, 3), sheet(1, 0)) {
		t.Error("thêm 1 nét là tem khác")
	}
}
