package vach

// Sửa mã vạch cho nét trên máy in nhiệt: đầu in chỉ in được chấm tròn, tem co theo tỉ lệ lẻ thì các vạch đáng lẽ bằng nhau lại
// lệch nhau 1 chấm (có vạch 2, có vạch 3), súng khó đọc. Ở đây vẽ lại đúng mã đó, mỗi đơn vị vạch rộng tròn chấm.

import "math"

const (
	unitMin = 2   // chấm / đơn vị: 1 chấm thì đầu in không đều nổi
	quiet   = 5   // khoảng trắng phải còn ở mỗi bên, tính bằng đơn vị vạch
	reshape = .17 // mã to ra hay nhỏ đi hơn mức này thì thôi, để nguyên
)

// Sharpen: sửa mọi mã vạch đọc được trên ảnh w×h (true = đen), trả số mã đã sửa. Mã không đọc ra, hay không có chỗ, thì để nguyên.
func Sharpen(ink []bool, w, h int) (n int) {
	g := &grid{ink: ink, w: w, h: h}
	n = g.sharpen()
	g.turned = true
	return n + g.sharpen()
}

// grid: ảnh sửa được, nhìn thẳng hay nhìn ngang.
type grid struct {
	ink    []bool
	w, h   int
	turned bool
}

func (g *grid) at(x, y int) *bool {
	if g.turned {
		x, y = y, x
	}
	return &g.ink[y*g.w+x]
}

func (g *grid) Size() (int, int) {
	if g.turned {
		return g.h, g.w
	}
	return g.w, g.h
}

func (g *grid) Ink(x, y int) bool { return *g.at(x, y) }

func (g *grid) sharpen() (n int) {
	w, _ := g.Size()
	for _, b := range scan(g) {
		if b.Text == "" {
			continue
		}
		rows := make([][]bool, b.H)
		for i := range rows {
			rows[i] = row(g, b.Y+i, w)
		}
		if g.redraw(b, rows, w) {
			n++
		}
	}
	return n
}

// redraw: vẽ lại 1 mã vạch rồi đọc thử, khác mã cũ thì trả lại như trước.
func (g *grid) redraw(b Band, rows [][]bool, w int) bool {
	r := average(rows)
	pat, from, end := locate(r, b.Text)
	if pat == "" {
		return false
	}
	units := 0
	for _, c := range pat {
		units += int(c - '0')
	}
	unit := float64(end-from) / float64(units)
	free := func(x0, x1 int) bool { // còn trắng hết trong cả dải
		if x0 < 0 || x1 > w {
			return false
		}
		for _, r := range rows {
			for x := x0; x < x1; x++ {
				if r[x] {
					return false
				}
			}
		}
		return true
	}
	for _, m := range []int{int(math.Round(unit)), int(unit)} {
		x := from + int(math.Round(float64(end-from-m*units)/2))
		stop := x + m*units
		if m < unitMin || math.Abs(float64(m)-unit) > reshape*unit || !free(x-quiet*m, min(x, from)) || !free(max(stop, end), stop+quiet*m) {
			continue
		}
		line := make([]bool, stop-x)
		at := 0
		for i, c := range pat {
			for k := 0; k < m*int(c-'0'); k++ {
				line[at] = i%2 == 0
				at++
			}
		}
		for y := range rows {
			for c := min(x, from); c < max(stop, end); c++ {
				*g.at(c, b.Y+y) = c >= x && c < stop && line[c-x]
			}
		}
		if readBand([][]bool{row(g, b.Y+b.H/2, w)}) == b.Text {
			return true
		}
		for y, r := range rows {
			for c := min(x, from); c < max(stop, end); c++ {
				*g.at(c, b.Y+y) = r[c]
			}
		}
	}
	return false
}

func average(rows [][]bool) []bool {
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
	return avg
}

// locate: mã want nằm từ cột nào tới cột nào, kèm độ rộng từng vạch, khe theo chiều trái sang phải.
func locate(r []bool, want string) (pat string, from, end int) {
	if pat, from, end = locateRuns(runs(r), want); pat != "" {
		return pat, from, end
	}
	back := make([]bool, len(r)) // tem lộn đầu
	for i := range r {
		back[len(r)-1-i] = r[i]
	}
	p, a, z := locateRuns(runs(back), want)
	if p == "" {
		return "", 0, 0
	}
	flip := []byte(p) // số vạch + khe luôn lẻ: đảo lại vẫn bắt đầu bằng vạch đen
	for i, k := 0, len(flip)-1; i < k; i, k = i+1, k-1 {
		flip[i], flip[k] = flip[k], flip[i]
	}
	return string(flip), len(r) - z, len(r) - a
}

func locateRuns(l []float64, want string) (pat string, from, end int) {
	for i := 1; i+6*minSyms < len(l); i += 2 {
		t, stop := readFrom(l, i)
		if t != want {
			continue
		}
		at := 0
		for k := 0; k < i; k++ {
			at += int(l[k])
		}
		from, end = at, at
		for k := i; k < stop; k++ {
			end += int(l[k])
		}
		for k := i; k < stop-7; k += 6 {
			s, _ := match(l[k:k+6], 0, startC+1)
			pat += table[s]
		}
		return pat + stopSix + "2", from, end
	}
	return "", 0, 0
}
