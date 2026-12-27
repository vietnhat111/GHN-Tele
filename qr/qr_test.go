package qr

import (
	_ "embed"
	"math"
	"math/rand"
	"strings"
	"testing"

	"ghn-tele/rung"
)

//go:embed testdata.txt
var testdata string // chữ <tab> các hàng ô, dựng bằng thư viện qrcode của Python; toàn mã giả

type sample struct {
	text string
	rows []string
}

func samples() (out []sample) {
	for _, l := range strings.Split(strings.TrimSpace(testdata), "\n") {
		t, r, _ := strings.Cut(l, "\t")
		out = append(out, sample{t, strings.Split(r, "/")})
	}
	return out
}

// scene: 1 cách chụp.
type scene struct {
	w, h              int
	cell, turn, x, y  float64 // cỡ ô, góc nghiêng (độ), tâm mã
	tilt, wave, noise float64 // nhìn xéo, giấy nhăn (ô), nhiễu
	hide              func(u, v, n float64) bool
}

func (s scene) shot(rows []string, on Gray) Gray {
	g := on
	if g.Pix == nil {
		g = Gray{s.w, s.h, make([]uint8, s.w*s.h)}
		for i := range g.Pix {
			g.Pix[i] = uint8(110 + 120*(i%s.w)/s.w) // sáng một bên
		}
	}
	rnd := rand.New(rand.NewSource(5))
	n := float64(len(rows))
	sin, cos := math.Sincos(s.turn * math.Pi / 180)
	for y := 0; y < g.H; y++ {
		for x := 0; x < g.W; x++ {
			dark, light := 0., float64(g.Pix[y*g.W+x])
			for _, o := range [4][2]float64{{.25, .25}, {.75, .25}, {.25, .75}, {.75, .75}} {
				dx, dy := float64(x)+o[0]-s.x, float64(y)+o[1]-s.y
				u, v := (dx*cos+dy*sin)/s.cell, (dy*cos-dx*sin)/s.cell
				k := 1 + s.tilt*v/n
				u, v = u/k+n/2, v/k+n/2
				u, v = u+s.wave*math.Sin(v/n*5), v+s.wave*math.Sin(u/n*4+1)
				if u < 0 || v < 0 || u >= n || v >= n || s.hide != nil && s.hide(u, v, n) {
					continue
				}
				if rows[int(v)][int(u)] == '1' {
					dark += .25
				}
			}
			g.Pix[y*g.W+x] = uint8(min(max(light*(1-dark*.8)+rnd.NormFloat64()*s.noise, 0), 255))
		}
	}
	return g
}

func texts(l []Code) string {
	var s []string
	for _, c := range l {
		s = append(s, c.Text)
	}
	return strings.Join(s, "|")
}

// Mọi kiểu mã hoá, phiên bản 1 tới 13, chụp nghiêng và nhìn xéo.
func TestReadKinds(t *testing.T) {
	for i, x := range samples() {
		s := scene{w: 420, h: 420, cell: 300 / float64(len(x.rows)), turn: float64(i * 37), x: 210, y: 205, tilt: .12, noise: 4}
		l := Read(s.shot(x.rows, Gray{}))
		if texts(l) != x.text {
			t.Errorf("%d ô: %q", len(x.rows), texts(l))
			continue
		}
		if math.Hypot(l[0].X-s.x, l[0].Y-s.y) > 25 {
			t.Error("lệch chỗ:", l[0])
		}
	}
}

func corner(u, v, n float64, right, low bool) bool {
	if right {
		u = n - u
	}
	if low {
		v = n - v
	}
	return u < 7.5 && v < 7.5
}

// Mất 1 góc định vị bất kỳ, bị che giữa, giấy nhăn: vẫn đọc được.
func TestReadDamaged(t *testing.T) {
	x := samples()[1] // mức sửa lỗi cao
	for name, s := range map[string]scene{
		"rách góc trên trái": {hide: func(u, v, n float64) bool { return corner(u, v, n, false, false) }},
		"rách góc trên phải": {hide: func(u, v, n float64) bool { return corner(u, v, n, true, false) }},
		"rách góc dưới trái": {hide: func(u, v, n float64) bool { return corner(u, v, n, false, true) }},
		"che giữa":           {hide: func(u, v, n float64) bool { return math.Hypot(u-n/2-1, v-n/2-1) < 2.2 }},
		"nhăn":               {wave: .8},
	} {
		s.w, s.h, s.cell, s.turn, s.x, s.y, s.noise = 360, 360, 9, 12, 180, 180, 3
		if got := texts(Read(s.shot(x.rows, Gray{}))); got != x.text {
			t.Errorf("%s: %q", name, got)
		}
	}
}

func TestReadManyBigSmall(t *testing.T) {
	x := samples()
	a := scene{w: 700, h: 360, cell: 7, x: 170, y: 180, noise: 3}
	b := scene{cell: 6, x: 520, y: 170, turn: 95, noise: 3}
	got := texts(Read(b.shot(x[2].rows, a.shot(x[0].rows, Gray{}))))
	if !strings.Contains(got, x[0].text) || !strings.Contains(got, x[2].text) || strings.Count(got, "|") != 1 {
		t.Error("2 tem:", got)
	}
	big := scene{w: 2600, h: 2000, cell: 30, x: 1200, y: 900, turn: 8, noise: 5}
	if l := Read(big.shot(x[0].rows, Gray{})); texts(l) != x[0].text || math.Hypot(l[0].X-1200, l[0].Y-900) > 40 {
		t.Error("ảnh to:", l)
	}
	small := scene{w: 200, h: 160, cell: 2, x: 100, y: 80, noise: 2}
	if got := texts(Read(small.shot(x[0].rows, Gray{}))); got != x[0].text {
		t.Error("mã bé:", got)
	}
}

func TestReadNothing(t *testing.T) {
	rnd := rand.New(rand.NewSource(6))
	noise := Gray{500, 400, make([]uint8, 200000)}
	for i := range noise.Pix {
		noise.Pix[i] = uint8(rnd.Intn(256))
	}
	for name, g := range map[string]Gray{"nhiễu": noise, "đen": {300, 300, make([]uint8, 90000)}, "bé": {5, 5, make([]uint8, 25)},
		"dẹt": {900, 41, make([]uint8, 900*41)}, "rỗng": {}, "thiếu": {100, 100, nil}} {
		if l := Read(g); len(l) != 0 {
			t.Error(name, l)
		}
	}
}

// Sửa đúng tới mức tối đa, quá mức thì báo không sửa nổi chứ không bịa.
func TestCorrect(t *testing.T) {
	rnd := rand.New(rand.NewSource(7))
	const size, ecc = 40, 16
	for i := 0; i < 400; i++ {
		block := make([]int, size) // từ mã toàn 0 luôn hợp lệ
		order := rnd.Perm(size)
		wrong, known := rnd.Intn(7), rnd.Intn(5)
		for _, p := range order[:wrong+known] {
			block[p] = 1 + rnd.Intn(255)
		}
		if n := correct(block, ecc, (ecc-known)/2, order[wrong:wrong+known]); n < 0 {
			t.Fatalf("%d lỗi, %d chỗ biết trước: không sửa được", wrong, known)
		}
		for _, v := range block {
			if v != 0 {
				t.Fatal("sửa sai")
			}
		}
	}
	bad := 0
	for i := 0; i < 400; i++ {
		block := make([]int, size)
		for k := range block {
			block[k] = rnd.Intn(256)
		}
		if correct(block, ecc, ecc/2, nil) >= 0 {
			bad++
		}
	}
	if bad > 2 {
		t.Error("nhận bừa:", bad)
	}
}

// Dữ liệu rác không được làm sập.
func TestPayloadGarbage(t *testing.T) {
	rnd := rand.New(rand.NewSource(8))
	for i := 0; i < 20000; i++ {
		b := make([]byte, rnd.Intn(30))
		rnd.Read(b)
		payload(b, 1+rnd.Intn(maxVersion))
	}
	for v := 1; v <= maxVersion; v++ {
		n := sizeOf(v)
		g := make([]bool, n*n)
		for i := range g {
			g[i] = rnd.Intn(2) == 0
		}
		decodeGrid(g, n, make([]float64, n*n))
	}
}

// Rung tay chéo, vệt gần 2 ô: Read chịu, gỡ nhoè rồi Quick đọc được, toạ độ về đúng chỗ.
func TestShaken(t *testing.T) {
	x := samples()[0]
	saved := 0
	for _, turn := range []float64{20, 50, 80, 110} {
		const length, steps = 18., 40
		g := scene{w: 460, h: 420, cell: 8, turn: 10, x: 230, y: 210, noise: 1}.shot(x.rows, Gray{})
		o, dy, dx := append([]uint8(nil), g.Pix...), 0., 0.
		dy, dx = math.Sincos(turn * math.Pi / 180)
		for i := range g.Pix {
			s := 0
			for k := 0; k < steps; k++ {
				d := (float64(k)/steps - .5) * length
				s += int(o[min(max(i/g.W+int(math.Round(d*dy)), 0), g.H-1)*g.W+min(max(i%g.W+int(math.Round(d*dx)), 0), g.W-1)])
			}
			g.Pix[i] = uint8(s / steps)
		}
		if len(Read(g)) != 0 {
			continue
		}
		rung.Each(rung.Gray(g), func(r rung.Restored) bool {
			l := Quick(Gray(r.Gray))
			if len(l) == 0 {
				return false
			}
			cx, cy := r.Source(l[0].X, l[0].Y)
			if saved++; l[0].Text != x.text || math.Hypot(cx-230, cy-210) > 20 {
				t.Error(l, cx, cy)
			}
			return true
		})
	}
	if saved < 2 {
		t.Error("gỡ nhoè chỉ cứu được", saved)
	}
}
