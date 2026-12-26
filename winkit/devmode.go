package winkit

import (
	"encoding/binary"
	"errors"
	"unicode/utf16"
)

// Cài đặt in của driver (DEVMODEW): khổ giấy, độ đậm, tốc độ… Phần đuôi do hãng tự định nghĩa nên chỉ chép giữa hai
// máy dùng cùng bản driver.
const (
	modeName, modeNameLen = 0, 32 // tên máy in, UTF-16
	modeDrvVer            = 66
	modeSize, modeExtra   = 68, 70
	modeForm, modeFormLen = 102, 32
	modeMin, modeMax      = 166, 1 << 20
	modeCopies            = 86
)

var ErrMode = errors.New("cài đặt in của hai máy khác bản driver")

func mode16(b []byte, at int) int { return int(binary.LittleEndian.Uint16(b[at:])) }

// TrimMode: cắt đúng cỡ thật; hỏng → nil.
func TrimMode(b []byte) []byte {
	if len(b) < modeMin {
		return nil
	}
	n := mode16(b, modeSize) + mode16(b, modeExtra)
	if mode16(b, modeSize) < modeMin || n > len(b) || n > modeMax {
		return nil
	}
	return b[:n]
}

// ModeForm: tên khổ giấy đang chọn.
func ModeForm(b []byte) string {
	if len(b) < modeMin {
		return ""
	}
	var u []uint16
	for i := 0; i < modeFormLen; i++ {
		c := binary.LittleEndian.Uint16(b[modeForm+i*2:])
		if c == 0 {
			break
		}
		u = append(u, c)
	}
	return string(utf16.Decode(u))
}

// MoveMode: cài đặt của máy in khác (from) đem dùng cho máy in name; mine = cài đặt hiện có của máy in đó.
func MoveMode(from, mine []byte, name string) ([]byte, error) {
	from, mine = TrimMode(from), TrimMode(mine)
	if from == nil || mine == nil || len(from) != len(mine) ||
		mode16(from, modeDrvVer) != mode16(mine, modeDrvVer) || mode16(from, modeSize) != mode16(mine, modeSize) {
		return nil, ErrMode
	}
	out := append([]byte(nil), from...)
	clear(out[modeName : modeName+modeNameLen*2])
	for i, c := range utf16.Encode([]rune(name)) {
		if i == modeNameLen-1 {
			break
		}
		binary.LittleEndian.PutUint16(out[modeName+i*2:], c)
	}
	binary.LittleEndian.PutUint16(out[modeCopies:], 1)
	return out, nil
}
