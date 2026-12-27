package vach

import (
	"math"
	"math/rand"
	"strings"
	"testing"
)

// snap: ảnh chụp giả: các tem xếp dọc, xoay quanh giữa ảnh, sáng một bên, nhoè và nhiễu.
func snap(codes []string, w, h int, unit, turn, blur, noise float64) Gray {
	rnd := rand.New(rand.NewSource(3))
	g := Gray{w, h, make([]uint8, w*h)}
	s, c := math.Sincos(turn * math.Pi / 180)
	pats := make([][]bool, len(codes))
	for i, code := range codes {
		for k, d := range Bars(code) {
			for n := 0; n < int(d-'0'); n++ {
				pats[i] = append(pats[i], k%2 == 0)
			}
		}
	}
	ink := func(x, y float64) float64 {
		x, y = x-float64(w)/2, y-float64(h)/2
		u, v := (x*c+y*s)/unit, (-x*s+y*c)/unit
		for i, p := range pats {
			top := (float64(i) - float64(len(codes))/2) * 45
			if k := u + float64(len(p))/2; v > top+8 && v < top+30 && k >= 0 && int(k) < len(p) && p[int(k)] {
				return 1
			}
		}
		return 0
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			sum := 0.0
			for _, q := range [][2]float64{{0, 0}, {-1, -1}, {1, -1}, {-1, 1}, {1, 1}, {0, -1}, {0, 1}, {-1, 0}, {1, 0}} {
				sum += ink(float64(x)+q[0]*blur, float64(y)+q[1]*blur)
			}
			light := 120 + 110*float64(x)/float64(w)
			g.Pix[y*w+x] = uint8(math.Min(math.Max(light*(1-sum/9*.8)+rnd.NormFloat64()*noise, 0), 255))
		}
	}
	return g
}

func TestPhotoTurned(t *testing.T) {
	for _, turn := range []float64{0, 4, 41, 90, 133, 180, 272} {
		if got := strings.Join(Photo(snap([]string{"GRLTST01"}, 640, 640, 3, turn, 1, 5)), " "); got != "GRLTST01" {
			t.Errorf("nghiêng %v°: %q", turn, got)
		}
	}
}

// Nhiều tem trong 1 ảnh: đủ, từ trên xuống; cùng mã 2 chỗ chỉ kể 1 lần. Ảnh to thì thu lại vẫn đọc được.
func TestPhotoMany(t *testing.T) {
	if got := strings.Join(Photo(snap([]string{"GRLTST01", "VNGH80000000001", "GRLTSTAB", "GRLTST01"}, 760, 760, 3, 5, .8, 4)), " "); got != "GRLTST01 VNGH80000000001 GRLTSTAB" {
		t.Error(got)
	}
	if got := strings.Join(Photo(snap([]string{"GRLTST01"}, 2400, 700, 9, 3, 2, 5)), " "); got != "GRLTST01" {
		t.Error("ảnh to:", got)
	}
}

func TestPhotoNothing(t *testing.T) {
	rnd := rand.New(rand.NewSource(4))
	g := Gray{500, 400, make([]uint8, 500*400)}
	for i := range g.Pix {
		g.Pix[i] = uint8(rnd.Intn(256))
	}
	for name, g := range map[string]Gray{"nhiễu": g, "trắng": {300, 300, make([]uint8, 90000)}, "bé": {1, 1, []uint8{0}}, "dẹt": {900, 1, make([]uint8, 900)}, "rỗng": {}, "thiếu": {10, 10, nil}} {
		if got := Photo(g); len(got) != 0 {
			t.Error(name, got)
		}
	}
	if got := Photo(snap([]string{"GRLTST01"}, 640, 640, 3, 0, 9, 5)); len(got) != 0 {
		t.Error("nhoè quá thì phải bỏ, không đoán:", got)
	}
	a, b := seen{"GRLTST01", 50, 50, 100}, seen{"GRLTST07", 51, 50, 100}
	if got := pickCodes([]seen{a, a, a, a, b, b}); len(got) != 0 {
		t.Error("hai cách đọc giành nhau thì bỏ:", got)
	}
}
