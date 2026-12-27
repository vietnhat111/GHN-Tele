package main

// 📦 Trang tem GHN có mấy tờ thì in mấy (2.107.0). Trang tem của GHN tự nói lên loại đơn:
//   1 tờ                    → đơn thường, in 1;
//   nhiều tờ giống hệt nhau → cồng kềnh (CK), in ckCopies;
//   nhiều tờ khác nhau      → đơn nhiều kiện, mỗi tờ 1 kiện. Mã có đuôi _2 thì chỉ lấy tờ thứ 2.
// Lõi thuần: sheetStep, sheetSplit, sheetPick.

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
	ckCopies     = 2    // đơn cồng kềnh dán 2 tem
	copyMatchMax = 0.12 // độ lệch trung bình (so với mật độ đen trung bình) để coi 2 đoạn cùng 1 kiểu tem
	sheetTile    = 12   // cạnh ô so sánh (điểm ảnh)
	sheetSame    = 13   // 1 ô khác không quá ngần này điểm (1 hàng) → coi như giống
	sheetShift   = 2    // mỗi ô được dịch dọc ngần này điểm khi so
	sheetInk     = 128
	sheetEdge    = 4    // nội dung sát mép ảnh → trang bị cụt, chụp lại cao hơn
	snapTallH    = 7200 // đủ khoảng 10 tờ
)

var intemSnapTall = func(link string) ([]byte, error) { return snapPage(link, snapW, snapTallH) }

// temShot: tem của 1 mã. png là tờ đầu (để xem), more là các tờ còn lại phải in.
type temShot struct {
	code string
	png  []byte
	more [][]byte
	ck   bool   // cồng kềnh
	part int    // số kiện, khi in cả đơn nhiều kiện
	note string // điều cần nhắn kèm
}

func (s temShot) pages() [][]byte { return append([][]byte{s.png}, s.more...) }

// tag: ghi thêm sau mã trong tin nhắn.
func (s temShot) tag() string {
	t := ""
	if s.part > 1 {
		t += fmt.Sprintf(", %d kiện", s.part)
	}
	if s.ck {
		t += ", CK"
	}
	if n := len(s.more) + 1; n > 1 {
		t += fmt.Sprintf(", %d tem", n)
	}
	if t == "" {
		return ""
	}
	return " (" + t[2:] + ")"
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
	b, p := img.Bounds(), sheetStep(img)
	if p == 0 {
		return []image.Image{img}
	}
	for y := 0; y < b.Dy() && b.Dy()-y > p*3/10; y += p { // mẩu cuối quá thấp không phải 1 tờ
		s := image.NewRGBA(image.Rect(0, 0, b.Dx(), min(p, b.Dy()-y)))
		draw.Draw(s, s.Bounds(), img, image.Pt(b.Min.X, b.Min.Y+y), draw.Src)
		out = append(out, s)
	}
	return out
}

// sheetEqual: thuần — 2 tờ cùng nội dung. Chrome vẽ mỗi tờ có thể lệch nửa điểm ảnh làm từng dòng xê lên xuống 1–2 điểm,
// nên so từng ô nhỏ: ô được dịch dọc cho khớp nhất rồi mới đếm điểm khác. Khác 1 chữ số thì có ô không khớp nổi.
func sheetEqual(a, b image.Image) bool {
	pa, pb := inkOf(a), inkOf(b)
	for y := 0; y < max(pa.h, pb.h); y += sheetTile / 2 {
		for x := 0; x < max(pa.w, pb.w); x += sheetTile / 2 {
			best := sheetTile * sheetTile
			for d := 0; d <= 2*sheetShift && best > sheetSame; d++ {
				best = min(best, pa.tileDiff(pb, x, y, (d+1)/2*(1-d%2*2))) // 0, -1, 1, -2, 2
			}
			if best > sheetSame {
				return false
			}
		}
	}
	return true
}

// inkMap: các điểm đen của 1 tờ.
type inkMap struct {
	w, h int
	bits []bool
}

func inkOf(m image.Image) inkMap {
	r := m.Bounds()
	k := inkMap{r.Dx(), r.Dy(), make([]bool, r.Dx()*r.Dy())}
	for y := 0; y < k.h; y++ {
		for x := 0; x < k.w; x++ {
			k.bits[y*k.w+x] = grayAt(m, r.Min.X+x, r.Min.Y+y) < sheetInk
		}
	}
	return k
}

func (k inkMap) at(x, y int) bool { return x < k.w && y >= 0 && y < k.h && k.bits[y*k.w+x] }

// tileDiff: số điểm khác nhau trong ô (x, y), o dịch d hàng.
func (k inkMap) tileDiff(o inkMap, x, y, d int) (n int) {
	for yy := y; yy < y+sheetTile; yy++ {
		for xx := x; xx < x+sheetTile; xx++ {
			if k.at(xx, yy) != o.at(xx, yy+d) {
				n++
			}
		}
	}
	return n
}

// sheetPick: thuần — chọn các tờ phải in. part = số kiện trong đuôi mã, 0 = cả đơn.
func sheetPick(sheets []image.Image, part int) (out []image.Image, ck bool, parts int, note string) {
	var uniq []image.Image
	for _, s := range sheets {
		same := false
		for _, u := range uniq {
			if sheetEqual(u, s) {
				same = true
				break
			}
		}
		if same {
			ck = true
		} else {
			uniq = append(uniq, s)
		}
	}
	if parts = len(uniq); part > 0 && parts > 1 {
		if part > parts {
			return nil, ck, parts, fmt.Sprintf("đơn chỉ có %d kiện", parts)
		}
		uniq = uniq[part-1 : part]
	}
	for _, u := range uniq {
		for k := 0; k < 1 || ck && k < ckCopies; k++ {
			out = append(out, u)
		}
	}
	return out, ck, parts, ""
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

// temSheets: chụp trang tem rồi chọn các tờ phải in.
func temSheets(code, link string, part int) (s temShot, err error) {
	img, err := temPage(link)
	if err != nil {
		return s, err
	}
	sheets := sheetSplit(img)
	pick, ck, parts, note := sheetPick(sheets, part)
	if len(sheets) > 1 {
		logf("[in] Tem %s: trang có %d tờ, %d tờ khác nhau, CK %v", code, len(sheets), parts, ck)
	}
	if len(pick) == 0 {
		return s, errors.New(note)
	}
	s = temShot{code: code, ck: ck}
	if part == 0 {
		s.part = parts
	}
	for i, p := range pick {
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
	if part > 0 && parts == 1 {
		s.note = "chung" // trang không tách theo kiện
	}
	return s, nil
}

// temLoad: lấy tem 1 mã từ GHN. Mã có đuôi kiện: hỏi đúng mã đó trước, GHN không nhận thì lấy từ tem của cả đơn.
func temLoad(cfg Config, code string) (temShot, error) {
	base, part := codeSplit(code)
	if part > 0 {
		if link, err := intemFetch(cfg, code); err == nil {
			if s, err := temSheets(code, link, part); err == nil {
				s.note = "" // GHN nhận mã kiện: đúng tem của kiện đó
				return s, nil
			}
		}
	}
	link, err := intemFetch(cfg, base)
	if err != nil {
		return temShot{}, err
	}
	s, err := temSheets(code, link, part)
	if err != nil {
		return s, fmt.Errorf("chưa chụp được tem: %w", err)
	}
	if s.note != "" {
		s.note = fmt.Sprintf("⚠️ <b>%s</b>: GHN không tách tem kiện %d, em in tem chung của đơn.", esc(code), part)
	}
	return s, nil
}
