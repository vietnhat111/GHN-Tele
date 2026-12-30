package main

// Lõi thuần: co ảnh tem đúng khổ giấy thành điểm đen/trắng, chọn máy in, đọc tình trạng.

import (
	"bytes"
	_ "embed"
	"errors"
	"image"
	"image/color"
	"image/png"
	"strings"

	"ghn-tele/inproto"
	"ghn-tele/vach"
	"ghn-tele/winkit"
)

const (
	paperMM    = 80
	mmPerInch  = 25.4
	inkLevel   = 150 // sáng dưới mức này → chấm đen
	inkStep    = 20  // mỗi nấc đậm / nhạt
	tenthMM    = 254 // 0,1 mm trong 1 inch
	maxImgSide = 8000
)

// page: vùng in được của máy in (điểm) và mật độ (điểm / inch).
type page struct{ W, H, DpiX, DpiY int }

// fit: kích thước in (điểm) lớn nhất giữ đúng tỉ lệ, nằm trong giấy 80×80 và vùng in được.
func fit(imgW, imgH int, p page) (w, h int) {
	if imgW <= 0 || imgH <= 0 || p.DpiX <= 0 || p.DpiY <= 0 {
		return 0, 0
	}
	maxW := min(float64(p.W)/float64(p.DpiX), paperMM/mmPerInch)
	maxH := min(float64(p.H)/float64(p.DpiY), paperMM/mmPerInch)
	s := min(maxW/float64(imgW), maxH/float64(imgH)) // inch / điểm ảnh
	return int(s * float64(imgW) * float64(p.DpiX)), int(s * float64(imgH) * float64(p.DpiY))
}

// render: tem → chấm đen/trắng trên khung w×h, đã xoay, chỉnh cỡ, độ đậm và xê dịch. Phần lọt ra ngoài khung thì mất.
func render(img image.Image, p page, t inproto.Tune) (ink []bool, w, h int) {
	t = t.Clamp()
	img = turn(img, t.Rot)
	w, h = fit(img.Bounds().Dx(), img.Bounds().Dy(), p)
	iw, ih := w*t.Zoom/100, h*t.Zoom/100
	if iw < 1 || ih < 1 {
		return nil, 0, 0
	}
	in := blackWhite(img, iw, ih, inkLevel+t.Ink*inkStep)
	x0 := (w-iw)/2 + t.DX*p.DpiX/tenthMM
	y0 := (h-ih)/2 + t.DY*p.DpiY/tenthMM
	ink = make([]bool, w*h)
	for y := max(0, -y0); y < ih && y+y0 < h; y++ {
		for x := max(0, -x0); x < iw && x+x0 < w; x++ {
			ink[(y+y0)*w+x+x0] = in[y*iw+x]
		}
	}
	vach.Sharpen(ink, w, h) // vạch mã rộng tròn chấm in, súng dễ đọc
	return ink, w, h
}

// decode: đọc PNG, chặn ảnh to bất thường.
func decode(data []byte) (image.Image, error) {
	c, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || c.Width < 1 || c.Height < 1 || c.Width > maxImgSide || c.Height > maxImgSide {
		return nil, errors.New("ảnh tem hỏng")
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, errors.New("ảnh tem hỏng")
	}
	return img, nil
}

// grayOf: độ sáng từng điểm, hàng trên trước. Tem của bot là ảnh xám sẵn: chép thẳng, khỏi đổi màu từng điểm.
func grayOf(img image.Image) []uint8 {
	b := img.Bounds()
	w := b.Dx()
	gray := make([]uint8, w*b.Dy())
	if g, ok := img.(*image.Gray); ok {
		for y := 0; y < b.Dy(); y++ {
			copy(gray[y*w:(y+1)*w], g.Pix[g.PixOffset(b.Min.X, b.Min.Y+y):])
		}
		return gray
	}
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < w; x++ {
			gray[y*w+x] = color.GrayModel.Convert(img.At(b.Min.X+x, b.Min.Y+y)).(color.Gray).Y
		}
	}
	return gray
}

// blackWhite: co ảnh về w×h (lấy trung bình vùng) rồi chia đen/trắng — mã vạch sắc nét, máy in không tự pha xám.
// Kết quả: true = chấm đen, theo hàng từ trên xuống.
func blackWhite(img image.Image, w, h, level int) []bool {
	b := img.Bounds()
	gray := grayOf(img)
	out := make([]bool, w*h)
	for y := 0; y < h; y++ {
		y0 := y * b.Dy() / h
		y1 := max(y0+1, (y+1)*b.Dy()/h)
		for x := 0; x < w; x++ {
			x0 := x * b.Dx() / w
			x1 := max(x0+1, (x+1)*b.Dx()/w)
			sum := 0
			for yy := y0; yy < y1; yy++ {
				for xx := x0; xx < x1; xx++ {
					sum += int(gray[yy*b.Dx()+xx])
				}
			}
			out[y*w+x] = sum/((y1-y0)*(x1-x0)) < level
		}
	}
	return out
}

// dib24: điểm đen/trắng → ảnh 24 bit của Windows (hàng dưới trước, mỗi hàng chẵn 4 byte).
func dib24(ink []bool, w, h int) []byte {
	stride := (w*3 + 3) &^ 3
	out := make([]byte, stride*h)
	for y := 0; y < h; y++ {
		row := out[(h-1-y)*stride:]
		for x := 0; x < w; x++ {
			if !ink[y*w+x] {
				row[x*3], row[x*3+1], row[x*3+2] = 255, 255, 255
			}
		}
	}
	return out
}

//go:embed trangthu/trang-thu.png
var testPNG []byte

// testLabel: trang thử — vạch đen kèm thước để soi điểm in hỏng, mã vạch A (vạch dọc), B (vạch ngang), mã QR C.
func testLabel() image.Image {
	img, err := decode(testPNG)
	if err != nil {
		panic(err) // ảnh nhúng sẵn, có test
	}
	return img
}

// turned: ảnh gốc nhìn qua phép xoay n×90° theo chiều kim đồng hồ, không chép điểm ảnh.
type turned struct {
	image.Image
	n int
}

func turn(img image.Image, n int) image.Image {
	if n = (n%4 + 4) % 4; n == 0 {
		return img
	}
	return turned{img, n}
}

func (t turned) Bounds() image.Rectangle {
	b := t.Image.Bounds()
	if t.n%2 == 1 {
		return image.Rect(0, 0, b.Dy(), b.Dx())
	}
	return image.Rect(0, 0, b.Dx(), b.Dy())
}

func (t turned) At(x, y int) color.Color {
	b := t.Image.Bounds()
	switch t.n {
	case 1:
		x, y = y, b.Dy()-1-x
	case 2:
		x, y = b.Dx()-1-x, b.Dy()-1-y
	default:
		x, y = b.Dx()-1-y, x
	}
	return t.Image.At(b.Min.X+x, b.Min.Y+y)
}

// autoPick: máy in tem nếu nhận ra đúng 1 cái, hoặc máy chỉ có 1 máy in thật; còn lại để người chọn.
func autoPick(ps []winkit.Printer) (string, bool) {
	real := winkit.Real(ps)
	if len(real) == 1 {
		return real[0].Name, true
	}
	name, n := "", 0
	for _, p := range real {
		if labelPrinter(p) {
			name, n = p.Name, n+1
		}
	}
	return name, n == 1
}

func labelPrinter(p winkit.Printer) bool {
	s := strings.ToLower(p.Name + "|" + p.Driver)
	for _, w := range []string{"label", "thermal", "xprinter", "xp-", "zebra", "zdesigner", "tsc", "godex", "gprinter", "hprt", "bixolon", "argox", "datamax", "rongta", "80mm", "tem"} {
		if strings.Contains(s, w) {
			return true
		}
	}
	return false
}

// Cờ tình trạng của Windows (winspool.h).
const (
	prnError, prnJam, prnPaperOut, prnOffline   = 0x2, 0x8, 0x10, 0x80
	prnNotAvail, prnDoorOpen, prnPaused         = 0x1000, 0x400000, 0x1
	attrWorkOffline                             = 0x400
	jobPaused, jobError, jobOffline             = 0x1, 0x2, 0x20
	jobPaperOut, jobPrinted, jobBlocked, jobAsk = 0x40, 0x80, 0x200, 0x400
	jobComplete                                 = 0x1000
)

// printerTrouble: "" = sẵn sàng.
func printerTrouble(status, attrs uint32) string {
	switch {
	case attrs&attrWorkOffline != 0 || status&(prnOffline|prnNotAvail) != 0:
		return "máy in đang tắt hoặc chưa cắm dây"
	case status&prnPaperOut != 0:
		return "máy in hết giấy"
	case status&prnDoorOpen != 0:
		return "nắp máy in đang mở"
	case status&prnJam != 0:
		return "máy in kẹt giấy"
	case status&prnPaused != 0:
		return "máy in đang bị tạm dừng trong Windows"
	case status&prnError != 0:
		return "máy in báo lỗi"
	}
	return ""
}

// jobState: lệnh in xong chưa, hay hỏng vì sao.
func jobState(status uint32) (done bool, trouble string) {
	switch {
	case status&jobPaperOut != 0:
		return false, "máy in hết giấy"
	case status&jobOffline != 0:
		return false, "máy in đang tắt hoặc chưa cắm dây"
	case status&(jobError|jobBlocked|jobAsk) != 0:
		return false, "máy in báo lỗi"
	case status&jobPaused != 0:
		return false, "lệnh in bị tạm dừng"
	}
	return status&(jobPrinted|jobComplete) != 0, ""
}
