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
	"net"
	"strconv"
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
)

type rawJob struct {
	data []byte
	at   time.Time
}

type rawQueue struct {
	mu    sync.Mutex
	jobs  []rawJob
	bytes int
	told  bool // đã báo chủ app lần kẹt này
	wake  chan struct{}
}

var rawQ = &rawQueue{wake: make(chan struct{}, 1)}

func (q *rawQueue) push(j rawJob) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.jobs) >= rawQueueMax || q.bytes+len(j.data) > rawBytesMax {
		return false
	}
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

// pop: bỏ lệnh đầu nếu vẫn là j (chủ app có thể đã bấm bỏ hết).
func (q *rawQueue) pop(j rawJob) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.jobs) > 0 && q.jobs[0].at.Equal(j.at) {
		q.bytes -= len(j.data)
		q.jobs = append([]rawJob(nil), q.jobs[1:]...)
	}
}

func (q *rawQueue) clear() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	n := len(q.jobs)
	q.jobs, q.bytes, q.told = nil, 0, false
	return n
}

// flip: đặt cờ «đã báo», trả giá trị cũ.
func (q *rawQueue) flip(told bool) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	old := q.told
	q.told = told
	return old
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
	if !rawQ.push(rawJob{buf.Bytes(), now}) {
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
	switch {
	case err == nil:
		rawQ.pop(j)
		logf("[in] Đã chuyển lệnh in máy kho sang trạm in (%d KB)", len(j.data)/1024)
		if rawQ.flip(false) {
			rawTell("✅ Trạm in chạy lại, em đã in tiếp lệnh từ máy kho.", nil)
		}
		return 0
	case sent: // có thể đã ra giấy → không tự in lại
		rawQ.pop(j)
		logf("[in] Lệnh in máy kho: %v", err)
		rawTell("⚠️ Lệnh in từ máy kho: "+esc(err.Error())+". Anh nhìn giấy, thiếu tem nào thì in lại tem đó.", nil)
		return 0
	case now.Sub(j.at) > rawKeep || errors.Is(err, inproto.ErrRawBig):
		rawQ.pop(j)
		rawTell("🗑 Em bỏ 1 lệnh in từ máy kho vì chưa in được: "+esc(err.Error()), nil)
		return 0
	}
	if !rawQ.flip(true) {
		logf("[in] Lệnh in máy kho phải đợi: %v", err)
		rawTell("⏳ Có lệnh in từ máy kho nhưng chưa in được: "+esc(err.Error())+".\nEm giữ lại, có máy in là tự in (tối đa 30 phút).",
			kb([]btn{{"🗑 Bỏ, không in nữa", rawPrefix + "bo"}}))
	}
	return rawRetry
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
	n := rawQ.clear()
	if n == 0 {
		answer("Không còn lệnh nào đang chờ.")
	} else {
		answer(fmt.Sprintf("Đã bỏ %d lệnh in.", n))
	}
	_ = tgCall(cfg.TelegramToken, "editMessageReplyMarkup", map[string]interface{}{
		"chat_id": rawIDString(cb.Message.Chat.ID), "message_id": cb.Message.MessageID})
}
