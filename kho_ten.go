package main

// 🏬 Tên kho (2.133.0): /don chỉ nhận được mã kho. Bot tự học tên từ trang «Thông tin đơn hàng» của GHN, nhớ vào khoten.json,
// biết đủ tên rồi thì không gọi nữa. Chủ app dạy hoặc sửa: /kho 1119 = Liên Chiểu, Đà Nẵng.
// Trả lời của trang đó có cả thông tin người gửi, người nhận: ở đây CHỈ lấy tên kho đứng cạnh đúng mã kho đang cần, còn lại bỏ
// ngay, không ghi đĩa, không ghi nhật ký. Trang web che thông tin người gửi và ghi sổ mỗi lần có người bấm xem, nên bot
// không lấy phần đó.
// Lõi thuần: tenKhoNamesIn, tenKhoLines, jsonShape.

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

var orderInfoBase = "https://fe-post-prd-api.ghn.vn" // biến để test thay được

const (
	orderInfoPath   = "/oms/v1/order/information"
	tenKhoNameMax   = 80
	tenKhoNamesMax  = 2000
	tenKhoRest      = 12 * time.Hour // GHN từ chối hoặc không có tên kho: nghỉ rồi mới thử lại
	tenKhoNamesShow = 40
	shapeLines      = 110
)

var (
	tenKhoMu      sync.Mutex
	tenKhoLoaded  string // đã đọc tệp nào
	tenKhoNames   map[string]string
	tenKhoRestAt  atomic.Int64
	tenKhoIDRe    = regexp.MustCompile(`^\d{3,10}$`)
	tenKhoKeyRe   = regexp.MustCompile(`(?i)warehouse|hub|station|location|kho`)
	tenKhoIDKeyRe = regexp.MustCompile(`(?i)_?(id|code)$`)
)

func tenKhoPath() string { return filepath.Join(exeDir, "khoten.json") }

func tenKhoLoadLocked() {
	if tenKhoLoaded == tenKhoPath() {
		return
	}
	tenKhoLoaded, tenKhoNames = tenKhoPath(), map[string]string{}
	if b, err := os.ReadFile(tenKhoPath()); err == nil {
		_ = json.Unmarshal(b, &tenKhoNames)
	}
	if tenKhoNames == nil {
		tenKhoNames = map[string]string{}
	}
}

func tenKhoName(id string) string {
	tenKhoMu.Lock()
	defer tenKhoMu.Unlock()
	tenKhoLoadLocked()
	return tenKhoNames[id]
}

// tenKhoSet: nhớ tên. byHand=false (tự học) thì không đè tên đã có.
func tenKhoSet(m map[string]string, byHand bool) error {
	tenKhoMu.Lock()
	defer tenKhoMu.Unlock()
	tenKhoLoadLocked()
	changed := false
	for id, name := range m {
		if old, ok := tenKhoNames[id]; ok && !byHand || old == name || len(tenKhoNames) >= tenKhoNamesMax && !ok {
			continue
		}
		tenKhoNames[id] = name
		changed = true
	}
	if !changed {
		return nil
	}
	b, err := json.Marshal(tenKhoNames)
	if err != nil {
		return err
	}
	return writeFileAtomic(tenKhoPath(), b)
}

// jsonID: chuỗi hoặc số nguyên JSON → chuỗi.
func jsonID(v interface{}) string {
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x)
	case json.Number:
		return x.String()
	}
	return ""
}

func jsonTree(data []byte) (v interface{}, ok bool) {
	d := json.NewDecoder(strings.NewReader(string(data)))
	d.UseNumber()
	return v, d.Decode(&v) == nil
}

// tenKhoNamesIn: thuần — tên của đúng các mã kho trong want. Chỉ nhận 2 kiểu, để không bao giờ lấy nhầm tên người:
//
//	{"pickWarehouseId":"1119","pickWarehouseName":"…"}   khoá tên cùng gốc với khoá mã, và là khoá nói về kho
//	"pickWarehouse":{"id":"1119","name":"…"}             nằm trong mục nói về kho
func tenKhoNamesIn(data []byte, want []string) map[string]string {
	out := map[string]string{}
	v, ok := jsonTree(data)
	if !ok {
		return out
	}
	take := func(id string, name interface{}) {
		s, _ := name.(string)
		s = oneLine(strings.TrimPrefix(strings.TrimSpace(s), id+" - "), tenKhoNameMax)
		if s != "" && s != id && !phoneRe.MatchString(s) && !strings.Contains(s, "**") {
			out[id] = s
		}
	}
	var walk func(v interface{}, key string)
	walk = func(v interface{}, key string) {
		switch x := v.(type) {
		case []interface{}:
			for _, e := range x {
				walk(e, key)
			}
		case map[string]interface{}:
			for k, e := range x {
				walk(e, k)
				id := jsonID(e)
				if !tenKhoIDRe.MatchString(id) || !slices.Contains(want, id) || !tenKhoIDKeyRe.MatchString(k) {
					continue
				}
				root := tenKhoIDKeyRe.ReplaceAllString(k, "")
				if tenKhoKeyRe.MatchString(root) {
					take(id, x[root+"Name"])
					take(id, x[root+"_name"])
				}
				if tenKhoKeyRe.MatchString(key) || tenKhoKeyRe.MatchString(root) {
					take(id, x["name"])
				}
			}
		}
	}
	walk(v, "")
	return out
}

func orderInfoGet(cfg Config, code string) (int, []byte, error) {
	return httpJSON("GET", orderInfoBase+orderInfoPath+"?orderCode="+url.QueryEscape(code), map[string]string{
		"Authorization": "Bearer " + cfg.Session,
		"Origin":        "https://nhanh.ghn.vn",
		"Referer":       "https://nhanh.ghn.vn/",
		"X-WarehouseId": cfg.LocationID,
	}, nil)
}

// tenKhoLearn: đơn này có kho chưa biết tên thì hỏi GHN 1 lần. Không được thì thôi, /don vẫn hiện mã.
func tenKhoLearn(cfg Config, d donInfo, now time.Time) {
	var want []string
	for _, id := range []string{d.PickID, d.DeliverID, d.CurrentID, d.ReturnID} {
		if tenKhoIDRe.MatchString(id) && id != cfg.LocationID && tenKhoName(id) == "" && !slices.Contains(want, id) {
			want = append(want, id)
		}
	}
	if at := tenKhoRestAt.Load(); len(want) == 0 || at != 0 && now.Sub(time.Unix(0, at)) < tenKhoRest {
		return
	}
	st, data, err := orderInfoGet(cfg, d.Code)
	if err != nil {
		logf("[kho] Hỏi tên kho lỗi: %s", friendlyNetErr(err))
		return
	}
	got := tenKhoNamesIn(data, want)
	if st != 200 || len(got) == 0 {
		tenKhoRestAt.Store(now.UnixNano())
		logf("[kho] Chưa lấy được tên kho %s (http %d, %d byte)", strings.Join(want, ", "), st, len(data))
		return
	}
	if err := tenKhoSet(got, false); err != nil {
		logf("[kho] Không lưu được tên kho: %v", err)
	}
}

// tenKhoLines: phần kho của /don, mỗi ý 1 dòng.
func tenKhoLines(d donInfo, mine string) (l []string) {
	has := func(id string) bool { return id != "" && id != "0" }
	if has(d.PickID) {
		l = append(l, "📤 Kho gửi: "+donHub(d.PickID, mine))
	}
	if has(d.DeliverID) {
		l = append(l, "📥 Kho giao: "+donHub(d.DeliverID, mine))
	}
	if !has(d.CurrentID) {
		return l
	}
	at := donHub(d.CurrentID, mine)
	switch d.CurrentID {
	case d.DeliverID:
		at = "đã về kho giao"
	case d.PickID:
		at = "còn ở kho gửi"
	}
	return append(l, "📍 Đang ở: "+at)
}

// tenKhoCommand: /kho (xem) · /kho 1119 = tên (dạy, sửa) · /kho 1119 xoa.
func tenKhoCommand(args []string, owner bool) string {
	const how = "<i>Dạy hoặc sửa: </i><code>/kho 1119 = Liên Chiểu, Đà Nẵng</code><i> · Xoá: </i><code>/kho 1119 xoa</code>"
	text := strings.Join(args, " ")
	if text == "" {
		tenKhoMu.Lock()
		tenKhoLoadLocked()
		ids := make([]string, 0, len(tenKhoNames))
		for id := range tenKhoNames {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		var b strings.Builder
		b.WriteString(fmt.Sprintf("🏬 <b>TÊN KHO</b> — em biết %d kho\n", len(ids)))
		for i, id := range ids {
			if i == tenKhoNamesShow {
				b.WriteString(fmt.Sprintf("… và %d kho nữa\n", len(ids)-i))
				break
			}
			b.WriteString("• " + id + " · " + esc(tenKhoNames[id]) + "\n")
		}
		tenKhoMu.Unlock()
		return b.String() + "\n" + how
	}
	if id := args[0]; len(args) == 1 && tenKhoIDRe.MatchString(id) {
		if n := tenKhoName(id); n != "" {
			return "🏬 " + id + " · <b>" + esc(n) + "</b>"
		}
		return "🏬 Em chưa biết tên kho " + id + ".\n" + how
	}
	if !owner {
		return "🔒 Chỉ chủ app sửa tên kho. Xem: /kho"
	}
	if len(args) == 2 && tenKhoIDRe.MatchString(args[0]) && foldVi(args[1]) == "xoa" {
		tenKhoMu.Lock()
		defer tenKhoMu.Unlock()
		tenKhoLoadLocked()
		if tenKhoNames[args[0]] == "" {
			return "🏬 Em chưa biết tên kho " + args[0] + "."
		}
		delete(tenKhoNames, args[0])
		b, _ := json.Marshal(tenKhoNames)
		if err := writeFileAtomic(tenKhoPath(), b); err != nil {
			return "⚠️ Chưa lưu được: " + esc(err.Error())
		}
		return "🗑 Đã xoá tên kho " + args[0] + "."
	}
	id, name, ok := strings.Cut(text, "=")
	if id, name = strings.TrimSpace(id), oneLine(name, tenKhoNameMax); !ok || !tenKhoIDRe.MatchString(id) || name == "" {
		return "🏬 " + how
	}
	if err := tenKhoSet(map[string]string{id: name}, true); err != nil {
		return "⚠️ Chưa lưu được: " + esc(err.Error())
	}
	return "🏬 Đã nhớ: " + id + " · <b>" + esc(name) + "</b>"
}

// ---------------------------------------------------------------- /don cautruc: xem GHN trả những mục gì

// jsonShape: thuần — tên các mục và kiểu dữ liệu, KHÔNG có giá trị. Mục nào trùng mã kho của đơn thì ghi là kho gì.
func jsonShape(data []byte, d donInfo) string {
	v, ok := jsonTree(data)
	if !ok {
		return ""
	}
	tag := func(s string) string {
		var l []string
		for _, h := range [][2]string{{d.PickID, "kho gửi"}, {d.DeliverID, "kho giao"}, {d.CurrentID, "kho hiện tại"}, {d.ReturnID, "kho trả"}} {
			if h[0] != "" && h[0] == s {
				l = append(l, h[1])
			}
		}
		return strings.Join(l, ", ")
	}
	var out []string
	var walk func(v interface{}, name, pad string)
	walk = func(v interface{}, name, pad string) {
		switch x := v.(type) {
		case map[string]interface{}:
			out = append(out, pad+name+" {}")
			keys := make([]string, 0, len(x))
			for k := range x {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				walk(x[k], clip(k, 40), pad+" ")
			}
		case []interface{}:
			out = append(out, fmt.Sprintf("%s%s [%d]", pad, name, len(x)))
			if len(x) > 0 {
				walk(x[0], "0", pad+" ")
			}
		default:
			kind := "chữ"
			switch y := x.(type) {
			case nil:
				kind = "trống"
			case bool:
				kind = "có/không"
			case json.Number:
				kind = "số"
			case string:
				if strings.Contains(y, "**") {
					kind = "chữ bị che"
				} else if y == "" {
					kind = "trống"
				}
			}
			if t := tag(jsonID(x)); t != "" {
				kind += " = " + t
			}
			out = append(out, pad+name+": "+kind)
		}
	}
	walk(v, "gốc", "")
	if n := len(out); n > shapeLines {
		out = append(out[:shapeLines], fmt.Sprintf("… và %d mục nữa", n-shapeLines))
	}
	return strings.Join(out, "\n")
}

func shapeReply(cfg Config, code string, now time.Time) string {
	d, err := donGet(cfg, code, true, now)
	if err != nil {
		return "⚠️ " + esc(err.Error())
	}
	st, data, err := orderInfoGet(cfg, code)
	if err != nil {
		return "⚠️ " + esc(friendlyNetErr(err))
	}
	if refused(st) {
		return "🔒 GHN không cho bot đọc trang Thông tin đơn hàng. Tên kho thì anh dạy bằng <code>/kho 1119 = tên kho</code>."
	}
	s := jsonShape(data, d)
	if s == "" {
		return fmt.Sprintf("⚠️ GHN trả lời lạ (http %d).", st)
	}
	tenKhoRestAt.Store(0)
	return "🧩 Các mục GHN trả, chỉ có tên mục, không có nội dung:\n<pre>" + esc(clip(s, 3400)) + "</pre>"
}
