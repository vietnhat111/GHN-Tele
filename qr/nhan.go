package qr

import "math"

// Lưới ô của mã in trên giấy nhăn: mỗi chỗ lệch, co, xoay một kiểu nên không phép chiếu nào khớp cả mã.
// Bắt đầu từ các góc định vị rồi lần dần ra: đoán nút kề theo các nút đã biết, xê dịch chút ít cho tâm các ô quanh nó rõ nhất.
// Chỗ rõ nhận trước, chỗ mờ hay bị chữ đè để sau.

const (
	gridStep    = 2 // ô giữa 2 nút
	gridWindow  = 3.
	firstStep   = .2
	firstReach  = 2
	firstRange  = 3
	relaxRange  = 1
	relaxReach  = 1
	nearness    = .1
	knownWeight = 2
	stiffness   = 1.
	supportGain = 20. // nút có nhiều nút kề đã biết được ưu tiên: lan đều, không đâm ra một nhánh dài
	lazy        = 2
	hopeless    = -1e9
)

var relaxSteps = []float64{.15, .1}

type warpGrid struct {
	m        *inkMap
	n, nodes int
	gap      float64
	px, py   []float64
	done     []bool
	known    []int8 // ô biết trước màu: 1 đen, -1 trắng

	support                float64 // độ chắc của lần đoán vừa rồi
	ex, ey, ux, uy, vx, vy float64 // chỗ mong đợi và bước 1 ô theo 2 trục
}

func newWarp(m *inkMap, version int) *warpGrid {
	n := sizeOf(version)
	nodes := (n+gridStep-1)/gridStep + 1
	g := &warpGrid{m: m, n: n, nodes: nodes, gap: float64(n) / float64(nodes-1), px: make([]float64, nodes*nodes),
		py: make([]float64, nodes*nodes), done: make([]bool, nodes*nodes), known: make([]int8, n*n)}
	eachKnown(version, func(x, y int, black bool) {
		g.known[y*n+x] = -1
		if black {
			g.known[y*n+x] = 1
		}
	})
	return g
}

// eachKnown: mọi ô biết trước màu: đường định thời, góc định vị kèm viền, mẫu căn chỉnh.
func eachKnown(version int, do func(x, y int, black bool)) {
	n := sizeOf(version)
	for i := 8; i < n-8; i++ {
		do(i, timingLine, i%2 == 0)
		do(timingLine, i, i%2 == 0)
	}
	for c := 0; c < 3; c++ {
		x0, y0 := finderAt(c, n)
		for y := -1; y <= finderSize; y++ {
			for x := -1; x <= finderSize; x++ {
				if x0+x >= 0 && y0+y >= 0 && x0+x < n && y0+y < n {
					do(x0+x, y0+y, finderBlack(x, y))
				}
			}
		}
	}
	eachAlign(version, func(cx, cy int) {
		for y := -2; y <= 2; y++ {
			for x := -2; x <= 2; x++ {
				do(cx+x, cy+y, max(x, -x, y, -y) != 1)
			}
		}
	})
}

// finderAt: góc trên-trái của góc định vị thứ c (0 trên-trái, 1 trên-phải, 2 dưới-trái).
func finderAt(c, n int) (x, y int) {
	switch c {
	case 1:
		return n - finderSize, 0
	case 2:
		return 0, n - finderSize
	}
	return 0, 0
}

func finderBlack(x, y int) bool {
	d := max(x-3, 3-x, y-3, 3-y)
	return d != 2 && d != 4
}

// track: lần lưới từ các góc định vị; nil = góc không thấy. Trả độ khớp của các ô biết trước màu, 1 = khớp hết.
func (g *warpGrid) track(rings [3]*quad) float64 {
	for k, q := range rings {
		if q == nil {
			continue
		}
		h := fromQuad(finderSize, *q)
		if h == nil {
			return 0
		}
		x0, y0 := finderAt(k, g.n)
		for i := range g.px {
			u, v := float64(i%g.nodes)*g.gap-float64(x0), float64(i/g.nodes)*g.gap-float64(y0)
			if u < -.01 || v < -.01 || u > finderSize+.01 || v > finderSize+.01 {
				continue
			}
			g.px[i], g.py[i] = h.at(u, v)
			g.done[i] = true
		}
	}
	if !g.spread() {
		return 0
	}
	for _, s := range relaxSteps {
		for i := range g.px {
			g.predict(i, relaxRange)
			g.settle(i, s, relaxReach)
		}
	}
	return g.score()
}

// around: các nút cách nút i không quá r.
func (g *warpGrid) around(i, r int, do func(k, dc, dr int)) {
	c0, r0 := i%g.nodes, i/g.nodes
	for y := max(0, r0-r); y <= min(g.nodes-1, r0+r); y++ {
		for x := max(0, c0-r); x <= min(g.nodes-1, c0+r); x++ {
			do(y*g.nodes+x, x-c0, y-r0)
		}
	}
}

func (g *warpGrid) spread() bool {
	var open []int
	seen, fresh, clear := append([]bool(nil), g.done...), make([]int, len(g.px)), make([]float64, len(g.px))
	touch := func(i int) {
		g.around(i, 1, func(k, _, _ int) {
			if g.done[k] {
				return
			}
			if !seen[k] {
				seen[k] = true
				open = append(open, k)
			} else if fresh[k]++; fresh[k]%lazy != 0 {
				return
			}
			clear[k] = hopeless
			if g.predict(k, firstRange) {
				clear[k] = g.settle(k, firstStep, firstReach) + g.support*supportGain
			}
		})
	}
	start := append([]bool(nil), g.done...)
	for i, d := range start {
		if d {
			touch(i)
		}
	}
	for len(open) > 0 {
		best := 0
		for j, k := range open {
			if clear[k] > clear[open[best]] {
				best = j
			}
		}
		i := open[best]
		if clear[i] < hopeless/10 {
			return false
		}
		open = append(open[:best], open[best+1:]...)
		g.done[i] = true
		touch(i)
	}
	return true
}

// predict: khớp phép biến đổi a + b·u + c·v với các nút đã biết quanh nút i, nút gần nặng hơn.
func (g *warpGrid) predict(i, reach int) bool {
	var s, su, sv, suu, suv, svv, sx, sxu, sxv, sy, syu, syv float64
	g.around(i, reach, func(k, dc, dr int) {
		if k == i || !g.done[k] {
			return
		}
		u, v := float64(dc)*g.gap, float64(dr)*g.gap
		w := 1 / (1 + (u*u+v*v)*nearness)
		x, y := w*g.px[k], w*g.py[k]
		s, su, sv, suu, suv, svv = s+w, su+w*u, sv+w*v, suu+w*u*u, suv+w*u*v, svv+w*v*v
		sx, sxu, sxv, sy, syu, syv = sx+x, sxu+x*u, sxv+x*v, sy+y, syu+y*u, syv+y*v
	})
	a, b, c := suu*svv-suv*suv, suv*sv-su*svv, su*suv-suu*sv
	g.support = s
	det := s*a + su*b + sv*c
	if math.Abs(det) < 1e-9 {
		return false
	}
	d, e, f := s*svv-sv*sv, su*sv-s*suv, s*suu-su*su
	g.ex, g.ux, g.vx = (sx*a+sxu*b+sxv*c)/det, (sx*b+sxu*d+sxv*e)/det, (sx*c+sxu*e+sxv*f)/det
	g.ey, g.uy, g.vy = (sy*a+syu*b+syv*c)/det, (sy*b+syu*d+syv*e)/det, (sy*c+syu*e+syv*f)/det
	return true
}

// settle: thử vài chỗ quanh nơi mong đợi, giữ chỗ các ô xung quanh rõ nhất.
func (g *warpGrid) settle(i int, step float64, reach int) float64 {
	u0, v0 := float64(i%g.nodes)*g.gap, float64(i/g.nodes)*g.gap
	x0, x1 := max(0, int(u0-gridWindow)), min(g.n-1, int(u0+gridWindow-.5))
	y0, y1 := max(0, int(v0-gridWindow)), min(g.n-1, int(v0+gridWindow-.5))
	best := math.Inf(-1)
	for b := -reach; b <= reach; b++ {
		for a := -reach; a <= reach; a++ {
			fa, fb := float64(a)*step, float64(b)*step
			cx, cy := g.ex+fa*g.ux+fb*g.vx, g.ey+fa*g.uy+fb*g.vy
			s, cells := 0, 1
			for y := y0; y <= y1; y++ {
				v := float64(y) + .5 - v0
				for x := x0; x <= x1; x++ {
					u := float64(x) + .5 - u0
					ink := g.m.nearest(cx+u*g.ux+v*g.vx, cy+u*g.uy+v*g.vy)
					if k := int(g.known[y*g.n+x]); k != 0 {
						s += knownWeight * k * ink
					} else {
						s += max(ink, -ink)
					}
					cells++
				}
			}
			if e := float64(s)/float64(cells) - stiffness*(fa*fa+fb*fb); e > best {
				best, g.px[i], g.py[i] = e, cx, cy
			}
		}
	}
	return best
}

// at: vị trí trong ảnh của toạ độ lưới (u, v).
func (g *warpGrid) at(u, v float64) (x, y float64) {
	gx, gy := min(max(u/g.gap, 0), float64(g.nodes-1)), min(max(v/g.gap, 0), float64(g.nodes-1))
	c, r := min(int(gx), g.nodes-2), min(int(gy), g.nodes-2)
	fx, fy, i := gx-float64(c), gy-float64(r), r*g.nodes+c
	mix := func(d []float64) float64 {
		return (1-fy)*((1-fx)*d[i]+fx*d[i+1]) + fy*((1-fx)*d[i+g.nodes]+fx*d[i+g.nodes+1])
	}
	return mix(g.px), mix(g.py)
}

func (g *warpGrid) score() float64 {
	var c match
	for i, k := range g.known {
		if k != 0 {
			x, y := g.at(float64(i%g.n)+.5, float64(i/g.n)+.5)
			c.add(g.m.sample(x, y), k > 0)
		}
	}
	return c.score()
}
