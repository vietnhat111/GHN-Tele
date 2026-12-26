package main

// Đọc hàng đợi in của Windows để biết người ngồi máy này in thẳng bao nhiêu tem. Chỉ đọc số trang, không đọc nội dung.

import (
	"sync"
	"syscall"
	"time"
	"unsafe"
)

var (
	pEnumJobs    = winspool.NewProc("EnumJobsW")
	pFirstChange = winspool.NewProc("FindFirstPrinterChangeNotification")
	pNextChange  = winspool.NewProc("FindNextPrinterChangeNotification")
	pCloseChange = winspool.NewProc("FindClosePrinterChangeNotification")
	pWaitSingle  = kernel32.NewProc("WaitForSingleObject")
)

const (
	changeJob  = 0xFF00 // mọi thay đổi về lệnh in
	badHandle  = ^uintptr(0)
	waitFailed = 0xFFFFFFFF
	jobsMax    = 10000

	spoolBusy  = 300 * time.Millisecond // đang có lệnh: xem dày để kịp số trang
	spoolIdle  = 2 * time.Second        // phòng khi Windows không gọi
	spoolRetry = 10 * time.Second       // không mở được máy in
	ownKeep    = time.Hour
)

type jobInfo2 struct {
	ID                                              uint32
	Printer, Machine, User, Doc, Notify, Type, Proc uintptr
	Params, Driver, DevMode, StatusText, Security   uintptr
	Status, Priority, Position, Start, Until, Pages uint32
	Size                                            uint32
	Submitted                                       [8]uint16
	Time, Printed                                   uint32
}

// ---- lệnh do chính trạm in tạo: đã đếm rồi, đừng đếm lần nữa

var ownJobs = struct {
	sync.Mutex
	at map[uint32]time.Time
}{at: map[uint32]time.Time{}}

func markOwn(id uint32) {
	now := time.Now()
	ownJobs.Lock()
	defer ownJobs.Unlock()
	for k, t := range ownJobs.at {
		if now.Sub(t) > ownKeep {
			delete(ownJobs.at, k)
		}
	}
	ownJobs.at[id] = now
}

func isOwnJob(id uint32, since time.Time) bool {
	ownJobs.Lock()
	defer ownJobs.Unlock()
	t, ok := ownJobs.at[id]
	return ok && t.After(since)
}

// listJobs: các lệnh đang nằm trong hàng đợi.
func listJobs(h uintptr) ([]spoolJob, bool) {
	var count uint32
	buf, err := query(func(b unsafe.Pointer, n uint32, need *uint32) (bool, error) {
		ok, _, e := pEnumJobs.Call(h, 0, jobsMax, 2, uintptr(b), uintptr(n), uintptr(unsafe.Pointer(need)), uintptr(unsafe.Pointer(&count)))
		return ok != 0 && (b != nil || *need == 0), e
	})
	if err != nil {
		return nil, false
	}
	return parseJobs(buf, count)
}

// parseJobs: đọc mảng JOB_INFO_2 Windows trả về.
func parseJobs(buf []uint64, count uint32) ([]spoolJob, bool) {
	if count == 0 || len(buf) == 0 {
		return nil, true
	}
	base, size := uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)*8)
	if uintptr(count)*unsafe.Sizeof(jobInfo2{}) > size {
		return nil, false
	}
	inside := func(p, need uintptr) (unsafe.Pointer, bool) { // con trỏ phải nằm trong chính vùng nhớ này
		off := p - base
		if p == 0 || off >= size || size-off < need {
			return nil, false
		}
		return unsafe.Add(unsafe.Pointer(&buf[0]), off), true
	}
	var out []spoolJob
	for _, j := range unsafe.Slice((*jobInfo2)(unsafe.Pointer(&buf[0])), count) {
		x := spoolJob{ID: j.ID, Pages: int(j.Pages), Printed: int(j.Printed), Copies: 1, Status: j.Status}
		if p, ok := inside(j.Doc, 2); ok {
			x.Doc = syscall.UTF16ToString(unsafe.Slice((*uint16)(p), (size-(j.Doc-base))/2))
		}
		if p, ok := inside(j.DevMode, offCopies+2); ok && *(*uint32)(unsafe.Add(p, offFields))&fldCopies != 0 {
			x.Copies = int(*(*int16)(unsafe.Add(p, offCopies)))
		}
		out = append(out, x)
	}
	return out, true
}

// watchSpool: theo dõi hàng đợi của máy in đang chọn, tới khi đổi máy in hoặc mất máy in.
func watchSpool(s *station, name string, pw *paperWatch, stop <-chan struct{}) {
	h, err := openPrinter(name)
	if err != nil {
		return
	}
	defer pClosePrinter.Call(h)
	bell, _, _ := pFirstChange.Call(h, changeJob, 0, 0)
	if bell != badHandle && bell != 0 {
		defer pCloseChange.Call(bell)
	} else {
		bell = 0
	}
	var w spoolWatch
	for s.get().Printer == name {
		jobs, ok := listJobs(h)
		p := paperNow(name)
		for _, j := range jobs { // có driver chỉ báo hết giấy ở lệnh in
			p.Out = p.Out || j.Status&jobPaperOut != 0
		}
		if s.get().Roll.Size > 0 {
			p.Out = p.Out || usbNoPaper(name)
		}
		s.paper(pw, p, time.Now())
		if !ok {
			s.spoolLost()
			return // dịch vụ in khởi động lại → mở lại từ đầu
		}
		s.spoolFails.Store(0)
		s.direct(w.update(jobs, time.Now(), isOwnJob))
		s.listDone(w.busy(), time.Now())
		wait := spoolIdle
		if w.busy() || bell == 0 {
			wait = spoolBusy
		}
		select {
		case <-stop:
			return
		default:
		}
		if bell == 0 {
			time.Sleep(wait)
			continue
		}
		r, _, _ := pWaitSingle.Call(bell, uintptr(wait.Milliseconds()))
		if r == 0 {
			var what uint32
			pNextChange.Call(bell, uintptr(unsafe.Pointer(&what)), 0, 0)
		} else if r == waitFailed {
			time.Sleep(wait)
		}
	}
}

// countDirect: chạy suốt đời trạm in.
func countDirect(s *station, stop <-chan struct{}) {
	pw, last := &paperWatch{}, ""
	for {
		name := s.get().Printer
		if name != last {
			pw, last = &paperWatch{}, name
		}
		if name != "" {
			watchSpool(s, name, pw, stop)
		}
		s.listDone(false, time.Now()) // không đọc được hàng đợi thì dựa vào giờ
		wait := spoolRetry
		if s.get().Printer != name {
			wait = 0
		}
		select {
		case <-stop:
			return
		case <-time.After(wait):
		}
	}
}
