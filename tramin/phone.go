package main

// 📱 Nhận in từ điện thoại (1.17.0): máy này làm «máy in Bluetooth» cho app nội bộ. App chọn tên máy, gửi tem sang; trạm in
// đọc rồi in như tem của bot. Chỉ điện thoại đã ghép đôi mới gửi được. Tem có thông tin khách nên chỉ nằm trong bộ nhớ.

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"ghn-tele/inproto"
)

const (
	phoneTitle  = "In từ điện thoại"
	phoneGood   = "in được "
	beamFor     = 3 * time.Minute // phát cho điện thoại tìm thấy
	phoneRetry  = 30 * time.Second
	phoneNag    = 10 * time.Minute // cùng 1 kiểu trục trặc: báo chủ app tối đa 1 lần / khoảng này
	phoneSetup  = 64               // ngắn hơn chừng này byte mà không có tem: chỉ là lệnh cài đặt
	phoneKeep   = 8                // số dòng nhật ký gửi về bot
	phoneAskMax = 16               // gói ngắn hơn mới có thể là câu hỏi tình trạng
)

// Im lặng bao lâu thì coi như gửi xong (test thay được).
var (
	phoneGap  = 1500 * time.Millisecond
	phoneFast = 400 * time.Millisecond // TSPL, CPCL có lệnh PRINT ở cuối nên biết chắc đã đủ
	phoneWait = 10 * time.Second       // dữ liệu cụt: đợi thêm tối đa
)

// phoneLink: Bluetooth của máy (bt_windows.go), thay được khi test.
type phoneLink interface {
	Accept() (conn io.ReadWriteCloser, name string, err error)
	Close()
	Info() string // kênh đang nhận, để dò lỗi
}

// phoneAnswer: thuần — app hỏi tình trạng máy in (DLE EOT n, GS r n, ESC !?): trả lời «sẵn sàng» hoặc «có chuyện».
// Chỉ xét gói ngắn, đứng riêng, để không trả lời nhầm giữa dữ liệu ảnh.
func phoneAnswer(b []byte, bad bool) []byte {
	if len(b) < 2 || len(b) > phoneAskMax {
		return nil
	}
	switch {
	case b[0] == 0x10 && b[1] == 0x04 && len(b) >= 3:
		if bad && b[2] == 1 {
			return []byte{0x1a} // ngoại tuyến
		}
		return []byte{0x12}
	case b[0] == 0x1d && b[1] == 'r':
		return []byte{0}
	case b[0] == 0x1b && b[1] == '!' && len(b) >= 3 && b[2] == '?':
		if bad {
			return []byte{0x80}
		}
		return []byte{0}
	}
	return nil
}

// phoneBye: thuần — điện thoại ngắt mà không gửi được tem thì nói rõ. Rỗng = bình thường.
func phoneBye(got, asks int) string {
	switch {
	case got == 0:
		return "chưa gửi gì sang"
	case asks > 0 && got <= asks*phoneAskMax:
		return "chỉ hỏi tình trạng máy in rồi thôi"
	}
	return ""
}

func sizeText(n int) string {
	if n < 1024 {
		return fmt.Sprintf("%d byte", n)
	}
	return fmt.Sprintf("%d KB", n/1024)
}

// phoneNote: ghi vào «Gần đây» và giữ vài dòng cuối cho bot xem từ xa (/in tram). Không có nội dung tem.
func (s *station) phoneNote(k kind, title, note string) {
	s.log(k, title, note)
	line := time.Now().Format("15:04:05 ") + title
	if note != "" {
		line += " · " + note
	}
	s.phoneMu.Lock()
	defer s.phoneMu.Unlock()
	s.phoneLast = append(s.phoneLast, line)
	if n := len(s.phoneLast); n > phoneKeep {
		s.phoneLast = append([]string(nil), s.phoneLast[n-phoneKeep:]...)
	}
}

// phoneNews: nil = mục này đang tắt.
func (s *station) phoneNews() []string {
	if !s.get().Phone {
		return nil
	}
	s.phoneMu.Lock()
	defer s.phoneMu.Unlock()
	return append([]string{}, s.phoneLast...)
}

// phoneServe: 1 điện thoại đang nối. Gom dữ liệu tới khi ngừng gửi rồi in.
func (s *station) phoneServe(conn io.ReadWriteCloser, name string) {
	defer conn.Close()
	in, stop := make(chan []byte, 64), make(chan struct{})
	defer close(stop)
	go func() {
		defer close(in)
		for {
			b := make([]byte, 16<<10)
			n, err := conn.Read(b)
			if n > 0 {
				select {
				case in <- b[:n]:
				case <-stop:
					return
				}
			}
			if err != nil {
				return
			}
		}
	}()
	var data []byte
	var last time.Time
	gap := phoneGap
	got, asks := 0, 0 // tổng số byte, số lần app hỏi tình trạng
	defer func() {
		if note := phoneBye(got, asks); note != "" {
			s.phoneNote(kWarn, "Điện thoại ngắt, "+note, name)
		} else {
			s.phoneNote(kInfo, "Điện thoại đã ngắt", name)
		}
	}()
	over := false // gửi quá lớn: bỏ hết tới khi ngừng
	timer := time.NewTimer(time.Hour)
	defer timer.Stop()
	for {
		select {
		case b, ok := <-in:
			if !ok {
				if len(data) > 0 {
					s.phonePrint(data, name, true)
				}
				return
			}
			got += len(b)
			if len(data) == 0 && !over {
				if a := phoneAnswer(b, s.trouble(s.get().Printer) != ""); a != nil {
					asks++
					_, _ = conn.Write(a)
					continue
				}
			}
			if last = time.Now(); !over {
				data = append(data, b...)
			}
			if len(data) > phoneMax {
				data, over = nil, true
				s.phoneBad(name, "gửi quá lớn", "")
			}
			gap = phoneGap
			if l := phoneLangOf(data); l == langTSPL || l == langCPCL {
				gap = phoneFast
			}
			timer.Reset(gap)
		case <-timer.C:
			if left := gap - time.Since(last); left > 0 { // tiếng chuông cũ: app vẫn đang gửi
				timer.Reset(left)
				continue
			}
			over = false
			if !s.get().Phone { // vừa tắt mục này
				return
			}
			if len(data) == 0 {
				continue
			}
			if !s.phonePrint(data, name, time.Since(last) >= phoneWait) { // còn thiếu: đợi thêm
				timer.Reset(phoneFast)
				continue
			}
			data = nil
		}
	}
}

// phonePrint: in 1 lần gửi. false = dữ liệu chưa đủ (final thì thôi đợi, báo lỗi).
func (s *station) phonePrint(data []byte, name string, final bool) bool {
	j, err := phoneRead(data)
	if errors.Is(err, errShort) && !final {
		return false
	}
	if err != nil {
		s.phoneBad(name, fmt.Sprintf("kiểu %s, %s", j.Lang, err), fmt.Sprintf(" [%d byte: %s]", len(data), phoneOutline(data)))
		return true
	}
	r := inproto.Reply{Printer: s.get().Printer}
	n := len(j.Imgs)
	if j.Raw != nil {
		n = 1
	}
	s.phoneNote(kInfo, fmt.Sprintf("Nhận %s từ điện thoại", sizeText(len(data))), fmt.Sprintf("kiểu %s, thấy %d tem", j.Lang, n))
	if j.Raw != nil {
		s.rawOut(&r, j.Raw, phoneTitle, false)
	}
	for _, img := range j.Imgs {
		r = inproto.Reply{Printer: r.Printer}
		if s.print(&r, phoneTitle, img, inproto.Tune{}); !r.OK {
			break
		}
	}
	switch {
	case n == 0 && len(data) < phoneSetup: // chỉ là lệnh cài đặt, tem gửi sau
	case n == 0:
		s.phoneBad(name, fmt.Sprintf("kiểu %s, không thấy hình tem trong dữ liệu", j.Lang), fmt.Sprintf(" [%d byte: %s]", len(data), phoneOutline(data)))
	case !r.OK:
		s.phoneTell("máy in", fmt.Sprintf("điện thoại %s gửi tem nhưng chưa in được: %s. App GHN có thể vẫn ghi là đã in, nhớ in lại", name, r.Msg))
	default:
		s.phoneTell(phoneGood+string(j.Lang), fmt.Sprintf("in được từ điện thoại %s, kiểu lệnh %s", name, j.Lang))
	}
	return true
}

// phoneBad: nhận được nhưng không in được.
func (s *station) phoneBad(name, why, detail string) {
	s.phoneNote(kBad, phoneTitle, upperFirst(why))
	s.phoneTell(why, "điện thoại "+name+" gửi tem sang nhưng trạm in chưa đọc được: "+why+detail)
}

// phoneTell: báo chủ app, cùng 1 chuyện thì không lặp trong phoneNag. In được thì chỉ báo lần đầu của mỗi kiểu lệnh.
func (s *station) phoneTell(key, text string) {
	now := time.Now()
	s.phoneMu.Lock()
	at, seen := s.phoneSaid[key]
	skip := seen && (now.Sub(at) < phoneNag || strings.HasPrefix(key, phoneGood))
	if !skip {
		if s.phoneSaid == nil {
			s.phoneSaid = map[string]time.Time{}
		}
		s.phoneSaid[key] = now
	}
	s.phoneMu.Unlock()
	if skip {
		return
	}
	if err := s.box.add(text, now); err != nil {
		s.log(kBad, "Không lưu được tin báo", err.Error())
	}
}

// phoneRun: giữ máy luôn sẵn sàng nhận khi mục này đang bật. open mở Bluetooth, kick = vừa đổi cài đặt.
func (s *station) phoneRun(open func() (phoneLink, error), kick <-chan struct{}) {
	said, live := "", false
	warn := func(why string) { // cùng 1 lý do thì chỉ ghi 1 lần
		if live = false; why != said {
			said = why
			s.phoneNote(kWarn, "Chưa nhận được từ điện thoại", upperFirst(why))
		}
		select {
		case <-kick:
		case <-time.After(phoneRetry):
		}
	}
	for {
		if !s.get().Phone {
			said, live = "", false
			<-kick
			continue
		}
		l, err := open()
		if err != nil {
			warn(err.Error())
			continue
		}
		if !live {
			live = true
			s.phoneNote(kGood, "Sẵn sàng nhận in từ điện thoại", l.Info())
		}
		done := make(chan struct{})
		go func() {
			defer close(done)
			for {
				conn, name, err := l.Accept()
				if err != nil {
					return
				}
				s.phoneNote(kInfo, "Điện thoại đã nối", name)
				go s.phoneServe(conn, name)
			}
		}()
	wait:
		for {
			select {
			case <-kick:
				if !s.get().Phone {
					l.Close()
					<-done
					break wait
				}
			case <-done: // Bluetooth bị tắt giữa chừng
				l.Close()
				warn("Bluetooth của máy vừa ngắt")
				break wait
			}
		}
	}
}

// setPhone: bật / tắt nhận in từ điện thoại.
func (s *station) setPhone(on bool) {
	if s.get().Phone == on {
		return
	}
	if err := s.edit(func(c *settings) { c.Phone = on }); err != nil {
		s.log(kBad, "Không lưu được cài đặt", err.Error())
		return
	}
	if on {
		s.report("bật nhận in từ điện thoại qua Bluetooth")
	} else {
		s.log(kInfo, "Đã tắt nhận in từ điện thoại", "")
		s.report("tắt nhận in từ điện thoại")
	}
}
