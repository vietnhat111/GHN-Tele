package main

// Dự phòng cho intem_trang.go (từ 2.120.0).
// 📦 GHN trả về mấy tờ thì in đúng mấy tờ (2.107.1). Cồng kềnh, nhiều kiện: GHN tự lo, bot không tự thêm bớt. Phần ở đây chỉ cắt trang tem thành từng tờ để máy in in lần lượt.
// Lõi thuần: sheetRows, sheetStep, sheetSplit.

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"time"
)

const (
	copyMatchMax = 0.12 // độ lệch trung bình (so với mật độ đen trung bình) để coi 2 đoạn cùng 1 kiểu tem
	sheetTall    = 1.5  // cao hơn bấy nhiêu lần bề ngang thì chắc chắn trên 1 tờ (tem gần vuông)
	sheetRatio   = 1.07 // tem GHN cao chừng 0,95 tới 1,15 lần bề ngang
	sheetSeek    = 5    // chia đều: tìm khe trắng quanh chỗ cắt dự kiến, trong 1/5 tờ
	sheetNudge   = 12   // thấy khoảng lặp mà chỗ cắt chạm chữ: chỉ xê dịch trong 1/12
	sheetEdge    = 4    // nội dung sát mép ảnh → trang bị cụt, chụp lại cao hơn
	snapTallH    = 7200 // đủ khoảng 10 tờ
)

var intemSnapTall = func(link string) ([]byte, error) { return snapPage(link, snapW, snapTallH) }

// temShot: tem của 1 mã. png là tờ đầu (để xem), more là các tờ còn lại phải in.
type temShot struct {
	code string
	png  []byte
	more [][]byte
}

func (s temShot) pages() [][]byte { return append([][]byte{s.png}, s.more...) }

// tag: ghi thêm sau mã trong tin nhắn.
func (s temShot) tag() string {
	if n := len(s.more) + 1; n > 1 {
		return fmt.Sprintf(" · GHN trả %d tờ", n)
	}
	return ""
}

// rowInk: thuần — số điểm đen mỗi hàng, và bề ngang phần có chữ.
func rowInk(img image.Image) (prof []int, width int) {
	b, in := img.Bounds(), inkBox(img)
	prof = make([]int, b.Dy())
	for y := in.Min.Y; y < in.Max.Y; y++ {
		for x := in.Min.X; x < in.Max.X; x++ {
			if grayAt(img, x, y) < snapWhiteness {
				prof[y-b.Min.Y]++
			}
		}
	}
	return prof, in.Dx()
}

// sheetStep: thuần — khoảng cách giữa 2 tờ xếp dọc: tìm khoảng lặp P mà hàng y và y+P gần như trùng nhau. 0 = không thấy.
// Khoảng lặp có thể là cả 1 kiện 2 tờ (GHN chừa giữa 2 kiện khác giữa 2 tờ), nên sheetRows phải xét lại từng đoạn.
func sheetStep(prof []int, width int) int {
	h, total := len(prof), 0
	for _, n := range prof {
		total += n
	}
	if total == 0 {
		return 0
	}
	mean := float64(total) / float64(h)
	low := min(h/4, width*4/5) // trên 4 tờ: 1 tờ tem gần vuông, không thấp hơn 4/5 bề ngang
	best, bestP := math.MaxFloat64, 0
	scores := make([]float64, h)
	for p := max(low, 1); p <= h*3/4; p++ {
		d := 0
		for y := 0; y+p < h; y++ {
			d += max(prof[y]-prof[y+p], prof[y+p]-prof[y])
		}
		sc := float64(d) / float64(h-p) / mean
		if scores[p] = sc; sc < best {
			best, bestP = sc, p
		}
	}
	if bestP == 0 || best > copyMatchMax {
		return 0
	}
	for p := max(low, 1); p < bestP; p++ { // 3 tờ: khoảng lặp nhỏ nhất (1 tờ) cũng khớp gần bằng
		if scores[p] <= best*1.3+0.02 && scores[p] <= copyMatchMax {
			return p
		}
	}
	return bestP
}

// toGray: ảnh xám, đọc từng điểm nhanh hơn nhiều so với ảnh màu.
func toGray(img image.Image) *image.Gray {
	if g, ok := img.(*image.Gray); ok {
		return g
	}
	b := img.Bounds()
	g := image.NewGray(b)
	switch m := img.(type) {
	case *image.NRGBA:
		for y := b.Min.Y; y < b.Max.Y; y++ {
			in, out := m.Pix[m.PixOffset(b.Min.X, y):], g.Pix[g.PixOffset(b.Min.X, y):]
			for x := 0; x < b.Dx(); x++ {
				a := uint32(in[x*4+3])
				v := (19595*uint32(in[x*4]) + 38470*uint32(in[x*4+1]) + 7471*uint32(in[x*4+2]) + 1<<15) >> 16
				out[x] = uint8((v*a + 255*(255-a) + 127) / 255) // trong suốt = giấy trắng
			}
		}
	case *image.RGBA:
		for y := b.Min.Y; y < b.Max.Y; y++ {
			in, out := m.Pix[m.PixOffset(b.Min.X, y):], g.Pix[g.PixOffset(b.Min.X, y):]
			for x := 0; x < b.Dx(); x++ {
				out[x] = uint8((19595*uint32(in[x*4]) + 38470*uint32(in[x*4+1]) + 7471*uint32(in[x*4+2]) + 1<<15) >> 16)
			}
		}
	default:
		draw.Draw(g, b, img, b.Min, draw.Src)
	}
	return g
}

// pngFast: PNG nén nhẹ, để không chờ nén.
func pngFast(img image.Image) ([]byte, error) {
	var buf bytes.Buffer
	err := (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&buf, img)
	return buf.Bytes(), err
}

func grayAt(img image.Image, x, y int) uint8 {
	if g, ok := img.(*image.Gray); ok {
		return g.Pix[g.PixOffset(x, y)]
	}
	return color.GrayModel.Convert(img.At(x, y)).(color.Gray).Y
}

// sheetRows: thuần — các khoảng hàng [từ, tới) của từng tờ. Cắt ra 1 đoạn đầu rồi xét lại cả 2 phần, tới khi không phần nào
// còn cao quá 1 tờ: dù khoảng cách giữa các tờ không đều cũng không có 2 tờ dính nhau trên 1 giấy.
func sheetRows(prof []int, width, lo, hi int) [][2]int {
	for lo < hi && prof[lo] == 0 {
		lo++
	}
	for hi > lo && prof[hi-1] == 0 {
		hi--
	}
	h := hi - lo
	if h == 0 {
		return nil
	}
	if float64(h) <= sheetTall*float64(width) {
		return [][2]int{{lo, hi}}
	}
	at, near := sheetStep(prof[lo:hi], width), sheetNudge
	if at == 0 { // các tờ khác hẳn nhau: chia đều theo cỡ 1 tờ
		n := max(int(math.Round(float64(h)/(sheetRatio*float64(width)))), 2)
		at, near = h/n, sheetSeek
	}
	at += lo
	if near == sheetSeek || prof[at-1] != 0 { // chỗ cắt chạm chữ → dời vào khe trắng rộng nhất quanh đó
		at = widestGap(prof, at, (at-lo)/near, hi)
	}
	return append(sheetRows(prof, width, lo, at), sheetRows(prof, width, at, hi)...)
}

// widestGap: thuần — giữa khe trắng rộng nhất cách at không quá reach hàng. Không có khe thì vẫn cắt ở at.
func widestGap(prof []int, at, reach, hi int) int {
	best, out, run := 0, at, 0
	for y := max(at-reach, 1); y < min(at+reach, hi); y++ {
		if prof[y] != 0 {
			run = 0
			continue
		}
		if run++; run > best {
			best, out = run, y-run/2
		}
	}
	return out
}

// sheetSplit: thuần — cắt trang thành từng tờ, từ trên xuống.
func sheetSplit(img image.Image) (out []image.Image) {
	img = cropWhitePad(toGray(img), 0)
	b := img.Bounds()
	prof, width := rowInk(img)
	for _, r := range sheetRows(prof, width, 0, len(prof)) {
		s := image.NewGray(image.Rect(0, 0, b.Dx(), r[1]-r[0]))
		draw.Draw(s, s.Bounds(), img, image.Pt(b.Min.X, b.Min.Y+r[0]), draw.Src)
		out = append(out, s)
	}
	return out
}

var errBlankTem = errors.New("GHN trả về trang tem trắng")

// temPage: chụp trang tem, trả ảnh cả trang.
func temPage(link string) (image.Image, error) {
	raw, err := intemSnap(link)
	if err != nil {
		return nil, err
	}
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, errors.New("ảnh chụp tem hỏng")
	}
	img = toGray(img)
	in, all := inkBox(img), img.Bounds()
	if in.Empty() {
		return nil, errBlankTem
	}
	if in.Min.Y-all.Min.Y < sheetEdge || all.Max.Y-in.Max.Y < sheetEdge { // đơn nhiều kiện: trang dài hơn khung chụp
		if raw, err := intemSnapTall(link); err == nil {
			if tall, err := png.Decode(bytes.NewReader(raw)); err == nil && !inkBox(tall).Empty() {
				return tall, nil
			}
		}
		logf("[in] Trang tem dài, chụp lại không được, dùng ảnh đầu")
	}
	return img, nil
}

// temLoad: lấy tem 1 mã từ GHN, đủ mọi tờ GHN trả về.
func temLoad(cfg Config, code string) (s temShot, err error) {
	link, err := intemFetch(cfg, code)
	if err != nil {
		return s, err
	}
	sheets, err := temSheets(link, time.Now())
	if err != nil {
		return s, fmt.Errorf("chưa chụp được tem: %w", err)
	}
	s.code = code
	for i, p := range sheets {
		b, err := pngFast(p)
		if err != nil {
			return s, err
		}
		if i == 0 {
			s.png = b
		} else {
			s.more = append(s.more, b)
		}
	}
	return s, nil
}
