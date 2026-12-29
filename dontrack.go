package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Tra cứu nội bộ (tracuunoibo.ghn.vn) — 2.71.0. Dùng khi /don chưa biết nhân viên giao (đơn đang giao /
// giao thất bại): API lịch sử của nhanh.ghn.vn đòi chữ ký nên bot không dùng; trang tra cứu nội bộ thì chỉ cần
// token riêng (header «Token»), chủ app gửi bằng /tokentra trong chat riêng (bot xoá tin, mã hoá DPAPI).
//
// Chỉ lấy MÃ nhân viên + giờ của bước giao; GHN đã che tên / SĐT (***), bot cũng không đọc địa chỉ.
// GHN giới hạn API này rất chặt (≈2 lần / vài giây) → mỗi lần tra 1 lần gọi, có nhớ 10 phút như /don.

var trackBase = "https://fe-online-gateway.ghn.vn" // biến để test

const (
	trackPath    = "/order-tracking/public-api/internal/tracking-logs"
	trackOrigin  = "https://tracuunoibo.ghn.vn"
	trackSystem  = 8888 // mã «Hệ thống Auto» — không phải người
	trackTimeout = 20 * time.Second
)

// trackDriver: thuần — từ tracking-logs, nhân viên làm bước giao GẦN NHẤT (mã NV, giờ, có phải đang giao).
// Ưu tiên bước START_DELIVER*; không có thì bước mới nhất có trạng thái giao (đang giao / giao xong / thất bại)
// mà không phải thao tác gán (ADD_*) hay hệ thống.
func trackDriver(httpCode int, data []byte) (empID int64, at time.Time, err error) {
	var r struct {
		Code int `json:"code"`
		Data struct {
			Logs []struct {
				Action   string `json:"action_code"`
				Status   string `json:"status"`
				Executor struct {
					ID int64 `json:"employee_id"`
				} `json:"executor"`
				At string `json:"action_at"`
			} `json:"tracking_logs"`
		} `json:"data"`
	}
	if httpCode == 401 || httpCode == 403 {
		return 0, time.Time{}, fmt.Errorf("%w (http %d)%s", errTrackAuth, httpCode, ghnReason(httpCode, data))
	}
	if json.Unmarshal(data, &r) != nil || httpCode != 200 || (r.Code != 200 && r.Code != 0) {
		return 0, time.Time{}, fmt.Errorf("tra cứu nội bộ trả lỗi (http %d)%s", httpCode, ghnReason(httpCode, data))
	}
	var bestStart, bestAny time.Time
	var idStart, idAny int64
	for _, l := range r.Data.Logs {
		t, e := time.Parse(time.RFC3339Nano, l.At)
		id := l.Executor.ID
		if e != nil || id == 0 || id == trackSystem {
			continue
		}
		a, s := strings.ToUpper(l.Action), strings.ToLower(l.Status)
		if strings.HasPrefix(a, "START_DELIVER") && t.After(bestStart) {
			idStart, bestStart = id, t
		}
		if !strings.HasPrefix(a, "ADD_") && strings.Contains(s, "deliver") && t.After(bestAny) {
			idAny, bestAny = id, t
		}
	}
	switch {
	case idStart != 0 && !bestAny.After(bestStart.Add(time.Hour*12)):
		return idStart, bestStart, nil
	case idAny != 0:
		return idAny, bestAny, nil
	}
	return 0, time.Time{}, nil
}

// trackStep: 1 bước trong nhật ký đơn (đã bỏ tên / SĐT / địa chỉ — chỉ mã NV, kho, giờ).
type trackStep struct {
	At     time.Time
	Action string // mã thao tác (START_DELIVERY…)
	Status string // tên trạng thái GHN (tiếng Việt) nếu có
	Hub    string // mã kho nơi làm
	Emp    int64  // mã NV (0 = hệ thống / không rõ)
}

// trackResult: kết quả 1 lần tra cứu nội bộ — NV giao + các bước gần nhất.
type trackResult struct {
	Tok   string // token đã dùng được (để gọi tiếp hành trình)
	Emp   int64
	At    time.Time
	Steps []trackStep // cũ → mới
}

const trackKeepSteps = 12

// trackParse: thuần — NV giao (trackDriver) + nhật ký các bước theo thời gian.
func trackParse(httpCode int, data []byte) (trackResult, error) {
	var res trackResult
	id, at, err := trackDriver(httpCode, data)
	if err != nil {
		return res, err
	}
	res.Emp, res.At = id, at
	var r struct {
		Data struct {
			Logs []struct {
				Action   string `json:"action_code"`
				Status   string `json:"status"`
				Name     string `json:"status_name"`
				Location struct {
					Hub json.Number `json:"warehouse_id"`
				} `json:"location"`
				Executor struct {
					ID int64 `json:"employee_id"`
				} `json:"executor"`
				At string `json:"action_at"`
			} `json:"tracking_logs"`
		} `json:"data"`
	}
	if json.Unmarshal(data, &r) != nil {
		return res, nil
	}
	for _, l := range r.Data.Logs {
		t, e := time.Parse(time.RFC3339Nano, l.At)
		if e != nil {
			continue
		}
		st := trackStep{At: t, Action: strings.ToUpper(l.Action), Status: l.Name, Hub: l.Location.Hub.String()}
		if st.Status == "" {
			st.Status = l.Status
		}
		if l.Executor.ID != trackSystem {
			st.Emp = l.Executor.ID
		}
		res.Steps = append(res.Steps, st)
	}
	sort.SliceStable(res.Steps, func(i, j int) bool { return res.Steps[i].At.Before(res.Steps[j].At) })
	if n := len(res.Steps); n > trackKeepSteps {
		res.Steps = res.Steps[n-trackKeepSteps:]
	}
	return res, nil
}

var errTrackAuth = errors.New("token tra cứu nội bộ hết hạn hoặc sai")

// empNames: mã NV → tên, học từ các lần tra chuyến / thông tin giao (để dòng 🚚 có tên khi biết).
var (
	empMu    sync.Mutex
	empNames = map[string]string{}
)

func rememberEmp(label string) { // label "3000001 Lê Văn Mẫu"
	id, name, ok := strings.Cut(label, " ")
	if !ok || id == "" || name == "" {
		return
	}
	empMu.Lock()
	if len(empNames) > 500 {
		empNames = map[string]string{}
	}
	empNames[id] = name
	empMu.Unlock()
}

func empLabel(id int64) string {
	s := fmt.Sprint(id)
	empMu.Lock()
	defer empMu.Unlock()
	if n := empNames[s]; n != "" {
		return s + " " + n
	}
	return "NV " + s
}

// trackCall: 1 lần gọi tracking-logs với 1 token.
var trackCall = func(tok, code string) (trackResult, error) {
	st, data, err := httpJSONTimeout("POST", trackBase+trackPath, map[string]string{
		"Token":   tok,
		"Origin":  trackOrigin,
		"Referer": trackOrigin + "/",
	}, map[string]string{"order_code": code, "source": "inside_system"}, trackTimeout)
	if err != nil {
		return trackResult{}, errors.New(friendlyNetErr(err))
	}
	return trackParse(st, data)
}

// trackBrowserTokens: token tìm thấy trong trình duyệt máy kho (biến để test).
var trackBrowserTokens = browserTrackTokens

const (
	trackAutoMax = 3               // thử tối đa bấy nhiêu token từ trình duyệt / lần (API giới hạn rất chặt)
	trackAutoGap = 5 * time.Minute // giữa 2 lần dò trình duyệt
)

var trackAutoLast atomic.Int64

// trackFetch: tra cứu nội bộ cho 1 đơn. Token đã lưu hỏng / chưa có → tự tìm token trong Chrome máy kho
// (đã đăng nhập tracuunoibo.ghn.vn), dùng được thì lưu (mã hoá) cho lần sau.
var trackFetch = func(cfg Config, code string) (trackResult, error) {
	saved, _ := openSecret(cfg.TrackToken)
	if saved != "" && !trackDead.has(saved) {
		res, err := trackCall(saved, code)
		if !errors.Is(err, errTrackAuth) {
			res.Tok = saved
			return res, err
		}
		trackDead.add(saved)
	}
	now := time.Now()
	if last := trackAutoLast.Load(); last != 0 && now.Sub(time.Unix(0, last)) < trackAutoGap {
		if saved == "" {
			return trackResult{}, errors.New("chưa có token tra cứu nội bộ")
		}
		return trackResult{}, errTrackAuth
	}
	trackAutoLast.Store(now.UnixNano())
	tried, dead := 0, 0
	for _, tok := range trackBrowserTokens(cfg) {
		if trackDead.has(tok) { // GHN đã từ chối: chờ anh đăng nhập lại để có token mới
			dead++
			continue
		}
		if tried >= trackAutoMax {
			break
		}
		tried++
		if tried > 1 {
			time.Sleep(donMinGap) // API chỉ cho ≈2 lần / vài giây
		}
		res, err := trackCall(tok, code)
		res.Tok = tok
		if errors.Is(err, errTrackAuth) {
			trackDead.add(tok)
			continue
		}
		if err == nil {
			if sealed, e := sealSecret(tok); e == nil {
				_ = updateCfg(func(c *Config) { c.TrackToken = sealed })
				logf("[don] Đã tự lấy token tra cứu nội bộ từ trình duyệt máy kho (%s)", maskToken(tok))
			}
		}
		return res, err
	}
	if tried > 0 {
		logf("[don] GHN từ chối %d token tra cứu nội bộ trong trình duyệt (hết hạn). Đăng nhập lại tracuunoibo.ghn.vn thì bot tự lấy token mới", tried)
	}
	if tried+dead > 0 {
		return trackResult{}, errTrackRejected
	}
	if saved == "" {
		return trackResult{}, errTrackNone
	}
	return trackResult{}, errTrackAuth
}

// tokenSet: các token GHN đã từ chối, chỉ nhớ trong RAM. Gọi lại bằng token chết là vô ích.
type tokenSet struct {
	mu sync.Mutex
	m  map[string]bool
}

func (s *tokenSet) has(t string) bool { s.mu.Lock(); defer s.mu.Unlock(); return s.m[t] }
func (s *tokenSet) reset()            { s.mu.Lock(); defer s.mu.Unlock(); s.m = nil }
func (s *tokenSet) add(t string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.m == nil {
		s.m = map[string]bool{}
	}
	s.m[t] = true
}

var trackDead tokenSet

// errTrackRejected: token lấy từ Chrome (trình duyệt dùng được) nhưng GHN từ chối khi bot gọi.
var errTrackRejected = fmt.Errorf("%w: GHN từ chối bot dù trình duyệt dùng được", errTrackAuth)

var errTrackNone = errors.New("chưa có token tra cứu nội bộ (Chrome máy kho chưa đăng nhập tracuunoibo.ghn.vn)")

// tokenTraCommand: /tokentra <token> — chỉ chủ app, chỉ chat riêng; tin chứa token bị xoá ở bot.go.
func tokenTraCommand(cfg Config, args []string, private bool) string {
	if !private {
		return "🔒 Gửi token trong CHAT RIÊNG với bot thôi anh (tin có token em sẽ xoá ngay)."
	}
	if len(args) == 0 {
		if cfg.TrackToken == "" {
			return "🔑 Chưa có token tra cứu nội bộ. Cách lấy: mở tracuunoibo.ghn.vn → DevTools → Network → tra 1 đơn → bấm «tracking-logs» → Headers → chép giá trị dòng <b>Token</b> → gửi <code>/tokentra GIÁ_TRỊ</code> ở đây."
		}
		return "🔑 Đã có token tra cứu nội bộ. Đổi: <code>/tokentra GIÁ_TRỊ_MỚI</code> · xoá: <code>/tokentra xoa</code>"
	}
	if k := foldVi(args[0]); k == "quet" || k == "lay" { // /tokentra quet [MÃ] — dò lại token trong Chrome ngay, khỏi đợi 5 phút
		trackAutoLast.Store(0)
		trackDead.reset()
		if len(args) < 2 {
			return "🔄 Đã cho dò lại token trong Chrome máy kho ngay. Gõ <code>/don MÃĐƠN</code> (hoặc <code>/tokentra quet MÃĐƠN</code> để thử luôn)."
		}
		return trackProbeText(cfg, strings.ToUpper(args[1]))
	}
	if args[0] == "xoa" || args[0] == "xoá" {
		if err := updateCfg(func(c *Config) { c.TrackToken = "" }); err != nil {
			return "⚠️ Không lưu được: " + esc(err.Error())
		}
		return "🗑 Đã xoá token tra cứu nội bộ."
	}
	tok := strings.TrimSpace(args[0])
	if len(tok) < 20 || strings.ContainsAny(tok, " <>\"'") {
		return "❌ Token có vẻ không đúng (phải là chuỗi dài kiểu 74f3740b-640f-4681-…)."
	}
	sealed, err := sealSecret(tok)
	if err != nil {
		return "❌ Không mã hoá được token trên máy kho: " + esc(err.Error())
	}
	trackDead.reset() // chủ app tự gửi thì cứ thử
	if err := updateCfg(func(c *Config) { c.TrackToken = sealed }); err != nil {
		return "⚠️ Không lưu được: " + esc(err.Error())
	}
	return "✅ Đã lưu token tra cứu nội bộ (mã hoá, tin của anh đã xoá). Giờ /don đơn đang giao sẽ có mã NV giao."
}

// ---------------------------------------------------------------- hành trình qua kho (2.73.0)

const trackRoutePath = "/order-tracking/public-api/internal/transiting-logs"

// routeHop: 1 dòng luân chuyển — kho, giờ, thao tác (nếu có).
type routeHop struct {
	Hub string // tên kho (không có thì mã)
	ID  string // mã kho — để nhận ra «kho mình»
	At  time.Time
	Act string // mô tả thao tác của GHN
	Pkg string // mã kiện / bao
	Emp int64  // mã NV thao tác (0 = không rõ)
}

const (
	routeKeep = 6 // số kho cuối hiện trong /don
	routeOps  = 3 // số thao tác cuối hiện trong /don
	routeHubW = 28
	routeActW = 60
)

var routeGap = 1500 * time.Millisecond

// trackRouteCall: GET transiting-logs (biến để test). Trả JSON thô; lỗi mạng → err.
var trackRouteCall = func(tok, code string) (int, []byte, error) {
	return httpJSONTimeout("GET", trackBase+trackRoutePath+"?order_code="+code, map[string]string{
		"Token":   tok,
		"Origin":  trackOrigin,
		"Referer": trackOrigin + "/",
	}, nil, trackTimeout)
}

// routeParse: thuần — trường theo web tracuunoibo (locationId, locationName, actionTime, description,
// packageCode, userId); vẫn đọc rộng nếu GHN đổi tên. Trả các dòng cũ → mới.
// Không đọc extraInfo / userName / tên / SĐT / địa chỉ khách.
func routeParse(httpCode int, data []byte) ([]routeHop, error) {
	if httpCode == 401 || httpCode == 403 {
		return nil, errTrackAuth
	}
	var root map[string]interface{}
	if json.Unmarshal(data, &root) != nil || httpCode != 200 {
		return nil, fmt.Errorf("hành trình trả lỗi (http %d)", httpCode)
	}
	var hops []routeHop
	for _, it := range firstObjList(root["data"], 0) {
		h := routeHop{Hub: routeHubOf(it), ID: routeStr(it["locationId"]), At: routeTimeOf(it)}
		if h.Hub == "" {
			continue
		}
		h.Act = routeSafeText(routeStr(it["description"]))
		h.Pkg = routeSafeText(routeStr(it["packageCode"]))
		h.Emp, _ = strconv.ParseInt(routeStr(it["userId"]), 10, 64)
		hops = append(hops, h)
	}
	sort.SliceStable(hops, func(i, j int) bool { return hops[i].At.Before(hops[j].At) })
	return hops, nil
}

// routeStr: chuỗi hoặc số JSON → chuỗi.
func routeStr(v interface{}) string {
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x)
	case float64:
		if x != 0 {
			return fmt.Sprintf("%.0f", x)
		}
	}
	return ""
}

var routePhoneRe = regexp.MustCompile(`(\+?84|\b0)([ .\-]?\d){9}`)

// routeSafeText: bỏ cả dòng chữ nếu lẫn số điện thoại.
func routeSafeText(s string) string {
	if routePhoneRe.MatchString(s) {
		return ""
	}
	return s
}

func firstObjList(v interface{}, depth int) []map[string]interface{} {
	if depth > 3 {
		return nil
	}
	switch x := v.(type) {
	case []interface{}:
		var out []map[string]interface{}
		for _, e := range x {
			if m, ok := e.(map[string]interface{}); ok {
				out = append(out, m)
			}
		}
		if len(out) > 0 {
			return out
		}
	case map[string]interface{}:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if l := firstObjList(x[k], depth+1); len(l) > 0 {
				return l
			}
		}
	}
	return nil
}

func routeHubOf(m map[string]interface{}) string {
	if n := routeStr(m["locationName"]); n != "" {
		return n
	}
	if id := routeStr(m["locationId"]); id != "" {
		return id
	}
	var name, id string
	for k, v := range m {
		lk := strings.ToLower(k)
		if !(strings.Contains(lk, "warehouse") || strings.Contains(lk, "hub") || strings.Contains(lk, "station")) {
			continue
		}
		switch x := v.(type) {
		case string:
			if strings.Contains(lk, "name") && x != "" {
				name = x
			} else if x != "" && id == "" {
				id = x
			}
		case float64:
			if x != 0 {
				id = fmt.Sprintf("%.0f", x)
			}
		case map[string]interface{}: // location/warehouse lồng nhau
			if n, ok := x["name"].(string); ok && n != "" {
				name = n
			}
		}
	}
	if name != "" {
		return name
	}
	return id
}

func routeTimeOf(m map[string]interface{}) time.Time {
	var best time.Time
	for k, v := range m {
		lk := strings.ToLower(k)
		if !(strings.Contains(lk, "time") || strings.HasSuffix(lk, "_at") || strings.Contains(lk, "date")) {
			continue
		}
		if ms, ok := v.(float64); ok && ms > 1e12 { // mốc mili-giây
			if t := time.UnixMilli(int64(ms)); best.IsZero() || t.Before(best) {
				best = t
			}
		}
		if s, ok := v.(string); ok {
			for _, f := range []string{time.RFC3339Nano, "2006-01-02T15:04:05", "2006-01-02 15:04:05"} {
				if t, err := time.Parse(f, s); err == nil {
					if best.IsZero() || t.Before(best) {
						best = t
					}
					break
				}
			}
		}
	}
	return best
}

// routeText: thuần — «🗺 Kho A → Kho B → kho mình» + vài thao tác gần nhất.
func routeText(hops []routeHop, mine string) string {
	if len(hops) == 0 {
		return ""
	}
	place := func(h routeHop) string {
		if mine != "" && (h.ID == mine || h.Hub == mine) {
			return "kho mình"
		}
		return esc(clip(h.Hub, routeHubW))
	}
	var parts, ops []string
	last := ""
	for _, h := range hops {
		if h.Hub != last { // liên tiếp cùng kho → gộp
			parts = append(parts, place(h))
			last = h.Hub
		}
		if h.Act == "" {
			continue
		}
		line := "• "
		if !h.At.IsZero() {
			line += h.At.In(time.Local).Format("15:04 02/01") + " "
		}
		line += esc(clip(h.Act, routeActW))
		if h.Pkg != "" {
			line += " " + esc(h.Pkg)
		}
		if h.Emp != 0 {
			line += " · " + esc(empLabel(h.Emp))
		}
		ops = append(ops, line+" · "+place(h))
	}
	if n := len(parts); n > routeKeep {
		parts = parts[n-routeKeep:]
	}
	if n := len(ops); n > routeOps {
		ops = ops[n-routeOps:]
	}
	out := "\n🗺 " + strings.Join(parts, " → ")
	if len(ops) > 0 {
		out += "\n📦 Luân chuyển:\n" + strings.Join(ops, "\n")
	}
	return out
}

// trackRoute: gọi + đọc hành trình; lỗi thì bỏ (chỉ ghi nhật ký).
func trackRoute(tok, code string) []routeHop {
	time.Sleep(routeGap) // API giới hạn rất chặt
	st, data, err := trackRouteCall(tok, code)
	if err != nil {
		logf("[don] %s: hành trình: %s", code, friendlyNetErr(err))
		return nil
	}
	hops, err := routeParse(st, data)
	if err != nil || len(hops) == 0 {
		logf("[don] %s: hành trình không đọc được (http %d, %d byte) %v%s", code, st, len(data), err, ghnReason(st, data))
	}
	return hops
}

// trackProbeText: thử tra cứu nội bộ 1 đơn và báo kết quả ngắn (không hiện token).
func trackProbeText(cfg Config, code string) string {
	res, err := trackFetch(cfg, code)
	switch {
	case err == nil && res.Emp != 0:
		return "✅ Token dùng được. " + esc(code) + ": NV giao " + esc(empLabel(res.Emp)) + "."
	case err == nil:
		return "✅ Token dùng được. " + esc(code) + " chưa có NV giao."
	}
	return "⚠️ Chưa được: " + esc(err.Error())
}
