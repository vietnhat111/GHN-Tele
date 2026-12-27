package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"strings"
	"testing"
	"time"

	"ghn-tele/vach"
)

// tagPhoto: ảnh JPEG có các mã vạch xếp dọc.
func tagPhoto(codes ...string) []byte {
	img := image.NewGray(image.Rect(0, 0, 640, 140+120*len(codes)))
	for i := range img.Pix {
		img.Pix[i] = 215
	}
	for i, c := range codes {
		x := 90
		for k, d := range vach.Bars(c) {
			for n := 0; n < 3*int(d-'0'); n++ {
				for y := 60 + i*120; k%2 == 0 && y < 130+i*120; y++ {
					img.SetGray(x, y, color.Gray{Y: 40})
				}
				x++
			}
		}
	}
	var b bytes.Buffer
	_ = jpeg.Encode(&b, img, &jpeg.Options{Quality: 80})
	return b.Bytes()
}

func photoRig(t *testing.T, files map[string][]byte) (*listRig, func(m tgIncoming) bool) {
	r := newListRig(t)
	oldG, oldW := photoGet, albumWait
	t.Cleanup(func() { photoWG.Wait(); photoGet, albumWait = oldG, oldW })
	albumWait = 30 * time.Millisecond
	photoGet = func(_ Config, id string) ([]byte, error) {
		if b, ok := files[id]; ok {
			return b, nil
		}
		return nil, errors.New("mạng chậm")
	}
	return r, func(m tgIncoming) bool {
		m.From = user("99")
		if len(m.Chat.ID) == 0 {
			m.Chat = tgChat{ID: json.RawMessage("-100")}
		}
		ok := photoIn(loadCfg(), &m, time.Now())
		photoWG.Wait()
		listWG.Wait()
		return ok
	}
}

func pics(id string) []tgPhoto {
	return []tgPhoto{{FileID: "nho", Width: 90}, {FileID: id, Width: 1280}, {FileID: "to", Width: 9000, FileSize: codePhotoMax + 1}}
}

func TestPhotoToButtons(t *testing.T) {
	r, send := photoRig(t, map[string][]byte{"a": tagPhoto("GRLTST01"), "hang": tagPhoto("SP12345678"), "hu": []byte("xx")})
	if !send(tgIncoming{Photo: pics("a")}) {
		t.Fatal("ảnh trong nhóm kho phải được đọc")
	}
	if s := lastText(r.log()); !strings.Contains(s, "Đọc từ ảnh") || !strings.Contains(s, "GRLTST01") || !strings.Contains(s, "Hôm nay bot chưa in") || !strings.Contains(s, "👀 Xem tem") || r.lastKey(listGo) == "" || r.got() != "" {
		t.Error("hiện nút, chưa in:", s)
	}
	r.press(r.lastKey(listGo), "99", "-100")
	listWG.Wait()
	if r.got() != "GRLTST01" {
		t.Error(r.got())
	}
	n := r.log()
	if send(tgIncoming{Photo: pics("a"), Caption: "hàng này bể"}) || send(tgIncoming{Photo: pics("a"), Chat: tgChat{ID: json.RawMessage("-200")}}) {
		t.Error("ảnh có lời khác, ảnh ở chat lạ: không đụng tới")
	}
	send(tgIncoming{Photo: pics("hang")}) // mã vạch hàng hoá
	send(tgIncoming{Photo: pics("hu")})
	send(tgIncoming{Photo: pics("mat")})
	if r.log() != n {
		t.Error("ảnh thường thì phải im:", r.log()[len(n):])
	}
	send(tgIncoming{Photo: pics("hang"), Caption: "in giúp em"})
	if s := lastText(r.log()); !strings.Contains(s, "không đọc được mã đơn") {
		t.Error("nhờ in mà đọc không ra thì phải nói:", s)
	}
	send(tgIncoming{Photo: pics("mat"), Caption: "/in"})
	if s := lastText(r.log()); !strings.Contains(s, "mạng chậm") {
		t.Error(s)
	}
}

// /in kèm ảnh thì in luôn; album gom 1 danh sách, ảnh không đọc được thì nói mấy ảnh.
func TestPhotoCommandAndAlbum(t *testing.T) {
	r, send := photoRig(t, map[string][]byte{"a": tagPhoto("GRLTST01", "GRLTST02"), "b": tagPhoto("GRLTST03"), "c": tagPhoto("GRLTST01")})
	send(tgIncoming{Photo: pics("b"), Caption: "/in"})
	if r.got() != "GRLTST03" {
		t.Error(r.got(), r.log())
	}
	for i, id := range []string{"c", "a", "mat"} { // tới không đúng thứ tự
		m := tgIncoming{Photo: pics(id), Album: "7", MessageID: 20 - i, From: user("99"), Chat: tgChat{ID: json.RawMessage("-100")}}
		if !photoIn(r.cfg, &m, time.Now()) {
			t.Fatal(id)
		}
	}
	photoWG.Wait()
	if s := lastText(r.log()); !strings.Contains(s, "Đọc từ 3 ảnh") || !strings.Contains(s, "Danh sách 2 tem") || !strings.Contains(s, "1 ảnh\\u003c/b\\u003e em không đọc được") {
		t.Error(s)
	}
	photoCommand(r.cfg, []string{"tat"})
	if send(tgIncoming{Photo: pics("a")}) || !send(tgIncoming{Photo: pics("c"), Caption: "in lại tem"}) {
		t.Error("đã tắt: chỉ đọc khi nhờ")
	}
}

// Trả lời ảnh bằng /in.
func TestReplyPhotoWithIn(t *testing.T) {
	r, _ := photoRig(t, map[string][]byte{"a": tagPhoto("GRLTST01")})
	chat := tgChat{ID: json.RawMessage("-100")}
	handleMessage(r.cfg, &tgIncoming{MessageID: 5, From: user("99"), Chat: chat, Text: "/in", ReplyTo: &tgIncoming{MessageID: 4, Photo: pics("a"), Caption: "hàng bể"}}, time.Now())
	photoWG.Wait()
	listWG.Wait()
	if r.got() != "GRLTST01" {
		t.Error(r.got(), r.log())
	}
}

func TestPhotoGray(t *testing.T) {
	if _, err := photoGray([]byte("không phải ảnh")); err == nil {
		t.Error("tệp hỏng")
	}
	g, err := photoGray(tagPhoto("GRLTST01"))
	if err != nil || g.W != 640 || g.H != 260 || g.Pix[0] < 200 {
		t.Error(g.W, g.H, err)
	}
	var b bytes.Buffer // ảnh màu
	c := image.NewRGBA(image.Rect(0, 0, 51, 33))
	for i := range c.Pix {
		c.Pix[i] = 255
	}
	_ = jpeg.Encode(&b, c, nil)
	if g, err = photoGray(b.Bytes()); err != nil || g.W != 51 || g.H != 33 || g.Pix[51*33-1] < 250 {
		t.Error("ảnh màu", err)
	}
}

func TestMixCodes(t *testing.T) {
	at := func(y float64, l ...string) (out []vach.Found) {
		for i, c := range l {
			out = append(out, vach.Found{Text: c, Y: y + float64(i)*200})
		}
		return out
	}
	for name, c := range map[string]struct {
		qr, bar []vach.Found
		want    string
	}{
		"cùng 1 tem":               {at(300, "GRLTST01"), at(100, "GRLTST01"), "GRLTST01"},
		"chỉ còn QR":               {at(300, "https://example.com/a", "GYETST01"), nil, "GYETST01"},
		"chỉ còn mã vạch":          {nil, at(100, "GRLTST01"), "GRLTST01"},
		"mã vạch đọc nhầm":         {at(300, "GRLTST01"), at(100, "GRLTST07"), "GRLTST01"},
		"2 tem mã gần giống":       {at(300, "GRLTST01"), at(100, "GRLTST01", "GRLTST07"), "GRLTST01 GRLTST07"},
		"tem trên chỉ đọc mã vạch": {at(500, "GRLTST02"), at(100, "VNGH00000000001"), "VNGH00000000001 GRLTST02"},
		"chữ thường là đọc nhầm":   {nil, at(100, "GRLTS7d1", "grltst01"), ""},
	} {
		if got := strings.Join(mixCodes(c.qr, c.bar), " "); got != c.want {
			t.Errorf("%s: %q", name, got)
		}
	}
}

// moved: kéo vệt ảnh theo hướng (dx, dy) như rung tay lúc chụp.
func moved(data []byte, dx, dy, length float64) []byte {
	g, _ := photoGray(data)
	out := image.NewGray(image.Rect(0, 0, g.W, g.H))
	const steps = 40
	for y := 0; y < g.H; y++ {
		for x := 0; x < g.W; x++ {
			s := 0
			for k := 0; k < steps; k++ {
				d := (float64(k)/steps - .5) * length
				s += int(g.Pix[min(max(y+int(d*dy+.5), 0), g.H-1)*g.W+min(max(x+int(d*dx+.5), 0), g.W-1)])
			}
			out.Pix[y*out.Stride+x] = uint8(s / steps)
		}
	}
	var b bytes.Buffer
	_ = jpeg.Encode(&b, out, &jpeg.Options{Quality: 90})
	return b.Bytes()
}

// Mã vạch bị rung tay: có ca cách thường không đọc được mà gỡ nhoè thì ra; không ca nào ra mã sai.
func TestPhotoShaken(t *testing.T) {
	saved := 0
	for length := 10.; length < 14; length += .7 {
		g, err := photoGray(moved(tagPhoto("GRLTST01"), 1, 0, length))
		if err != nil {
			t.Fatal(err)
		}
		got := strings.Join(photoCodes(g), " ")
		if got != "" && got != "GRLTST01" {
			t.Errorf("vệt %.1f đọc nhầm: %q", length, got)
		}
		if got != "" && len(vach.Find(g)) == 0 {
			saved++
		}
	}
	if saved == 0 {
		t.Error("gỡ nhoè không cứu được ca nào")
	}
	if g, _ := photoGray(moved(tagPhoto("SP12345678"), 1, 0, 9)); len(photoCodes(g)) != 0 {
		t.Error("mã hàng hoá không được thành mã đơn")
	}
}
