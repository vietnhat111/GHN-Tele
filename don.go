package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

// /don MÃ — tra 1 đơn hàng (2.70.0). Gọi đúng API mà bảng «Đơn hàng» trên nhanh.ghn.vn gọi:
// POST nhanh-api…/order/search/common-info {"order_code":"MÃ"}.
//
// Hiện: trạng thái · kho lấy → giao, đang ở đâu · tiền người nhận trả · hàng hoá. Mục nào GHN không trả thì bỏ hẳn dòng đó.
// 2.131.0: bỏ nhân viên giao, chuyến, hành trình: GHN từ chối bot ở các API đó nên lần nào cũng chỉ ra lỗi.
// donInfo KHÔNG có trường nào về người nhận (kết quả này nhóm và AI cũng đọc). Tên, số điện thoại khách chỉ có ở
// chat riêng chủ app, xem don_khach.go.
// Chỉ tra khi có người hỏi; nhớ kết quả 10 phút (hỏi lại không gọi GHN); chủ app luôn dùng được,
// anh em trong nhóm khi chủ app bật /don nhom bat.

const (
	donPath      = "/api/lastmile/v2/order/search/common-info"
	donCacheFor  = 10 * time.Minute
	donMinGap    = 3 * time.Second
	donHourMax   = 60 // cả nhóm: tối đa bấy nhiêu lần tra GHN / giờ
	donMaxCodes  = 5
	donCacheSize = 200
)

// donItem: 1 kiện của đơn (không có trường người nhận).
type donItem struct {
	Code   string `json:"parcelCode"`
	Status string `json:"status"`
	Length int64  `json:"length"`
	Width  int64  `json:"width"`
	Height int64  `json:"height"`
	Weight int64  `json:"weight"`
	Hub    string `json:"current_warehouse_id"`
}

// donInfo: phần dữ liệu bot dùng (không có trường nào về người nhận).
type donInfo struct {
	Code       string    `json:"orderCode"`
	Status     string    `json:"status"`
	Action     string    `json:"partnerAction"`
	Tags       []string  `json:"tags"`
	Weight     int64     `json:"weight"`
	ConvWeight int64     `json:"converted_weight"`
	Value      int64     `json:"orderValue"`
	CurrentID  string    `json:"currentId"`
	PickID     string    `json:"pickId"`
	DeliverID  string    `json:"deliverId"`
	ReturnID   string    `json:"returnId"`
	Items      []donItem `json:"items"`
	Width      int64     `json:"width"`
	Length     int64     `json:"length"`
	Height     int64     `json:"height"`
	PStatus    string    `json:"partnerStatus"`
	CODFail    int64     `json:"-"` // tiền thu khi giao thất bại

	// phần thêm (2.70.1) — lấy song song, lỗi thì bỏ qua
	COD         int64 `json:"-"` // tiền thu hộ của shop
	ReceiverPay int64 `json:"-"` // người nhận phải trả (COD + phí)
}

const (
	donCollectPath = "/api/lastmile/order/get-collected-amount"
)

// ghnOK: thuần — GHN trả code 0 hoặc 200 khi thành công (tuỳ API).
func ghnOK(httpCode, code int) bool { return httpCode == 200 && (code == 0 || code == 200) }

// donParseCODFail: thuần — tiền thu khi giao thất bại (0 nếu không có / lỗi).
func donParseCODFail(httpCode int, data []byte) int64 {
	var r struct {
		Code int `json:"code"`
		Data struct {
			Fail int64 `json:"codFailedAmount"`
		} `json:"data"`
	}
	if json.Unmarshal(data, &r) != nil || !ghnOK(httpCode, r.Code) {
		return 0
	}
	return r.Data.Fail
}

// donParseCollect: thuần — đọc phần tiền.
func donParseCollect(httpCode int, data []byte) (cod, receiver int64, ok bool) {
	var r struct {
		Code int `json:"code"`
		Data struct {
			COD      int64 `json:"codAmount"`
			Receiver int64 `json:"receiverPayAmount"`
		} `json:"data"`
	}
	if json.Unmarshal(data, &r) != nil || !ghnOK(httpCode, r.Code) {
		return 0, 0, false
	}
	return r.Data.COD, r.Data.Receiver, true
}

func vndVi(n int64) string {
	s := fmt.Sprint(n)
	var b strings.Builder
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteRune(c)
	}
	return b.String() + "đ"
}

// donParse: thuần — đọc trả lời GHN.
func donParse(code int, data []byte) (donInfo, error) {
	var r struct {
		Code    int             `json:"code"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data"`
	}
	if json.Unmarshal(data, &r) != nil {
		return donInfo{}, fmt.Errorf("GHN trả lời lạ (http %d)", code)
	}
	if code == 401 || code == 403 {
		return donInfo{}, errors.New("phiên đăng nhập GHN của app hết hạn hoặc không đủ quyền")
	}
	var d donInfo
	if code != 200 || r.Code != 0 || json.Unmarshal(r.Data, &d) != nil || d.Code == "" {
		return donInfo{}, fmt.Errorf("không tìm thấy đơn (http %d %s)", code, clip(r.Message, 100))
	}
	return d, nil
}

// donStatusVi: thuần — trạng thái GHN → tiếng Việt.
func donStatusVi(s string) string {
	m := map[string]string{
		"ready_to_pick": "Chờ lấy hàng", "picking": "Đang lấy hàng", "cancel": "Đã huỷ",
		"money_collect_picking": "Đang thu tiền khi lấy", "picked": "Đã lấy hàng", "storing": "Đang lưu kho",
		"transporting": "Đang luân chuyển", "transiting": "Đang luân chuyển", "transit": "Đang luân chuyển", "sorting": "Đang phân loại", "delivering": "Đang giao",
		"money_collect_delivering": "Đang thu tiền khi giao", "delivered": "Đã giao", "delivery_fail": "Giao thất bại",
		"waiting_to_return": "Chờ trả hàng", "return": "Trả hàng", "return_transporting": "Đang luân chuyển trả",
		"return_sorting": "Đang phân loại trả", "returning": "Đang trả hàng", "return_fail": "Trả thất bại",
		"returned": "Đã trả hàng", "exception": "Đơn ngoại lệ", "damage": "Hàng hư hỏng", "lost": "Hàng thất lạc",
		// mã nội bộ lastmile (viết hoa, kiểu khác) — gặp thật 20/12: FAIL_TO_DELIVER
		"fail_to_deliver": "Giao thất bại", "deliver_fail": "Giao thất bại", "fail_to_pick": "Lấy thất bại",
		"pick_fail": "Lấy thất bại", "fail_to_return": "Trả thất bại", "ready_to_deliver": "Chờ giao",
		"waiting_to_deliver": "Chờ giao", "on_delivery": "Đang giao", "in_transit": "Đang luân chuyển",
		"returning_to_sender": "Đang trả hàng", "return_to_sender": "Trả hàng", "waiting_return": "Chờ trả hàng",
		"cancelled": "Đã huỷ", "canceled": "Đã huỷ", "damaged": "Hàng hư hỏng", "picked_up": "Đã lấy hàng",
		"stored": "Đang lưu kho", "redelivery": "Giao lại", "re_delivery": "Giao lại",
	}
	k := strings.ToLower(strings.TrimSpace(s))
	if v, ok := m[k]; ok {
		return v
	}
	if s == "" {
		return "không rõ"
	}
	return donStatusGuess(k)
}

// donStatusGuess: thuần — mã chưa biết → đoán theo từ khoá, không được thì viết thường cho dễ đọc
// (không bao giờ hiện chữ HOA có gạch dưới như FAIL_TO_DELIVER).
func donStatusGuess(k string) string {
	has := func(w ...string) bool {
		for _, x := range w {
			if !strings.Contains(k, x) {
				return false
			}
		}
		return true
	}
	switch {
	case has("fail", "deliver"):
		return "Giao thất bại"
	case has("fail", "pick"):
		return "Lấy thất bại"
	case has("fail", "return"):
		return "Trả thất bại"
	case has("return"):
		return "Đang trả hàng"
	case has("deliver"):
		return "Đang giao"
	case has("cancel"):
		return "Đã huỷ"
	}
	t := strings.ReplaceAll(k, "_", " ")
	return strings.ToUpper(t[:1]) + t[1:]
}

// donHub: thuần — mã kho → chữ (kho mình ghi rõ).
func donHub(id, mine string) string {
	if id == "" || id == "0" {
		return "—"
	}
	n := tenKhoName(id)
	switch {
	case id == mine && n != "":
		return mineName(id)
	case id == mine:
		return id + " (kho mình)"
	case n != "":
		return n + " (" + id + ")"
	}
	return id
}

// donText: thuần — 1 đơn → tin HTML gọn, mục nào không có thì không ghi.
// Không có thông tin người nhận.
func donText(d donInfo, mine string) string {
	var b strings.Builder
	b.WriteString("📦 <b>" + esc(d.Code) + "</b>")
	if d.Status != "" {
		b.WriteString(" · " + esc(donStatusVi(d.Status)))
	}
	for _, l := range tenKhoLines(d, mine) {
		b.WriteString("\n" + esc(l))
	}
	if d.ReceiverPay > 0 || d.COD > 0 {
		b.WriteString("\n💰 Người nhận trả " + vndVi(d.ReceiverPay))
		if d.COD > 0 && d.COD != d.ReceiverPay {
			b.WriteString(" (thu hộ " + vndVi(d.COD) + ")")
		}
	}
	b.WriteString(donGoodsText(d, mine))
	return b.String()
}

// donPlain: 1 dòng cho AI (không HTML). AI trả lời cả trong nhóm nên chỉ biết những gì nhóm được biết.
func donPlain(d donInfo, mine string) string {
	return strings.NewReplacer("\n", " · ", arrowFrom, ", từ ", arrowTo, ", sẽ giao ở ", "📍 ", "đang ở ", "💰 ", "thu khách ").Replace(htmlToPlain(donTeam(d, mine, false)))
}

var (
	donMu    sync.Mutex
	donCache = map[string]donCached{}
	donHits  []time.Time
	donAny   time.Time
)

type donCached struct {
	d  donInfo
	at time.Time
}

func donPost(cfg Config, path string, body interface{}) (int, []byte, error) {
	return httpJSON("POST", intemBase+path, map[string]string{
		"Authorization": "Bearer " + cfg.Session,
		"Origin":        "https://nhanh.ghn.vn",
		"Referer":       "https://nhanh.ghn.vn/",
		"X-WarehouseId": cfg.LocationID,
	}, body)
}

// donFetchHTTP: thông tin chính + tiền, gọi song song; phần tiền lỗi thì bỏ.
var donFetchHTTP = func(cfg Config, code string) (donInfo, error) {
	if cfg.Session == "" || cfg.LocationID == "" {
		return donInfo{}, errors.New("app chưa có phiên đăng nhập GHN hoặc mã kho")
	}
	var (
		wg                sync.WaitGroup
		cod, rcv, codFail int64
	)
	wg.Add(1)
	go func() {
		defer wg.Done()
		if st, data, err := donPost(cfg, donCollectPath, map[string]string{"orderCode": code}); err == nil {
			cod, rcv, _ = donParseCollect(st, data)
			codFail = donParseCODFail(st, data)
		}
	}()
	st, data, err := donPost(cfg, donPath, map[string]string{"order_code": code})
	wg.Wait()
	if err != nil {
		return donInfo{}, errors.New(friendlyNetErr(err))
	}
	d, err := donParse(st, data)
	if err != nil {
		return d, err
	}
	d.COD, d.ReceiverPay, d.CODFail = cod, rcv, codFail
	dsKhoNeed(cfg, []string{d.PickID, d.DeliverID, d.CurrentID, d.ReturnID}, time.Now())
	return d, nil
}

// donGet: lấy 1 đơn (có nhớ 10 phút). owner=false thì tính vào giới hạn của nhóm.
func donGet(cfg Config, code string, owner bool, now time.Time) (donInfo, error) {
	donMu.Lock()
	if c, ok := donCache[code]; ok && now.Sub(c.at) < donCacheFor {
		donMu.Unlock()
		return c.d, nil
	}
	if now.Sub(donAny) < donMinGap {
		donMu.Unlock()
		return donInfo{}, errors.New("vừa tra xong, anh chờ vài giây rồi hỏi lại")
	}
	if !owner {
		keep := donHits[:0]
		for _, t := range donHits {
			if now.Sub(t) < time.Hour {
				keep = append(keep, t)
			}
		}
		donHits = keep
		if len(donHits) >= donHourMax {
			donMu.Unlock()
			return donInfo{}, errors.New("cả nhóm đã tra nhiều đơn trong 1 giờ qua, chờ chút nha")
		}
		donHits = append(donHits, now)
	}
	donAny = now
	donMu.Unlock()

	d, err := donFetchHTTP(cfg, code)
	if err != nil {
		logf("[don] Tra %s: %v", code, err)
		return donInfo{}, err
	}
	donMu.Lock()
	if len(donCache) >= donCacheSize {
		donCache = map[string]donCached{}
	}
	donCache[code] = donCached{d, now}
	donMu.Unlock()
	return d, nil
}

// donCachedOnly: kết quả đã tra trong 10 phút (cho AI, không gọi GHN).
func donCachedOnly(code string, now time.Time) (donInfo, bool) {
	donMu.Lock()
	defer donMu.Unlock()
	c, ok := donCache[code]
	return c.d, ok && now.Sub(c.at) < donCacheFor
}

// donReply: /don MÃ1 MÃ2… (tối đa 5) → tin trả lời. team = trong nhóm: bản ngắn, ai gõ cũng vậy.
func donReply(cfg Config, owner, team bool, args []string, now time.Time) string {
	if len(args) > 0 && (args[0] == "nhom" || args[0] == "nhóm") {
		if !owner {
			return "🔒 Chỉ chủ app đổi cài đặt tra đơn."
		}
		return donTeamSetting(cfg, args[1:])
	}
	codes, _, err := intemArgs(args)
	if err != nil || len(codes) > donMaxCodes {
		if err == nil {
			err = fmt.Errorf("mỗi lần tối đa %d mã", donMaxCodes)
		}
		return "📦 " + esc(err.Error()) + "\nCách dùng: <code>/don GRLTST01</code> hoặc nói «GRLTST01 tới đâu rồi»."
	}
	var parts []string
	for _, c := range codes {
		d, err := donGet(cfg, c, owner, now)
		if err != nil {
			parts = append(parts, "⚠️ <b>"+c+"</b>: "+esc(err.Error()))
			continue
		}
		switch {
		case !team:
			parts = append(parts, donText(d, cfg.LocationID))
		case len(codes) == 1:
			parts = append(parts, donTeam(d, cfg.LocationID, false))
		default:
			parts = append(parts, donTeamRow(d, cfg.LocationID))
		}
	}
	if team {
		return strings.Join(parts, "\n")
	}
	return strings.Join(parts, "\n\n")
}

// onOff: thuần — bat / tat.
func onOff(s string) (on, ok bool) {
	switch strings.ToLower(s) {
	case "bat", "bật", "on":
		return true, true
	case "tat", "tắt", "off":
		return false, true
	}
	return false, false
}

func donTeamSetting(cfg Config, args []string) string {
	if len(args) > 0 {
		on, known := onOff(args[0])
		if !known {
			return "Cách dùng: /don nhom · /don nhom bat · /don nhom tat"
		}
		if err := donSetGroup(cfg, on); err != nil {
			return "⚠️ Không lưu được cài đặt: " + esc(err.Error())
		}
		cfg.DonGroup = on
	}
	if cfg.DonGroup {
		return "👥 Tra đơn cho nhóm: <b>đang bật</b> — ai trong nhóm kho gõ /don MÃ hoặc «MÃ tới đâu rồi» đều tra được, gửi trơn 1 mã thì có nút 🔎 Tra (chỉ trạng thái, kho, tiền thu, khối lượng; không có thông tin khách). Tắt: /don nhom tat\nXem số khách bằng bảng nổi: /don sdt"
	}
	return "👥 Tra đơn cho nhóm: <b>đang tắt</b> — chỉ chủ app tra được. Bật: /don nhom bat"
}

// donIntent: thuần — câu nói thường hỏi về đơn ("GRLTST01 tới đâu rồi", "tra đơn GRLTST01", "mã X giao chưa").
// Câu có «in» / «tem» thì để intemIntent lo (lấy tem).
func donIntent(text string) []string {
	if intemIntent(text) != nil {
		return nil
	}
	f := " " + foldVi(text) + " "
	hit := false
	for _, k := range []string{" dau roi ", " o dau ", " toi dau ", " den dau ", " tra ", " trang thai ", " tinh trang ",
		" giao chua ", " toi chua ", " den chua ", " ve chua ", " sao roi ", " the nao ", " hanh trinh ", " kiem tra "} {
		if strings.Contains(f, k) {
			hit = true
			break
		}
	}
	if !hit {
		return nil
	}
	codes := orderCodesIn(text)
	if len(codes) == 0 || len(codes) > donMaxCodes {
		return nil
	}
	return codes
}

// handleDon: msg = tin đang trả lời, để nhiều người hỏi cùng lúc không bị lẫn.
func handleDon(cfg Config, t chatTarget, owner bool, args []string, msg int) {
	if text, ok := donPhoneCmd(cfg, t.chat, owner, args); ok {
		_ = sendTelegramAt(cfg, t, text, true)
		return
	}
	if code := donKhachCode(cfg, t, owner, args); code != "" { // chat riêng chủ app: kèm tên khách
		sendDonCard(cfg, t, code)
		return
	}
	aiWG.Add(1)
	safeGo("don", func() {
		defer aiWG.Done()
		cfg := freshCfg(cfg)
		team := cfg.TelegramChat != "" && t.chat == cfg.TelegramChat
		p := tgSendParams(t.chat, t.thread, donReply(cfg, owner, team, args, time.Now()), true)
		if team && msg != 0 {
			p["reply_parameters"] = map[string]interface{}{"message_id": msg, "allow_sending_without_reply": true}
		}
		if err := tgCall(cfg.TelegramToken, "sendMessage", p); err != nil {
			logf("[don] Gửi trả lời lỗi: %v", err)
		}
	})
}

func refused(st int) bool { return st == 401 || st == 403 }

// ---------------------------------------------------------------- hàng hoá (2.74.0)

// «truck» không dịch: đó là loại vận chuyển đường bộ (trans_type của GHN), đơn 0,5 kg cũng có, không nói gì về hàng.
var donTagVi = map[string]string{
	"bulky": "cồng kềnh", "fragile": "dễ vỡ", "high_value": "giá trị cao",
	"liquid": "chất lỏng", "food": "thực phẩm", "document": "tài liệu", "cold": "hàng lạnh",
}

var donActionVi = map[string]string{
	"DELIVER_IN_TRIP": "đang trong chuyến giao", "PICK_IN_TRIP": "đang trong chuyến lấy",
	"RETURN_IN_TRIP": "đang trong chuyến trả", "WAITING_DELIVER": "chờ giao", "WAITING_RETURN": "chờ trả",
	"REDELIVERY": "chờ giao lại", "RE_DELIVERY": "chờ giao lại",
}

// kgVi: thuần — gam → "16 kg" / "29,8 kg" / "0,35 kg".
func kgVi(g int64) string {
	if g <= 0 {
		return ""
	}
	if g%1000 == 0 {
		return fmt.Sprintf("%d kg", g/1000)
	}
	s := strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.2f", float64(g)/1000), "0"), ".")
	return strings.Replace(s, ".", ",", 1) + " kg"
}

// donTags: thuần — các nhãn hàng hoá bot biết, cách nhau dấu phẩy.
func donTags(d donInfo) string {
	var tags []string
	for _, t := range d.Tags {
		if v := donTagVi[strings.ToLower(strings.TrimSpace(t))]; v != "" {
			tags = append(tags, v)
		}
	}
	return strings.Join(tags, ", ")
}

// donGoodsText: thuần — cân nặng, kích thước, nhãn, số kiện, khai giá, thao tác chờ, kho hoàn.
func donGoodsText(d donInfo, mine string) string {
	var b strings.Builder
	var w []string
	if kg := kgVi(d.Weight); kg != "" {
		w = append(w, kg)
		if d.ConvWeight > d.Weight*11/10 { // quy đổi lệch >10% mới đáng ghi (hàng kềnh)
			w[0] += " (quy đổi " + kgVi(d.ConvWeight) + ")"
		}
	}
	l, wd, h := d.Length, d.Width, d.Height
	if h == 0 && len(d.Items) == 1 {
		l, wd, h = d.Items[0].Length, d.Items[0].Width, d.Items[0].Height
	}
	if l > 0 && wd > 0 && h > 0 {
		w = append(w, fmt.Sprintf("%d×%d×%d cm", l, wd, h))
	}
	if t := donTags(d); t != "" {
		w = append(w, t)
	}
	if len(w) > 0 {
		b.WriteString("\n⚖️ " + esc(strings.Join(w, " · ")))
	}
	if n := len(d.Items); n > 1 {
		at := map[string]int{}
		var order []string
		for _, it := range d.Items {
			h := it.Hub
			if h == "" || h == "0" {
				continue // GHN không cho biết kiện này ở đâu
			}
			if at[h] == 0 {
				order = append(order, h)
			}
			at[h]++
		}
		b.WriteString(fmt.Sprintf("\n🧩 %d kiện", n))
		if len(order) > 1 {
			var p []string
			for _, h := range order {
				p = append(p, fmt.Sprintf("%d ở %s", at[h], donHub(h, mine)))
			}
			b.WriteString(": " + esc(strings.Join(p, ", ")))
		}
	}
	var x []string
	if d.Value > 0 {
		x = append(x, "khai giá "+vndVi(d.Value))
	}
	if a := strings.ToUpper(strings.TrimSpace(d.Action)); a != "" && a != "NONE" && !donFinished(d.Status) {
		if v := donActionVi[a]; v != "" {
			x = append(x, v)
		}
	}
	if d.CODFail > 0 {
		x = append(x, "thu khi giao thất bại "+vndVi(d.CODFail))
	}
	if d.ReturnID != "" && d.ReturnID != "0" && donMaybeReturn(d.Status) {
		x = append(x, "hoàn về "+donHub(d.ReturnID, mine))
	}
	if len(x) > 0 {
		b.WriteString("\nℹ️ " + esc(upperFirst(strings.Join(x, " · "))))
	}
	return b.String()
}

// donMaybeReturn: đơn đang/đã hoặc sắp hoàn (giao lỗi, chờ trả…) → kho hoàn mới đáng ghi.
func donMaybeReturn(status string) bool {
	k := strings.ToLower(status)
	return strings.Contains(k, "return") || strings.Contains(k, "fail")
}

// donHandedOver: hàng đã tới tay người nhận hoặc trả lại shop → không còn ở kho nào.
func donHandedOver(status string) bool {
	k := strings.ToLower(strings.TrimSpace(status))
	return k == "delivered" || k == "returned"
}

// donFinished: đơn đã xong (giao / trả / huỷ) → không ghi thao tác đang chờ.
func donFinished(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "delivered", "returned", "cancel", "cancelled", "canceled", "lost", "damage", "damaged":
		return true
	}
	return false
}
