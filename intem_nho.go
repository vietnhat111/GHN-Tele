package main

// 🔄 Hàng đợi in không mất khi bot tắt (2.110.0, hangin.json): ghi lại các lượt đang chờ và đang in dở. Mở lại thì hỏi
// rồi mới in. Chỉ có mã đơn, tên người gửi và nơi gửi; không có thông tin khách. Lõi thuần: keptOf, keptOpen, keptText.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	listKeptGo   = "giu"  // in tiếp các lượt còn từ trước lúc tắt
	listKeptDrop = "thoi" // bỏ các lượt đó

	keptAskEvery = 30 * time.Second // mới mở máy có khi chưa có mạng: hỏi lại
	keptAskTries = 20
	keptShow     = 8 // số lượt kể tên
)

// keptJob: 1 lượt in ghi trên đĩa.
type keptJob struct {
	Codes  []string  `json:"codes"`
	Live   string    `json:"live,omitempty"` // tem đang in lúc ghi
	LiveAt time.Time `json:"liveAt,omitempty"`
	Name   string    `json:"name"`
	From   string    `json:"from,omitempty"`
	Chat   string    `json:"chat"`
	Thread int       `json:"thread,omitempty"`
	Again  bool      `json:"again,omitempty"`
	Queued time.Time `json:"queued"`
	Src    []int64   `json:"src,omitempty"`
	All    []string  `json:"all,omitempty"`
	Hold   bool      `json:"hold,omitempty"`
	Long   bool      `json:"long,omitempty"`
	ID     string    `json:"id,omitempty"`   // lượt đang tạm dừng: nút In tiếp mang số này
	Card   int64     `json:"card,omitempty"` // tin có nút đó
	Held   string    `json:"held,omitempty"` // cả hàng đang tạm dừng, ai bấm: mở lại vẫn dừng, không hỏi
	Base   int       `json:"base,omitempty"`
}

var (
	qKept   []*printJob // còn từ trước lúc tắt, chưa ai bấm (giữ listMu)
	qSaveMu sync.Mutex
)

func keptPath() string { return filepath.Join(exeDir, "hangin.json") }

// keptOf: 1 lượt → phần còn phải in (giữ listMu).
func keptOf(j *printJob) keptJob {
	k := keptJob{Codes: j.codes, Live: j.unsure, LiveAt: j.liveAt, Name: j.Name, From: j.From, Chat: j.to.chat, Thread: j.to.thread, Again: j.again, Queued: j.queued, Src: j.src, All: j.all, Hold: j.hold || len(j.L.Bad) > 0, Long: j.long, Base: j.base}
	if qHeld && j.state != jobCard {
		k.ID, k.Card, k.Held, k.Long = j.ID, j.cardID, qHeldBy, true
	}
	if j.state == jobCard && j.cardID != 0 {
		k.ID, k.Card = j.ID, j.cardID
	}
	if k.All == nil && len(j.L.Codes) > 1 {
		k.All = j.L.Codes
	}
	if j.state == jobRun && j.run != nil {
		k.Codes = j.run[min(j.at, len(j.run)):]
		if j.live && len(k.Codes) > 0 {
			k.Live, k.Codes = k.Codes[0], k.Codes[1:]
		}
	}
	return k
}

// listExpired: thuần — lượt này cũ quá, không tự in nữa. long = phần còn lại của lượt bị dừng, để được tới hết ngày.
func listExpired(at time.Time, long bool, now time.Time) bool {
	return now.Sub(at) > listTTL && !(long && dayKey(at) == dayKey(now))
}

// parkedLocked: các lượt đang tạm dừng, chờ bấm In tiếp (giữ listMu), cũ trước.
func parkedLocked(now time.Time) (out []*printJob) {
	for _, j := range listJobs {
		if j.state == jobCard && j.cardID != 0 && !listExpired(j.At, j.long, now) {
			out = append(out, j)
		}
	}
	sort.Slice(out, func(i, k int) bool {
		return out[i].At.Before(out[k].At) || out[i].At.Equal(out[k].At) && out[i].ID < out[k].ID
	})
	return out
}

// qSave: ghi hàng đợi ra đĩa. Không gọi khi đang giữ listMu.
func qSave() {
	qSaveMu.Lock()
	defer qSaveMu.Unlock()
	listMu.Lock()
	var l []keptJob
	add := func(j *printJob) {
		if k := keptOf(j); len(k.Codes) > 0 || k.Live != "" {
			l = append(l, k)
		}
	}
	for _, j := range qKept {
		add(j)
	}
	for i := len(qRun) - 1; i >= 0; i-- { // lượt gấp chen vào giữa đứng trước lượt bị chen
		add(qRun[i])
	}
	for _, j := range qWait {
		add(j)
	}
	for _, j := range parkedLocked(time.Now()) {
		add(j)
	}
	b, err := json.Marshal(l)
	listMu.Unlock()
	if len(l) == 0 {
		if err = os.Remove(keptPath()); os.IsNotExist(err) {
			err = nil
		}
	} else if err == nil {
		err = writeFileAtomic(keptPath(), b)
	}
	if err != nil {
		logf("[in] Không ghi được hàng đợi in: %v", err)
	}
}

// keptOpen: thuần — đối chiếu sổ in để biết tem đang in lúc tắt đã ra giấy chưa. ok=false: không còn gì, hoặc quá cũ.
func keptOpen(k keptJob, log []soInLine, now time.Time) (codes []string, unsure string, ok bool) {
	if listExpired(k.Queued, k.Long, now) {
		return nil, "", false
	}
	codes, unsure = append([]string(nil), k.Codes...), k.Live
	if !k.Again {
		codes = listLeft(codes, log, now)
	}
	for _, x := range log {
		if unsure == "" || x.Code != k.Live || x.At.Before(k.LiveAt) {
			continue
		}
		if unsure = ""; x.Fail { // sổ ghi là chưa ra giấy
			codes = append([]string{k.Live}, codes...)
		}
		break
	}
	return codes, unsure, len(codes) > 0 || unsure != ""
}

// qLoad: đọc hàng đợi còn lại lúc bot tắt. Gọi trước khi nhận tin mới, để lần ghi sau không đè mất.
func qLoad(cfg Config, now time.Time) {
	b, err := os.ReadFile(keptPath())
	if err != nil {
		return
	}
	var l []keptJob
	if err := json.Unmarshal(b, &l); err != nil {
		logf("[in] Hàng đợi in cũ hỏng, bỏ qua: %v", err)
	}
	log, n := loadSoIn(), 0
	for _, k := range l {
		codes, unsure, ok := keptOpen(k, log, now)
		if !ok || k.Chat == "" {
			continue
		}
		j := &printJob{L: listText{Codes: codes}, Rest: codes, Name: k.Name, From: k.From, codes: codes, again: k.Again,
			unsure: unsure, liveAt: k.LiveAt, queued: k.Queued, src: k.Src, all: k.All, base: k.Base, hold: k.Hold || unsure != "", long: k.Long, cfg: cfg, to: chatTarget{chat: k.Chat, thread: k.Thread}}
		if k.ID != "" && (k.Held == "" || unsure == "") { // đang tạm dừng: nút ở tin cũ vẫn dùng được, khỏi hỏi lại
			j.ID, j.At, j.msgID, j.cardID = k.ID, k.Queued, k.Card, k.Card
			listMu.Lock()
			listJobs[j.ID] = j
			if k.Held != "" {
				j.state = jobWait
				qWait = append(qWait, j)
				qHoldLocked(k.Held)
			}
			listMu.Unlock()
			continue
		}
		listPut(j, now)
		listMu.Lock()
		j.At = k.Queued // hạn 2 giờ tính từ lúc gửi
		qKept = append(qKept, j)
		listMu.Unlock()
		n += len(codes)
	}
	logf("[in] Hàng đợi từ trước lúc tắt: còn %d tem", n)
	qSave()
}

// keptText: thuần — câu hỏi cho 1 nhóm hay 1 chat riêng.
func keptText(l []*printJob) (text string, keys map[string]interface{}) {
	n := 0
	var who, odd []string
	var rows [][]btn
	for _, j := range l {
		if k := len(j.codes); k > 0 {
			if n += k; len(who) < keptShow {
				who = append(who, fmt.Sprintf("• %s: %d tem, từ <code>%s</code>", esc(j.Name), k, esc(j.codes[0])))
			}
		}
		if j.unsure != "" {
			odd = append(odd, j.unsure)
			rows = append(rows, []btn{{"🖨 In lại " + j.unsure, menuPrefix + menuMore + ":" + j.unsure}})
		}
	}
	var out []string
	if n > 0 {
		out = append(out, fmt.Sprintf("🔄 Em vừa khởi động lại, còn <b>%d tem</b> chưa in:", n))
		out = append(out, who...)
		rows = append([][]btn{{{fmt.Sprintf("▶️ In tiếp %d tem", n), listPrefix + "0:" + listKeptGo}, {"✖️ Bỏ", listPrefix + "0:" + listKeptDrop}}}, rows...)
	}
	if len(odd) > 0 {
		out = append(out, "⚠️ Tem "+listNames(odd)+" đang in dở lúc em tắt. Nhìn giấy, chưa ra thì bấm In lại.")
	}
	return strings.Join(out, "\n"), kb(rows...)
}

// qAskKept: mỗi nơi gửi 1 tin hỏi. Trả false nếu còn tin chưa gửi được.
func qAskKept(cfg Config) bool {
	listMu.Lock()
	by, order := map[chatTarget][]*printJob{}, []chatTarget(nil)
	for _, j := range qKept {
		if j.asked {
			continue
		}
		if by[j.to] == nil {
			order = append(order, j.to)
		}
		by[j.to] = append(by[j.to], j)
	}
	listMu.Unlock()
	all := true
	for _, to := range order {
		text, keys := keptText(by[to])
		p := tgSendParams(to.chat, to.thread, text)
		p["reply_markup"] = keys
		if err := tgCall(cfg.TelegramToken, "sendMessage", p); err != nil {
			logf("[in] Hỏi in tiếp hàng đợi cũ: %v", err)
			all = false
			continue
		}
		listMu.Lock()
		for _, j := range by[to] {
			j.asked = true
			if len(j.codes) == 0 { // chỉ còn tem in dở: nút In lại tự đủ, khỏi nhớ
				qKept = without(qKept, j)
				delete(listJobs, j.ID)
			}
		}
		listMu.Unlock()
		qSave()
	}
	return all
}

func without(l []*printJob, j *printJob) (out []*printJob) {
	for _, x := range l {
		if x != j {
			out = append(out, x)
		}
	}
	return out
}

func qAskLoop(stop <-chan struct{}) {
	for i := 0; i < keptAskTries && !qAskKept(loadCfg()); i++ {
		select {
		case <-stop:
			return
		case <-time.After(keptAskEvery):
		}
	}
}

// keptTake: lấy các lượt cũ của 1 chat ra khỏi chỗ nhớ. from khác rỗng = chỉ lượt của người đó.
func keptTake(to chatTarget, from string) (l []*printJob) {
	listMu.Lock()
	defer listMu.Unlock()
	var keep []*printJob
	for _, j := range qKept {
		if j.to.chat != to.chat || from != "" && j.From != from {
			keep = append(keep, j)
			continue
		}
		l = append(l, j)
	}
	qKept = keep
	return l
}

// keptCallback: bấm In tiếp / Bỏ ở tin hỏi. Trả câu nhắc hiện trên màn hình người bấm.
func keptCallback(cfg Config, act string, to chatTarget, msgID int64, from string, owner bool, now time.Time) string {
	if act == listKeptDrop {
		only := from
		if owner {
			only = ""
		}
		l := keptTake(to, only)
		if len(l) == 0 {
			return "Lượt này của người khác, hoặc đã xong rồi."
		}
		listMu.Lock()
		for _, j := range l {
			j.state = jobDone
			delete(listJobs, j.ID)
		}
		var rest []*printJob
		for _, j := range qKept {
			if j.to.chat == to.chat {
				rest = append(rest, j)
			}
		}
		listMu.Unlock()
		qSave()
		if len(rest) > 0 {
			text, keys := keptText(rest)
			listEdit(cfg, to, msgID, text, keys)
		} else {
			listEdit(cfg, to, msgID, "✖️ Đã bỏ các tem còn lại, không in.", nil)
		}
		return "Đã bỏ."
	}
	l := keptTake(to, "")
	if len(l) == 0 {
		return listOld
	}
	text, old := "🔄 Em in tiếp phần còn lại, kết quả ở tin dưới 👇", 0
	var odd []*printJob
	for _, j := range l {
		if j.unsure != "" {
			odd = append(odd, &printJob{unsure: j.unsure})
		}
		listMu.Lock()
		j.unsure, j.cfg = "", cfg
		listMu.Unlock()
		if msg := qSubmit(j, true, now); msg != "" { // hạn mức nhóm đã trừ lúc gửi lần đầu
			old++
		}
	}
	qSave()
	if old == len(l) {
		listEdit(cfg, to, msgID, "⌛ Các tem này chờ quá 2 giờ nên em không in nữa. Còn cần thì gửi lại nha.", nil)
		return listOld
	}
	var keys map[string]interface{}
	if len(odd) > 0 { // tem in dở vẫn phải có người nhìn giấy
		more, k := keptText(odd)
		text, keys = text+"\n"+more, k
	}
	listEdit(cfg, to, msgID, text, keys)
	return "🖨 Em in tiếp…"
}
