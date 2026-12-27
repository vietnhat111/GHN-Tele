package main

import (
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"ghn-tele/inproto"
	"ghn-tele/vach"
)

// labelOf: tem giả 384×400 có mã vạch thật của code.
func labelOf(code string) (wide, high int, bits []byte) {
	wide, high = 48, 400
	bits = make([]byte, wide*high)
	set := func(x, y int) { bits[y*wide+x/8] |= 0x80 >> (x % 8) }
	for x := 16; x < 368; x++ {
		set(x, 10)
		set(x, 389)
	}
	x := 60
	for i, c := range vach.Bars(code) {
		for k := 0; k < int(c-'0')*2; k++ {
			if i%2 == 0 {
				for y := 150; y < 205; y++ {
					set(x, y)
				}
			}
			x++
		}
	}
	return
}

func fakeLabel() (int, int, []byte) { return labelOf("GRLTST01") }

func gsBands(step int) []byte { return gsLabel("GRLTST01", step) }

func gsLabel(code string, step int) []byte {
	wide, high, bits := labelOf(code)
	var b bytes.Buffer
	b.WriteString("\x1b@\x1ba\x00")
	for y := 0; y < high; y += step {
		n := min(step, high-y)
		b.Write([]byte{0x1d, 'v', '0', 0, byte(wide), 0, byte(n), byte(n >> 8)})
		b.Write(bits[y*wide : (y+n)*wide])
	}
	b.WriteString("\x1bd\x03")
	return b.Bytes()
}

func escStar() []byte {
	wide, high, bits := fakeLabel()
	var b bytes.Buffer
	b.WriteString("\x1b@\x1b3\x18")
	for y := 0; y < high; y += 24 {
		b.Write([]byte{0x1b, '*', 33, 0x80, 0x01})
		for x := 0; x < 384; x++ {
			for k := 0; k < 3; k++ {
				v := byte(0)
				for i := 0; i < 8; i++ {
					if yy := y + k*8 + i; yy < high && bits[yy*wide+x/8]&(0x80>>(x%8)) != 0 {
						v |= 0x80 >> i
					}
				}
				b.WriteByte(v)
			}
		}
		b.WriteByte('\n')
	}
	return b.Bytes()
}

func cpcl(asHex bool, copies int) []byte {
	wide, high, bits := fakeLabel()
	var b bytes.Buffer
	fmt.Fprintf(&b, "! 0 200 200 420 %d\r\nPAGE-WIDTH 576\r\n", copies)
	if asHex {
		fmt.Fprintf(&b, "EG %d %d 0 0 %s\r\n", wide, high, strings.ToUpper(hex.EncodeToString(bits)))
	} else {
		fmt.Fprintf(&b, "CG %d %d 0 0 ", wide, high)
		b.Write(bits)
		b.WriteString("\r\n")
	}
	b.WriteString("FORM\r\nPRINT\r\n")
	return b.Bytes()
}

func tspl(n int) []byte {
	wide, high, bits := fakeLabel()
	var b bytes.Buffer
	for i := 0; i < n; i++ {
		fmt.Fprintf(&b, "SIZE 80 mm,80 mm\r\nCLS\r\nBITMAP 0,0,%d,%d,0,", wide, high)
		b.Write(bits)
		b.WriteString("\r\nPRINT 1,1\r\n")
	}
	return b.Bytes()
}

func TestPhoneRead(t *testing.T) {
	three := append(append(gsLabel("GRLTST01", 100), gsLabel("GRLTSTAB", 7)...), gsLabel("GRLTST03", 400)...)
	glued := bytes.ReplaceAll(three, []byte("\x1bd\x03"), nil) // các tem dính liền, không có lệnh tách
	for name, c := range map[string]struct {
		data []byte
		lang phoneLang
		want string
	}{
		"từng hàng 1":  {gsBands(1), langESC, "GRLTST01"},
		"dải 24":       {gsBands(24), langESC, "GRLTST01"},
		"1 ảnh":        {gsBands(400), langESC, "GRLTST01"},
		"theo cột":     {escStar(), langESC, "GRLTST01"},
		"3 tem":        {three, langESC, "GRLTST01 GRLTSTAB GRLTST03"},
		"3 tem dính":   {glued, langESC, "GRLTST01 GRLTSTAB GRLTST03"},
		"1 tem 2 bản":  {bytes.Repeat(gsBands(100), 2), langESC, "GRLTST01"},
		"cắt giấy":     {bytes.Replace(gsBands(400), []byte("\x1bd\x03"), []byte("\x1dVB\x00"), 1), langESC, "GRLTST01"},
		"CPCL":         {cpcl(false, 1), langCPCL, "GRLTST01"},
		"CPCL hex":     {cpcl(true, 2), langCPCL, "GRLTST01"},
		"chỉ cài đặt":  {[]byte("\x1b@\x1ba\x01\r\n"), langESC, ""},
		"khoảng trống": {[]byte("\r\n"), langESC, ""},
	} {
		j, err := phoneRead(c.data)
		if err != nil || j.Lang != c.lang || j.Raw != nil {
			t.Errorf("%s: %v %v", name, j.Lang, err)
			continue
		}
		if codes, miss := phoneCodes(j.Pic); strings.Join(codes, " ") != c.want || miss != 0 {
			t.Errorf("%s: %v, sót %d", name, codes, miss)
		}
	}
	if j, err := phoneRead(tspl(3)); err != nil || j.Lang != langTSPL || len(j.Raw) != len(tspl(3)) {
		t.Error("TSPL", err)
	}
}

// Cắt ở bất kỳ chỗ nào cũng không được hoảng loạn; ảnh cụt giữa chừng thì phải biết là chưa đủ.
func TestPhoneReadBroken(t *testing.T) {
	for name, d := range map[string][]byte{"gs": gsBands(400), "cpcl": cpcl(false, 1), "cpcl hex": cpcl(true, 1), "tspl": tspl(1)} {
		if _, err := phoneRead(d[:len(d)/2]); !errors.Is(err, errShort) {
			t.Errorf("%s cụt nửa chừng: %v", name, err)
		}
		for i := 0; i < len(d); i += 37 {
			_, _ = phoneRead(d[:i])
			x := append([]byte(nil), d...)
			x[i] ^= 0xff
			_, _ = phoneRead(x)
		}
	}
	secret := "Nguyen Van A 0900000001"
	for name, d := range map[string]string{"chữ": "\x1b@" + secret + "\n", "lệnh lạ": "\x1b@\x1bq" + secret, "GS lạ": "\x1d(L" + secret, "không đầu đuôi": secret,
		"CPCL chữ": "! 0 200 200 400 1\r\nTEXT 4 0 0 0 " + secret + "\r\nPRINT\r\n"} {
		if _, err := phoneRead([]byte(d)); err == nil || errors.Is(err, errShort) || strings.Contains(err.Error()+phoneOutline([]byte(d)), "Nguyen") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestPhoneAnswer(t *testing.T) {
	for in, want := range map[string]string{"\x10\x04\x01": "\x12", "\x1dr\x01": "\x00", "\x1b!?": "\x00", "\x1b@": "", "SIZE 80 mm,80 mm\r\n": ""} {
		if got := string(phoneAnswer([]byte(in), false)); got != want {
			t.Errorf("%q → %q", in, got)
		}
	}
	if string(phoneAnswer([]byte("\x10\x04\x01"), true)) != "\x1a" {
		t.Error("máy in hỏng thì trả lời ngoại tuyến")
	}
}

type phoneRig struct {
	m *fakeMachine
	s *station
}

func newPhoneRig(t *testing.T) *phoneRig {
	g, f, w, j, bt := phoneGap, phoneFast, phoneWait, phoneJoin, phoneBeat
	phoneGap, phoneFast, phoneWait, phoneJoin, phoneBeat = 120*time.Millisecond, 40*time.Millisecond, 400*time.Millisecond, 400*time.Millisecond, 50*time.Millisecond
	t.Cleanup(func() {
		time.Sleep(2 * phoneJoin)
		phoneGap, phoneFast, phoneWait, phoneJoin, phoneBeat = g, f, w, j, bt
	})
	m := &fakeMachine{}
	return &phoneRig{m, newStation(m, settings{Printer: "XP", Code: "ABCDEFGHJKLM", Paired: true, Phone: true}, func(kind, string, string) {})}
}

// send: gửi từng khúc cách nhau pause rồi ngắt; trả về khi trạm in xử lý xong.
func (r *phoneRig) send(data []byte, chunk int, pause, hold time.Duration) {
	a, b := net.Pipe()
	done := make(chan struct{})
	go func() { r.s.phoneServe(b, "May A"); close(done) }()
	for len(data) > 0 {
		n := min(chunk, len(data))
		_, _ = a.Write(data[:n])
		data = data[n:]
		time.Sleep(pause)
	}
	time.Sleep(hold)
	a.Close()
	<-done
}

func (r *phoneRig) all() []inproto.Notice { return r.s.box.take(0, time.Millisecond) }

func (r *phoneRig) notices() string {
	var l []string
	for _, n := range r.all() {
		if n.Kind == "" {
			l = append(l, n.Text)
		}
	}
	return strings.Join(l, "\n")
}

// lists: mỗi lần gửi 1 dòng, gộp các tin cùng số; «đủ» = đã chốt.
func (r *phoneRig) lists() string {
	time.Sleep(2 * phoneJoin)
	var ids []int64
	code, miss, end := map[int64][]string{}, map[int64]int{}, map[int64]bool{}
	for _, n := range r.all() {
		if n.Kind != inproto.NoticeList {
			continue
		}
		if _, ok := code[n.Batch]; !ok {
			ids = append(ids, n.Batch)
		}
		code[n.Batch] = append(code[n.Batch], strings.Fields(n.Code)...)
		miss[n.Batch] += n.Miss
		end[n.Batch] = end[n.Batch] || !n.More
	}
	var l []string
	for _, id := range ids {
		l = append(l, fmt.Sprintf("%s:%d:%v", strings.Join(code[id], " "), miss[id], end[id]))
	}
	return strings.Join(l, "\n")
}

// App hỏi tình trạng ngay sau mỗi tem rồi đứng chờ: phải trả lời, kể cả khi câu hỏi dính cuối gói ảnh.
func TestPhoneAnswersAfterLabel(t *testing.T) {
	r := newPhoneRig(t)
	a, b := net.Pipe()
	done := make(chan struct{})
	go func() { r.s.phoneServe(b, "May A"); close(done) }()
	defer func() { a.Close(); <-done }()
	for _, ask := range []string{"\x10\x04\x01", "\x1dr\x01"} {
		_, _ = a.Write(append(gsLabel("GRLTST01", 24), ask...))
		_ = a.SetReadDeadline(time.Now().Add(2 * time.Second))
		if n, err := a.Read(make([]byte, 4)); n != 1 || err != nil {
			t.Errorf("%q: %d %v", ask, n, err)
		}
	}
	d := gsLabel("GRLTST01", 400) // mấy byte giống câu hỏi nằm giữa ảnh thì không được trả lời
	cut := append(append([]byte(nil), d[:5000]...), 0x10, 0x04, 0x01)
	if phoneTail(cut, false) != nil {
		t.Error("trả lời nhầm giữa ảnh")
	}
}

func TestPhoneServe(t *testing.T) {
	r := newPhoneRig(t)
	r.send(gsBands(24), 990, time.Millisecond, 200*time.Millisecond) // nhỏ giọt như Bluetooth
	r.send(gsLabel("GRLTST02", 100), 4000, 0, 0)                     // đợt sau, gửi xong ngắt luôn: gom chung
	if l := r.lists(); l != "GRLTST01 GRLTST02:0:true" {
		t.Error(l)
	}
	if len(r.m.imgs) != 0 || r.m.raw != "" {
		t.Error("ảnh từ điện thoại chỉ để đọc mã, không in")
	}
	r.send(tspl(2), 3000, time.Millisecond, 200*time.Millisecond)
	if r.m.raw != string(tspl(2)) || r.s.get().Count != 2 {
		t.Error("TSPL phải đẩy nguyên vẹn", len(r.m.raw), r.s.get().Count)
	}
	r.send(gsBands(400)[:9000], 3000, 0, 700*time.Millisecond)
	if !strings.Contains(r.notices(), "chưa tới đủ") {
		t.Error("tem cụt thì phải báo", r.notices())
	}
	torn := gsBands(400) // mã vạch bị thủng 1 mảng: đếm là sót
	wide := 48
	for y := 150; y < 205; y++ {
		at := bytes.Index(torn, []byte{0x1d, 'v'}) + 8 + y*wide
		torn[at+20], torn[at+21] = 0, 0
	}
	r.send(append(torn, gsLabel("GRLTST07", 400)...), 4000, 0, 200*time.Millisecond)
	if l := r.lists(); !strings.HasSuffix(l, "GRLTST07:1:true") {
		t.Error("phải báo có 1 tem không đọc được:", l)
	}
	r.s.setPhone(false)
	n := r.lists()
	r.send(gsLabel("GRLTST08", 100), 4000, 0, 200*time.Millisecond)
	if r.lists() != n {
		t.Error("đã tắt thì điện thoại đang nối cũng không gửi được nữa")
	}
}

type fakeLink struct {
	conns chan io.ReadWriteCloser
	shut  chan struct{}
	once  sync.Once
}

func (l *fakeLink) Accept() (io.ReadWriteCloser, string, error) {
	select {
	case c := <-l.conns:
		return c, "May A", nil
	case <-l.shut:
		return nil, "", io.EOF
	}
}
func (l *fakeLink) Info() string { return "kênh 1" }
func (l *fakeLink) Close()       { l.once.Do(func() { close(l.shut) }) }

func TestPhoneRunOnOff(t *testing.T) {
	r := newPhoneRig(t)
	r.s.setPhone(false)
	kick, opened := make(chan struct{}, 1), make(chan *fakeLink, 4)
	go r.s.phoneRun(func() (phoneLink, error) {
		l := &fakeLink{conns: make(chan io.ReadWriteCloser), shut: make(chan struct{})}
		opened <- l
		return l, nil
	}, kick)
	select {
	case <-opened:
		t.Fatal("đang tắt thì không mở Bluetooth")
	case <-time.After(50 * time.Millisecond):
	}
	r.s.setPhone(true)
	kick <- struct{}{}
	l := <-opened
	a, b := net.Pipe()
	l.conns <- b
	_, _ = a.Write([]byte("\x10\x04\x01"))
	x := make([]byte, 1)
	if _, err := a.Read(x); err != nil || x[0] != 0x12 {
		t.Error("hỏi tình trạng phải có trả lời")
	}
	a.Close()
	r.s.setPhone(false)
	kick <- struct{}{}
	select {
	case <-l.shut:
	case <-time.After(time.Second):
		t.Error("tắt thì phải đóng Bluetooth")
	}
}

func TestPhoneView(t *testing.T) {
	v := view{St: settings{Printer: "XP", Opened: true, Paired: true}, Beam: "MAY2"}
	if _, h, sub := v.headline(); h != "Đang phát Bluetooth" || !strings.Contains(sub, "MAY2") {
		t.Error(h, sub)
	}
	found := false
	for _, s := range v.compose() {
		found = found || s.Act == actPhone
	}
	if !found {
		t.Error("thiếu nút Bluetooth")
	}
}

func TestPhoneTellsEveryStep(t *testing.T) {
	r := newPhoneRig(t)
	last := func() string { return strings.Join(r.s.handle(inproto.Request{Op: inproto.OpHello}).Phone, "\n") }
	r.send(nil, 1, 0, 0)
	if !strings.Contains(last(), "chưa gửi gì sang") {
		t.Error(last())
	}
	r.send([]byte("\x10\x04\x01"), 3, 0, 50*time.Millisecond)
	if !strings.Contains(last(), "chỉ hỏi tình trạng") {
		t.Error(last())
	}
	r.send([]byte("\x1b@\x1ba\x01"), 5, 0, 200*time.Millisecond) // chỉ cài đặt: không làm phiền chủ app
	if r.notices() != "" || !strings.Contains(last(), "Nhận 5 byte") {
		t.Error(r.notices(), last())
	}
	white := append([]byte("\x1b@\x1dv0\x00\x30\x00\x40\x00"), make([]byte, 48*64)...)
	r.send(white, 4000, 0, 200*time.Millisecond)
	if !strings.Contains(r.notices(), "không thấy mã vạch") || !strings.Contains(r.notices(), "1D76") {
		t.Error("ảnh trắng phải báo:", r.notices())
	}
	r.send(gsBands(100), 4000, 0, 200*time.Millisecond)
	if s := last(); !strings.Contains(s, "kiểu ESC/POS, ảnh 384×400, đọc được 1 mã") || strings.Count(s, "\n") >= phoneKeep {
		t.Error(s)
	}
	r.s.setPhone(false)
	if last() != "" {
		t.Error("tắt thì không kể nữa")
	}
}

// Bot tắt trong lúc điện thoại gửi 200 tem: không được mất mã nào.
func TestPhoneListSurvivesBotOffline(t *testing.T) {
	b := newInbox(nil, func([]inproto.Notice) error { return nil })
	want := ""
	for i := 0; i < 200; i++ {
		c := fmt.Sprintf("GRLT%04d", i)
		want += " " + c
		_ = b.put(inproto.Notice{Kind: inproto.NoticeList, Batch: 5, Code: c, More: true}, time.Now())
		if i == 100 {
			b.take(0, time.Millisecond) // bot lấy 1 lần rồi tắt, chưa báo đã nhận
		}
	}
	_ = b.put(inproto.Notice{Kind: inproto.NoticeList, Batch: 5, Miss: 1}, time.Now())
	l := b.take(0, time.Millisecond)
	got := ""
	for _, n := range l {
		got += " " + n.Code
	}
	if got != want || len(l) != 2 || l[1].More || l[1].Miss != 1 {
		t.Errorf("%d tin, %d mã", len(l), len(strings.Fields(got)))
	}
}

func TestPhonePace(t *testing.T) {
	r := newPhoneRig(t)
	phoneJoin = 1200 * time.Millisecond // 3 tem phải nằm chung 1 danh sách
	a, b := net.Pipe()
	done := make(chan struct{})
	go func() { r.s.phoneServe(b, "May A"); close(done) }()
	for _, c := range []string{"GRLTST01", "GRLTST02", "GRLTST03"} {
		d := gsLabel(c, 24)
		for len(d) > 0 {
			k := min(4000, len(d))
			_, _ = a.Write(d[:k])
			d = d[k:]
			time.Sleep(20 * time.Millisecond)
		}
		time.Sleep(300 * time.Millisecond) // app nghỉ giữa các tem
	}
	a.Close()
	<-done
	time.Sleep(2 * phoneJoin)
	l := r.all()
	n := l[len(l)-1]
	if n.More || n.Idle < 550 || n.Idle > 900 || n.Send < 150 || n.Send > 600 {
		t.Errorf("truyền %d ms, nghỉ %d ms", n.Send, n.Idle)
	}
}

// Ảnh bị ngắt ngay giữa mã vạch: vẫn chỉ 1 mã, không báo sót.
func TestPhoneCutInBarcode(t *testing.T) {
	r := newPhoneRig(t)
	d := gsLabel("GRLTST01", 1)
	cut := bytes.Index(d, []byte{0x1d, 'v'}) + 175*(8+48) // hàng 175, giữa mã vạch 150–205
	a, b := net.Pipe()
	done := make(chan struct{})
	go func() { r.s.phoneServe(b, "May A"); close(done) }()
	_, _ = a.Write(d[:cut])
	time.Sleep(3 * phoneGap)
	_, _ = a.Write(d[cut:])
	a.Close()
	<-done
	if l := r.lists(); l != "GRLTST01:0:true" {
		t.Error(l)
	}
}
