package main

// 🖥 In từ phần mềm trên máy kho (2.91.0): máy in ảo «Tem GHN» gửi dữ liệu driver vào 127.0.0.1:47881, bot mã hoá
// rồi chuyển sang trạm in, trạm đẩy nguyên vẹn ra máy in. Chỉ nghe ở chính máy này. Dữ liệu có thông tin khách:
// chỉ nằm trong bộ nhớ, không ghi ra đĩa. Trạm in chưa sẵn sàng thì giữ lại, tự in khi có lại.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"ghn-tele/inproto"
	"ghn-tele/stationpkg"
	"ghn-tele/winkit"
)

const (
	rawMinVer   = "1.8.0"
	rawIdle     = 2 * time.Minute // phần mềm ngừng gửi lâu quá thì bỏ
	rawRetry    = 15 * time.Second
	rawFarRetry = time.Minute      // không thấy trạm in: mỗi lần thử là dò cả mạng → thưa hơn
	rawHeldWait = 2 * time.Second  // đang tạm dừng: xem lại có ai bấm In tiếp chưa
	rawKeep     = 30 * time.Minute // kẹt lâu hơn thì bỏ
	rawQueueMax = 1000
	rawBytesMax = 256 << 20        // sau khi nén
	rawLast     = 10 * time.Minute // đợi trạm in đẩy hết lệnh dài ra máy in
	rawPrefix   = "raw:"
	rawAll      = "bo"
)

var (
	errRawGone = errors.New("lệnh in vừa bị huỷ")
	rawAddr    = "127.0.0.1:" + inproto.RawPort
)

// rawFar: không nói chuyện được với trạm in (khác với máy in hết giấy).
type rawFar struct{ error }

type rawJob struct {
	id    int64  // do hàng đợi cấp; giờ nhận có thể trùng nhau
	gz    []byte // đã nén
	size  int    // trước khi nén
	tem   int    // số tem; 0 = không đếm được
	at    time.Time
	again bool // in lại một đoạn: không nhớ thành danh sách mới
}

type rawQueue struct {
	mu    sync.Mutex
	jobs  []rawJob
	bytes int
	last  int64
	busy  int64     // lệnh đang gửi sang trạm in: không huỷ được nữa
	why   string    // vì sao lệnh đầu hàng phải đợi
	stuck time.Time // kẹt từ lúc nào; zero = đang chạy tốt (và chưa báo chủ app)
	wake  chan struct{}

	stat inproto.RawState // Done, Unsure, Tem

	taking int  // số kết nối đang nhận dở
	closed bool // sắp cập nhật bot: không nhận thêm, Windows giữ lệnh
	update bool // có bản cập nhật đang đợi in xong
	ln     net.Listener
}

func newRawQueue() *rawQueue { return &rawQueue{wake: make(chan struct{}, 1)} }

var rawQ = newRawQueue()

func (q *rawQueue) push(j rawJob) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.jobs) >= rawQueueMax || len(q.jobs) > 0 && q.bytes+len(j.gz) > rawBytesMax {
		return false
	}
	q.last++
	j.id = q.last
	q.jobs, q.bytes = append(q.jobs, j), q.bytes+len(j.gz)
	select {
	case q.wake <- struct{}{}:
	default:
	}
	return true
}

func (q *rawQueue) first() (rawJob, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.jobs) == 0 {
		return rawJob{}, false
	}
	return q.jobs[0], true
}

// state: cho tiện ích máy in xem lệnh thử đi tới đâu.
func (q *rawQueue) state() inproto.RawState {
	q.mu.Lock()
	defer q.mu.Unlock()
	s := q.stat
	s.Waiting, s.Why = len(q.jobs)+q.taking, q.why
	return s
}

func (q *rawQueue) tally(tem int, sure bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.stat.Tem = tem; sure {
		q.stat.Done++
	} else {
		q.stat.Unsure++
	}
}

func (q *rawQueue) empty() bool {
	_, ok := q.first()
	return !ok
}

// drop: bỏ các lệnh mà gone trả true (đang giữ mu).
func (q *rawQueue) drop(gone func(rawJob) bool) (n int) {
	var keep []rawJob
	for _, j := range q.jobs {
		if gone(j) {
			q.bytes -= len(j.gz)
			n++
		} else {
			keep = append(keep, j)
		}
	}
	if q.jobs = keep; len(keep) == 0 {
		q.stuck, q.why = time.Time{}, ""
		q.nudge()
	}
	return n
}

// nudge: hết việc mà có bản cập nhật đang đợi → gọi vòng theo dõi cài luôn (đang giữ mu).
func (q *rawQueue) nudge() {
	if q.update && len(q.jobs) == 0 && q.taking == 0 {
		wakeWatch()
	}
}

// start: sắp gửi j. false = vừa bị huỷ, đừng in.
func (q *rawQueue) start(j rawJob) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.jobs) == 0 || q.jobs[0].id != j.id {
		return false
	}
	q.busy = j.id
	return true
}

// done: lệnh j đã xong hoặc phải bỏ. Trả true nếu trước đó đang kẹt.
func (q *rawQueue) done(j rawJob) (wasStuck bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	wasStuck = !q.stuck.IsZero()
	q.busy, q.stuck, q.why = 0, time.Time{}, ""
	q.drop(func(x rawJob) bool { return x.id == j.id })
	return wasStuck
}

// block: chưa in được, giữ lại. gone = số lệnh chờ quá lâu nên bỏ; tell = lần kẹt này chưa báo.
func (q *rawQueue) block(why string, now time.Time) (gone int, tell bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.busy = 0; len(q.jobs) == 0 { // vừa bị huỷ hết
		return 0, false
	}
	if tell = q.stuck.IsZero(); tell {
		q.stuck = now
	}
	q.why = why
	gone = q.drop(func(j rawJob) bool { return q.left(j, now) < 0 })
	return gone, tell
}

// left: còn giữ lệnh này bao lâu. Tính từ lúc kẹt, không tính lúc xếp hàng chờ in (đang giữ mu).
func (q *rawQueue) left(j rawJob, now time.Time) time.Duration {
	from := q.stuck
	if j.at.After(from) {
		from = j.at
	}
	return rawKeep - now.Sub(from)
}

// crashed: lỗi lạ giữa lúc gửi → bỏ lệnh đó, khỏi in đi in lại.
func (q *rawQueue) crashed() bool {
	j, ok := q.first()
	q.mu.Lock()
	busy := ok && q.busy == j.id
	q.mu.Unlock()
	if busy {
		q.done(j)
	}
	return busy
}

// cancel: huỷ 1 lệnh (id) hoặc tất cả (0). left = lệnh đang gửi, không huỷ kịp.
func (q *rawQueue) cancel(id int64) (n int, left bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	n = q.drop(func(j rawJob) bool {
		if id != 0 && j.id != id {
			return false
		}
		left = left || j.id == q.busy
		return j.id != q.busy
	})
	return n, left
}

// listen: cổng mới mở. false = đang tạm đóng.
func (q *rawQueue) listen(ln net.Listener) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	if !q.closed {
		q.ln = ln
	}
	return !q.closed
}

// enter / leave: bắt đầu / xong nhận 1 kết nối.
func (q *rawQueue) enter() bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	if !q.closed {
		q.taking++
	}
	return !q.closed
}

func (q *rawQueue) leave() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.taking--
	q.nudge()
}

// pause: trước khi cập nhật bot. Không còn lệnh nào thì đóng cổng, trả true. Còn thì giữ nguyên, trả số lệnh.
func (q *rawQueue) pause() (ok bool, n int, first bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if n = len(q.jobs) + q.taking; n > 0 {
		first, q.update = !q.update, true
		return false, n, first
	}
	q.closed, q.update = true, false
	if q.ln != nil {
		q.ln.Close()
	}
	return true, 0, false
}

// shut: bot đang tắt → đóng cổng ngay, lệnh mới nằm lại hàng đợi của Windows.
func (q *rawQueue) shut() {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed = true; q.ln != nil {
		q.ln.Close()
	}
}

func (q *rawQueue) resume() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.closed = false
}

// rawReadyToUpdate: cập nhật bot được chưa. Lệnh đang chờ chỉ nằm trong bộ nhớ nên phải in xong đã.
func rawReadyToUpdate() bool {
	ok, n, first := rawQ.pause()
	if first {
		logf("[update] Đợi in xong %d lệnh từ máy kho", n)
		rawTell(fmt.Sprintf("⏳ Còn %d lệnh in từ máy kho, em in xong mới cập nhật. Muốn cập nhật ngay thì bỏ các lệnh đó.", n),
			kb([]btn{{"🗑 Bỏ, không in nữa", rawPrefix + rawAll}}))
	}
	return ok
}

type rawView struct {
	ID   int64
	At   time.Time
	Size int
	Tem  int
	Left time.Duration // còn giữ bao lâu; 0 = đang tới lượt, không kẹt
	Busy bool
}

func (q *rawQueue) view(now time.Time) (l []rawView, why string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, j := range q.jobs {
		v := rawView{ID: j.id, At: j.at, Size: j.size, Tem: j.tem, Busy: j.id == q.busy}
		if !q.stuck.IsZero() {
			v.Left = max(q.left(j, now), time.Second)
		}
		l = append(l, v)
	}
	return l, q.why
}

const rawShow = 10 // hàng dài thì chỉ kể bấy nhiêu, khỏi vượt cỡ tin Telegram

// rawQueueText: danh sách lệnh đang chờ.
func rawQueueText(l []rawView, why string, now time.Time) string {
	if len(l) == 0 {
		return "👌 Không có lệnh in nào từ máy kho đang chờ."
	}
	lines := []string{fmt.Sprintf("🖥 <b>%d lệnh in từ máy kho đang chờ</b>", len(l))}
	for i, v := range l[:min(len(l), rawShow)] {
		state := "chờ tới lượt"
		if v.Left > 0 {
			state = fmt.Sprintf("tự bỏ sau %d phút", int(math.Ceil(v.Left.Minutes())))
		}
		if v.Busy {
			state = "đang gửi sang trạm in"
		}
		size := fmt.Sprintf("%d KB", (v.Size+1023)/1024)
		if v.Tem > 0 {
			size = fmt.Sprintf("%d tem", v.Tem)
		}
		lines = append(lines, fmt.Sprintf("%d. gửi lúc %s · %s · %s", i+1, v.At.Format("15:04:05"), size, state))
	}
	if n := len(l) - rawShow; n > 0 {
		lines = append(lines, fmt.Sprintf("… và %d lệnh nữa", n))
	}
	if why != "" {
		lines = append(lines, "Lý do chờ: "+esc(why))
	}
	return strings.Join(lines, "\n")
}

func rawQueueKeys(l []rawView) map[string]interface{} {
	var rows [][]btn
	for i, v := range l[:min(len(l), rawShow)] {
		if !v.Busy {
			rows = append(rows, []btn{{fmt.Sprintf("🗑 Huỷ lệnh %d", i+1), rawPrefix + strconv.FormatInt(v.ID, 10)}})
		}
	}
	if len(rows) > 1 {
		rows = append(rows, []btn{{"🗑 Huỷ hết", rawPrefix + rawAll}})
	}
	if len(rows) == 0 {
		return nil
	}
	return kb(rows...)
}

// rawCancelText: kết quả huỷ.
func rawCancelText(n int, left bool) string {
	switch {
	case left && n == 0:
		return "Lệnh này đang gửi sang trạm in, không huỷ kịp."
	case left:
		return fmt.Sprintf("Đã huỷ %d lệnh in. Còn 1 lệnh đang gửi sang trạm in, không huỷ kịp.", n)
	case n == 0:
		return "Không còn lệnh nào đang chờ."
	}
	return fmt.Sprintf("Đã huỷ %d lệnh in.", n)
}

// rawCancel: huỷ theo ý chủ app, ghi sổ, trả câu trả lời.
func rawCancel(id int64) string {
	n, left := rawQ.cancel(id)
	khoLog(khoRun{Lost: n}, time.Now())
	return rawCancelText(n, left)
}

// rawCommand: /in cho [bo]. Chat riêng thì kèm nút huỷ từng lệnh (tự gửi, trả "").
func rawCommand(args []string, private bool, now time.Time) string {
	if len(args) > 0 {
		if w := foldVi(args[0]); w != rawAll && w != "huy" {
			return "Cách dùng: /in cho (xem) · /in cho bo (huỷ hết)"
		}
		return "🗑 " + rawCancel(0)
	}
	l, why := rawQ.view(time.Now())
	text, keys := rawQueueText(l, why, now), rawQueueKeys(l)
	if keys == nil {
		return text
	}
	if !private {
		return text + "\nHuỷ hết: /in cho bo"
	}
	rawTell(text, keys)
	return ""
}

// rawListen: nghe máy in ảo. Cổng bận (bản cũ chưa thoát hẳn), đang tạm đóng hoặc hỏng giữa chừng thì mở lại.
func rawListen(stop <-chan struct{}) {
	bgGo("hàng đợi in máy kho", func() { rawWork(stop) })
	go func() { <-stop; rawQ.shut() }()
	said := false
	for {
		err := rawAccept()
		if err != nil && !said {
			said = true
			logf("[in] Cổng in từ máy kho: %v", err)
		}
		select {
		case <-stop:
			return
		case <-time.After(rawReopen):
		}
	}
}

const rawReopen = 3 * time.Second

// rawAccept: nhận lần lượt từng kết nối để tem ra đúng thứ tự bấm in.
func rawAccept() error {
	ln, err := net.Listen("tcp4", rawAddr)
	if err != nil {
		return err
	}
	defer ln.Close()
	if !rawQ.listen(ln) {
		return nil
	}
	for {
		c, err := ln.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return nil
			}
			return err
		}
		if !rawQ.enter() {
			c.Close()
			return nil
		}
		safeRun("nhận lệnh in máy kho", func() {
			defer rawQ.leave()
			rawServe(c, time.Now())
		})
	}
}

// rawServe: 1 kết nối = 1 lệnh in của Windows; hoặc câu hỏi của tiện ích cài máy in (trả lời ở nền).
func rawServe(c net.Conn, now time.Time) {
	job, ask, err := rawTake(c)
	if ask != "" {
		safeGo("trả lời tiện ích máy in", func() {
			defer c.Close()
			switch ask {
			case inproto.RawWant:
				rawGiveDriver(loadCfg(), c)
			case inproto.RawLog:
				rawTakeReport(loadCfg(), c, time.Now())
			case inproto.RawStat:
				_ = json.NewEncoder(c).Encode(rawQ.state())
			default:
				_ = json.NewEncoder(c).Encode(rawInfo(loadCfg()))
			}
		})
		return
	}
	c.Close()
	switch {
	case errors.Is(err, inproto.ErrRawBig):
		rawTell("⚠️ Lệnh in từ máy kho lớn quá nên em bỏ. Anh chia danh sách ra in từng phần.", nil)
		return
	case err != nil:
		logf("[in] Lệnh in máy kho bị đứt: %v", err) // thiếu dữ liệu thì không in tem dở dang
		return
	case job.size == 0:
		return
	}
	job.at = now
	for !rawQ.push(job) { // đầy: chưa nhận lệnh kế, Windows giữ hộ; không bỏ lệnh nào
		time.Sleep(time.Second)
	}
}

// rawTake: đọc hết 1 lệnh in, nén luôn trong lúc đọc. ask = câu hỏi của tiện ích, không phải lệnh in.
func rawTake(c net.Conn) (job rawJob, ask string, err error) {
	var pack inproto.RawPack
	var count inproto.LabelCount
	var head []byte
	var bad error
	chunk := make([]byte, 64<<10)
	for {
		_ = c.SetReadDeadline(time.Now().Add(rawIdle))
		n, err := c.Read(chunk)
		if len(head) <= len(inproto.RawStat) { // câu dài nhất
			head = append(head, chunk[:min(n, len(inproto.RawStat)+1)]...)
			if s := string(head); s == inproto.RawAsk || s == inproto.RawWant || s == inproto.RawStat || s == inproto.RawLog {
				return job, s, nil
			}
		}
		if n > 0 && bad == nil { // lớn quá vẫn đọc cho hết: đóng ngang thì Windows gửi lại mãi
			_, bad = pack.Write(chunk[:n])
			_, _ = count.Write(chunk[:n])
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return job, "", err
		}
	}
	if bad != nil || pack.Size == 0 {
		return job, "", bad
	}
	job.size = pack.Size
	job.gz, err = pack.Done()
	tem, ok, why := count.Done()
	if job.tem = tem; !ok {
		logf("[in] Lệnh in máy kho %d KB: không đếm được tem (%s)", pack.Size/1024, why)
	}
	return job, "", err
}

func rawInfo(cfg Config) inproto.RawInfo {
	if cfg.StationKey == "" {
		return inproto.RawInfo{Msg: "Bot chưa ghép nối với trạm in. Nhắn bot: /in tram MÃ"}
	}
	addr, key, r, err := stationOpen(cfg)
	if err != nil {
		return inproto.RawInfo{Msg: upFirst(err.Error())}
	}
	if stationpkg.Newer(rawMinVer, r.Ver) || r.Ver == "" {
		return inproto.RawInfo{Msg: "Trạm in đang là bản cũ, đợi nó lên bản " + rawMinVer + " rồi chạy lại."}
	}
	info := inproto.RawInfo{OK: true, Stat: true, Log: true, PC: r.PC, Driver: r.Driver, Msg: r.Msg}
	if info.Drv = !stationpkg.Newer(fileMinVer, r.Ver); !info.Drv {
		stationUpgradeSoon(cfg, addr, key, r.Ver)
		info.DrvMsg = "Trạm in đang tự lên bản mới, khoảng 1 phút nữa mới gửi được driver."
	}
	if !stationpkg.Newer(modeMinVer, r.Ver) {
		if m, err := stationCall(addr, key, inproto.Request{Op: inproto.OpMode}, stationPrintWait); err == nil && m.OK && m.Probe != nil {
			info.Mode, info.Paper = m.Mode, m.Probe.Set
		}
	}
	return info
}

func upFirst(s string) string { return winkit.UpFirst(s) }

// rawWork: in lần lượt đúng thứ tự gửi, luồng riêng.
func rawWork(stop <-chan struct{}) {
	for {
		wait, wake := rawRetry, rawQ.wake
		if !safeRun("in từ máy kho", func() {
			if wait = rawIdleWait; !rawQ.empty() {
				wait = rawStep(loadCfg(), time.Now())
			}
		}) && rawQ.crashed() {
			khoLog(khoRun{Unsure: 1}, time.Now())
			rawTell("⚠️ Một lệnh in từ máy kho bị lỗi giữa chừng. Anh nhìn giấy, thiếu tem nào thì in lại tem đó.", nil)
			continue
		}
		if wait == 0 {
			continue
		}
		var timer <-chan time.Time
		if wait != rawIdleWait { // đang kẹt: đợi đúng nhịp, lệnh mới tới không làm thử dồn dập
			timer, wake = time.After(wait), nil
		}
		select {
		case <-stop:
			return
		case <-wake:
		case <-timer:
		}
	}
}

const rawIdleWait = time.Duration(-1) // hết việc: ngủ tới khi có lệnh mới

// rawStep: thử in lệnh đầu hàng. 0 = làm tiếp ngay.
func rawStep(cfg Config, now time.Time) time.Duration {
	j, ok := rawQ.first()
	if !ok {
		return rawIdleWait
	}
	if who, held := qHeldNow(); held { // có người bấm Tạm dừng: đợi, quá 30 phút vẫn bỏ như lúc kẹt
		if gone, _ := rawQ.block(who+" bấm tạm dừng", now); gone > 0 {
			khoLog(khoRun{Lost: gone}, time.Now())
			rawTell(fmt.Sprintf("🗑 Em bỏ %d lệnh in từ máy kho vì tạm dừng quá 30 phút.", gone), nil)
		}
		return rawHeldWait
	}
	sent, err := rawSend(cfg, j)
	switch {
	case errors.Is(err, errRawGone):
	case err == nil:
		logf("[in] Đã chuyển lệnh in máy kho sang trạm in (%d KB)", j.size/1024)
		stuck := rawQ.done(j)
		rawQ.tally(j.tem, true)
		rawKept.add(j, time.Now())
		khoLog(khoSent(j.tem), time.Now())
		if stuck {
			rawTell("✅ Trạm in chạy lại, em đã in tiếp lệnh từ máy kho.", nil)
		}
	case sent: // có thể đã ra giấy → không tự in lại
		rawQ.done(j)
		rawQ.tally(j.tem, false)
		rawKept.add(j, time.Now()) // để anh in lại đoạn còn thiếu
		khoLog(khoRun{Unsure: 1}, time.Now())
		logf("[in] Lệnh in máy kho: %v", err)
		rawTell("⚠️ Lệnh in từ máy kho: "+esc(err.Error())+". Anh nhìn giấy, thiếu đoạn nào thì in lại: /in doan", nil)
	default:
		gone, tell := rawQ.block(err.Error(), now)
		if gone > 0 {
			khoLog(khoRun{Lost: gone}, time.Now())
			rawTell(fmt.Sprintf("🗑 Em bỏ %d lệnh in từ máy kho vì chờ quá 30 phút chưa in được: %s", gone, esc(err.Error())), nil)
		} else if tell {
			logf("[in] Lệnh in máy kho phải đợi: %v", err)
			rawTell("⏳ Có lệnh in từ máy kho nhưng chưa in được: "+esc(err.Error())+".\nEm giữ lại, có máy in là tự in (tối đa 30 phút). Xem hàng chờ: /in cho",
				kb([]btn{{"🗑 Bỏ, không in nữa", rawPrefix + rawAll}}))
		}
		if errors.As(err, new(rawFar)) {
			return rawFarRetry
		}
		return rawRetry
	}
	return 0
}

// rawSend: chuyển 1 lệnh. sent = máy in có thể đã nhận dữ liệu.
func rawSend(cfg Config, j rawJob) (sent bool, err error) {
	if cfg.StationKey == "" {
		return false, errors.New("chưa có trạm in")
	}
	addr, key, hello, err := stationOpen(cfg) // không giữ intemMu: in danh sách dài không chặn /in của người khác, trạm in tự xếp hàng
	if err != nil {
		return false, rawFar{err}
	}
	if stationpkg.Newer(rawMinVer, hello.Ver) || hello.Ver == "" {
		stationUpgradeSoon(cfg, addr, key, hello.Ver)
		return false, errors.New("trạm in đang là bản cũ, em đang nâng lên")
	}
	if !hello.OK {
		return false, errors.New(hello.Msg)
	}
	parts := inproto.RawParts(j.gz)
	if !rawQ.start(j) {
		return false, errRawGone
	}
	id := strconv.FormatInt(time.Now().UnixNano(), 36)
	for i, p := range parts {
		last := i == len(parts)-1
		r, err := stationCall(addr, key, inproto.Request{Op: inproto.OpRaw, Job: id, Part: i, Last: last, Gz: p}, rawLast)
		if err != nil {
			return last && errors.Is(err, inproto.ErrUnsure), err
		}
		if !r.OK {
			return r.Queued, errors.New(r.Msg)
		}
	}
	return true, nil
}

var (
	rawTellMu sync.Mutex // giữ thứ tự tin
	rawTellWG sync.WaitGroup
)

// rawTell: nhắn chủ app ở nền — Telegram chậm thì tem vẫn ra.
func rawTell(text string, keys map[string]interface{}) {
	rawTellWG.Add(1)
	safeGo("báo in máy kho", func() {
		defer rawTellWG.Done()
		rawTellMu.Lock()
		defer rawTellMu.Unlock()
		cfg := loadCfg()
		if cfg.TelegramPersonal == "" {
			return
		}
		p := tgSendParams(cfg.TelegramPersonal, 0, text, false)
		if keys != nil {
			p["reply_markup"] = keys
		}
		if err := tgCall(cfg.TelegramToken, "sendMessage", p); err != nil {
			logf("[in] Không báo được: %v", err)
		}
	})
}

func rawCallback(cfg Config, cb *tgCallback, answer func(string)) {
	if !isOwner(cfg, cb.From) {
		answer("🔒 Chỉ chủ app bấm được.")
		return
	}
	id := int64(0)
	if d := strings.TrimPrefix(cb.Data, rawPrefix); d != rawAll {
		var err error
		if id, err = strconv.ParseInt(d, 10, 64); err != nil || id <= 0 {
			answer("Nút này cũ rồi, anh gõ /in cho nha.")
			return
		}
	}
	answer(rawCancel(id))
	if l, why := rawQ.view(time.Now()); id != 0 && len(l) > 0 { // còn lệnh khác → vẽ lại danh sách
		p := map[string]interface{}{"chat_id": rawIDString(cb.Message.Chat.ID), "message_id": cb.Message.MessageID,
			"text": rawQueueText(l, why, time.Now()), "parse_mode": "HTML"}
		if keys := rawQueueKeys(l); keys != nil {
			p["reply_markup"] = keys
		}
		_ = tgCall(cfg.TelegramToken, "editMessageText", p)
		return
	}
	_ = tgCall(cfg.TelegramToken, "editMessageReplyMarkup", map[string]interface{}{
		"chat_id": rawIDString(cb.Message.Chat.ID), "message_id": cb.Message.MessageID})
}
