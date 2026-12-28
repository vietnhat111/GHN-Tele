package main

// 🗂 Thẻ mã sống qua lần khởi động lại (2.119.1, themo.json): thẻ chưa ai bấm in vẫn dùng được nút cũ. Chỉ có mã đơn, tên người
// gửi và nơi gửi; không có thông tin khách. Lượt đã bấm in, đang tạm dừng thì hangin.json lo.

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

const cardsEvery = 3 * time.Second // xem lại thẻ có gì đổi

// keptCard: 1 thẻ trên đĩa.
type keptCard struct {
	ID     string    `json:"id"`
	Msg    int64     `json:"msg"`
	L      listText  `json:"l"`
	Name   string    `json:"name"`
	From   string    `json:"from,omitempty"`
	Chat   string    `json:"chat"`
	Thread int       `json:"thread,omitempty"`
	At     time.Time `json:"at"`
	Note   string    `json:"note,omitempty"`
	Src    []int64   `json:"src,omitempty"`
	Again  bool      `json:"again,omitempty"`
}

var (
	cardsWake = make(chan struct{}, 1)
	cardsMu   sync.Mutex // giữ cardsLast và việc ghi tệp
	cardsLast []byte
)

func cardsPath() string { return filepath.Join(exeDir, "themo.json") }

// cardsKick: thẻ vừa bấm in / bỏ: ghi ngay, để tắt ngang thì mở lại không còn thẻ đó.
func cardsKick() {
	select {
	case cardsWake <- struct{}{}:
	default:
	}
}

// cardsSnap: các thẻ còn chờ bấm, cũ trước.
func cardsSnap(now time.Time) []byte {
	type item struct {
		j *printJob
		k keptCard
	}
	var l []item
	listMu.Lock()
	for _, j := range listJobs {
		if j.state != jobCard || j.long || j.taken || listExpired(j.At, false, now) {
			continue
		}
		k := keptCard{ID: j.ID, L: j.L, Name: j.Name, From: j.From, Chat: j.to.chat, Thread: j.to.thread, At: j.At, Note: j.Note, Src: append([]int64(nil), j.src...), Again: j.again}
		k.L.Codes = append([]string(nil), j.L.Codes...)
		l = append(l, item{j, k})
	}
	listMu.Unlock()
	var out []keptCard
	for _, x := range l { // không giữ listMu: nơi khác khoá j.msg trước rồi mới tới listMu
		x.j.msg.Lock()
		x.k.Msg = x.j.msgID
		x.j.msg.Unlock()
		if x.k.Msg != 0 { // chưa có tin thì chưa có nút để giữ
			out = append(out, x.k)
		}
	}
	if len(out) == 0 {
		return nil
	}
	sort.Slice(out, func(i, k int) bool {
		return out[i].At.Before(out[k].At) || out[i].At.Equal(out[k].At) && out[i].ID < out[k].ID
	})
	b, err := json.Marshal(out)
	if err != nil {
		logf("[in] Ghi thẻ mã: %v", err)
	}
	return b
}

// cardsSave: ghi khi có gì đổi.
func cardsSave(now time.Time) {
	cardsMu.Lock()
	defer cardsMu.Unlock()
	b := cardsSnap(now)
	if bytes.Equal(b, cardsLast) {
		return
	}
	var err error
	if b == nil {
		if err = os.Remove(cardsPath()); os.IsNotExist(err) {
			err = nil
		}
	} else {
		err = writeFileAtomic(cardsPath(), b)
	}
	if err != nil {
		logf("[in] Không ghi được thẻ mã: %v", err)
		return
	}
	cardsLast = b
}

// cardsLoad: dựng lại thẻ lúc mở bot, cùng số thẻ nên nút ở tin cũ vẫn đúng. Gọi trước khi nhận tin mới.
func cardsLoad(cfg Config, now time.Time) {
	b, err := os.ReadFile(cardsPath())
	if err != nil {
		return
	}
	var l []keptCard
	if err := json.Unmarshal(b, &l); err != nil {
		logf("[in] Tệp thẻ mã hỏng, bỏ qua: %v", err)
	}
	cardsMu.Lock()
	cardsLast = b // để lần ghi tới biết tệp đang có gì
	cardsMu.Unlock()
	log, n := loadSoIn(), 0
	listMu.Lock()
	defer listMu.Unlock()
	for _, k := range l {
		if k.ID == "" || k.Msg == 0 || k.Chat == "" || len(k.L.Codes) == 0 || listExpired(k.At, false, now) || listJobs[k.ID] != nil {
			continue
		}
		k.L.More = false // điện thoại gửi dở lúc bot tắt: phần sau thành thẻ mới
		j := &printJob{ID: k.ID, L: k.L, Name: k.Name, From: k.From, At: k.At, Note: k.Note, src: k.Src, again: k.Again, cfg: cfg,
			to: chatTarget{chat: k.Chat, thread: k.Thread}, msgID: k.Msg}
		j.setPrinted(log, now)
		listJobs[j.ID] = j
		n++
	}
	logf("[in] Thẻ mã từ trước lúc tắt: còn %d", n)
}

func cardsLoop(stop <-chan struct{}) {
	for {
		select {
		case <-stop:
			cardsSave(time.Now())
			return
		case <-cardsWake:
		case <-time.After(cardsEvery):
		}
		safeRun("ghi thẻ mã", func() { cardsSave(time.Now()) })
	}
}
