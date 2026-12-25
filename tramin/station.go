package main

import (
	"errors"
	"fmt"
	"image"
	"sync"
	"time"

	"ghn-tele/inproto"
	"ghn-tele/winkit"
)

const version = "1.0.0"

// errQueued: đã vào hàng đợi của Windows nhưng chưa biết giấy ra chưa.
var errQueued = errors.New("lệnh in còn nằm trong hàng đợi")

// machine: phần chạm vào Windows — thay bằng bản giả khi test.
type machine interface {
	PC() string
	Printers() ([]winkit.Printer, error)
	Trouble(printer string) string // "" = sẵn sàng
	Print(printer, title string, img image.Image) error
	Save(settings) error
}

type settings struct {
	Printer string `json:"printer"`
	Code    string `json:"-"` // mã ghép nối, lưu mã hoá riêng
	Paired  bool   `json:"paired"`
	Opened  bool   `json:"opened"` // đã mở tường lửa
}

// station: nhận lệnh từ bot, in lần lượt từng tem.
type station struct {
	m   machine
	srv inproto.Server
	log func(string, ...interface{})

	mu      sync.Mutex // giữ st
	st      settings
	printMu sync.Mutex // máy in làm từng việc
}

func newStation(m machine, st settings, log func(string, ...interface{})) *station {
	s := &station{m: m, st: st, log: log}
	s.srv.Handle = s.handle
	s.srv.SetKey(inproto.NewKey(st.Code))
	return s
}

func (s *station) get() settings { s.mu.Lock(); defer s.mu.Unlock(); return s.st }

func (s *station) edit(f func(*settings)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	f(&s.st)
	return s.m.Save(s.st)
}

// renew: đổi mã ghép nối — bot cũ mất quyền in ngay.
func (s *station) renew() (string, error) {
	code, err := inproto.NewCode()
	if err != nil {
		return "", err
	}
	if err := s.edit(func(st *settings) { st.Code, st.Paired = code, false }); err != nil {
		return "", err
	}
	s.srv.SetKey(inproto.NewKey(code))
	return code, nil
}

func (s *station) handle(q inproto.Request) inproto.Reply {
	st := s.get()
	if !st.Paired {
		s.log("Đã ghép nối với bot.")
		if err := s.edit(func(c *settings) { c.Paired = true }); err != nil {
			s.log("Không lưu được cài đặt: %v", err)
		}
	}
	r := inproto.Reply{PC: s.m.PC(), Printer: st.Printer}
	switch q.Op {
	case inproto.OpHello:
		r.Msg = s.m.Trouble(st.Printer)
		r.OK = r.Msg == ""
	case inproto.OpTest:
		s.print(&r, "Trang thu", testLabel())
	case inproto.OpPrint:
		img, err := decode(q.PNG)
		if err != nil {
			r.Msg = err.Error()
			break
		}
		s.print(&r, "Tem "+q.Label, img)
	default:
		r.Msg = "trạm in bản cũ, chưa hiểu lệnh này"
	}
	return r
}

func (s *station) print(r *inproto.Reply, title string, img image.Image) {
	s.printMu.Lock()
	defer s.printMu.Unlock()
	if t := s.m.Trouble(r.Printer); t != "" { // máy in tắt thì không nhét vào hàng đợi, khỏi tự in lúc bật lại
		r.Msg = t
		s.log("%s: %s", title, t)
		return
	}
	switch err := s.m.Print(r.Printer, title, img); {
	case errors.Is(err, errQueued):
		r.OK, r.Queued = true, true
		s.log("%s: đã gửi, máy in chưa báo xong", title)
	case err != nil:
		r.Msg = err.Error()
		s.log("%s: %v", title, err)
	default:
		r.OK = true
		s.log("%s: đã in", title)
	}
}

func stamp(now time.Time, f string, v ...interface{}) string {
	return now.Format("15:04:05 02/01  ") + fmt.Sprintf(f, v...)
}

func stampNow() string { return stamp(time.Now(), "") }

// handleLocalTest: in thử từ bàn phím máy này.
func (s *station) handleLocalTest() inproto.Reply {
	r := inproto.Reply{Printer: s.get().Printer}
	s.print(&r, "Trang thu", testLabel())
	return r
}
