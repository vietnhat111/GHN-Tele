package main

import (
	"errors"
	"fmt"
	"image"
	"sync"
	"sync/atomic"
	"time"

	"ghn-tele/inproto"
	"ghn-tele/stationpkg"
	"ghn-tele/winkit"
)

const version = "1.26.0"

const (
	msgUpgrading = "trạm in đang lên bản mới, khoảng 1 phút nữa in lại"
	msgNoPaper   = "máy in hết giấy"
	msgNoPrinter = "chưa chọn máy in tem ở máy đó"
	restartDelay = time.Second // để câu trả lời kịp về tới bot
)

// errQueued: đã vào hàng đợi của Windows nhưng chưa biết giấy ra chưa.
var errQueued = errors.New("lệnh in còn nằm trong hàng đợi")

// errPartial: dữ liệu đã vào máy in một phần.
var errPartial = errors.New("máy in mới nhận một phần")

// machine: phần chạm vào Windows — thay bằng bản giả khi test.
type machine interface {
	PC() string
	Printers() ([]winkit.Printer, error)
	Trouble(printer string) string // "" = sẵn sàng
	Print(printer, title string, img image.Image, t inproto.Tune) error
	Raw(printer, title string, data []byte) error // dữ liệu driver làm sẵn
	Driver(printer string) string
	Probe(printer string) *inproto.DriverInfo
	Mode(printer string) ([]byte, inproto.Area, error)     // cài đặt in, khổ giấy
	PackDriver(printer string) (file string, err error)    // nén bộ driver ra tệp tạm
	Control(printer string, job uint32, cmd uintptr) error // dừng, chạy tiếp, xoá 1 lệnh trong hàng đợi Windows
	Save(settings) error
	SaveNotices([]inproto.Notice) error
	Who() string                          // tài khoản Windows đang dùng
	Install(exe []byte, ver string) error // chạy thử bản mới rồi thế chỗ; lỗi thì bản cũ còn nguyên
}

type settings struct {
	Printer string `json:"printer"`
	Code    string `json:"-"` // mã ghép nối, lưu mã hoá riêng
	PIN     string `json:"-"` // khoá đổi cài đặt, chủ app đặt từ bot; lưu mã hoá riêng
	Paired  bool   `json:"paired"`
	Opened  bool   `json:"opened"`        // đã mở tường lửa
	Day     string `json:"day,omitempty"` // đếm tem trong ngày
	Count   int    `json:"count,omitempty"`
	Direct  int    `json:"direct,omitempty"` // trong đó in thẳng từ máy này
	Roll    roll   `json:"roll,omitempty"`
	Phone   bool   `json:"phone,omitempty"` // nhận in từ điện thoại qua Bluetooth
	Held    bool   `json:"held,omitempty"`  // cả máy đang tạm dừng
}

// station: nhận lệnh từ bot, in lần lượt từng tem.
type station struct {
	m   machine
	srv inproto.Server
	log func(k kind, title, note string)

	box *inbox // tin báo chủ app

	rawMu sync.Mutex // giữ raw
	raw   inproto.RawJoin

	saveMu  sync.Mutex // ghi đĩa lần lượt (giữ unsaved); luôn khoá trước mu
	unsaved bool       // lần ghi trước hỏng: lần sau phải ghi dù không đổi gì
	mu      sync.Mutex // giữ st, chỉ trong chốc lát: cửa sổ vẽ lại cũng cần
	st      settings
	printMu sync.Mutex // máy in làm từng việc
	leaving bool       // đã thế bản mới, chờ khởi động lại (giữ printMu)
	badVer  string     // bản mới chạy không nổi ở máy này → không thử lại (giữ printMu)

	tuneMu sync.Mutex // giữ tn; không khoá gì khác trong lúc giữ
	tn     tuneState  // chỉnh tem: bản bot đang lưu, thay đổi vừa bấm ở đây

	eye  paperEye // vừa hết giấy hay còn
	desk desk     // hàng đợi in của bot, việc người dùng vừa bấm

	batch batch // danh sách từ máy kho đang in (giữ printMu)
	share share // bộ driver đang gửi cho máy kho

	phoneMu    sync.Mutex // giữ phoneSaid, phoneLast, phoneBatch
	phoneBatch map[string]*phoneBatch
	phoneLast  []string
	phoneSaid  map[string]time.Time

	spoolFails atomic.Int32 // số lần liên tiếp không đọc được hàng đợi in

	pubKey  string // khoá công khai phát hành (test thay được)
	linked  func() // vừa có điện thoại nối vào
	fresh   func() // vẽ lại cửa sổ
	restart func() // mở bản mới, đóng bản này (main_windows.go)
}

func newStation(m machine, st settings, log func(k kind, title, note string)) *station {
	s := &station{m: m, st: st, log: log, pubKey: stationpkg.PubKey, restart: func() {}, linked: func() {}, fresh: func() {}}
	s.box = newInbox(nil, m.SaveNotices)
	s.box.more = s.waiting
	s.desk.held, s.desk.heldBy = st.Held, holdHere // heldAt rỗng: dừng từ lần chạy trước
	s.srv.Handle = s.handle
	s.srv.SetKey(inproto.NewKey(st.Code))
	return s
}

func (s *station) get() settings { s.mu.Lock(); defer s.mu.Unlock(); return s.st }

// edit: đổi cài đặt rồi ghi đĩa. Ghi ngoài mu: đĩa chậm không làm cửa sổ và bot phải đợi. Không đổi gì thì khỏi ghi.
func (s *station) edit(f func(*settings)) error {
	s.saveMu.Lock()
	defer s.saveMu.Unlock()
	s.mu.Lock()
	old := s.st
	f(&s.st)
	st := s.st
	s.mu.Unlock()
	if st == old && !s.unsaved {
		return nil
	}
	err := s.m.Save(st)
	s.unsaved = err != nil
	return err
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
		if err := s.edit(func(c *settings) { c.Paired = true }); err != nil {
			s.log(kBad, "Không lưu được cài đặt", err.Error())
		}
		s.log(kGood, "Đã ghép nối với bot", "")
	}
	if s.desk.went(q.Go) {
		s.hold(false, "")
	}
	r := inproto.Reply{PC: s.m.PC(), Printer: st.Printer, Ver: version, Locked: st.PIN != "", Held: s.desk.holding()}
	if (q.Op == inproto.OpPrint || q.Op == inproto.OpRaw) && s.desk.refuse(time.Now()) {
		r.Msg = msgHeld
		return r
	}
	switch q.Op {
	case inproto.OpHello:
		r.Msg, r.Driver = s.trouble(st.Printer), s.m.Driver(st.Printer)
		r.OK, r.Phone = r.Msg == "", s.phoneNews()
	case inproto.OpRaw:
		s.printRaw(&r, q)
	case inproto.OpMode:
		if st.Printer == "" {
			r.Msg = msgNoPrinter
			break
		}
		mode, paper, err := s.m.Mode(st.Printer)
		if err != nil {
			r.Msg = err.Error()
			break
		}
		r.OK, r.Mode, r.Probe = true, mode, &inproto.DriverInfo{Set: paper}
	case inproto.OpFile:
		s.sendDriver(&r, q)
	case inproto.OpDriver:
		s.probe(&r)
	case inproto.OpRoll:
		s.setRoll(&r, q)
	case inproto.OpTest:
		s.print(&r, testTitle, testLabel(), q.Tune)
	case inproto.OpPrint:
		img, err := decode(q.PNG)
		if err != nil {
			r.Msg = err.Error()
			break
		}
		s.print(&r, temPrefix+q.Label, img, q.Tune)
	case inproto.OpWait:
		s.tuneHear(q.Tune, q.Knob)
		r.OK, r.Notices = true, s.box.take(q.Ack, noticeWait)
		r.Cmds = s.desk.pop(time.Now())
		if c, ok := s.tunePop(); ok {
			r.Cmds = append(r.Cmds, c)
		}
	case inproto.OpBoard:
		s.setBoard(&r, q.Board, q.Go)
	case inproto.OpLock:
		r.Msg = s.setPIN(q.PIN)
		r.OK, r.Locked = r.Msg == "", s.get().PIN != ""
	case inproto.OpNew:
		if err := s.upgrade(stationpkg.Pack{Version: q.Ver, Sig: q.Sig, Gz: q.Gz}); err != nil {
			r.Msg = err.Error()
			s.log(kWarn, "Chưa lên được bản "+clean(q.Ver), err.Error())
		} else {
			r.OK = true
			s.log(kInfo, "Đang chuyển sang bản "+q.Ver, "")
			s.box.nudge() // bot đang đợi tin thì trả lời luôn, khỏi giữ chân lúc đổi bản
			time.AfterFunc(restartDelay, s.restart)
		}
	default:
		r.Msg = "trạm in bản cũ, chưa hiểu lệnh này"
	}
	return r
}

func (s *station) trouble(printer string) string {
	if printer == "" {
		return msgNoPrinter
	}
	why := s.m.Trouble(printer)
	s.paper(func(e *paperEye) { e.printer = signOf(why) })
	return why
}

// probe: khám driver. Giữ printMu để bot không in xen vào lúc đang hỏi máy in.
func (s *station) probe(r *inproto.Reply) {
	if r.Printer == "" {
		r.Msg = msgNoPrinter
		return
	}
	s.printMu.Lock()
	defer s.printMu.Unlock()
	r.Probe = s.m.Probe(r.Printer)
	r.OK = true
}

const rawTitle = "In từ máy kho"

// printRaw: gom đủ khúc rồi đẩy ra máy in. Queued khi !OK = máy in có thể đã nhận dữ liệu.
func (s *station) printRaw(r *inproto.Reply, q inproto.Request) {
	s.rawMu.Lock()
	data, done, err := s.raw.Add(q.Job, q.Part, q.Last, q.Gz)
	s.rawMu.Unlock()
	if err != nil {
		r.Msg = err.Error()
		return
	}
	if !done {
		r.OK = true
		return
	}
	s.rawOut(r, data, rawTitle, true)
}

// rawOut: đẩy dữ liệu tem làm sẵn ra máy in. list = tính vào danh sách máy kho đang in.
func (s *station) rawOut(r *inproto.Reply, data []byte, title string, list bool) {
	s.printMu.Lock()
	defer s.printMu.Unlock()
	if s.leaving {
		r.Msg = msgUpgrading
		return
	}
	if r.Msg = s.trouble(r.Printer); r.Msg != "" {
		return
	}
	var tem inproto.LabelCount
	_, _ = tem.Write(data)
	n, sure, _ := tem.Done()
	n = max(n, 1)
	s.warnShort(n, sure)
	doc := title
	if list && sure { // để cửa sổ biết lệnh này mấy tem
		doc = fmt.Sprintf("%s %d tem", title, n)
	}
	done := func() {
		if list {
			s.batch.add(n, sure, time.Now())
		}
	}
	switch err := s.m.Raw(r.Printer, doc, data); {
	case errors.Is(err, errQueued):
		r.OK, r.Queued = true, true
		s.used(n, !sure, true, false)
		done()
		s.log(kGood, title, "Đã chuyển ra máy in")
	case err != nil:
		r.Msg, r.Queued = err.Error(), errors.Is(err, errPartial)
		s.log(kBad, title, upperFirst(err.Error()))
	default:
		r.OK = true
		s.used(n, !sure, true, false)
		done()
		s.log(kGood, title, "Đã in xong")
		s.paperOK()
	}
}

// count: 1 tem của bot vừa ra (trang thử tốn giấy nhưng không tính vào số tem hôm nay).
func (s *station) count(title string) { s.used(1, false, title != testTitle, false) }

// upgrade: đợi in xong tem đang dở, kiểm chữ ký, thế bản mới.
func (s *station) upgrade(p stationpkg.Pack) error {
	s.printMu.Lock()
	defer s.printMu.Unlock()
	if s.leaving {
		return errors.New(msgUpgrading)
	}
	exe, err := stationpkg.Open(p, s.pubKey)
	if err != nil {
		return err
	}
	if !stationpkg.Newer(p.Version, version) { // có chữ ký thật cũng không cho lùi bản
		return fmt.Errorf("đang chạy %s, không cần bản %s", version, p.Version)
	}
	if p.Version == s.badVer {
		return fmt.Errorf("bản %s không chạy được ở máy này", p.Version)
	}
	if err := s.m.Install(exe, p.Version); err != nil {
		return err
	}
	s.leaving, s.badVer = true, p.Version // mở lại được thì tiến trình này đã thoát; còn sống = bản mới hỏng
	return nil
}

// stay: bản mới không chạy được, tiếp tục bằng bản này.
func (s *station) stay() {
	s.printMu.Lock()
	s.leaving = false
	s.printMu.Unlock()
}

// clean: số bản do máy khác gửi — không cho chữ lạ ra màn hình.
func clean(s string) string {
	if !stationpkg.Newer(s, "0.0.0") {
		return "(số lạ)"
	}
	return s
}

func (s *station) print(r *inproto.Reply, title string, img image.Image, t inproto.Tune) {
	s.printMu.Lock()
	defer s.printMu.Unlock()
	if s.leaving {
		r.Msg = msgUpgrading
		return
	}
	name := title
	if title == testTitle {
		name = "Trang thử"
	}
	if bad := s.trouble(r.Printer); bad != "" { // máy in tắt thì không nhét vào hàng đợi, khỏi tự in lúc bật lại
		r.Msg = bad
		s.log(kBad, name, upperFirst(bad))
		return
	}
	switch err := s.m.Print(r.Printer, title, img, t); {
	case errors.Is(err, errQueued):
		r.OK, r.Queued = true, true
		s.count(title)
		s.log(kGood, name, "Đã gửi, máy in chưa báo xong")
	case err != nil:
		r.Msg = err.Error()
		s.log(kBad, name, upperFirst(err.Error()))
	default:
		r.OK = true
		s.count(title)
		s.log(kGood, name, "Đã in")
		s.paperOK()
	}
}

// handleLocalTest: in thử ở máy này, theo cài đặt chỉnh tem đang dùng (chưa nghe bot thì in như gốc).
func (s *station) handleLocalTest() inproto.Reply {
	r := inproto.Reply{Printer: s.get().Printer}
	t, _, _ := s.tuneNow()
	s.print(&r, testTitle, testLabel(), t)
	return r
}
