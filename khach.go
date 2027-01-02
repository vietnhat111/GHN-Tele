package main

// 👤 /khach MÃ — tên người nhận của 1 đơn (2.129.0), bấm nút mới hiện số điện thoại (2.130.0), đúng API mà trang Kiểm đơn trên nhanh.ghn.vn gọi khi bấm xem.
// Thông tin khách nên giữ kín: CHỈ chủ app, CHỈ chat riêng, mỗi lần 1 mã, chỉ gọi khi được hỏi.
// Hỏi tên thì không đọc số điện thoại GHN trả kèm; bấm nút thì hỏi GHN lại chứ không nhớ sẵn số. Không ghi đĩa, không ghi
// nhật ký, không đưa AI. Tin trả lời cấm chuyển tiếp và tự xoá sau khachLife.
// 🏠 Địa chỉ (2.148.0, chủ app cho phép 2/1/2027): cùng khuôn với số điện thoại — CHỈ chủ app, CHỈ chat riêng, phải bấm nút
// mới hỏi GHN, tin riêng tự xoá sau khachLife, không lưu, không ghi nhật ký, không đưa AI, không bao giờ vào nhóm.
// Lõi thuần: khachParse, khachAddr, khachIntent, khachGate.

import (
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	khachPath = "/api/lastmile/order/search/receiver-info"
	// địa chỉ lấy từ trang tra đơn (2.148.1): địa chỉ hiện sẵn ở đó, không phải bấm xem thông tin ẩn
	khachInfoPath = "/oms/v1/order/information?orderCode="
	khachLife     = 10 * time.Minute
	khachGap      = 2 * time.Second
	khachHourMax  = 30
	khachNameMax  = 80
	khachPrefix   = "kh:" // nút «Hiện số điện thoại»
	khachAddrPre  = "ka:" // nút «Hiện địa chỉ»
	khachAddrMax  = 240
)

var khachInfoBase = "https://fe-post-prd-api.ghn.vn" // biến để test thay được

const khachHidden = "(GHN che tên)"

const khachPrivate = "🔒 Tên, số điện thoại, địa chỉ khách là thông tin riêng, chỉ chủ app xem được trong chat riêng với bot."

// khachRe: số điện thoại Việt Nam, dạng 0… hoặc 84…
var khachRe = regexp.MustCompile(`^(?:0|\+?84)\d{8,10}$`)

// khachParse: thuần — tên người nhận; phone=true mới đọc cả số điện thoại (GHN che hoặc số lạ → "").
func khachParse(httpCode int, data []byte, phone bool) (name, tel string, err error) {
	if refused(httpCode) {
		return "", "", errors.New("GHN không cho app xem phần này, anh xem trên trang Kiểm đơn nha")
	}
	var r struct {
		Code int `json:"code"`
		Data struct {
			Name  string `json:"receiver_name"`
			Phone string `json:"receiver_phone"`
		} `json:"data"`
	}
	if json.Unmarshal(data, &r) != nil || !ghnOK(httpCode, r.Code) {
		return "", "", errors.New("GHN không cho xem thông tin khách của đơn này")
	}
	if p := strings.NewReplacer(" ", "", ".", "", "-", "").Replace(r.Data.Phone); phone && khachRe.MatchString(p) {
		tel = p
	}
	if name = oneLine(r.Data.Name, khachNameMax); strings.Trim(name, "* ") == "" {
		if tel == "" {
			return "", "", errors.New("GHN che thông tin khách của đơn này")
		}
		name = khachHidden // có số là đủ để gọi
	}
	return name, tel, nil
}

// khachAddrKeys: tên mục địa chỉ nói rõ là của người nhận (đã bỏ gạch dưới, viết thường) — đứng đâu cũng nhận.
var khachAddrKeys = []string{"receiveraddress", "receiverfulladdress", "toaddress", "deliveraddress", "deliveryaddress"}

// khachAddrPlain: tên mục chung chung — CHỈ nhận khi nằm trong mục người nhận, để không lấy nhầm địa chỉ người gửi hay kho.
var khachAddrPlain = []string{"fulladdress", "address", "addressdetail"}

var khachKeyRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,30}$`)

const (
	khachAddrDepth = 5
	khachAddrNames = 60 // số tên mục tối đa ghi nhật ký khi không thấy địa chỉ
)

func khachKeyNorm(k string) string { return strings.ToLower(strings.ReplaceAll(k, "_", "")) }

// khachSide: thuần — mục này là của ai. other = người gửi, kho, trả hàng (không bao giờ lấy); receiver = người nhận.
func khachSide(k string) (receiver, other bool) {
	n := khachKeyNorm(k)
	for _, w := range []string{"sender", "pick", "return", "from", "warehouse", "hub", "station", "current"} {
		if strings.Contains(n, w) {
			return false, true
		}
	}
	return n == "to" || n == "toinfo" || strings.Contains(n, "receiver") || strings.Contains(n, "deliver"), false
}

// khachAddr: thuần — địa chỉ người nhận trong câu trả của trang tra đơn. Chỉ đọc địa chỉ, không đọc mục nào khác.
// Không có thì addr rỗng, kèm TÊN các mục GHN trả (không có nội dung) để biết đường dò tiếp.
func khachAddr(httpCode int, data []byte, code string) (addr string, names []string, err error) {
	if refused(httpCode) {
		return "", nil, errors.New("GHN không cho app xem phần này, anh xem trên trang tra đơn nha")
	}
	var r struct {
		Status string                   `json:"status"`
		Data   []map[string]interface{} `json:"data"`
	}
	if httpCode != 200 || json.Unmarshal(data, &r) != nil || r.Status != "OK" || len(r.Data) == 0 {
		return "", nil, errors.New("GHN không trả thông tin đơn này")
	}
	item := r.Data[0]
	if len(r.Data) > 1 { // nhiều đơn thì phải đúng mã, không đoán
		item = nil
		for _, d := range r.Data {
			if m, ok := d["moneyInfo"].(map[string]interface{}); ok && m["order_code"] == code {
				item = d
			}
		}
	}
	seen := map[string]bool{}
	var walk func(v interface{}, path string, inReceiver bool, depth int)
	walk = func(v interface{}, path string, inReceiver bool, depth int) {
		if depth > khachAddrDepth {
			return
		}
		switch x := v.(type) {
		case []interface{}:
			for _, e := range x {
				walk(e, path, inReceiver, depth+1)
			}
		case map[string]interface{}:
			keys := make([]string, 0, len(x))
			for k := range x {
				if khachKeyRe.MatchString(k) {
					keys = append(keys, k)
				}
			}
			sort.Strings(keys)
			for _, k := range keys {
				receiver, other := khachSide(k)
				if p := path + k; !seen[p] && len(names) < khachAddrNames {
					seen[p] = true
					names = append(names, p)
				}
				if other {
					continue
				}
				if s, ok := x[k].(string); ok {
					n := khachKeyNorm(k)
					if addr == "" && (slices.Contains(khachAddrKeys, n) || inReceiver && slices.Contains(khachAddrPlain, n)) {
						if a := oneLine(s, khachAddrMax); strings.Trim(a, "*., -") != "" {
							addr = a
						}
					}
					continue
				}
				walk(x[k], path+k+".", inReceiver || receiver, depth+1)
			}
		}
	}
	walk(item, "", false, 0)
	return addr, names, nil
}

// khachInfoGet: đúng yêu cầu chỉ đọc mà trang «Tra cứu đơn hàng» gọi. App tự xưng đúng tên mình; GHN từ chối thì thôi.
func khachInfoGet(cfg Config, code string) (int, []byte, error) {
	return httpJSON("GET", khachInfoBase+khachInfoPath+url.QueryEscape(code), map[string]string{
		"Authorization": "Bearer " + cfg.Session,
		"User-Agent":    "ghn-tele/" + version,
	}, nil)
}

// khachAddrGet: bấm nút mới gọi; chung giới hạn với tên và số điện thoại.
func khachAddrGet(cfg Config, code string, now time.Time) (string, error) {
	if cfg.Session == "" {
		return "", errors.New("app chưa có phiên đăng nhập GHN")
	}
	if why := khachGate(now); why != "" {
		return "", errors.New(why)
	}
	st, data, err := khachInfoGet(cfg, code)
	if err != nil {
		return "", errors.New(friendlyNetErr(err))
	}
	addr, names, err := khachAddr(st, data, code)
	switch {
	case err != nil:
		logf("[khach] %s: http %d, không lấy được địa chỉ", code, st) // không ghi nội dung GHN trả
		return "", err
	case addr == "":
		logf("[khach] %s: không thấy mục địa chỉ người nhận, tên các mục: %s", code, strings.Join(names, ", "))
		return "", errors.New("chưa thấy mục địa chỉ, anh gửi em /nhatky khach")
	}
	return addr, nil
}

// khachAddrCallback: bấm «Hiện địa chỉ» → 1 tin riêng tự xoá. Chỉ chủ app, chỉ chat riêng.
func khachAddrCallback(cfg Config, cb *tgCallback, answer func(string)) {
	chat := rawIDString(cb.Message.Chat.ID)
	code := orderCode(strings.TrimPrefix(cb.Data, khachAddrPre), true)
	if !isOwner(cfg, cb.From) || cfg.TelegramPersonal == "" || chat != cfg.TelegramPersonal || code == "" {
		answer(khachPrivate)
		return
	}
	aiWG.Add(1)
	safeGo("khach", func() {
		defer aiWG.Done()
		cfg, now := freshCfg(cfg), time.Now()
		addr, err := khachAddrGet(cfg, code, now)
		if err != nil {
			answer("⚠️ " + err.Error())
			return
		}
		answer("")
		sendSecretMsg(cfg, chatTarget{chat: chat, thread: cb.Message.MessageThreadID},
			"🏠 <b>"+esc(code)+"</b>\n"+esc(addr)+"\n<i>Tin tự xoá sau 10 phút.</i>", nil, false, now)
	})
}

// khachIntent: thuần — «tên khách GRLTST01», «sđt khách GRLTST01». Trả về các mã (nil = không phải hỏi về khách) và có hỏi số không.
func khachIntent(text string) (codes []string, phone bool) {
	f := " " + sayKey(text) + " "
	phone = hasAnyFold(f, " sdt khach ", " dt khach ", " dien thoai khach ", " so khach ", " khach sdt ", " khach so ",
		" sdt nguoi nhan ", " dt nguoi nhan ", " dien thoai nguoi nhan ", " so nguoi nhan ")
	if !phone && !hasAnyFold(f, " ten khach ", " khach ten ", " ten nguoi nhan ", " nguoi nhan ten ") {
		return nil, false
	}
	return orderCodesIn(text), phone
}

var (
	khachMu   sync.Mutex
	khachHits []time.Time
)

// khachGate: giãn cách các lần gọi GHN. "" = được gọi.
func khachGate(now time.Time) string {
	khachMu.Lock()
	defer khachMu.Unlock()
	keep := khachHits[:0]
	for _, t := range khachHits {
		if now.Sub(t) < time.Hour {
			keep = append(keep, t)
		}
	}
	khachHits = keep
	switch n := len(keep); {
	case n > 0 && now.Sub(keep[n-1]) < khachGap:
		return "vừa tra xong, anh chờ vài giây nha"
	case n >= khachHourMax:
		return "1 giờ qua tra nhiều rồi, anh chờ chút nha"
	}
	khachHits = append(khachHits, now)
	return ""
}

// khachGet: hỏi GHN người nhận của 1 đơn. Mọi nơi cần tên / số đều đi qua đây để chung một giới hạn.
func khachGet(cfg Config, code string, phone bool, now time.Time) (name, tel string, err error) {
	if cfg.Session == "" || cfg.LocationID == "" {
		return "", "", errors.New("app chưa có phiên đăng nhập GHN hoặc mã kho")
	}
	if why := khachGate(now); why != "" {
		return "", "", errors.New(why)
	}
	st, data, err := donPost(cfg, khachPath, map[string]string{"order_code": code})
	if err != nil {
		return "", "", errors.New(friendlyNetErr(err))
	}
	if name, tel, err = khachParse(st, data, phone); err != nil {
		logf("[khach] %s: http %d, không lấy được tên", code, st) // không ghi nội dung GHN trả
	}
	return name, tel, err
}

// khachReply: found = tin có tên khách, phải bảo vệ và tự xoá.
func khachReply(cfg Config, codes []string, phone bool, now time.Time) (html string, found bool) {
	if len(codes) != 1 {
		return "👤 Mỗi lần tra 1 mã: <code>/khach GRLTST01</code>", false
	}
	name, tel, err := khachGet(cfg, codes[0], phone, now)
	if err != nil {
		return "⚠️ <b>" + esc(codes[0]) + "</b>: " + esc(err.Error()), false
	}
	html = "👤 <b>" + esc(codes[0]) + "</b>: " + esc(name)
	switch {
	case phone && tel != "":
		html += "\n📞 " + phoneLink(tel)
	case phone:
		html += "\n📞 GHN không cho xem số của đơn này"
	}
	return html + "\n<i>Tin tự xoá sau 10 phút.</i>", true
}

// khachCallback: bấm «Hiện số điện thoại».
func khachCallback(cfg Config, cb *tgCallback, answer func(string)) {
	if !isOwner(cfg, cb.From) || rawIDString(cb.Message.Chat.ID) != cfg.TelegramPersonal {
		answer(khachPrivate)
		return
	}
	answer("Đang lấy số…")
	handleKhach(cfg, &tgIncoming{From: cb.From, Chat: cb.Message.Chat, MessageThreadID: cb.Message.MessageThreadID},
		[]string{strings.TrimPrefix(cb.Data, khachPrefix)}, true)
}

// handleKhach: trả lời ở luồng nền. phone=true thì hiện luôn số điện thoại.
func handleKhach(cfg Config, m *tgIncoming, args []string, phone bool) {
	chat := rawIDString(m.Chat.ID)
	t := chatTarget{chat: chat, thread: m.MessageThreadID}
	if !isOwner(cfg, m.From) || chat != cfg.TelegramPersonal {
		_ = sendTelegramAt(cfg, t, khachPrivate, true)
		return
	}
	aiWG.Add(1)
	safeGo("khach", func() {
		defer aiWG.Done()
		now := time.Now()
		codes, _, err := intemArgs(args)
		if err != nil {
			codes = nil
		}
		html, found := khachReply(freshCfg(cfg), codes, phone, now)
		if !found {
			_ = sendTelegramAt(cfg, t, html, true)
			return
		}
		keys := []btn{{"🏠 Hiện địa chỉ", khachAddrPre + codes[0]}}
		if !phone {
			keys = append([]btn{{"📞 Hiện số điện thoại", khachPrefix + codes[0]}}, keys...)
		}
		markup := kb(keys)
		sendSecretMsg(cfg, t, html, markup, true, now)
	})
}

// sendSecretMsg: gửi tin có thông tin khách, tự xoá sau khachLife. lock = cấm chuyển tiếp và chụp màn hình (Telegram gộp 2 thứ làm 1).
func sendSecretMsg(cfg Config, t chatTarget, html string, markup map[string]interface{}, lock bool, now time.Time) {
	p := tgSendParams(t.chat, t.thread, html, true)
	if lock {
		p["protect_content"] = true
	}
	if markup != nil {
		p["reply_markup"] = markup
	}
	res, err := tgCallResult(cfg.TelegramToken, "sendMessage", p)
	if err != nil {
		logf("[khach] Gửi trả lời lỗi: %v", err)
		return
	}
	var r struct {
		ID int64 `json:"message_id"`
	}
	_ = json.Unmarshal(res, &r)
	rememberDelAfter(t.chat, r.ID, khachLife, now)
}
