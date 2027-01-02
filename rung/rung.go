// Package rung: gỡ nhoè do rung tay cho ảnh chụp mã. Tay rung lúc chụp kéo mỗi điểm thành một vệt gần như đều, dài L.
// Vệt đều xoá sạch các tần số 1/L, 2/L nên phổ có hố ở đó: tìm hố là biết L, rồi lọc ngược lại.
//
// Theo cách làm của lõi qrcore 1.0.0-thu17 (dự án ShipKey, Kotlin, Apache-2.0, cùng chủ với bot này).
package rung

import (
	"math"
	"sort"
)

const (
	holes      = 2 // số hố đem xét
	holeNear   = .1
	holeFar    = .3
	windowBlur = .8
	lowRank    = .03
	highRank   = .97
	steepRank  = .98
	softShare  = .1  // vệt nào cũng kèm chút mất nét
	shortest   = 3.5 // điểm ảnh; ngắn hơn thì cách thường đọc được
	longest    = 40.
	lengthStep = 1.03
)

// Mức nhiễu của bộ lọc: nhỏ thì vạch sắc, lớn thì ít gợn; ảnh nào hợp mức nào không biết trước.
const calmNoise, sharpNoise = .01, .003

// Lengths: các độ dài vệt đem thử.
var Lengths = func() (l []float64) {
	for x := shortest; x <= longest; x *= lengthStep {
		l = append(l, x)
	}
	return l
}()

// Wave: biến đổi Fourier nhanh trên Re, Im; cỡ là luỹ thừa của 2. Không dùng chung giữa các luồng.
type Wave struct {
	Re, Im   []float64
	cos, sin []float64
}

func NewWave(size int) *Wave {
	w := &Wave{make([]float64, size), make([]float64, size), make([]float64, size/2), make([]float64, size/2)}
	for i := range w.cos {
		w.sin[i], w.cos[i] = math.Sincos(2 * math.Pi * float64(i) / float64(size))
	}
	return w
}

// SizeFor: luỹ thừa của 2 nhỏ nhất chứa vừa n điểm.
func SizeFor(n int) int {
	s := 64
	for s < n {
		s *= 2
	}
	return s
}

func (w *Wave) Clear() {
	clear(w.Re)
	clear(w.Im)
}

// Run: back = biến đổi ngược, chưa chia cho cỡ.
func (w *Wave) Run(back bool) {
	n, re, im := len(w.Re), w.Re, w.Im
	for i, j := 1, 0; i < n; i++ {
		bit := n >> 1
		for ; j&bit != 0; bit >>= 1 {
			j ^= bit
		}
		if j |= bit; i < j {
			re[i], re[j], im[i], im[j] = re[j], re[i], im[j], im[i]
		}
	}
	sign := 1.
	if back {
		sign = -1
	}
	for span := 2; span <= n; span *= 2 {
		half, step := span/2, n/span
		for i := 0; i < n; i += span {
			for k := 0; k < half; k++ {
				c, s := w.cos[k*step], sign*w.sin[k*step]
				u, v := i+k, i+k+half
				x, y := re[v]*c+im[v]*s, im[v]*c-re[v]*s
				re[v], im[v] = re[u]-x, im[u]-y
				re[u], im[u] = re[u]+x, im[u]+y
			}
		}
	}
}

// Probe: gom phổ, độ sáng và độ dốc của nhiều hàng cùng hướng, rồi đoán độ dài vệt.
type Probe struct {
	w              *Wave
	n              int
	window         []float64
	power          []float64
	levels, slopes [256]int
	total          int
	half           []float64 // hàng đang chờ ghép đôi
}

// NewProbe: các hàng dài n điểm.
func NewProbe(w *Wave, n int) *Probe {
	p := &Probe{w: w, n: n, window: make([]float64, n), power: make([]float64, len(w.Re)/2)}
	for i := range p.window {
		p.window[i] = .5 - .5*math.Cos(2*math.Pi*float64(i)/float64(max(n-1, 1)))
	}
	return p
}

// Add: thêm 1 hàng. Hai hàng đi chung 1 phép biến đổi.
func (p *Probe) Add(line []float64) {
	mean := 0.
	for _, v := range line {
		mean += v / float64(p.n)
	}
	out := make([]float64, p.n)
	for i, v := range line {
		p.levels[level(v)]++
		if i > 1 {
			p.slopes[level(math.Abs(v-line[i-2]))]++
		}
		out[i] = (v - mean) * p.window[i]
	}
	p.total += p.n
	if p.half == nil {
		p.half = out
		return
	}
	p.flush(out)
}

func level(v float64) int { return min(max(int(v), 0), 255) }

func (p *Probe) flush(other []float64) {
	if p.half == nil {
		return
	}
	p.w.Clear()
	copy(p.w.Re, p.half)
	copy(p.w.Im, other)
	p.half = nil
	p.w.Run(false)
	for i := 1; i < len(p.power); i++ {
		j := len(p.w.Re) - i
		p.power[i] += p.w.Re[i]*p.w.Re[i] + p.w.Im[i]*p.w.Im[i] + p.w.Re[j]*p.w.Re[j] + p.w.Im[j]*p.w.Im[j]
	}
}

func rank(hist *[256]int, total int, share float64) int {
	left := int(float64(total) * share)
	for i, n := range hist {
		if left -= n; left < 0 {
			return i
		}
	}
	return 255
}

// Guess: 1 độ dài đáng thử. Depth = hố sâu hơn hai bên bao nhiêu (log công suất).
type Guess struct {
	At     int // chỉ số trong Lengths
	Length float64
	Depth  float64
}

// Guesses: các độ dài đáng thử, đáng nhất trước. Độ dốc của cạnh khoanh L vào 1 khoảng: vệt dài L thì cạnh chỉ dốc cỡ 1/L,
// low…high là khoảng cho phép của độ dốc × L.
func (p *Probe) Guesses(low, high float64) (out []Guess) {
	p.flush(nil)
	if p.total == 0 {
		return nil
	}
	size := len(p.w.Re)
	sums := make([]float64, len(p.power)+1)
	for i, v := range p.power {
		sums[i+1] = sums[i] + math.Log(v+1)
	}
	span := max(rank(&p.levels, p.total, highRank)-rank(&p.levels, p.total, lowRank), 1)
	steep := float64(rank(&p.slopes, p.total, steepRank)) / 2 / float64(span)
	blur := max(1, float64(size)/float64(p.n)*windowBlur)
	depth := make([]float64, len(Lengths))
	for i, l := range Lengths {
		depth[i] = holeDepth(sums, float64(size)/l, blur)
	}
	for i, l := range Lengths {
		if s := l * steep; s < low || s > high || i > 0 && depth[i] < depth[i-1] || i+1 < len(Lengths) && depth[i] <= depth[i+1] {
			continue
		}
		out = append(out, Guess{i, l, depth[i]})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Depth > out[j].Depth })
	return out
}

func holeDepth(sums []float64, base, blur float64) float64 {
	limit := len(sums) - 1
	mean := func(from, to float64) float64 {
		a := min(max(int(from+.5), 0), limit-1)
		b := min(max(int(to+.5), a), limit-1)
		return (sums[b+1] - sums[a]) / float64(b-a+1)
	}
	sum, weight := 0., 0.
	for k := 1.; k <= holes; k++ {
		c := k * base
		if c+holeFar*base >= float64(limit) {
			break
		}
		sum += ((mean(c-holeFar*base, c-holeNear*base)+mean(c+holeNear*base, c+holeFar*base))/2 - mean(c-blur, c+blur)) / k
		weight += 1 / k
	}
	if weight == 0 {
		return math.Inf(-1)
	}
	return sum / weight
}

// Filter: bộ lọc Wiener khử vệt dài length; sharp = vạch sắc hơn, nhiều gợn hơn. Không dùng chung giữa các luồng.
type Filter struct {
	w    *Wave
	gain []float64
}

func NewFilter(w *Wave, length float64, sharp bool) *Filter {
	noise := calmNoise
	if sharp {
		noise = sharpNoise
	}
	size := len(w.Re)
	f := &Filter{w, make([]float64, size)}
	for i := 0; i <= size/2; i++ {
		x := math.Pi * float64(i) / float64(size) * length
		pass := 1.
		if i > 0 {
			pass = math.Sin(x) / x
		}
		soft := x * softShare
		pass *= math.Exp(-2 * soft * soft)
		g := pass * (1 + noise) / (pass*pass + noise) / float64(size)
		f.gain[i], f.gain[(size-i)%size] = g, g
	}
	return f
}

// Apply: khử vệt 2 hàng a, b tại chỗ (b nil = chỉ 1 hàng). Hai đầu hàng nối dần vào nhau để không thấy bậc giả.
func (f *Filter) Apply(a, b []float64) {
	size := len(f.w.Re)
	pad := (size - len(a)) / 2
	put := func(line, out []float64) {
		if len(line) == 0 {
			clear(out)
			return
		}
		copy(out[pad:], line)
		first, last, free := line[0], line[len(line)-1], size-len(line)
		for i := 0; i < free; i++ {
			out[(pad+len(line)+i)%size] = last + (first-last)*float64(i+1)/float64(free+1)
		}
	}
	put(a, f.w.Re)
	put(b, f.w.Im)
	f.w.Run(false)
	for i, g := range f.gain {
		f.w.Re[i] *= g
		f.w.Im[i] *= g
	}
	f.w.Run(true)
	copy(a, f.w.Re[pad:])
	copy(b, f.w.Im[pad:])
}
