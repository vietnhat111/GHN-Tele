package winkit

import (
	"encoding/binary"
	"testing"
	"unicode/utf16"
)

func fakeMode(name, form string, ver, extra int) []byte {
	b := make([]byte, 220+extra)
	for i, c := range utf16.Encode([]rune(name)) {
		binary.LittleEndian.PutUint16(b[i*2:], c)
	}
	for i, c := range utf16.Encode([]rune(form)) {
		binary.LittleEndian.PutUint16(b[modeForm+i*2:], c)
	}
	binary.LittleEndian.PutUint16(b[modeDrvVer:], uint16(ver))
	binary.LittleEndian.PutUint16(b[modeSize:], 220)
	binary.LittleEndian.PutUint16(b[modeExtra:], uint16(extra))
	return b
}

func TestMoveMode(t *testing.T) {
	from, mine := fakeMode("LPQ80 cũ", "New Stock1", 7, 64), fakeMode("Tem GHN", "4x6", 7, 64)
	from[280] = 9 // phần riêng của hãng
	out, err := MoveMode(append(from, 0, 0, 0), mine, "Tem GHN")
	if err != nil || ModeForm(out) != "New Stock1" || out[280] != 9 || len(out) != 284 || string(out[:20]) != string(mine[:20]) || mode16(out, modeCopies) != 1 {
		t.Error(err, len(out), ModeForm(out))
	}
	for name, bad := range map[string][]byte{"khác bản": fakeMode("a", "b", 8, 64), "khác cỡ": fakeMode("a", "b", 7, 65),
		"cụt": from[:250], "rỗng": nil} {
		if _, err := MoveMode(bad, mine, "x"); err == nil {
			t.Error(name)
		}
	}
	if ModeForm(nil) != "" {
		t.Error("rỗng")
	}
}
