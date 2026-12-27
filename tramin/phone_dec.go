package main

// Lõi thuần: đọc dữ liệu app điện thoại gửi cho «máy in Bluetooth». Có 3 kiểu lệnh hay gặp:
//   TSPL    máy in tem ở đây hiểu sẵn → đẩy thẳng;
//   ESC/POS, CPCL → lấy ảnh tem ra, in lại cho đúng khổ giấy.
// Không hiểu chỗ nào thì không in, chỉ báo tên kiểu lệnh. Nội dung tem không bao giờ vào câu báo.

import (
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/color"
	"strconv"
	"strings"

	"ghn-tele/inproto"
)

type phoneLang string

const (
	langTSPL phoneLang = "TSPL"
	langESC  phoneLang = "ESC/POS"
	langCPCL phoneLang = "CPCL"
	langNone phoneLang = "lạ"

	phoneDots  = 4096    // ảnh rộng / cao hơn thế này là dữ liệu hỏng
	phoneTall  = 2.2     // cao gấp bấy nhiêu lần rộng = nhiều tem dính nhau
	phoneLeast = 40      // cao dưới bấy nhiêu điểm: không phải tem
	phonePad   = 8       // lề giữ lại quanh tem
	phoneMax   = 8 << 20 // 1 lần gửi
)

var errShort = errors.New("dữ liệu chưa tới đủ")

// phoneJob: đọc được gì từ 1 lần gửi. Raw khác nil = đẩy thẳng; không thì in từng ảnh.
type phoneJob struct {
	Lang phoneLang
	Raw  []byte
	Imgs []image.Image
}

// phoneRead: thuần. errShort = đợi thêm dữ liệu. Rỗng (chỉ có lệnh cài đặt, hỏi thăm) thì job không có gì để in.
func phoneRead(data []byte) (j phoneJob, err error) {
	switch j.Lang = phoneLangOf(data); j.Lang {
	case langTSPL:
		var c inproto.LabelCount
		_, _ = c.Write(data)
		if _, ok, why := c.Done(); ok {
			j.Raw = data
		} else if why == "dữ liệu cụt" || why == "không thấy lệnh in tem" {
			err = errShort
		} else {
			err = errors.New("lệnh TSPL có phần chưa đọc được: " + why)
		}
	case langESC:
		j.Imgs, err = readESC(data)
	case langCPCL:
		j.Imgs, err = readCPCL(data)
	default:
		err = errors.New("kiểu lệnh lạ")
	}
	return j, err
}

func phoneLangOf(data []byte) phoneLang {
	b := bytes.TrimLeft(data, "\x00\r\n \t")
	if len(b) == 0 {
		return langESC // chỉ là khoảng trống
	}
	switch b[0] {
	case 0x1b, 0x1d, 0x10, 0x1c:
		return langESC
	case '!':
		return langCPCL
	}
	word, _, _ := bytes.Cut(b[:min(len(b), 32)], []byte(" "))
	word, _, _ = bytes.Cut(word, []byte("\r"))
	word, _, _ = bytes.Cut(word, []byte("\n"))
	switch strings.ToUpper(string(word)) {
	case "SIZE", "GAP", "BLINE", "CLS", "DIRECTION", "REFERENCE", "DENSITY", "SPEED", "OFFSET", "SHIFT", "CODEPAGE", "HOME", "SOUND", "BITMAP", "SET", "CUT", "PRINT":
		return langTSPL
	}
	return langNone
}

// dots: ảnh đen trắng gom dần từ trên xuống.
type dots struct {
	w, h int
	bits []byte // mỗi hàng wide() byte, 1 = đen
}

func (d *dots) wide() int { return (d.w + 7) / 8 }

// grow: thêm 1 dải ảnh. Dải rộng khác thì theo dải rộng nhất.
func (d *dots) add(wide, high int, bits []byte) {
	if wide > d.wide() {
		old, ow := d.bits, d.wide()
		d.w = wide * 8
		d.bits = make([]byte, wide*d.h)
		for y := 0; y < d.h; y++ {
			copy(d.bits[y*wide:], old[y*ow:(y+1)*ow])
		}
	}
	for y := 0; y < high; y++ {
		row := make([]byte, d.wide())
		copy(row, bits[y*wide:(y+1)*wide])
		d.bits = append(d.bits, row...)
	}
	d.h += high
}

func (d *dots) ink(x, y int) bool { return d.bits[y*d.wide()+x/8]&(0x80>>(x%8)) != 0 }

// label: cắt lề trắng thành ảnh tem. nil = trắng trơn.
func (d *dots) label() (image.Image, error) {
	x0, y0, x1, y1 := d.w, d.h, -1, -1
	for y := 0; y < d.h; y++ {
		for x := 0; x < d.w; x++ {
			if d.ink(x, y) {
				x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x), max(y1, y)
			}
		}
	}
	if x1 < 0 {
		return nil, nil
	}
	w, h := x1-x0+1, y1-y0+1
	switch {
	case h < phoneLeast || w < phoneLeast:
		return nil, errors.New("ảnh nhỏ quá, không giống tem")
	case float64(h) > phoneTall*float64(w):
		return nil, errors.New("nhiều tem dính nhau, chưa tách được")
	}
	img := image.NewGray(image.Rect(0, 0, w+2*phonePad, h+2*phonePad))
	for i := range img.Pix {
		img.Pix[i] = 255
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if d.ink(x+x0, y+y0) {
				img.SetGray(x+phonePad, y+phonePad, color.Gray{})
			}
		}
	}
	return img, nil
}

// cutter: gom dải ảnh thành từng tem.
type cutter struct {
	cur  dots
	imgs []image.Image
}

func (c *cutter) cut() error {
	img, err := c.cur.label()
	c.cur = dots{}
	if img != nil {
		c.imgs = append(c.imgs, img)
	}
	return err
}

func (c *cutter) band(wide, high int, bits []byte) error {
	if wide <= 0 || high < 0 || wide*8 > phoneDots || c.cur.h+high > phoneDots*8 {
		return errors.New("cỡ ảnh không hợp lý")
	}
	c.cur.add(wide, high, bits)
	return nil
}

// Số byte tham số của các lệnh ESC/POS không vẽ gì.
var (
	escArgs = map[byte]int{'@': 0, '2': 0, '3': 1, 'a': 1, '!': 1, 't': 1, 'R': 1, 'M': 1, 'E': 1, 'G': 1, '-': 1, ' ': 1, 'S': 0, 'L': 0,
		'$': 2, '\\': 2, 'l': 1, 'Q': 1, 'T': 1, 'V': 1, '{': 1, '=': 1, 'v': 0, 'u': 1, 'c': 2, 'p': 3, 'B': 2, 'r': 1, 'W': 8}
	gsArgs = map[byte]int{'!': 1, 'B': 1, 'L': 2, 'W': 2, 'P': 2, 'a': 1, 'r': 1, 'I': 1, 'h': 1, 'w': 1, 'H': 1, 'f': 1, 'b': 1}
)

func readESC(b []byte) ([]image.Image, error) {
	var c cutter
	need := func(i, n int) bool { return i+n <= len(b) }
	for i := 0; i < len(b); {
		switch x := b[i]; x {
		case 0x00, '\n', '\r', '\t', ' ':
			i++
		case 0x0c: // hết trang
			i++
			if err := c.cut(); err != nil {
				return nil, err
			}
		case 0x10, 0x1c: // DLE EOT n, FS lệnh (chọn bảng chữ)
			if !need(i, 2) {
				return nil, errShort
			}
			n := 3
			if x == 0x1c {
				switch b[i+1] {
				case '&', '.':
					n = 2
				case '!', 'C', '-':
				default:
					return nil, fmt.Errorf("lệnh FS %02X chưa đọc được", b[i+1])
				}
			}
			i += n
		case 0x1b:
			if !need(i, 2) {
				return nil, errShort
			}
			op := b[i+1]
			switch op {
			case '*': // ESC * m nL nH: ảnh theo cột, mỗi dải 8 hoặc 24 điểm
				if !need(i, 5) {
					return nil, errShort
				}
				cols, deep := int(b[i+3])|int(b[i+4])<<8, 1
				if b[i+2] >= 32 {
					deep = 3
				}
				if cols == 0 || cols > phoneDots {
					return nil, errors.New("cỡ ảnh không hợp lý")
				}
				if i += 5; !need(i, cols*deep) {
					return nil, errShort
				}
				wide := (cols + 7) / 8
				row := make([]byte, wide*deep*8)
				for cx := 0; cx < cols; cx++ {
					for y := 0; y < deep*8; y++ {
						if b[i+cx*deep+y/8]&(0x80>>(y%8)) != 0 {
							row[y*wide+cx/8] |= 0x80 >> (cx % 8)
						}
					}
				}
				if err := c.band(wide, deep*8, row); err != nil {
					return nil, err
				}
				i += cols * deep
			case 'd', 'J': // đẩy giấy: sau 1 ảnh đủ cao thì là hết tem
				if !need(i, 3) {
					return nil, errShort
				}
				i += 3
				if op == 'd' && c.cur.h*2 >= c.cur.w && c.cur.h > 0 {
					if err := c.cut(); err != nil {
						return nil, err
					}
				}
			case 'D': // đặt mốc tab, kết thúc bằng 0
				k := bytes.IndexByte(b[i:], 0)
				if k < 0 {
					return nil, errShort
				}
				i += k + 1
			default:
				n, ok := escArgs[op]
				if !ok {
					return nil, fmt.Errorf("lệnh ESC %02X chưa đọc được", op)
				}
				if op == '@' && c.cur.h > 0 {
					if err := c.cut(); err != nil {
						return nil, err
					}
				}
				i += 2 + n
			}
		case 0x1d:
			if !need(i, 2) {
				return nil, errShort
			}
			switch op := b[i+1]; op {
			case 'v': // GS v 0 m xL xH yL yH: ảnh theo hàng
				if !need(i, 8) {
					return nil, errShort
				}
				wide, high := int(b[i+4])|int(b[i+5])<<8, int(b[i+6])|int(b[i+7])<<8
				if wide == 0 || wide*8 > phoneDots {
					return nil, errors.New("cỡ ảnh không hợp lý")
				}
				if i += 8; !need(i, wide*high) {
					return nil, errShort
				}
				if err := c.band(wide, high, b[i:i+wide*high]); err != nil {
					return nil, err
				}
				i += wide * high
			case 'V': // cắt giấy
				if !need(i, 3) {
					return nil, errShort
				}
				i += 3
				if m := b[i-1]; m >= 65 && m <= 104 {
					i++
				}
				if err := c.cut(); err != nil {
					return nil, err
				}
			case 0x0c: // tới tem kế
				i += 2
				if err := c.cut(); err != nil {
					return nil, err
				}
			default:
				n, ok := gsArgs[op]
				if !ok {
					return nil, fmt.Errorf("lệnh GS %02X chưa đọc được", op)
				}
				i += 2 + n
			}
		default:
			return nil, errors.New("tem gửi bằng chữ, không phải ảnh")
		}
	}
	if c.cur.h > 0 {
		if err := c.cut(); err != nil {
			return nil, err
		}
	}
	return c.imgs, nil
}

// readCPCL: ! lề dpi dpi cao số-bản … CG / EG … PRINT.
func readCPCL(b []byte) ([]image.Image, error) {
	var imgs []image.Image
	var cur dots // khung 1 tem
	copies := 1
	for len(b) > 0 {
		line, rest, whole := bytes.Cut(b, []byte("\n"))
		f := strings.Fields(string(line[:min(len(line), 200)]))
		if len(f) == 0 {
			b = rest
			continue
		}
		switch w := strings.ToUpper(f[0]); w {
		case "!":
			if !whole {
				return nil, errShort
			}
			if copies = 1; len(f) >= 6 {
				if n, err := strconv.Atoi(f[5]); err == nil && n > 1 {
					copies = min(n, 50)
				}
			}
			cur, b = dots{}, rest
		case "CG", "EG", "COMPRESSED-GRAPHICS", "EXPANDED-GRAPHICS": // rộng(byte) cao x y dữ-liệu
			if len(f) < 5 {
				if whole {
					return nil, errors.New("lệnh ảnh CPCL lạ")
				}
				return nil, errShort
			}
			var v [4]int
			for i := range v {
				n, err := strconv.Atoi(f[i+1])
				if err != nil || n < 0 || n > phoneDots {
					return nil, errors.New("lệnh ảnh CPCL lạ")
				}
				v[i] = n
			}
			// dữ liệu bắt đầu ngay sau 1 khoảng trắng của tham số thứ 5
			at := 0
			for k := 0; k < 5; k++ {
				for at < len(b) && b[at] == ' ' {
					at++
				}
				for at < len(b) && b[at] != ' ' {
					at++
				}
			}
			at++
			size, isHex := v[0]*v[1], strings.HasPrefix(w, "E")
			if isHex {
				size *= 2
			}
			if v[0] == 0 || v[1] == 0 {
				return nil, errors.New("cỡ ảnh không hợp lý")
			}
			if at+size > len(b) {
				return nil, errShort
			}
			bits := b[at : at+size]
			if isHex {
				var err error
				if bits, err = hex.DecodeString(string(bits)); err != nil {
					return nil, errors.New("ảnh CPCL hỏng")
				}
			}
			if err := cur.paste(v[0], v[1], v[2], v[3], bits); err != nil {
				return nil, err
			}
			b = b[at+size:]
		case "PRINT", "POPRINT":
			img, err := cur.label()
			if err != nil {
				return nil, err
			}
			for k := 0; img != nil && k < copies; k++ {
				imgs = append(imgs, img)
			}
			cur, b = dots{}, rest
		case "FORM", "PAGE-WIDTH", "PW", "TONE", "SPEED", "GAP-SENSE", "BAR-SENSE", "CONTRAST", "SETFF", "PREFEED", "POSTFEED", "CENTER", "LEFT", "RIGHT",
			"ENCODING", "COUNTRY", "NO-PACE", "PACE", "END", "ON-FEED", "ZPROTATE90", "ZPROTATE0", "ZPROTATE180", "IN-DOTS", "IN-MILLIMETERS", "IN-INCHES", ";":
			b = rest
		default:
			return nil, errors.New("tem CPCL có chữ hoặc mã vạch rời, không phải ảnh")
		}
	}
	if cur.h > 0 {
		return nil, errShort // chưa thấy PRINT
	}
	return imgs, nil
}

// paste: đặt ảnh rộng wide byte vào khung tại (x, y).
func (d *dots) paste(wide, high, x, y int, bits []byte) error {
	w, h := max(d.w, x+wide*8), max(d.h, y+high)
	if w > phoneDots || h > phoneDots {
		return errors.New("cỡ ảnh không hợp lý")
	}
	n := dots{w: (w + 7) &^ 7, h: h}
	n.bits = make([]byte, n.wide()*h)
	for r := 0; r < d.h; r++ {
		copy(n.bits[r*n.wide():], d.bits[r*d.wide():(r+1)*d.wide()])
	}
	for r := 0; r < high; r++ {
		for c := 0; c < wide*8; c++ {
			if bits[r*wide+c/8]&(0x80>>(c%8)) != 0 {
				n.bits[(y+r)*n.wide()+(x+c)/8] |= 0x80 >> ((x + c) % 8)
			}
		}
	}
	*d = n
	return nil
}

// phoneOutline: thuần — dấu vết kiểu lệnh để báo khi không đọc được: chỉ mã lệnh, không có nội dung tem.
func phoneOutline(data []byte) string {
	var l []string
	seen := map[string]bool{}
	for i := 0; i+1 < len(data) && len(l) < 8; i++ {
		switch data[i] {
		case 0x1b, 0x1d, 0x1c, 0x10, 0x1f:
			if s := fmt.Sprintf("%02X%02X", data[i], data[i+1]); !seen[s] {
				seen[s] = true
				l = append(l, s)
			}
		}
	}
	if len(l) == 0 {
		return "không có lệnh điều khiển"
	}
	return strings.Join(l, " ")
}
