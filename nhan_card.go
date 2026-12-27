package main

// /in chu: thẻ nhãn trong Telegram — chọn mẫu, xem ảnh, đổi kiểu, chọn số tờ, bấm mới in. Chỉ chủ app.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"mime/multipart"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"ghn-tele/inproto"
)

const (
	nhanPrefix  = "nhan:"
	nhanCardMax = 12
	nhanWaitBtn = nhanPrefix + "cho"
)

type nhanCard struct {
	Label  nhanLabel
	Style  int // 1…6
	Copies int
	Done   int // số tờ đã in
	Imgs   map[int][]byte
	At     time.Time
	Busy   bool
}

var (
	nhanMu    sync.Mutex
	nhanSeq   int
	nhanCards = map[string]*nhanCard{}
	nhanEdit  = tgEditPhoto // test thay được
)

func nhanPut(c *nhanCard) string {
	nhanMu.Lock()
	defer nhanMu.Unlock()
	nhanSeq++
	id := strconv.FormatInt(c.At.Unix(), 36) + "-" + strconv.Itoa(nhanSeq)
	nhanCards[id] = c
	for len(nhanCards) > nhanCardMax {
		oldest := ""
		for k, v := range nhanCards {
			if k != id && (oldest == "" || v.At.Before(nhanCards[oldest].At)) {
				oldest = k
			}
		}
		delete(nhanCards, oldest)
	}
	return id
}

func nhanStyleOK(s int) int {
	if s < 1 || s > len(nhanStyles) {
		return 1
	}
	return s
}

// keyboard: 6 kiểu · số tờ · in (chưa có trạm in thì chỉ xem). Số đã in nằm trong nút in → bấm 2 lần không in 2 lần.
func (c *nhanCard) keyboard(id string, station bool) map[string]interface{} {
	data := func(act string) string { return nhanPrefix + id + ":" + act }
	var rows [][]btn
	for i, name := range nhanStyles {
		if i+1 == c.Style {
			name = "● " + name
		}
		if i%3 == 0 {
			rows = append(rows, nil)
		}
		rows[len(rows)-1] = append(rows[len(rows)-1], btn{name, data("k" + strconv.Itoa(i+1))})
	}
	if station {
		text := fmt.Sprintf("🖨 In %d tờ", c.Copies)
		if c.Done > 0 {
			text = fmt.Sprintf("✅ Đã in %d · in thêm %d tờ", c.Done, c.Copies)
		}
		rows = append(rows, []btn{{"➖", data("tru")}, {fmt.Sprintf("%d tờ", c.Copies), data("tru0")}, {"➕", data("cong")}},
			[]btn{{text, data("in" + strconv.Itoa(c.Done))}})
	}
	return kb(rows...)
}

func nhanMenu(cfg Config, to chatTarget) string {
	var rows [][]btn
	for i, p := range nhanPresets {
		if i%2 == 0 {
			rows = append(rows, nil)
		}
		rows[len(rows)-1] = append(rows[len(rows)-1], btn{p.Big, nhanPrefix + "mau:" + strconv.Itoa(i)})
	}
	p := tgSendParams(to.chat, to.thread, "🏷 <b>Nhãn chữ to 80×80</b>\nBấm mẫu có sẵn, hoặc gõ chữ của anh:\n<code>/in chu KỆ B2</code>\n<code>/in chu TUYẾN 03 x5</code> (in 5 tờ)", true)
	p["reply_markup"] = kb(rows...)
	if err := tgCall(cfg.TelegramToken, "sendMessage", p); err != nil {
		return "⚠️ Chưa gửi được bảng mẫu nhãn: " + esc(err.Error())
	}
	return ""
}

// nhanCommand: /in chu · /in chu <chữ> [x<số tờ>]
func nhanCommand(cfg Config, to chatTarget, args []string, now time.Time) string {
	if len(args) == 0 {
		return nhanMenu(cfg, to)
	}
	l, copies, ok := nhanParse(args)
	if !ok {
		return fmt.Sprintf("❌ Chữ trên nhãn tối đa %d ký tự, ngắn thì in ra mới to. Ví dụ: <code>/in chu HÀNG DỄ VỠ x3</code>", nhanTextMax)
	}
	return nhanSend(cfg, to, l, copies, now)
}

// nhanSend: vẽ rồi gửi ảnh kèm nút.
func nhanSend(cfg Config, to chatTarget, l nhanLabel, copies int, now time.Time) string {
	c := &nhanCard{Label: l, Style: nhanStyleOK(cfg.NhanStyle), Copies: copies, Imgs: map[int][]byte{}, At: now}
	img, err := nhanDraw(c.Label, c.Style, c.At)
	if err != nil {
		logf("[in] Vẽ nhãn lỗi: %v", err)
		return "⚠️ Chưa vẽ được nhãn: " + esc(err.Error())
	}
	c.Imgs[c.Style] = img
	id := nhanPut(c)
	station := cfg.StationKey != ""
	if _, err := tgSendPhotos(cfg.TelegramToken, to, []temShot{{code: "nhan", png: img}}, nhanCaption(c, station), c.keyboard(id, station)); err != nil {
		return "⚠️ Chưa gửi được ảnh nhãn: " + esc(err.Error())
	}
	return ""
}

func nhanCaption(c *nhanCard, station bool) string {
	s := "🏷 Nhãn <b>" + esc(c.Label.Big) + "</b> · kiểu " + nhanStyles[c.Style-1]
	if !station {
		s += "\n🖨 Chưa có trạm in nên chỉ xem được."
	}
	return s
}

func nhanDraw(l nhanLabel, style int, at time.Time) ([]byte, error) {
	intemMu.Lock()
	defer intemMu.Unlock()
	return nhanRender(l, style, at)
}

// nhanCallback: bấm nút trên bảng mẫu hoặc trên thẻ nhãn.
func nhanCallback(cfg Config, cb *tgCallback, answer func(string), now time.Time) {
	if cb.Message == nil || !canPrint(cfg, cb.From, rawIDString(cb.Message.Chat.ID)) {
		answer("🔒 Chưa được mở quyền in.")
		return
	}
	to := chatTarget{chat: rawIDString(cb.Message.Chat.ID), thread: cb.Message.MessageThreadID}
	id, act, _ := strings.Cut(strings.TrimPrefix(cb.Data, nhanPrefix), ":")
	if id == "mau" {
		i, err := strconv.Atoi(act)
		if err != nil || i < 0 || i >= len(nhanPresets) {
			answer("Nút cũ, anh gõ /in chu lại nha.")
			return
		}
		answer("🎨 Đang vẽ…")
		safeGo("vẽ nhãn", func() {
			if msg := nhanSend(freshCfg(cfg), to, nhanPresets[i], 1, now); msg != "" {
				_ = sendTelegramAt(cfg, to, msg, true)
			}
		})
		return
	}
	nhanMu.Lock()
	c := nhanCards[id]
	if c == nil || c.Busy || now.Sub(c.At) > temTTL {
		nhanMu.Unlock()
		if c != nil && c.Busy || id == "cho" {
			answer("Em đang làm, anh chờ chút.")
		} else {
			answer("Nhãn này hết hạn rồi, anh gõ /in chu lại nha.")
		}
		return
	}
	n := &nhanJob{cfg: cfg, to: to, msg: cb.Message.MessageID, id: id, c: c}
	switch {
	case act == "tru" || act == "cong":
		old := c.Copies
		if act == "cong" {
			c.Copies = min(c.Copies+1, nhanCopyMax)
		} else {
			c.Copies = max(c.Copies-1, 1)
		}
		same := old == c.Copies
		nhanMu.Unlock()
		if same {
			answer(fmt.Sprintf("Từ 1 tới %d tờ thôi anh.", nhanCopyMax))
			return
		}
		answer("")
		n.keys()
	case strings.HasPrefix(act, "k"):
		style, _ := strconv.Atoi(act[1:])
		if style = nhanStyleOK(style); style == c.Style {
			nhanMu.Unlock()
			answer("Đang là kiểu này rồi anh.")
			return
		}
		c.Busy = true
		nhanMu.Unlock()
		answer("🎨 Đang vẽ kiểu " + nhanStyles[style-1] + "…")
		safeGo("đổi kiểu nhãn", func() { n.restyle(style) })
	case strings.HasPrefix(act, "in"):
		if act != "in"+strconv.Itoa(c.Done) {
			nhanMu.Unlock()
			answer(temStale)
			return
		}
		c.Busy = true
		copies := c.Copies
		nhanMu.Unlock()
		answer("🖨 Đang in…")
		safeGo("in nhãn", func() { n.print(copies) })
	default:
		nhanMu.Unlock()
		answer("")
	}
}

// nhanJob: 1 lượt bấm trên 1 thẻ.
type nhanJob struct {
	cfg Config
	to  chatTarget
	msg int
	id  string
	c   *nhanCard
}

func (n *nhanJob) markup(m map[string]interface{}) {
	if err := tgCall(n.cfg.TelegramToken, "editMessageReplyMarkup", map[string]interface{}{
		"chat_id": n.to.chat, "message_id": n.msg, "reply_markup": m}); err != nil {
		logf("[in] Đổi nút nhãn lỗi: %v", err)
	}
}

func (n *nhanJob) keys() {
	nhanMu.Lock()
	m := n.c.keyboard(n.id, n.cfg.StationKey != "")
	nhanMu.Unlock()
	n.markup(m)
}

func (n *nhanJob) free() { nhanMu.Lock(); n.c.Busy = false; nhanMu.Unlock() }

func (n *nhanJob) restyle(style int) {
	defer n.free()
	nhanMu.Lock()
	img := n.c.Imgs[style]
	nhanMu.Unlock()
	if img == nil {
		var err error
		if img, err = nhanDraw(n.c.Label, style, n.c.At); err != nil {
			_ = sendTelegramAt(n.cfg, n.to, "⚠️ Chưa vẽ được kiểu này: "+esc(err.Error()), true)
			return
		}
	}
	station := n.cfg.StationKey != ""
	nhanMu.Lock()
	next := *n.c
	next.Style = style
	keys, caption := next.keyboard(n.id, station), nhanCaption(&next, station)
	nhanMu.Unlock()
	if err := nhanEdit(n.cfg.TelegramToken, n.to.chat, n.msg, img, caption, keys); err != nil {
		logf("[in] Đổi ảnh nhãn lỗi: %v", err)
		_ = sendTelegramAt(n.cfg, n.to, "⚠️ Chưa đổi được ảnh nhãn: "+esc(err.Error()), true)
		return // ảnh đang hiện vẫn là kiểu cũ → in cũng ra kiểu cũ
	}
	nhanMu.Lock()
	n.c.Style, n.c.Imgs[style] = style, img
	nhanMu.Unlock()
	if err := updateCfg(func(c *Config) { c.NhanStyle = style }); err != nil { // lần sau mở ra kiểu vừa chọn
		logf("[in] Không nhớ được kiểu nhãn: %v", err)
	}
}

func (n *nhanJob) print(copies int) {
	done, msg := 0, ""
	defer func() {
		nhanMu.Lock()
		n.c.Done += done
		n.c.Busy = false
		nhanMu.Unlock()
		n.keys()
		if msg != "" {
			_ = sendTelegramAt(n.cfg, n.to, msg, true)
		}
	}()
	n.markup(kb([]btn{{"⏳ Đang in…", nhanWaitBtn}}))
	nhanMu.Lock()
	img := n.c.Imgs[n.c.Style]
	nhanMu.Unlock()
	done, msg = nhanPrint(freshCfg(n.cfg), n.c.Label.Big, img, copies)
}

// nhanPrint: in copies tờ ở trạm in. Hỏng tờ nào dừng ở đó. Không ghi sổ in (sổ chỉ dành cho mã đơn).
func nhanPrint(cfg Config, name string, img []byte, copies int) (done int, msg string) {
	if cfg.StationKey == "" {
		return 0, "🖨 Chưa có trạm in. " + stationHelp
	}
	intemMu.Lock()
	defer intemMu.Unlock()
	addr, key, hello, err := stationOpen(cfg)
	if err != nil {
		return 0, "⚠️ Chưa in nhãn được: " + esc(err.Error())
	}
	defer stationUpgradeSoon(cfg, addr, key, hello.Ver)
	queued := false
	for i := 0; i < copies; i++ {
		r, err := stationCall(addr, key, inproto.Request{Op: inproto.OpPrint, Label: name, PNG: img, Tune: cfg.StationTune}, stationPrintWait)
		if err == nil && r.OK {
			done++
			queued = queued || r.Queued
			continue
		}
		why := r.Msg
		if err != nil {
			why = err.Error()
			if errors.Is(err, inproto.ErrUnsure) {
				done++ // có thể đã ra giấy
			}
		}
		logf("[in] Nhãn %q, tờ %d/%d: %s", name, i+1, copies, why)
		return done, fmt.Sprintf("⚠️ Nhãn <b>%s</b> in được %d/%d tờ thì dừng: %s", esc(name), i, copies, esc(why))
	}
	if queued {
		msg = "🖨 Đã gửi nhãn ra máy in, máy in chưa báo xong — anh nhìn giấy giúp em."
	}
	return done, msg
}

// tgEditPhoto: thay ảnh, chú thích và nút của 1 tin đã gửi.
func tgEditPhoto(token, chat string, msg int, img []byte, caption string, keys map[string]interface{}) error {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	media, _ := json.Marshal(map[string]string{"type": "photo", "media": "attach://p", "caption": caption, "parse_mode": "HTML"})
	kj, _ := json.Marshal(keys)
	for k, v := range map[string]string{"chat_id": chat, "message_id": strconv.Itoa(msg), "media": string(media), "reply_markup": string(kj)} {
		_ = w.WriteField(k, v)
	}
	fw, _ := w.CreateFormFile("p", "nhan.png")
	_, _ = fw.Write(img)
	_ = w.Close()
	req, err := http.NewRequest("POST", tgBase+"/bot"+token+"/editMessageMedia", &buf)
	if err != nil {
		return errors.New("địa chỉ Telegram sai")
	}
	req.Header.Set("Content-Type", w.FormDataContentType())
	resp, err := (&http.Client{Timeout: 90 * time.Second}).Do(req)
	if err != nil {
		err = hideErr(err)
		return errors.New(friendlyNetErr(err))
	}
	defer resp.Body.Close()
	var r struct {
		Ok          bool   `json:"ok"`
		Description string `json:"description"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&r)
	if !r.Ok {
		return fmt.Errorf("Telegram: %s (http %d)", r.Description, resp.StatusCode)
	}
	return nil
}
