package vach

// So hình từng ký hiệu với đường sáng tối đo được, thử nhiều độ nhoè và độ dày mực, giữ vài cách đọc tốt nhất rồi đi tiếp.
// Dùng khi vạch mảnh chỉ còn là vệt xám nên đo mép không ra. Chỉ nhận khi đủ số kiểm tra và khớp sát.

import (
	"cmp"
	"math"
	"slices"
	"sort"
)

const (
	fitStep   = 2 // điểm so trên 1 đơn vị vạch
	fitBeam   = 48
	fitFirst  = 60    // số chỗ bắt đầu đem thử
	fitGood   = 0.030 // sai lệch bình phương trung bình tối đa của cả mã
	fitWorst  = 0.085 // … của 1 ký hiệu
	fitMargin = 1.12  // cách đọc khác phải kém hơn ngần này lần
	fitSyms   = 22    // mã đơn dài nhất 16 ký tự, thêm đầu, đuôi, đổi bộ chữ
	fitLuck   = 1.15
	fitWide   = 34   // nửa cửa sổ tìm mức trắng, đen (điểm)
	fitBlank  = 1.2  // tổng mực ở 3 đơn vị ngay ngoài 2 đầu mã: phải gần như trống
	fitThin   = 1.25 // điểm trên 1 đơn vị vạch, nhỏ nhất
	fitThick  = 8.0
	fitGrow   = 1.04                     // bước thử cỡ vạch
	fitShort  = (6*symUnits + stopUnits) // mã ngắn nhất đáng đọc (đơn vị vạch)
)

var (
	fitBlurs = []float64{.35, .6, .9}        // độ nhoè, tính theo đơn vị vạch
	fitGains = []float64{-.35, -.15, 0, .15} // vạch in mảnh đi / dày lên
	fitMoves = []float64{-.35, 0, .35}
	fitUnits = []float64{.965, 1, 1.035}
)

// shape: hình của mọi ký hiệu ở 1 độ nhoè, 1 độ dày.
type shape struct {
	sym  [startC + 1][symUnits * fitStep]float64
	stop [stopUnits * fitStep]float64
}

var fitShapes = func() (out []*shape) {
	for _, b := range fitBlurs {
		for _, g := range fitGains {
			s := &shape{}
			for i := range s.sym {
				shapeOf(s.sym[i][:], "1"+table[i]+"1", b, g)
			}
			shapeOf(s.stop[:], "1"+stopSix+"29", b, g)
			out = append(out, s)
		}
	}
	return out
}()

// shapeOf: mức mực (0…1) tại các điểm giữa ký hiệu; pat bắt đầu bằng khe trước nó, kết thúc bằng phần kế sau.
func shapeOf(out []float64, pat string, blur, gain float64) {
	for k := range out {
		x, ink := (float64(k)+.5)/fitStep, 0.0
		p := -float64(pat[0] - '0')
		for i := 0; i < len(pat); i++ {
			end := p + float64(pat[i]-'0')
			if i%2 == 1 {
				ink += (math.Erf((end+gain/2-x)/(blur*math.Sqrt2)) - math.Erf((p-gain/2-x)/(blur*math.Sqrt2))) / 2
			}
			p = end
		}
		out[k] = ink
	}
}

type fitState struct {
	from      float64
	pos, unit float64
	cost      float64 // tổng sai lệch
	form      int
	syms      []uint8
}

// off: ký hiệu c lệch với các điểm đo bao nhiêu. Quá fitWorst thì thôi, khỏi cộng hết.
func (s *shape) off(c int, got *[symUnits * fitStep]float64) float64 {
	const n = symUnits * fitStep
	e := 0.0
	for i, t := range &s.sym[c] {
		d := got[i] - t
		if e += d * d; e > fitWorst*n {
			return fitWorst
		}
	}
	return e / n
}

var startSyms = [3][]uint8{{startA}, {startA + 1}, {startC}}

// hit: 1 mã đọc được trên 1 đường, từ đâu tới đâu.
type hit struct {
	code     string
	from, to float64
	cost     float64
}

func (h hit) over(o hit) bool { return h.from < o.to && o.from < h.to }

// fitLine: các mã trên 1 đường, thử cả 2 chiều. Chỗ nào có 2 cách đọc sát nhau thì bỏ.
func fitLine(v []float64) (out []hit) {
	back := make([]float64, len(v))
	for i := range v {
		back[len(v)-1-i] = v[i]
	}
	l := fitOne(v)
	for _, h := range fitOne(back) {
		h.from, h.to = float64(len(v))-h.to, float64(len(v))-h.from
		l = append(l, h)
	}
	for i, h := range l {
		ok := h.cost <= fitGood
		for k, o := range l {
			ok = ok && (k == i || !h.over(o) || h.cost*fitMargin < o.cost)
		}
		if ok {
			out = append(out, h)
		}
	}
	return out
}

// fitOne: các cách đọc theo 1 chiều, mỗi mã giữ lần khớp nhất.
func fitOne(v []float64) (out []hit) {
	low, high := slide(v, fitWide, false), slide(v, fitWide, true)
	ink := make([]float64, len(v))
	for i := range v {
		if d := high[i] - low[i]; d >= photoLight {
			ink[i] = (high[i] - v[i]) / d
		}
	}
	at := func(x float64) float64 {
		if x <= 0 || x >= float64(len(ink)-1) {
			return 0
		}
		i := int(x)
		return ink[i] + (ink[i+1]-ink[i])*(x-float64(i))
	}
	blank := func(x, unit float64) bool { return at(x+unit)+at(x+2*unit)+at(x+3*unit) < fitBlank }
	var beam []fitState
	var got [symUnits * fitStep]float64
	for unit := fitThin; unit < fitThick && unit*fitShort < float64(len(v)); unit *= fitGrow {
		for p := 0.0; p < float64(len(v))-fitShort*unit; p += unit * .5 {
			if !blank(p, -unit) || at(p+unit) < .5 { // trước mã phải trống, vạch đầu dày 2 đơn vị
				continue
			}
			for i := range got {
				got[i] = at(p + (float64(i)+.5)/fitStep*unit)
			}
			for f, s := range fitShapes {
				for c := startA; c <= startC; c++ {
					if e := s.off(c, &got); e < fitWorst {
						beam = append(beam, fitState{from: p, pos: p + symUnits*unit, unit: unit, cost: e, form: f, syms: startSyms[c-startA]})
					}
				}
			}
		}
	}
	beam = trim(beam, fitFirst, 5)
	best, wrong := map[string]hit{}, []hit(nil)
	for step := 0; step < fitSyms && len(beam) > 0; step++ {
		var next []fitState
		for _, b := range beam {
			s := fitShapes[b.form]
			if len(b.syms) >= minSyms-1 {
				e := 0.0
				for i, w := range s.stop {
					d := at(b.pos+(float64(i)+.5)/fitStep*b.unit) - w
					e += d * d
				}
				if e /= stopUnits * fitStep; e < fitWorst && blank(b.pos+stopUnits*b.unit, b.unit) {
					h := hit{text(b.syms), b.from, b.pos + stopUnits*b.unit, (b.cost + e) / float64(len(b.syms)+1)}
					if old, ok := best[h.code]; h.code != "" && (!ok || h.cost < old.cost) {
						best[h.code] = h
					}
					if h.code == "" { // sai số kiểm tra: giữ để biết có cách đọc nào khớp hơn hẳn không
						wrong = append(wrong, h)
					}
				}
			}
			var top [startA]fitState // mỗi ký hiệu chỉ giữ cách đặt khớp nhất; unit 0 = chưa có
			for _, k := range fitUnits {
				unit := b.unit * k
				for _, m := range fitMoves {
					p := b.pos + m*unit
					for i := range got {
						got[i] = at(p + (float64(i)+.5)/fitStep*unit)
					}
					for c := range top {
						if e := s.off(c, &got); e < fitWorst && (top[c].unit == 0 || b.cost+e < top[c].cost) {
							top[c] = fitState{from: b.from, pos: p + symUnits*unit, unit: unit, cost: b.cost + e, form: b.form}
						}
					}
				}
			}
			for c, t := range top {
				if t.unit != 0 {
					t.syms = append(append(make([]uint8, 0, len(b.syms)+1), b.syms...), uint8(c))
					next = append(next, t)
				}
			}
		}
		beam = trim(next, fitBeam, 4)
	}
	for _, h := range best { // hình khớp hơn hẳn lại là dãy sai số kiểm tra → mã này chỉ là trùng hợp
		ok := true
		for _, w := range wrong {
			ok = ok && !(h.over(w) && w.cost*fitLuck < h.cost)
		}
		if ok {
			out = append(out, h)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].cost < out[j].cost || out[i].cost == out[j].cost && out[i].code < out[j].code
	})
	return out
}

// trim: giữ n cách đọc tốt nhất; cùng 1 dãy ký hiệu chỉ giữ vài bản (khác độ nhoè, cỡ vạch) để còn chỗ cho dãy khác.
func trim(l []fitState, n, same int) []fitState {
	slices.SortFunc(l, func(a, b fitState) int {
		if c := cmp.Compare(a.cost, b.cost); c != 0 {
			return c
		}
		return cmp.Compare(a.syms[len(a.syms)-1], b.syms[len(b.syms)-1])
	})
	count := map[string]int{}
	out := make([]fitState, 0, min(n, len(l)))
	for _, x := range l {
		if len(out) == n {
			break
		}
		if k := x.key(); count[k] < same {
			count[k]++
			out = append(out, x)
		}
	}
	return out
}

func (s fitState) key() string {
	if len(s.syms) == 1 { // mới bắt đầu: khác chỗ là khác dãy
		return string([]byte{s.syms[0], byte(s.pos / 8)})
	}
	return string(s.syms)
}
