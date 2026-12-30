package main

// 🔎 Nút Tra đơn trên thẻ 1 mã (2.135.0). Bấm là thông tin đơn hiện ngay trong thẻ, không gửi thêm tin; in xong vẫn còn.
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

// donDress: thuần — chữ và nút của thẻ sau khi thêm phần tra đơn.
func donDress(cfg Config, chat, text string, keys map[string]interface{}, d *donInfo) (string, map[string]interface{}) {
	on, team := donCardOn(cfg, chat)
	if !on {
		return text, keys
	}
	var b btn
	if d == nil {
		b = btn{"🔎 Tra đơn", donCardLook}
	} else {
		text = donOnCard(text, *d, cfg.LocationID)
		if team && cfg.DonPhone && donTelWhy(*d, cfg.LocationID) == "" {
			b = btn{"📞 Số khách", donCardTel}
		}
	}
	rows, ok := keys["inline_keyboard"].([][]map[string]string)
	if b.Text == "" || !ok { // đang in thì thẻ không có nút
		return text, keys
	}
	return text, map[string]interface{}{"inline_keyboard": append(kb([]btn{b})["inline_keyboard"].([][]map[string]string), rows...)}
}

// donOnCard: thuần — chèn thông tin đơn vào thẻ. Thẻ chưa in thì dòng đầu là mã đơn: thay bằng dòng có trạng thái.
func donOnCard(text string, d donInfo, mine string) string {
	head := "📦 <b>" + esc(d.Code) + "</b>"
	if rest, ok := strings.CutPrefix(text, head); ok {
		return donTeam(d, mine, true) + rest
	}
	return donTeam(d, mine, false) + "\n" + text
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
	t, k := donDress(freshCfg(cfg), chat.chat, text, keys, c.d)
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
	case cb.Data == donCardLook && !team: // chat riêng chủ app: bản đầy đủ có tên khách, tin riêng tự xoá
		answer("🔎 Em đang tra…")
		sendDonCard(cfg, chat, c.code)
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
			answer("")
			c.mu.Lock()
			defer c.mu.Unlock()
			if c.d != nil { // 2 người bấm gần như cùng lúc
				return
			}
			c.d = &d
			t, k := donDress(cfg, chat.chat, c.text, c.keys, c.d)
			listEdit(cfg, chat, msg, t, k)
		})
	case cb.Data == donCardTel && team:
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
				telPopup(cfg, cb.ID, "⚠️ "+why+"\nĐơn "+c.code)
				return
			}
			telPopup(cfg, cb.ID, "📞 "+telShow(tel)+"\nĐơn "+c.code)
		})
	default:
		answer("")
	}
}

// telPopup: bảng nổi, Telegram chỉ hiện cho người vừa bấm.
func telPopup(cfg Config, id, text string) {
	if err := tgCall(cfg.TelegramToken, "answerCallbackQuery", map[string]interface{}{"callback_query_id": id, "text": text, "show_alert": true}); err != nil {
		logf("[khach] Không mở được bảng nổi: %v", err)
	}
}

// donTelWhy: thuần — vì sao không cho xem số khách của đơn này. "" = được.
func donTelWhy(d donInfo, mine string) string {
	if mine == "" || d.DeliverID != mine {
		return "Đơn này không giao ở kho mình."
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
	text = fmt.Sprintf("📞 Xem số khách trong nhóm: <b>đang bật</b>\n• Tra đơn xong mới có nút, số hiện ở bảng nổi\n• Chỉ người gửi mã và anh bấm được\n• Chỉ đơn giao ở kho mình, đơn đã giao vẫn xem được\n• Mỗi người tối đa %d số 1 giờ\nTắt: /don sdt tat · Sổ xem số: /don so", donTelHour)
	if !cfg.DonGroup {
		text += "\n⚠️ Tra đơn cho nhóm đang tắt nên chưa có nút. Bật: /don nhom bat"
	}
	return text, true
}
