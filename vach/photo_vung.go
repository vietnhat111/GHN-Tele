package vach

// Tìm vùng mã vạch: chia ảnh thành ô nhỏ, ô nào sáng tối đổi mạnh mà chỉ theo đúng 1 hướng là ô có vạch song song.
// Các ô liền nhau cùng hướng gom thành 1 vùng.

import (
	"math"
	"sort"
)

const (
	photoBlock  = 8    // cạnh 1 ô (điểm)
	zoneCoher   = 0.55 // mức «chỉ theo 1 hướng», 0…1
	zoneEnergy  = 60.0 // độ đổi sáng tối trung bình bình phương
	zoneLoose   = .6
	zoneBend    = 14.0 // độ, 2 ô liền nhau lệch hướng tối đa
	zoneReach   = 3    // ô, mỗi bên
	zoneBlocks  = 14
	zoneLong    = 110.0 // điểm: ngắn hơn thì mỗi đơn vị vạch chưa tới 1 điểm
	zoneLow     = 14.0
	zoneMax     = 24 // số vùng đem đọc
	zoneTallest = 1.2
)

// zone: 1 vùng. Trục u vuông góc với vạch, v dọc theo vạch, gốc ở tâm (x, y).
type zone struct {
	x, y    float64
	a       float64 // góc của trục u
	u0, u1  float64
	v0      float64
	high    float64
	lean    float64 // hướng vạch đổi dần dọc theo u (ảnh chụp xéo): thêm lean·u
	base    float64 // … cộng thêm ngần này
	pad     float64 // phần thừa mỗi đầu
	density float64 // tổng độ đổi sáng tối, để đọc vùng rõ trước
}

type cell struct{ xx, yy, xy float64 }

func (c cell) sum() float64 { return c.xx + c.yy }
func (c cell) coher() float64 {
	return math.Hypot(c.xx-c.yy, 2*c.xy) / (c.xx + c.yy + 1e-9)
}
func (c cell) angle() float64 { return math.Atan2(2*c.xy, c.xx-c.yy) / 2 }

// turnOf: hiệu 2 hướng, hướng ngược nhau coi như một. Kết quả trong ±90°.
func turnOf(a, b float64) float64 {
	return math.Remainder(a-b, math.Pi)
}

// zones: loose = ảnh nhoè, vạch chỉ còn là vệt xám nên đòi ít hơn.
func (g Gray) zones(loose bool) []zone {
	energy, coher := zoneEnergy, zoneCoher
	if loose {
		energy, coher = zoneEnergy*zoneLoose, zoneCoher*zoneLoose
	}
	w, h := g.W/photoBlock, g.H/photoBlock
	raw := make([]cell, w*h)
	for y := 1; y < h*photoBlock-1; y++ {
		for x := 1; x < w*photoBlock-1; x++ {
			k := y*g.W + x
			dx, dy := float64(g.Pix[k+1])-float64(g.Pix[k-1]), float64(g.Pix[k+g.W])-float64(g.Pix[k-g.W])
			c := &raw[y/photoBlock*w+x/photoBlock]
			c.xx, c.yy, c.xy = c.xx+dx*dx, c.yy+dy*dy, c.xy+dx*dy
		}
	}
	soft := make([]cell, w*h) // gộp ô xung quanh, để ô nằm trọn trong vạch dày hay khe rộng không bị thủng
	hot := make([]bool, w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c, n := cell{}, 0.0
			for yy := max(y-1, 0); yy <= min(y+1, h-1); yy++ {
				for xx := max(x-1, 0); xx <= min(x+1, w-1); xx++ {
					r := raw[yy*w+xx]
					c.xx, c.yy, c.xy, n = c.xx+r.xx, c.yy+r.yy, c.xy+r.xy, n+1
				}
			}
			soft[y*w+x] = c
			hot[y*w+x] = c.sum()/(n*photoBlock*photoBlock) > energy && c.coher() > coher
		}
	}
	hot = dense(hot, raw, soft, w, energy)
	var out []zone
	seen := make([]bool, w*h)
	for s := range hot {
		if !hot[s] || seen[s] {
			continue
		}
		seen[s] = true
		part := []int{s}
		for i := 0; i < len(part); i++ {
			k := part[i]
			for dy := -1; dy <= 1; dy++ {
				for dx := -1; dx <= 1; dx++ {
					x, y := k%w+dx, k/w+dy
					if x < 0 || y < 0 || x >= w || y >= h {
						continue
					}
					n := y*w + x
					if hot[n] && !seen[n] && math.Abs(turnOf(soft[n].angle(), soft[k].angle())) < zoneBend*math.Pi/180 {
						seen[n] = true
						part = append(part, n)
					}
				}
			}
		}
		if z, ok := zoneOf(part, raw, soft, w); ok {
			out = append(out, z)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].density > out[j].density })
	out = out[:min(len(out), zoneMax)]
	sort.SliceStable(out, func(i, j int) bool { return out[i].y+out[i].x/20 < out[j].y+out[j].x/20 }) // trên xuống; ngang nhau thì trái sang phải
	return out
}

// dense: bỏ các ô chỉ dính 1 nét (khung tem, mép giấy): đi dọc theo hướng vuông góc vạch, phải gặp nét ở hầu hết các ô.
func dense(hot []bool, raw, soft []cell, w int, energy float64) []bool {
	out := make([]bool, len(hot))
	for k := range hot {
		if !hot[k] {
			continue
		}
		c, s := math.Cos(soft[k].angle()), math.Sin(soft[k].angle())
		n := 0
		for d := -zoneReach; d <= zoneReach; d++ {
			x, y := k%w+int(math.Round(float64(d)*c)), k/w+int(math.Round(float64(d)*s))
			if x < 0 || y < 0 || x >= w || y*w+x >= len(hot) {
				continue
			}
			if m := y*w + x; hot[m] && raw[m].sum() > energy*photoBlock*photoBlock {
				n++
			}
		}
		out[k] = n > zoneReach
	}
	return out
}

func zoneOf(part []int, raw, soft []cell, w int) (z zone, ok bool) {
	if len(part) < zoneBlocks {
		return z, false
	}
	all := cell{}
	for _, k := range part {
		c := raw[k]
		all.xx, all.yy, all.xy = all.xx+c.xx, all.yy+c.yy, all.xy+c.xy
		z.x += float64(k%w)*photoBlock + photoBlock/2
		z.y += float64(k/w)*photoBlock + photoBlock/2
	}
	n := float64(len(part))
	z.x, z.y, z.a, z.density = z.x/n, z.y/n, all.angle(), all.sum()
	c, s := math.Cos(z.a), math.Sin(z.a)
	us, vs := make([]float64, 0, len(part)), make([]float64, 0, len(part))
	var su, suu, st, sut, sw float64 // hướng vạch theo u: khớp đường thẳng, nặng theo độ rõ
	for _, k := range part {
		x, y := float64(k%w)*photoBlock+photoBlock/2-z.x, float64(k/w)*photoBlock+photoBlock/2-z.y
		u, v := x*c+y*s, y*c-x*s
		us, vs = append(us, u), append(vs, v)
		e := soft[k].sum()
		t := turnOf(soft[k].angle(), z.a)
		sw, su, suu, st, sut = sw+e, su+e*u, suu+e*u*u, st+e*t, sut+e*u*t
	}
	if d := sw*suu - su*su; d > 0 {
		z.lean = (sw*sut - su*st) / d
		z.base = (st - z.lean*su) / sw
	}
	sort.Float64s(us)
	sort.Float64s(vs)
	cut := len(part) / 50
	z.u0, z.u1 = us[cut]-photoBlock/2, us[len(us)-1-cut]+photoBlock/2
	z.v0 = vs[cut] - photoBlock/2
	z.high = vs[len(vs)-1-cut] + photoBlock/2 - z.v0
	if z.u1-z.u0 < zoneLong || z.high < zoneLow || z.high > (z.u1-z.u0)*zoneTallest {
		return z, false
	}
	z.pad = math.Max((z.u1-z.u0)*.15, 24) // ô ở 2 đầu mã hay bị bỏ sót, cắt hụt là đọc nhầm
	z.u0, z.u1 = z.u0-z.pad, z.u1+z.pad
	return z, true
}

// zoneLine: độ sáng dọc 1 đường ngang vùng, mỗi điểm là trung bình ±half dọc theo hướng vạch ở chỗ đó.
func (g Gray) zoneLine(z zone, v, half float64) []float64 {
	n := int(z.u1-z.u0) + 1
	out := make([]float64, n)
	c, s := math.Cos(z.a), math.Sin(z.a)
	k := int(math.Max(half, 1))
	for i := range out {
		u := z.u0 + float64(i)
		slope := math.Tan(z.base + z.lean*u) // vạch nghiêng thêm so với trục v
		sum := 0.0
		for j := -k; j <= k; j++ {
			q := float64(j)
			uu := u - slope*q
			sum += g.at(z.x+uu*c-(v+q)*s, z.y+uu*s+(v+q)*c)
		}
		out[i] = sum / float64(2*k+1)
	}
	return out
}
