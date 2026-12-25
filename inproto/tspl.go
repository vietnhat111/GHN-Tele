package inproto

import (
	"bytes"
	"strconv"
	"strings"
)

// LabelCount: đếm tem trong dữ liệu driver (ngôn ngữ TSPL) ngay lúc nhận. Chỉ tính lệnh PRINT thật: nhảy qua phần
// ảnh nhị phân, trong đó có thể tình cờ chứa chữ «PRINT». Không hiểu chỗ nào thì thôi không đếm, không đoán.
// Không giữ nội dung tem.
type LabelCount struct {
	n    int
	skip int    // số byte nhị phân còn phải nhảy qua
	line []byte // lệnh đang đọc dở
	page bool   // đã thấy SIZE / CLS → đúng là tem TSPL
	bad  string // vì sao không đếm được
}

const (
	tsplLine   = 8 << 10 // 1 lệnh chữ dài hơn thế này là không phải TSPL
	tsplCopies = 100000
)

// Lệnh kèm dữ liệu nhị phân ngay sau dấu phẩy cuối của phần tham số.
var tsplBinary = map[string]struct{ commas int }{"BITMAP": {5}, "DOWNLOAD": {2}}

func (c *LabelCount) Write(b []byte) (int, error) {
	total := len(b)
	for len(b) > 0 && c.bad == "" {
		if c.skip > 0 {
			k := min(c.skip, len(b))
			c.skip, b = c.skip-k, b[k:]
			continue
		}
		x := b[0]
		b = b[1:]
		if x == '\n' || x == '\r' {
			c.command()
			c.line = c.line[:0]
			continue
		}
		if len(c.line) == 0 && (x == 0 || x == ' ') { // đệm giữa các lệnh
			continue
		}
		if x < ' ' && x != '\t' {
			if c.bad = "dữ liệu lạ"; x == 0x1b || x == 0x1d {
				c.bad = "ESC"
			}
			break
		}
		if c.line = append(c.line, x); len(c.line) > tsplLine {
			c.bad = "dữ liệu lạ"
		} else if x == ',' {
			c.binary()
		}
	}
	return total, nil
}

// word: tên lệnh đầu dòng.
func (c *LabelCount) word() string {
	w, _, _ := bytes.Cut(bytes.TrimSpace(c.line), []byte(" "))
	return strings.ToUpper(string(w))
}

func (c *LabelCount) args() []string {
	_, a, _ := bytes.Cut(bytes.TrimSpace(c.line), []byte(" "))
	l := strings.Split(string(a), ",")
	for i := range l {
		l[i] = strings.TrimSpace(l[i])
	}
	return l
}

// binary: vừa đọc 1 dấu phẩy — nếu là hết tham số của lệnh kèm ảnh thì tính phần phải nhảy.
func (c *LabelCount) binary() {
	w := c.word()
	spec, ok := tsplBinary[w]
	if !ok {
		return
	}
	a := c.args() // phần tử cuối rỗng, sau dấu phẩy
	if w == "DOWNLOAD" && len(a) > 1 && !strings.HasPrefix(a[0], `"`) {
		spec.commas++ // DOWNLOAD F,"TÊN",cỡ,…
	}
	if len(a) != spec.commas+1 {
		return
	}
	size, err := 0, error(nil)
	if w == "BITMAP" { // BITMAP x,y,số byte ngang,số dòng,kiểu,…
		wide, err1 := strconv.Atoi(a[2])
		high, err2 := strconv.Atoi(a[3])
		mode := a[4]
		if err1 != nil || err2 != nil || wide <= 0 || high <= 0 || wide > RawMax/high || mode != "0" && mode != "1" && mode != "2" {
			c.bad = "ảnh nén" // kiểu khác có độ dài riêng
			return
		}
		size = wide * high
	} else if size, err = strconv.Atoi(a[len(a)-2]); err != nil || size < 0 || size > RawMax {
		c.bad = "dữ liệu lạ"
		return
	}
	c.skip, c.line = size, c.line[:0]
}

func (c *LabelCount) command() {
	switch c.word() {
	case "SIZE", "CLS":
		c.page = true
	case "PRINT": // PRINT số bộ[,số bản mỗi bộ]
		n := 1
		for _, s := range c.args() {
			k, err := strconv.Atoi(s)
			if err != nil || k <= 0 || k > tsplCopies || n > tsplCopies/k {
				c.bad = "dữ liệu lạ"
				return
			}
			n *= k
		}
		c.n += n
	}
}

// Done: số tem. ok = đếm chắc chắn; không thì why là lý do (không chứa nội dung tem).
func (c *LabelCount) Done() (n int, ok bool, why string) {
	if c.bad == "" && c.skip == 0 {
		c.command() // lệnh cuối có thể không xuống dòng
	}
	switch {
	case c.bad != "":
		return 0, false, c.bad
	case c.skip > 0:
		return 0, false, "dữ liệu cụt"
	case !c.page || c.n == 0:
		return 0, false, "không thấy lệnh in tem"
	}
	return c.n, true, ""
}
