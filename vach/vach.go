// Package vach: đọc mã vạch Code 128 trong ảnh tem đen trắng. Thuần tính toán, không đụng máy in hay mạng.
package vach

import "strings"

// Dots: ảnh đen trắng, true = đen.
type Dots interface {
	Size() (w, h int)
	Ink(x, y int) bool
}

// Độ rộng 6 vạch / khe của từng ký hiệu 0…105 (tổng 11). Ký hiệu dừng có 7 vạch.
var table = strings.Fields("212222 222122 222221 121223 121322 131222 122213 122312 132212 221213 221312 231212 112232 122132 122231 113222 123122 123221 223211 221132 221231 213212 223112 312131 311222 321122 321221 312212 322112 322211 212123 212321 232121 111323 131123 131321 112313 132113 132311 211313 231113 231311 112133 112331 132131 113123 113321 133121 313121 211331 231131 213113 213311 213131 311123 311321 331121 312113 312311 332111 314111 221411 431111 111224 111422 121124 121421 141122 141221 112214 112412 122114 122411 142112 142211 241211 221114 413111 241112 134111 111242 121142 121241 114212 124112 124211 411212 421112 421211 212141 214121 412121 111143 111341 131141 114113 114311 411113 411311 113141 114131 311141 411131 211412 211214 211232")

const stopSix = "233111" // 6 vạch đầu của ký hiệu dừng, theo sau là vạch rộng 2

const (
	symUnits  = 11
	startA    = 103
	startC    = 105
	stopUnits = 13
	minSyms   = 4  // bắt đầu + ít nhất 2 ký tự + số kiểm tra
	maxSyms   = 40 // mã vạch trên tem không dài hơn
	maxOff    = 2.6
	bandMin   = 16 // vạch cao ít nhất ngần này hàng
	bandEdges = 40 // số lần đổi đen trắng của 1 hàng mã vạch
	sameRow   = 16 // 2 hàng liền nhau khác dưới 1/16 bề ngang: cùng 1 mã vạch
)

// Bars: độ rộng các vạch, khe của 1 mã (bộ B), để vẽ ảnh thử.
func Bars(code string) string {
	sum, pat := startA+1, table[startA+1]
	for i, c := range code {
		sum += (i + 1) * int(c-' ')
		pat += table[c-' ']
	}
	return pat + table[sum%startA] + stopSix + "2"
}

// Band: 1 mã vạch trên ảnh, từ trên xuống. Text rỗng = thấy vạch mà đọc không ra.
type Band struct {
	Text string
	Y, H int
}

// Read: mọi mã vạch trong ảnh, đúng thứ tự. Tem xoay ngang thì đọc theo cột.
func Read(d Dots) []Band {
	a, b := scan(d), scan(turn{d})
	if good(b) > good(a) || good(b) == good(a) && len(b) > len(a) {
		return b
	}
	return a
}

func good(l []Band) (n int) {
	for _, b := range l {
		if b.Text != "" {
			n++
		}
	}
	return n
}

// turn: ảnh nhìn ngang.
type turn struct{ d Dots }

func (t turn) Size() (int, int)  { w, h := t.d.Size(); return h, w }
func (t turn) Ink(x, y int) bool { return t.d.Ink(y, x) }

func row(d Dots, y, w int) []bool {
	r := make([]bool, w)
	for x := range r {
		r[x] = d.Ink(x, y)
	}
	return r
}

func edges(r []bool) (n int) {
	for i := 1; i < len(r); i++ {
		if r[i] != r[i-1] {
			n++
		}
	}
	return n
}

func diff(a, b []bool) (n int) {
	for i := range a {
		if a[i] != b[i] {
			n++
		}
	}
	return n
}

// scan: tìm các dải hàng gần giống nhau và nhiều vạch, đọc từng dải.
func scan(d Dots) (out []Band) {
	w, h := d.Size()
	var band [][]bool
	from := 0
	flush := func(end int) {
		if len(band) >= bandMin {
			out = append(out, Band{Text: readBand(band), Y: from, H: end - from})
		}
		band = nil
	}
	for y := 0; y < h; y++ {
		r := row(d, y, w)
		if edges(r) < bandEdges || len(band) > 0 && diff(r, band[len(band)-1]) > w/sameRow {
			flush(y)
		}
		if edges(r) >= bandEdges {
			if len(band) == 0 {
				from = y
			}
			band = append(band, r)
		}
	}
	flush(h)
	return out
}

// readBand: đọc hàng trung bình của cả dải trước (chịu được lấm tấm), không ra thì thử từng hàng, lấy mã được nhiều hàng nhất.
func readBand(rows [][]bool) string {
	avg := make([]bool, len(rows[0]))
	for x := range avg {
		n := 0
		for _, r := range rows {
			if r[x] {
				n++
			}
		}
		avg[x] = 2*n > len(rows)
	}
	if t := readRow(avg); t != "" {
		return t
	}
	votes, best := map[string]int{}, ""
	for _, r := range rows {
		if t := readRow(r); t != "" {
			if votes[t]++; votes[t] > votes[best] {
				best = t
			}
		}
	}
	return best
}

func readRow(r []bool) string {
	if t := readRuns(runs(r)); t != "" {
		return t
	}
	back := make([]bool, len(r)) // tem lộn đầu
	for i := range r {
		back[len(r)-1-i] = r[i]
	}
	return readRuns(runs(back))
}

// runs: độ rộng các đoạn, bắt đầu bằng đoạn trắng (có thể 0).
func runs(r []bool) (out []float64) {
	ink, n := false, 0
	for _, b := range r {
		if b != ink {
			out = append(out, float64(n))
			ink, n = b, 0
		}
		n++
	}
	return append(out, float64(n))
}

func readRuns(l []float64) string {
	for i := 1; i+6*minSyms < len(l); i += 2 { // đoạn đen
		if t, _ := readFrom(l, i); t != "" {
			return t
		}
	}
	return ""
}

// readFrom: thử coi đoạn i là vạch đầu của ký hiệu bắt đầu. end = đoạn ngay sau vạch cuối.
func readFrom(l []float64, i int) (code string, end int) {
	first, _ := match(l[i:i+6], startA, startC+1)
	if first < 0 {
		return "", 0
	}
	syms := []int{first}
	for k := i + 6; k+7 <= len(l) && len(syms) < maxSyms; k += 6 {
		if isStop(l[k : k+7]) {
			return text(syms), k + 7
		}
		s, _ := match(l[k:k+6], 0, startA)
		if s < 0 {
			return "", 0
		}
		syms = append(syms, s)
	}
	return "", 0
}

// off: tổng độ lệch giữa 6 đoạn đo được và mẫu, tính bằng đơn vị vạch. Khổ ảnh co lẻ nên so cả độ rộng từng cặp vạch + khe:
// chỗ ngả đen trắng lệch thì vạch dày lên, khe mỏng đi, tổng vẫn đúng.
func off(l []float64, pat string, units float64) (d float64) {
	sum := 0.0
	for _, x := range l {
		sum += x
	}
	unit := sum / units
	for i := range pat {
		d += abs(l[i]/unit-float64(pat[i]-'0')) / 2
		if i > 0 {
			d += abs((l[i]+l[i-1])/unit-float64(pat[i]-'0'+pat[i-1]-'0')) / 2
		}
	}
	return d
}

func abs(x float64) float64 {
	if x < 0 {
		return -x
	}
	return x
}

func match(l []float64, from, to int) (best int, score float64) {
	best, score = -1, maxOff
	for s := from; s < to; s++ {
		if d := off(l, table[s], symUnits); d < score {
			best, score = s, d
		}
	}
	return best, score
}

func isStop(l []float64) bool {
	d := off(l, stopSix+"2", stopUnits)
	_, s := match(l[:6], 0, startA)
	return d < maxOff && d <= s+0.5
}

// text: giải mã các ký hiệu, kiểm số kiểm tra. Rỗng = sai.
func text[T int | uint8](list []T) string {
	var syms [maxSyms + 1]int
	for i, v := range list {
		syms[i] = int(v)
	}
	n := len(list)
	if n < minSyms {
		return ""
	}
	sum := syms[0]
	for i := 1; i < n-1; i++ {
		sum += i * syms[i]
	}
	if sum%startA != syms[n-1] {
		return ""
	}
	var b strings.Builder
	set, shift := byte('A'+syms[0]-startA), false
	for _, s := range syms[1 : n-1] {
		cur := set
		if shift {
			cur, shift = 'A'+'B'-set, false
		}
		switch {
		case cur == 'C' && s < 100:
			b.WriteByte(byte('0' + s/10))
			b.WriteByte(byte('0' + s%10))
		case cur != 'C' && s < 64, cur == 'B' && s < 95:
			b.WriteByte(byte(' ' + s))
		case s == 99:
			set = 'C'
		case s == 100 && cur != 'B':
			set = 'B'
		case s == 101 && cur != 'A':
			set = 'A'
		case s == 98 && cur != 'C':
			shift = true
		case s == 102: // FNC1
		default:
			return ""
		}
	}
	return b.String()
}
