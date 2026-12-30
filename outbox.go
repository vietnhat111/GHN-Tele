package main

// Hàng đợi gửi Telegram, nằm trên đĩa (outbox.json) từ 2.94.2: tin được ghi xuống đĩa TRƯỚC khi gửi và chỉ xoá khi
// Telegram đã nhận (hoặc từ chối hẳn). Tắt máy, mất mạng, cập nhật bot giữa chừng thì lần chạy sau gửi tiếp.
// Mỗi nơi nhận thử lại riêng: nhóm A lỗi không giữ chân nhóm B; trong 1 nơi thì đúng thứ tự.
// Tệp giữ dạng mảng như bản cũ → bản cũ đọc được khi phải quay về, và tin chờ của bản cũ được gửi tiếp.
//
// Hết hạn chờ trả lời thì không biết Telegram đã nhận chưa: vẫn gửi lại (thà trùng còn hơn mất). Riêng tin xe đến kho
// có tinden.json chặn trùng khi đã biết chắc là gửi được.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	outboxKeep = 12 * time.Hour // chờ quá lâu thì bỏ (hết giá trị, tránh dội tin cũ) và báo chủ app
	outboxMax  = 1000
	outboxLate = 4 * time.Minute // muộn hơn thế này thì ghi rõ là gửi bù, không rung chuông
	outboxIdle = time.Hour       // không có gì hẹn giờ
	noCfgWait  = 30 * time.Second
	editChat   = "*sua" // nơi nhận giả của việc sửa tin cũ (tin xe đến kho → ✅ bàn giao xong)
)

type outboxTarget struct {
	Chat   string `json:"chat"`
	Thread int    `json:"thread,omitempty"`
	Part   int    `json:"part,omitempty"` // tin dài: đã gửi xong bấy nhiêu phần
	Late   bool   `json:"late,omitempty"` // phần đầu đã gửi kèm dòng «Gửi bù» (chia phần phải y như cũ)
	Tries  int    `json:"tries,omitempty"`
	Next   int64  `json:"next,omitempty"` // ms: chưa tới giờ thì chưa thử lại
}

type outboxItem struct {
	ID    string         `json:"id,omitempty"`
	Text  string         `json:"text"`
	Quiet bool           `json:"quiet,omitempty"`
	To    []outboxTarget `json:"to"` // rỗng = theo loại tin, chốt lúc gửi
	At    int64          `json:"at"`
	Ref   string         `json:"ref,omitempty"`  // mã chuyến (tin xe đến kho) — chặn gửi trùng
	Kind  string         `json:"kind,omitempty"` // loại tin
	Car   string         `json:"car,omitempty"`  // gắn nút 📍 của chuyến này
	Short string         `json:"short,omitempty"`
	Mood  string         `json:"mood,omitempty"`
	Kien  int            `json:"kien,omitempty"`
	Done  []doneHit      `json:"done,omitempty"`
}

func (it outboxItem) msg() outMsg {
	return outMsg{Text: it.Text, Quiet: it.Quiet, At: it.At, Ref: it.Ref, Car: it.Car, Kind: it.Kind, Short: it.Short, Mood: it.Mood, Kien: it.Kien, Done: it.Done}
}

var lastMsgID struct {
	sync.Mutex
	n int64
}

func newMsgID() string {
	lastMsgID.Lock()
	defer lastMsgID.Unlock()
	lastMsgID.n = max(lastMsgID.n+1, time.Now().UnixNano())
	return strconv.FormatInt(lastMsgID.n, 36)
}

func newOutboxItem(m outMsg) outboxItem {
	it := outboxItem{ID: newMsgID(), Text: m.Text, Quiet: m.Quiet, At: m.At, Ref: m.Ref, Car: m.Car, Kind: m.Kind, Short: m.Short, Mood: m.Mood, Kien: m.Kien, Done: m.Done}
	if it.At == 0 {
		it.At = time.Now().UnixMilli()
	}
	for _, t := range m.To {
		it.To = append(it.To, outboxTarget{Chat: t.chat, Thread: t.thread})
	}
	if len(m.Done) > 0 {
		it.To = []outboxTarget{{Chat: editChat}}
	}
	return it
}

type outbox struct {
	mu      sync.Mutex
	path    string // tệp đang giữ trong items
	mem     bool   // chỉ trong RAM (gửi thẳng 1 tin)
	items   []outboxItem
	sending bool
	saved   bool // bản trên đĩa khớp với items
	lost    int  // tin đã phải bỏ, chưa báo chủ app
	wake    chan struct{}
}

func newOutbox() *outbox { return &outbox{wake: make(chan struct{}, 1), saved: true} }

var outQ = newOutbox()

func outboxPath() string { return filepath.Join(exeDir, "outbox.json") }

// load: đọc tệp lần đầu (đang giữ mu).
func (o *outbox) load() {
	p := outboxPath()
	if o.mem || o.path == p {
		return
	}
	o.path, o.items, o.saved = p, nil, true
	b, err := os.ReadFile(p)
	if err != nil {
		return
	}
	if err := json.Unmarshal(b, &o.items); err != nil {
		o.items = nil
		_ = os.Rename(p, p+".hong") // giữ lại để xem, không ghi đè mất
		logf("[telegram] outbox.json hỏng (%v) → cất sang outbox.json.hong", err)
		return
	}
	for i := range o.items {
		if o.items[i].ID == "" { // tin chờ của bản cũ
			o.items[i].ID = newMsgID()
		}
	}
}

func (o *outbox) save() {
	if o.mem {
		return
	}
	var err error
	if len(o.items) == 0 {
		if err = os.Remove(o.path); errors.Is(err, os.ErrNotExist) {
			err = nil
		}
	} else {
		var b []byte
		if b, err = json.Marshal(o.items); err == nil {
			err = writeFileAtomic(o.path, b)
		}
	}
	if o.saved = err == nil; err != nil {
		logf("[telegram] Không ghi được hàng đợi tin: %v", err)
	}
}

// add: nhận tin, ghi đĩa ngay. Trùng (đã nằm chờ) thì thôi.
func (o *outbox) add(it outboxItem) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.load()
	for _, x := range o.items {
		if x.ID == it.ID {
			return
		}
		if it.Ref != "" && x.Ref == it.Ref && sameChats(x.To, it.To) && time.Duration(it.At-x.At)*time.Millisecond < sentDupWindow {
			return // tin xe đến kho của chuyến này đang chờ gửi rồi
		}
	}
	o.items = append(o.items, it)
	if len(o.items) > outboxMax {
		o.shed()
	}
	o.save()
	select {
	case o.wake <- struct{}{}:
	default:
	}
}

// shed: đầy → bỏ tin phụ cũ nhất trước, giữ tin có chuông (xe đến, trễ, lỗi). Đang giữ mu.
func (o *outbox) shed() {
	k := 0
	for i, it := range o.items {
		if it.Quiet {
			k = i
			break
		}
	}
	logf("[telegram] Hàng đợi quá %d tin → bỏ 1 tin loại %q", outboxMax, o.items[k].Kind)
	o.items = append(o.items[:k:k], o.items[k+1:]...)
	o.lost++
}

// expire: bỏ tin quá hạn (đang giữ mu).
func (o *outbox) expire(now time.Time) {
	keep := o.items[:0:0]
	for _, it := range o.items {
		if now.Sub(time.UnixMilli(it.At)) <= outboxKeep {
			keep = append(keep, it)
		}
	}
	if n := len(o.items) - len(keep); n > 0 {
		logf("[telegram] Bỏ %d tin chờ quá %v", n, outboxKeep)
		o.items = keep
		o.lost += n
		o.save()
	}
}

// pick: thuần — việc gửi được ngay: tin i, nơi nhận t. Không có thì i = -1, wait = bao lâu nữa.
func outboxPick(items []outboxItem, now time.Time) (i, t int, wait time.Duration) {
	wait = outboxIdle
	blocked := map[string]bool{} // nơi còn tin trước đó chưa gửi được → tin sau phải đợi, đúng thứ tự
	refs := map[string]bool{}
	for i, it := range items {
		for t, to := range it.To {
			if blocked[to.Chat] {
				continue
			}
			if d := time.UnixMilli(to.Next).Sub(now); to.Next > 0 && d > 0 {
				blocked[to.Chat], wait = true, min(wait, d)
				continue
			}
			if doneWaits(it.Done, refs) { // tin gốc còn chờ gửi thì chưa có gì để sửa
				blocked[to.Chat] = true
				continue
			}
			return i, t, 0
		}
		if it.Ref != "" {
			refs[it.Ref] = true
		}
	}
	return -1, 0, wait
}

func doneWaits(done []doneHit, refs map[string]bool) bool {
	for _, h := range done {
		if refs[h.Code] || h.Stuck && refs[stuckRef(h.Code)] {
			return true
		}
	}
	return false
}

func (o *outbox) index(id string) int {
	for i := range o.items {
		if o.items[i].ID == id {
			return i
		}
	}
	return -1
}

func (o *outbox) remove(i int) { o.items = append(o.items[:i:i], o.items[i+1:]...) }

// aim: chốt nơi nhận cho tin chưa có; loại tin đã tắt ở mọi nơi thì bỏ (đang giữ mu).
func (o *outbox) aim(c Config) {
	keep, changed := o.items[:0:0], false
	for _, it := range o.items {
		if len(it.To) == 0 {
			changed = true
			for _, t := range c.targetsFor(it.Kind) {
				it.To = append(it.To, outboxTarget{Chat: t.chat, Thread: t.thread})
			}
			if len(it.To) == 0 {
				continue
			}
		}
		keep = append(keep, it)
	}
	if o.items = keep; changed {
		o.save()
	}
}

// step: gửi 1 tin tới 1 nơi. did = có gửi; không thì đợi wait.
func (o *outbox) step(c Config, now time.Time) (did bool, wait time.Duration) {
	if c.TelegramToken == "" {
		return false, noCfgWait // mất cấu hình tạm thời: giữ tin
	}
	o.mu.Lock()
	o.load()
	o.expire(now)
	o.aim(c)
	i, t, wait := outboxPick(o.items, now)
	if i < 0 {
		o.mu.Unlock()
		return false, wait
	}
	it, to := o.items[i], o.items[i].To[t]
	o.sending = true
	o.mu.Unlock()

	var err error
	defer func() { // lỗi lạ giữa chừng cũng phải ghi lại kết quả, không thì tin này kẹt cả hàng
		r := recover()
		if r != nil {
			err = fmt.Errorf("lỗi lạ: %v", r)
		}
		o.settle(c, it, to, err, time.Now())
		if r != nil {
			logf("[telegram] Gửi tin gặp lỗi lạ: %v", r)
		}
	}()
	if to.Chat == editChat {
		it.Done, err = editDone(c, it.Done)
		return true, 0
	}
	m := it.msg()
	if to.Part == 0 {
		to.Late = now.Sub(time.UnixMilli(it.At)) > outboxLate && !strings.HasPrefix(it.Text, "⌛")
	}
	if to.Late {
		head := "⌛ <i>Gửi bù — tin lúc " + time.UnixMilli(it.At).Format("15:04 02/01") + " (lúc đó chưa gửi được)</i>\n"
		m.Text, m.Quiet = head+m.Text, true
		if m.Short != "" {
			m.Short = head + m.Short
		}
	}
	to.Part, err = sendOne(c, chatTarget{chat: to.Chat, thread: to.Thread}, m, to.Part)
	return true, 0
}

// badToken: Telegram không nhận token (đổi token, gõ sai) — sửa xong là gửi được, đừng bỏ tin.
func badToken(err error) bool {
	return strings.Contains(err.Error(), "(http 401)") || strings.Contains(err.Error(), "(http 404)")
}

// settle: ghi kết quả gửi it tới to.
func (o *outbox) settle(c Config, it outboxItem, to outboxTarget, err error, now time.Time) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.sending = false
	o.load()
	i := o.index(it.ID)
	if i < 0 {
		return
	}
	cur := &o.items[i]
	t := -1
	for k, x := range cur.To {
		if x.Chat == to.Chat && x.Thread == to.Thread {
			t = k
			break
		}
	}
	if t < 0 {
		return
	}
	cur.Done = it.Done
	if err != nil && (!isPermanent(err) || badToken(err)) {
		to.Tries++
		w := sendBackoff[min(to.Tries, len(sendBackoff))-1]
		to.Next = now.Add(w).UnixMilli()
		cur.To = append([]outboxTarget(nil), cur.To...)
		cur.To[t] = to
		logf("[telegram] Gửi tới %s lỗi (%v) — thử lại lần %d sau %v", to.Chat, err, to.Tries, w)
		o.save()
		return
	}
	if err != nil {
		logf("[telegram] Bỏ %s: %v", to.Chat, err)
		if to.Chat != c.TelegramPersonal && !o.mem {
			safeGo("báo tin bị từ chối", func() { rejectNotice(to.Chat, err, now) })
		}
	}
	cur.To = append(cur.To[:t:t], cur.To[t+1:]...)
	if len(cur.To) == 0 {
		o.remove(i)
	}
	o.save()
}

const rejectEvery = 6 * time.Hour

var (
	rejectMu   sync.Mutex
	rejectLast = map[string]time.Time{}
)

// rejectNotice: Telegram từ chối hẳn ở 1 nơi (bot bị mời ra, mất quyền) → báo chủ app, mỗi nơi 6 giờ 1 lần.
func rejectNotice(chat string, err error, now time.Time) {
	rejectMu.Lock()
	last, ok := rejectLast[chat]
	due := !ok || now.Sub(last) >= rejectEvery
	if due {
		rejectLast[chat] = now
	}
	rejectMu.Unlock()
	if due {
		enqueue(quiet("⚠️ <b>Telegram từ chối tin của bot</b>\nNơi nhận: " + esc(chat) + "\n" + esc(truncate(err.Error(), 200)) +
			"\nAnh xem bot còn trong nhóm, còn quyền nhắn không.").as("kythuat"))
	}
}

// run: luồng gửi, chạy trong tiến trình theo dõi.
func (o *outbox) run(stop <-chan struct{}) {
	for {
		did, wait := false, noCfgWait
		safeRun("gửi tin", func() { did, wait = o.step(loadCfg(), time.Now()) })
		if n := o.takeLost(); n > 0 {
			enqueue(quiet(fmt.Sprintf("🗑 Có %d tin không gửi được trong %d giờ nên em bỏ.", n, int(outboxKeep.Hours()))).as("kythuat"))
		}
		if did {
			wait = tgGap
		}
		if did {
			time.Sleep(wait)
			continue
		}
		tm := time.NewTimer(wait)
		select {
		case <-stop:
			tm.Stop()
			return
		case <-o.wake:
		case <-tm.C:
		}
		tm.Stop()
	}
}

func (o *outbox) takeLost() int {
	o.mu.Lock()
	defer o.mu.Unlock()
	n := o.lost
	o.lost = 0
	return n
}

// busy: đang gửi, hoặc có tin gửi được ngay.
func (o *outbox) busy() bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.load()
	if o.sending {
		return true
	}
	for _, it := range o.items {
		if len(it.To) == 0 {
			return true
		}
	}
	i, _, _ := outboxPick(o.items, time.Now())
	return i >= 0
}

// durable: mọi tin đã nhận đều nằm trên đĩa.
func (o *outbox) durable() bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.saved
}

// hasRef: tin xe đến kho của chuyến này còn chờ gửi.
func (o *outbox) hasRef(ref string) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.load()
	for _, it := range o.items {
		if it.Ref == ref {
			return true
		}
	}
	return false
}

// sameChats: cùng nơi nhận. Bên chưa chốt nơi nhận (rỗng) thì coi như cùng.
func sameChats(a, b []outboxTarget) bool {
	if len(a) == 0 || len(b) == 0 {
		return true
	}
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Chat != b[i].Chat || a[i].Thread != b[i].Thread {
			return false
		}
	}
	return true
}

// writeSynced: ghi rồi ép xuống đĩa — không thì mất điện có thể để lại tệp rỗng dù đã đổi tên.
func writeSynced(path string, b []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0600)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	return err
}

// writeFileAtomic: ghi ra file tạm rồi đổi tên — mất điện giữa chừng không làm hỏng file cũ.
func writeFileAtomic(path string, b []byte) error {
	tmp := path + ".tmp"
	if err := writeSynced(tmp, b); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		// Windows: file đang bị tiến trình khác mở đọc → ghi thẳng
		_ = os.Remove(tmp)
		return os.WriteFile(path, b, 0600)
	}
	return nil
}
