package inproto

// Chỉnh tem (lõi thuần, bot và trạm in dùng chung): bấm 1 nút thì cài đặt thành gì, chữ hiện cho người xem.

import (
	"fmt"
	"strconv"
	"strings"
)

// Nút chỉnh tem.
const (
	TuneLeft  = "trai"
	TuneRight = "phai"
	TuneUp    = "len"
	TuneDown  = "xuong"
	TuneLight = "nhat"
	TuneDark  = "dam"
	TuneSmall = "nho"
	TuneBig   = "to"
	TuneTurn  = "xoay"
	TuneReset = "goc"
)

const (
	TuneStep     = 10  // mỗi lần dịch 1 mm
	TuneZoomStep = 2   // mỗi lần đổi cỡ, %
	tunePaper    = 800 // bề ngang tem, 0,1 mm
)

// DoTune: người ở trạm in vừa chỉnh tem; ID = cài đặt mới (Tune.Pack). Bot lưu lại.
const DoTune = "chinh"

// TuneApply: bấm nút act thì cài đặt thành gì. ok=false: nút lạ.
// Dịch tem thì tự thu nhỏ vừa đủ để không mất mép; dịch về giữa thì to lại. Đã thu nhỏ hơn nữa bằng tay thì giữ nguyên.
func TuneApply(t Tune, act string) (Tune, bool) {
	t = t.Clamp()
	before := t
	switch act {
	case TuneLeft:
		t.DX -= TuneStep
	case TuneRight:
		t.DX += TuneStep
	case TuneUp:
		t.DY -= TuneStep
	case TuneDown:
		t.DY += TuneStep
	case TuneLight:
		t.Ink--
	case TuneDark:
		t.Ink++
	case TuneSmall:
		t.Zoom -= TuneZoomStep
	case TuneBig:
		t.Zoom += TuneZoomStep
	case TuneTurn:
		t.Rot++
	case TuneReset:
		t = Tune{}
	default:
		return t, false
	}
	if t = t.Clamp(); t.DX != before.DX || t.DY != before.DY {
		if room := TuneRoom(t); before.Zoom == TuneRoom(before) || t.Zoom > room {
			t.Zoom = room
		}
	}
	return t.Clamp(), true
}

// TuneRoom: cỡ lớn nhất (%) mà dịch như t vẫn không mất mép.
func TuneRoom(t Tune) int {
	return (tunePaper - 2*max(t.DX, -t.DX, t.DY, -t.DY)) * 100 / tunePaper
}

// TuneCut: đang mất bao nhiêu mm ở mép nào, vd «2 mm mép trái, 1 mm mép trên». "" = không mất.
func TuneCut(t Tune) string {
	t = t.Clamp()
	free := (100 - t.Zoom) * tunePaper / 200 // khoảng trống mỗi bên, 0,1 mm
	var l []string
	for _, e := range []struct {
		by   int
		side string
	}{{-t.DX, "trái"}, {t.DX, "phải"}, {-t.DY, "trên"}, {t.DY, "dưới"}} {
		if cut := e.by - free; cut >= TuneStep/2 {
			l = append(l, fmt.Sprintf("%d mm mép %s", (cut+TuneStep/2)/TuneStep, e.side))
		}
	}
	return strings.Join(l, ", ")
}

var tuneTurns = [4]string{"thẳng", "xoay 90°", "xoay 180°", "xoay 270°"}

// TuneLines: 5 dòng «tên mục, giá trị» để hiện: ngang, dọc, độ đậm, cỡ, hướng.
func TuneLines(t Tune) [5][2]string {
	t = t.Clamp()
	side := func(v int, neg, pos string) string {
		switch {
		case v < 0:
			return fmt.Sprintf("%s %d mm", neg, -v/TuneStep)
		case v > 0:
			return fmt.Sprintf("%s %d mm", pos, v/TuneStep)
		}
		return "giữa"
	}
	ink := "vừa"
	if t.Ink < 0 {
		ink = fmt.Sprintf("nhạt %d nấc", -t.Ink)
	} else if t.Ink > 0 {
		ink = fmt.Sprintf("đậm %d nấc", t.Ink)
	}
	return [5][2]string{{"Ngang", side(t.DX, "sang trái", "sang phải")}, {"Dọc", side(t.DY, "lên", "xuống")},
		{"Độ đậm", ink}, {"Cỡ", strconv.Itoa(t.Zoom) + "%"}, {"Hướng", tuneTurns[t.Rot]}}
}

// PackTune: cài đặt thành 1 dòng chữ «dx,dy,ink,zoom,rot» (đi trong Cmd.ID).
func PackTune(t Tune) string {
	t = t.Clamp()
	return fmt.Sprintf("%d,%d,%d,%d,%d", t.DX, t.DY, t.Ink, t.Zoom, t.Rot)
}

// UnpackTune: ngược với PackTune. Chữ lạ → ok=false; số quá mức thì kéo về mức cho phép.
func UnpackTune(s string) (Tune, bool) {
	f := strings.Split(s, ",")
	if len(f) != 5 {
		return Tune{}, false
	}
	var v [5]int
	for i, x := range f {
		n, err := strconv.Atoi(x)
		if err != nil {
			return Tune{}, false
		}
		v[i] = n
	}
	return Tune{DX: v[0], DY: v[1], Ink: v[2], Zoom: v[3], Rot: v[4]}.Clamp(), true
}
