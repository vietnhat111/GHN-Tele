package qr

import "math"

// homography: phép chiếu từ toạ độ ô sang điểm ảnh.
type homography [8]float64

func (h *homography) at(u, v float64) (x, y float64) {
	d := h[6]*u + h[7]*v + 1
	return (h[0]*u + h[1]*v + h[2]) / d, (h[3]*u + h[4]*v + h[5]) / d
}

// quad: 4 góc trên-trái, trên-phải, dưới-phải, dưới-trái.
type quad [4][2]float64

func (h *homography) corners(size float64) (q quad) {
	for i := range q {
		q[i][0], q[i][1] = h.at(cornerOf(i, size))
	}
	return q
}

func cornerOf(i int, size float64) (u, v float64) {
	if i == 1 || i == 2 {
		u = size
	}
	if i >= 2 {
		v = size
	}
	return u, v
}

// pair: 1 điểm trên lưới ô (u, v) ứng với (x, y) trong ảnh.
type pair struct{ u, v, x, y, weight float64 }

func fromQuad(size float64, q quad) *homography {
	var l [4]pair
	for i := range q {
		u, v := cornerOf(i, size)
		l[i] = pair{u, v, q[i][0], q[i][1], 1}
	}
	return fit(l[:], size)
}

// fit: khớp bình phương tối thiểu; nil = suy biến.
func fit(l []pair, size float64) *homography {
	const k = 8
	ox, oy, spread := 0., 0., 1e-9
	for _, p := range l {
		ox, oy = ox+p.x/float64(len(l)), oy+p.y/float64(len(l))
	}
	for _, p := range l {
		spread = max(spread, math.Abs(p.x-ox), math.Abs(p.y-oy))
	}
	var a [k][k + 1]float64
	add := func(row [k + 1]float64, w float64) {
		for i := 0; i < k; i++ {
			if row[i] == 0 {
				continue
			}
			for j := range row {
				a[i][j] += row[i] * w * row[j]
			}
		}
	}
	for _, p := range l {
		u, v, x, y := p.u/size, p.v/size, (p.x-ox)/spread, (p.y-oy)/spread
		add([k + 1]float64{u, v, 1, 0, 0, 0, -u * x, -v * x, x}, p.weight)
		add([k + 1]float64{0, 0, 0, u, v, 1, -u * y, -v * y, y}, p.weight)
	}
	for c := 0; c < k; c++ { // khử Gauss
		top := c
		for r := c + 1; r < k; r++ {
			if math.Abs(a[r][c]) > math.Abs(a[top][c]) {
				top = r
			}
		}
		if math.Abs(a[top][c]) < 1e-12 {
			return nil
		}
		a[c], a[top] = a[top], a[c]
		for r := c + 1; r < k; r++ {
			f := a[r][c] / a[c][c]
			for j := c; j <= k; j++ {
				a[r][j] -= f * a[c][j]
			}
		}
	}
	var s [k]float64
	for r := k - 1; r >= 0; r-- {
		s[r] = a[r][k]
		for j := r + 1; j < k; j++ {
			s[r] -= a[r][j] * s[j]
		}
		s[r] /= a[r][r]
	}
	g, h := s[6]/size, s[7]/size
	return &homography{spread*s[0]/size + ox*g, spread*s[1]/size + ox*h, spread*s[2] + ox,
		spread*s[3]/size + oy*g, spread*s[4]/size + oy*h, spread*s[5] + oy, g, h}
}
