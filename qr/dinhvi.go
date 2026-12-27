package qr

// Từ 3 góc định vị (hoặc 2, khi 1 góc bị rách, che, loá): đoán phiên bản, khớp phép chiếu, lấy mẫu từng ô rồi giải.

import (
	"math"
	"sort"
)

const (
	tripleModules = 1.9  // cỡ ô 3 góc chênh nhau tối đa
	tripleLegs    = 2.4  // 2 cạnh chênh nhau tối đa
	tripleCos     = .75  // góc vuông bị méo tối đa
	legMin        = 6.   // ô
	legMax        = 110. // ô, đủ cho phiên bản 15 nhìn xéo

	timingLow    = .35 // dưới mức này chắc chắn ghép nhầm
	timingQuick  = .2
	timingReal   = .7 // trên mức này gần như chắc là mã thật
	timingEarly  = 16
	runnerUp     = .7
	fitLow       = .45
	alignLow     = .5
	alignFar     = .02 // phạt nhẹ theo khoảng cách
	centerWeight = 4.
	faintWeight  = 1e-3
	coarseStep   = .5
	fineStep     = .34
	meshRadius   = 1.5
	refineStart  = .8
	refineDecay  = .6
	refineTurns  = 8
	versionTries = 3

	crumpledFinder   = .7
	crumpledFit      = .75
	crumpledVersions = 2
	pairTries        = 3
	pairSlack        = 1.3
	pairTiming       = .5
	diagonalScore    = .6 // mất góc trên-trái: không có đường định thời để chấm trước
)

var (
	edgeSpots = [2]float64{.25, .75}
	cellSpots = [5][2]float64{{0, 0}, {-.18, 0}, {.18, 0}, {0, -.18}, {0, .18}}
	unsmears  = []float64{0, .12, .24} // trừ bớt phần lem từ 4 ô kề
)

// match: độ khớp giữa độ đen đo được và màu biết trước. 1 = khớp hết, 0 = ngẫu nhiên.
type match struct{ agree, total float64 }

func (c *match) add(ink float64, black bool) {
	c.total += math.Abs(ink)
	if !black {
		ink = -ink
	}
	c.agree += ink
}

func (c *match) score() float64 { return c.agree / (c.total + 1e-6) }

type triple struct {
	f    [3]*finder // trên-trái, trên-phải, dưới-trái
	cost float64
}

// triples: các bộ ba gần tam giác vuông cân, tốt nhất đứng trước.
func triples(l []*finder, limit int) (out []triple) {
	like := func(a, b *finder) bool { return a.module < b.module*tripleModules && b.module < a.module*tripleModules }
	corner := func(o, p, q *finder) {
		px, py, qx, qy := p.x-o.x, p.y-o.y, q.x-o.x, q.y-o.y
		lp, lq := math.Hypot(px, py), math.Hypot(qx, qy)
		module := (o.module + p.module + q.module) / 3
		if min(lp, lq) < legMin*module || max(lp, lq) > legMax*module {
			return
		}
		ratio, cos := max(lp, lq)/min(lp, lq), math.Abs(px*qx+py*qy)/(lp*lq)
		if ratio > tripleLegs || cos > tripleCos {
			return
		}
		spread := max(o.module, p.module, q.module)/min(o.module, p.module, q.module) - 1
		if px*qy-py*qx < 0 {
			p, q = q, p
		}
		out = append(out, triple{[3]*finder{o, p, q}, ratio - 1 + cos + spread + max(lp, lq)/module*.002})
	}
	for i, a := range l {
		for j := i + 1; j < len(l); j++ {
			if !like(a, l[j]) {
				continue
			}
			for _, c := range l[j+1:] {
				if like(a, c) && like(l[j], c) { // nhìn xéo thì 3 góc gần bằng nhau: giữ mọi cách chọn góc trên-trái
					corner(a, l[j], c)
					corner(l[j], a, c)
					corner(c, a, l[j])
				}
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].cost < out[j].cost })
	return out[:min(limit, len(out))]
}

type locator struct {
	m      *inkMap
	tracks *int // số lượt lần lưới giấy nhăn còn được phép
	real   bool // lần thử vừa rồi giống mã thật dù chưa giải được
}

type symbol struct {
	text string
	q    quad
}

func (l *locator) ink(h *homography, u, v float64) float64 {
	x, y := h.at(u, v)
	return l.m.sample(x, y)
}

type guess struct {
	version int
	h       *homography
	timing  float64
}

func (l *locator) locate(t triple) (symbol, bool) {
	l.real = false
	all := l.guesses(t)
	best := 0.
	for _, g := range all {
		best = max(best, g.timing)
	}
	for _, g := range all {
		if g.timing < timingLow || g.timing < best*runnerUp {
			continue
		}
		l.real = l.real || g.timing > timingReal
		if s, ok := l.decode(g); ok {
			return s, true
		}
	}
	if len(all) == 0 {
		return symbol{}, false
	}
	return l.crumpled(t)
}

// axes: hướng 2 cạnh mã và chiều dài.
func axes(t triple) (ux, uy, vx, vy, lu, lv float64) {
	o, p, q := t.f[0], t.f[1], t.f[2]
	lu, lv = math.Hypot(p.x-o.x, p.y-o.y), math.Hypot(q.x-o.x, q.y-o.y)
	return (p.x - o.x) / lu, (p.y - o.y) / lu, (q.x - o.x) / lv, (q.y - o.y) / lv, lu, lv
}

func (q *quad) side(a, b int) float64 { return math.Hypot(q[b][0]-q[a][0], q[b][1]-q[a][1]) }
func (q *quad) wide() float64         { return (q.side(0, 1) + q.side(3, 2)) / 2 / finderSize }
func (q *quad) tall() float64         { return (q.side(0, 3) + q.side(1, 2)) / 2 / finderSize }

// ringQuad: 4 góc ngoài của góc định vị: điểm biên xa nhất theo 4 hướng chéo.
func ringQuad(f *finder, ux, uy, vx, vy float64) *quad {
	det := ux*vy - uy*vx
	if len(f.ring) == 0 || math.Abs(det) < .2 {
		return nil
	}
	far := [4]float64{math.Inf(-1), math.Inf(-1), math.Inf(-1), math.Inf(-1)}
	var q quad
	for _, p := range f.ring {
		x, y := float64(p[0])+.5, float64(p[1])+.5
		dx, dy := x-f.x, y-f.y
		a, b := (dx*vy-dy*vx)/det, (dy*ux-dx*uy)/det
		for k := range q {
			sa, sb := cornerOf(k, 2)
			sa, sb = sa-1, sb-1
			if s := sa*a + sb*b; s > far[k] {
				far[k] = s
				q[k] = [2]float64{x + .5*(sa*ux+sb*vx), y + .5*(sa*uy+sb*vy)} // đo từ tâm điểm ảnh biên nên cộng nửa điểm
			}
		}
	}
	return &q
}

func (l *locator) guesses(t triple) []guess {
	ux, uy, vx, vy, lu, lv := axes(t)
	var rings [3]*quad
	for i, f := range t.f {
		rings[i] = ringQuad(f, ux, uy, vx, vy)
	}
	along := func(b int, wide bool) float64 {
		s := 0.
		for _, i := range []int{0, b} {
			switch {
			case rings[i] == nil:
				s += t.f[i].module
			case wide:
				s += rings[i].wide()
			default:
				s += rings[i].tall()
			}
		}
		return s / 2
	}
	size := finderSize + (lu/along(1, true)+lv/along(2, false))/2
	mid := min(max(int(math.Round((size-17)/4)), 1), maxVersion)
	read := 0
	if mid >= infoVersion-1 {
		if h := firstFit(t, rings, mid); h != nil {
			if read = l.readVersion(h, sizeOf(mid)); max(read-mid, mid-read) > 3 {
				read = 0
			}
		}
	}
	radius := 1
	if mid >= 10 {
		radius = 2
	}
	var out []guess
	try := func(v int) {
		if h := firstFit(t, rings, v); h != nil {
			g := guess{v, h, l.quickTiming(h, sizeOf(v))}
			if g.timing >= timingQuick {
				g.timing = l.timing(h, sizeOf(v))
			}
			out = append(out, g)
		}
	}
	for v := max(mid-radius, 1); v <= min(mid+radius, maxVersion); v++ {
		if v != read {
			try(v)
		}
	}
	if read > 0 {
		try(read)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if (out[i].version == read) != (out[j].version == read) {
			return out[i].version == read
		}
		return out[i].timing > out[j].timing
	})
	return out[:min(versionTries, len(out))]
}

// firstFit: phép chiếu đầu tiên theo tâm và 4 góc ngoài của 3 góc định vị.
func firstFit(t triple, rings [3]*quad, version int) *homography {
	n, clear := sizeOf(version), 0
	var l []pair
	for i, f := range t.f {
		x0, y0 := finderAt(i, n)
		l = append(l, pair{float64(x0) + finderMid, float64(y0) + finderMid, f.x, f.y, centerWeight})
		if rings[i] == nil {
			continue
		}
		clear++
		for k, c := range rings[i] {
			u, v := cornerOf(k, finderSize)
			l = append(l, pair{float64(x0) + u, float64(y0) + v, c[0], c[1], 1})
		}
	}
	w := 1. // điểm thứ tư theo hình bình hành: chỉ nặng khi thiếu vòng ngoài
	if clear >= 2 {
		w = faintWeight
	}
	c := float64(n) - finderMid
	l = append(l, pair{c, c, t.f[1].x + t.f[2].x - t.f[0].x, t.f[1].y + t.f[2].y - t.f[0].y, w})
	return fit(l, float64(n))
}

func (l *locator) readVersion(h *homography, n int) int {
	a, b := 0, 0
	for i := 0; i < 18; i++ {
		far, near := float64(n-11+i%3)+.5, float64(i/3)+.5
		if l.ink(h, far, near) > 0 {
			a |= 1 << i
		}
		if l.ink(h, near, far) > 0 {
			b |= 1 << i
		}
	}
	return nearVersion(a, b)
}

// quickTiming: chấm sơ bộ 2 đường định thời, 1 mẫu mỗi ô. Phần lớn bộ ba ghép nhầm bị loại ở đây.
func (l *locator) quickTiming(h *homography, n int) float64 {
	agree, total := 0, 1
	for i := 8; i < n-8; i++ {
		s := l.m.nearest(h.at(float64(i)+.5, timingLine+.5))
		r := l.m.nearest(h.at(timingLine+.5, float64(i)+.5))
		total += max(s, -s) + max(r, -r)
		if i%2 == 0 {
			agree += s + r
		} else {
			agree -= s + r
		}
		if i == timingEarly && agree < 0 {
			return -1
		}
	}
	return float64(agree) / float64(total)
}

func (l *locator) timing(h *homography, n int) float64 {
	var c match
	for i := 8; i < n-8; i++ {
		for _, o := range edgeSpots {
			c.add(l.ink(h, float64(i)+o, timingLine+.5), i%2 == 0)
			c.add(l.ink(h, timingLine+.5, float64(i)+o), i%2 == 0)
		}
	}
	return c.score()
}

// fitness: độ khớp của mọi ô biết trước màu.
func (l *locator) fitness(h *homography, version int) float64 {
	var c match
	eachKnown(version, func(x, y int, black bool) {
		for _, oy := range edgeSpots {
			for _, ox := range edgeSpots {
				c.add(l.ink(h, float64(x)+ox, float64(y)+oy), black)
			}
		}
	})
	return c.score()
}

func (l *locator) decode(g guess) (symbol, bool) {
	n := sizeOf(g.version)
	size := float64(n)
	h := l.alignAll(g.h, g.version)
	try := func(h *homography, at func(u, v float64) (float64, float64), doubt bool) (symbol, []float64, bool) {
		soft := l.cells(n, at)
		text, ok := solve(soft, n, false)
		if !ok && doubt {
			text, ok = solve(soft, n, true)
		}
		return symbol{text, h.corners(size)}, soft, ok
	}
	if s, _, ok := try(h, h.at, false); ok {
		return s, true
	}
	if l.fitness(h, g.version) < fitLow {
		return symbol{}, false
	}
	h = l.refine(h, g.version)
	real := g.timing > timingReal
	if s, _, ok := try(h, h.at, real); ok {
		return s, true
	}
	if g.version > 1 {
		s, _, ok := try(h, l.mesh(h, g.version), real)
		return s, ok
	}
	q := h.corners(size) // góc dưới-phải kém chắc nhất: thử xê dịch, để phần sửa lỗi phân xử
	for a := -1.; a <= 1; a++ {
		for b := -1.; b <= 1; b++ {
			p := q
			p[2][0] += (a*(q[1][0]-q[0][0]) + b*(q[3][0]-q[0][0])) / size
			p[2][1] += (a*(q[1][1]-q[0][1]) + b*(q[3][1]-q[0][1])) / size
			if o := fromQuad(size, p); o != nil && (a != 0 || b != 0) {
				if s, _, ok := try(o, o.at, false); ok {
					return s, true
				}
			}
		}
	}
	return symbol{}, false
}

// refine: xê dịch từng góc mã với bước nhỏ dần sao cho các ô biết trước màu khớp nhất.
func (l *locator) refine(h *homography, version int) *homography {
	size := float64(sizeOf(version))
	q := h.corners(size)
	best, step := l.fitness(h, version), q.side(0, 1)/size*refineStart
	for t := 0; t < refineTurns; t++ {
		for i := 0; i < 8; i++ {
			for _, sign := range [2]float64{1, -1} {
				old := q[i/2][i%2]
				q[i/2][i%2] = old + sign*step
				if o := fromQuad(size, q); o != nil {
					if s := l.fitness(o, version); s > best {
						best, h = s, o
						break
					}
				}
				q[i/2][i%2] = old
			}
		}
		step *= refineDecay
	}
	return h
}

// findAlign: mẫu căn chỉnh quanh chỗ dự đoán, trả độ lệch tính bằng ô.
func (l *locator) findAlign(h *homography, u, v, radius, step float64) (du, dv float64, ok bool) {
	best := -1.
	scan := func(cu, cv, r, s float64) {
		k := int(math.Round(r / s))
		for j := -k; j <= k; j++ {
			for i := -k; i <= k; i++ {
				a, b := cu+float64(i)*s, cv+float64(j)*s
				var c match
				for y := -2; y <= 2; y++ {
					for x := -2; x <= 2; x++ {
						c.add(l.ink(h, u+a+float64(x), v+b+float64(y)), max(x, -x, y, -y) != 1)
					}
				}
				if t := c.score() - alignFar*math.Hypot(a, b); t > best {
					best, du, dv = t, a, b
				}
			}
		}
	}
	scan(0, 0, radius, step)
	scan(du, dv, step, step/3)
	return du, dv, best > alignLow
}

// alignAll: neo góc dưới-phải bằng mẫu căn chỉnh cuối, rồi khớp lại với mọi mẫu tìm được.
func (l *locator) alignAll(h *homography, version int) *homography {
	if version == 1 {
		return h
	}
	n := float64(sizeOf(version))
	refit := func(h *homography, extra []pair) *homography {
		p := extra
		for _, a := range [6][2]float64{{0, 0}, {7, 7}, {n - 7, 7}, {n, 0}, {0, n}, {7, n - 7}} {
			x, y := h.at(a[0], a[1])
			p = append(p, pair{a[0], a[1], x, y, 1})
		}
		if o := fit(p, n); o != nil {
			return o
		}
		return h
	}
	last := n - lastAlign
	du, dv, ok := l.findAlign(h, last, last, min(3+float64(version)*.15, 6), coarseStep)
	if !ok {
		return h
	}
	x, y := h.at(last+du, last+dv)
	h = refit(h, []pair{{last, last, x, y, 1}})
	if len(alignAt[version]) < 3 {
		return h
	}
	var p []pair
	eachAlign(version, func(cx, cy int) {
		u, v := float64(cx)+.5, float64(cy)+.5
		if du, dv, ok := l.findAlign(h, u, v, meshRadius, coarseStep); ok {
			x, y := h.at(u+du, v+dv)
			p = append(p, pair{u, v, x, y, 1})
		}
	})
	if len(p) > 0 {
		h = refit(h, p)
	}
	return h
}

// mesh: phép chiếu cộng độ lệch cục bộ đo ở các mẫu căn chỉnh, bù giấy cong.
func (l *locator) mesh(h *homography, version int) func(u, v float64) (float64, float64) {
	pos := alignAt[version]
	k := len(pos)
	du, dv, known := make([]float64, k*k), make([]float64, k*k), make([]bool, k*k)
	for i := range du {
		if known[i] = !hasAlign(k, i/k, i%k); !known[i] {
			if a, b, ok := l.findAlign(h, float64(pos[i%k])+.5, float64(pos[i/k])+.5, meshRadius, fineStep); ok {
				du[i], dv[i], known[i] = a, b, true
			}
		}
	}
	for i := range du { // chỗ không thấy: trung bình các chỗ kề
		if known[i] {
			continue
		}
		c := 0.
		for _, d := range [4][2]int{{-1, 0}, {1, 0}, {0, -1}, {0, 1}} {
			if x, y := i%k+d[0], i/k+d[1]; x >= 0 && y >= 0 && x < k && y < k && known[y*k+x] {
				du[i], dv[i], c = du[i]+du[y*k+x], dv[i]+dv[y*k+x], c+1
			}
		}
		if c > 0 {
			du[i], dv[i] = du[i]/c, dv[i]/c
		}
	}
	cell := func(x float64) (int, float64) {
		c := 0
		for c < k-2 && x > float64(pos[c+1])+.5 {
			c++
		}
		return c, (x - float64(pos[c]) - .5) / float64(pos[c+1]-pos[c])
	}
	return func(u, v float64) (float64, float64) {
		c, fx := cell(u)
		r, fy := cell(v)
		i := r*k + c
		mix := func(d []float64) float64 {
			return (1-fy)*((1-fx)*d[i]+fx*d[i+1]) + fy*((1-fx)*d[i+k]+fx*d[i+k+1])
		}
		return h.at(u+mix(du), v+mix(dv))
	}
}

// cells: độ đen từng ô, mỗi ô lấy 5 điểm.
func (l *locator) cells(n int, at func(u, v float64) (float64, float64)) []float64 {
	soft := make([]float64, n*n)
	for i := range soft {
		for _, o := range cellSpots {
			soft[i] += l.m.sample(at(float64(i%n)+.5+o[0], float64(i/n)+.5+o[1]))
		}
	}
	return soft
}

// solve: giải từ độ đen từng ô. doubt = đánh dấu các ô không chắc cho phần sửa lỗi.
func solve(soft []float64, n int, doubt bool) (string, bool) {
	val, grid := make([]float64, n*n), make([]bool, n*n)
	for _, k := range unsmears {
		for i, v := range soft {
			edge := -math.Abs(v)
			side := func(in bool, d int) float64 {
				if in {
					return soft[i+d]
				}
				return edge
			}
			v -= k * (side(i%n > 0, -1) + side(i%n < n-1, 1) + side(i >= n, -n) + side(i < n*n-n, n))
			grid[i], val[i] = v > 0, math.Abs(v)
		}
		trust := val
		if !doubt {
			trust = nil
		}
		if s, ok := decodeGrid(grid, n, trust); ok {
			return s, true
		}
	}
	return "", false
}

// clearRing: 4 góc ngoài của góc định vị, chỉ khi nó khớp rõ.
func (l *locator) clearRing(f *finder, ux, uy, vx, vy float64) *quad {
	q := ringQuad(f, ux, uy, vx, vy)
	if q == nil {
		return nil
	}
	h := fromQuad(finderSize, *q)
	if h == nil {
		return nil
	}
	var c match
	for y := -1; y <= finderSize; y++ {
		for x := -1; x <= finderSize; x++ {
			for _, oy := range edgeSpots {
				for _, ox := range edgeSpots {
					c.add(l.ink(h, float64(x)+ox, float64(y)+oy), finderBlack(x, y))
				}
			}
		}
	}
	if c.score() < crumpledFinder {
		return nil
	}
	return q
}

// nearVersions: các phiên bản gần ước lượng nhất.
func nearVersions(est float64) (out []int) {
	for v := max(int(est)-1, 1); v <= min(int(est)+2, maxVersion); v++ {
		out = append(out, v)
	}
	sort.SliceStable(out, func(i, j int) bool { return math.Abs(float64(out[i])-est) < math.Abs(float64(out[j])-est) })
	return out
}

func versionFrom(modules float64) float64 { return (modules + finderSize - 17) / 4 }

// crumpled: giấy nhăn, 3 góc rõ mà không phép chiếu nào khớp.
func (l *locator) crumpled(t triple) (symbol, bool) {
	if *l.tracks <= 0 {
		return symbol{}, false
	}
	ux, uy, vx, vy, lu, lv := axes(t)
	var r [3]*quad
	for i, f := range t.f {
		if r[i] = l.clearRing(f, ux, uy, vx, vy); r[i] == nil {
			return symbol{}, false
		}
	}
	est := versionFrom((lu/(r[0].wide()+r[1].wide()) + lv/(r[0].tall()+r[2].tall())))
	for i, v := range nearVersions(est) {
		if i == crumpledVersions {
			break
		}
		if s, ok := l.readWarp(v, r); ok {
			return s, true
		}
	}
	return symbol{}, false
}

func (l *locator) readWarp(version int, rings [3]*quad) (s symbol, ok bool) {
	if *l.tracks--; *l.tracks < 0 {
		return s, false
	}
	g := newWarp(l.m, version)
	if g.track(rings) < crumpledFit {
		return s, false
	}
	l.real = true
	soft := l.cells(g.n, g.at)
	if s.text, ok = solve(soft, g.n, false); !ok {
		s.text, ok = solve(soft, g.n, true)
	}
	for i := range s.q {
		s.q[i][0], s.q[i][1] = g.at(cornerOf(i, float64(g.n)))
	}
	return s, ok
}

type pairGuess struct {
	rings   [3]*quad
	version int
	score   float64
}

// locatePair: mã mất 1 góc định vị: thử mọi cách hiểu 2 góc còn lại rồi lần lưới.
func (l *locator) locatePair(a, b *finder) (symbol, bool) {
	const half = math.Sqrt2 / 2
	var l2 []pairGuess
	for i := 0; i < 2; i++ {
		long := math.Hypot(b.x-a.x, b.y-a.y)
		dx, dy := (b.x-a.x)/long, (b.y-a.y)/long
		l2 = append(l2, l.guessPair(a, b, 0, 1, dx, dy, -dy, dx, long)...)
		l2 = append(l2, l.guessPair(a, b, 0, 2, dy, -dx, dx, dy, long)...)
		l2 = append(l2, l.guessPair(a, b, 1, 2, (dy-dx)*half, (-dx-dy)*half, (dx+dy)*half, (dy-dx)*half, long*half)...)
		a, b = b, a
	}
	sort.SliceStable(l2, func(i, j int) bool { return l2[i].score > l2[j].score })
	for _, g := range l2[:min(pairTries, len(l2))] {
		if s, ok := l.readWarp(g.version, g.rings); ok {
			return s, true
		}
	}
	return symbol{}, false
}

func (l *locator) guessPair(p, q *finder, at, to int, ux, uy, vx, vy, long float64) (out []pairGuess) {
	rp, rq := l.clearRing(p, ux, uy, vx, vy), l.clearRing(q, ux, uy, vx, vy)
	if rp == nil || rq == nil {
		return nil
	}
	wide, tall := (rp.wide()+rq.wide())/2, (rp.tall()+rq.tall())/2
	module := tall
	switch {
	case at == 1:
		module = (wide + tall) / 2
	case to == 1:
		module = wide
	}
	est := versionFrom(long / module)
	var rings [3]*quad
	rings[at], rings[to] = rp, rq
	for _, v := range nearVersions(est) {
		off := math.Abs(float64(v) - est)
		if off >= pairSlack {
			continue
		}
		score := diagonalScore
		if at != 1 {
			score = l.pairTiming(rp, rq, to == 1, sizeOf(v))
		}
		if score >= pairTiming {
			out = append(out, pairGuess{rings, v, score - off*.05})
		}
	}
	return out
}

// pairTiming: đường định thời nối thẳng từ mép góc này sang mép góc kia.
func (l *locator) pairTiming(p, q *quad, row bool, n int) float64 {
	const s = (timingLine + .5) / finderSize
	mix := func(r *quad, a, b int) (float64, float64) {
		return r[a][0]*(1-s) + r[b][0]*s, r[a][1]*(1-s) + r[b][1]*s
	}
	x0, y0 := mix(p, 3, 2)
	x1, y1 := mix(q, 0, 1)
	if row {
		x0, y0 = mix(p, 1, 2)
		x1, y1 = mix(q, 0, 3)
	}
	var c match
	cells := n - 2*finderSize
	for i := 0; i < cells; i++ {
		for _, o := range edgeSpots {
			t := (float64(i) + o) / float64(cells)
			c.add(l.m.sample(x0+(x1-x0)*t, y0+(y1-y0)*t), i%2 == 1)
		}
	}
	return c.score()
}
