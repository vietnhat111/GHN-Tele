package main

// 🧩 Danh sách mã dài quá 1 tin Telegram (4096 ký tự): app Telegram tự cắt thành nhiều tin, có khi đứt đôi 1 mã.
// Tin nào đầy thì đợi tin sau của cùng người rồi nối lại thành 1 danh sách (2.114.0). Tin ngắn đi thẳng, không phải đợi.
// Lõi thuần: longPart, joinCodes.

import (
	"strings"
	"sync"
	"time"
	"unicode/utf16"
)

const (
	longFull  = 4000 // tin từ ngần này ký tự trở lên mới có thể là tin bị cắt
	longParts = 12
)

// longPart: thuần — tin này là danh sách mã và đầy tới mức có thể còn tin sau.
func longPart(text string) bool {
	if len(utf16.Encode([]rune(text))) < longFull {
		return false
	}
	_, ok := listParse(text, strings.HasPrefix(text, "/"))
	return ok
}

// codeLines: thuần — tin nối tiếp phải toàn dòng 1 từ, không phải câu nói hay lệnh khác.
func codeLines(text string) bool {
	for _, l := range strings.Split(strings.TrimSpace(text), "\n") {
		if len(strings.Fields(l)) > 1 || strings.HasPrefix(l, "/") {
			return false
		}
	}
	return strings.TrimSpace(text) != ""
}

// joinCodes: thuần — nối 2 tin. Dòng cuối tin trước và dòng đầu tin sau ghép lại thành 1 mã đúng dạng, mà để riêng thì không
// đúng cả hai, tức là 1 mã bị cắt đôi.
func joinCodes(a, b string) string {
	a, b = strings.TrimRight(a, " \r\n"), strings.TrimLeft(b, " \r\n")
	tail, head := a[strings.LastIndexAny(a, "\n ")+1:], b
	if i := strings.IndexAny(b, " \r\n"); i >= 0 {
		head = b[:i]
	}
	whole := func(s string) bool { c := orderCode(s, false); return c != "" && codeSure(s) }
	if whole(strings.ToUpper(tail+head)) && !(whole(strings.ToUpper(tail)) && whole(strings.ToUpper(head))) {
		return a + b
	}
	return a + "\n" + b
}

// longList: các tin đang gom của 1 người.
type longList struct {
	first tgIncoming
	text  string
	ids   []int64
	turn  int // tăng mỗi khi có tin mới, để hẹn giờ cũ biết mà thôi
}

var (
	longWait = 3 * time.Second
	longMu   sync.Mutex
	longs    = map[string]*longList{}
	longWG   sync.WaitGroup // test chờ
)

// longJoin: giữ lại tin là 1 khúc của danh sách dài. false = tin thường, xử lý như mọi khi.
func longJoin(cfg Config, m *tgIncoming) bool {
	chat := rawIDString(m.Chat.ID)
	if cfg.StationKey == "" || m.Text == "" || !canPrint(cfg, m.From, chat) {
		return false
	}
	key := chat + "|" + rawIDString(m.From.ID)
	longMu.Lock()
	defer longMu.Unlock()
	l := longs[key]
	switch {
	case l != nil && codeLines(m.Text) && len(l.ids) < longParts:
		l.text, l.ids = joinCodes(l.text, m.Text), append(l.ids, int64(m.MessageID))
	case l == nil && longPart(m.Text):
		l = &longList{first: *m, text: m.Text, ids: []int64{int64(m.MessageID)}}
		longs[key] = l
	default:
		return false
	}
	l.turn++
	turn, wait := l.turn, longWait
	if !longPart(m.Text) { // khúc ngắn là khúc cuối
		wait = 0
	}
	longWG.Add(1)
	time.AfterFunc(wait, func() {
		defer longWG.Done()
		longMu.Lock()
		if longs[key] != l || l.turn != turn {
			longMu.Unlock()
			return
		}
		delete(longs, key)
		longMu.Unlock()
		safeRun("nối danh sách dài", func() { longDone(freshCfg(cfg), l) })
	})
	return true
}

// longDone: đủ các khúc, xử lý như 1 tin.
func longDone(cfg Config, l *longList) {
	m := l.first
	m.Text = l.text
	logf("[in] Nối %d tin thành 1 danh sách", len(l.ids))
	if cmd, args := cmdArgs(m.Text); cmd == "in" {
		handleIntem(cfg, inWho(cfg, &m, l.ids), args)
		return
	}
	listPlainOf(cfg, &m, l.ids, time.Now())
}

// inWho: người gửi 1 tin in tem. ids = các tin chứa danh sách, in đủ hết thì xoá.
func inWho(cfg Config, m *tgIncoming, ids []int64) intemWho {
	chat := rawIDString(m.Chat.ID)
	return intemWho{chat: chatTarget{chat: chat, thread: m.MessageThreadID}, owner: isOwner(cfg, m.From), inTeam: cfg.PrintGroup && chat == cfg.TelegramChat,
		text: m.Text, name: friendlyName(m.From.display()), from: rawIDString(m.From.ID), msgs: ids}
}
