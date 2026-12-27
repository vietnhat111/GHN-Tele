package qr

// Ảnh xám và các phép sửa ảnh trước khi tìm mã.

const (
	tile     = 32  // cạnh 1 vùng khi kéo tương phản (điểm)
	clip     = 50  // bỏ 1/50 điểm sáng nhất, tối nhất của mỗi vùng
	minRange = 16. // vùng phẳng hơn mức này chỉ có nhiễu
)

// Gray: ảnh xám, 0 = đen.
type Gray struct {
	W, H int
	Pix  []uint8
}

// halved: thu nhỏ một nửa.
func (g Gray) halved() Gray {
	o := Gray{W: g.W / 2, H: g.H / 2}
	o.Pix = make([]uint8, o.W*o.H)
	for y := 0; y < o.H; y++ {
		a, b := g.Pix[2*y*g.W:], g.Pix[(2*y+1)*g.W:]
		for x := 0; x < o.W; x++ {
			o.Pix[y*o.W+x] = uint8((int(a[2*x]) + int(a[2*x+1]) + int(b[2*x]) + int(b[2*x+1]) + 2) >> 2)
		}
	}
	return o
}

// doubled: phóng to gấp đôi, nội suy.
func (g Gray) doubled() Gray {
	o := Gray{W: g.W * 2, H: g.H * 2}
	o.Pix = make([]uint8, o.W*o.H)
	mix := make([]int, g.W)
	for y := 0; y < o.H; y++ {
		near, far := y/2, max(y/2-1, 0)
		if y%2 == 1 {
			far = min(y/2+1, g.H-1)
		}
		for x := range mix {
			mix[x] = 3*int(g.Pix[near*g.W+x]) + int(g.Pix[far*g.W+x])
		}
		for x, v := range mix {
			o.Pix[y*o.W+2*x] = uint8((3*v + mix[max(x-1, 0)] + 8) >> 4)
			o.Pix[y*o.W+2*x+1] = uint8((3*v + mix[min(x+1, g.W-1)] + 8) >> 4)
		}
	}
	return o
}

// stretched: kéo tương phản theo từng vùng, cứu chỗ loá, nhạt mà không làm cháy phần còn lại.
func (g Gray) stretched() Gray {
	tx, ty := (g.W+tile-1)/tile, (g.H+tile-1)/tile
	low, gain := make([]float64, tx*ty), make([]float64, tx*ty)
	for j := 0; j < ty; j++ {
		for i := 0; i < tx; i++ {
			var hist [256]int
			x1, y1 := min((i+1)*tile, g.W), min((j+1)*tile, g.H)
			for y := j * tile; y < y1; y++ {
				for _, v := range g.Pix[y*g.W+i*tile : y*g.W+x1] {
					hist[v]++
				}
			}
			cut := (x1 - i*tile) * (y1 - j*tile) / clip
			a, n := 0, hist[0]
			for n <= cut && a < 255 {
				a++
				n += hist[a]
			}
			b := 255
			for n = hist[255]; n <= cut && b > 0; {
				b--
				n += hist[b]
			}
			low[j*tx+i], gain[j*tx+i] = float64(a), 255/max(float64(b-a), minRange)
		}
	}
	o := Gray{g.W, g.H, make([]uint8, g.W*g.H)}
	spot := func(p, n int) (int, int, float64) { // 2 vùng gần nhất và tỉ lệ
		f := min(max((float64(p)+.5)/tile-.5, 0), float64(n-1))
		k := int(f)
		return k, min(k+1, n-1), f - float64(k)
	}
	type at struct {
		a, b int
		f    float64
	}
	cols := make([]at, g.W)
	for x := range cols {
		cols[x].a, cols[x].b, cols[x].f = spot(x, tx)
	}
	rowLow, rowGain := make([]float64, tx), make([]float64, tx)
	for y := 0; y < g.H; y++ {
		j, k, f := spot(y, ty)
		for i := range rowLow {
			rowLow[i] = low[j*tx+i]*(1-f) + low[k*tx+i]*f
			rowGain[i] = gain[j*tx+i]*(1-f) + gain[k*tx+i]*f
		}
		for x, c := range cols {
			l := rowLow[c.a]*(1-c.f) + rowLow[c.b]*c.f
			m := rowGain[c.a]*(1-c.f) + rowGain[c.b]*c.f
			o.Pix[y*g.W+x] = uint8(min(max((float64(g.Pix[y*g.W+x])-l)*m, 0), 255))
		}
	}
	return o
}

// sharpened: khử mờ, tách các ô hẹp đã nhoè vào nhau, đổi lại nhiễu mạnh hơn.
func (g Gray) sharpened() Gray {
	const radius, amount = 2, 4
	soft := g.boxed(radius).boxed(radius)
	o := Gray{g.W, g.H, make([]uint8, g.W*g.H)}
	for i, v := range g.Pix {
		o.Pix[i] = uint8(min(max(int(v)+amount*(int(v)-int(soft.Pix[i])), 0), 255))
	}
	return o
}

// sums: bảng tổng dồn, để tính trung bình 1 ô chữ nhật bất kỳ chỉ với 4 phép cộng.
type sums struct {
	w, h int
	s    []uint32
}

func (g Gray) sums() sums {
	t := sums{g.W, g.H, make([]uint32, (g.W+1)*(g.H+1))}
	for y := 0; y < g.H; y++ {
		row := uint32(0)
		up, now := t.s[y*(g.W+1):], t.s[(y+1)*(g.W+1):]
		for x, v := range g.Pix[y*g.W : (y+1)*g.W] {
			row += uint32(v)
			now[x+1] = up[x+1] + row
		}
	}
	return t
}

// mean: trung bình ô x0…x1, y0…y1 (gồm cả 2 đầu), phần ngoài ảnh không tính.
func (t sums) mean(x0, y0, x1, y1 int) uint8 {
	x0, y0, x1, y1 = max(x0, 0), max(y0, 0), min(x1, t.w-1)+1, min(y1, t.h-1)+1
	w := t.w + 1
	return uint8((t.s[y1*w+x1] - t.s[y0*w+x1] - t.s[y1*w+x0] + t.s[y0*w+x0]) / uint32((x1-x0)*(y1-y0)))
}

func (g Gray) boxed(r int) Gray {
	t := g.sums()
	o := Gray{g.W, g.H, make([]uint8, g.W*g.H)}
	for y := 0; y < g.H; y++ {
		for x := 0; x < g.W; x++ {
			o.Pix[y*g.W+x] = t.mean(x-r, y-r, x+r, y+r)
		}
	}
	return o
}

const (
	inkOutside = -1.  // ngoài ảnh coi như trắng nhẹ
	inkLimit   = 127. // 1 điểm loá hay đen kịt không được lấn át các điểm khác
	inkRadius  = 6
	inkLevel   = 4 // tối hơn xung quanh ngần này mới là đen
)

// inkMap: độ đen so với xung quanh, dương = tối hơn. Mặt trung bình chỉ dựng 1 giá trị cho mỗi 2×2 điểm.
type inkMap struct {
	Gray
	mean   []uint8
	mw, mh int
}

// inkOf: part = cạnh ngắn của ảnh chia cho cạnh cửa sổ lấy trung bình.
func inkOf(g Gray, part int) *inkMap {
	side := min(g.W, g.H)
	r := min(max(side/part/2, inkRadius), (side-1)/2)
	m := &inkMap{Gray: g, mw: (g.W + 1) / 2, mh: (g.H + 1) / 2}
	m.mean = make([]uint8, m.mw*m.mh)
	t := g.sums()
	for y := 0; y < m.mh; y++ {
		for x := 0; x < m.mw; x++ {
			m.mean[y*m.mw+x] = t.mean(2*x-r, 2*y-r, 2*x+1+r, 2*y+1+r)
		}
	}
	return m
}

func (m *inkMap) ink(x, y int) int {
	return int(m.mean[(y>>1)*m.mw+x>>1]) - int(m.Pix[y*m.W+x])
}

func (m *inkMap) black(x, y int) bool { return m.ink(x, y) > inkLevel }

// nearest: độ đen của điểm chứa (x, y), không nội suy.
func (m *inkMap) nearest(x, y float64) int {
	if !(x >= 0 && y >= 0 && x < float64(m.W) && y < float64(m.H)) {
		return -1
	}
	return m.ink(int(x), int(y))
}

// runEnd: chỗ đầu tiên từ x trên hàng y có màu khác black.
func (m *inkMap) runEnd(x, y int, black bool) int {
	for x < m.W && m.black(x, y) == black {
		x++
	}
	return x
}

func lerp(p []uint8, k, right, down int, ax, ay float64) float64 {
	a, b := float64(p[k]), float64(p[k+down])
	top := a + (float64(p[k+right])-a)*ax
	low := b + (float64(p[k+down+right])-b)*ax
	return top + (low-top)*ay
}

// sample: độ đen nội suy ở vị trí lẻ (tâm điểm ảnh ở .5).
func (m *inkMap) sample(px, py float64) float64 {
	fx, fy := px-.5, py-.5
	if !(fx >= 0 && fy >= 0 && fx < float64(m.W-1) && fy < float64(m.H-1)) {
		return inkOutside
	}
	x, y := int(fx), int(fy)
	v := lerp(m.Pix, y*m.W+x, 1, m.W, fx-float64(x), fy-float64(y))
	mx, my := min(max(px*.5-.5, 0), float64(m.mw-1)), min(max(py*.5-.5, 0), float64(m.mh-1))
	x, y = int(mx), int(my)
	right, down := 0, 0
	if x < m.mw-1 {
		right = 1
	}
	if y < m.mh-1 {
		down = m.mw
	}
	return min(max(lerp(m.mean, y*m.mw+x, right, down, mx-float64(x), my-float64(y))-v, -inkLimit), inkLimit)
}
