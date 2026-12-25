package main

// 🖥 In từ phần mềm trên máy kho (2.91.0): máy in ảo «Tem GHN» gửi dữ liệu driver vào 127.0.0.1:47881, bot mã hoá
// rồi chuyển sang trạm in, trạm đẩy nguyên vẹn ra máy in. Chỉ nghe ở chính máy này. Dữ liệu có thông tin khách:
// chỉ nằm trong bộ nhớ, không ghi ra đĩa. Trạm in chưa sẵn sàng thì giữ lại, tự in khi có lại.

import (
	"bytes"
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
	"unicode"
	"unicode/utf8"

	"ghn-tele/inproto"
	"ghn-tele/stationpkg"
)

const (
	rawMinVer   = "1.8.0"
	rawIdle     = 2 * time.Minute // phần mềm ngừng gửi lâu quá thì bỏ
	rawRetry    = 15 * time.Second
	rawKeep     = 30 * time.Minute // giữ lệnh chưa in được tối đa bấy lâu
	rawQueueMax = 20
	rawBytesMax = 512 << 20
	rawLast     = 3 * time.Minute // đợi trạm in đẩy hết lệnh dài ra máy in
	rawPrefix   = "raw:"
	rawAll      = "bo"
)

var errRawGone = errors.New("lệnh in vừa bị huỷ")

type rawJob struct {
	id   int64 // do hàng đợi cấp; giờ nhận có thể trùng nhau
	data []byte
	at   time.Time
}

type rawQueue struct {
	mu    sync.Mutex
	jobs  []rawJob
	bytes int
	last  int64
	busy  int64  // lệnh đang gửi sang trạm in: không huỷ được nữa
	why   string // vì sao lệnh đầu hàng phải đợi
	told  bool   // đã báo chủ app lần kẹt này
	wake  chan struct{}
}

var rawQ = &rawQueue{wake: make(chan struct{}, 1)}

func (q *rawQueue) push(j rawJob) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.jobs) >= rawQueueMax || q.bytes+len(j.data) > rawBytesMax {
		return false
	}
	q.last++
	j.id = q.last
	q.jobs, q.bytes = append(q.jobs, j), q.bytes+len(j.data)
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

// drop: bỏ các lệnh mà gone trả true (đang giữ mu).
func (q *rawQueue) drop(gone func(rawJob) bool) (n int) {
	var keep []rawJob
	for _, j := range q.jobs {
		if gone(j) {
			q.bytes -= len(j.data)
			n++
		} else {
			keep = append(keep, j)
		}
	}
	if q.jobs = keep; len(keep) == 0 {
		q.told, q.why = false, ""
	}
	return n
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

// done: gửi xong (keep = chưa in được, giữ lại chờ lần sau). Trả cờ «đã báo kẹt» trước đó.
func (q *rawQueue) done(j rawJob, keep bool, why string) (told bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.busy, told = 0, q.told
	if !keep {
		q.told, q.why = false, ""
		q.drop(func(x rawJob) bool { return x.id == j.id })
	} else if len(q.jobs) > 0 {
		q.told, q.why = true, why
	}
	return told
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

type rawView struct {
	ID   int64
	At   time.Time
	Size int
	Busy bool
}

func (q *rawQueue) view() (l []rawView, why string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, j := range q.jobs {
		l = append(l, rawView{j.id, j.at, len(j.data), j.id == q.busy})
	}
	return l, q.why
}

// rawQueueText: danh sách lệnh đang chờ.
func rawQueueText(l []rawView, why string, now time.Time) string {
	if len(l) == 0 {
		return "👌 Không có lệnh in nào từ máy kho đang chờ."
	}
	lines := []string{fmt.Sprintf("🖥 <b>%d lệnh in từ máy kho đang chờ</b>", len(l))}
	for i, v := range l {
		state := fmt.Sprintf("tự bỏ sau %d phút", max(0, int(math.Ceil((rawKeep-now.Sub(v.At)).Minutes()))))
		if v.Busy {
			state = "đang gửi sang trạm in"
		}
		lines = append(lines, fmt.Sprintf("%d. gửi lúc %s · %d KB · %s", i+1, v.At.Format("15:04:05"), (v.Size+1023)/1024, state))
	}
	if why != "" {
		lines = append(lines, "Lý do chờ: "+esc(why))
	}
	return strings.Join(lines, "\n")
}

func rawQueueKeys(l []rawView) map[string]interface{} {
	var rows [][]btn
	for i, v := range l {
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

// rawCommand: /in cho [bo]. Chat riêng thì kèm nút huỷ từng lệnh (tự gửi, trả "").
func rawCommand(args []string, private bool, now time.Time) string {
	if len(args) > 0 {
		if w := foldVi(args[0]); w != rawAll && w != "huy" {
			return "Cách dùng: /in cho (xem) · /in cho bo (huỷ hết)"
		}
		return "🗑 " + rawCancelText(rawQ.cancel(0))
	}
	l, why := rawQ.view()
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

// rawListen: nghe máy in ảo. Cổng bận (bản cũ chưa thoát hẳn) thì thử lại.
func rawListen(stop <-chan struct{}) {
	safeGo("hàng đợi in máy kho", func() { rawWork(stop) })
	said := false
	for {
		ln, err := net.Listen("tcp4", "127.0.0.1:"+inproto.RawPort)
		if err != nil {
			if !said {
				said = true
				logf("[in] Chưa mở được cổng in từ máy kho: %v", err)
			}
			select {
			case <-stop:
				return
			case <-time.After(rawRetry):
			}
			continue
		}
		go func() { <-stop; ln.Close() }()
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			safeGo("nhận lệnh in máy kho", func() { rawServe(c, time.Now()) })
		}
	}
}

// rawServe: 1 kết nối = 1 lệnh in của Windows; hoặc câu hỏi của tiện ích cài máy in.
func rawServe(c net.Conn, now time.Time) {
	defer c.Close()
	var buf bytes.Buffer
	chunk := make([]byte, 64<<10)
	for {
		_ = c.SetReadDeadline(time.Now().Add(rawIdle))
		n, err := c.Read(chunk)
		buf.Write(chunk[:n])
		if buf.Len() == len(inproto.RawAsk) && buf.String() == inproto.RawAsk {
			_ = json.NewEncoder(c).Encode(rawInfo(loadCfg()))
			return
		}
		if buf.Len() > inproto.RawMax {
			rawTell("⚠️ Lệnh in từ máy kho lớn quá nên em bỏ. Anh chia danh sách ra in từng phần.", nil)
			return
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			logf("[in] Lệnh in máy kho bị đứt: %v", err) // thiếu dữ liệu thì không in tem dở dang
			return
		}
	}
	if buf.Len() == 0 {
		return
	}
	if !rawQ.push(rawJob{data: buf.Bytes(), at: now}) {
		rawTell("⚠️ Hàng đợi in từ máy kho đầy, em không nhận thêm được lệnh vừa rồi.", nil)
	}
}

func rawInfo(cfg Config) inproto.RawInfo {
	if cfg.StationKey == "" {
		return inproto.RawInfo{Msg: "Bot chưa ghép nối với trạm in. Nhắn bot: /in tram MÃ"}
	}
	_, _, r, err := stationOpen(cfg)
	if err != nil {
		return inproto.RawInfo{Msg: upFirst(err.Error())}
	}
	if stationpkg.Newer(rawMinVer, r.Ver) || r.Ver == "" {
		return inproto.RawInfo{Msg: "Trạm in đang là bản cũ, đợi nó lên bản " + rawMinVer + " rồi chạy lại."}
	}
	return inproto.RawInfo{OK: true, PC: r.PC, Driver: r.Driver, Msg: r.Msg}
}

func upFirst(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	return string(unicode.ToUpper(r)) + s[n:]
}

// rawWork: in lần lượt đúng thứ tự gửi.
func rawWork(stop <-chan struct{}) {
	for {
		wait := rawRetry
		safeRun("in từ máy kho", func() { wait = rawStep(loadCfg(), time.Now()) })
		if wait == 0 {
			continue
		}
		select {
		case <-stop:
			return
		case <-rawQ.wake:
		case <-time.After(wait):
		}
	}
}

// rawStep: thử in lệnh đầu hàng. 0 = làm tiếp ngay.
func rawStep(cfg Config, now time.Time) time.Duration {
	j, ok := rawQ.first()
	if !ok {
		return time.Minute
	}
	sent, err := rawSend(cfg, j)
	if errors.Is(err, errRawGone) {
		return 0
	}
	keep := err != nil && !sent && now.Sub(j.at) <= rawKeep && !errors.Is(err, inproto.ErrRawBig)
	why := ""
	if err != nil {
		why = err.Error()
	}
	told := rawQ.done(j, keep, why)
	switch {
	case err == nil:
		logf("[in] Đã chuyển lệnh in máy kho sang trạm in (%d KB)", len(j.data)/1024)
		if told {
			rawTell("✅ Trạm in chạy lại, em đã in tiếp lệnh từ máy kho.", nil)
		}
	case sent: // có thể đã ra giấy → không tự in lại
		logf("[in] Lệnh in máy kho: %v", err)
		rawTell("⚠️ Lệnh in từ máy kho: "+esc(why)+". Anh nhìn giấy, thiếu tem nào thì in lại tem đó.", nil)
	case !keep:
		rawTell("🗑 Em bỏ 1 lệnh in từ máy kho vì chưa in được: "+esc(why), nil)
	default:
		if l, _ := rawQ.view(); !told && len(l) > 0 { // rỗng = anh vừa huỷ
			logf("[in] Lệnh in máy kho phải đợi: %v", err)
			rawTell("⏳ Có lệnh in từ máy kho nhưng chưa in được: "+esc(why)+".\nEm giữ lại, có máy in là tự in (tối đa 30 phút). Xem hàng chờ: /in cho",
				kb([]btn{{"🗑 Bỏ, không in nữa", rawPrefix + rawAll}}))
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
	intemMu.Lock()
	defer intemMu.Unlock()
	addr, key, hello, err := stationOpen(cfg)
	if err != nil {
		return false, err
	}
	if stationpkg.Newer(rawMinVer, hello.Ver) || hello.Ver == "" {
		stationUpgradeSoon(cfg, addr, key, hello.Ver)
		return false, errors.New("trạm in đang là bản cũ, em đang nâng lên")
	}
	if !hello.OK {
		return false, errors.New(hello.Msg)
	}
	parts, err := inproto.RawSplit(j.data)
	if err != nil {
		return false, err
	}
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

func rawTell(text string, keys map[string]interface{}) {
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
	answer(rawCancelText(rawQ.cancel(id)))
	if l, why := rawQ.view(); id != 0 && len(l) > 0 { // còn lệnh khác → vẽ lại danh sách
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
