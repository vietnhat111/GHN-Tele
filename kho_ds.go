package main

// 🗺 Danh sách kho của GHN (2.134.0): đúng danh sách trang Tra cứu đơn hàng tải về để hiện tên kho. Chỉ có mã, tên, toạ độ kho,
// không có gì về khách. Lấy trọn 1 lần rồi nhớ (khods.json); gặp mã lạ mới lấy lại, cách nhau ít nhất dsKhoEvery.
// Lõi thuần: dsKhoParse, dsKhoSearch.

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

var dsKhoBase = "https://fe-hub-prd-api.ghn.vn" // biến để test thay được

const (
	dsKhoURL     = "/hms/v1/location"
	dsKhoScope   = `{"scopeCode":"GHN_HUB"}`
	dsKhoPage    = 1000 // đúng cỡ trang web dùng
	dsKhoPages   = 10
	dsKhoWait    = 20 * time.Second
	dsKhoEvery   = 24 * time.Hour // đã có danh sách: mã lạ thì chờ chừng này mới lấy lại
	dsKhoRest    = 12 * time.Hour // GHN từ chối hay lỗi: nghỉ
	dsKhoResults = 10
)

type khoInfo struct {
	Name string  `json:"n"`
	Lat  float64 `json:"a,omitempty"`
	Lng  float64 `json:"o,omitempty"`
}

type khoList struct {
	At   time.Time          `json:"at"`
	Hubs map[string]khoInfo `json:"hubs"`
}

var (
	dsKhoMu     sync.Mutex // giữ dữ liệu
	dsKhoRun    sync.Mutex // mỗi lúc 1 người đi lấy
	dsKhoLoaded string
	dsKho       khoList
	dsKhoRestAt time.Time
)

func dsKhoPath() string { return filepath.Join(exeDir, "khods.json") }

func dsKhoLoadLocked() {
	if dsKhoLoaded == dsKhoPath() {
		return
	}
	dsKhoLoaded, dsKho, dsKhoRestAt = dsKhoPath(), khoList{}, time.Time{}
	if b, err := os.ReadFile(dsKhoPath()); err == nil {
		_ = json.Unmarshal(b, &dsKho)
	}
}

func dsKhoGet(id string) khoInfo {
	dsKhoMu.Lock()
	defer dsKhoMu.Unlock()
	dsKhoLoadLocked()
	return dsKho.Hubs[id]
}

func dsKhoStat() (n int, at time.Time) {
	dsKhoMu.Lock()
	defer dsKhoMu.Unlock()
	dsKhoLoadLocked()
	return len(dsKho.Hubs), dsKho.At.Local()
}

// dsKhoParse: thuần — đọc 1 trang. n = số kho GHN trả ở trang này.
func dsKhoParse(data []byte) (hubs map[string]khoInfo, n int) {
	hubs = map[string]khoInfo{}
	v, ok := jsonTree(data)
	if !ok {
		return hubs, 0
	}
	num := func(v interface{}) float64 {
		f, _ := strconv.ParseFloat(jsonID(v), 64)
		return f
	}
	var walk func(v interface{})
	walk = func(v interface{}) {
		switch x := v.(type) {
		case []interface{}:
			for _, e := range x {
				walk(e)
			}
		case map[string]interface{}:
			name, isHub := x["locationName"].(string)
			if !isHub {
				for _, e := range x {
					walk(e)
				}
				return
			}
			n++
			if name = oneLine(name, tenKhoNameMax); name == "" {
				return
			}
			for _, k := range []string{"locationId", "locationCode"} {
				if id := jsonID(x[k]); tenKhoIDRe.MatchString(id) {
					hubs[id] = khoInfo{Name: name, Lat: num(x["latitude"]), Lng: num(x["longitude"])}
				}
			}
		}
	}
	walk(v)
	return hubs, n
}

// dsKhoFetch: lấy đủ các trang.
func dsKhoFetch(cfg Config) (map[string]khoInfo, error) {
	all := map[string]khoInfo{}
	for p := 0; p < dsKhoPages; p++ {
		q := url.Values{"q": {dsKhoScope}, "offset": {strconv.Itoa(p * dsKhoPage)}, "limit": {strconv.Itoa(dsKhoPage)}}
		st, data, err := httpJSONTimeout("GET", dsKhoBase+dsKhoURL+"?"+q.Encode(), map[string]string{
			"Authorization": "Bearer " + cfg.Session,
			"Origin":        "https://nhanh.ghn.vn",
			"Referer":       "https://nhanh.ghn.vn/",
			"X-WarehouseId": cfg.LocationID,
		}, nil, dsKhoWait)
		if err != nil {
			return nil, fmt.Errorf("%s", friendlyNetErr(err))
		}
		if st != 200 {
			return nil, fmt.Errorf("GHN trả http %d", st)
		}
		hubs, n := dsKhoParse(data)
		for id, h := range hubs {
			all[id] = h
		}
		if n < dsKhoPage {
			break
		}
	}
	if len(all) == 0 {
		return nil, fmt.Errorf("GHN trả danh sách trống")
	}
	return all, nil
}

// dsKhoNeed: có mã chưa biết tên thì lấy danh sách. Không được thì thôi, /don vẫn hiện mã.
func dsKhoNeed(cfg Config, ids []string, now time.Time) {
	if cfg.Session == "" || !slices.ContainsFunc(ids, func(id string) bool {
		return tenKhoIDRe.MatchString(id) && id != cfg.LocationID && tenKhoName(id) == ""
	}) {
		return
	}
	dsKhoLoad(cfg, false, now)
}

// dsKhoRefresh: /kho — chưa có danh sách thì lấy; /kho lay (chủ app) thì lấy lại ngay.
func dsKhoRefresh(cfg Config, args []string, owner bool, now time.Time) {
	force := owner && len(args) == 1 && foldVi(args[0]) == "lay"
	if n, _ := dsKhoStat(); cfg.Session != "" && (force || n == 0) {
		dsKhoLoad(cfg, force, now)
	}
}

func dsKhoLoad(cfg Config, force bool, now time.Time) {
	dsKhoRun.Lock()
	defer dsKhoRun.Unlock()
	dsKhoMu.Lock()
	dsKhoLoadLocked()
	wait := now.Before(dsKhoRestAt) || len(dsKho.Hubs) > 0 && now.Sub(dsKho.At) < dsKhoEvery
	dsKhoMu.Unlock()
	if wait && !force {
		return
	}
	hubs, err := dsKhoFetch(cfg)
	dsKhoMu.Lock()
	defer dsKhoMu.Unlock()
	if err != nil {
		dsKhoRestAt = now.Add(dsKhoRest)
		logf("[kho] Chưa lấy được danh sách kho: %v", err)
		return
	}
	dsKho, dsKhoRestAt = khoList{At: now, Hubs: hubs}, time.Time{}
	logf("[kho] Đã lấy danh sách %d kho", len(hubs))
	if b, err := json.Marshal(dsKho); err == nil {
		if err := writeFileAtomic(dsKhoPath(), b); err != nil {
			logf("[kho] Không lưu được danh sách kho: %v", err)
		}
	}
}

type khoHit struct {
	ID string
	khoInfo
}

// dsKhoSearch: thuần — các kho có đủ mọi chữ trong câu tìm, tên ngắn trước.
func dsKhoSearch(hubs map[string]khoInfo, text string) (out []khoHit) {
	words := strings.Fields(sayKey(text))
	if len(words) == 0 {
		return nil
	}
	seen := map[string]bool{}
	ids := make([]string, 0, len(hubs))
	for id := range hubs {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		h := hubs[id]
		name := " " + sayKey(h.Name) + " "
		if seen[h.Name] || slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(name, " "+w) }) {
			continue
		}
		seen[h.Name] = true
		out = append(out, khoHit{id, h})
	}
	sort.SliceStable(out, func(i, j int) bool { return len(out[i].Name) < len(out[j].Name) })
	return out
}

func (h khoHit) line() string {
	name := h.Name
	if n := tenKhoTaught(h.ID); n != "" {
		name = n
	}
	s := "• " + h.ID + " · <b>" + esc(name) + "</b>"
	if h.Lat != 0 && h.Lng != 0 {
		s += fmt.Sprintf(` · <a href="https://www.google.com/maps?q=%.6f,%.6f">bản đồ</a>`, h.Lat, h.Lng)
	}
	return s
}

// tenKhoFind: /kho 1119 hoặc /kho Phú Xuân.
func tenKhoFind(text string) string {
	n, _ := dsKhoStat()
	if foldVi(text) == "lay" {
		if n == 0 {
			return "🏬 Chưa lấy được danh sách kho của GHN, xem lý do trong /nhatky."
		}
		return fmt.Sprintf("🏬 Em đang có danh sách <b>%d</b> kho.", n)
	}
	if tenKhoIDRe.MatchString(text) {
		if name := tenKhoName(text); name != "" {
			return "🏬 " + strings.TrimPrefix(khoHit{text, dsKhoOr(text, name)}.line(), "• ")
		}
		return "🏬 Em chưa biết tên kho " + text + "."
	}
	dsKhoMu.Lock()
	dsKhoLoadLocked()
	hits := dsKhoSearch(dsKho.Hubs, text)
	dsKhoMu.Unlock()
	switch {
	case n == 0:
		return "🏬 Em chưa lấy được danh sách kho của GHN nên chưa tìm theo tên được."
	case len(hits) == 0:
		return "🏬 Không thấy kho nào tên «" + esc(clip(text, tenKhoNameMax)) + "»."
	}
	l := []string{fmt.Sprintf("🏬 <b>%d kho</b> khớp «%s»", len(hits), esc(clip(text, tenKhoNameMax)))}
	for i, h := range hits {
		if i == dsKhoResults {
			l = append(l, fmt.Sprintf("… và %d kho nữa, gõ rõ thêm giúp em", len(hits)-i))
			break
		}
		l = append(l, h.line())
	}
	return strings.Join(l, "\n")
}

// dsKhoOr: thông tin trong danh sách, không có thì chỉ có tên.
func dsKhoOr(id, name string) khoInfo {
	h := dsKhoGet(id)
	if h.Name == "" {
		h.Name = name
	}
	return h
}
