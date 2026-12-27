package qr

// Tìm góc định vị: 3 ô vuông lồng nhau ở góc mã, cắt ngang chỗ nào cũng ra đen trắng 1:1:3:1:1.

import (
	"math"
	"sort"
)

const (
	rowStep     = 2
	scanSlack   = .6
	crossSlack  = .75
	midStrict   = .7
	pixelSlack  = .5 // sai số làm tròn khi ô chỉ rộng 1–2 điểm
	axisRatio   = 2.5
	maxFinders  = 60
	maxRefined  = 150
	minHits     = .4 // khối giữa cao 3 ô, phải được nhiều hàng cắt trúng
	finderCell  = 32
	noRingReach = 6
)

type finder struct {
	x, y, module float64
	hits         int
	ring         [][2]int // bao lồi của vòng đen ngoài; rỗng = vòng đứt hoặc dính vật khác
}

type detector struct {
	m       *inkMap
	seen    []bool
	stack   []int
	runs    [5]int
	found   []*finder
	buckets map[[2]int][]*finder // tra nhanh theo vị trí
	widest  float64
}

func findersOf(m *inkMap) []*finder {
	d := &detector{m: m, seen: make([]bool, m.W*m.H), buckets: map[[2]int][]*finder{}}
	for y := 1; y < m.H; y += rowStep {
		a, b, c := 0, 0, 0 // các đoạn đen, trắng, đen gần nhất
		for x := 0; x < m.W; {
			white := x
			black := m.runEnd(x, y, false)
			if black >= m.W {
				break
			}
			x = m.runEnd(black, y, true)
			w, e := black-white, x-black
			if a > 0 && c+2 > b && c+2 > w {
				d.runs = [5]int{a, b, c, w, e}
				if d.matches(scanSlack) {
					d.consider(float64(x-e-w)-float64(c)/2, y, a+b+c+w+e)
				}
			}
			a, b, c = c, w, e
		}
	}
	var l []*finder
	for _, f := range d.found {
		if float64(f.hits) >= f.module*minHits {
			l = append(l, f)
		}
	}
	l = topHits(l, maxRefined)
	keep := l[:0]
	for _, f := range l {
		if d.refine(f) {
			keep = append(keep, f)
		}
	}
	return topHits(mergeSame(keep), maxFinders)
}

func topHits(l []*finder, n int) []*finder {
	sort.SliceStable(l, func(i, j int) bool { return l[i].hits > l[j].hits })
	return l[:min(n, len(l))]
}

func (d *detector) total() (n int) {
	for _, r := range d.runs {
		n += r
	}
	return n
}

func (d *detector) matches(slack float64) bool {
	n := d.total()
	if n < finderSize {
		return false
	}
	m := float64(n) / finderSize
	t := m*slack + pixelSlack
	for _, i := range []int{0, 1, 3, 4} {
		if math.Abs(float64(d.runs[i])-m) >= t {
			return false
		}
	}
	return math.Abs(float64(d.runs[2])-3*m) < 3*m*slack*midStrict+pixelSlack
}

func (d *detector) consider(cx float64, y, total int) {
	cell := func(x, y float64) [2]int { return [2]int{int(x) / finderCell, int(y) / finderCell} }
	reach := int(max(float64(total)/finderSize, d.widest)*1.5)/finderCell + 1
	at := cell(cx, float64(y))
	for by := at[1] - reach; by <= at[1]+reach; by++ {
		for bx := at[0] - reach; bx <= at[0]+reach; bx++ {
			for _, f := range d.buckets[[2]int{bx, by}] {
				if math.Abs(f.x-cx) < f.module && math.Abs(f.y-float64(y)) < f.module*1.5 {
					f.hits++
					return
				}
			}
		}
	}
	dy, ok := d.cross(int(cx), y, 0, 1, total)
	if !ok {
		return
	}
	high := d.total()
	cy := float64(y) + dy
	dx, ok := d.cross(int(cx), min(max(int(cy), 0), d.m.H-1), 1, 0, total)
	if !ok {
		return
	}
	f := &finder{x: float64(int(cx)) + dx, y: cy, module: float64(high+d.total()) / 14, hits: 1}
	d.found = append(d.found, f)
	d.widest = max(d.widest, f.module)
	k := cell(f.x, f.y)
	d.buckets[k] = append(d.buckets[k], f)
}

// cross: đi từ tâm ra 2 phía. Trả độ lệch tâm.
func (d *detector) cross(x, y, dx, dy, expect int) (float64, bool) {
	if !d.m.black(x, y) {
		return 0, false
	}
	px, py := x, y
	run := func(black bool, step int) (n int) {
		for px >= 0 && py >= 0 && px < d.m.W && py < d.m.H && d.m.black(px, py) == black && n <= expect*2 {
			n++
			px, py = px+step*dx, py+step*dy
		}
		return n
	}
	before := run(true, -1)
	d.runs[1] = run(false, -1)
	d.runs[0] = run(true, -1)
	px, py = x+dx, y+dy
	after := run(true, 1)
	d.runs[3] = run(false, 1)
	d.runs[4] = run(true, 1)
	d.runs[2] = before + after
	n := float64(d.total())
	if d.runs[0] == 0 || d.runs[4] == 0 || n > float64(expect)*axisRatio || float64(expect) > n*axisRatio || !d.matches(crossSlack) {
		return 0, false
	}
	return float64(after+1-before+1) / 2, true
}

// refine: tâm = trọng tâm khối đen giữa; vòng ngoài tô loang để lấy biên. false = chắc chắn không phải.
func (d *detector) refine(f *finder) bool {
	cx, cy := min(max(int(f.x), 0), d.m.W-1), min(max(int(f.y), 0), d.m.H-1)
	if !d.m.black(cx, cy) {
		return false
	}
	if n := d.flood(cx, cy, int(27*f.module*f.module)+16); n > 0 {
		sx, sy := 0, 0
		for _, p := range d.stack {
			sx, sy = sx+p%d.m.W, sy+p/d.m.W
		}
		nx, ny := float64(sx)/float64(n)+.5, float64(sy)/float64(n)+.5
		if math.Hypot(nx-f.x, ny-f.y) < f.module*1.5 {
			f.x, f.y, f.module = nx, ny, math.Sqrt(float64(n)/9)
		}
	}
	d.clean()
	f.ring = d.traceRing(f)
	return true
}

func (d *detector) traceRing(f *finder) (ring [][2]int) {
	y, x := min(max(int(f.y), 0), d.m.H-1), min(max(int(f.x), 0), d.m.W-1)
	x = d.m.runEnd(d.m.runEnd(x, y, true), y, false)
	if x >= d.m.W || float64(x)-f.x > f.module*noRingReach {
		return nil
	}
	expect := 24 * f.module * f.module
	if n := d.flood(x, y, int(expect*2)+16); float64(n) > expect*.5 {
		var edge [][2]int
		w := d.m.W
		for _, p := range d.stack {
			px, py := p%w, p/w
			if px > 0 && py > 0 && px < w-1 && py < d.m.H-1 && d.m.black(px-1, py) && d.m.black(px+1, py) && d.m.black(px, py-1) && d.m.black(px, py+1) {
				continue
			}
			edge = append(edge, [2]int{px, py})
		}
		ring = hull(edge)
	}
	d.clean()
	return ring
}

// hull: bao lồi (Andrew).
func hull(p [][2]int) (out [][2]int) {
	sort.Slice(p, func(i, j int) bool { return p[i][0] < p[j][0] || p[i][0] == p[j][0] && p[i][1] < p[j][1] })
	push := func(q [2]int, floor int) {
		for len(out) >= floor+2 {
			a, b := out[len(out)-2], out[len(out)-1]
			if (b[0]-a[0])*(q[1]-a[1])-(b[1]-a[1])*(q[0]-a[0]) > 0 {
				break
			}
			out = out[:len(out)-1]
		}
		out = append(out, q)
	}
	for _, q := range p {
		push(q, 0)
	}
	low := len(out) - 1
	for i := len(p) - 2; i >= 0; i-- {
		push(p[i], low)
	}
	return out
}

// flood: tô loang vùng đen vào d.stack. Trả diện tích, -1 nếu vượt limit.
func (d *detector) flood(x, y, limit int) int {
	w := d.m.W
	d.stack = append(d.stack[:0], y*w+x)
	d.seen[y*w+x] = true
	for i := 0; i < len(d.stack); i++ {
		p := d.stack[i]
		for _, q := range [4]int{p - 1, p + 1, p - w, p + w} {
			if q < 0 || q >= len(d.seen) || d.seen[q] || q == p-1 && p%w == 0 || q == p+1 && q%w == 0 || !d.m.black(q%w, q/w) {
				continue
			}
			if len(d.stack) >= limit {
				return -1
			}
			d.seen[q] = true
			d.stack = append(d.stack, q)
		}
	}
	return len(d.stack)
}

func (d *detector) clean() {
	for _, p := range d.stack {
		d.seen[p] = false
	}
}

func mergeSame(l []*finder) (out []*finder) {
	for _, f := range l {
		var same *finder
		for _, o := range out {
			if math.Hypot(o.x-f.x, o.y-f.y) < 2*max(o.module, f.module) {
				same = o
				break
			}
		}
		if same == nil {
			out = append(out, f)
			continue
		}
		same.hits += f.hits
		if same.ring == nil && f.ring != nil {
			same.ring, same.x, same.y, same.module = f.ring, f.x, f.y, f.module
		}
	}
	return out
}
