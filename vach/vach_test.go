package vach

import (
	"math"
	"math/rand"
	"strings"
	"testing"
)

type pic struct {
	w, h int
	b    []bool
}

func (p *pic) Size() (int, int)  { return p.w, p.h }
func (p *pic) Ink(x, y int) bool { return p.b[y*p.w+x] }
func blank(w, h int) *pic        { return &pic{w, h, make([]bool, w*h)} }

// put: vẽ mã vạch bộ B, mỗi đơn vị unit điểm (lẻ cũng được), ngả đen ở ngưỡng cut.
func (p *pic) put(code string, x0 float64, y, high int, unit, cut float64) {
	pat := Bars(code)
	cover := make([]float64, p.w)
	x := x0
	for i, c := range pat {
		end := x + float64(c-'0')*unit
		if i%2 == 0 {
			for k := int(x); k < p.w && float64(k) < end; k++ {
				cover[k] += math.Min(end, float64(k+1)) - math.Max(x, float64(k))
			}
		}
		x = end
	}
	for yy := y; yy < y+high; yy++ {
		for k, v := range cover {
			if v > cut {
				p.b[yy*p.w+k] = true
			}
		}
	}
}

func texts(l []Band) string {
	var s []string
	for _, b := range l {
		s = append(s, b.Text)
	}
	return strings.Join(s, " ")
}

// Mọi cỡ lẻ hay gặp khi app co ảnh về 384 / 576 điểm.
func TestReadScales(t *testing.T) {
	bad, all := 0, 0
	for _, code := range []string{"GRLTST01", "GRLTSTAB", "GRL3T8T9", "VNGH80000000001", "ICT26TEST01"} {
		for unit := 1.9; unit < 4.2; unit += 0.13 {
			if unit*float64(11*(len(code)+2)+13) > 560 {
				continue
			}
			for _, cut := range []float64{0.35, 0.5, 0.65} {
				p := blank(600, 60)
				p.put(code, 20.37, 5, 50, unit, cut)
				all++
				if got := texts(Read(p)); got != code {
					if got != "" {
						t.Errorf("đọc SAI thành mã khác: %s → %s (%.2f, %.2f)", code, got, unit, cut)
					}
					bad++
				}
			}
		}
	}
	if bad*50 > all {
		t.Errorf("không đọc được %d/%d", bad, all)
	}
}

func TestReadManyRotatedNoisy(t *testing.T) {
	codes := []string{"GRLTST01", "GRLTST02", "GRLTST02", "GRLTSTAB"}
	p := blank(384, 4*518)
	for i, c := range codes {
		p.put(c, 58, i*518+196, 54, 2.15, .5)
		for y := i*518 + 100; y < i*518+130; y++ { // chữ, vạch khác trên tem
			for x := 60; x < 300; x += 3 + y%4 {
				p.b[y*384+x] = true
			}
		}
	}
	rnd := rand.New(rand.NewSource(1))
	noisy := blank(p.w, p.h)
	copy(noisy.b, p.b)
	for i := 0; i < len(p.b)/200; i++ {
		k := rnd.Intn(len(p.b))
		noisy.b[k] = !noisy.b[k]
	}
	want := strings.Join(codes, " ")
	for name, d := range map[string]Dots{"thẳng": p, "ngang": turn{p}, "lấm tấm": noisy} {
		if got := texts(Read(d)); got != want {
			t.Errorf("%s: %q", name, got)
		}
	}
	for y := 518 + 196; y < 518+250; y++ { // tem thứ 2 mất 1 mảng: phải báo là có mà không đọc được
		for x := 120; x < 150; x++ {
			p.b[y*384+x] = false
		}
	}
	l := Read(p)
	if len(l) != 4 || l[1].Text != "" || l[2].Text != "GRLTST02" {
		t.Errorf("mã hỏng: %+v", l)
	}
}

func TestReadNothing(t *testing.T) {
	p := blank(384, 500)
	if l := Read(p); len(l) != 0 {
		t.Error(l)
	}
	rnd := rand.New(rand.NewSource(2))
	for i := range p.b {
		p.b[i] = rnd.Intn(2) == 0
	}
	if l := Read(p); good(l) != 0 {
		t.Error("nhiễu không được thành mã:", l)
	}
	if text([]int{104, 39, 50, 1}) != "" {
		t.Error("sai số kiểm tra")
	}
}
