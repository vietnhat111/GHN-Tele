package main

// 📍 Xe đang ở đâu (2.138.0): định vị GHN theo biển số, đúng nút bản đồ ở tab Sắp đến kho.
// Tin báo 1 xe (sắp đến, tăng mạnh, đổi kiện, trễ) có nút 📍: bấm là vị trí hiện thêm 1 dòng trong chính tin đó.
// Hỏi bằng lời «xe trưa tới đâu rồi» thì câu trả lời kèm vị trí. Chỉ hỏi GHN khi có người hỏi, mỗi xe cách nhau carGap.
// Chữ gốc của tin nằm trong tinden.json (khoá carRef) nên bot mở lại thì nút vẫn dùng được. Xe vào kho thì bỏ nút.
// Lõi thuần: kmBetween, carSay, carKeys, whereAsk.

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	carPrefix   = "vt:"
	carGap      = 2 * time.Minute // hỏi lại trong khoảng này thì dùng vị trí vừa lấy
	carNear     = 5               // km: coi như sắp tới
	carAskMax   = 3               // 1 câu hỏi tra tối đa mấy xe
	carSweepMax = 10              // 1 lần quét gỡ nút tối đa mấy tin
	carKeep     = 100
	earthKm     = 6371
)

// carPos: 1 lần hỏi vị trí. At = lúc hỏi GHN, không phải lúc xe phát định vị.
type carPos struct {
	Lat, Lng float64
	At       time.Time
	OK       bool // GHN có vị trí
}

func (p carPos) link() string {
	return fmt.Sprintf("https://maps.google.com/?q=%.6f,%.6f", p.Lat, p.Lng)
}

var carFieldsOnce sync.Once // ghi nhật ký 1 lần: GHN có trả giờ định vị không

// fetchVehiclePos: vị trí xe hiện tại. err = không hỏi được; OK=false = GHN không có vị trí xe này.
func fetchVehiclePos(c Config, plate string, now time.Time) (p carPos, err error) {
	p.At = now
	code, data, err := httpJSON("POST", apiBase+"/tms/v1/transportation/get-vehicle-location", map[string]string{
		"Authorization": "Bearer " + c.Session,
		"Origin":        "https://nhanh.ghn.vn",
		"Referer":       "https://nhanh.ghn.vn/ktc-van-tai/transport/initialization",
	}, map[string]string{"vehiclePlate": strings.TrimSpace(plate)})
	if err != nil {
		return p, errors.New(friendlyNetErr(err))
	}
	if refused(code) {
		return p, errors.New("GHN không cho xem vị trí xe lúc này")
	}
	if carNoSpot(data) { // GHN báo «Không tìm thấy vị trí của xe» bằng http 500 (gặp thật 2/1/2027): không phải lỗi
		logf("[xe] Vị trí %s: GHN không có định vị của xe này (http %d)", plate, code)
		return p, nil
	}
	if code != http.StatusOK {
		logf("[xe] Vị trí %s: GHN trả http %d, %d byte%s", plate, code, len(data), carSaid(data))
		if code >= http.StatusInternalServerError {
			return p, errors.New("phần định vị xe của GHN đang lỗi, lát nữa anh bấm lại nha")
		}
		return p, fmt.Errorf("GHN trả lời lạ (http %d)", code)
	}
	var r struct {
		Status  string          `json:"status"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data"`
	}
	err = json.Unmarshal(data, &r)
	rows, shaped := carRows(r.Data)
	if err != nil || r.Status != "OK" || len(rows) == 0 {
		why := carWhy(err, r.Status, r.Message, len(data))
		if err == nil && r.Status == "OK" && !shaped { // có dữ liệu mà không phải dạng bot biết đọc
			why = "dữ liệu dạng lạ: " + carPeek(r.Data)
		}
		logf("[xe] Vị trí %s: GHN không trả dòng nào (%s)", plate, why)
		return p, nil
	}
	carFieldsOnce.Do(func() {
		var keys []string
		for k := range rows[0] {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		logf("[xe] Vị trí xe GHN trả có các mục: %s", strings.Join(keys, ", "))
	})
	if p.Lat, p.Lng, p.OK = carCoords(rows[0]); !p.OK {
		logf("[xe] Vị trí %s: GHN có trả 1 dòng nhưng không có toạ độ (%s)", plate, carRow(rows[0]))
	}
	return p, nil
}

const carPeekMax = 200 // ghi tối đa ngần này ký tự của dữ liệu dạng lạ

// carRows: thuần — GHN trả «data» là danh sách dòng hoặc 1 dòng đơn. shaped=false: không phải cả hai (hoặc trống).
func carRows(data json.RawMessage) (rows []map[string]json.RawMessage, shaped bool) {
	if json.Unmarshal(data, &rows) == nil {
		return rows, true
	}
	var one map[string]json.RawMessage
	if json.Unmarshal(data, &one) == nil && one != nil {
		return []map[string]json.RawMessage{one}, true
	}
	return nil, false
}

func carPeek(data json.RawMessage) string {
	r := []rune(string(data))
	return string(r[:min(len(r), carPeekMax)])
}

var (
	carLatKeys = []string{"latitude", "lat"}
	carLngKeys = []string{"longitude", "lng", "long", "lon"}
)

// carCoords: thuần — toạ độ trong 1 dòng: tên mục viết hoa thường đều nhận, số hay chữ số đều nhận,
// nằm ngay trong dòng hoặc trong 1 mục con (vd «location»).
func carCoords(row map[string]json.RawMessage) (lat, lng float64, ok bool) {
	if lat, lng, ok = carPair(row); ok {
		return
	}
	for _, v := range row {
		var sub map[string]json.RawMessage
		if json.Unmarshal(v, &sub) == nil && sub != nil {
			if lat, lng, ok = carPair(sub); ok {
				return
			}
		}
	}
	return 0, 0, false
}

func carPair(row map[string]json.RawMessage) (lat, lng float64, ok bool) {
	pick := func(names []string) float64 {
		for k, v := range row {
			if slices.Contains(names, strings.ToLower(k)) {
				if n := carNum(v); n != 0 {
					return n
				}
			}
		}
		return 0
	}
	lat, lng = pick(carLatKeys), pick(carLngKeys)
	return lat, lng, lat != 0 || lng != 0
}

// carNum: 16.46 hoặc "16.46".
func carNum(v json.RawMessage) float64 {
	var n float64
	if json.Unmarshal(v, &n) == nil {
		return n
	}
	var s string
	if json.Unmarshal(v, &s) == nil {
		n, _ = strconv.ParseFloat(strings.TrimSpace(s), 64)
	}
	return n
}

// carNoSpot: thuần — GHN nói rõ là không có vị trí của xe này (xe không gắn định vị, hoặc chưa phát).
func carNoSpot(data []byte) bool {
	var r struct {
		Message string `json:"message"`
	}
	return json.Unmarshal(data, &r) == nil && strings.Contains(foldVi(r.Message), "khong tim thay vi tri")
}

// carSaid: thuần — lời nhắn GHN kèm theo, cắt ngắn.
func carSaid(data []byte) string {
	var r struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(data, &r) != nil || r.Message == "" {
		return ""
	}
	return " — GHN: " + string([]rune(r.Message)[:min(len([]rune(r.Message)), 120)])
}

// carWhy: thuần — vì sao không có dòng vị trí nào, để /nhatky xe đọc là hiểu.
func carWhy(err error, status, message string, size int) string {
	switch {
	case err != nil:
		return fmt.Sprintf("không đọc được phản hồi %d byte", size)
	case status != "OK":
		return fmt.Sprintf("status %q, lời nhắn %q", status, message)
	}
	return "danh sách rỗng: GHN không có định vị của xe này"
}

// carRow: thuần — tên các mục và toạ độ GHN trả (chỉ 2 mục toạ độ, không ghi mục nào khác).
func carRow(row map[string]json.RawMessage) string {
	var keys []string
	for k := range row {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return "các mục: " + strings.Join(keys, ", ")
}

var (
	carMu   sync.Mutex
	carLast = map[string]carPos{} // biển số → vị trí vừa hỏi
	carRun  sync.Mutex            // mỗi lúc hỏi GHN 1 xe
)

// carLocate: vị trí xe, trong carGap thì dùng lại. again = là kết quả cũ.
func carLocate(cfg Config, plate string, now time.Time) (p carPos, again bool, err error) {
	carRun.Lock()
	defer carRun.Unlock()
	carMu.Lock()
	p, ok := carLast[plate]
	carMu.Unlock()
	if ok && now.Sub(p.At) < carGap {
		return p, true, nil
	}
	if p, err = fetchVehiclePos(cfg, plate, now); err != nil {
		return p, false, err
	}
	carMu.Lock()
	defer carMu.Unlock()
	if len(carLast) >= carKeep {
		carLast = map[string]carPos{}
	}
	carLast[plate] = p
	return p, false, nil
}

// kmBetween: thuần — khoảng cách đường chim bay.
func kmBetween(lat1, lng1, lat2, lng2 float64) float64 {
	rad := func(d float64) float64 { return d * math.Pi / 180 }
	a := math.Pow(math.Sin(rad(lat2-lat1)/2), 2) + math.Cos(rad(lat1))*math.Cos(rad(lat2))*math.Pow(math.Sin(rad(lng2-lng1)/2), 2)
	return 2 * earthKm * math.Asin(math.Min(1, math.Sqrt(a)))
}

// homeSpot: toạ độ kho mình, từ danh sách kho GHN.
func homeSpot(cfg Config, now time.Time) khoInfo {
	h := dsKhoGet(cfg.LocationID)
	if h.Lat == 0 && h.Lng == 0 && cfg.Session != "" {
		dsKhoLoad(cfg, false, now)
		h = dsKhoGet(cfg.LocationID)
	}
	return h
}

// carSay: thuần — «còn cách kho khoảng 42 km». "" = chưa biết toạ độ kho.
func carSay(p carPos, home khoInfo) string {
	if !p.OK || home.Lat == 0 && home.Lng == 0 {
		return ""
	}
	switch km := int(math.Round(kmBetween(p.Lat, p.Lng, home.Lat, home.Lng))); {
	case km < 1:
		return "đang ở ngay gần kho"
	case km <= carNear:
		return fmt.Sprintf("còn cách kho khoảng <b>%d km</b>, sắp tới", km)
	default:
		return fmt.Sprintf("còn cách kho khoảng <b>%s km</b>", thousands(km))
	}
}

// carLine: thuần — dòng 📍 thêm vào tin báo xe.
func carLine(p carPos, home khoInfo) string {
	at := p.At.In(time.Local).Format("15:04")
	if !p.OK {
		return "📍 GHN chưa có vị trí xe này · hỏi lúc " + at
	}
	s := carSay(p, home)
	if s == "" {
		s = "đã có vị trí, bấm Bản đồ để xem"
	}
	return "📍 " + upperFirst(s) + " · xem lúc " + at
}

func carRef(code string) string { return "xe/" + code }

// carKeys: thuần — nút dưới tin báo xe. p = nil: chưa ai hỏi.
func carKeys(code string, p *carPos) map[string]interface{} {
	b := func(text string) map[string]string {
		return map[string]string{"text": text, "callback_data": carPrefix + code}
	}
	row := []map[string]string{b("📍 Xe ở đâu")}
	if p != nil {
		row = []map[string]string{b("🔄 Xem lại")}
		if p.OK {
			row = append([]map[string]string{{"text": "🗺 Bản đồ", "url": p.link()}}, row...)
		}
	}
	return map[string]interface{}{"inline_keyboard": [][]map[string]string{row}}
}

// carFits: mã chuyến vừa 1 nút Telegram thì trả mã. Xe chưa có biển số vẫn gắn nút: biển số tra lúc bấm.
func carFits(it Transport) string {
	code := strings.TrimSpace(it.PartnerTransportationCode)
	if code == "" || len(carPrefix)+len(code) > tgCallbackMax {
		return ""
	}
	return code
}

func findTrip(l []Transport, code string) (Transport, bool) {
	for _, it := range l {
		if it.PartnerTransportationCode == code {
			return it, true
		}
	}
	return Transport{}, false
}

var carEditMu sync.Mutex // sửa tin lần lượt

// carCallback: bấm 📍 Xe ở đâu / 🔄 Xem lại. Ai trong các chat của bot cũng bấm được: chỉ là thông tin xe.
func carCallback(cfg Config, cb *tgCallback, answer func(string), now time.Time) {
	chat, msg := rawIDString(cb.Message.Chat.ID), int64(cb.Message.MessageID)
	if !allowedChat(cfg, chat) {
		answer("")
		return
	}
	code := strings.TrimPrefix(cb.Data, carPrefix)
	s := getSnapshot()
	it, ok := findTrip(s.Up, code)
	switch _, in := findTrip(s.Arr, code); {
	case in:
		answer("🟠 Xe này vào kho rồi.")
		return
	case !ok:
		answer("Chuyến này không còn trong danh sách sắp đến.")
		return
	case blank(it.VehiclePlate):
		answer("Xe chưa gán biển số nên chưa tra được.")
		return
	}
	aiWG.Add(1)
	safeGo("vị trí xe", func() {
		defer aiWG.Done()
		cfg := freshCfg(cfg)
		p, again, err := carLocate(cfg, it.VehiclePlate, now)
		if err != nil {
			answer("⚠️ " + err.Error())
			return
		}
		home := homeSpot(cfg, now)
		var ref *sentRef
		for _, r := range peekSent(carRef(code)) {
			if r.Chat == chat && r.ID == msg {
				ref = &r
			}
		}
		switch {
		case ref == nil: // không còn nhớ tin này: báo bằng bảng nổi
			telPopup(cfg, cb.ID, htmlToPlain(carLine(p, home)))
			return
		case again:
			answer("Vị trí lúc " + p.At.In(time.Local).Format("15:04") + ", vài phút nữa em mới hỏi GHN lại.")
		default:
			answer("")
		}
		carEditMu.Lock()
		defer carEditMu.Unlock()
		err = tgCall(cfg.TelegramToken, "editMessageText", map[string]interface{}{"chat_id": chat, "message_id": msg,
			"text": ref.Text + "\n" + carLine(p, home), "parse_mode": "HTML", "disable_web_page_preview": true, "reply_markup": carKeys(code, &p)})
		if err != nil && !strings.Contains(err.Error(), "not modified") {
			logf("[xe] Không thêm được vị trí vào tin: %v", err)
		}
	})
}

// carSweep: xe không còn ở Sắp đến (vào kho, huỷ…) → gỡ nút 📍 ở các tin cũ của nó. Chữ trong tin giữ nguyên.
func carSweep(cfg Config, up []Transport, now time.Time) {
	type item struct {
		key string
		r   sentRef
	}
	var l []item
	sentMu.Lock()
	loadSentLocked()
	for key, refs := range sentRefs {
		code, ok := strings.CutPrefix(key, carRef(""))
		if !ok {
			continue
		}
		if _, on := findTrip(up, code); on {
			continue
		}
		for _, r := range refs {
			l = append(l, item{key, r})
		}
	}
	sentMu.Unlock()
	if len(l) == 0 {
		return
	}
	sort.Slice(l, func(i, k int) bool { return l[i].r.At < l[k].r.At })
	l = l[:min(len(l), carSweepMax)]
	aiWG.Add(1)
	safeGo("gỡ nút vị trí xe", func() {
		defer aiWG.Done()
		carEditMu.Lock()
		defer carEditMu.Unlock()
		for _, x := range l {
			err := tgCall(cfg.TelegramToken, "editMessageReplyMarkup", map[string]interface{}{"chat_id": x.r.Chat, "message_id": x.r.ID,
				"reply_markup": map[string]interface{}{"inline_keyboard": [][]map[string]string{}}})
			if err != nil && !isPermanent(err) { // mất mạng: lần quét sau gỡ tiếp
				return
			}
			dropSent(x.key, x.r, now)
		}
	})
}

var (
	whereRe     = regexp.MustCompile(` (?:o|toi|den|chay) dau (?:(tien|ca|gio|ngay|buoi|tuan|thang|nam) )?`)
	whereWords  = []string{" dinh vi ", " vi tri ", " ban do ", " bao xa ", " may km ", " bao nhieu km ", " may cay "}
	whereNotCar = []string{" de xe ", " gui xe ", " giu xe ", " nha xe ", " sua xe ", " rua xe ", " mua xe ", " do xe ", " dau xe "}
)

// whereAsk: thuần — có hỏi xe đang ở đâu không. f = câu đã bỏ dấu, có khoảng trắng 2 đầu.
func whereAsk(f string) bool {
	if hasAnyFold(f, whereNotCar...) {
		return false
	}
	if hasAnyFold(f, whereWords...) {
		return true
	}
	m := whereRe.FindStringSubmatch(f)
	return m != nil && m[1] == "" // «tới đầu tiên», «tới đầu ca» không phải hỏi chỗ
}

// carAnswer: phần vị trí kèm theo câu trả lời về xe. "" = không hỏi chỗ, hoặc không xe nào đang trên đường.
func carAnswer(cfg Config, a xeAsk, sel xeSel, now time.Time) string {
	if !a.Where {
		return ""
	}
	var road []Transport
	for _, it := range sel.List {
		if c := it.PartnerTransportationCode; !sel.InKho[c] && !sel.Gone[c] {
			road = append(road, it)
		}
	}
	var l []string
	for i, it := range road {
		if i == carAskMax {
			l = append(l, fmt.Sprintf("Còn %d xe nữa, hỏi tên từng xe giúp em nha.", len(road)-i))
			break
		}
		name := ""
		if len(road) > 1 {
			name = xeName(it) + ": "
		}
		if blank(it.VehiclePlate) {
			l = append(l, "📍 "+name+"xe chưa gán biển số nên chưa tra được vị trí.")
			continue
		}
		p, _, err := carLocate(cfg, it.VehiclePlate, now)
		switch s := carSay(p, homeSpot(cfg, now)); {
		case err != nil:
			l = append(l, "📍 "+name+"em chưa lấy được vị trí, "+esc(err.Error())+".")
		case !p.OK:
			l = append(l, "📍 "+name+"GHN chưa có vị trí xe này.")
		default:
			if s == "" {
				s = "đã có vị trí"
			}
			if name == "" {
				s = upperFirst(s)
			}
			l = append(l, "📍 "+name+s+` · <a href="`+esc(p.link())+`">xem bản đồ</a>`)
		}
	}
	if len(l) == 0 {
		return ""
	}
	return "\n" + strings.Join(l, "\n")
}
