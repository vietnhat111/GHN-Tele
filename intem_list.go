package main

// 📋 In theo danh sách (2.103.0): mỗi dòng 1 mã đơn → in lần lượt ra trạm in, đúng thứ tự, không gửi ảnh.
// «/in» kèm danh sách thì in luôn; chỉ gửi danh sách trơn thì hiện nút để bấm (đỡ in nhầm khi anh em gửi mã vì chuyện khác).
// Lõi thuần: listParse, listLeft, listCardText, listDoneText.

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	listPrefix    = "ds:"
	listMin       = 2   // ít nhất ngần này dòng mã mới là danh sách
	listMax       = 300 // mã / danh sách
	listTeamHour  = 400 // anh em trong nhóm: tem in / giờ, cả in lẻ
	listTTL       = 2 * time.Hour
	listKeep      = 30              // số danh sách nhớ cùng lúc
	listAhead     = 4               // lấy sẵn trước máy in ngần này tem
	listEditEvery = 6 * time.Second // Telegram hạn chế sửa tin dồn dập
	listGiveUp    = 5               // ngần này mã liền không lấy được tem → lỗi chung, dừng
	listLong      = time.Minute     // in lâu hơn thế thì nhắn tin mới lúc xong
	listNameMax   = 12              // số mã kể tên trong tin

	listGo, listRest, listStop, listDrop = "in", "con", "dung", "bo"
)

// listText: danh sách đọc được từ tin nhắn.
type listText struct {
	Codes []string // đúng thứ tự, đã bỏ trùng
	Dup   int      // số dòng trùng đã bỏ
	Twice []string // các mã gửi trùng
	Bad   []string // dòng không phải mã đơn
}

// listParse: thuần. Tin là danh sách khi có từ listMin dòng mã, mỗi dòng đúng 1 mã.
// cmd = tin bắt đầu bằng /in: nhận cả dòng sai (để báo lại). Tin trơn thì phải chắc hơn: mã theo luật chặt
// của orderCode và ít nhất 4/5 số dòng là mã.
func listParse(text string, cmd bool) (l listText, ok bool) {
	seen := map[string]bool{}
	lines := 0
	for i, s := range strings.Split(text, "\n") {
		f := strings.FieldsFunc(s, func(r rune) bool { return r == ' ' || r == '\t' || r == '\r' || r == ',' || r == ';' })
		if cmd && i == 0 && len(f) > 0 {
			f = f[1:] // «/in»
			if len(f) == 1 && orderCode(f[0], cmd) == "" {
				return l, false // «/in chu», «/in so»…
			}
		}
		if len(f) == 0 {
			continue
		}
		if len(f) > 1 {
			return l, false
		}
		lines++
		c := orderCode(f[0], cmd)
		switch {
		case c == "":
			if !seen[f[0]] {
				seen[f[0]] = true
				l.Bad = append(l.Bad, f[0])
			}
		case seen[c]:
			if l.Dup++; !slices.Contains(l.Twice, c) {
				l.Twice = append(l.Twice, c)
			}
		default:
			seen[c] = true
			l.Codes = append(l.Codes, c)
		}
	}
	good := len(l.Codes) + l.Dup
	return l, good >= listMin && len(l.Codes) > 0 && (cmd || good*5 >= lines*4)
}

// printJob: 1 danh sách đang chờ bấm nút hoặc đang in.
type printJob struct {
	ID   string
	L    listText
	Rest []string // các mã hôm nay chưa in
	Name string   // ai gửi
	At   time.Time
	Note string // cuộn giấy không đủ…

	stop chan struct{} // khác nil = đang in
	once sync.Once
}

var (
	listMu   sync.Mutex
	listSeq  int
	listJobs = map[string]*printJob{}
	listNow  *printJob // đang in; mỗi lúc 1 danh sách
	listHits []listHit
	listWG   sync.WaitGroup // test chờ
)

type listHit struct {
	at time.Time
	n  int
}

func listIdle() bool {
	listMu.Lock()
	defer listMu.Unlock()
	return listNow == nil
}

func listPut(j *printJob, now time.Time) {
	listMu.Lock()
	defer listMu.Unlock()
	listSeq++
	j.ID, j.At = strconv.FormatInt(now.Unix(), 36)+"-"+strconv.Itoa(listSeq), now
	listJobs[j.ID] = j
	for len(listJobs) > listKeep {
		old := ""
		for k, x := range listJobs {
			if x != listNow && x != j && (old == "" || x.At.Before(listJobs[old].At)) {
				old = k
			}
		}
		if old == "" {
			break
		}
		delete(listJobs, old)
	}
}

// listSpend: trừ n tem vào hạn mức mỗi giờ của nhóm. msg khác rỗng = hết hạn mức.
func listSpend(owner bool, n int, now time.Time) string {
	listMu.Lock()
	defer listMu.Unlock()
	return listSpendLocked(owner, n, now)
}

func listSpendLocked(owner bool, n int, now time.Time) string {
	if owner {
		return ""
	}
	used := 0
	keep := listHits[:0]
	for _, h := range listHits {
		if now.Sub(h.at) < time.Hour {
			keep = append(keep, h)
			used += h.n
		}
	}
	if listHits = keep; used+n > listTeamHour {
		return fmt.Sprintf("⏳ Nhóm đã in %d tem trong 1 giờ qua, chờ chút rồi in tiếp nha.", used)
	}
	listHits = append(listHits, listHit{now, n})
	return ""
}

// listTake: giữ máy in cho danh sách này. msg khác rỗng = chưa in được.
func listTake(id string, owner bool, n int, now time.Time) (j *printJob, msg string) {
	listMu.Lock()
	defer listMu.Unlock()
	j = listJobs[id]
	switch {
	case j == nil || now.Sub(j.At) > listTTL:
		return nil, "Danh sách này cũ rồi, gửi lại giúp em nha."
	case listNow == j:
		return nil, "Em đang in danh sách này rồi."
	case listNow != nil:
		return nil, "Em đang in danh sách của " + listNow.Name + ", xong rồi bấm lại nha."
	}
	if msg = listSpendLocked(owner, n, now); msg != "" {
		return nil, msg
	}
	j.stop, j.once = make(chan struct{}), sync.Once{}
	listNow = j
	return j, ""
}

// listLeft: thuần — bỏ các mã đã ra giấy trong ngày.
func listLeft(codes []string, log []soInLine, now time.Time) []string {
	done := map[string]bool{}
	for _, x := range soInDay(log, now) {
		if !x.Fail {
			done[x.Code] = true
		}
	}
	var out []string
	for _, c := range codes {
		if !done[c] {
			out = append(out, c)
		}
	}
	return out
}

func listNames(l []string) string {
	s := make([]string, 0, listNameMax)
	for i, c := range l {
		if i == listNameMax {
			return strings.Join(s, ", ") + fmt.Sprintf(" và %d mã khác", len(l)-i)
		}
		s = append(s, "<code>"+esc(clip(c, 24))+"</code>")
	}
	return strings.Join(s, ", ")
}

// listSkipped: thuần — các dòng bị bỏ khi đọc danh sách, kể rõ mã nào.
func listSkipped(l listText) (out []string) {
	if l.Dup > 0 {
		out = append(out, fmt.Sprintf("♊ Đã bỏ %d dòng trùng: %s", l.Dup, listNames(l.Twice)))
	}
	if len(l.Bad) > 0 {
		out = append(out, fmt.Sprintf("⚠️ Bỏ qua %d dòng không phải mã đơn: %s", len(l.Bad), listNames(l.Bad)))
	}
	return out
}

func listCardText(j *printJob) string {
	n := len(j.L.Codes)
	l := []string{fmt.Sprintf("📋 <b>Danh sách %d tem</b> · %s → %s", n, esc(j.L.Codes[0]), esc(j.L.Codes[n-1]))}
	if n == 1 {
		l[0] = "🖨 In tem <b>" + esc(j.L.Codes[0]) + "</b>?"
	}
	l = append(l, listSkipped(j.L)...)
	if k := n - len(j.Rest); k > 0 {
		l = append(l, fmt.Sprintf("♻️ %d mã hôm nay đã in rồi.", k))
	}
	if j.Note != "" {
		l = append(l, j.Note)
	}
	return strings.Join(l, "\n")
}

func listCardKeys(j *printJob) map[string]interface{} {
	n, rest := len(j.L.Codes), len(j.Rest)
	data := func(act string) string { return listPrefix + j.ID + ":" + act }
	first := []btn{{fmt.Sprintf("🖨 In %d tem", n), data(listGo)}}
	switch {
	case rest == 0:
		first[0].Text = fmt.Sprintf("🖨 In lại cả %d tem", n)
		if n == 1 {
			first[0].Text = "🖨 In lại 1 tem"
		}
	case rest < n:
		first = []btn{{fmt.Sprintf("🖨 In %d tem chưa in", rest), data(listRest)}, {fmt.Sprintf("In cả %d", n), data(listGo)}}
	}
	return kb(first, []btn{{"✖️ Bỏ", data(listDrop)}})
}

// listResult: kết quả in 1 danh sách.
type listResult struct {
	Total, Done, Queued int
	One                 string   // danh sách chỉ có 1 mã này
	Bad                 []string // không lấy được tem
	BadWhy              []string // lý do của từng mã đó
	Skip                []string // dòng bỏ qua khi đọc danh sách (HTML)
	Unsure              []string
	Why                 string   // vì sao dừng giữa chừng (HTML)
	Rest                []string // chưa in
	Took                time.Duration
}

// listBadText: thuần — các mã không lấy được tem, gom theo lý do.
func listBadText(bad, why []string) (out []string) {
	by, order := map[string][]string{}, []string(nil)
	for i, c := range bad {
		if by[why[i]] == nil {
			order = append(order, why[i])
		}
		by[why[i]] = append(by[why[i]], c)
	}
	for _, w := range order {
		out = append(out, fmt.Sprintf("⚠️ %d mã không lấy được tem: %s (%s)", len(by[w]), listNames(by[w]), esc(w)))
	}
	return out
}

func listDoneText(r listResult, name string) string {
	head := "✅ <b>In xong danh sách"
	if r.Why != "" || len(r.Rest) > 0 {
		head = "⏸ <b>Dừng in danh sách"
	} else if r.Done+r.Queued == 0 {
		head = "⚠️ <b>Chưa in được danh sách"
	} else if len(r.Bad)+len(r.Unsure) > 0 {
		head = "⚠️ <b>In còn thiếu, danh sách"
	}
	l := []string{fmt.Sprintf("%s của %s</b>: %d/%d tem · %s", head, esc(name), r.Done+r.Queued, r.Total, durVi(max(r.Took, time.Minute)))}
	if r.One != "" && r.Done == 1 {
		l[0] = "✅ Đã in tem <b>" + esc(r.One) + "</b>"
	}
	if r.Why != "" {
		l = append(l, r.Why)
	}
	if r.Queued > 0 {
		l = append(l, fmt.Sprintf("Có %d tem máy in chưa báo xong, nhìn giấy giúp em.", r.Queued))
	}
	if len(r.Unsure) > 0 {
		l = append(l, "⚠️ Mất liên lạc lúc in "+listNames(r.Unsure)+", tem này có thể đã ra rồi.")
	}
	if len(r.Bad) > 0 {
		l = append(l, listBadText(r.Bad, r.BadWhy)...)
	}
	l = append(l, r.Skip...)
	if len(r.Rest) > 0 {
		l = append(l, fmt.Sprintf("Còn %d tem chưa in, từ <code>%s</code>.", len(r.Rest), esc(r.Rest[0])))
	}
	return strings.Join(l, "\n")
}

// canPrint: ai được in tem — chủ app; anh em trong nhóm kho khi đã /in nhom bat.
func canPrint(cfg Config, from *tgUser, chatID string) bool {
	return isOwner(cfg, from) || cfg.PrintGroup && cfg.TelegramChat != "" && chatID == cfg.TelegramChat && from != nil && !from.IsBot
}

// listPlain: tin trơn toàn mã đơn, mỗi dòng 1 mã → hiện nút in. false = không phải danh sách.
func listPlain(cfg Config, m *tgIncoming, now time.Time) bool {
	chat := rawIDString(m.Chat.ID)
	if cfg.StationKey == "" || !canPrint(cfg, m.From, chat) {
		return false
	}
	l, ok := listParse(m.Text, false)
	if !ok {
		return false
	}
	who := intemWho{chat: chatTarget{chat: chat, thread: m.MessageThreadID}, owner: isOwner(cfg, m.From), inTeam: chat == cfg.TelegramChat, name: friendlyName(m.From.display())}
	safeGo("danh sách in", func() {
		if r := listOpen(freshCfg(cfg), who, l, false, now); r != "" {
			_ = sendTelegramAt(cfg, who.chat, r, true)
		}
	})
	return true
}

// listOpen: nhận danh sách. direct = in luôn nếu không có gì phải hỏi. Trả câu nhắn, "" = đã tự gửi tin.
func listOpen(cfg Config, who intemWho, l listText, direct bool, now time.Time) string {
	if cfg.StationKey == "" {
		return "🖨 In theo danh sách cần có trạm in. " + stationHelp
	}
	if n := len(l.Codes); n > listMax {
		return fmt.Sprintf("📋 Danh sách %d mã dài quá, mỗi lần tối đa %d mã. Chia ra gửi giúp em nha.", n, listMax)
	}
	if who.name == "" {
		who.name = "chủ app"
	}
	j := &printJob{L: l, Rest: listLeft(l.Codes, loadSoIn(), now), Name: who.name, Note: listPaper(cfg, len(l.Codes))}
	listPut(j, now)
	if direct && len(l.Bad) == 0 && len(j.Rest) == len(l.Codes) && j.Note == "" {
		_, msg := listTake(j.ID, who.owner, len(l.Codes), now)
		if msg == "" {
			listStart(cfg, j, l.Codes, who.chat, 0)
			return ""
		}
		j.Note = "⏳ " + esc(strings.TrimPrefix(msg, "⏳ ")) // chưa in được ngay: nói rõ vì sao còn phải bấm
	}
	p := tgSendParams(who.chat.chat, who.chat.thread, listCardText(j), true)
	p["reply_markup"] = listCardKeys(j)
	if err := tgCall(cfg.TelegramToken, "sendMessage", p); err != nil {
		logf("[in] Gửi nút in danh sách: %v", err)
	}
	return ""
}

// listPaper: cuộn giấy đang khai có đủ cho n tem không. Không hỏi được thì thôi.
func listPaper(cfg Config, n int) string {
	addr, key, r, err := stationOpen(cfg)
	if err != nil {
		return "⚠️ " + esc(upFirst(err.Error()))
	}
	if !r.OK && r.Msg != "" {
		return "⚠️ Trạm in báo: " + esc(r.Msg)
	}
	i, ok := rollAsk(addr, key, r.Ver)
	if !ok || i.Size == 0 || i.Left >= n {
		return ""
	}
	return fmt.Sprintf("🧻 Cuộn giấy còn khoảng %d tem, không đủ cho %d tem.", max(i.Left, 0), n)
}

func listCallback(cfg Config, cb *tgCallback, answer func(string), now time.Time) {
	chat := chatTarget{chat: rawIDString(cb.Message.Chat.ID), thread: cb.Message.MessageThreadID}
	if !canPrint(cfg, cb.From, chat.chat) {
		answer("🔒 Chưa được mở quyền in.")
		return
	}
	id, act, _ := strings.Cut(strings.TrimPrefix(cb.Data, listPrefix), ":")
	listMu.Lock()
	j, running := listJobs[id], false
	if j != nil {
		running = listNow == j
	}
	listMu.Unlock()
	switch act {
	case listStop:
		if !running {
			answer("Danh sách này không còn in nữa.")
			return
		}
		j.once.Do(func() { close(j.stop) })
		answer("⏹ Em dừng sau tem đang in.")
		return
	case listDrop:
		if running {
			answer("Em đang in danh sách này rồi.")
			return
		}
		listMu.Lock()
		delete(listJobs, id)
		listMu.Unlock()
		answer("Đã bỏ.")
		listEdit(cfg, chat, int64(cb.Message.MessageID), "✖️ Đã bỏ danh sách này, không in.", nil)
		return
	case listGo, listRest:
	default:
		answer("")
		return
	}
	var codes []string
	if j != nil {
		if codes = j.L.Codes; act == listRest {
			codes = j.Rest
		}
	}
	if _, msg := listTake(id, isOwner(cfg, cb.From), len(codes), now); msg != "" {
		answer(msg)
		return
	}
	answer("🖨 Đang in…")
	listStart(cfg, j, codes, chat, int64(cb.Message.MessageID))
}

func listEdit(cfg Config, to chatTarget, id int64, text string, keys map[string]interface{}) {
	p := map[string]interface{}{"chat_id": to.chat, "message_id": id, "text": text, "parse_mode": "HTML"}
	if keys != nil {
		p["reply_markup"] = keys
	}
	if err := tgCall(cfg.TelegramToken, "editMessageText", p); err != nil {
		logf("[in] Sửa tin danh sách: %v", err)
	}
}

// listStart: in ở nền (đã giữ máy bằng listTake). msgID = tin đang có nút; 0 = gửi tin mới.
func listStart(cfg Config, j *printJob, codes []string, to chatTarget, msgID int64) {
	listWG.Add(1)
	safeGo("in danh sách", func() {
		defer listWG.Done()
		res := listResult{Total: len(codes), Rest: codes, Why: "⚠️ Em gặp lỗi lạ giữa chừng."}
		start := time.Now()
		keys := kb([]btn{{"⏹ Dừng", listPrefix + j.ID + ":" + listStop}})
		show := func(n int) string {
			return fmt.Sprintf("🖨 Đang in danh sách của %s: <b>%d/%d</b> tem", esc(j.Name), n, len(codes))
		}
		defer func() { // kể cả khi lỗi lạ: nhả máy in, báo kết quả, cho in tiếp phần còn lại
			if len(codes) == 1 {
				res.One = codes[0]
			}
			res.Took, res.Skip = time.Since(start), listSkipped(j.L)
			if k := len(j.L.Codes) - len(codes); k > 0 {
				res.Skip = append(res.Skip, fmt.Sprintf("♻️ %d mã hôm nay đã in rồi, em không in lại.", k))
			}
			listMu.Lock()
			listNow = nil
			listMu.Unlock()
			text, more := listDoneText(res, j.Name), map[string]interface{}(nil)
			if len(res.Rest) > 0 {
				next := &printJob{L: listText{Codes: res.Rest}, Rest: res.Rest, Name: j.Name}
				listPut(next, time.Now())
				more = kb([]btn{{fmt.Sprintf("🖨 In tiếp %d tem", len(res.Rest)), listPrefix + next.ID + ":" + listGo}})
			}
			logf("[in] Danh sách %d tem: in %d, lỗi %d, còn %d", res.Total, res.Done+res.Queued, len(res.Bad), len(res.Rest))
			if msgID != 0 && res.Took < listLong && more == nil && len(res.Bad) == 0 {
				listEdit(cfg, to, msgID, text, nil)
				return
			}
			if msgID != 0 {
				listEdit(cfg, to, msgID, "🖨 Danh sách của "+esc(j.Name)+": kết quả ở tin dưới 👇", nil)
			}
			p := tgSendParams(to.chat, to.thread, text)
			if more != nil {
				p["reply_markup"] = more
			}
			if err := tgCall(cfg.TelegramToken, "sendMessage", p); err != nil {
				logf("[in] Báo kết quả danh sách: %v", err)
			}
		}()
		if msgID != 0 {
			listEdit(cfg, to, msgID, show(0), keys)
		} else {
			p := tgSendParams(to.chat, to.thread, show(0), true)
			p["reply_markup"] = keys
			if r, err := tgCallResult(cfg.TelegramToken, "sendMessage", p); err == nil {
				msgID = firstID(r)
			}
		}
		last := time.Now()
		res = listRun(cfg, codes, j.stop, func(n int) {
			if msgID != 0 && time.Since(last) >= listEditEvery {
				last = time.Now()
				listEdit(cfg, to, msgID, show(n), keys)
			}
		})
	})
}

func firstID(r json.RawMessage) int64 {
	if ids := msgIDs(r); len(ids) > 0 {
		return ids[0]
	}
	return 0
}

type fetchedTem struct {
	i    int
	shot temShot
	err  error
}

// listRun: lấy tem và in xen kẽ: trong lúc máy in chạy thì tem sau đã được lấy sẵn. Giữ đúng thứ tự.
func listRun(cfg Config, codes []string, stop <-chan struct{}, step func(done int)) (res listResult) {
	res.Total = len(codes)
	ready, quit := make(chan fetchedTem, listAhead), make(chan struct{})
	var fetching sync.WaitGroup
	fetching.Add(1)
	safeGo("lấy tem danh sách", func() {
		defer fetching.Done()
		defer close(ready)
		for i, c := range codes {
			it := fetchedTem{i: i, shot: temShot{code: c}}
			var link string
			if link, it.err = intemFetch(freshCfg(cfg), c); it.err == nil {
				it.shot.png, it.err = intemShot(link)
			}
			select {
			case ready <- it:
			case <-quit:
				return
			}
		}
	})
	defer fetching.Wait()
	defer close(quit)
	at, streak := 0, 0 // at: mã kế tiếp cần xử lý
	for {
		var it fetchedTem
		var ok bool
		select {
		case <-stop:
			res.Rest, res.Why = codes[at:], "Có người bấm dừng."
			return res
		case it, ok = <-ready:
		}
		if !ok {
			if at < len(codes) { // luồng lấy tem chết giữa chừng
				res.Rest, res.Why = codes[at:], "⚠️ Em gặp lỗi lạ lúc lấy tem."
			}
			return res
		}
		select { // vừa bấm dừng vừa có tem sẵn: dừng
		case <-stop:
			res.Rest, res.Why = codes[at:], "Có người bấm dừng."
			return res
		default:
		}
		code := it.shot.code
		if it.err != nil {
			logf("[in] Danh sách, tem %s: %v", code, it.err)
			res.Bad, res.BadWhy = append(res.Bad, code), append(res.BadWhy, it.err.Error())
			at = it.i + 1
			if streak++; streak >= listGiveUp {
				from := at - streak
				res.Bad, res.BadWhy = res.Bad[:len(res.Bad)-streak], res.BadWhy[:len(res.BadWhy)-streak]
				res.Rest, res.Why = codes[from:], fmt.Sprintf("⚠️ %d mã liền không lấy được tem: %s", streak, esc(it.err.Error()))
				return res
			}
			continue
		}
		streak = 0
		intemMu.Lock()
		r := stationPrint(freshCfg(cfg), []temShot{it.shot}, true, time.Now())
		intemMu.Unlock()
		res.Done += len(r.Done)
		res.Queued += len(r.Queued)
		res.Unsure = append(res.Unsure, r.Unsure...)
		if len(r.Done)+len(r.Queued) == 0 { // máy in có chuyện → dừng, không đốt giấy
			at = it.i
			if len(r.Unsure) > 0 {
				at++ // có thể đã ra giấy: không tự in lại
			}
			res.Rest, res.Why = codes[at:], strings.Join(r.Warn, "\n")
			return res
		}
		at = it.i + 1
		step(res.Done + res.Queued)
	}
}
