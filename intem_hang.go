package main

// ⏳ Hàng đợi in chung (2.105.0): ai gửi trước in trước, in trọn phần người này rồi mới tới người kia.
// «In trước» chen ngay sau tem đang in. Máy in có chuyện thì cả hàng dừng, giữ nguyên thứ tự, bấm In tiếp là chạy lại.
// ⏸ Tạm dừng (2.115.0) là dừng cả máy: lượt đang dở giữ chỗ đầu hàng, bấm In tiếp thì chạy nốt rồi mới tới lượt sau.
// 1 luồng thợ duy nhất (qWork) đụng tới máy in; mọi trạng thái giữ bằng listMu, tin nhắn của từng lượt giữ bằng printJob.msg.

import (
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"time"
)

type jobState int

const (
	jobCard jobState = iota // đang hiện nút, chưa ai bấm in
	jobWait
	jobRun
	jobDone
)

var (
	qWait   []*printJob // đang chờ, đúng thứ tự
	qRun    []*printJob // đang in; có 2 khi 1 lượt gấp chen vào giữa
	qWorker bool
	qPause  string // khác rỗng = hàng đang dừng, vì sao (HTML)
	qHeld   bool   // … vì có người bấm Tạm dừng: chỉ bấm In tiếp mới chạy lại
	qHeldBy string
	qGoAt   atomic.Int64 // lần cuối có người bấm In tiếp: trạm in đang tự dừng thì thôi dừng
)

// listIdle: không có gì đang in hay sắp in → được cập nhật bot, nâng cấp trạm in.
func listIdle() bool {
	listMu.Lock()
	defer listMu.Unlock()
	return len(qRun) == 0 && (len(qWait) == 0 || qPause != "")
}

// qSettleLocked: không còn gì để in thì thôi dừng, khỏi kẹt người gửi sau (giữ listMu).
func qSettleLocked() {
	if len(qRun)+len(qWait) == 0 && rawQ.empty() {
		qPause, qHeld, qHeldBy = "", false, ""
	}
}

func qHoldLocked(who string) { qPause, qHeld, qHeldBy = "Theo lệnh của "+esc(who)+".", true, who }

// qHold: dừng cả máy sau tem đang in. false = không có gì để dừng.
func qHold(who string) bool {
	listMu.Lock()
	defer listMu.Unlock()
	qSettleLocked()
	if len(qRun)+len(qWait) == 0 && rawQ.empty() {
		return false
	}
	if qPause == "" { // đang dừng vì máy in thì giữ lý do đó
		qHoldLocked(who)
	}
	return true
}

// qHeldNow: cả lệnh từ máy kho cũng phải đợi.
func qHeldNow() (who string, held bool) {
	listMu.Lock()
	defer listMu.Unlock()
	return qHeldBy, qHeld
}

// qPaused: hàng đang dừng vì sao; rỗng = đang chạy.
func qPaused() (why string, held bool) {
	listMu.Lock()
	defer listMu.Unlock()
	return qPause, qHeld
}

// qAdd: xếp 1 lượt vào hàng (giữ j.msg). ahead = số lượt đứng trước. msg khác rỗng = chưa nhận được.
func qAdd(j *printJob, owner bool, now time.Time) (ahead int, pause, msg string) {
	listMu.Lock()
	defer listMu.Unlock()
	qSettleLocked()
	switch {
	case j.state == jobWait:
		return 0, "", "Lượt này đang chờ in rồi."
	case j.state == jobRun:
		return 0, "", "Em đang in lượt này rồi."
	case j.state == jobDone || listExpired(j.At, j.long, now):
		return 0, "", listOld
	}
	if msg = listSpendLocked(owner, len(j.codes), now); msg != "" {
		return 0, "", msg
	}
	j.state, j.queued = jobWait, now
	ahead = len(qRun) + len(qWait)
	qWait = append(qWait, j)
	qKickLocked(j.cfg)
	return ahead, qPause, ""
}

// qKickLocked: đánh thức thợ in nếu đang ngủ (giữ listMu).
func qKickLocked(cfg Config) {
	if qWorker || len(qWait) == 0 {
		return
	}
	qWorker = true
	listWG.Add(1)
	safeGo("hàng đợi in", func() {
		defer listWG.Done()
		qWork(cfg)
	})
}

// qResume: người dùng bấm In tiếp.
func qResume(cfg Config) bool {
	listMu.Lock()
	defer listMu.Unlock()
	if len(qWait) == 0 && qPause == "" {
		return false
	}
	if qHeld { // cố ý dừng: các lượt chờ phía sau không bị tính là cũ
		for _, j := range qWait {
			j.long = true
		}
	}
	qGoAt.Store(time.Now().UnixNano())
	qPause, qHeld, qHeldBy = "", false, ""
	qKickLocked(cfg)
	return true
}

func qWork(cfg Config) {
	listMu.Lock()
	paused := qPause
	if qHeld {
		qWorker = false
		listMu.Unlock()
		return
	}
	listMu.Unlock()
	if paused != "" { // có người gửi thêm lúc hàng đang dừng: máy in sẵn sàng lại rồi thì chạy luôn
		_, _, r, err := stationOpen(freshCfg(cfg))
		listMu.Lock()
		if err != nil || !r.OK || r.Held || qHeld {
			if qPause != "" {
				qWorker = false
				listMu.Unlock()
				return
			}
		}
		qPause = ""
		listMu.Unlock()
	}
	for {
		j := qTake(false)
		if j == nil {
			return
		}
		safeRun("in tem", func() { qPrint(j, nil) })
	}
}

// qTake: lấy lượt kế tiếp ra in; lượt gấp đi trước. Hết việc hoặc hàng đang dừng: nil, thợ nghỉ.
func qTake(onlyRush bool) *printJob {
	listMu.Lock()
	defer listMu.Unlock()
	i := slices.IndexFunc(qWait, func(j *printJob) bool { return j.rush })
	if i < 0 && !onlyRush && len(qWait) > 0 {
		i = 0
	}
	if i < 0 || qPause != "" {
		if !onlyRush {
			qWorker = false
		}
		return nil
	}
	j := qWait[i]
	qWait = slices.Delete(qWait, i, i+1)
	j.state = jobRun
	qRun = append(qRun, j)
	return j
}

// qBetween: gọi trước mỗi tem của host: in các lượt gấp. Trả lý do nếu hàng phải dừng.
func qBetween(host *printJob) (why string, held bool) {
	for {
		j := qTake(true)
		if j == nil {
			break
		}
		safeRun("in tem gấp", func() { qPrint(j, host) })
	}
	listMu.Lock()
	defer listMu.Unlock()
	return qPause, qHeld
}

// qPrint: in 1 lượt rồi báo kết quả. host = lượt đang in dở bị chen vào.
func qPrint(j, host *printJob) {
	cfg, codes := freshCfg(j.cfg), j.codes
	held, cut := false, false
	res := listResult{Total: len(codes), Rest: codes, Why: "⚠️ Em gặp lỗi lạ giữa chừng."}
	start := time.Now()
	defer func() { // kể cả khi lỗi lạ: trả máy in cho lượt sau, báo kết quả
		res.Took = time.Since(start)
		qFinish(cfg, j, host, res)
	}()
	if listExpired(j.queued, j.long, start) { // hàng dừng từ lâu, giờ mới chạy lại: tem cũ không tự ra nữa
		res = listResult{Total: len(codes), Old: true}
		return
	}
	if !j.again { // trong lúc chờ có thể người khác đã in mã này
		if codes = listLeft(codes, loadSoIn(), start); len(codes) == 0 {
			res = listResult{Skipped: len(j.codes)}
			return
		}
	}
	redo := len(codes) - len(listLeft(codes, loadSoIn(), start)) // đếm trước khi in, in xong thì mã nào cũng có trong sổ
	res.Total, res.Rest = len(codes), codes
	beat := -1
	show := func(n int, code string) string {
		if len(codes) == 1 {
			return "🖨 Đang in tem <b>" + esc(codes[0]) + "</b> của " + esc(j.Name) + "…"
		}
		beat++
		return printProgress(j.Name, n, len(codes), beat, code, time.Since(start))
	}
	var keys map[string]interface{}
	if len(codes) > 1 {
		keys = kb([]btn{j.btn("⏸ Tạm dừng", listStop)})
	}
	listMu.Lock()
	j.run, j.at, j.began = codes, 0, start
	listMu.Unlock()
	j.say(cfg, show(0, ""), keys)
	if splitWanted(cfg, j, len(codes)) {
		if who, _ := qPaused(); who == "" {
			j.tagged = true
			splitPrint(cfg, j.Name, codes, start)
		}
	}
	last := time.Now()
	res = listRun(cfg, j.Name, codes, func(n int, code string) {
		listMu.Lock()
		j.done, j.last = n, code
		j.at, j.live = j.at+1, false
		listMu.Unlock()
		if n < len(codes) && time.Since(last) >= listEditEvery {
			last = time.Now()
			j.say(cfg, show(n, code), keys)
		}
	}, func(i int) string {
		why := ""
		if host == nil { // lượt gấp không bị chen tiếp
			why, held = qBetween(j)
		}
		listMu.Lock()
		if host != nil {
			why, held = qPause, qHeld
		}
		if cut = j.cut != ""; cut {
			why = "Đã xoá ở " + j.cut + "."
		}
		if why != "" {
			listMu.Unlock()
			return why
		}
		j.at, j.live, j.liveAt = i, true, time.Now()
		listMu.Unlock()
		qSave() // ghi trước khi in: bot tắt ngang thì biết tem nào phải nhìn lại giấy
		return ""
	})
	res.Skipped, res.Redo = len(j.codes)-len(codes), redo
	if res.Held = held && res.Halt; cut {
		res.Why += fmt.Sprintf(" Bỏ %d tem chưa in.", len(res.Rest))
		res.Cut, res.Halt, res.Held, res.Rest = true, false, false, nil
	}
	if len(codes) == 1 {
		res.One = codes[0]
	}
}

func qFinish(cfg Config, j, host *printJob, res listResult) {
	res.Skip = append(listSkipped(j.L), j.mixed...)
	if res.Skipped > 0 || j.L.Codes != nil && len(j.codes) < len(j.L.Codes) {
		res.Skip = append(res.Skip, fmt.Sprintf("♻️ %d mã hôm nay đã in rồi, em không in lại.", res.Skipped+max(len(j.L.Codes)-len(j.codes), 0)))
	}
	n := res.Done + res.Queued + len(res.Unsure)
	if j.all == nil {
		j.all = j.L.Codes
	}
	hold := j.hold || len(j.L.Bad) > 0 || j.L.Miss > 0 || len(res.Bad)+len(res.Unsure)+res.Queued > 0
	var next *printJob
	if len(res.Rest) > 0 {
		next = &printJob{L: listText{Codes: res.Rest}, Rest: res.Rest, Name: j.Name, From: j.From, codes: res.Rest, again: j.again, rush: j.rush, cfg: j.cfg, to: j.to, src: j.src, all: j.all, hold: hold, long: true, queued: time.Now(), quiet: j.quiet, back: j.back, tagged: j.tagged, base: j.base + res.Total - len(res.Rest)}
		listPut(next, time.Now())
		next.msg.Lock() // chưa có tin thì chưa ai được sửa
		defer next.msg.Unlock()
	}

	listMu.Lock()
	j.state = jobDone
	delete(listJobs, j.ID)
	qRun = slices.DeleteFunc(qRun, func(x *printJob) bool { return x == j })
	if host != nil && n > 0 && host.last != "" {
		res.Skip = append(res.Skip, fmt.Sprintf("⚡ Tem nằm giữa xấp của %s, ngay sau <code>%s</code>.", esc(host.Name), esc(host.last)))
		host.mixed = append(host.mixed, fmt.Sprintf("⚡ Có %d tem của %s nằm giữa xấp này, ngay sau <code>%s</code>.", n, esc(j.Name), esc(host.last)))
	}
	if res.Halt && (next != nil || len(qWait) > 0) {
		if !res.Held { // có người bấm: qHold đã đặt rồi, mà vừa bấm In tiếp thì thôi
			qPause = res.Why
		}
		if next != nil { // phần còn lại giữ chỗ đầu hàng
			next.state, next.queued = jobWait, time.Now()
			qWait = slices.Insert(qWait, 0, next)
		}
	}
	waiting := len(qWait)
	if next != nil && next.state == jobWait {
		waiting--
	}
	qSettleLocked()
	stopped := qPause != ""
	listMu.Unlock()
	qSave()

	logf("[in] Lượt %d tem: in %d, lỗi %d, còn %d", res.Total, res.Done+res.Queued, len(res.Bad), len(res.Rest))
	if j.quiet { // người bấm đang đứng ở trạm in
		if len(res.Bad) > 0 {
			boardSay("Chưa in lại được " + res.Bad[0] + ": " + res.BadWhy[0])
		}
		return
	}
	text := listDoneText(res, j.Name)
	var rows [][]btn
	switch {
	case stopped && waiting > 0 && next == nil:
		text += fmt.Sprintf("\n⏳ Máy in đang dừng, còn %d lượt đang chờ. Xem lại máy in rồi bấm In tiếp.", waiting)
		rows = [][]btn{{{"▶️ In tiếp", listPrefix + "0:" + listResume}}}
	case next != nil && res.Halt:
		if waiting > 0 {
			text += fmt.Sprintf("\n⏳ Sau đó còn %d lượt đang chờ.", waiting)
		}
		rows = [][]btn{{next.btn(fmt.Sprintf("▶️ In tiếp %d tem", len(res.Rest)), listResume), next.btn("✖️ Bỏ", listDrop)}}
	case next != nil:
		rows = [][]btn{{next.btn(fmt.Sprintf("▶️ In tiếp %d tem", len(res.Rest)), listGo), next.btn("✖️ Bỏ", listDrop)}}
	case len(j.codes) == 1 && !res.Old && len(res.Bad) == 0:
		rows = [][]btn{{moreBtn(j.codes[0], j.From), photoBtn(j.codes[0], j.From)}}
	}
	var keys map[string]interface{}
	if rows != nil {
		keys = kb(rows...)
	}
	if next == nil && len(j.all) > 1 && !res.Old { // xong hẳn: nhớ danh sách để xem lại, dọn tin mã đã gửi
		d := doneList{ID: j.ID, At: time.Now(), Text: text, Codes: j.all}
		doneAdd(d)
		if rows == nil {
			text, keys = doneCard(d, -1)
		}
		if !hold && res.clean() {
			defer sourceDone(cfg, j.to, j.src)
		}
	}
	if next == nil && len(res.Bad) == 0 && time.Since(j.queued) < listLong { // nhanh thì sửa ngay tin cũ, đỡ trôi nhóm
		j.say(cfg, text, keys)
		return
	}
	j.msg.Lock()
	old := j.msgID
	j.msg.Unlock()
	if old != 0 {
		listEdit(cfg, j.to, old, "🖨 Tem của "+esc(j.Name)+": kết quả ở tin dưới 👇", nil)
	}
	code, from := j.single()
	shown, btns := text, keys
	var seen *donInfo // đã tra ở thẻ cũ thì tin kết quả vẫn có thông tin đơn
	if code != "" {
		if old != 0 {
			c := donCardFor(j.to.chat, old, code, from, time.Now())
			c.mu.Lock()
			seen = c.d
			c.mu.Unlock()
			cardForget(j.to.chat, old)
		}
		shown, btns = donDress(cfg, j.to.chat, text, keys, seen, "")
	}
	p := tgSendParams(j.to.chat, j.to.thread, shown)
	if btns != nil {
		p["reply_markup"] = btns
	}
	r, err := tgCallResult(cfg.TelegramToken, "sendMessage", p)
	if err != nil {
		logf("[in] Báo kết quả in: %v", err)
		return
	}
	if code != "" {
		cardSent(j.to.chat, firstID(r), code, from, text, keys, seen)
	}
	if next != nil {
		next.msgID = firstID(r)
		listMu.Lock()
		next.cardID = next.msgID
		listMu.Unlock()
		qSave() // nút In tiếp vẫn dùng được sau khi bot khởi động lại
	}
}

func (j *printJob) btn(text, act string) btn { return btn{text, listPrefix + j.ID + ":" + act} }

// say: sửa tin của lượt này, chưa có thì gửi tin mới.
func (j *printJob) say(cfg Config, text string, keys map[string]interface{}) {
	j.msg.Lock()
	defer j.msg.Unlock()
	j.sayLocked(cfg, text, keys)
}

func (j *printJob) sayLocked(cfg Config, text string, keys map[string]interface{}) {
	if j.quiet {
		return
	}
	to := j.to
	code, from := j.single()
	if j.msgID != 0 {
		if code != "" {
			cardEdit(cfg, to, j.msgID, code, from, text, keys)
			return
		}
		listEdit(cfg, to, j.msgID, text, keys)
		return
	}
	shown, btns := text, keys
	if code != "" {
		shown, btns = donDress(freshCfg(cfg), to.chat, text, keys, nil, "")
	}
	p := tgSendParams(to.chat, to.thread, shown, true)
	if btns != nil {
		p["reply_markup"] = btns
	}
	r, err := tgCallResult(cfg.TelegramToken, "sendMessage", p)
	if err != nil {
		logf("[in] Gửi tin in tem: %v", err)
		return
	}
	j.msgID = firstID(r)
	if code != "" {
		cardSent(to.chat, j.msgID, code, from, text, keys, nil)
	}
}

// qSubmit: nhận lượt in và báo chỗ đứng. Tới lượt ngay thì thợ in tự nhắn «Đang in». msg khác rỗng = chưa nhận.
func qSubmit(j *printJob, owner bool, now time.Time) string {
	j.msg.Lock() // thợ chỉ được sửa tin sau khi tin «đứng thứ» đã gửi xong
	defer j.msg.Unlock()
	ahead, pause, msg := qAdd(j, owner, now)
	if msg == "" {
		qSave()
	}
	switch {
	case msg != "":
		return msg
	case pause != "":
		j.sayLocked(j.cfg, fmt.Sprintf("⏸ Đã nhận %d tem của %s, nhưng hàng in đang dừng.\n%s", len(j.codes), esc(j.Name), pause),
			kb([]btn{j.btn("▶️ In tiếp", listResume), j.btn("✖️ Bỏ", listDrop)}))
	case ahead > 0:
		j.sayLocked(j.cfg, fmt.Sprintf("⏳ Đã nhận %d tem của <b>%s</b>, đứng thứ %d.", len(j.codes), esc(j.Name), ahead+1),
			kb([]btn{j.btn("⚡ In trước", listRush), j.btn("✖️ Bỏ", listDrop)}))
	}
	return ""
}

// qRush: cho 1 lượt đang chờ chen lên. Hàng đang dừng thì lúc chạy lại nó đi trước.
func qRush(j *printJob, who string) string {
	listMu.Lock()
	defer listMu.Unlock()
	switch {
	case j == nil || j.state != jobWait:
		return "Lượt này không còn chờ nữa."
	case j.rush:
		return "Lượt này đang được in trước rồi."
	}
	j.rush, j.rushBy = true, who
	listWG.Add(1)
	safeGo("báo in trước", func() { defer listWG.Done(); j.sayRush() })
	return ""
}

// sayRush: ghi ai cho in trước lên tin đang chờ, cả nhóm thấy. Tới lượt rồi thì thôi.
func (j *printJob) sayRush() {
	j.msg.Lock()
	defer j.msg.Unlock()
	listMu.Lock()
	wait, paused, by := j.state == jobWait, qPause != "", j.rushBy
	listMu.Unlock()
	if !wait {
		return
	}
	text := fmt.Sprintf("⏳ Đã nhận %d tem của <b>%s</b>.\n⚡ <b>%s</b> cho in trước.", len(j.codes), esc(j.Name), esc(by))
	keys := []btn{j.btn("✖️ Bỏ", listDrop)}
	if paused {
		text += " Hàng in đang dừng, bấm In tiếp là lượt này đi đầu."
		keys = []btn{j.btn("▶️ In tiếp", listResume), keys[0]}
	}
	j.sayLocked(freshCfg(j.cfg), text, kb(keys))
}

// qDrop: bỏ 1 lượt đang chờ hoặc 1 thẻ chưa bấm in. Chỉ người gửi hoặc chủ app.
func qDrop(id, from string, owner bool) (msg string) {
	listMu.Lock()
	defer listMu.Unlock()
	j := listJobs[id]
	switch {
	case j == nil:
		return ""
	case j.state == jobRun:
		return "Em đang in lượt này rồi."
	case notSender(j.From, from, owner):
		return "Lượt này của " + j.Name + ", để " + j.Name + " bỏ nha."
	}
	j.state = jobDone
	delete(listJobs, id)
	qWait = slices.DeleteFunc(qWait, func(x *printJob) bool { return x == j })
	qSettleLocked()
	return ""
}

// qKill: bấm Xoá ở trạm in (đã qua PIN). Đang in thì dừng sau tem này và bỏ phần còn lại.
func qKill(id, where string) bool {
	listMu.Lock()
	j := listJobs[id]
	if j != nil && j.state == jobRun {
		j.cut = where
		listMu.Unlock()
		return true
	}
	ok := j != nil && j.state == jobWait
	listMu.Unlock()
	if !ok || qDrop(id, "", true) != "" {
		return false
	}
	qSave()
	safeGo("báo xoá lượt in", func() {
		j.say(freshCfg(j.cfg), fmt.Sprintf("✖️ Đã xoá ở %s: %d tem chưa in của %s.", esc(where), len(j.codes), esc(j.Name)), nil)
	})
	return true
}

// qClear: chủ app huỷ mọi lượt đang chờ. Trả số lượt đã huỷ.
func qClear() int {
	listMu.Lock()
	l := append(qWait, qKept...)
	qWait, qKept = nil, nil
	qSettleLocked()
	for _, j := range l {
		j.state = jobDone
		delete(listJobs, j.ID)
	}
	listMu.Unlock()
	qSave()
	for _, j := range l {
		j.say(freshCfg(j.cfg), "✖️ Chủ app đã huỷ lượt in này của "+esc(j.Name)+".", nil)
	}
	return len(l)
}

// qText: hàng đợi của nhóm, cho /in cho. "" = trống.
func qText() string {
	listMu.Lock()
	defer listMu.Unlock()
	var l []string
	for _, j := range qRun {
		l = append(l, fmt.Sprintf("🖨 Đang in cho <b>%s</b>: %d/%d tem", esc(j.Name), j.done, len(j.codes)))
	}
	if qPause != "" {
		l = append(l, "⏸ Hàng in đang dừng.", qPause)
	}
	for i, j := range qWait {
		if i == listNameMax {
			l = append(l, fmt.Sprintf("… và %d lượt nữa", len(qWait)-i))
			break
		}
		s := fmt.Sprintf("%d. %s · %d tem", i+1, esc(j.Name), len(j.codes))
		if j.rushBy != "" {
			s += " · ⚡ " + esc(j.rushBy) + " cho in trước"
		}
		l = append(l, s)
	}
	for _, j := range parkedLocked(time.Now()) {
		l = append(l, fmt.Sprintf("⏸ %s còn %d tem chưa in, bấm In tiếp ở tin kết quả.", esc(j.Name), len(j.codes)))
	}
	if n := len(qKept); n > 0 {
		l = append(l, fmt.Sprintf("🔄 %d lượt còn từ trước lúc em khởi động lại, bấm In tiếp ở tin em đã hỏi.", n))
	}
	if len(l) == 0 {
		return ""
	}
	return "⏳ <b>Hàng đợi in</b>\n" + strings.Join(l, "\n")
}

// queueCommand: /in cho [bo] — hàng đợi của nhóm và lệnh in từ máy kho.
func queueCommand(args []string, private bool, now time.Time) string {
	list := qText()
	if len(args) > 0 {
		s := rawCommand(args, private, now)
		if w := foldVi(args[0]); w == rawAll || w == "huy" {
			if n := qClear(); n > 0 {
				s += fmt.Sprintf("\nĐã huỷ %d lượt đang chờ trong nhóm. Lượt đang in thì bấm ⏸ Tạm dừng.", n)
			}
		}
		return s
	}
	s := rawCommand(nil, private, now)
	if list == "" {
		return s
	}
	return strings.TrimSpace(list + "\n\n" + s)
}
