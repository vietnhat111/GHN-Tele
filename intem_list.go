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
	listMin       = 2       // ít nhất ngần này dòng mã mới là danh sách
	listMax       = 1500    // mã / danh sách
	listTeamHour  = listMax // anh em trong nhóm: tem in / giờ, cả in lẻ
	listTTL       = 2 * time.Hour
	listKeep      = 300             // số thẻ nhớ cùng lúc
	listAhead     = 4               // lấy sẵn trước máy in ngần này tem
	listEditEvery = 6 * time.Second // Telegram hạn chế sửa tin dồn dập
	listGiveUp    = 5               // ngần này mã liền không lấy được tem → lỗi chung, dừng
	listLong      = time.Minute     // in lâu hơn thế thì nhắn tin mới lúc xong
	listNameMax   = 12              // số mã kể tên trong tin

	listGo, listRest, listStop, listDrop, listRush, listResume = "in", "con", "dung", "bo", "gap", "chay"

	listOld = "Nút này cũ rồi, gửi lại mã giúp em nha."
)

// listText: danh sách đọc được từ tin nhắn.
type listText struct {
	Codes []string // đúng thứ tự, đã bỏ trùng
	Dup   int      // số dòng trùng đã bỏ
	Twice []string // các mã gửi trùng
	Bad   []string // dòng không phải mã đơn
	Parts []string // đơn gửi bằng mã kiện (_1, _2…): in 1 lần đủ cả đơn
	Via   string   // tên điện thoại gửi danh sách qua Bluetooth
	More  bool     // điện thoại còn đang gửi thêm
	Pace  string   // điện thoại gửi mất bao lâu, chậm ở đâu
	Miss  int      // số tem điện thoại gửi mà không đọc được mã
	Shots int      // đọc từ ngần này ảnh chụp
	Blank int      // số ảnh không thấy mã
}

// listParse: thuần. Tin là danh sách khi có từ listMin mã. Mỗi dòng 1 mã; tin trơn thì 1 dòng nhiều mã cách nhau
// bằng dấu cách, dấu phẩy cũng nhận (2.140.6), miễn MỌI chữ trên dòng đó đều là mã đúng dạng GHN (codeSure):
// câu nói thường có lẫn 1 mã, biển số, giờ giấc không lọt vào.
// cmd = tin bắt đầu bằng /in: nhận cả dòng sai (để báo lại). Tin trơn thì phải chắc hơn: mã theo luật chặt
// của orderCode và ít nhất 4/5 số mã gửi là mã đúng.
func listParse(text string, cmd bool) (l listText, ok bool) {
	seen := map[string]bool{}
	lines, merged := 0, 0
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
			if cmd || !allSure(f) {
				return l, false
			}
			for i := range f {
				f[i] = strings.Trim(f[i], ".")
			}
		}
		for _, tok := range f {
			lines++
			c := orderCode(tok, cmd)
			if codeFault(tok) != "" { // nhìn đã biết sai: không hỏi GHN cho mất công
				c = ""
			}
			raw := strings.ToUpper(tok)
			if _, part := codeSplit(raw); part > 0 && c != "" && !seen[raw] { // kiện khác của đơn đã có: không phải gửi trùng
				seen[raw] = true
				if !slices.Contains(l.Parts, c) {
					l.Parts = append(l.Parts, c)
				}
				if seen[c] {
					merged++
					continue
				}
			}
			switch {
			case c == "":
				if !seen[tok] {
					seen[tok] = true
					l.Bad = append(l.Bad, tok)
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
	}
	good := len(l.Codes) + l.Dup + merged
	return l, good >= listMin && len(l.Codes) > 0 && (cmd || good*5 >= lines*4)
}

// allSure: thuần — mọi chữ trên dòng đều là mã đúng dạng GHN, đủ độ dài (cho phép dấu chấm cuối).
func allSure(toks []string) bool {
	for _, t := range toks {
		c := orderCode(strings.Trim(t, "."), false)
		if c == "" || !codeSure(c) {
			return false
		}
	}
	return true
}

// printJob: 1 lượt in (1 hay nhiều mã): đang hiện nút, đang chờ hoặc đang in.
type printJob struct {
	ID      string
	L       listText
	Rest    []string // các mã hôm nay chưa in
	Name    string   // ai gửi / ai bấm in
	From    string   // id Telegram của người đó
	At      time.Time
	Note    string        // cuộn giấy không đủ…
	Printed []printedCode // các mã hôm nay đã in
	open    bool          // đang mở danh sách mã trên thẻ
	page    int

	// hàng đợi (intem_hang.go), giữ bằng listMu
	state  jobState
	codes  []string // các mã sẽ in
	again  bool     // đã đồng ý in lại mã in rồi
	rush   bool     // được chen lên trước
	rushBy string   // ai cho chen
	queued time.Time
	done   int
	last   string   // tem vừa ra
	mixed  []string // tem người khác chen vào giữa
	cfg    Config
	to     chatTarget
	src    []int64   // các tin chứa danh sách, in đủ hết thì xoá
	all    []string  // cả danh sách lúc bấm in, kể cả phần đã in ở lượt trước
	long   bool      // phần còn lại của lượt bị dừng: giữ tới hết ngày
	base   int       // số mã đã xong ở các đoạn trước của lượt này
	began  time.Time // bắt đầu in đoạn này
	cut    string    // ai bấm xoá lúc đang in
	back   bool      // in lại mấy tem cuối trước khi chạy tiếp
	tagged bool      // đã in tem ngăn
	quiet  bool      // bấm từ trạm in: không nhắn Telegram, có chuyện thì báo ở cửa sổ trạm
	cardID int64     // tin có nút In tiếp (giữ listMu)
	hold   bool      // có mã lỗi hay chưa chắc: giữ tin lại để dò
	run    []string  // các mã thật sự đưa ra máy in, bỏ mã vừa in xong
	at     int       // vị trí tem kế tiếp trong run
	live   bool      // tem run[at] đang ở máy in
	liveAt time.Time // … từ lúc nào
	unsure string    // tem in dở lúc bot tắt lần trước
	asked  bool      // đã hỏi in tiếp sau khi mở lại
	taken  bool      // đã có người bấm in: không thêm mã vào lượt này nữa

	msg   sync.Mutex // giữ msgID và thứ tự sửa tin
	msgID int64
}

var (
	listMu   sync.Mutex
	listSeq  int
	listJobs = map[string]*printJob{}
	listHits []listHit
	listWG   sync.WaitGroup // test chờ
)

type listHit struct {
	at time.Time
	n  int
}

func listPut(j *printJob, now time.Time) {
	tabWarm()
	listMu.Lock()
	defer listMu.Unlock()
	listSeq++
	j.ID, j.At = strconv.FormatInt(now.Unix(), 36)+"-"+strconv.Itoa(listSeq), now
	listJobs[j.ID] = j
	for len(listJobs) > listKeep {
		old := ""
		for k, x := range listJobs {
			if x.state == jobCard && !x.long && x != j && (old == "" || x.At.Before(listJobs[old].At)) {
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

// listBadLines: thuần — dòng không phải mã đơn, kèm sai ở đâu nếu biết.
func listBadLines(bad []string) string {
	var s []string
	for i, c := range bad {
		if i == listNameMax {
			s = append(s, fmt.Sprintf("và %d dòng khác", len(bad)-i))
			break
		}
		t := "<code>" + esc(clip(c, 24)) + "</code>"
		if why := codeFault(c); why != "" {
			t += " " + why
		}
		s = append(s, t)
	}
	return fmt.Sprintf("⚠️ Bỏ qua %d dòng không phải mã đơn: %s", len(bad), strings.Join(s, "; "))
}

// listSkipped: thuần — các dòng bị bỏ khi đọc danh sách, kể rõ mã nào.
func listSkipped(l listText) (out []string) {
	if l.Miss > 0 {
		out = append(out, fmt.Sprintf("⚠️ Có <b>%d tem</b> trong app em không đọc được mã, đếm lại giúp em.", l.Miss))
	}
	if l.Blank > 0 && l.Shots > 1 {
		out = append(out, fmt.Sprintf("⚠️ Có <b>%d ảnh</b> em không đọc được mã, chụp lại gần hơn giúp em.", l.Blank))
	}
	if l.Dup > 0 {
		out = append(out, fmt.Sprintf("♊ Đã bỏ %d dòng trùng: %s", l.Dup, listNames(l.Twice)))
	}
	if len(l.Parts) > 0 {
		out = append(out, "🔢 Mã có số kiện, em in 1 lần đủ các kiện của đơn: "+listNames(l.Parts))
	}
	if len(l.Bad) > 0 {
		out = append(out, listBadLines(l.Bad))
	}
	return out
}

const notPrinted = " · chưa in hôm nay" // có dòng này thì tin đủ rộng, Telegram không cắt chữ trên nút

func listCardText(j *printJob) string {
	n := len(j.L.Codes)
	l := []string{fmt.Sprintf("📋 <b>Danh sách %d tem</b> · %s → %s", n, esc(j.L.Codes[0]), esc(j.L.Codes[n-1]))}
	if n == 1 {
		l[0] = "📦 <b>" + esc(j.L.Codes[0]) + "</b>"
		if len(j.Printed) == 0 {
			l[0] += notPrinted
		}
	}
	if j.L.Via != "" {
		l = append([]string{"📱 Nhận từ điện thoại <b>" + esc(j.L.Via) + "</b>"}, l...)
	}
	if j.L.Shots > 0 {
		l = append([]string{photoHead(j.L)}, l...)
	}
	l = append(l, listSkipped(j.L)...)
	warn := justPrinted(j.Printed, n, j.At)
	if warn != "" {
		l = append(l, warn)
	}
	if warn == "" || n > 1 { // 1 mã thì dòng nhắc đã kể đủ ai in, lúc nào
		l = append(l, printedLines(j.Printed, n == 1)...)
	}
	if j.Note != "" {
		l = append(l, j.Note)
	}
	if j.L.Pace != "" {
		l = append(l, j.L.Pace)
	}
	if j.L.More {
		l = append(l, "📥 Đang nhận thêm, đợi đủ số rồi hãy bấm in.")
	}
	if j.open && n > 1 {
		l = append(l, "", codePage(j.L.Codes, j.Printed, j.page))
	}
	return strings.Join(l, "\n")
}

func listCardKeys(j *printJob) map[string]interface{} {
	n, rest := len(j.L.Codes), len(j.Rest)
	data := func(act string) string { return listPrefix + j.ID + ":" + act }
	if n == 1 {
		text := "🖨 In"
		if rest == 0 {
			text = "🖨 In lại"
		}
		return kb([]btn{{text, data(listGo)}, photoBtn(j.L.Codes[0], j.From)})
	}
	first := []btn{{fmt.Sprintf("🖨 In %d tem", n), data(listGo)}}
	switch {
	case rest == 0:
		first[0].Text = fmt.Sprintf("🖨 In lại cả %d tem", n)
	case rest < n:
		first = []btn{{fmt.Sprintf("🖨 In %d tem chưa in", rest), data(listRest)}, {fmt.Sprintf("In cả %d", n), data(listGo)}}
	}
	view := btn{"📋 Xem mã", data(listView + "0")}
	if j.open {
		view = btn{"🔼 Thu gọn", data(listFold)}
	}
	rows := [][]btn{first}
	if r := j.viewRow(); r != nil {
		rows = append(rows, r)
	}
	return kb(append(rows, []btn{view, {"✖️ Bỏ", data(listDrop)}})...)
}

// listResult: kết quả in 1 danh sách.
type listResult struct {
	Total, Done, Queued int
	One                 string   // lượt chỉ có 1 mã này
	Halt                bool     // máy in có chuyện → cả hàng dừng
	Skipped             int      // mã người khác vừa in, không in nữa
	Old                 bool     // chờ quá lâu, bỏ
	Redo                int      // mã hôm nay đã ra giấy rồi, lượt này in thêm lần nữa
	Bad                 []string // không lấy được tem
	BadWhy              []string // lý do của từng mã đó
	Skip                []string // dòng bỏ qua khi đọc danh sách (HTML)
	Unsure              []string
	Why                 string   // vì sao dừng giữa chừng (HTML)
	Rest                []string // chưa in
	Cut                 bool     // bị xoá lúc đang in, không in phần còn lại
	Held                bool     // dừng vì có người bấm Tạm dừng
	Took                time.Duration
	Sheets              int       // số tờ giấy
	Many                []manyTem // mã GHN trả trên 1 tờ
}

// manyTem: mã ra trên 1 tờ và số tờ của nó.
type manyTem struct {
	code string
	n    int
}

// add: ghi nhận 1 mã vừa in xong.
func (r *listResult) add(s temShot) {
	r.Sheets += len(s.pages())
	if n := len(s.pages()); n > 1 {
		r.Many = append(r.Many, manyTem{s.code, n})
	}
}

// sheetLine: thuần — danh sách ra bao nhiêu tờ, mã nào nhiều tờ (số tờ trong ngoặc). Rỗng = mỗi đơn 1 tờ.
func (r listResult) sheetLine() string {
	if len(r.Many) == 0 {
		return ""
	}
	var s []string
	for i, m := range r.Many {
		if i == listNameMax {
			s = append(s, fmt.Sprintf("và %d mã khác", len(r.Many)-i))
			break
		}
		s = append(s, fmt.Sprintf("<code>%s</code> (%d)", esc(m.code), m.n))
	}
	return fmt.Sprintf("📦 %d đơn ra <b>%d tờ</b>, nhiều tờ: %s", r.Done+r.Queued, r.Sheets, strings.Join(s, ", "))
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
	var odd []string
	for _, c := range bad {
		if codeDoubt(c) {
			odd = append(odd, c)
		}
	}
	if len(odd) > 0 {
		out = append(out, "🔎 Xem lại "+listNames(odd)+": mã GR ít khi có chữ I, J, O, S, Z hay số 0, 1, 2, 5, dễ là gõ nhầm.")
	}
	return out
}

func listDoneText(r listResult, name string) string {
	switch {
	case r.Old:
		return fmt.Sprintf("⌛ %d tem của %s chờ quá 2 giờ nên em không in nữa. Còn cần thì gửi lại nha.", r.Total, esc(name))
	case r.Total == 0:
		return strings.Join(append([]string{"👌 <b>Không có tem nào phải in</b> cho " + esc(name)}, r.Skip...), "\n")
	}
	head, redo := "✅ <b>In xong danh sách", r.Redo > 0 && r.Redo >= r.Total
	if redo {
		head = "♻️ <b>In lại xong danh sách"
	}
	if r.Cut {
		head = "✖️ <b>Đã bỏ giữa chừng, danh sách"
	} else if r.Why != "" || len(r.Rest) > 0 {
		head = "⏸ <b>Tạm dừng danh sách"
	} else if r.Done+r.Queued == 0 {
		head = "⚠️ <b>Chưa in được danh sách"
	} else if len(r.Bad)+len(r.Unsure) > 0 {
		head = "⚠️ <b>In còn thiếu, danh sách"
	}
	l := []string{fmt.Sprintf("%s của %s</b>: %d/%d đơn · %s", head, esc(name), r.Done+r.Queued, r.Total, durVi(max(r.Took, time.Minute)))}
	sheets := r.sheetLine()
	if r.One != "" && r.Done == 1 {
		l[0] = "✅ Đã in <b>"
		if redo {
			l[0] = "♻️ Đã in lại <b>"
		}
		l[0] += esc(r.One) + "</b> cho " + esc(name)
		if r.Sheets > 1 {
			l[0] += fmt.Sprintf(" · <b>%d tờ</b>", r.Sheets)
		}
		sheets = ""
	}
	if r.Why != "" {
		l = append(l, r.Why)
	}
	if sheets != "" {
		l = append(l, sheets)
	}
	if r.Redo > 0 && !redo {
		l = append(l, fmt.Sprintf("♻️ Trong đó %d mã là in lại.", r.Redo))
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

// listPlain: tin trơn chỉ có mã đơn (1 mã, mỗi dòng 1 mã, hay nhiều mã cách nhau bằng dấu cách) → hiện nút in. false = tin khác.
func listPlain(cfg Config, m *tgIncoming, now time.Time) bool {
	return listPlainOf(cfg, m, []int64{int64(m.MessageID)}, now)
}

// listPlainOf: ids = các tin đã nối thành m.
func listPlainOf(cfg Config, m *tgIncoming, ids []int64, now time.Time) bool {
	chat := rawIDString(m.Chat.ID)
	if cfg.StationKey == "" || !canPrint(cfg, m.From, chat) {
		return false
	}
	l, ok := listParse(m.Text, false)
	if c := oneCode(m.Text); c != "" {
		l, ok = listText{Codes: []string{c}}, true
	}
	if !ok {
		return false
	}
	who := inWho(cfg, m, ids)
	who.inTeam = chat == cfg.TelegramChat
	safeGo("danh sách in", func() {
		if r := listOpen(freshCfg(cfg), who, l, false, false, now); r != "" {
			_ = sendTelegramAt(cfg, who.chat, r, true)
		}
	})
	return true
}

// listOpen: nhận 1 lượt in. direct = xếp hàng in luôn nếu không có gì phải hỏi. again = mã in rồi vẫn in.
// Trả câu nhắn, "" = đã tự gửi tin.
func listOpen(cfg Config, who intemWho, l listText, direct, again bool, now time.Time) string {
	if cfg.StationKey == "" {
		return "🖨 In theo danh sách cần có trạm in. " + stationHelp
	}
	n := len(l.Codes)
	if n > listMax {
		return fmt.Sprintf("📋 Danh sách %d mã dài quá, mỗi lần tối đa %d mã. Chia ra gửi giúp em nha.", n, listMax)
	}
	if who.name == "" {
		who.name = "chủ app"
	}
	j := &printJob{L: l, Name: who.name, From: who.from, cfg: cfg, to: who.chat}
	j.setPrinted(loadSoIn(), now)
	if n > 1 { // 1 tem thì khỏi hỏi cuộn giấy, đỡ phải chờ
		j.src = who.msgs
		j.Note = listPaper(cfg, n)
	}
	listPut(j, now)
	if direct && len(l.Bad) == 0 && (again || len(j.Rest) == n) && j.Note == "" {
		j.codes, j.again = l.Codes, again
		msg := qSubmit(j, who.owner, now)
		if msg == "" {
			return ""
		}
		j.Note = "⏳ " + esc(strings.TrimPrefix(msg, "⏳ ")) // chưa nhận được: nói rõ vì sao còn phải bấm
	}
	j.say(cfg, listCardText(j), listCardKeys(j))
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
	owner, from, msgID := isOwner(cfg, cb.From), rawIDString(cb.From.ID), int64(cb.Message.MessageID)
	listMu.Lock()
	j := listJobs[id]
	running := j != nil && j.state == jobRun
	listMu.Unlock()
	if act == listFold || strings.HasPrefix(act, listView) {
		answer(viewCard(cfg, j, act, msgID, now))
		return
	}
	if strings.HasPrefix(act, doneView) {
		answer(doneCallback(cfg, id, act, chat, msgID))
		return
	}
	switch act {
	case listStop:
		if !running {
			answer("Danh sách này không còn in nữa.")
			return
		}
		qHold(friendlyName(cb.From.display()))
		boardKick()
		answer("⏸ Em dừng sau tem đang in. Bấm In tiếp mới chạy lại.")
	case listKeptGo, listKeptDrop:
		answer(keptCallback(cfg, act, chat, msgID, from, owner, now))
	case listResume:
		if !qResume(cfg) {
			answer("Không còn lượt nào đang chờ.")
			return
		}
		answer("🖨 Em in tiếp…")
	case listRush:
		if msg := qRush(j, friendlyName(cb.From.display())); msg != "" {
			answer(msg)
			return
		}
		boardKick()
		if why, _ := qPaused(); why != "" {
			answer("⚡ Máy in đang dừng, bấm In tiếp là lượt này in trước.")
			return
		}
		answer("⚡ Em in ngay sau tem đang in.")
	case listDrop:
		if msg := qDrop(id, from, owner); msg != "" {
			answer(msg)
			return
		}
		qSave()
		cardsKick()
		answer("Đã bỏ.")
		cardForget(chat.chat, msgID)
		listEdit(cfg, chat, msgID, "✖️ Đã bỏ, không in.", nil)
	case listGo, listRest:
		if j == nil {
			answer(listOld)
			return
		}
		if msg := cardGo(cfg, j, act, chat, from, friendlyName(cb.From.display()), owner, now); msg != "" {
			answer(msg)
			return
		}
		answer("🖨 Em nhận rồi…")
	default:
		answer("")
	}
}

// cardGo: đưa 1 thẻ mã vào hàng in. msg khác rỗng = chưa nhận.
func cardGo(cfg Config, j *printJob, act string, to chatTarget, from, name string, owner bool, now time.Time) string {
	listMu.Lock()
	if j.state == jobCard && !j.long && notSender(j.From, from, owner) {
		listMu.Unlock()
		return notYours
	}
	if j.state == jobCard {
		j.codes, j.again = j.L.Codes, j.again || len(j.Rest) < len(j.L.Codes)
		if act == listRest {
			j.codes, j.again = j.Rest, false
		}
		j.cfg, j.to, j.taken = cfg, to, true
		if j.From == "" && !j.long { // danh sách từ điện thoại: của người bấm. Chủ app bấm giúp thì vẫn là của người gửi
			j.From = from
			if name != "" {
				j.Name = name
			}
		}
	}
	listMu.Unlock()
	msg := qSubmit(j, owner, now)
	if msg != "" {
		listMu.Lock()
		j.taken = j.state != jobCard
		listMu.Unlock()
	}
	cardsKick()
	return msg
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

// between: gọi trước khi in codes[i] (cho lượt gấp chen vào), trả lý do nếu phải dừng.
// who: tên ghi vào sổ in.
// listRun: lấy tem và in xen kẽ: trong lúc máy in chạy thì tem sau đã được lấy sẵn. Giữ đúng thứ tự.
func listRun(cfg Config, who string, codes []string, step func(done int, code string), between func(i int) string) (res listResult) {
	res.Total = len(codes)
	ready, quit := make(chan fetchedTem, listAhead), make(chan struct{})
	var fetching sync.WaitGroup
	fetching.Add(1)
	safeGo("lấy tem danh sách", func() {
		defer fetching.Done()
		defer close(ready)
		for i, c := range codes {
			it := fetchedTem{i: i, shot: temShot{code: c}}
			if s, err := temGet(freshCfg(cfg), c); err != nil {
				it.err = err
			} else {
				it.shot = s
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
		it, ok := <-ready
		if !ok {
			if at < len(codes) { // luồng lấy tem chết giữa chừng
				res.Rest, res.Why = codes[at:], "⚠️ Em gặp lỗi lạ lúc lấy tem."
			}
			return res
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
		if why := between(it.i); why != "" {
			res.Rest, res.Why, res.Halt = codes[it.i:], why, true
			return res
		}
		intemMu.Lock()
		r := stationPrint(freshCfg(cfg), who, []temShot{it.shot}, true, time.Now())
		intemMu.Unlock()
		res.Done += len(r.Done)
		res.Queued += len(r.Queued)
		res.Unsure = append(res.Unsure, r.Unsure...)
		if len(r.Done)+len(r.Queued) == 0 { // máy in có chuyện → dừng, không đốt giấy
			at = it.i
			if len(r.Unsure) > 0 {
				at++ // có thể đã ra giấy: không tự in lại
			}
			res.Rest, res.Why, res.Halt = codes[at:], strings.Join(r.Warn, "\n"), true
			return res
		}
		res.add(it.shot)
		at = it.i + 1
		step(res.Done+res.Queued, code)
	}
}
