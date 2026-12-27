package vach

// 📷 Đọc mã vạch trong ảnh chụp bằng điện thoại: nghiêng, tối một bên, hơi nhoè. Kẻ nhiều đường ngang ảnh theo mọi hướng,
// mỗi đường tự tìm ngưỡng đen trắng quanh từng điểm và đo mép vạch lẻ tới phần của điểm ảnh.
// 1 mã chỉ được nhận khi nhiều đường đọc giống nhau: thà không đọc được còn hơn đọc nhầm.

import (
	"math"
	"sort"
)

const (
	photoSide   = 2000 // ảnh to hơn thì thu lại cho nhanh
	photoTurn   = 7.5  // độ, giữa 2 hướng kẻ
	photoGap    = 5.0  // điểm, giữa 2 đường cùng hướng
	photoLight  = 24   // sáng tối quanh đó chênh ít hơn thế này là nền trơn
	photoVotes  = 3    // ít nhất ngần này đường đọc giống nhau
	photoBeat   = 3    // và gấp ngần này lần cách đọc khác ở cùng chỗ
	photoMinRun = 6*minSyms + 1
)

// photoSpans: nửa cửa sổ tìm ngưỡng (điểm). Nhỏ thì hợp vạch mảnh bị nhoè, to thì hợp vạch dày.
var photoSpans = []int{7, 16, 40}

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

// seen: 1 đường đọc ra được mã, tâm mã ở x, y.
type seen struct {
	code string
	x, y float64
	long float64
}

// Photo: các mã đọc được trong ảnh, từ trên xuống. Cùng 1 mã ở nhiều chỗ chỉ kể 1 lần.
func Photo(g Gray) []string {
	if g.W < 1 || g.H < 1 || len(g.Pix) < g.W*g.H {
		return nil
	}
	g = g.shrink()
	var hits []seen
	for a := 0.0; a < 180; a += photoTurn {
		hits = append(hits, g.sweep(a*math.Pi/180)...)
	}
	return pickCodes(hits)
}

// sweep: kẻ các đường song song theo 1 hướng.
func (g Gray) sweep(a float64) (hits []seen) {
	dx, dy := math.Cos(a), math.Sin(a)
	cx, cy := float64(g.W-1)/2, float64(g.H-1)/2
	half := math.Hypot(cx, cy)
	var line []float64
	for off := -half; off <= half; off += photoGap {
		from, to, ok := g.clip(cx-dy*off, cy+dx*off, dx, dy)
		if !ok || to-from < stopUnits*minSyms {
			continue
		}
		x0, y0 := cx-dy*off+dx*from, cy+dx*off+dy*from
		line = g.line(line[:0], x0, y0, dx, dy, int(to-from)+1)
		for _, span := range photoSpans {
			for _, h := range readLine(line, span) {
				m := (h.from + h.to) / 2
				hits = append(hits, seen{h.code, x0 + dx*m, y0 + dy*m, h.to - h.from})
			}
		}
	}
	return hits
}

// clip: đoạn của đường thẳng nằm trong ảnh, tính theo khoảng cách từ (x, y).
func (g Gray) clip(x, y, dx, dy float64) (from, to float64, ok bool) {
	from, to = math.Inf(-1), math.Inf(1)
	for _, c := range [][3]float64{{x, dx, float64(g.W - 1)}, {y, dy, float64(g.H - 1)}} {
		if math.Abs(c[1]) < 1e-9 {
			if c[0] < 0 || c[0] > c[2] {
				return 0, 0, false
			}
			continue
		}
		a, b := -c[0]/c[1], (c[2]-c[0])/c[1]
		from, to = math.Max(from, math.Min(a, b)), math.Min(to, math.Max(a, b))
	}
	return from, to, from < to
}

// line: độ sáng dọc theo đường, nội suy giữa 4 điểm ảnh.
func (g Gray) line(out []float64, x, y, dx, dy float64, n int) []float64 {
	for i := 0; i < n; i++ {
		px := math.Min(math.Max(x+dx*float64(i), 0), float64(g.W-1))
		py := math.Min(math.Max(y+dy*float64(i), 0), float64(g.H-1))
		ix, iy := min(int(px), max(g.W-2, 0)), min(int(py), max(g.H-2, 0))
		fx, fy := px-float64(ix), py-float64(iy)
		k, r, d := iy*g.W+ix, min(1, g.W-1), g.W*min(1, g.H-1)
		top := float64(g.Pix[k])*(1-fx) + float64(g.Pix[k+r])*fx
		low := float64(g.Pix[k+d])*(1-fx) + float64(g.Pix[k+d+r])*fx
		out = append(out, top*(1-fy)+low*fy)
	}
	return out
}

type lineHit struct {
	code     string
	from, to float64
}

// readLine: đọc mọi mã trên 1 đường, cả chiều xuôi lẫn ngược.
func readLine(v []float64, span int) (out []lineHit) {
	edge := lineEdges(v, span) // vị trí các chỗ đổi màu, đoạn đầu là trắng
	if len(edge) < photoMinRun {
		return nil
	}
	n := len(edge)
	run, back := make([]float64, 0, n+1), make([]float64, 0, n+1)
	run = append(run, edge[0])
	for i := 1; i < n; i++ {
		run = append(run, edge[i]-edge[i-1])
	}
	back = append(back, 0)
	for i := n - 1; i > 0; i-- {
		back = append(back, run[i])
	}
	if n%2 == 1 { // đường kết thúc bằng đoạn đen dở dang: chiều ngược phải bắt đầu từ đoạn đen trọn vẹn
		back = back[1:]
	}
	at := func(l []float64, rev bool) {
		for i := 1; i+photoMinRun < len(l)+1; i += 2 {
			code, end := readFrom(l, i)
			if code == "" {
				continue
			}
			a, b := i-1, end-1 // l[i] nằm giữa edge[i-1] và edge[i]
			if rev {
				shift := n - 1
				if n%2 == 1 {
					shift--
				}
				a, b = shift-b, shift-a
			}
			out = append(out, lineHit{code, edge[max(a, 0)], edge[min(b, n-1)]})
			i = end - 1
			if i%2 == 0 {
				i--
			}
		}
	}
	at(run, false)
	at(back, true)
	return out
}

// lineEdges: chỗ sáng ↔ tối, đo lẻ giữa 2 điểm. Ngưỡng là giữa điểm sáng nhất và tối nhất trong khoảng ±span.
func lineEdges(v []float64, span int) (out []float64) {
	low, high := slide(v, span, false), slide(v, span, true)
	dark, before := false, 0.0
	for i, x := range v {
		d := -1.0 // hiệu so với ngưỡng, dương = tối
		if high[i]-low[i] >= photoLight {
			d = (high[i]+low[i])/2 - x
		}
		if i > 0 && d > 0 != dark {
			part := 0.5
			if d != before {
				part = before / (before - d)
			}
			out = append(out, float64(i-1)+math.Min(math.Max(part, 0), 1))
			dark = !dark
		} else if i == 0 && d > 0 {
			out, dark = append(out, 0), true
		}
		before = d
	}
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

// pickCodes: gom các đường theo chỗ, mỗi chỗ lấy mã được nhiều đường đọc nhất; lưỡng lự thì bỏ.
func pickCodes(hits []seen) (out []string) {
	type spot struct {
		x, y, long float64
		votes      map[string]int
	}
	var spots []*spot
	for _, h := range hits {
		var at *spot
		for _, s := range spots {
			if math.Hypot(s.x-h.x, s.y-h.y) < math.Min(s.long, h.long)/4 {
				at = s
				break
			}
		}
		if at == nil {
			at = &spot{h.x, h.y, h.long, map[string]int{}}
			spots = append(spots, at)
		}
		at.votes[h.code]++
	}
	sort.SliceStable(spots, func(i, j int) bool { return spots[i].y < spots[j].y })
	done := map[string]bool{}
	for _, s := range spots {
		best, n, second := "", 0, 0
		for c, k := range s.votes {
			if k > n || k == n && c < best {
				best, n, second = c, k, n
			} else if k > second {
				second = k
			}
		}
		if n >= photoVotes && n >= second*photoBeat && !done[best] {
			done[best] = true
			out = append(out, best)
		}
	}
	return out
}
