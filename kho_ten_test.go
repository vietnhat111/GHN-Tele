package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

const dsKhoFake = `{"status":"OK","data":[
{"hrwId":1,"id":"69aa","isEnabled":true,"latitude":16.1,"locationCode":"1119","locationId":1119,"locationName":"(DNG) Kho <Mẫu> Phú Xuân","longitude":108.2,"parentLocation":["PROVINCE/1"]},
{"locationCode":"1220","locationId":1220,"locationName":"(HUE) Phú Xuân"},
{"locationCode":"HUBX","locationId":1330,"locationName":"(HCM) KD Bình Mẫu"},
{"locationCode":"1440","locationId":1440,"locationName":""}],"message":"Thao tác thành công"}`

func TestDsKhoParseSearch(t *testing.T) {
	m, n := dsKhoParse([]byte(dsKhoFake))
	if n != 4 || len(m) != 3 || m["1119"].Name != "(DNG) Kho <Mẫu> Phú Xuân" || m["1119"].Lat != 16.1 || m["1330"].Name != "(HCM) KD Bình Mẫu" {
		t.Fatal(n, m)
	}
	if m, n := dsKhoParse([]byte("<html>")); n != 0 || len(m) != 0 {
		t.Error("trả lời lạ")
	}
	for q, want := range map[string]string{"phu xuan": "1220 1119", "Phú Xuân huế": "1220", "hue phú": "1220", "binh": "1330", "???": "", "xuân mẫu": "1119"} {
		var got []string
		for _, h := range dsKhoSearch(m, q) {
			got = append(got, h.ID)
		}
		if s := strings.Join(got, " "); s != want {
			t.Errorf("%q → %q", q, s)
		}
	}
}

func TestKhoLines(t *testing.T) {
	mine := func(d donInfo) string {
		if d.CurrentID == "2220" {
			return "2220"
		}
		return "1"
	}
	defer botTestDir(t)()
	_ = tenKhoSet(map[string]string{"1119": "Bưu cục Mẫu 1", "2220": "Bưu cục Mẫu 2"})
	for want, d := range map[string]donInfo{
		"📤 Kho gửi: Bưu cục Mẫu 1 (1119)|📥 Kho giao: 1 (kho mình)|📍 Đang ở: đã về kho giao": {PickID: "1119", DeliverID: "1", CurrentID: "1"},
		"📤 Kho gửi: Bưu cục Mẫu 1 (1119)|📥 Kho giao: 1 (kho mình)|📍 Đang ở: còn ở kho gửi":  {PickID: "1119", DeliverID: "1", CurrentID: "1119"},
		"📥 Kho giao: 7|📍 Đang ở: 1 (kho mình)":                                              {DeliverID: "7", CurrentID: "1"},
		"": {CurrentID: "0"},
		// đã giao / đã trả: hàng không còn ở kho, không ghi «Đang ở»
		"📥 Kho giao: 1 (kho mình)": {DeliverID: "1", CurrentID: "1", Status: "DELIVERED"},
		"📥 Kho giao: 8":            {DeliverID: "8", CurrentID: "8", Status: "returned"},
		// kho mình có tên thì hiện tên
		"📥 Kho giao: 7|📍 Đang ở: Bưu cục Mẫu 2 (kho mình)": {DeliverID: "7", CurrentID: "2220", Status: "storing"},
	} {
		if s := strings.Join(tenKhoLines(d, mine(d)), "|"); s != want {
			t.Errorf("%q", s)
		}
	}
}

// khoRig: máy chủ danh sách kho giả. Trả trang do page quyết định.
func khoRig(t *testing.T, page func(offset string) (int, string)) (cfg Config, hits *int) {
	restore := botTestDir(t)
	hits = new(int)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*hits++
		q := r.URL.Query()
		if r.Method != "GET" || r.URL.Path != dsKhoURL || q.Get("q") != dsKhoScope || q.Get("limit") != "1000" || r.Header.Get("Authorization") != "Bearer S" {
			t.Error("sai lời hỏi:", r.Method, r.URL)
		}
		st, body := page(q.Get("offset"))
		w.WriteHeader(st)
		_, _ = w.Write([]byte(body))
	}))
	old := dsKhoBase
	dsKhoBase = srv.URL
	t.Cleanup(func() { dsKhoBase = old; srv.Close(); restore() })
	return Config{Session: "S", LocationID: "22127000"}, hits
}

func TestDsKhoLoad(t *testing.T) {
	st := 200
	cfg, hits := khoRig(t, func(string) (int, string) { return st, dsKhoFake })
	now := time.Now()
	need := func(at time.Time, ids ...string) { dsKhoNeed(cfg, ids, at) }
	if need(now, "22127000", "", "0"); *hits != 0 {
		t.Error("không thiếu tên thì không gọi")
	}
	need(now, "1119")
	need(now, "1119", "1220")
	need(now.Add(time.Hour), "9999")
	if *hits != 1 || tenKhoName("1119") != "(DNG) Kho <Mẫu> Phú Xuân" {
		t.Error("lấy 1 lần rồi nhớ, mã lạ thì chờ:", *hits, tenKhoName("1119"))
	}
	dsKhoLoaded = "" // như vừa bật lại app
	if n, _ := dsKhoStat(); n != 3 {
		t.Error("phải còn trên đĩa:", n)
	}
	st = 401
	need(now.Add(dsKhoEvery+time.Hour), "9999")
	need(now.Add(dsKhoEvery+2*time.Hour), "9999")
	if *hits != 2 || tenKhoName("1220") == "" {
		t.Error("bị từ chối thì nghỉ, giữ danh sách cũ:", *hits)
	}
}

func TestDsKhoPages(t *testing.T) {
	cfg, hits := khoRig(t, func(offset string) (int, string) {
		var from, n int
		_, _ = fmt.Sscan(offset, &from)
		n = 1000
		if from == 1000 {
			n = 5
		}
		var l []string
		for i := 0; i < n; i++ {
			l = append(l, fmt.Sprintf(`{"locationId":%d,"locationName":"Kho %d"}`, 10000+from+i, from+i))
		}
		return 200, `{"data":[` + strings.Join(l, ",") + `]}`
	})
	dsKhoNeed(cfg, []string{"11004"}, time.Now())
	if n, _ := dsKhoStat(); n != 1005 || *hits != 2 || tenKhoName("11004") != "Kho 1004" {
		t.Error("phải lấy đủ các trang:", n, *hits)
	}
}

func TestKhoCommand(t *testing.T) {
	cfg, hits := khoRig(t, func(string) (int, string) { return 200, dsKhoFake })
	run := func(owner bool, s string) string { return tenKhoCommand(strings.Fields(s), owner) }
	if s := run(false, "phú xuân"); !strings.Contains(s, "chưa lấy được danh sách") {
		t.Error(s)
	}
	dsKhoRefresh(cfg, []string{"1119"}, false, time.Now())
	dsKhoRefresh(cfg, []string{"lay"}, false, time.Now())
	if *hits != 1 {
		t.Error("người khác không bắt lấy lại được", *hits)
	}
	if dsKhoRefresh(cfg, []string{"lấy"}, true, time.Now()); *hits != 2 {
		t.Error("chủ app thì được", *hits)
	}
	if s := run(false, "1119"); !strings.Contains(s, "1119 · <b>(DNG) Kho &lt;Mẫu&gt; Phú Xuân</b>") || !strings.Contains(s, "maps?q=16.100000,108.200000") {
		t.Error(s)
	}
	if s := run(false, "phú xuân"); !strings.Contains(s, "2 kho") || !strings.Contains(s, "• 1220 · <b>(HUE) Phú Xuân</b>\n") {
		t.Error(s)
	}
	if s := run(false, "kho này <không> có"); !strings.Contains(s, "Không thấy") || strings.Contains(s, "<không>") {
		t.Error(s)
	}
	if s := run(false, "1119 = X"); !strings.Contains(s, "Chỉ chủ app") {
		t.Error(s)
	}
	run(true, "1119 = Liên Mẫu")
	tenKhoLoaded = ""
	if tenKhoName("1119") != "Liên Mẫu" || !strings.Contains(run(false, "1119"), "Liên Mẫu") || !strings.Contains(run(false, "phú xuân"), "Liên Mẫu") {
		t.Error("tên anh dạy đứng trước", run(false, "1119"))
	}
	if s := run(false, ""); !strings.Contains(s, "<b>3</b> kho") || !strings.Contains(s, "• 1119 · Liên Mẫu") {
		t.Error(s)
	}
	if run(true, "1119 xoá"); tenKhoName("1119") != "(DNG) Kho <Mẫu> Phú Xuân" {
		t.Error("xoá thì về tên GHN")
	}
	for _, bad := range []string{"abc = X", "1119 =", "= X"} {
		if s := run(true, bad); strings.Contains(s, "Đã nhớ") {
			t.Error(bad, s)
		}
	}
	if b, _ := os.ReadFile(tenKhoPath()); strings.Contains(string(b), "Mẫu") {
		t.Error("đã xoá mà còn", string(b))
	}
}
