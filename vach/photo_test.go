package vach

import (
	"math"
	"math/rand"
	"strings"
	"testing"
)

// snap: ảnh chụp giả: các tem xếp dọc, xoay quanh giữa ảnh, sáng một bên, nhoè và nhiễu.
// Photo: chỉ lấy chữ của các mã Find đọc được.
func Photo(g Gray) (out []string) {
	for _, f := range Find(g) {
		out = append(out, f.Text)
	}
	return out
}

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
	a, b := hit{"GRLTST01", 10, 90, .01}, hit{"GRLTST07", 12, 92, .01}
	if got := pickHits([]hit{a, a, a, a, b, b}); len(got) != 0 {
		t.Error("hai cách đọc giành nhau thì bỏ:", got)
	}
}

// Ảnh chụp xa: mỗi đơn vị vạch chưa tới 2 điểm, vạch mảnh chỉ còn là vệt xám.
func TestPhotoSmallBlurred(t *testing.T) {
	for _, code := range []string{"GYETSTAB", "NVS000000001", "GRLTST01"} {
		if got := strings.Join(Photo(snap([]string{code}, 420, 300, 1.7, 6, 1, 4)), " "); got != code {
			t.Errorf("%s: %q", code, got)
		}
	}
}

// Hai mã vạch nằm cạnh nhau, giữa có nét khung tem: đọc đủ cả hai, không lẫn.
func TestPhotoSideBySide(t *testing.T) {
	a, b := snap([]string{"GRLTST01"}, 330, 200, 2.2, 0, .6, 3), snap([]string{"GYETST02"}, 330, 200, 2.2, 0, .6, 3)
	g := Gray{660, 200, nil}
	for y := 0; y < 200; y++ {
		g.Pix = append(append(g.Pix, a.Pix[y*330:(y+1)*330]...), b.Pix[y*330:(y+1)*330]...)
		g.Pix[y*660+330] = 60
	}
	for i := range g.Pix { // sáng đều cả tem
		g.Pix[i] = uint8(min(float64(g.Pix[i])*200/(120+110*float64(i%330)/330), 255))
	}
	if got := strings.Join(Photo(g), " "); got != "GRLTST01 GYETST02" {
		t.Error(got)
	}
}

// Rung tay ngang vạch, vệt dài 3 đơn vị vạch: Find chịu, FindShaken đọc ra; dãy want không nhận thì không kể.
func TestPhotoShaken(t *testing.T) {
	const length, steps = 9, 40
	g := snap([]string{"GRLTST01"}, 640, 300, 3, 0, .3, 1)
	o := append([]uint8(nil), g.Pix...)
	for y := 0; y < g.H; y++ {
		for x := 0; x < g.W; x++ {
			s := 0
			for k := 0; k < steps; k++ {
				s += int(o[y*g.W+min(max(x+int((float64(k)/steps-.5)*length+.5), 0), g.W-1)])
			}
			g.Pix[y*g.W+x] = uint8(s / steps)
		}
	}
	if l := Find(g); len(l) != 0 {
		t.Error("ca này phải khó hơn:", l)
	}
	if l := FindShaken(g, func(s string) bool { return strings.HasPrefix(s, "GR") }); len(l) != 1 || l[0].Text != "GRLTST01" {
		t.Error(l)
	}
	if l := FindShaken(g, func(string) bool { return false }); len(l) != 0 {
		t.Error(l)
	}
	if l := FindShaken(Gray{}, nil); len(l) != 0 {
		t.Error(l)
	}
}
