package main

// 📦 GHN trả về mấy tờ thì in đúng mấy tờ (2.107.1). Cồng kềnh, nhiều kiện, mã có đuôi _1 _2: GHN tự lo, bot gửi nguyên mã
// và không tự thêm bớt. Phần ở đây chỉ cắt trang tem thành từng tờ để máy in in lần lượt.
// Lõi thuần: sheetStep, sheetSplit.

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
)

const (
	copyMatchMax = 0.12 // độ lệch trung bình (so với mật độ đen trung bình) để coi 2 đoạn cùng 1 kiểu tem
	sheetTall    = 1.5  // cao hơn bấy nhiêu lần bề ngang thì chắc chắn trên 1 tờ (tem gần vuông)
	sheetSeek    = 5    // tìm khe trắng quanh chỗ cắt dự kiến, trong 1/5 tờ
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
		return fmt.Sprintf(" (%d tem)", n)
	}
	return ""
}

// sheetStep: thuần — khoảng cách giữa 2 tờ xếp dọc: đếm điểm đen mỗi hàng, tìm khoảng lặp mà hàng y và y+P gần như
// trùng nhau. 0 = chỉ có 1 tờ. Ảnh đã cắt sát nội dung.
func sheetStep(img image.Image) int {
	b := img.Bounds()
	h := b.Dy()
	if h < 200 {
		return 0
	}
	prof := make([]float64, h)
	total := 0.0
	for y := 0; y < h; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if grayAt(img, x, b.Min.Y+y) < snapWhiteness {
				prof[y]++
			}
		}
		total += prof[y]
	}
	if total == 0 {
		return 0
	}
	mean := total / float64(h)
	low := h / 4
	if tall := b.Dx() * 4 / 5; low > tall { // trên 4 tờ: 1 tờ tem gần vuông, không thấp hơn 4/5 bề ngang
		low = tall
	}
	best, bestP := math.MaxFloat64, 0
	scores := map[int]float64{}
	for p := low; p <= h*3/4; p++ {
		d := 0.0
		for y := 0; y+p < h; y++ {
			d += math.Abs(prof[y] - prof[y+p])
		}
		sc := d / float64(h-p) / mean
		if scores[p] = sc; sc < best {
			best, bestP = sc, p
		}
	}
	if bestP == 0 || best > copyMatchMax {
		return 0
	}
	for p := low; p < bestP; p++ { // 3 tờ: khoảng lặp nhỏ nhất (1 tờ) cũng khớp gần bằng
		if scores[p] <= best*1.3+0.02 && scores[p] <= copyMatchMax {
			return p
		}
	}
	return bestP
}

func grayAt(img image.Image, x, y int) uint8 {
	return color.GrayModel.Convert(img.At(x, y)).(color.Gray).Y
}

// sheetSplit: thuần — cắt trang thành từng tờ, từ trên xuống.
func sheetSplit(img image.Image) (out []image.Image) {
	img = cropWhitePad(img, 0)
	b := img.Bounds()
	var cuts []int
	if p := sheetStep(img); p > 0 {
		for y := p; b.Dy()-y > p*3/10; y += p { // mẩu cuối quá thấp không phải 1 tờ
			cuts = append(cuts, y)
		}
	} else if float64(b.Dy()) > sheetTall*float64(b.Dx()) {
		cuts = sheetGaps(img)
	}
	y := 0
	for _, end := range append(cuts, b.Dy()) {
		s := image.NewRGBA(image.Rect(0, 0, b.Dx(), end-y))
		draw.Draw(s, s.Bounds(), img, image.Pt(b.Min.X, b.Min.Y+y), draw.Src)
		out = append(out, s)
		y = end
	}
	return out
}

// sheetGaps: thuần — các tờ khác hẳn nhau nên không thấy khoảng lặp: chia đều theo bề ngang, cắt ở khe trắng rộng nhất
// gần chỗ chia.
func sheetGaps(img image.Image) (cuts []int) {
	b := img.Bounds()
	n := int(math.Round(float64(b.Dy()) / float64(b.Dx())))
	if n < 2 {
		n = 2
	}
	blank := func(y int) bool {
		for x := b.Min.X; x < b.Max.X; x++ {
			if grayAt(img, x, b.Min.Y+y) < snapWhiteness {
				return false
			}
		}
		return true
	}
	each := b.Dy() / n
	for k := 1; k < n; k++ {
		best, at, run := 0, k*b.Dy()/n, 0
		for y := at - each/sheetSeek; y < at+each/sheetSeek; y++ {
			if !blank(y) {
				run = 0
				continue
			}
			if run++; run > best {
				best = run
				cuts = append(cuts[:k-1], y-run/2)
			}
		}
		if best == 0 {
			cuts = append(cuts[:k-1], at)
		}
	}
	return cuts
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

// temLoad: lấy tem 1 mã từ GHN, nguyên mã người dùng gửi, đủ mọi tờ GHN trả về.
func temLoad(cfg Config, code string) (s temShot, err error) {
	link, err := intemFetch(cfg, code)
	if err != nil {
		if base, part := codeSplit(code); part > 0 {
			err = fmt.Errorf("%w. Mã có số kiện GHN không nhận thì gửi %s để in cả đơn", err, base)
		}
		return s, err
	}
	img, err := temPage(link)
	if err != nil {
		return s, fmt.Errorf("chưa chụp được tem: %w", err)
	}
	s.code = code
	for i, p := range sheetSplit(img) {
		var buf bytes.Buffer
		if err := png.Encode(&buf, padWhite(p)); err != nil {
			return s, err
		}
		if i == 0 {
			s.png = buf.Bytes()
		} else {
			s.more = append(s.more, buf.Bytes())
		}
	}
	return s, nil
}
