package vach

// 📷 Đọc mã vạch trong ảnh chụp bằng điện thoại: nghiêng, cong, tối một bên, hơi nhoè, giấy xước.
//  1. Tìm các vùng có vạch song song (photo_vung.go).
//  2. Kẻ nhiều đường ngang mỗi vùng, mỗi điểm lấy trung bình dọc theo vạch để mất lấm tấm.
//  3. So hình từng ký hiệu (photo_khop.go): chịu được vạch mảnh chỉ còn là vệt xám.
// 1 mã chỉ được nhận khi nhiều đường đọc giống nhau: thà không đọc được còn hơn đọc nhầm.

import (
	"math"
	"sort"
)

const (
	photoSide  = 2000 // ảnh to hơn thì thu lại cho nhanh
	photoRows  = 13   // số đường kẻ qua 1 vùng, kẻ từ giữa ra
	photoQuit  = 7    // ngần này đường mà chưa thấy gì thì không phải mã vạch
	photoThick = .1   // mỗi đường dày ngần này phần chiều cao vùng, mỗi bên
	photoLight = 24   // sáng tối quanh đó chênh ít hơn thế này là nền trơn
	photoVotes = 3    // ít nhất ngần này đường đọc giống nhau
	photoBeat  = 3    // và gấp ngần này lần cách đọc khác ở cùng chỗ
	photoFull  = .65  // mã chiếm chừng này bề ngang vùng thì khỏi tìm mã thứ hai cạnh nó
)

// Gray: ảnh xám, 0 = đen.
type Gray struct {
	W, H int
	Pix  []uint8
}

func (g Gray) shrink() Gray {
	k := (max(g.W, g.H) + photoSide - 1) / photoSide
	if k <= 1 {
		return g
	}
	o := Gray{W: g.W / k, H: g.H / k}
	o.Pix = make([]uint8, o.W*o.H)
	for y := 0; y < o.H; y++ {
		for x := 0; x < o.W; x++ {
			sum := 0
			for yy := y * k; yy < y*k+k; yy++ {
				for _, v := range g.Pix[yy*g.W+x*k : yy*g.W+x*k+k] {
					sum += int(v)
				}
			}
			o.Pix[y*o.W+x] = uint8(sum / (k * k))
		}
	}
	return o
}

// at: độ sáng ở vị trí lẻ, nội suy giữa 4 điểm ảnh. Ngoài ảnh thì lấy mép.
func (g Gray) at(x, y float64) float64 {
	x = math.Min(math.Max(x, 0), float64(g.W-1))
	y = math.Min(math.Max(y, 0), float64(g.H-1))
	ix, iy := min(int(x), max(g.W-2, 0)), min(int(y), max(g.H-2, 0))
	fx, fy := x-float64(ix), y-float64(iy)
	k, r, d := iy*g.W+ix, min(1, g.W-1), g.W*min(1, g.H-1)
	top := float64(g.Pix[k])*(1-fx) + float64(g.Pix[k+r])*fx
	low := float64(g.Pix[k+d])*(1-fx) + float64(g.Pix[k+d+r])*fx
	return top*(1-fy) + low*fy
}

// Found: 1 mã trong ảnh. X, Y = tâm mã, tính theo ảnh gốc.
type Found struct {
	Text string
	X, Y float64
}

// Photo: các mã đọc được trong ảnh, từ trên xuống. Cùng 1 mã ở nhiều chỗ chỉ kể 1 lần.
func Photo(g Gray) (out []string) {
	for _, f := range Find(g) {
		out = append(out, f.Text)
	}
	return out
}

// Find: như Photo, kèm chỗ của mã.
func Find(g Gray) (out []Found) {
	if g.W < photoBlock*3 || g.H < photoBlock*3 || len(g.Pix) < g.W*g.H {
		return nil
	}
	big := g.W
	g = g.shrink()
	k := float64(big / g.W)
	done := map[string]bool{}
	for _, z := range g.zones(false) {
		for _, c := range g.readZone(z) {
			if !done[c] {
				done[c] = true
				out = append(out, Found{c, z.x * k, z.y * k})
			}
		}
	}
	return out
}

// readZone: các mã trong 1 vùng (2 mã vạch nằm sát nhau có khi dính thành 1 vùng).
func (g Gray) readZone(z zone) []string {
	var hits []hit
	for i := 0; i < photoRows; i++ {
		r := photoRows/2 + (i+1)/2*(1-i%2*2)
		v := z.v0 + z.high*(float64(r)+.5)/photoRows
		hits = append(hits, fitLine(g.zoneLine(z, v, z.high*photoThick))...)
		if len(hits) == 0 && i+1 >= photoQuit {
			return nil
		}
		if i+1 >= photoVotes {
			if l := pickHits(hits); len(l) == 1 && l[0].to-l[0].from > (z.u1-z.u0-2*z.pad)*photoFull {
				return []string{l[0].code}
			}
		}
	}
	var out []string
	for _, h := range pickHits(hits) {
		out = append(out, h.code)
	}
	return out
}

// pickHits: gom theo chỗ, mỗi chỗ lấy mã được nhiều đường đọc nhất; ít đường quá, hoặc có cách đọc khác giành nhau thì bỏ.
func pickHits(hits []hit) (out []hit) {
	votes, first := map[string]int{}, map[string]hit{}
	for _, h := range hits {
		if votes[h.code]++; votes[h.code] == 1 {
			first[h.code] = h
		}
	}
	for c, h := range first {
		ok := votes[c] >= photoVotes
		for o, x := range first {
			ok = ok && (o == c || !h.over(x) || votes[c] >= votes[o]*photoBeat)
		}
		if ok {
			out = append(out, h)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].from < out[j].from })
	return out
}

// slide: giá trị lớn nhất (hoặc nhỏ nhất) trong khoảng ±span quanh từng điểm, tuyến tính theo độ dài.
func slide(v []float64, span int, top bool) []float64 {
	out := make([]float64, len(v))
	q, head := make([]int, 0, len(v)), 0
	next := 0
	for i := range v {
		for ; next < len(v) && next <= i+span; next++ {
			for len(q) > head && (v[q[len(q)-1]] <= v[next]) == top {
				q = q[:len(q)-1]
			}
			q = append(q, next)
		}
		for q[head] < i-span {
			head++
		}
		out[i] = v[q[head]]
	}
	return out
}
