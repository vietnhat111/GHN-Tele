package main

// 🗂 Cửa sổ trạm in thành trình quản lý in (2.115.0): bot gửi tình hình hàng đợi sang trạm, trạm gửi lại việc người
// đứng ở máy in bấm (tạm dừng, tiếp tục, xoá, in lại). Chỉ có tên người gửi, mã đơn, số tem; không có thông tin khách.
// Lõi: boardOf.

import (
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"ghn-tele/inproto"
	"ghn-tele/stationpkg"
)

const (
	boardMinVer = "1.19.0"
	boardEvery  = time.Second      // xem lại hàng đợi
	boardAlive  = time.Minute      // không có gì mới cũng gửi, trạm biết bot còn sống
	boardFail   = 10 * time.Second // trạm không trả lời: đợi rồi gửi lại
	boardEtaMin = 3                // in được mấy tem rồi mới đoán còn bao lâu
	stationWho  = "trạm in"
	rawName     = "Máy kho"
)

var (
	boardVer  atomic.Value // bản trạm in đang nối ("" = mất liên lạc)
	boardWake = make(chan struct{}, 1)

	boardMu    sync.Mutex // giữ các biến dưới
	boardLast  *inproto.Board
	boardForce bool // phải gửi dù không có gì đổi
	boardAt    time.Time
	boardText  string // câu báo mới nhất cho cửa sổ trạm
	boardID    int64
)

// boardKick: gửi ngay, kể cả khi không có gì đổi (trạm đang đợi câu trả lời).
func boardKick() {
	boardMu.Lock()
	boardForce = true
	boardMu.Unlock()
	select {
	case boardWake <- struct{}{}:
	default:
	}
}

func boardSay(text string) {
	boardMu.Lock()
	boardText, boardID = text, time.Now().UnixNano()
	boardMu.Unlock()
	boardKick()
}

func (j *printJob) board() inproto.BoardJob {
	b := inproto.BoardJob{ID: j.ID, Name: j.Name, Done: j.base, Total: j.base + len(j.codes), First: j.rush}
	if j.quiet {
		b.Name = "In lại " + j.codes[0]
	}
	if j.back {
		b.Name = fmt.Sprintf("In lại %d tem cuối, từ %s", len(j.codes), j.codes[0])
	}
	if j.state == jobRun && j.run != nil {
		b.Done, b.Total = j.base+j.at, j.base+len(j.run)
	}
	return b
}

// boardOf: chụp hàng đợi. Lượt gấp chen giữa thì lượt bị chen đứng đầu hàng chờ.
func boardOf(now time.Time) (b inproto.Board) {
	raw, _ := rawQ.view(now)
	listMu.Lock()
	defer listMu.Unlock()
	qSettleLocked()
	if b.Paused, b.By = qPause != "", qHeldBy; b.Paused && len(qRun) == 0 {
		b.Back = len(pastLast(inproto.BackMax, now))
	}
	var l []inproto.BoardJob
	for i := len(qRun) - 1; i >= 0; i-- {
		l = append(l, qRun[i].board())
	}
	var lines []inproto.BoardJob
	for _, v := range raw {
		x := inproto.BoardJob{ID: rawPrefix + strconv.FormatInt(v.ID, 10), Name: rawName, Total: v.Tem, Busy: v.Busy}
		if v.Busy && len(qRun) == 0 {
			l = append(l, x)
		} else {
			lines = append(lines, x)
		}
	}
	busy := len(l) > 0
	for _, first := range []bool{true, false} { // đúng thứ tự qTake lấy ra in
		for _, j := range qWait {
			if j.rush == first {
				l = append(l, j.board())
			}
		}
	}
	if l = append(l, lines...); len(l) == 0 {
		if !b.Paused {
			b.Last = pastLast(inproto.BackMax, now)
		}
		return b
	}
	if busy || b.Paused {
		b.Now, l = &l[0], l[1:]
	}
	if len(qRun) > 0 && !b.Paused {
		if j := qRun[len(qRun)-1]; j.at >= boardEtaMin {
			left := time.Duration(len(j.run)-j.at) * now.Sub(j.began) / time.Duration(j.at)
			b.Eta = int(left.Round(time.Minute).Minutes())
		}
	}
	b.More = max(len(l)-inproto.BoardWaitMax, 0)
	b.Wait = append(b.Wait, l[:len(l)-b.More]...)
	return b
}

// boardOnce: gửi 1 lần nếu có gì mới. Trả thời gian nghỉ.
func boardOnce(cfg Config, now time.Time) time.Duration {
	ver, _ := boardVer.Load().(string)
	if ver == "" || cfg.StationKey == "" || stationpkg.Newer(boardMinVer, ver) {
		return boardEvery
	}
	goAt := max(qGoAt.Load(), 1) // lấy trước khi chụp: trạm biết bảng này cũ hay mới hơn lần bấm In tiếp
	b := boardOf(now)
	boardMu.Lock()
	b.Say, b.SayID = boardText, boardID
	same := !boardForce && boardLast != nil && now.Sub(boardAt) < boardAlive && reflect.DeepEqual(*boardLast, b)
	boardForce = false
	boardMu.Unlock()
	if same {
		return boardEvery
	}
	key, err := stationKeys.open(cfg.StationKey)
	if err != nil {
		return boardFail
	}
	if r, err := stationCall(cfg.StationAddr, key, inproto.Request{Op: inproto.OpBoard, Board: &b, Go: goAt}, stationHello); err != nil || !r.OK {
		boardMu.Lock()
		boardForce = true
		boardMu.Unlock()
		return boardFail
	}
	boardMu.Lock()
	boardLast, boardAt = &b, now
	boardMu.Unlock()
	return boardEvery
}

func boardLoop(stop <-chan struct{}) {
	for {
		wait := boardFail
		safeRun("bảng hàng đợi in", func() { wait = boardOnce(loadCfg(), time.Now()) })
		select {
		case <-stop:
			return
		case <-boardWake:
		case <-time.After(wait):
		}
	}
}

// stationOrder: làm việc người ở trạm in vừa bấm. Không đụng mạng ở đây, để lời hỏi kế tiếp đi ngay.
func stationOrder(cfg Config, c inproto.Cmd, now time.Time) {
	logf("[in] Trạm in bấm: %s %s", c.Do, c.ID)
	defer boardKick()
	switch c.Do {
	case inproto.DoTune:
		tuneFromStation(c.ID)
	case inproto.DoPause:
		qHold(stationWho)
	case inproto.DoResume:
		qResume(cfg)
	case inproto.DoFirst:
		listMu.Lock()
		j := listJobs[c.ID]
		listMu.Unlock()
		if msg := qRush(j, stationWho); msg != "" {
			boardSay(msg)
		}
	case inproto.DoBack:
		if c.ID != "" { // bấm lúc máy rảnh
			if msg := backIdle(cfg, strings.Split(c.ID, inproto.BackSep), now); msg != "" {
				boardSay(msg)
			}
			return
		}
		if msg := qBack(cfg, c.N, now); msg != "" {
			boardSay(msg)
			return
		}
		qSave()
	case inproto.DoDrop:
		if s, ok := strings.CutPrefix(c.ID, rawPrefix); ok {
			if id, err := strconv.ParseInt(s, 10, 64); err == nil && id > 0 {
				if n, busy := rawQ.cancel(id); n > 0 {
					khoLog(khoRun{Lost: n}, now)
				} else if busy {
					boardSay("Lệnh này đang ra máy in, không xoá kịp")
				}
			}
			return
		}
		qKill(c.ID, stationWho)
	case inproto.DoAgain:
		code := orderCode(c.ID, true)
		if code == "" {
			boardSay("Không in lại được: mã đơn lạ")
			return
		}
		j := &printJob{L: listText{Codes: []string{code}}, Name: stationWho, cfg: cfg, to: chatTarget{chat: cfg.TelegramPersonal}, codes: []string{code}, again: true, quiet: true}
		listPut(j, now)
		if msg := qSubmit(j, true, now); msg != "" {
			boardSay(msg)
		}
	}
}
