// Package qr: đọc mã QR trong ảnh chụp tem. Thuần tính toán, không đụng mạng hay ổ đĩa.
//
// Chuyển sang Go từ lõi qrcore 1.0.0-thu17 của dự án ShipKey (Kotlin, Apache-2.0, cùng chủ với bot này), chỉ lấy phần tem cần:
// ảnh tĩnh, phiên bản 1–15, không đọc mã đảo màu, soi gương, mặt cong (ảnh rung tay: package rung).
// Luồng: tách đen trắng theo vùng → tìm góc định vị → ghép 3 góc → khớp phép chiếu → lấy mẫu từng ô → sửa lỗi.
// Giấy nhăn thì lần lưới (nhan.go); mất 1 góc thì đoán từ 2 góc còn lại.
package qr

import (
	"math"
	"sort"
)

const (
	maxSide     = 1800 // ảnh to hơn thì thu nhỏ một nửa cho tới khi vừa
	enlargeSide = 1300 // ảnh nhỏ hơn mới phóng to
	minSide     = 40
	maxTriples  = 600
	maxTries    = 24 // số lần giải hỏng cả quá trình, để ảnh rối không làm treo
	quickTries  = 6
	maxTracks   = 40
	maxPairs    = 15
	pairFinders = 6
	pairModules = 1.6
	pairMin     = 12.
	pairMax     = 80.
)

// Code: 1 mã đọc được. X, Y = tâm mã trong ảnh gốc.
type Code struct {
	Text string
	X, Y float64
}

type fix int

const (
	asIs fix = iota
	stretch
	sharpen
)

// pass: 1 lượt quét. shift 0 = cỡ làm việc, 1 = nhỏ một nửa, -1 = to gấp đôi. part = cửa sổ tách đen trắng (cạnh ảnh / part).
type pass struct {
	shift, part int
	fix         fix
}

const wide, medium, narrow = 6, 14, 30

var passes = []pass{{0, wide, asIs}, {0, wide, stretch}, {0, wide, sharpen}, {0, narrow, asIs}, {1, wide, asIs}, {-1, wide, asIs},
	{0, medium, asIs}, {-1, narrow, asIs}, {1, medium, asIs}, {2, wide, asIs}}

type level struct {
	g     Gray
	scale float64 // điểm ở cỡ này trên 1 điểm ảnh gốc
}

type scanner struct {
	base   int
	levels map[int]*level
	tries  int
	tracks int
	found  []symbol // góc tính theo ảnh gốc
}

// Read: mọi mã QR trong ảnh. Chạy lần lượt các lượt cho tới khi đã đọc hết những gì trông giống mã.
func Read(g Gray) []Code { return read(g, passes, maxTries) }

// Quick: chỉ 1 lượt, cho ảnh đã gỡ nhoè và sẽ còn thử kiểu khác.
func Quick(g Gray) []Code { return read(g, passes[:1], quickTries) }

func read(g Gray, passes []pass, tries int) (out []Code) {
	if min(g.W, g.H) < minSide || len(g.Pix) < g.W*g.H {
		return nil
	}
	s := &scanner{levels: map[int]*level{0: {g, 1}}, tries: tries, tracks: maxTracks}
	for max(g.W, g.H)>>s.base > maxSide {
		s.base++
	}
	for _, p := range passes {
		if left := s.run(p); s.tries <= 0 || len(s.found) > 0 && !left {
			break
		}
	}
	for _, f := range s.found {
		c := Code{Text: f.text}
		for _, p := range f.q {
			c.X, c.Y = c.X+p[0]/4, c.Y+p[1]/4
		}
		out = append(out, c)
	}
	return out
}

// at: ảnh ở 1 cỡ, chỉ dựng khi cần. nil = không dùng cỡ này.
func (s *scanner) at(shift int) *level {
	if l, ok := s.levels[shift]; ok {
		return l
	}
	var l *level
	if shift < 0 {
		if top := s.levels[0]; shift == -1 && max(top.g.W, top.g.H) <= enlargeSide {
			l = &level{top.g.doubled(), 2}
		}
	} else if big := s.at(shift - 1); big != nil && min(big.g.W, big.g.H) >= 2*minSide {
		l = &level{big.g.halved(), big.scale / 2}
	}
	s.levels[shift] = l
	return l
}

// run: 1 lượt. left = còn chỗ trông giống mã thật mà chưa đọc được.
func (s *scanner) run(p pass) (left bool) {
	lv := s.at(s.base + p.shift)
	if lv == nil {
		return false
	}
	g := lv.g
	switch p.fix {
	case stretch:
		g = g.stretched()
	case sharpen:
		g = g.sharpened()
	}
	m := inkOf(g, p.part)
	l := &locator{m: m, tracks: &s.tracks}
	all := findersOf(m)
	used := map[*finder]bool{}
	cover := func(q quad) { // góc định vị nằm trong mã đã đọc thì thôi
		for _, f := range all {
			used[f] = used[f] || q.has(f.x/lv.scale, f.y/lv.scale)
		}
	}
	for _, f := range s.found {
		cover(f.q)
	}
	free := func(t triple) bool { return !used[t.f[0]] && !used[t.f[1]] && !used[t.f[2]] }
	keep := func(f symbol) {
		for i := range f.q {
			f.q[i][0], f.q[i][1] = f.q[i][0]/lv.scale, f.q[i][1]/lv.scale
		}
		s.found = append(s.found, f)
		cover(f.q)
	}
	var failed []triple
	for _, t := range triples(all, maxTriples) {
		if !free(t) {
			continue
		}
		if s.tries <= 0 {
			break
		}
		if f, ok := l.locate(t); ok {
			keep(f)
			used[t.f[0]], used[t.f[1]], used[t.f[2]] = true, true, true
		} else if l.real {
			failed = append(failed, t)
			s.tries--
		}
	}
	if len(s.found) == 0 {
		if f, ok := l.pairs(all, used); ok {
			keep(f)
		}
	}
	for _, t := range failed {
		left = left || free(t)
	}
	return left
}

// pairs: không bộ ba nào đọc được: thử các cặp góc rõ nhất, phòng khi góc thứ ba bị che hay rách.
func (l *locator) pairs(all []*finder, used map[*finder]bool) (symbol, bool) {
	var top []*finder
	for _, f := range all {
		if f.ring != nil && !used[f] {
			top = append(top, f)
		}
	}
	sort.SliceStable(top, func(i, j int) bool { return float64(top[i].hits)/top[i].module > float64(top[j].hits)/top[j].module })
	top = top[:min(pairFinders, len(top))]
	left := maxPairs
	for i, a := range top {
		for _, b := range top[i+1:] {
			far := math.Hypot(a.x-b.x, a.y-b.y) / ((a.module + b.module) / 2)
			if max(a.module, b.module) > pairModules*min(a.module, b.module) || far < pairMin || far > pairMax {
				continue
			}
			if left--; left < 0 {
				return symbol{}, false
			}
			if s, ok := l.locatePair(a, b); ok {
				return s, true
			}
		}
	}
	return symbol{}, false
}

// has: điểm nằm trong tứ giác, cho lệch 1 điểm ảnh.
func (q *quad) has(x, y float64) bool {
	in, out := false, false
	for i := range q {
		j := (i + 1) % 4
		dx, dy := q[j][0]-q[i][0], q[j][1]-q[i][1]
		s := (dx*(y-q[i][1]) - dy*(x-q[i][0])) / max(math.Hypot(dx, dy), 1)
		in, out = in || s > 1, out || s < -1
	}
	return !(in && out)
}
