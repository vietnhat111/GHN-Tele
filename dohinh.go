package main

// /dohinh — chẩn đoán API GHN, CHỈ chủ app, CHỈ trong chat riêng, CHỈ gọi 1 lần khi chủ gõ lệnh.
// Mục đích: xem "hình dạng" kết quả (tên trường, kiểu, số dòng) của một API anh bắt được ở tab Network,
// để viết tính năng đọc tồn đọng. Không đoán đường dẫn, không tự gọi định kỳ, không lưu kết quả.
// Dùng đúng SESSION app đã có; kết quả báo lại đã che token, số điện thoại, tên người.

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	dohinhMinGap    = 2 * time.Minute // tối đa 1 lần gọi mỗi 2 phút (quy ước dùng API bên thứ ba)
	dohinhMaxReply  = 3200            // giữ tin trả lời gọn, dưới giới hạn Telegram
	dohinhMaxDepth  = 9
	dohinhMaxKeys   = 24
	dohinhStrSample = 28
	dohinhMsgSample = 160     // lời báo lỗi/thông điệp của máy chủ: cho dài hơn để đọc đủ
	dohinhAllRows   = 6       // mảng ngắn hơn mức này thì cho xem từng dòng
	dohinhRowsDepth = 3       // chỉ ở các tầng nông; tầng sâu chỉ lấy dòng mẫu đầu
	dohinhHubToken  = "{kho}" // trong payload, thay bằng mã kho của app
	dohinhMask      = "***"
)

// Chỉ cho gọi tới các máy chủ của GHN này (biến để test thay được).
var dohinhHosts = map[string]bool{
	"inside-prd-api.ghn.vn": true,
	"fe-nhanh-api.ghn.vn":   true,
}

var (
	dohinhMu   sync.Mutex
	dohinhLast time.Time
	dohinhRes  string // kết quả lần gần nhất, trả lại nếu hỏi dồn trong 2 phút
	dohinhAt   time.Time

	reDohinhSecretKey = regexp.MustCompile(`(?i)token|session|authorization|password|secret|cookie`)
	reDohinhPersonKey = regexp.MustCompile(`(?i)phone|mobile|sdt|name|ten|address|diachi|email|driver|customer|receiver|contact`)
	reDohinhDigits    = regexp.MustCompile(`\d{7,}`)
	reDohinhBraceNum  = regexp.MustCompile(`\{(\d+)\}`) // {22127000} gõ nhầm từ {kho} → 22127000
)

// dohinhParse: [GET|POST] <URL> [payload JSON]. Có payload thì mặc định POST.
func dohinhParse(args []string, hub string) (method, target string, body interface{}, err error) {
	if len(args) > 0 {
		switch u := strings.ToUpper(args[0]); u {
		case "GET", "POST":
			method = u
			args = args[1:]
		}
	}
	if len(args) == 0 {
		return "", "", nil, errors.New("thiếu địa chỉ")
	}
	target = strings.Trim(strings.TrimSpace(args[0]), "<>")
	pu, perr := url.Parse(target)
	if perr != nil || pu.Scheme != "https" || pu.Host == "" {
		return "", "", nil, errors.New("địa chỉ phải bắt đầu bằng https://")
	}
	if !dohinhHosts[strings.ToLower(pu.Hostname())] {
		return "", "", nil, fmt.Errorf("chỉ cho gọi máy chủ GHN đã biết, không gọi %s", pu.Hostname())
	}
	if pu.User != nil {
		return "", "", nil, errors.New("địa chỉ không được kèm tài khoản")
	}
	raw := strings.TrimSpace(strings.Join(args[1:], " "))
	if raw != "" {
		raw = strings.ReplaceAll(raw, dohinhHubToken, hub)
		raw = reDohinhBraceNum.ReplaceAllString(raw, "$1")
		var v interface{}
		if jerr := json.Unmarshal([]byte(raw), &v); jerr != nil {
			return "", "", nil, errors.New("payload không phải JSON hợp lệ")
		}
		body = v
		if method == "" {
			method = "POST"
		}
	}
	if method == "" {
		method = "GET"
	}
	if method == "GET" && body != nil {
		return "", "", nil, errors.New("GET không kèm payload")
	}
	return method, target, body, nil
}

// dohinhMaskStr: che số dài (điện thoại, mã) và rút gọn chuỗi dài.
func dohinhMaskStr(key, s string) string {
	if reDohinhSecretKey.MatchString(key) {
		return dohinhMask
	}
	if reDohinhPersonKey.MatchString(key) {
		return dohinhMask
	}
	s = reDohinhDigits.ReplaceAllStringFunc(s, func(d string) string {
		if len(d) <= 4 {
			return d
		}
		return d[:2] + strings.Repeat("*", len(d)-4) + d[len(d)-2:]
	})
	lim := dohinhStrSample
	if k := strings.ToLower(key); k == "message" || k == "msg" || k == "error" || k == "errormessage" {
		lim = dohinhMsgSample
	}
	if r := []rune(s); len(r) > lim {
		s = string(r[:lim]) + "…"
	}
	return s
}

// dohinhShape: mô tả cấu trúc JSON dạng cây, che giá trị nhạy cảm. Thuần, không gọi mạng.
func dohinhShape(v interface{}, key string, depth int) string {
	switch t := v.(type) {
	case nil:
		return "null"
	case bool:
		return fmt.Sprintf("%v", t)
	case float64:
		if reSecretNumKey(key) {
			return dohinhMask
		}
		if t == float64(int64(t)) {
			return fmt.Sprintf("%d", int64(t))
		}
		return fmt.Sprintf("%g", t)
	case string:
		return `"` + dohinhMaskStr(key, t) + `"`
	case []interface{}:
		if len(t) == 0 {
			return "[] (0 dòng)"
		}
		if depth >= dohinhMaxDepth {
			return fmt.Sprintf("[%d dòng]", len(t))
		}
		if len(t) <= dohinhAllRows && depth <= dohinhRowsDepth {
			rows := make([]string, len(t))
			for i, it := range t {
				rows[i] = dohinhShape(it, key, depth+1)
			}
			return fmt.Sprintf("[%d dòng] ", len(t)) + strings.Join(rows, " | ")
		}
		return fmt.Sprintf("[%d dòng] mẫu: %s", len(t), dohinhShape(t[0], key, depth+1))
	case map[string]interface{}:
		if depth >= dohinhMaxDepth {
			return fmt.Sprintf("{%d trường}", len(t))
		}
		keys := make([]string, 0, len(t))
		for k := range t {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var parts []string
		for i, k := range keys {
			if i >= dohinhMaxKeys {
				parts = append(parts, fmt.Sprintf("… +%d trường", len(keys)-i))
				break
			}
			parts = append(parts, k+": "+dohinhShape(t[k], k, depth+1))
		}
		return "{" + strings.Join(parts, ", ") + "}"
	}
	return "?"
}

func reSecretNumKey(key string) bool {
	return reDohinhSecretKey.MatchString(key) || reDohinhPersonKey.MatchString(key)
}

// dohinhReport: gộp mã HTTP + cấu trúc thành tin trả lời (HTML đã thoát).
func dohinhReport(method, target string, code int, data []byte) string {
	head := fmt.Sprintf("🔎 <b>Hình dạng API</b>\n%s <code>%s</code>\nHTTP %d · %d byte\n\n", method, esc(target), code, len(data))
	var v interface{}
	var shape string
	if err := json.Unmarshal(data, &v); err != nil {
		shape = "Không phải JSON: " + esc(truncate(strings.TrimSpace(string(data)), 200))
	} else {
		shape = esc(dohinhShape(v, "", 0))
	}
	out := head + shape
	if r := []rune(out); len(r) > dohinhMaxReply {
		out = string(r[:dohinhMaxReply]) + "…"
	}
	return out
}

// dohinhRun: gọi đúng 1 lần (đã qua giới hạn 2 phút). doReq thay được khi test.
var dohinhDo = func(method, target string, headers map[string]string, body interface{}) (int, []byte, error) {
	return httpJSON(method, target, headers, body)
}

// dohinhCommand: trả tin trả lời. Gọi từ luồng riêng, không chặn vòng nhận tin.
func dohinhCommand(cfg Config, args []string, now time.Time) string {
	if len(args) == 0 {
		return "🔎 <b>/dohinh</b> — xem cấu trúc kết quả của một API GHN (chỉ chủ app, gọi 1 lần mỗi lần gõ)\n" +
			"Dùng: <code>/dohinh https://… </code> hoặc <code>/dohinh POST https://… {\"hub_ids\":[{kho}]}</code>\n" +
			"<code>{kho}</code> được thay bằng mã kho. Kết quả che token, SĐT, tên. Giới hạn 1 lần mỗi 2 phút."
	}
	if cfg.Session == "" {
		return "Chưa có SESSION GHN — app chưa đăng nhập được."
	}
	method, target, body, err := dohinhParse(args, cfg.LocationID)
	if err != nil {
		return "⚠️ " + esc(err.Error())
	}
	dohinhMu.Lock()
	if wait := dohinhMinGap - now.Sub(dohinhLast); !dohinhLast.IsZero() && wait > 0 {
		cached, at := dohinhRes, dohinhAt
		dohinhMu.Unlock()
		note := fmt.Sprintf("⏳ Vừa gọi lúc %s, chờ thêm %d giây mới gọi lại.", at.Format("15:04"), int(wait.Seconds())+1)
		if cached != "" {
			return note + "\nKết quả lần trước:\n\n" + cached
		}
		return note
	}
	dohinhLast = now
	dohinhMu.Unlock()

	hdr := map[string]string{
		"Authorization": "Bearer " + cfg.Session,
		"Origin":        "https://nhanh.ghn.vn",
		"Referer":       "https://nhanh.ghn.vn/",
	}
	if cfg.LocationID != "" {
		hdr["X-WarehouseId"] = cfg.LocationID
	}
	code, data, derr := dohinhDo(method, target, hdr, body)
	if derr != nil {
		return "⚠️ Không gọi được: " + esc(friendlyNetErr(derr))
	}
	res := dohinhReport(method, target, code, data)
	dohinhMu.Lock()
	dohinhRes, dohinhAt = res, now
	dohinhMu.Unlock()
	return res
}
