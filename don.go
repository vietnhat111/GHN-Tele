package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// /don MÃ — tra 1 đơn hàng (2.70.0). Gọi đúng API mà bảng «Đơn hàng» trên nhanh.ghn.vn gọi:
// POST nhanh-api…/order/search/common-info {"order_code":"MÃ"}.
//
// CHỈ hiện 4 dòng (2.70.2, chủ app chọn): trạng thái · kho lấy → giao, đang ở đâu · tiền người nhận trả · chuyến + nhân viên giao.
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
	COD         int64       `json:"-"` // tiền thu hộ của shop
	ReceiverPay int64       `json:"-"` // người nhận phải trả (COD + phí)
	Trip        string      `json:"-"`
	Driver      string      `json:"-"` // nhân viên giao (nhân viên GHN, không phải khách)
	TripType    string      `json:"-"`
	Started     time.Time   `json:"-"`
	Finished    time.Time   `json:"-"`
	TripAdded   time.Time   `json:"-"` // giờ gán vào chuyến (lấy từ lịch sử khi chưa có thông tin giao)
	DriverAt    time.Time   `json:"-"` // giờ NV làm bước giao (tra cứu nội bộ)
	Route       []routeHop  `json:"-"` // hành trình qua kho
	Steps       []trackStep `json:"-"` // nhật ký bước gần nhất (tra cứu nội bộ)
	Note        string      `json:"-"` // ghi chú cho chủ app (token hết hạn…)
}

const (
	donCollectPath = "/api/lastmile/order/get-collected-amount"
	donDeliverPath = "/api/lastmile/delivery/get-delivery-info"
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

// donParseCollect / donParseDeliver: thuần — đọc phần thêm.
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
			DriverID string `json:"driverId"`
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
	drv := r.Data.Driver
	if r.Data.DriverID != "" && drv != "" {
		drv = r.Data.DriverID + " " + drv // mã NV trước tên, dễ đối chiếu trang Danh sách chuyến đi
	}
	return r.Data.Trip, drv, r.Data.Type, start, end, true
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
	switch {
	case id == "" || id == "0":
		return "—"
	case id == mine:
		return id + " (kho mình)"
	}
	return id
}

// donText: thuần — 1 đơn → tin HTML 4 dòng (chủ app chọn 20/12): trạng thái, kho, tiền, chuyến.
// Không có thông tin người nhận.
func donText(d donInfo, mine string) string {
	var b strings.Builder
	b.WriteString("📦 <b>" + esc(d.Code) + "</b> · " + esc(donStatusVi(d.Status)))
	b.WriteString("\n📍 " + esc(donHub(d.PickID, mine)) + " → " + esc(donHub(d.DeliverID, mine)))
	if d.CurrentID != "" && d.CurrentID != d.DeliverID {
		b.WriteString(" · đang ở " + esc(donHub(d.CurrentID, mine)))
	} else if d.CurrentID != "" {
		b.WriteString(" · đã về kho giao")
	}
	if d.ReceiverPay > 0 || d.COD > 0 {
		b.WriteString("\n💰 Người nhận trả " + vndVi(d.ReceiverPay))
		if d.COD > 0 && d.COD != d.ReceiverPay {
			b.WriteString(" (thu hộ " + vndVi(d.COD) + ")")
		}
	}
	b.WriteString(donGoodsText(d, mine))
	if d.Trip != "" || d.Driver != "" { // 2.70.5: không ghi mã chuyến, chỉ ghi nhân viên giao (chủ app chọn)
		if d.Driver != "" {
			b.WriteString("\n🚚 Đã gán NV giao: " + esc(d.Driver))
		} else {
			b.WriteString("\n🚚 Đã gán vào chuyến, chưa rõ nhân viên")
		}
		switch {
		case !d.Finished.IsZero():
			b.WriteString(" · xong " + d.Finished.In(time.Local).Format("15:04 02/01"))
		case !d.Started.IsZero():
			b.WriteString(" · đi " + d.Started.In(time.Local).Format("15:04 02/01"))
		case !d.DriverAt.IsZero():
			b.WriteString(" · giao lúc " + d.DriverAt.In(time.Local).Format("15:04 02/01"))
		case !d.TripAdded.IsZero():
			b.WriteString(" · gán lúc " + d.TripAdded.In(time.Local).Format("15:04 02/01"))
		}
	}
	b.WriteString(routeText(d.Route, mine))
	b.WriteString(donStepsText(d.Steps, mine))
	return b.String()
}

// donStepLabel: tên bước tiếng Việt (mã lạ → tên trạng thái GHN, rồi mới tới mã thô).
var donStepLabel = map[string]string{
	"START_PICKING": "Đi lấy hàng", "PICKED_IN_TRIP": "Đã lấy hàng", "ADD_DELIVERY_TRIP": "Gán chuyến giao",
	"START_DELIVERY": "Bắt đầu giao", "TRANSPORTING": "Trung chuyển", "STORING": "Nhập kho",
	"DELIVERED": "Giao xong", "FAIL_TO_DELIVER": "Giao thất bại",
}

const donStepsShow = 4 // số bước cuối hiện trong /don (màn hình điện thoại)

// donStepsText: thuần — vài bước cuối của đơn: «• 07:05 20/12 Bắt đầu giao · NV 3000001 · kho X».
func donStepsText(steps []trackStep, mine string) string {
	if len(steps) == 0 {
		return ""
	}
	if len(steps) > donStepsShow {
		steps = steps[len(steps)-donStepsShow:]
	}
	var b strings.Builder
	b.WriteString("\n🧭 Các bước gần nhất:")
	for _, st := range steps {
		name := donStepLabel[st.Action]
		if name == "" {
			name = st.Status
		}
		if name == "" {
			name = strings.ToLower(strings.ReplaceAll(st.Action, "_", " "))
		}
		b.WriteString("\n• " + st.At.In(time.Local).Format("15:04 02/01") + " " + esc(name))
		if st.Emp != 0 {
			b.WriteString(" · " + esc(empLabel(st.Emp)))
		}
		if st.Hub != "" && st.Hub != "0" {
			if st.Hub == mine {
				b.WriteString(" · kho mình")
			} else {
				b.WriteString(" · kho " + esc(st.Hub))
			}
		}
	}
	return b.String()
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

// donFetchHTTP: thông tin chính + 2 phần thêm (tiền, chuyến) gọi song song; phần thêm lỗi thì bỏ.
var donFetchHTTP = func(cfg Config, code string) (donInfo, error) {
	if cfg.Session == "" || cfg.LocationID == "" {
		return donInfo{}, errors.New("app chưa có phiên đăng nhập GHN hoặc mã kho")
	}
	var (
		wg             sync.WaitGroup
		cod, rcv       int64
		trip, drv, typ string
		start, end     time.Time
		codFail        int64
		noDeliver      bool
	)
	oc := map[string]string{"orderCode": code}
	wg.Add(2)
	go func() {
		defer wg.Done()
		if st, data, err := donPost(cfg, donCollectPath, oc); err == nil {
			cod, rcv, _ = donParseCollect(st, data)
			codFail = donParseCODFail(st, data)
		}
	}()
	go func() {
		defer wg.Done()
		if donRested(&donDeliverBlockedAt, time.Now()) {
			return
		}
		if st, data, err := donPost(cfg, donDeliverPath, oc); err == nil {
			var ok bool
			if trip, drv, typ, start, end, ok = donParseDeliver(st, data); !ok && st != 200 {
				logf("[don] %s: thông tin giao http %d%s%s", code, st, ghnReason(st, data), restNote(st))
			}
			noDeliver = refused(st)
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
	d.COD, d.ReceiverPay, d.Trip, d.Driver, d.TripType, d.Started, d.Finished = cod, rcv, trip, drv, typ, start, end
	d.CODFail = codFail
	if noDeliver { // phiên vẫn tra được đơn mà riêng phần này bị từ chối → nghỉ; phiên hết hạn thì đã dừng ở trên
		donDeliverBlockedAt.Store(time.Now().UnixNano())
	}
	if d.Trip == "" && !donHistBlocked(time.Now()) { // đang giao: get-delivery-info chưa có → lấy chuyến từ lịch sử thao tác
		body := map[string]interface{}{"orderCode": code, "paging": map[string]int{"offset": 0, "limit": 1000}}
		st, data, err := donPost(cfg, donHistPath, body)
		if err == nil {
			d.Trip, d.TripAdded = donLatestTrip(st, data, cfg.LocationID)
		}
		if d.Trip == "" { // ghi nhật ký để chủ app xem /nhatky khi đơn thiếu dòng 🚚
			logf("[don] %s: không thấy chuyến (lịch sử http %d, %d byte, lỗi %v)%s%s", code, st, len(data), err, ghnReason(st, data), restNote(st))
		}
		if refused(st) {
			donHistBlockedAt.Store(time.Now().UnixNano()) // bị chặn → nghỉ gọi lịch sử
		}
	}
	{ // tra cứu nội bộ: NV giao + nhật ký các bước (mỗi đơn 1 lần gọi, có nhớ 10 phút)
		if res, err := trackFetch(cfg, code); err != nil {
			logf("[don] %s: tra cứu nội bộ: %v", code, err)
			switch {
			case d.Driver != "" || !(d.Trip != "" || donMaybeOut(d.Status)):
				// đơn chưa tới bước giao / đã biết NV → không nhắc token
			case errors.Is(err, errTrackRejected):
				d.Note = "🔑 GHN từ chối bot gọi tra cứu nội bộ dù token trong Chrome vẫn dùng được (GHN có vẻ chỉ cho trình duyệt thật). Chưa lấy được NV giao. Đăng nhập lại trang đó thì bot tự thử token mới."
			case errors.Is(err, errTrackAuth):
				d.Note = "🔑 Token tra cứu nội bộ hết hạn — mở tracuunoibo.ghn.vn trên Chrome máy kho đăng nhập lại (bot tự lấy), hoặc gửi /tokentra."
			case errors.Is(err, errTrackNone):
				d.Note = "🔑 Muốn biết NV giao: đăng nhập tracuunoibo.ghn.vn trên Chrome máy kho 1 lần (bot tự lấy token)."
			}
		} else {
			d.Steps = res.Steps
			if res.Tok != "" {
				d.Route = trackRoute(res.Tok, code)
			}
			if res.Emp != 0 && d.Driver == "" {
				d.Driver, d.DriverAt = empLabel(res.Emp), res.At
			}
		}
	}
	if d.Trip != "" && d.Driver == "" { // có mã chuyến mà chưa biết ai cầm → hỏi chi tiết chuyến
		if st, data, err := donPost(cfg, donTripPath, map[string]string{"trip_code": d.Trip}); err == nil {
			if drv, start, ok := donParseTrip(st, data); ok {
				d.Driver = drv
				if d.Started.IsZero() {
					d.Started = start
				}
			}
		}
	}
	if d.DriverAt.IsZero() {
		rememberEmp(d.Driver) // tên học được (thông tin giao / chi tiết chuyến) → lần sau tra cứu nội bộ có tên
	}
	return d, nil
}

const donTripPath = "/api/lastmile/v2/trip/trip-detail"

// donParseTrip: thuần — chi tiết chuyến → "mã NV tên" + giờ bắt đầu (bỏ SĐT nhân viên, người tạo…).
func donParseTrip(httpCode int, data []byte) (string, time.Time, bool) {
	var r struct {
		Code  int `json:"code"`
		Error int `json:"error"`
		Data  struct {
			DriverID string `json:"driverId"`
			Driver   string `json:"driverName"`
			Start    string `json:"startTime"`
		} `json:"data"`
	}
	if json.Unmarshal(data, &r) != nil || r.Error != 0 || !ghnOK(httpCode, r.Code) || r.Data.Driver == "" {
		return "", time.Time{}, false
	}
	drv := r.Data.Driver
	if r.Data.DriverID != "" {
		drv = r.Data.DriverID + " " + drv
	}
	start, _ := time.Parse(time.RFC3339Nano, r.Data.Start)
	return drv, start, true
}

const donHistPath = "/api/lastmile/history/get-order-history"

// tripCodeRe: mã chuyến GHN, vd 26C22127000DHZC01 (năm + C + mã kho 8 số + đuôi).
var tripCodeRe = regexp.MustCompile(`\b\d{2}C\d{8}[A-Z0-9]{3,10}\b`)

// donLatestTrip: thuần — từ lịch sử thao tác, chuyến được gán GẦN NHẤT + giờ gán. Ưu tiên chuyến của kho mình
// (mã chuyến chứa mã kho, hoặc dòng lịch sử ở kho mình). Mã chuyến lấy ở trường tripCode; trống thì dò trong
// cả dòng lịch sử (GHN hay để trong phần mô tả «Thêm đơn hàng … vào chuyến đi 26C…»).
func donLatestTrip(httpCode int, data []byte, mine string) (string, time.Time) {
	var r struct {
		Code int `json:"code"`
		Data struct {
			Data []json.RawMessage `json:"data"`
		} `json:"data"`
	}
	if json.Unmarshal(data, &r) != nil || !ghnOK(httpCode, r.Code) {
		return "", time.Time{}
	}
	var best, bestMine string
	var at, atMine time.Time
	for _, raw := range r.Data.Data {
		var h struct {
			At   string `json:"createdTime"`
			Hub  string `json:"hubId"`
			Trip string `json:"tripCode"`
		}
		if json.Unmarshal(raw, &h) != nil {
			continue
		}
		t, err := time.Parse(time.RFC3339Nano, h.At)
		if err != nil {
			continue
		}
		trip := h.Trip
		if trip == "" {
			trip = tripCodeRe.FindString(strings.ReplaceAll(string(raw), `\"`, `"`))
		}
		if trip == "" {
			continue
		}
		if t.After(at) {
			best, at = trip, t
		}
		if (len(mine) >= 6 && strings.Contains(trip, mine) || mine != "" && h.Hub == mine) && t.After(atMine) {
			bestMine, atMine = trip, t
		}
	}
	if bestMine != "" {
		return bestMine, atMine
	}
	return best, at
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
		return "📦 " + esc(err.Error()) + "\nCách dùng: <code>/don GRLTST01</code> hoặc nói «GRLTST01 tới đâu rồi»."
	}
	var parts []string
	for _, c := range codes {
		d, err := donGet(cfg, c, owner, now)
		if err != nil {
			parts = append(parts, "⚠️ <b>"+c+"</b>: "+esc(err.Error()))
			continue
		}
		t := donText(d, cfg.LocationID)
		if owner && d.Note != "" {
			t += "\n" + d.Note
		}
		parts = append(parts, t)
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

func handleDon(cfg Config, t chatTarget, owner bool, args []string) {
	safeGo("don", func() { _ = sendTelegramAt(cfg, t, donReply(freshCfg(cfg), owner, args, time.Now()), true) })
}

// donHistBlockedAt: lần cuối API lịch sử trả 401/403 (UnixNano). Bị chặn thì nghỉ 1 giờ, khỏi gọi vô ích.
var donHistBlockedAt atomic.Int64

const donHistRest = 12 * time.Hour // GHN đã không cho thì hỏi lại mỗi đơn cũng vậy

func refused(st int) bool { return st == 401 || st == 403 }

// restNote: thuần — ghi kèm nhật ký để khỏi tưởng là hỏng: phần chính của đơn vẫn tra được.
func restNote(st int) string {
	if !refused(st) {
		return ""
	}
	return fmt.Sprintf(" → GHN không cho bot xem phần này, nghỉ hỏi %d giờ", int(donHistRest.Hours()))
}

func donHistBlocked(now time.Time) bool { return donRested(&donHistBlockedAt, now) }

// donDeliverBlockedAt: như trên cho get-delivery-info (GHN có lúc trả 401 "Phiên làm việc không hợp lệ"
// cho riêng API này dù SESSION vẫn tra được đơn) → nghỉ 1 giờ, khỏi gọi và ghi nhật ký vô ích.
var donDeliverBlockedAt atomic.Int64

func donRested(at *atomic.Int64, now time.Time) bool {
	t := at.Load()
	return t != 0 && now.Sub(time.Unix(0, t)) < donHistRest
}

// ghnReason: thuần — lời GHN báo khi lỗi (để ghi nhật ký), tối đa 160 ký tự; thành công thì rỗng.
func ghnReason(st int, data []byte) string {
	if st == 200 {
		return ""
	}
	var r struct {
		Message string `json:"message"`
		Error   string `json:"error"`
		Code    string `json:"errorCode"`
	}
	_ = json.Unmarshal(data, &r)
	msg := strings.TrimSpace(r.Message + " " + r.Error + " " + r.Code)
	if msg == "" {
		msg = string(data)
	}
	return " — GHN: " + clip(strings.Join(strings.Fields(msg), " "), 160)
}

// donMaybeOut: thuần — trạng thái có thể đã có NV giao (đang giao / giao xong / thất bại / trả…).
// donOutWords: trạng thái có thể đã qua tay NV giao (đang giao, giao lỗi, lưu kho sau khi giao lỗi, hoàn).
var donOutWords = []string{"deliver", "fail", "return", "stor", "waiting"}

func donMaybeOut(status string) bool {
	k := strings.ToLower(status)
	for _, w := range donOutWords {
		if strings.Contains(k, w) {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------- hàng hoá (2.74.0)

var donTagVi = map[string]string{
	"bulky": "cồng kềnh", "truck": "đi xe tải", "fragile": "dễ vỡ", "high_value": "giá trị cao",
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
	var tags []string
	for _, t := range d.Tags {
		k := strings.ToLower(strings.TrimSpace(t))
		if v := donTagVi[k]; v != "" {
			tags = append(tags, v)
		} else if k != "" {
			tags = append(tags, strings.ReplaceAll(k, "_", " "))
		}
	}
	if len(tags) > 0 {
		w = append(w, strings.Join(tags, ", "))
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
				h = "?"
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
				name := "không rõ chỗ"
				if h != "?" {
					name = donHub(h, mine)
				}
				p = append(p, fmt.Sprintf("%d ở %s", at[h], name))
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
		} else {
			x = append(x, strings.ToLower(strings.ReplaceAll(a, "_", " ")))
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

// donFinished: đơn đã xong (giao / trả / huỷ) → không ghi thao tác đang chờ.
func donFinished(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "delivered", "returned", "cancel", "cancelled", "canceled", "lost", "damage", "damaged":
		return true
	}
	return false
}
