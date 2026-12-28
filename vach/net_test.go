package vach

import (
	"math"
	"math/rand"
	"testing"
)

// uneven: tổng độ lệch giữa vạch in ra và vạch đúng, tính bằng đơn vị vạch (tệ nhất trong các vạch).
func uneven(r []bool, code string) float64 {
	l := runs(r)
	pat := Bars(code)
	worst := math.Inf(1)
	for i := 1; i+len(pat) <= len(l); i += 2 {
		if t, _ := readFrom(l, i); t != code {
			continue
		}
		sum, units, bad := 0.0, 0.0, 0.0
		for k, c := range pat {
			sum += l[i+k]
			units += float64(c - '0')
		}
		for k, c := range pat {
			bad = max(bad, math.Abs(l[i+k]*units/sum-float64(c-'0')))
		}
		worst = min(worst, bad)
	}
	return worst
}

func TestSharpen(t *testing.T) {
	const w, h = 640, 90
	before, after, all := 0.0, 0.0, 0
	for _, code := range []string{"GRLTST01_1", "GRLTST01", "NVS000000001"} {
		for unit := 2.1; unit < 3.4; unit += 0.07 {
			for turn := 0; turn < 2; turn++ {
				p := blank(w, h)
				p.put(code, 60.3, 10, 60, unit, .5)
				for y := 0; y < h; y++ { // mã dựng đứng ở 2 mép tem không được đụng vào
					p.b[y*w+3], p.b[y*w+w-4] = y%3 == 0, y%3 == 0
				}
				old := append([]bool(nil), p.b...)
				ink, iw, ih := p.b, w, h
				if turn == 1 {
					ink, iw, ih = make([]bool, w*h), h, w
					for y := 0; y < h; y++ {
						for x := 0; x < w; x++ {
							ink[x*h+y] = p.b[y*w+x]
						}
					}
				}
				near := math.Abs(math.Round(unit)-unit) <= (reshape-.02)*unit
				if n := Sharpen(ink, iw, ih); n != 1 {
					if !near && n == 0 {
						continue // cỡ nằm giữa 2 mức, đổi thì lệch quá nhiều
					}
					t.Errorf("%s cỡ %.2f, xoay %d: sửa %d mã", code, unit, turn, n)
					continue
				}
				g := &grid{ink: ink, w: iw, h: ih, turned: turn == 1}
				if got := texts(Read(g)); got != code {
					t.Errorf("%s cỡ %.2f: đọc ra %q", code, unit, got)
				}
				all++
				before += uneven(old[40*w:41*w], code)
				bad := uneven(row(g, 40, w), code)
				after += bad
				if bad > 1e-9 {
					t.Errorf("%s cỡ %.2f: vạch vẫn lệch %.2f", code, unit, bad)
				}
				for y := 0; y < h; y++ {
					for _, x := range []int{3, w - 4} {
						if g.Ink(x, y) != old[y*w+x] {
							t.Fatal("đụng vào chỗ ngoài mã vạch")
						}
					}
				}
			}
		}
	}
	t.Logf("vạch lệch nhiều nhất, trung bình %d tem: trước %.2f đơn vị, sau %.2f", all, before/float64(all), after/float64(all))
}

// Không có chỗ, hay không phải mã vạch: để nguyên.
func TestSharpenLeavesAlone(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	noise := blank(300, 200)
	for i := range noise.b {
		noise.b[i] = r.Intn(3) == 0
	}
	tight := blank(270, 60) // sát 2 mép, vạch 1,6 chấm: không nới ra được
	tight.put("GRLTST01_1", 20, 5, 50, 1.6, .5)
	for name, p := range map[string]*pic{"nhiễu": noise, "quá nhỏ": tight, "trắng": blank(100, 100)} {
		old := append([]bool(nil), p.b...)
		if n := Sharpen(p.b, p.w, p.h); n != 0 {
			t.Error(name, n)
		}
		for i := range old {
			if old[i] != p.b[i] {
				t.Fatal(name, "bị sửa")
			}
		}
	}
}
