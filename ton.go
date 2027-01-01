package main

// /backlog (tên cũ /ton) — tồn đọng lấy · giao · trả của kho (báo cáo "Tồn đọng lấy - giao - trả" trên nhanh.ghn.vn).
// QUY ƯỚC dùng API bên thứ ba: CHỈ gọi khi có người hỏi (không quét định kỳ, không tự báo),
// tối đa 1 lần mỗi 2 phút — hỏi dồn thì trả bản đã nhớ kèm giờ lấy. Chỉ đọc.

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	tonMinGap      = 2 * time.Minute
	tonPath        = "/api/core/oss/v1/report/get-general-info"
	tonViewMode    = "CLIENT"
	tonOrderType   = "DAILY_TRIP_NONE"
	tonOldHours    = 24   // nhóm tồn từ 24 giờ trở lên → đánh dấu ⚠️
	tonGramPerKg   = 1000 // GHN trả cân nặng theo gam
	tonHTTPExpired = 401
)

var tonBase = "https://fe-nhanh-api.ghn.vn" // biến để test thay được

type tonBucket struct {
	Duration    string  `json:"duration"` // "0_6", "24_36"… (giờ)
	TotalOrder  int     `json:"total_order"`
	TotalWeight float64 `json:"total_weight"`
}

type tonShift struct {
	Shift      string `json:"shift"`
	TotalOrder int    `json:"total_order"`
}

type tonGroup struct {
	OrderType   string      `json:"order_type"` // PICK / DELIVER / DELIVER_PRIORITY / RETURN
	TotalOrder  int         `json:"total_order"`
	TotalWeight float64     `json:"total_weight"`
	Buckets     []tonBucket `json:"order_inventories"`
	Shifts      []tonShift  `json:"deadline_shift_groups"`
}

type tonResp struct {
	Status  string `json:"status"`
	Message string `json:"message"`
	Data    []struct {
		Groups []tonGroup `json:"general_infos"`
	} `json:"data"`
}

var (
	tonFetchMu sync.Mutex // mỗi lúc chỉ một lần gọi; người hỏi sau chờ rồi dùng bản nhớ
	tonMu      sync.Mutex
	tonCache   []tonGroup
	tonAt      time.Time // giờ lấy bản nhớ
	tonTried   time.Time // giờ gọi gần nhất (kể cả lỗi) — lỗi cũng không gọi dồn

	tonAskRe = regexp.MustCompile(`(^| )ton (dong|kho|bao nhieu|lay|giao|tra|may|the nao|sao|nhieu)( |$)|(^| )backlog( |$)|(^| )(hang|don|con|kho|bao cao|xem|check|coi) ton( |$)|^ton$`)
)

var tonTypeVi = map[string]string{
	"PICK":             "📥 Lấy",
	"DELIVER":          "🚚 Giao",
	"DELIVER_PRIORITY": "⚡ Giao ưu tiên",
	"RETURN":           "↩️ Trả",
}

var tonShiftVi = map[string]string{"MORNING": "sáng", "AFTERNOON": "chiều", "EVENING": "tối", "NIGHT": "đêm",
	"IN_DAY": "trong ngày", "NEXT_DAY": "ngày mai", "OVERDUE": "quá hạn"}

// tonAsk: câu hỏi về tồn đọng ("tồn bao nhiêu", "còn tồn không", "tồn giao sao rồi").
func tonAsk(q string) bool {
	f := strings.NewReplacer("?", " ", "!", " ", ",", " ", ".", " ").Replace(foldVi(q))
	f = strings.Join(strings.Fields(f), " ")
	if strings.Contains(" "+f+" ", " ton tai ") { // "còn tồn tại không" — không phải chuyện hàng tồn
		return false
	}
	return tonAskRe.MatchString(f)
}

// tonDuration: "24_36" → ("24–36 giờ", 24). Dạng lạ thì giữ nguyên chữ.
func tonDuration(d string) (label string, from int) {
	p := strings.Split(d, "_")
	a, errA := strconv.Atoi(p[0])
	if errA != nil {
		return d, 0
	}
	if len(p) == 2 {
		if b, errB := strconv.Atoi(p[1]); errB == nil {
			return fmt.Sprintf("%d–%d giờ", a, b), a
		}
	}
	return fmt.Sprintf("trên %d giờ", a), a
}

// tonKg: gam → "3.614,7 kg" (dấu chấm ngăn nghìn, dấu phẩy thập phân).
func tonKg(gram float64) string {
	tenths := int(gram/tonGramPerKg*10 + 0.5)
	return fmt.Sprintf("%s,%d kg", thousands(tenths/10), tenths%10)
}

// tonSorted: các nhóm giờ xếp từ mới tồn tới tồn lâu (GHN trả không theo thứ tự).
func tonSorted(in []tonBucket) []tonBucket {
	out := append([]tonBucket(nil), in...)
	sort.SliceStable(out, func(i, j int) bool {
		_, a := tonDuration(out[i].Duration)
		_, b := tonDuration(out[j].Duration)
		return a < b
	})
	return out
}

// tonMsg: thuần — dựng tin từ số liệu. stale: đang dùng bản nhớ (chưa đủ 2 phút).
func tonMsg(groups []tonGroup, at time.Time, stale bool) string {
	var b strings.Builder
	fmt.Fprintf(&b, "📦 <b>BACKLOG · TỒN ĐỌNG KHO</b> · lấy lúc %s\n", at.Format("15:04"))
	if len(groups) == 0 {
		b.WriteString("GHN không trả số liệu nào.")
		return b.String()
	}
	for _, g := range groups {
		name := tonTypeVi[g.OrderType]
		if name == "" {
			name = "• " + esc(g.OrderType)
		}
		if g.TotalOrder == 0 {
			fmt.Fprintf(&b, "%s: <b>0</b> đơn\n", name)
			continue
		}
		fmt.Fprintf(&b, "%s: <b>%s</b> đơn · %s\n", name, thousands(g.TotalOrder), tonKg(g.TotalWeight))
		for _, k := range tonSorted(g.Buckets) {
			if k.TotalOrder == 0 {
				continue
			}
			label, from := tonDuration(k.Duration)
			mark := ""
			if from >= tonOldHours {
				mark = " ⚠️"
			}
			fmt.Fprintf(&b, "   • %s: %s%s\n", esc(label), thousands(k.TotalOrder), mark)
		}
		var sh []string
		for _, s := range g.Shifts {
			if s.TotalOrder == 0 {
				continue
			}
			n := tonShiftVi[strings.ToUpper(s.Shift)]
			if n == "" {
				n = strings.ReplaceAll(strings.ToLower(s.Shift), "_", " ")
			}
			sh = append(sh, fmt.Sprintf("%s %d", esc(n), s.TotalOrder))
		}
		if len(sh) > 0 {
			b.WriteString("   • Hạn theo ca: " + strings.Join(sh, " · ") + "\n")
		}
	}
	if stale {
		b.WriteString("<i>Số vừa lấy cách đây chưa tới 2 phút nên em dùng lại.</i>")
	}
	return strings.TrimRight(b.String(), "\n")
}

// tonParse: thuần — đọc phản hồi của GHN.
func tonParse(code int, data []byte) ([]tonGroup, error) {
	if code == tonHTTPExpired {
		return nil, errors.New("phiên đăng nhập GHN hết hạn — mở nhanh.ghn.vn trên Chrome máy kho để app lấy lại")
	}
	var r tonResp
	if err := json.Unmarshal(data, &r); err != nil {
		return nil, fmt.Errorf("GHN trả lời lạ (http %d)", code)
	}
	if r.Status != "OK" {
		return nil, fmt.Errorf("%s (http %d)", truncate(r.Message, 120), code)
	}
	if len(r.Data) == 0 {
		return nil, nil
	}
	return r.Data[0].Groups, nil
}

func tonFetch(cfg Config) ([]tonGroup, error) {
	if cfg.Session == "" || cfg.LocationID == "" {
		return nil, errors.New("app chưa có phiên đăng nhập GHN hoặc mã kho")
	}
	code, data, err := httpJSON("POST", tonBase+tonPath, map[string]string{
		"Authorization": "Bearer " + cfg.Session,
		"Origin":        "https://nhanh.ghn.vn",
		"Referer":       "https://nhanh.ghn.vn/lastmile/report/backlog-lgt",
		"X-WarehouseId": cfg.LocationID,
	}, map[string]interface{}{
		"hub_ids":    []string{cfg.LocationID},
		"view_mode":  tonViewMode,
		"order_type": tonOrderType,
	})
	if err != nil {
		return nil, errors.New(friendlyNetErr(err))
	}
	return tonParse(code, data)
}

// tonReply: bản đầy đủ từng mốc giờ.
func tonReply(cfg Config, now time.Time) string {
	groups, at, stale, note := tonLook(cfg, now)
	return tonJoin(tonMsg, groups, at, stale, note)
}

// tonJoin: thuần — ghép lời báo với số liệu. note khác rỗng mà còn số cũ thì ghi kèm số cũ.
func tonJoin(view func([]tonGroup, time.Time, bool) string, groups []tonGroup, at time.Time, stale bool, note string) string {
	switch {
	case note == "":
		return view(groups, at, stale)
	case at.IsZero():
		return note
	}
	return note + "\n\nSố gần nhất em còn nhớ:\n" + view(groups, at, false)
}

// tonLook: gọi từ luồng nền. Trong 2 phút kể từ lần gọi trước → bản nhớ. note = lời báo khi không lấy được số mới.
func tonLook(cfg Config, now time.Time) (groups []tonGroup, at time.Time, stale bool, note string) {
	tonFetchMu.Lock()
	defer tonFetchMu.Unlock()
	tonMu.Lock()
	recent := !tonTried.IsZero() && now.Sub(tonTried) < tonMinGap
	cache, at := tonCache, tonAt
	if !recent {
		tonTried = now
	}
	tonMu.Unlock()
	if recent {
		if !at.IsZero() {
			return cache, at, true, ""
		}
		return nil, at, false, "⏳ Vừa hỏi GHN xong mà chưa được, anh chờ 2 phút rồi hỏi lại giúp em."
	}
	groups, err := tonFetch(cfg)
	if err != nil {
		return cache, at, false, "⚠️ Chưa lấy được tồn đọng: " + esc(err.Error())
	}
	tonMu.Lock()
	tonCache, tonAt = groups, now
	tonMu.Unlock()
	return groups, now, false, ""
}

// tonFull: thuần — «/backlog full» xin bản từng mốc giờ.
func tonFull(args []string) bool {
	if len(args) == 0 {
		return false
	}
	switch foldVi(args[0]) {
	case "full", "het", "du", "chitiet", "chi":
		return true
	}
	return false
}

// handleTon: trả lời ở nền, không chặn vòng nhận tin. Bản gọn là mặc định; bật bảng thì gửi bảng, Telegram không nhận thì gửi chữ.
func handleTon(cfg Config, t chatTarget, full bool) {
	safeGo("ton", func() {
		cfg := freshCfg(cfg)
		groups, at, stale, note := tonLook(cfg, time.Now())
		view := tonBrief
		if full {
			view = tonMsg
		}
		if cfg.RichTable && !full && note == "" && len(groups) > 0 {
			err := sendRich(cfg, t, tonTable(groups, at, stale), nil)
			if err == nil {
				return
			}
			logf("[ton] Telegram chưa nhận bảng, gửi chữ thường: %v", err)
		}
		_ = sendTelegramAt(cfg, t, tonJoin(view, groups, at, stale, note), true)
	})
}

// tonShort: thuần — 1 dòng cho tổng kết cuối ngày, chỉ lấy · giao · trả (chủ app không cần "ưu tiên" ở đây).
// Dùng dấu phẩy cho ngắn, vừa một dòng trên điện thoại: "📌 Backlog: lấy 117, giao 1.490, trả 25".
func tonShort(groups []tonGroup) string {
	n := map[string]string{}
	for _, g := range groups {
		n[g.OrderType] = "<b>" + thousands(g.TotalOrder) + "</b>"
	}
	if len(n) == 0 {
		return ""
	}
	val := func(k string) string {
		if v, ok := n[k]; ok {
			return v
		}
		return "?"
	}
	return fmt.Sprintf("📌 Backlog: lấy %s, giao %s, trả %s", val("PICK"), val("DELIVER"), val("RETURN"))
}

// blTotals: số đơn backlog lúc tổng kết — lưu theo ngày để so với hôm sau.
type blTotals struct {
	Pick    int `json:"pick"`
	Deliver int `json:"deliver"`
	Return  int `json:"return"`
}

func blOf(groups []tonGroup) *blTotals {
	if len(groups) == 0 {
		return nil
	}
	b := &blTotals{}
	for _, g := range groups {
		switch g.OrderType {
		case "PICK":
			b.Pick = g.TotalOrder
		case "DELIVER":
			b.Deliver = g.TotalOrder
		case "RETURN":
			b.Return = g.TotalOrder
		}
	}
	return b
}

// blDelta: "+8" / "−63" / "=".
func blDelta(now, prev int) string {
	switch d := now - prev; {
	case d > 0:
		return "+" + thousands(d)
	case d < 0:
		return "−" + thousands(-d)
	}
	return "="
}

// tonDaily: thuần — dòng backlog trong tổng kết + dòng so với hôm qua (nếu hôm qua có số):
//
//	📌 Backlog: lấy 121, giao 1.081, trả 21
//	   • so hôm qua: lấy +8, giao −63, trả =
func tonDaily(groups []tonGroup, prev *blTotals) string {
	line := tonShort(groups)
	cur := blOf(groups)
	if line == "" || cur == nil || prev == nil {
		return line
	}
	return line + fmt.Sprintf("\n   • so hôm qua: lấy %s, giao %s, trả %s",
		blDelta(cur.Pick, prev.Pick), blDelta(cur.Deliver, prev.Deliver), blDelta(cur.Return, prev.Return))
}

// tonSummaryGroups: lần gọi GHN TỰ ĐỘNG duy nhất của phần tồn đọng — 1 lần/ngày lúc tổng kết (chủ app đã đồng ý).
// Vẫn theo giới hạn 2 phút: vừa có người hỏi thì dùng lại số đó. Lỗi → nil, không làm hỏng tổng kết.
func tonSummaryGroups(cfg Config, now time.Time) []tonGroup {
	tonFetchMu.Lock()
	defer tonFetchMu.Unlock()
	tonMu.Lock()
	recent := !tonTried.IsZero() && now.Sub(tonTried) < tonMinGap
	cache, at := tonCache, tonAt
	if !recent {
		tonTried = now
	}
	tonMu.Unlock()
	if recent {
		if at.IsZero() {
			return nil
		}
		return cache
	}
	groups, err := tonFetch(cfg)
	if err != nil {
		logf("[ton] Tổng kết: không lấy được tồn đọng: %v", err)
		return nil
	}
	tonMu.Lock()
	tonCache, tonAt = groups, now
	tonMu.Unlock()
	return groups
}
