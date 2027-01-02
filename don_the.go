package main

// 🔎 Nút Tra đơn trên thẻ 1 mã (2.135.0). Bấm là thông tin đơn hiện ngay trong thẻ, không gửi thêm tin; in xong vẫn còn.
// 2.136.1: 3 nút 1 hàng, chữ gọn; chat riêng chủ app thêm dòng 👤, tự ẩn sau khachLife.
// Tra rồi thì nút đổi thành 📞 Số khách (chủ app bật bằng /don sdt bat): số hiện ở bảng nổi, chỉ người bấm thấy.
// Số khách: chỉ người gửi mã và chủ app, chỉ đơn giao ở kho mình (đã giao vẫn xem được, để gọi khi có khiếu nại), mỗi người donTelHour số / giờ,
// ghi sổ ai xem mã nào (không ghi số) rồi mới hiện. Số không nằm trong tin nào, không ghi đĩa, không ghi nhật ký, không đưa AI.
// Lõi thuần: donOnCard, donTelWhy, telShow, telTake.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	donCardPrefix = "tr:"
	donCardLook   = donCardPrefix + "tra"
	donCardTel    = donCardPrefix + "so"
	donCardKeep   = 200 // số thẻ nhớ cùng lúc

	donTelHour = 10 // số khách / người / giờ
	telLogKeep = 300
	telLogShow = 30
)

// donCard: 1 thẻ mã đang nằm trong chat. mu giữ cả lúc gọi Telegram để các lần sửa tin không giẫm nhau.
type donCard struct {
	mu   sync.Mutex
	code string
	from string // người gửi mã, rỗng = từ điện thoại qua Bluetooth
	at   time.Time
	d    *donInfo               // đã tra
	text string                 // chữ gốc của thẻ, chưa thêm thông tin đơn
	keys map[string]interface{} // nút gốc
	who  string                 // tên, số khách: chỉ ở chat riêng chủ app, tự ẩn lúc hide
	hide time.Time
}

var (
	donCardMu sync.Mutex
	donCards  = map[string]*donCard{} // chat|số tin
)

func donCardKey(chat string, msg int64) string { return chat + "|" + strconv.FormatInt(msg, 10) }

// donCardFor: thẻ của tin này, chưa có thì tạo.
func donCardFor(chat string, msg int64, code, from string, now time.Time) *donCard {
	donCardMu.Lock()
	defer donCardMu.Unlock()
	key := donCardKey(chat, msg)
	if c := donCards[key]; c != nil && c.code == code {
		return c
	}
	c := &donCard{code: code, from: from, at: now}
	donCards[key] = c
	for len(donCards) > donCardKeep {
		old := ""
		for k, x := range donCards {
			if x != c && (old == "" || x.at.Before(donCards[old].at)) {
				old = k
			}
		}
		delete(donCards, old)
	}
	return c
}

// donCardAt: thẻ người ta vừa bấm. Bot mới mở lại thì dựng từ thẻ in còn giữ.
func donCardAt(chat string, msg int64, now time.Time) *donCard {
	donCardMu.Lock()
	c := donCards[donCardKey(chat, msg)]
	donCardMu.Unlock()
	if c != nil {
		return c
	}
	listMu.Lock()
	var l []*printJob
	for _, j := range listJobs {
		if j.state == jobCard && !j.taken && j.to.chat == chat && len(j.L.Codes) == 1 {
			l = append(l, j)
		}
	}
	listMu.Unlock()
	for _, j := range l { // không giữ listMu: nơi khác khoá j.msg trước rồi mới tới listMu
		j.msg.Lock()
		same := j.msgID == msg
		j.msg.Unlock()
		if !same {
			continue
		}
		listMu.Lock()
		code, from, text, keys := j.L.Codes[0], j.From, listCardText(j), listCardKeys(j)
		listMu.Unlock()
		c = donCardFor(chat, msg, code, from, now)
		c.mu.Lock()
		if c.text == "" {
			c.text, c.keys = text, keys
		}
		c.mu.Unlock()
		return c
	}
	return nil
}

// donCardOn: chat này có nút tra đơn không. team = nhóm kho.
func donCardOn(cfg Config, chat string) (on, team bool) {
	team = cfg.TelegramChat != "" && chat == cfg.TelegramChat
	return team && cfg.DonGroup || !team && cfg.TelegramPersonal != "" && chat == cfg.TelegramPersonal, team
}

// donDress: thuần — chữ và nút của thẻ sau khi thêm phần tra đơn. who = dòng khách, chỉ có ở chat riêng chủ app.
// 2.142.0: thẻ 1 mã nào cũng một kiểu. Dòng đầu «📦 MÃ · trạng thái», rồi tuyến, cân nặng, dòng khách, cuối cùng là kết quả in.
// Nút đầu hàng luôn có: 🔎 Tra → 📞 Số (khi được xem số) → 🔄 Tra lại.
func donDress(cfg Config, chat, text string, keys map[string]interface{}, d *donInfo, who string) (string, map[string]interface{}) {
	on, team := donCardOn(cfg, chat)
	if d == nil {
		text = cardPlain(text)
	}
	if !on {
		return text, keys
	}
	b := btn{"🔎 Tra", donCardLook}
	if d != nil {
		text = donOnCard(text, *d, cfg.LocationID, who)
		b = btn{"🔄 Tra lại", donCardLook}
		if team && cfg.DonPhone && donTelWhy(*d, cfg.LocationID) == "" || !team && !strings.Contains(who, telMark) {
			b = btn{"📞 Số", donCardTel}
		}
	}
	rows, ok := keys["inline_keyboard"].([][]map[string]string)
	if b.Text == "" || !ok || len(rows) == 0 { // đang in thì thẻ không có nút
		return text, keys
	}
	mine := kb([]btn{b})["inline_keyboard"].([][]map[string]string)
	if last := rows[0][len(rows[0])-1]; strings.HasPrefix(last["callback_data"], menuPrefix+photoAct) { // 🖨 In, 👀 Tem: chung 1 hàng cho gọn
		mine[0] = append(mine[0], rows[0]...)
		rows = rows[1:]
	}
	return text, map[string]interface{}{"inline_keyboard": append(mine, rows...)}
}

const telMark = "📞"

// cardStates: đầu tin của lượt in 1 mã. Mã đơn được dời lên dòng đầu của thẻ, phần còn lại thành dòng kết quả in.
var cardStates = []string{"✅ Đã in", "♻️ Đã in lại", "🖨 Đang in tem"}

// cardResult: thuần — tin «✅ Đã in <b>MÃ</b> cho Nhật · 2 tờ…» → mã (còn thẻ đậm), dòng kết quả «✅ Đã in cho Nhật · 2 tờ», phần sau.
func cardResult(text string) (code, line, rest string, ok bool) {
	for _, st := range cardStates {
		tail, found := strings.CutPrefix(text, st+" <b>")
		if !found {
			continue
		}
		c, after, closed := strings.Cut(tail, "</b>")
		if !closed || c == "" || strings.Contains(c, "\n") {
			continue
		}
		line, rest, _ = strings.Cut(after, "\n")
		if rest != "" {
			rest = "\n" + rest
		}
		return "<b>" + c + "</b>", st + line, rest, true
	}
	return "", "", "", false
}

// cardPlain: thuần — thẻ chưa tra đơn cũng mở đầu bằng «📦 MÃ», kết quả in xuống dòng dưới.
func cardPlain(text string) string {
	if code, line, rest, ok := cardResult(text); ok {
		return "📦 " + code + "\n" + line + rest
	}
	return text
}

// donOnCard: thuần — chèn thông tin đơn vào thẻ: «📦 MÃ · trạng thái», tuyến và cân nặng, dòng khách, rồi mới tới kết quả in.
func donOnCard(text string, d donInfo, mine, who string) string {
	code := "<b>" + esc(d.Code) + "</b>"
	add := func(result, rest string, ask bool) string {
		l := []string{donTeam(d, mine, ask)}
		if who != "" {
			l = append(l, who)
		}
		if result != "" {
			l = append(l, result)
		}
		return strings.Join(l, "\n") + rest
	}
	if rest, ok := strings.CutPrefix(text, "📦 "+code); ok {
		return add("", strings.TrimPrefix(rest, notPrinted), true)
	}
	if c, line, rest, ok := cardResult(text); ok && c == code {
		return add(line, rest, false)
	}
	return add("", "\n"+text, false)
}

// single: mã của lượt in nếu lượt chỉ có 1 mã.
func (j *printJob) single() (code, from string) {
	listMu.Lock()
	defer listMu.Unlock()
	if len(j.L.Codes) != 1 {
		return "", ""
	}
	return j.L.Codes[0], j.From
}

// cardEdit: sửa thẻ 1 mã, giữ nguyên thông tin đơn đã tra.
func cardEdit(cfg Config, chat chatTarget, msg int64, code, from, text string, keys map[string]interface{}) {
	c := donCardFor(chat.chat, msg, code, from, time.Now())
	c.mu.Lock()
	defer c.mu.Unlock()
	c.text, c.keys = text, keys
	t, k := donDress(freshCfg(cfg), chat.chat, text, keys, c.d, c.who)
	listEdit(cfg, chat, msg, t, k)
}

// cardSent: nhớ thẻ 1 mã vừa gửi. text, keys = bản gốc.
func cardSent(chat string, msg int64, code, from, text string, keys map[string]interface{}, d *donInfo) {
	if msg == 0 {
		return
	}
	c := donCardFor(chat, msg, code, from, time.Now())
	c.mu.Lock()
	defer c.mu.Unlock()
	c.text, c.keys, c.d = text, keys, d
}

// cardForget: tin này không còn là thẻ mã nữa (đã bỏ, đã dời kết quả).
func cardForget(chat string, msg int64) {
	donCardMu.Lock()
	defer donCardMu.Unlock()
	delete(donCards, donCardKey(chat, msg))
}

// donTeamCallback: bấm 🔎 Tra đơn hoặc 📞 Số khách.
func donTeamCallback(cfg Config, cb *tgCallback, answer func(string), now time.Time) {
	chat := chatTarget{chat: rawIDString(cb.Message.Chat.ID), thread: cb.Message.MessageThreadID}
	msg, owner := int64(cb.Message.MessageID), isOwner(cfg, cb.From)
	on, team := donCardOn(cfg, chat.chat)
	if cb.From == nil || !on || !team && !owner {
		answer("🔒 Chủ app chưa mở tra đơn cho nhóm.")
		return
	}
	c := donCardAt(chat.chat, msg, now)
	if c == nil {
		answer(listOld)
		return
	}
	switch {
	case !team: // chat riêng chủ app: kèm tên, số khách ngay trong thẻ
		ownCardCallback(cfg, cb, c, chat, msg, answer, now)
	case cb.Data == donCardLook:
		aiWG.Add(1)
		safeGo("tra đơn trên thẻ", func() {
			defer aiWG.Done()
			cfg := freshCfg(cfg)
			d, err := donGet(cfg, c.code, owner, now)
			if err != nil {
				answer("⚠️ " + err.Error())
				return
			}
			c.mu.Lock()
			defer c.mu.Unlock()
			old, _ := donDress(cfg, chat.chat, c.text, c.keys, c.d, "")
			had := c.d != nil
			c.d = &d
			t, k := donDress(cfg, chat.chat, c.text, c.keys, c.d, "")
			if had && t == old { // 🔄 Tra lại mà đơn chưa đổi gì: khỏi sửa tin
				answer("Đơn chưa có gì mới.")
				return
			}
			answer("")
			listEdit(cfg, chat, msg, t, k)
		})
	case cb.Data == donCardTel:
		who := rawIDString(cb.From.ID)
		switch {
		case !cfg.DonPhone:
			answer("🔒 Chủ app đang tắt xem số khách.")
			return
		case !owner && who != c.from:
			answer(notYours)
			return
		}
		name := friendlyName(cb.From.display())
		aiWG.Add(1)
		safeGo("số khách", func() {
			defer aiWG.Done()
			tel, why := donTel(freshCfg(cfg), c.code, who, name, owner, now)
			if why != "" {
				telPopup(cfg, cb.ID, "⚠️ "+why+"\n\n📦 "+c.code)
				return
			}
			c.mu.Lock()
			d := c.d
			c.mu.Unlock()
			telPopup(cfg, cb.ID, telCard(tel, c.code, d))
		})
	default:
		answer("")
	}
}

// ownCardCallback: 🔎 Tra, 📞 Số trên thẻ trong chat riêng chủ app. Dòng khách tự ẩn sau khachLife.
func ownCardCallback(cfg Config, cb *tgCallback, c *donCard, chat chatTarget, msg int64, answer func(string), now time.Time) {
	phone := cb.Data == donCardTel
	aiWG.Add(1)
	safeGo("tra đơn chat riêng", func() {
		defer aiWG.Done()
		cfg := freshCfg(cfg)
		d, err := donGet(cfg, c.code, true, now)
		if err != nil {
			telPopup(cfg, cb.ID, "⚠️ "+err.Error())
			return
		}
		name, tel, err := khachGet(cfg, c.code, phone, now)
		switch {
		case phone && err != nil:
			telPopup(cfg, cb.ID, "⚠️ "+err.Error())
			return
		case phone && tel == "":
			telPopup(cfg, cb.ID, "⚠️ GHN không cho xem số của đơn này.")
			return
		}
		c.mu.Lock()
		defer c.mu.Unlock()
		old, _ := donDress(cfg, chat.chat, c.text, c.keys, c.d, c.who)
		had := c.d != nil
		c.d = &d
		if err == nil { // không lấy được tên thì vẫn hiện thông tin đơn
			c.who = "👤 " + esc(name)
			if tel != "" {
				c.who += " · " + telMark + " " + phoneLink(tel)
			}
			c.hide = time.Now().Add(khachLife)
			forgetDel(chat.chat, msg)
			rememberDelAfter(chat.chat, msg, khachLife+time.Minute, time.Now()) // bot tắt ngang, không ẩn được thì xoá cả tin
			time.AfterFunc(khachLife, func() { cardHide(chat, msg, c, time.Now()) })
		}
		t, k := donDress(cfg, chat.chat, c.text, c.keys, c.d, c.who)
		if had && t == old {
			answer("Đơn chưa có gì mới.")
			return
		}
		answer("")
		listEdit(cfg, chat, msg, t, k)
	})
}

// cardHide: hết giờ thì bỏ dòng khách, thẻ vẫn còn. Sửa không được thì để hẹn xoá lo.
func cardHide(chat chatTarget, msg int64, c *donCard, now time.Time) {
	defer func() {
		if r := recover(); r != nil {
			logf("[khach] LỖI LẠ lúc ẩn dòng khách: %v", r)
		}
	}()
	donCardMu.Lock()
	live := donCards[donCardKey(chat.chat, msg)] == c
	donCardMu.Unlock()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.who == "" || now.Before(c.hide) { // vừa bấm xem lại: để lần hẹn sau
		return
	}
	c.who = ""
	if !live {
		return
	}
	cfg := loadCfg()
	t, k := donDress(cfg, chat.chat, c.text, c.keys, c.d, "")
	p := map[string]interface{}{"chat_id": chat.chat, "message_id": msg, "text": t, "parse_mode": "HTML"}
	if k != nil {
		p["reply_markup"] = k
	}
	if err := tgCall(cfg.TelegramToken, "editMessageText", p); err != nil {
		logf("[khach] Chưa ẩn được dòng khách, sẽ xoá tin: %v", err)
		return
	}
	forgetDel(chat.chat, msg)
}

// telPopup: bảng nổi, Telegram chỉ hiện cho người vừa bấm.
func telPopup(cfg Config, id, text string) {
	if err := tgCall(cfg.TelegramToken, "answerCallbackQuery", map[string]interface{}{"callback_query_id": id, "text": text, "show_alert": true}); err != nil {
		logf("[khach] Không mở được bảng nổi: %v", err)
	}
}

const telPopupMax = 200 // Telegram cắt bảng nổi ở 200 ký tự

// telCard: thuần — chữ trong bảng nổi xem số: số ở trên cùng cho dễ đọc, dưới là đơn nào, đang ở bước nào, thu bao nhiêu.
// Bảng nổi là chữ trơn, không in đậm hay bấm gọi được. Không có tên hay địa chỉ khách.
func telCard(tel, code string, d *donInfo) string {
	l := []string{"📞  " + telShow(tel), "", "📦 " + code}
	if d != nil {
		if d.Status != "" {
			l[2] += " · " + donStatusVi(d.Status)
		}
		if n := donCollect(*d); n > 0 {
			l = append(l, "💰 Thu "+vndVi(n))
		}
	}
	l = append(l, "🔒 Chỉ mình thấy số này")
	return clip(strings.Join(l, "\n"), telPopupMax)
}

// donTelWhy: thuần — vì sao không cho xem số khách của đơn này. "" = được.
func donTelWhy(d donInfo, mine string) string {
	if mine == "" || d.DeliverID != mine {
		return "Đơn này không giao ở " + mineName(mine) + "."
	}
	return ""
}

var (
	telMu   sync.Mutex
	telHits = map[string][]time.Time{} // người xem → các lần xem trong 1 giờ
)

// telTake: 1 lượt xem của 1 người. false = hết lượt trong giờ này.
func telTake(who string, now time.Time) bool {
	telMu.Lock()
	defer telMu.Unlock()
	var keep []time.Time
	for _, t := range telHits[who] {
		if now.Sub(t) < time.Hour {
			keep = append(keep, t)
		}
	}
	ok := len(keep) < donTelHour
	if ok {
		keep = append(keep, now)
	}
	telHits[who] = keep
	return ok
}

// telBack: không lấy được số thì trả lại lượt.
func telBack(who string) {
	telMu.Lock()
	defer telMu.Unlock()
	if n := len(telHits[who]); n > 0 {
		telHits[who] = telHits[who][:n-1]
	}
}

// donTel: kiểm đơn, trừ lượt, hỏi GHN, ghi sổ. Không ghi được sổ thì không đưa số.
func donTel(cfg Config, code, who, name string, owner bool, now time.Time) (tel, why string) {
	d, err := donGet(cfg, code, owner, now)
	if err != nil {
		return "", err.Error()
	}
	if why = donTelWhy(d, cfg.LocationID); why != "" {
		return "", why
	}
	if !cfg.DonPhone {
		return "", "Chủ app đang tắt xem số khách."
	}
	if !telTake(who, now) {
		return "", fmt.Sprintf("Mỗi người xem tối đa %d số 1 giờ, chờ chút nha.", donTelHour)
	}
	_, tel, err = khachGet(cfg, code, true, now)
	switch {
	case err != nil:
		why = err.Error()
	case tel == "":
		why = "GHN không cho xem số của đơn này."
	default:
		if err := telLogAdd(telLine{At: now, Code: code, Who: name, ID: who}); err != nil {
			logf("[khach] Không ghi được sổ xem số: %v", err)
			why = "Em chưa ghi được sổ nên chưa hiện số, báo chủ app giúp em."
		}
	}
	if why != "" {
		telBack(who)
		return "", why
	}
	return tel, ""
}

// telShow: thuần — 0900 000 001 cho dễ đọc.
func telShow(p string) string {
	p = strings.TrimPrefix(p, "+")
	if strings.HasPrefix(p, "84") && len(p) >= 11 {
		p = "0" + p[2:]
	}
	if len(p) != 10 {
		return p
	}
	return p[:4] + " " + p[4:7] + " " + p[7:]
}

// telLine: 1 lần xem số khách. Không có số điện thoại.
type telLine struct {
	At   time.Time `json:"at"`
	Code string    `json:"code"`
	Who  string    `json:"who"`
	ID   string    `json:"id"`
}

var telLogMu sync.Mutex

func telLogPath() string { return filepath.Join(exeDir, "xemso.json") }

func telLogLoad() (l []telLine) {
	if b, err := os.ReadFile(telLogPath()); err == nil {
		_ = json.Unmarshal(b, &l)
	}
	return l
}

func telLogAdd(x telLine) error {
	telLogMu.Lock()
	defer telLogMu.Unlock()
	l := append(telLogLoad(), x)
	b, err := json.Marshal(l[max(0, len(l)-telLogKeep):])
	if err != nil {
		return err
	}
	return writeFileAtomic(telLogPath(), b)
}

// telLogText: thuần — sổ xem số, mới nhất trước.
func telLogText(l []telLine) string {
	if len(l) == 0 {
		return "📞 Chưa ai xem số khách trong nhóm."
	}
	out := []string{fmt.Sprintf("📞 <b>Sổ xem số khách</b> · %d lần gần nhất", min(len(l), telLogShow))}
	for i := len(l) - 1; i >= max(0, len(l)-telLogShow); i-- {
		x := l[i]
		out = append(out, x.At.In(time.Local).Format("15:04 02/01")+" · "+esc(x.Who)+" · <code>"+esc(x.Code)+"</code>")
	}
	return strings.Join(out, "\n")
}

// donPhoneCmd: /don sdt [bat|tat] · /don so. ok = false: không phải lệnh này.
func donPhoneCmd(cfg Config, chat string, owner bool, args []string) (text string, ok bool) {
	if len(args) == 0 || args[0] != "sdt" && args[0] != "so" {
		return "", false
	}
	if !owner || cfg.TelegramPersonal == "" || chat != cfg.TelegramPersonal {
		return "🔒 Mục này chỉ chủ app dùng, trong chat riêng.", true
	}
	if args[0] == "so" {
		telLogMu.Lock()
		defer telLogMu.Unlock()
		return telLogText(telLogLoad()), true
	}
	if len(args) > 1 {
		on, known := onOff(args[1])
		if !known {
			return "Cách dùng: /don sdt · /don sdt bat · /don sdt tat", true
		}
		if err := donSetPhone(cfg, on); err != nil {
			return "⚠️ Không lưu được cài đặt: " + esc(err.Error()), true
		}
		cfg.DonPhone = on
	}
	if !cfg.DonPhone {
		return "📞 Xem số khách trong nhóm: <b>đang tắt</b>. Bật: /don sdt bat\nSổ xem số: /don so", true
	}
	text = fmt.Sprintf("📞 Xem số khách trong nhóm: <b>đang bật</b>\n• Tra đơn xong mới có nút, số hiện ở bảng nổi\n• Chỉ người gửi mã và anh bấm được\n• Chỉ đơn giao ở %s, đơn đã giao vẫn xem được\n• Mỗi người tối đa %d số 1 giờ\nTắt: /don sdt tat · Sổ xem số: /don so", esc(mineName(cfg.LocationID)), donTelHour)
	if !cfg.DonGroup {
		text += "\n⚠️ Tra đơn cho nhóm đang tắt nên chưa có nút. Bật: /don nhom bat"
	}
	return text, true
}
