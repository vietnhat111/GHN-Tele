package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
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

// trackFetch: gọi tra cứu nội bộ cho 1 đơn (chỉ khi có token).
var trackFetch = func(cfg Config, code string) (int64, time.Time, error) {
	tok, err := openSecret(cfg.TrackToken)
	if err != nil || tok == "" {
		return 0, time.Time{}, errors.New("chưa có token tra cứu nội bộ")
	}
	st, data, err := httpJSONTimeout("POST", trackBase+trackPath, map[string]string{
		"Token":   tok,
		"Origin":  trackOrigin,
		"Referer": trackOrigin + "/",
	}, map[string]string{"order_code": code, "source": "inside_system"}, trackTimeout)
	if err != nil {
		return 0, time.Time{}, errors.New(friendlyNetErr(err))
	}
	return trackDriver(st, data)
}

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
