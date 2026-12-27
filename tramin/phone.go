package main

// 📱 Nhận in từ điện thoại (1.17.0): máy này làm «máy in Bluetooth» cho app nội bộ. App chọn tên máy, gửi tem sang; trạm in
// đọc mã vạch, gửi danh sách mã cho bot (1.18.0), bot hiện nút rồi in tem gốc. Chỉ điện thoại đã ghép đôi mới gửi được. Tem có thông tin khách nên chỉ nằm trong bộ nhớ.

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"ghn-tele/inproto"
	"ghn-tele/vach"
)

const (
	phoneTitle  = "In từ điện thoại"
	phoneGood   = "in được "
	beamFor     = 3 * time.Minute // phát cho điện thoại tìm thấy
	phoneRetry  = 30 * time.Second
	phoneNag    = 10 * time.Minute       // cùng 1 kiểu trục trặc: báo chủ app tối đa 1 lần / khoảng này
	phoneSetup  = 64                     // ngắn hơn chừng này byte mà không có tem: chỉ là lệnh cài đặt
	phoneIdle   = 250 * time.Millisecond // ngừng lâu hơn thế: app đang nghỉ, không phải sóng chậm
	phoneEnd    = 4                      // số byte cuối ghi vào nhật ký, để biết app hỏi gì trước khi ngừng
	phoneKeep   = 14                     // số dòng nhật ký gửi về bot
	phoneAskMax = 16                     // gói ngắn hơn mới có thể là câu hỏi tình trạng
)

// Im lặng bao lâu thì coi như gửi xong (test thay được).
var (
	phoneGap  = 400 * time.Millisecond // ngắt giữa ảnh cũng không sao: mỗi nửa mã vạch đều đọc được
	phoneFast = 400 * time.Millisecond // TSPL, CPCL có lệnh PRINT ở cuối nên biết chắc đã đủ
	phoneWait = 10 * time.Second       // dữ liệu cụt: đợi thêm tối đa
	phoneJoin = 12 * time.Second       // im bấy lâu thì coi như app gửi hết danh sách
	phoneBeat = 700 * time.Millisecond // đang nhận: báo số mã mới cho bot dày tới mức này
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
	case b[0] == 0x1b && b[1] == 'v' && len(b) == 2: // hỏi còn giấy không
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

// phonePace: thời gian thật sự truyền và thời gian app ngừng.
type phonePace struct{ send, idle time.Duration }

func (p *phonePace) add(last, now time.Time) {
	if last.IsZero() {
		return
	}
	if d := now.Sub(last); d > phoneIdle {
		p.idle += d
	} else {
		p.send += d
	}
}

func (p *phonePace) take() phonePace { t := *p; *p = phonePace{}; return t }

// phoneTail: thuần — dữ liệu vừa tới có kết thúc bằng câu hỏi tình trạng không. Nhiều app hỏi sau mỗi tem rồi đứng chờ,
// không trả lời là app đợi hết giờ mới gửi tem kế. Trong ảnh cũng có thể tình cờ có mấy byte đó, nên phải đọc trọn cả gói.
func phoneTail(data []byte, bad bool) []byte {
	for _, n := range []int{2, 3, 4} { // ESC / GS hỏi có 3 byte, có app thêm xuống dòng
		if len(data) <= n {
			return nil
		}
		if a := phoneAnswer(data[len(data)-n:], bad); a != nil {
			if _, err := phoneRead(data[:len(data)-n]); err == nil {
				return a
			}
		}
	}
	return nil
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
	var first, last time.Time
	gap := phoneGap
	pace := phonePace{}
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
					s.phonePrint(data, name, last.Sub(first), pace.take(), true)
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
			pace.add(last, time.Now())
			if last = time.Now(); len(data) == 0 {
				first = last
			}
			if !over {
				data = append(data, b...)
				if a := phoneTail(data, s.trouble(s.get().Printer) != ""); a != nil {
					asks++
					_, _ = conn.Write(a)
				}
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
			if !s.phonePrint(data, name, last.Sub(first), pace.take(), time.Since(last) >= phoneWait) { // còn thiếu: đợi thêm
				timer.Reset(phoneFast)
				continue
			}
			data = nil
		}
	}
}

// phonePrint: in 1 lần gửi. false = dữ liệu chưa đủ (final thì thôi đợi, báo lỗi).
func (s *station) phonePrint(data []byte, name string, took time.Duration, pace phonePace, final bool) bool {
	j, err := phoneRead(data)
	if errors.Is(err, errShort) && !final {
		return false
	}
	if err != nil {
		s.phoneBad(name, fmt.Sprintf("kiểu %s, %s", j.Lang, err), fmt.Sprintf(" [%d byte: %s]", len(data), phoneOutline(data)))
		return true
	}
	if j.Raw != nil {
		s.phoneNote(kInfo, "Nhận "+sizeText(len(data))+" từ điện thoại", "kiểu "+string(j.Lang))
		r := inproto.Reply{Printer: s.get().Printer}
		if s.rawOut(&r, j.Raw, phoneTitle, false); r.OK {
			s.phoneTell(phoneGood+string(j.Lang), fmt.Sprintf("in được từ điện thoại %s, kiểu lệnh %s", name, j.Lang))
		} else {
			s.phoneTell("máy in", fmt.Sprintf("điện thoại %s gửi tem nhưng chưa in được: %s. App GHN có thể vẫn ghi là đã in, nhớ in lại", name, r.Msg))
		}
		return true
	}
	codes, miss := phoneCodes(j.Pic)
	s.phoneNote(kInfo, "Nhận "+sizeText(len(data))+" từ điện thoại", fmt.Sprintf("trong %.1f giây, kiểu %s, ảnh %d×%d, đọc được %d mã, app nghỉ trước đó %.1f giây, đuôi %X", took.Seconds(), j.Lang, j.Pic.w, j.Pic.h, len(codes), pace.idle.Seconds(), data[max(0, len(data)-phoneEnd):]))
	switch {
	case len(codes) > 0:
		s.phoneJoin(name, codes, miss, pace)
	case len(data) >= phoneSetup: // ngắn hơn chỉ là lệnh cài đặt, tem gửi sau
		s.phoneBad(name, fmt.Sprintf("kiểu %s, không thấy mã vạch nào", j.Lang), fmt.Sprintf(" [%d byte, ảnh %d×%d: %s]", len(data), j.Pic.w, j.Pic.h, phoneOutline(data)))
	}
	return true
}

// phoneCodes: thuần — các mã đọc được, đúng thứ tự, bỏ trùng. miss = số mã vạch thấy mà đọc không ra.
func phoneCodes(p *dots) (codes []string, miss int) {
	if p.h == 0 {
		return nil, 0
	}
	for _, b := range vach.Read(p) {
		if b.Text == "" {
			miss++
		} else if !slices.Contains(codes, b.Text) {
			codes = append(codes, b.Text)
		}
	}
	return codes, miss
}

// phoneBatch: danh sách 1 điện thoại đang gửi. Có mã mới là báo bot ngay (dày nhất mỗi phoneBeat), im phoneJoin thì chốt.
type phoneBatch struct {
	id    int64
	seen  []string // mọi mã đã nhận
	fresh []string // chưa báo bot
	miss  int
	pace  phonePace
	beat  *time.Timer
	end   *time.Timer
}

func (s *station) phoneJoin(name string, codes []string, miss int, pace phonePace) {
	s.phoneMu.Lock()
	defer s.phoneMu.Unlock()
	b := s.phoneBatch[name]
	if b == nil {
		b = &phoneBatch{id: time.Now().UnixNano()}
		pace.idle = 0 // nghỉ trước tem đầu tiên không tính
		if s.phoneBatch == nil {
			s.phoneBatch = map[string]*phoneBatch{}
		}
		s.phoneBatch[name] = b
		b.end = time.AfterFunc(phoneJoin, func() { s.phoneHand(name, b, true) })
	} else {
		b.end.Reset(phoneJoin)
	}
	b.miss += miss
	b.pace.send += pace.send
	b.pace.idle += pace.idle
	for _, c := range codes {
		if !slices.Contains(b.seen, c) {
			b.seen, b.fresh = append(b.seen, c), append(b.fresh, c)
		}
	}
	if b.beat == nil {
		b.beat = time.AfterFunc(phoneBeat, func() { s.phoneHand(name, b, false) })
	}
}

// phoneHand: báo bot các mã mới. end = chốt danh sách.
func (s *station) phoneHand(name string, b *phoneBatch, end bool) {
	s.phoneMu.Lock()
	n := inproto.Notice{Kind: inproto.NoticeList, Text: name, Code: strings.Join(b.fresh, " "), Miss: b.miss, Batch: b.id, More: !end}
	b.fresh, b.miss, b.beat = nil, 0, nil
	all := len(b.seen)
	if end {
		n.Send, n.Idle = int(b.pace.send.Milliseconds()), int(b.pace.idle.Milliseconds())
	}
	if end && s.phoneBatch[name] == b {
		delete(s.phoneBatch, name)
	}
	s.phoneMu.Unlock()
	if !end && n.Code == "" && n.Miss == 0 {
		return
	}
	if end {
		s.phoneNote(kGood, fmt.Sprintf("Đã gửi đủ %d mã cho bot", all), "Bấm nút in ở Telegram")
	}
	if err := s.box.put(n, time.Now()); err != nil {
		s.log(kBad, "Không lưu được tin báo", err.Error())
	}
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
				s.linked()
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
