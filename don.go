package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

// /don MÃ — tra 1 đơn hàng (2.70.0). Gọi đúng API mà bảng «Đơn hàng» trên nhanh.ghn.vn gọi:
// POST nhanh-api…/order/search/common-info {"order_code":"MÃ"}.
//
// CHỈ hiện thông tin vận hành: trạng thái, kho lấy / hiện tại / giao / trả, khối lượng, loại hàng,
// tiền người nhận trả, chuyến + nhân viên giao, lịch sử thao tác (2.70.1; bỏ các thao tác xem / sửa người nhận).
// KHÔNG BAO GIỜ hiện tên / SĐT / địa chỉ người nhận, tên kiện (GHN đã che, bot cũng bỏ hẳn).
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

// donInfo: phần dữ liệu bot dùng (không có trường nào về người nhận).
type donInfo struct {
	Code       string   `json:"orderCode"`
	Status     string   `json:"status"`
	Action     string   `json:"partnerAction"`
	Tags       []string `json:"tags"`
	Weight     int64    `json:"weight"`
	ConvWeight int64    `json:"converted_weight"`
	Value      int64    `json:"orderValue"`
	CurrentID  string   `json:"currentId"`
	PickID     string   `json:"pickId"`
	DeliverID  string   `json:"deliverId"`
	ReturnID   string   `json:"returnId"`
	Items      []struct {
		Code   string `json:"parcelCode"`
		Status string `json:"status"`
	} `json:"items"`

	// phần thêm (2.70.1) — lấy song song, lỗi thì bỏ qua
	COD         int64     `json:"-"` // tiền thu hộ của shop
	ReceiverPay int64     `json:"-"` // người nhận phải trả (COD + phí)
	Trip        string    `json:"-"`
	Driver      string    `json:"-"` // nhân viên giao (nhân viên GHN, không phải khách)
	TripType    string    `json:"-"`
	Started     time.Time `json:"-"`
	Finished    time.Time `json:"-"`
	Hist        []donHist `json:"-"`
}

// donHist: 1 dòng lịch sử thao tác (không giữ thông tin thiết bị).
type donHist struct {
	At   time.Time
	Type string
	Hub  string
	Trip string
	By   string
}

const (
	donCollectPath = "/api/lastmile/order/get-collected-amount"
	donDeliverPath = "/api/lastmile/delivery/get-delivery-info"
	donHistPath    = "/api/lastmile/history/get-order-history"
	donHistShow    = 8 // hiện tối đa bấy nhiêu dòng lịch sử gần nhất
)

// ghnOK: thuần — GHN trả code 0 hoặc 200 khi thành công (tuỳ API).
func ghnOK(httpCode, code int) bool { return httpCode == 200 && (code == 0 || code == 200) }

// donParseCollect / donParseDeliver / donParseHist: thuần — đọc phần thêm.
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

func donParseDeliver(httpCode int, data []byte) (trip, driver, typ string, start, end time.Time, ok bool) {
	var r struct {
		Code int `json:"code"`
		Data struct {
			Trip     string `json:"tripCode"`
			Driver   string `json:"driverName"`
			Type     string `json:"type"`
			Started  string `json:"startedAt"`
			Finished string `json:"finishedAt"`
		} `json:"data"`
	}
	if json.Unmarshal(data, &r) != nil || !ghnOK(httpCode, r.Code) {
		return "", "", "", time.Time{}, time.Time{}, false
	}
	start, _ = time.Parse(time.RFC3339Nano, r.Data.Started)
	end, _ = time.Parse(time.RFC3339Nano, r.Data.Finished)
	return r.Data.Trip, r.Data.Driver, r.Data.Type, start, end, true
}

func donParseHist(httpCode int, data []byte) ([]donHist, bool) {
	var r struct {
		Code int `json:"code"`
		Data struct {
			Data []struct {
				By   string `json:"createdByName"`
				At   string `json:"createdTime"`
				Type string `json:"historyType"`
				Hub  string `json:"hubId"`
				Trip string `json:"tripCode"`
			} `json:"data"`
		} `json:"data"`
	}
	if json.Unmarshal(data, &r) != nil || !ghnOK(httpCode, r.Code) {
		return nil, false
	}
	var out []donHist
	for _, h := range r.Data.Data {
		if donHistHidden(h.Type) {
			continue
		}
		t, err := time.Parse(time.RFC3339Nano, h.At)
		if err != nil {
			continue
		}
		out = append(out, donHist{At: t, Type: h.Type, Hub: h.Hub, Trip: h.Trip, By: h.By})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].At.Before(out[j].At) })
	return out, true
}

// donHistHidden: thao tác KHÔNG hiện (xem / sửa thông tin người nhận…).
func donHistHidden(t string) bool {
	u := strings.ToUpper(t)
	return strings.Contains(u, "RECEIVER") || strings.Contains(u, "VIEW_") || strings.Contains(u, "PHONE") || strings.Contains(u, "ADDRESS")
}

// donHistVi: thuần — loại thao tác → chữ dễ đọc (chưa biết thì viết thường, bỏ gạch dưới).
func donHistVi(t string) string {
	m := map[string]string{
		"CREATE_ORDER": "Tạo đơn", "PICKED": "Đã lấy hàng", "PICK": "Lấy hàng", "STORING": "Nhập kho",
		"IMPORT": "Nhập kho", "EXPORT": "Xuất kho", "TRANSPORTING": "Luân chuyển", "SORTING": "Phân loại",
		"ASSIGN_TRIP": "Gán vào chuyến", "ADD_TO_TRIP": "Gán vào chuyến", "REMOVE_FROM_TRIP": "Bỏ khỏi chuyến",
		"DELIVERING": "Đang giao", "DELIVERED": "Giao thành công", "DELIVERY_FAIL": "Giao thất bại",
		"RETURN": "Trả hàng", "RETURNED": "Đã trả hàng", "PRINT": "In phiếu", "UPDATE_WEIGHT": "Cập nhật khối lượng",
	}
	if v, ok := m[strings.ToUpper(t)]; ok {
		return v
	}
	s := strings.ToLower(strings.ReplaceAll(t, "_", " "))
	if s == "" {
		return "thao tác"
	}
	return strings.ToUpper(s[:1]) + s[1:]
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
		"transporting": "Đang luân chuyển", "sorting": "Đang phân loại", "delivering": "Đang giao",
		"money_collect_delivering": "Đang thu tiền khi giao", "delivered": "Đã giao", "delivery_fail": "Giao thất bại",
		"waiting_to_return": "Chờ trả hàng", "return": "Trả hàng", "return_transporting": "Đang luân chuyển trả",
		"return_sorting": "Đang phân loại trả", "returning": "Đang trả hàng", "return_fail": "Trả thất bại",
		"returned": "Đã trả hàng", "exception": "Đơn ngoại lệ", "damage": "Hàng hư hỏng", "lost": "Hàng thất lạc",
	}
	if v, ok := m[strings.ToLower(s)]; ok {
		return v
	}
	if s == "" {
		return "không rõ"
	}
	return s
}

func donActionVi(a string) string {
	m := map[string]string{"DELIVER_IN_TRIP": "nằm trong chuyến giao", "PICK_IN_TRIP": "nằm trong chuyến lấy",
		"RETURN_IN_TRIP": "nằm trong chuyến trả"}
	return m[strings.ToUpper(a)]
}

// donHub: thuần — mã kho → chữ (kho mình ghi rõ).
func donHub(id, mine string) string {
	switch {
	case id == "" || id == "0":
		return "—"
	case id == mine:
		return id + " (kho mình)"
	}
	return id
}

// donText: thuần — 1 đơn → tin HTML gọn (không thông tin người nhận).
func donText(d donInfo, mine string) string {
	var b strings.Builder
	b.WriteString("📦 <b>" + esc(d.Code) + "</b> · " + esc(donStatusVi(d.Status)))
	if a := donActionVi(d.Action); a != "" {
		b.WriteString(" (" + a + ")")
	}
	b.WriteString("\n🏠 Lấy " + esc(donHub(d.PickID, mine)) + " → Giao " + esc(donHub(d.DeliverID, mine)))
	b.WriteString("\n📍 Đang ở: " + esc(donHub(d.CurrentID, mine)))
	if d.ReturnID != "" && d.ReturnID != d.PickID {
		b.WriteString(" · trả về " + esc(donHub(d.ReturnID, mine)))
	}
	var kind []string
	for _, t := range d.Tags {
		switch strings.ToLower(t) {
		case "bulky":
			kind = append(kind, "cồng kềnh")
		case "truck":
			kind = append(kind, "xe tải")
		case "fragile":
			kind = append(kind, "dễ vỡ")
		}
	}
	w := fmt.Sprintf("\n⚖️ %s", kgVi(d.Weight))
	if d.ConvWeight > d.Weight {
		w += " (quy đổi " + kgVi(d.ConvWeight) + ")"
	}
	if len(d.Items) > 1 {
		w += fmt.Sprintf(" · %d kiện", len(d.Items))
	}
	if len(kind) > 0 {
		w += " · " + strings.Join(kind, ", ")
	}
	b.WriteString(w)
	if d.ReceiverPay > 0 || d.COD > 0 {
		b.WriteString("\n💰 Người nhận trả " + vndVi(d.ReceiverPay))
		if d.COD > 0 && d.COD != d.ReceiverPay {
			b.WriteString(" (thu hộ " + vndVi(d.COD) + ")")
		}
	}
	if d.Trip != "" {
		b.WriteString("\n🚚 Chuyến " + esc(d.Trip))
		if d.Driver != "" {
			b.WriteString(" · " + esc(d.Driver))
		}
		if !d.Finished.IsZero() {
			b.WriteString(" · xong " + d.Finished.In(time.Local).Format("15:04 02/01"))
		} else if !d.Started.IsZero() {
			b.WriteString(" · đi " + d.Started.In(time.Local).Format("15:04 02/01"))
		}
	}
	if n := len(d.Hist); n > 0 {
		b.WriteString("\n🕐 <b>Lịch sử</b>")
		from := 0
		if n > donHistShow {
			from = n - donHistShow
			b.WriteString(fmt.Sprintf(" (%d dòng gần nhất / %d)", donHistShow, n))
		}
		for _, h := range d.Hist[from:] {
			line := "\n   • " + h.At.In(time.Local).Format("15:04 02/01") + " " + esc(donHistVi(h.Type))
			if h.Hub != "" {
				line += " · " + esc(donHub(h.Hub, mine))
			}
			if h.By != "" {
				line += " · " + esc(h.By)
			}
			b.WriteString(line)
		}
	}
	return b.String()
}

func kgVi(g int64) string {
	if g < 1000 {
		return fmt.Sprintf("%dg", g)
	}
	s := fmt.Sprintf("%.1f", float64(g)/1000)
	return strings.Replace(strings.TrimSuffix(s, ".0"), ".", ",", 1) + "kg"
}

// donPlain: 1 dòng cho AI (không HTML).
func donPlain(d donInfo, mine string) string {
	return strings.ReplaceAll(htmlToPlain(donText(d, mine)), "\n", " · ")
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

// donFetchHTTP: thông tin chính + 3 phần thêm (tiền, chuyến, lịch sử) gọi song song; phần thêm lỗi thì bỏ.
var donFetchHTTP = func(cfg Config, code string) (donInfo, error) {
	if cfg.Session == "" || cfg.LocationID == "" {
		return donInfo{}, errors.New("app chưa có phiên đăng nhập GHN hoặc mã kho")
	}
	var (
		wg             sync.WaitGroup
		cod, rcv       int64
		trip, drv, typ string
		start, end     time.Time
		hist           []donHist
	)
	oc := map[string]string{"orderCode": code}
	wg.Add(3)
	go func() {
		defer wg.Done()
		if st, data, err := donPost(cfg, donCollectPath, oc); err == nil {
			cod, rcv, _ = donParseCollect(st, data)
		}
	}()
	go func() {
		defer wg.Done()
		if st, data, err := donPost(cfg, donDeliverPath, oc); err == nil {
			trip, drv, typ, start, end, _ = donParseDeliver(st, data)
		}
	}()
	go func() {
		defer wg.Done()
		body := map[string]interface{}{"orderCode": code, "paging": map[string]int{"offset": 0, "limit": 1000}}
		if st, data, err := donPost(cfg, donHistPath, body); err == nil {
			hist, _ = donParseHist(st, data)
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
	d.COD, d.ReceiverPay, d.Trip, d.Driver, d.TripType, d.Started, d.Finished, d.Hist = cod, rcv, trip, drv, typ, start, end, hist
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

// donReply: /don MÃ1 MÃ2… (tối đa 5) → tin trả lời.
func donReply(cfg Config, owner bool, args []string, now time.Time) string {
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
		return "📦 " + esc(err.Error()) + "\nCách dùng: <code>/don GRLGF6A9</code> hoặc nói «GRLGF6A9 tới đâu rồi»."
	}
	var parts []string
	for _, c := range codes {
		d, err := donGet(cfg, c, owner, now)
		if err != nil {
			parts = append(parts, "⚠️ <b>"+c+"</b>: "+esc(err.Error()))
			continue
		}
		parts = append(parts, donText(d, cfg.LocationID))
	}
	return strings.Join(parts, "\n\n")
}

func donTeamSetting(cfg Config, args []string) string {
	if len(args) > 0 {
		var on bool
		switch args[0] {
		case "bat", "bật", "on":
			on = true
		case "tat", "tắt", "off":
		default:
			return "Cách dùng: /don nhom · /don nhom bat · /don nhom tat"
		}
		if err := updateCfg(func(c *Config) { c.DonGroup = on }); err != nil {
			return "⚠️ Không lưu được cài đặt: " + esc(err.Error())
		}
		cfg.DonGroup = on
		c, menu := cfg, intemMenuSync
		safeGo("menu-nhom", func() { menu(c) })
	}
	if cfg.DonGroup {
		return "👥 Tra đơn cho nhóm: <b>đang bật</b> — ai trong nhóm kho gõ /don MÃ hoặc «MÃ tới đâu rồi» đều tra được (chỉ trạng thái, kho, khối lượng; không có thông tin khách). Tắt: /don nhom tat"
	}
	return "👥 Tra đơn cho nhóm: <b>đang tắt</b> — chỉ chủ app tra được. Bật: /don nhom bat"
}

// donIntent: thuần — câu nói thường hỏi về đơn ("GRLGF6A9 tới đâu rồi", "tra đơn GRLGF6A9", "mã X giao chưa").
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

func handleDon(cfg Config, t chatTarget, owner bool, args []string) {
	safeGo("don", func() { _ = sendTelegramAt(cfg, t, donReply(freshCfg(cfg), owner, args, time.Now()), true) })
}
