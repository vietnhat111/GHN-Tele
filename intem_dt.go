package main

// 📱 Danh sách từ app GHN trên điện thoại (2.109.0): app in sang trạm in qua Bluetooth, trạm in đọc mã vạch rồi gửi mã về đây.
// Hiện danh sách kèm nút, bấm là vào hàng đợi, in tem gốc từ GHN. Chỉ có mã đơn, không có thông tin khách.
// App gửi từng tem nên danh sách dài dần trên cùng 1 tin (2.109.1); đã bấm in rồi thì mã tới sau sang danh sách mới.

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"ghn-tele/inproto"
)

const phoneCardEdit = 4 * time.Second // sửa tin dày nhất tới mức này; lúc chốt thì luôn sửa

// phoneText: thuần — tin của trạm in → danh sách.
func phoneText(n inproto.Notice) listText {
	l := listText{Via: n.Text, Miss: n.Miss, More: n.More, Pace: phonePaceText(n)}
	for _, raw := range strings.Fields(n.Code) {
		if c := orderCode(raw, true); c != "" {
			l.Codes = append(l.Codes, c)
		} else {
			l.Bad = append(l.Bad, raw)
		}
	}
	return l
}

// phonePaceText: thuần — mất bao lâu, chậm vì sóng hay vì app nghỉ. Rỗng = chưa chốt hoặc nhanh sẵn.
func phonePaceText(n inproto.Notice) string {
	send, idle := (n.Send+500)/1000, (n.Idle+500)/1000
	if n.More || send+idle < 5 {
		return ""
	}
	return fmt.Sprintf("⏱ Điện thoại gửi mất %d giây: truyền %d giây, app nghỉ giữa các tem %d giây.", send+idle, send, idle)
}

// phoneCard: tin đang hiện của 1 lần gửi.
type phoneCard struct {
	id   int64
	j    *printJob
	miss int // tem không đọc được, chưa có danh sách nào để ghi vào
	at   time.Time
}

var (
	phoneCardMu sync.Mutex
	phoneCards  = map[string]*phoneCard{} // theo tên điện thoại
)

// phoneTarget: chỉ vào chat riêng của chủ app, không làm phiền nhóm.
func phoneTarget(cfg Config) chatTarget { return chatTarget{chat: cfg.TelegramPersonal} }

func phoneListOpen(cfg Config, n inproto.Notice, now time.Time) {
	phoneCardMu.Lock()
	defer phoneCardMu.Unlock()
	c := phoneCards[n.Text]
	if c == nil || c.id != n.Batch {
		c = &phoneCard{id: n.Batch}
		phoneCards[n.Text] = c
	}
	if !n.More {
		defer delete(phoneCards, n.Text)
	}
	l := phoneText(n)
	logf("[in] Điện thoại gửi %d mã, %d tem không đọc được, còn nữa %v", len(l.Codes), l.Miss, l.More)
	l.Miss += c.miss
	c.miss = 0
	for { // quá listMax thì sang danh sách mới
		rest, ok := c.add(cfg, l, now)
		if !ok {
			break
		}
		if l = rest; len(l.Codes) == 0 && l.Miss == 0 && len(l.Bad) == 0 {
			break
		}
	}
	if !n.More && c.miss > 0 {
		text := "📱 Điện thoại <b>" + esc(n.Text) + "</b> gửi sang nhưng em không đọc được mã nào."
		if err := sendTelegramAt(cfg, phoneTarget(cfg), text, true); err != nil {
			logf("[in] Báo danh sách từ điện thoại: %v", err)
		}
	}
}

// add: thêm vào tin đang hiện, hoặc mở tin mới. Trả phần chưa nhét vừa; false = xong hoặc chưa có mã nào.
func (c *phoneCard) add(cfg Config, l listText, now time.Time) (rest listText, more bool) {
	log := loadSoIn()
	listMu.Lock()
	j := c.j
	open := j != nil && j.state == jobCard && !j.taken && (len(j.L.Codes) < listMax || len(l.Codes) == 0)
	if !open && len(l.Codes) == 0 {
		listMu.Unlock()
		c.miss += l.Miss
		return l, false
	}
	fresh := !open
	if fresh {
		j = &printJob{L: listText{Via: l.Via}, Name: l.Via, cfg: cfg, to: phoneTarget(cfg)}
	}
	k := min(len(l.Codes), listMax-len(j.L.Codes))
	j.L.Codes = append(j.L.Codes, l.Codes[:k]...)
	j.L.Bad, j.L.Miss, j.L.More = append(j.L.Bad, l.Bad...), j.L.Miss+l.Miss, l.More && k == len(l.Codes)
	j.L.Pace = l.Pace
	j.Rest = listLeft(j.L.Codes, log, now)
	size, end := len(j.L.Codes), !j.L.More
	listMu.Unlock()
	if fresh {
		c.j = j
		listPut(j, now)
	}
	note := ""
	if end && size > 1 { // chốt rồi mới hỏi trạm in cuộn giấy còn đủ không
		note = listPaper(cfg, size)
	}
	if fresh || end || now.Sub(c.at) >= phoneCardEdit {
		c.at = now
		j.msg.Lock()
		listMu.Lock()
		show := j.state == jobCard && !j.taken // vừa có người bấm in thì tin đã là của hàng đợi
		j.Note = note
		text, keys := listCardText(j), listCardKeys(j)
		listMu.Unlock()
		if show {
			j.sayLocked(cfg, text, keys)
		}
		j.msg.Unlock()
	}
	return listText{Via: l.Via, Codes: l.Codes[k:], More: l.More, Pace: l.Pace}, k < len(l.Codes)
}
