package main

// 🖨 Nút «In giấy» dưới ảnh tem (2.82.0): xem ảnh trước, bấm mới ra giấy ở trạm in. Ai được in: canPrint.
// Ảnh giữ trong bộ nhớ, không ghi ra đĩa (tem có thông tin khách); bot khởi động lại thì gõ /in lại.
// Lõi thuần: temCard.keyboard, temCard.pick.

import (
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	temPrefix  = "tem:"
	temTTL     = 12 * time.Hour
	temImgMax  = 40 // tổng số ảnh giữ cùng lúc
	temPerRow  = 2
	temAll     = "het"
	temBusyBtn = temPrefix + "cho"
	temExpired = "Nút này hết hạn rồi, anh gõ /in lại mã đó nha."
	temStale   = "Lệnh này em làm rồi anh."
)

// temCard: 1 lần gõ /in — các tem và số tờ đã in của từng tem.
type temCard struct {
	Shots  []temShot
	Copies []int // số tờ đã gửi in
	At     time.Time
	Busy   bool
}

var (
	temMu    sync.Mutex
	temSeq   int
	temCards = map[string]*temCard{}
)

func temPut(shots []temShot, now time.Time) string {
	temMu.Lock()
	defer temMu.Unlock()
	temSeq++
	id := strconv.FormatInt(now.Unix(), 36) + "-" + strconv.Itoa(temSeq)
	temCards[id] = &temCard{Shots: shots, Copies: make([]int, len(shots)), At: now}
	total := 0
	for k, c := range temCards {
		if now.Sub(c.At) > temTTL {
			delete(temCards, k)
			continue
		}
		total += len(c.Shots)
	}
	for total > temImgMax { // bỏ thẻ cũ nhất
		oldest := ""
		for k, c := range temCards {
			if k != id && !c.Busy && (oldest == "" || c.At.Before(temCards[oldest].At)) {
				oldest = k
			}
		}
		if oldest == "" {
			break
		}
		total -= len(temCards[oldest].Shots)
		delete(temCards, oldest)
	}
	return id
}

// step: đổi sau mỗi lần in → nút cũ (bấm 2 lần liền) không in thêm tờ nữa.
func (c *temCard) step() int {
	n := 0
	for _, k := range c.Copies {
		n += k
	}
	return n
}

func (c *temCard) keyboard(id string) map[string]interface{} {
	data := func(which string) string { return fmt.Sprintf("%s%s:%s:%d", temPrefix, id, which, c.step()) }
	if len(c.Shots) == 1 {
		text := "🖨 In giấy"
		if c.Copies[0] > 0 {
			text = fmt.Sprintf("✅ Đã in %d tờ · in thêm", c.Copies[0])
		}
		return kb([]btn{{text, data("0")}})
	}
	left := 0
	for _, n := range c.Copies {
		if n == 0 {
			left++
		}
	}
	text := fmt.Sprintf("🖨 In cả %d tem", len(c.Shots))
	switch {
	case left == 0:
		text = fmt.Sprintf("✅ Đã in đủ · in thêm cả %d", len(c.Shots))
	case left < len(c.Shots):
		text = fmt.Sprintf("🖨 In %d tem còn lại", left)
	}
	rows := [][]btn{{{text, data(temAll)}}}
	for i, s := range c.Shots {
		mark := "🖨 "
		if c.Copies[i] > 0 {
			mark = "✅ "
		}
		b := btn{mark + s.code, data(strconv.Itoa(i))}
		if i%temPerRow == 0 {
			rows = append(rows, []btn{b})
		} else {
			rows[len(rows)-1] = append(rows[len(rows)-1], b)
		}
	}
	return kb(rows...)
}

// pick: các tem cần in khi bấm nút which. «hết» = những tem chưa in; đủ rồi thì in thêm tất cả.
func (c *temCard) pick(which string) []int {
	if which != temAll {
		i, err := strconv.Atoi(which)
		if err != nil || i < 0 || i >= len(c.Shots) {
			return nil
		}
		return []int{i}
	}
	var left, all []int
	for i, n := range c.Copies {
		all = append(all, i)
		if n == 0 {
			left = append(left, i)
		}
	}
	if len(left) > 0 {
		return left
	}
	return all
}

// temTake: nhận lượt bấm; msg khác rỗng = không làm, chỉ nhắc.
func temTake(data string, now time.Time) (id string, c *temCard, todo []int, msg string) {
	f := strings.Split(strings.TrimPrefix(data, temPrefix), ":")
	if len(f) != 3 {
		return "", nil, nil, "Em đang in, anh chờ chút."
	}
	temMu.Lock()
	defer temMu.Unlock()
	c = temCards[f[0]]
	switch {
	case c == nil || now.Sub(c.At) > temTTL:
		return "", nil, nil, temExpired
	case c.Busy:
		return "", nil, nil, "Em đang in, anh chờ chút."
	case f[2] != strconv.Itoa(c.step()):
		return "", nil, nil, temStale
	}
	if todo = c.pick(f[1]); len(todo) == 0 {
		return "", nil, nil, temExpired
	}
	c.Busy = true
	return f[0], c, todo, ""
}

// temCallback: bấm nút dưới ảnh tem.
func temCallback(cfg Config, cb *tgCallback, answer func(string), now time.Time) {
	if !canPrint(cfg, cb.From, rawIDString(cb.Message.Chat.ID)) {
		answer("🔒 Chưa được mở quyền in.")
		return
	}
	id, c, todo, msg := temTake(cb.Data, now)
	if msg != "" {
		answer(msg)
		return
	}
	answer("🖨 Đang in…")
	chat := rawIDString(cb.Message.Chat.ID)
	setKeys := func(m map[string]interface{}) {
		if err := tgCall(cfg.TelegramToken, "editMessageReplyMarkup", map[string]interface{}{
			"chat_id": chat, "message_id": cb.Message.MessageID, "reply_markup": m}); err != nil {
			logf("[in] Đổi nút in tem lỗi: %v", err)
		}
	}
	safeGo("nút in tem", func() {
		var printed map[string]bool
		defer func() { // kể cả khi lỗi lạ: trả nút lại để bấm tiếp được
			temMu.Lock()
			for _, i := range todo {
				if printed[c.Shots[i].code] {
					c.Copies[i]++
				}
			}
			c.Busy = false
			keys := c.keyboard(id)
			temMu.Unlock()
			setKeys(keys)
		}()
		setKeys(kb([]btn{{"⏳ Đang in…", temBusyBtn}}))
		shots := make([]temShot, len(todo))
		for k, i := range todo {
			shots[k] = c.Shots[i]
		}
		fresh := freshCfg(cfg)
		intemMu.Lock()
		res := stationPrint(fresh, friendlyName(cb.From.display()), shots, true, time.Now())
		intemMu.Unlock()
		printed = res.sent()
		if len(res.Done) < len(todo) { // in trọn vẹn thì nút đã báo, khỏi nhắn thêm
			_ = sendTelegramAt(cfg, chatTarget{chat: chat, thread: cb.Message.MessageThreadID}, res.text(), true)
		}
	})
}
