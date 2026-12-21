package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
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
		return 0, time.Time{}, errTrackAuth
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

func rememberEmp(label string) { // label "3022131 Lê Viết Nhật"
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
	trackAutoMax = 2               // thử tối đa bấy nhiêu token từ trình duyệt / lần (API giới hạn rất chặt)
	trackAutoGap = 5 * time.Minute // giữa 2 lần dò trình duyệt
)

var trackAutoLast atomic.Int64

// trackFetch: tra cứu nội bộ cho 1 đơn. Token đã lưu hỏng / chưa có → tự tìm token trong Chrome máy kho
// (đã đăng nhập tracuunoibo.ghn.vn), dùng được thì lưu (mã hoá) cho lần sau.
var trackFetch = func(cfg Config, code string) (trackResult, error) {
	saved, _ := openSecret(cfg.TrackToken)
	if saved != "" {
		res, err := trackCall(saved, code)
		if !errors.Is(err, errTrackAuth) {
			return res, err
		}
	}
	now := time.Now()
	if last := trackAutoLast.Load(); last != 0 && now.Sub(time.Unix(0, last)) < trackAutoGap {
		if saved == "" {
			return trackResult{}, errors.New("chưa có token tra cứu nội bộ")
		}
		return trackResult{}, errTrackAuth
	}
	trackAutoLast.Store(now.UnixNano())
	tried := 0
	for _, tok := range trackBrowserTokens(cfg) {
		if tok == saved {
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
		if errors.Is(err, errTrackAuth) {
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
	if saved == "" && tried == 0 {
		return trackResult{}, errTrackNone
	}
	return trackResult{}, errTrackAuth
}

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
	if err := updateCfg(func(c *Config) { c.TrackToken = sealed }); err != nil {
		return "⚠️ Không lưu được: " + esc(err.Error())
	}
	return "✅ Đã lưu token tra cứu nội bộ (mã hoá, tin của anh đã xoá). Giờ /don đơn đang giao sẽ có mã NV giao."
}
