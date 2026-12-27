package rung

import (
	"math"
	"math/rand"
	"testing"
)

func TestWaveRoundTrip(t *testing.T) {
	rnd := rand.New(rand.NewSource(1))
	w := NewWave(256)
	want := make([]float64, 256)
	for i := range want {
		want[i] = rnd.Float64()
		w.Re[i] = want[i]
	}
	w.Run(false)
	sum := 0.
	for _, v := range want {
		sum += v
	}
	if math.Abs(w.Re[0]-sum) > 1e-9 {
		t.Error("tần số 0 phải là tổng")
	}
	w.Run(true)
	for i, v := range want {
		if math.Abs(w.Re[i]/256-v) > 1e-9 || math.Abs(w.Im[i]) > 1e-9 {
			t.Fatal("đi rồi về phải như cũ", i)
		}
	}
}

// stripes: vạch ngẫu nhiên rộng 3–12 điểm, kéo vệt đều dài length.
func stripes(seed int64, length int) (sharp, moved []float64) {
	rnd := rand.New(rand.NewSource(seed))
	for v := 40.; len(sharp) < 600; v = 250 - v {
		for n := 3 + rnd.Intn(10); n > 0; n-- {
			sharp = append(sharp, v)
		}
	}
	sharp = sharp[:600]
	moved = make([]float64, len(sharp))
	for i := range moved {
		for k := 0; k < length; k++ {
			moved[i] += sharp[min(max(i+k-length/2, 0), len(sharp)-1)] / float64(length)
		}
		moved[i] += rnd.NormFloat64()
	}
	return sharp, moved
}

// Đoán đúng độ dài vệt, và khử xong thì gần ảnh gốc hơn hẳn.
func TestGuessAndFilter(t *testing.T) {
	for _, length := range []int{7, 11, 16} {
		w := NewWave(2048)
		p := NewProbe(w, 600)
		var first, second [2][]float64
		first[0], first[1] = stripes(1, length)
		second[0], second[1] = stripes(2, length)
		p.Add(first[1])
		p.Add(second[1])
		p.Add(first[1])
		l := p.Guesses(.3, 3)
		if len(l) == 0 || math.Abs(l[0].Length-float64(length)) > float64(length)*.06 {
			t.Errorf("vệt %d: đoán %v", length, l)
			continue
		}
		far := func(a, b []float64) (s float64) {
			for i := 50; i < 550; i++ {
				s += math.Abs(a[i] - b[i])
			}
			return s
		}
		was := far(first[0], first[1])
		NewFilter(w, l[0].Length, false).Apply(first[1], second[1])
		if now := far(first[0], first[1]); now > was*.6 {
			t.Errorf("vệt %d: lệch %.0f → %.0f", length, was, now)
		}
	}
	if len(NewProbe(NewWave(64), 10).Guesses(0, 9)) != 0 {
		t.Error("chưa có hàng nào thì không đoán")
	}
}

// Ảnh trơn, bé, nhiễu: không gọi hoặc không sập. Toạ độ đi về đúng chỗ.
func TestEachEdge(t *testing.T) {
	for _, g := range []Gray{{}, {5, 5, make([]uint8, 25)}, {300, 200, make([]uint8, 60000)}} {
		Each(g, func(Restored) bool { t.Error("ảnh trơn mà vẫn thử"); return true })
	}
	r := Restored{Gray{100, 60, nil}, 200, 150, 0, 1, 2}
	if x, y := r.Source(50, 30); x != 400 || y != 300 {
		t.Error("tâm vùng", x, y)
	}
	if x, y := r.Source(60, 30); x != 400 || y != 320 {
		t.Error("xoay 90°", x, y)
	}
}
