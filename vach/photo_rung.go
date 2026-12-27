package vach

// Mã vạch rung tay: dọc theo đường kẻ ngang vạch, vệt nhoè gần như một đoạn đều. Đoán độ dài vệt từ dải trung bình của vùng,
// khử vệt rồi đọc như thường. Độ dài đoán lệch chút ít vẫn ra cùng 1 mã, nên mã thật được nhiều lần thử bỏ phiếu.

import (
	"math"
	"slices"
	"sort"

	"ghn-tele/rung"
)

const (
	streakZones = 4
	streakRows  = 3
	streakThick = .2 // phần chiều cao vùng, mỗi bên: khử nhoè làm nhiễu mạnh lên nên phải lấy trung bình dày
	streakTries = 3  // số độ dài đem thử
	streakDepth = .5 // hố nông hơn thì coi như không rung
	streakSlow  = .7
	streakSteep = 1.8
	streakPad   = 40
)

// streakOffs: độ dài đoán hay lệch vài phần trăm.
var streakOffs = [5]float64{1, .96, 1.04, .92, 1.08}

// FindShaken: như Find, cho ảnh rung tay. Khử nhoè hay sinh vạch giả, đọc ra dãy bậy mà vẫn đúng số kiểm tra,
// nên chỉ kể những dãy want nhận. Chậm hơn Find, chỉ gọi khi Find không thấy gì.
func FindShaken(g Gray, want func(string) bool) (out []Found) {
	if g.W < photoBlock*3 || g.H < photoBlock*3 || len(g.Pix) < g.W*g.H {
		return nil
	}
	big := g.W
	g = g.shrink()
	k := float64(big / g.W)
	var tried []zone
	for _, loose := range [2]bool{false, true} {
		l := g.zones(loose)
		sort.SliceStable(l, func(i, j int) bool { return l[i].density > l[j].density })
		for _, z := range l[:min(streakZones, len(l))] {
			if slices.ContainsFunc(tried, z.same) {
				continue
			}
			tried = append(tried, z)
			for _, h := range g.unstreak(z, want) {
				out = append(out, Found{h.code, z.x * k, z.y * k})
			}
		}
		if len(out) > 0 {
			break
		}
	}
	return out
}

func (g Gray) unstreak(z zone, want func(string) bool) []hit {
	var lines [][]float64
	for r := 0; r < streakRows; r++ {
		lines = append(lines, g.zoneLine(z, z.v0+z.high*(.3+.4*float64((r+1)%streakRows)/(streakRows-1)), z.high*streakThick))
	}
	n := len(lines[0])
	w := rung.NewWave(rung.SizeFor(max(n+2*streakPad, 4*n))) // thưa thêm để hố hiện rõ
	p := rung.NewProbe(w, n)
	for _, l := range lines {
		p.Add(l)
	}
	var hits []hit
	for i, s := range p.Guesses(streakSlow, streakSteep) {
		if i == streakTries || s.Depth < streakDepth {
			break
		}
		for t, off := range streakOffs {
			f := rung.NewFilter(w, s.Length*off, t%2 == 1)
			for _, l := range lines {
				c, before := append([]float64(nil), l...), len(hits)
				f.Apply(c, nil)
				for _, h := range fitLine(c) {
					if want(h.code) {
						hits = append(hits, h)
					}
				}
				if len(hits) == before { // đường giữa vùng còn không ra thì thôi
					break
				}
			}
			if out := pickHits(hits); len(out) > 0 {
				return out
			}
		}
	}
	return nil
}

// same: 2 vùng gần như trùng nhau, khỏi thử lại.
func (z zone) same(o zone) bool {
	const near, share = photoBlock * 1.5, .1
	long := z.u1 - z.u0
	return math.Hypot(z.x-o.x, z.y-o.y) < near && math.Abs(o.u1-o.u0-long) < long*share && math.Abs(turnOf(z.a, o.a)) < share/2
}
