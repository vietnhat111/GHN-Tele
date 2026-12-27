package qr

// Bảng và quy tắc theo chuẩn ISO/IEC 18004, sửa lỗi Reed–Solomon, dòng bit → chữ. Chỉ tới phiên bản 15: tem không dùng mã to hơn.

import (
	"math/bits"
	"sort"
	"strings"
	"unicode/utf8"
)

const (
	maxVersion  = 15
	finderSize  = 7
	finderMid   = 3.5
	timingLine  = 6
	infoVersion = 7 // từ bản này trên mã có ghi số phiên bản
	formatBits  = 15
	lastAlign   = 6.5 // từ mép phải, mép dưới tới tâm mẫu căn chỉnh cuối
	bchErrors   = 3
)

// Thứ tự theo 2 bit trong mã: M, L, H, Q.
var (
	eccLen = [4][maxVersion]int{
		{10, 16, 26, 18, 24, 16, 18, 22, 22, 26, 30, 22, 22, 24, 24},
		{7, 10, 15, 20, 26, 18, 20, 24, 30, 18, 20, 24, 26, 30, 22},
		{17, 28, 22, 16, 22, 28, 26, 26, 24, 28, 24, 28, 22, 24, 24},
		{13, 22, 18, 26, 18, 24, 18, 22, 20, 24, 28, 26, 24, 20, 30},
	}
	blockNum = [4][maxVersion]int{
		{1, 1, 1, 2, 2, 4, 4, 4, 5, 5, 5, 8, 9, 9, 10},
		{1, 1, 1, 1, 1, 2, 2, 2, 2, 4, 4, 4, 4, 4, 6},
		{1, 1, 2, 4, 4, 4, 5, 6, 8, 8, 11, 11, 16, 16, 18},
		{1, 1, 2, 2, 4, 4, 6, 6, 8, 8, 8, 10, 12, 16, 12},
	}
	alignAt  [maxVersion + 1][]int
	reserved [maxVersion + 1][]bool // ô không chứa dữ liệu
	formats  [32]int
	versions [maxVersion + 1]int
	gfExp    [510]int
	gfLog    [256]int
)

func sizeOf(version int) int { return 17 + 4*version }

func init() {
	for i, x := 0, 1; i < 255; i++ {
		gfExp[i], gfExp[i+255], gfLog[x] = x, x, i
		if x <<= 1; x > 255 {
			x ^= 0x11D
		}
	}
	bch := func(data, n, poly int) int {
		rem := data
		for i := 0; i < n; i++ {
			rem = rem<<1 ^ rem>>(n-1)*poly
		}
		return data<<n | rem
	}
	for i := range formats {
		formats[i] = bch(i, 10, 0x537) ^ 0x5412
	}
	for v := 1; v <= maxVersion; v++ {
		if v >= infoVersion {
			versions[v] = bch(v, 12, 0x1F25)
		}
		n := sizeOf(v)
		if v > 1 {
			count := v/7 + 2
			step := (v*4 + count*2 + 1) / (count*2 - 2) * 2
			for i := 0; i < count; i++ {
				at := timingLine
				if i > 0 {
					at = n - finderSize - (count-1-i)*step
				}
				alignAt[v] = append(alignAt[v], at)
			}
		}
		mask := make([]bool, n*n)
		fill := func(x0, y0, w, h int) {
			for y := y0; y < y0+h; y++ {
				for x := x0; x < x0+w; x++ {
					mask[y*n+x] = true
				}
			}
		}
		fill(0, 0, 9, 9)
		fill(n-8, 0, 8, 9)
		fill(0, n-8, 9, 8)
		fill(timingLine, 0, 1, n)
		fill(0, timingLine, n, 1)
		eachAlign(v, func(x, y int) { fill(x-2, y-2, 5, 5) })
		if v >= infoVersion {
			fill(n-11, 0, 3, 6)
			fill(0, n-11, 6, 3)
		}
		reserved[v] = mask
	}
}

func hasAlign(count, r, c int) bool {
	return !(r == 0 && c == 0 || r == 0 && c == count-1 || r == count-1 && c == 0)
}

// eachAlign: tâm các mẫu căn chỉnh của 1 phiên bản.
func eachAlign(version int, do func(x, y int)) {
	pos := alignAt[version]
	for r, y := range pos {
		for c, x := range pos {
			if hasAlign(len(pos), r, c) {
				do(x, y)
			}
		}
	}
}

func masked(mask, x, y int) bool {
	switch mask {
	case 0:
		return (x+y)%2 == 0
	case 1:
		return y%2 == 0
	case 2:
		return x%3 == 0
	case 3:
		return (x+y)%3 == 0
	case 4:
		return (x/3+y/2)%2 == 0
	case 5:
		return x*y%2+x*y%3 == 0
	case 6:
		return (x*y%2+x*y%3)%2 == 0
	}
	return ((x+y)%2+x*y%3)%2 == 0
}

// readFormat: 5 bit định dạng, đọc từ 2 bản sao, lấy bản gần đúng nhất. -1 = sai quá nhiều.
func readFormat(g []bool, n int) int {
	a, b := 0, 0
	for i := 0; i < formatBits; i++ {
		x, y := 8, i
		switch {
		case i >= 9:
			x, y = 14-i, 8
		case i == 8:
			x, y = 7, 8
		case i >= 6:
			y = i + 1
		}
		if g[y*n+x] {
			a |= 1 << i
		}
		if x, y = n-1-i, 8; i >= 8 {
			x, y = 8, n-formatBits+i
		}
		if g[y*n+x] {
			b |= 1 << i
		}
	}
	best, far := -1, bchErrors+1
	for i, w := range formats {
		if d := min(bits.OnesCount(uint(a^w)), bits.OnesCount(uint(b^w))); d < far {
			best, far = i, d
		}
	}
	return best
}

// nearVersion: số phiên bản đọc từ 2 bản sao; 0 = không chắc.
func nearVersion(a, b int) int {
	for v := infoVersion; v <= maxVersion; v++ {
		x, y := bits.OnesCount(uint(a^versions[v])), bits.OnesCount(uint(b^versions[v]))
		if min(x, y) <= 1 || max(x, y) <= bchErrors {
			return v
		}
	}
	return 0
}

func gfMul(a, b int) int {
	if a == 0 || b == 0 {
		return 0
	}
	return gfExp[gfLog[a]+gfLog[b]]
}

func gfDiv(a, b int) int {
	if a == 0 {
		return 0
	}
	return gfExp[gfLog[a]+255-gfLog[b]]
}

func syndromes(block, out []int) (clean bool) {
	clean = true
	for i := range out {
		s := 0
		for _, c := range block {
			if s != 0 {
				s = gfExp[gfLog[s]+i]
			}
			s ^= c
		}
		out[i] = s
		clean = clean && s == 0
	}
	return clean
}

// correct: sửa block tại chỗ, trả số từ mã đã sửa, -1 = không sửa nổi. bad = chỗ nghi hỏng (biết trước thì sửa được gấp đôi);
// most = số lỗi tối đa ở chỗ chưa biết.
func correct(block []int, ecc, most int, bad []int) int {
	syn := make([]int, ecc)
	if syndromes(block, syn) {
		return 0
	}
	loc := make([]int, ecc+1) // Berlekamp–Massey
	loc[0] = 1
	for k, pos := range bad {
		root := gfExp[(len(block)-1-pos)%255]
		for i := k + 1; i >= 1; i-- {
			loc[i] ^= gfMul(loc[i-1], root)
		}
	}
	known := len(bad)
	prev, degree, shift, last := append([]int(nil), loc...), known, 1, 1
	for n := known; n < ecc; n++ {
		d := syn[n]
		for i := 1; i <= degree; i++ {
			d ^= gfMul(loc[i], syn[n-i])
		}
		if d == 0 {
			shift++
			continue
		}
		f, next := gfDiv(d, last), append([]int(nil), loc...)
		for i := 0; i+shift <= ecc; i++ {
			next[i+shift] ^= gfMul(f, prev[i])
		}
		if 2*degree <= n+known {
			degree, prev, last, shift = n+1+known-degree, loc, d, 1
		} else {
			shift++
		}
		loc = next
	}
	if degree == 0 || degree-known > most || degree > ecc {
		return -1
	}
	val := make([]int, ecc)
	for i := range val {
		for j := 0; j <= min(i, degree); j++ {
			val[i] ^= gfMul(syn[i-j], loc[j])
		}
	}
	found := 0
	for pos := range block { // Chien tìm chỗ, Forney tính giá trị
		power := len(block) - 1 - pos
		inv := (255 - power%255) % 255
		v, slope := 0, 0
		for i := 0; i <= degree; i++ {
			if loc[i] == 0 {
				continue
			}
			e := gfLog[loc[i]]
			v ^= gfExp[(e+inv*i)%255]
			if i%2 == 1 {
				slope ^= gfExp[(e+inv*(i-1))%255]
			}
		}
		if v != 0 {
			continue
		}
		if slope == 0 {
			return -1
		}
		top := 0
		for i, x := range val {
			if x != 0 {
				top ^= gfExp[(gfLog[x]+inv*i)%255]
			}
		}
		block[pos] ^= gfMul(gfExp[power%255], gfDiv(top, slope))
		found++
	}
	if found != degree || !syndromes(block, syn) {
		return -1
	}
	return found
}

// misread: số từ mã chuẩn để dành phát hiện giải nhầm ở mã nhỏ.
func misread(version, ecc int) int {
	const eccM, eccL = 0, 1
	switch {
	case version == 1 && ecc == eccL:
		return 3
	case version == 1 && ecc == eccM, version == 2 && ecc == eccL:
		return 2
	case version == 1, version == 3 && ecc == eccL:
		return 1
	}
	return 0
}

const (
	eraseSpare = 4 // luôn chừa ngần này từ mã để phát hiện giải nhầm
	eraseSteps = 4
)

// decodeGrid: ma trận ô (true = đen) → chữ. trust = độ chắc từng ô, nil = không dùng.
func decodeGrid(g []bool, n int, trust []float64) (string, bool) {
	format := readFormat(g, n)
	if format < 0 {
		return "", false
	}
	version, ecc, mask := (n-17)/4, format>>3, format&7
	skip := reserved[version]
	count := 0
	for _, r := range skip {
		if !r {
			count++
		}
	}
	raw := make([]int, count/8)
	sure := make([]float64, len(raw))
	for i := range sure {
		sure[i] = 1e18
	}
	bit := 0
	for right, up := n-1, true; right >= 1; right, up = right-2, !up { // từng cặp cột, phải sang trái, lên rồi xuống
		if right == timingLine {
			right--
		}
		for s := 0; s < n; s++ {
			y := s
			if up {
				y = n - 1 - s
			}
			for x := right; x >= right-1; x-- {
				if skip[y*n+x] {
					continue
				}
				if k := bit >> 3; k < len(raw) {
					if g[y*n+x] != masked(mask, x, y) {
						raw[k] |= 0x80 >> (bit & 7)
					}
					if trust != nil {
						sure[k] = min(sure[k], trust[y*n+x])
					}
				}
				bit++
			}
		}
	}
	blocks, el := blockNum[ecc][version-1], eccLen[ecc][version-1]
	short := len(raw)/blocks - el
	shortBlocks := blocks - len(raw)%blocks
	total := len(raw) - el*blocks
	var data []byte
	for b := 0; b < blocks; b++ {
		dl := short
		if b >= shortBlocks {
			dl++
		}
		from := make([]int, dl+el) // chỗ của từng từ mã trong dòng xen kẽ
		for i := range from {
			switch {
			case i < short:
				from[i] = i*blocks + b
			case i < dl:
				from[i] = short*blocks + b - shortBlocks
			default:
				from[i] = total + (i-dl)*blocks + b
			}
		}
		block := make([]int, len(from))
		load := func() {
			for i, k := range from {
				block[i] = raw[k]
			}
		}
		load()
		fixed := correct(block, el, (el-misread(version, ecc))/2, nil)
		if fixed < 0 && trust != nil { // đánh dấu dần các từ mã đáng ngờ nhất
			order := make([]int, len(from))
			for i := range order {
				order[i] = i
			}
			sort.SliceStable(order, func(i, j int) bool { return sure[from[order[i]]] < sure[from[order[j]]] })
			room := el - eraseSpare
			for s := 1; s <= eraseSteps && fixed < 0; s++ {
				if c := room * s / eraseSteps; c > 0 {
					load()
					fixed = correct(block, el, (room-c)/2, order[:c])
				}
			}
		}
		if fixed < 0 {
			return "", false
		}
		for _, v := range block[:dl] {
			data = append(data, byte(v))
		}
	}
	return payload(data, version)
}

const alnum = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ $%*+-./:"

type bitReader struct {
	b   []byte
	pos int
	bad bool
}

func (r *bitReader) left() int { return len(r.b)*8 - r.pos }

func (r *bitReader) read(n int) (v int) {
	if n > r.left() {
		r.bad = true
		return 0
	}
	for ; n > 0; n-- {
		v = v<<1 | int(r.b[r.pos>>3]>>(7-r.pos&7))&1
		r.pos++
	}
	return v
}

// payload: dòng bit → chữ. Hiểu số, chữ hoa và số, byte; gặp kiểu khác (Kanji…) thì coi như không đọc được.
func payload(b []byte, version int) (string, bool) {
	const modeEnd, modeNum, modeAlnum, modeByte, modeECI = 0, 1, 2, 4, 7
	r, big := &bitReader{b: b}, version >= 10
	length := func(small, large int) int {
		if big {
			return r.read(large)
		}
		return r.read(small)
	}
	var out strings.Builder
	for r.left() >= 4 && !r.bad {
		switch r.read(4) {
		case modeEnd:
			return out.String(), utf8.ValidString(out.String())
		case modeNum:
			for n := length(10, 12); n > 0 && !r.bad; n -= 3 {
				k := min(n, 3)
				v, top := r.read(k*3+1), 1
				for i := 0; i < k; i++ {
					top *= 10
				}
				if v >= top {
					return "", false
				}
				for top /= 10; top > 0; top /= 10 {
					out.WriteByte(byte('0' + v/top%10))
				}
			}
		case modeAlnum:
			for n := length(9, 11); n > 0 && !r.bad; n -= 2 {
				v, two := 0, n > 1
				if two {
					v = r.read(11)
				} else {
					v = r.read(6)
				}
				if two && v >= 45*45 || !two && v >= 45 {
					return "", false
				}
				if two {
					out.WriteByte(alnum[v/45])
				}
				out.WriteByte(alnum[v%45])
			}
		case modeByte:
			for n := length(8, 16); n > 0 && !r.bad; n-- {
				out.WriteByte(byte(r.read(8)))
			}
		case modeECI: // chỉ hiểu nhãn 1 byte, coi như UTF-8
			if r.read(8) > 0x7F {
				return "", false
			}
		default:
			return "", false
		}
	}
	return out.String(), !r.bad && utf8.ValidString(out.String())
}
