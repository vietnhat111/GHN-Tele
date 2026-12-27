package rung

// Tìm và gỡ rung cho cả vùng tem: tìm vùng giống tem nhất, đoán hướng và độ dài vệt, xoay cho hướng rung nằm ngang rồi khử vệt từng hàng.
// Hoa văn QR và chữ có cạnh ở mọi hướng, nên hướng có cạnh yếu nhất là hướng

import (
	"math"
	"sort"
)

const (
	shakeTile   = 8 // cạnh ô khi tìm vùng, trên ảnh đã thu nhỏ một nửa
	shakeRank   = .97
	shakeShare  = .15
	shakeEnergy = 16. * 60
	shakeTiles  = 3
	shakeAspect = 2
	shakeFill   = .5
	shakeFull   = 1700 // vùng rộng hơn chừng này điểm thì làm trên ảnh thu nhỏ
	shakePad    = 24
	shakeTurn   = 3 * math.Pi / 180
	shakeTurns  = 3
	shakeRows   = 32
	shakeDepth  = .9 // hố nông hơn thì coi như không rung
	shakeSlow   = .45
	shakeSteep  = 2.2
	shakeAngles = 2
)

type patch struct{ x, y, rx, ry float64 }

func (p patch) reach(dx, dy float64) int {
	return int(math.Abs(dx)*p.rx+math.Abs(dy)*p.ry) + 1
}

// Gray: ảnh xám, 0 = đen.
type Gray struct {
	W, H int
	Pix  []uint8
}

// Restored: vùng tem đã gỡ nhoè, xoay cho hướng rung nằm ngang.
type Restored struct {
	Gray
	x, y, dx, dy, scale float64
}

// Source: toạ độ trong vùng này → ảnh gốc.
func (r Restored) Source(x, y float64) (float64, float64) {
	u, v := x-float64(r.W)/2, y-float64(r.H)/2
	return (r.x + u*r.dx - v*r.dy) * r.scale, (r.y + u*r.dy + v*r.dx) * r.scale
}

// Each: thử gỡ nhoè vài kiểu, đáng nhất trước; try trả true thì dừng. Ảnh không rung thì không gọi lần nào.
func Each(g Gray, try func(Restored) bool) {
	if min(g.W, g.H) < 4*shakeTile {
		return
	}
	small := g.halved()
	p, ok := busiest(small)
	if !ok {
		return
	}
	scale := 2.
	if max(p.rx, p.ry)*4 <= shakeFull {
		p, small, scale = patch{p.x * 2, p.y * 2, p.rx * 2, p.ry * 2}, g, 1
	}
	for _, a := range small.shakes(p) {
		dx, dy := math.Cos(a.angle), math.Sin(a.angle)
		for _, sharp := range [2]bool{false, true} {
			if try(Restored{small.unshake(p, dx, dy, a.Length, sharp), p.x, p.y, dx, dy, scale}) {
				return
			}
		}
	}
}

// halved: thu nhỏ một nửa.
func (g Gray) halved() Gray {
	o := Gray{W: g.W / 2, H: g.H / 2}
	o.Pix = make([]uint8, o.W*o.H)
	for y := 0; y < o.H; y++ {
		a, b := g.Pix[2*y*g.W:], g.Pix[(2*y+1)*g.W:]
		for x := 0; x < o.W; x++ {
			o.Pix[y*o.W+x] = uint8((int(a[2*x]) + int(a[2*x+1]) + int(b[2*x]) + int(b[2*x+1]) + 2) >> 2)
		}
	}
	return o
}

// busiest: mảng ô có nhiều cạnh nhất, dáng gần vuông.
func busiest(g Gray) (best patch, ok bool) {
	w, h := g.W/shakeTile, g.H/shakeTile
	energy := make([]float64, w*h)
	for y := 1; y < min(g.H-1, h*shakeTile); y += 2 {
		for x := 1; x < min(g.W-1, w*shakeTile); x += 2 {
			k := y*g.W + x
			a, b := float64(g.Pix[k+1])-float64(g.Pix[k-1]), float64(g.Pix[k+g.W])-float64(g.Pix[k-g.W])
			energy[y/shakeTile*w+x/shakeTile] += a*a + b*b
		}
	}
	sorted := append([]float64(nil), energy...)
	sort.Float64s(sorted)
	limit := max(sorted[int(float64(len(sorted)-1)*shakeRank)]*shakeShare, shakeEnergy)
	seen, top := make([]bool, w*h), 0.
	for start, e := range energy {
		if seen[start] || e < limit {
			continue
		}
		seen[start] = true
		part, weight := []int{start}, 0.
		x0, x1, y0, y1 := w, 0, h, 0
		for i := 0; i < len(part); i++ {
			k := part[i]
			x, y := k%w, k/w
			weight += math.Sqrt(energy[k])
			x0, x1, y0, y1 = min(x0, x), max(x1, x), min(y0, y), max(y1, y)
			for _, d := range [4][2]int{{-1, 0}, {1, 0}, {0, -1}, {0, 1}} {
				if nx, ny := x+d[0], y+d[1]; nx >= 0 && ny >= 0 && nx < w && ny < h && !seen[ny*w+nx] && energy[ny*w+nx] >= limit {
					seen[ny*w+nx] = true
					part = append(part, ny*w+nx)
				}
			}
		}
		bw, bh := x1-x0+1, y1-y0+1
		if min(bw, bh) < shakeTiles || max(bw, bh) > shakeAspect*min(bw, bh) || float64(len(part)) < shakeFill*float64(bw*bh) || weight <= top {
			continue
		}
		const half = shakeTile / 2.
		top, ok = weight, true
		best = patch{float64(x0+x1+1) * half, float64(y0+y1+1) * half, float64(bw+1) * half, float64(bh+1) * half}
	}
	return best, ok
}

type shake struct {
	Guess
	angle float64
}

// shakes: các cặp hướng và độ dài đáng thử, đáng nhất trước. Rỗng = vùng này không
func (g Gray) shakes(p patch) (out []shake) {
	xx, xy, yy := 0., 0., 0.
	for y := max(1, int(p.y-p.ry)); y <= min(g.H-2, int(p.y+p.ry)); y += 2 {
		for x := max(1, int(p.x-p.rx)); x <= min(g.W-2, int(p.x+p.rx)); x += 2 {
			k := y*g.W + x
			at := func(d int) float64 { return float64(g.Pix[k+d]) }
			nw, ne, sw, se := at(-g.W-1), at(-g.W+1), at(g.W-1), at(g.W+1)
			gx, gy := ne+2*at(1)+se-nw-2*at(-1)-sw, sw+2*at(g.W)+se-nw-2*at(-g.W)-ne
			xx, xy, yy = xx+gx*gx, xy+gx*gy, yy+gy*gy
		}
	}
	base := math.Atan2(2*xy, xx-yy)/2 + math.Pi/2
	for d := -shakeTurns; d <= shakeTurns; d++ {
		a := base + float64(d)*shakeTurn
		dx, dy := math.Cos(a), math.Sin(a)
		n, tall := 2*p.reach(dx, dy)+1, p.reach(dy, dx)
		pr := NewProbe(NewWave(SizeFor(n)), n)
		gap := max(1, 2*float64(tall)/shakeRows)
		for row := -float64(tall) + gap/2; row < float64(tall); row += gap {
			l, m := g.row(p, dx, dy, row, n), g.row(p, dx, dy, row+1, n)
			for i := range l {
				l[i] = (l[i] + m[i]) / 2
			}
			pr.Add(l)
		}
		if l := pr.Guesses(shakeSlow, shakeSteep); len(l) > 0 {
			out = append(out, shake{l[0], a})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Depth > out[j].Depth })
	if len(out) == 0 || out[0].Depth < shakeDepth {
		return nil
	}
	return out[:min(shakeAngles, len(out))]
}

// row: n điểm trên hàng song song hướng rung, cách tâm vùng off.
func (g Gray) row(p patch, dx, dy, off float64, n int) []float64 {
	out := make([]float64, n)
	x, y := p.x-float64(n)/2*dx-off*dy, p.y-float64(n)/2*dy+off*dx
	for i := range out {
		cx, cy := min(max(x, 0), float64(g.W-1)-1e-6), min(max(y, 0), float64(g.H-1)-1e-6)
		ix, iy := int(cx), int(cy)
		q, fx, fy := g.Pix[iy*g.W+ix:], cx-float64(ix), cy-float64(iy)
		top := float64(q[0])*(1-fx) + float64(q[1])*fx
		low := float64(q[g.W])*(1-fx) + float64(q[g.W+1])*fx
		out[i] = top*(1-fy) + low*fy
		x, y = x+dx, y+dy
	}
	return out
}

func (g Gray) unshake(p patch, dx, dy, length float64, sharp bool) Gray {
	w, h := 2*p.reach(dx, dy)+1, 2*p.reach(dy, dx)+1
	f := NewFilter(NewWave(SizeFor(w+2*shakePad)), length, sharp)
	o := Gray{w, h, make([]uint8, w*h)}
	for y := 0; y < h; y += 2 {
		a, b := g.row(p, dx, dy, float64(y)-float64(h)/2, w), g.row(p, dx, dy, float64(y+1)-float64(h)/2, w)
		f.Apply(a, b)
		for x := range a {
			o.Pix[y*w+x] = uint8(min(max(a[x]+.5, 0), 255))
			if y+1 < h {
				o.Pix[(y+1)*w+x] = uint8(min(max(b[x]+.5, 0), 255))
			}
		}
	}
	return o
}
