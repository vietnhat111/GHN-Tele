package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

const khachSample = `{"code":200,"message":"Thao tác thành công","data":{"receiver_name":"Khách <Mẫu>","receiver_phone":"0900000001"},"status":"OK"}`

func TestKhachParse(t *testing.T) {
	if n, tel, err := khachParse(200, []byte(khachSample), false); err != nil || n != "Khách <Mẫu>" || tel != "" {
		t.Errorf("hỏi tên thì không đọc số: %q %q %v", n, tel, err)
	}
	if _, tel, _ := khachParse(200, []byte(khachSample), true); tel != "0900000001" {
		t.Error(tel)
	}
	if n, tel, err := khachParse(200, []byte(`{"code":200,"data":{"receiver_name":"A","receiver_phone":"090***001"}}`), true); err != nil || n != "A" || tel != "" {
		t.Error("số bị che thì bỏ:", tel, err)
	}
	for _, c := range []struct {
		st   int
		body string
	}{{401, `{}`}, {403, khachSample}, {200, `{"code":400,"message":"lỗi"}`}, {200, `{"code":200,"data":{"receiver_name":"*******"}}`}, {200, `<html>`}} {
		if n, tel, err := khachParse(c.st, []byte(c.body), true); err == nil || n+tel != "" {
			t.Errorf("%d %s → %q", c.st, c.body, n)
		}
	}
	for in, want := range map[string]int{"tên khách GRLTST01": 1, "GRLTST01 khách tên gì": 1, "tra GRLTST01": 0, "tên khách là gì": 0, "khách GRLTST01 tới chưa": 0} {
		if got, phone := khachIntent(in); len(got) != want || phone {
			t.Errorf("%q → %v", in, got)
		}
	}
	for _, in := range []string{"sđt khách GRLTST01", "số điện thoại khách GRLTST01", "GRLTST01 cho xin sdt người nhận"} {
		if got, phone := khachIntent(in); len(got) != 1 || !phone {
			t.Errorf("%q → %v %v", in, got, phone)
		}
	}
}

func TestKhachOwnerPrivateOnly(t *testing.T) {
	defer botTestDir(t)()
	var mu sync.Mutex
	var sent []map[string]interface{}
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.URL.Path == khachPath {
			hits++
			_, _ = w.Write([]byte(khachSample))
			return
		}
		if strings.HasSuffix(r.URL.Path, "/sendMessage") {
			var p map[string]interface{}
			b, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(b, &p)
			sent = append(sent, p)
		}
		_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":77}}`))
	}))
	defer srv.Close()
	oi, ot := intemBase, tgBase
	intemBase, tgBase = srv.URL, srv.URL
	khachHits = nil
	defer func() { intemBase, tgBase, khachHits = oi, ot, nil }()
	cfg := Config{Session: "S", LocationID: "22127000", TelegramToken: "T", TelegramChat: "-100", TelegramPersonal: "42"}
	_ = saveCfg(cfg)
	say := func(who, chat, typ, text string) map[string]interface{} {
		handleMessage(cfg, &tgIncoming{MessageID: 9, Text: text, From: user(who), Chat: tgChat{ID: json.RawMessage(chat), Type: typ}}, time.Now())
		aiWG.Wait()
		mu.Lock()
		defer mu.Unlock()
		return sent[len(sent)-1]
	}
	for _, c := range [][2]string{{"42", "-100"}, {"7", "-100"}} {
		for _, q := range []string{"/khach GRLTST01", "bot ơi tên khách GRLTST01", "bot ơi sđt khách GRLTST01"} {
			if p := say(c[0], c[1], "supergroup", q); p["text"] != khachPrivate {
				t.Errorf("%v %q: %v", c, q, p["text"])
			}
		}
	}
	if hits != 0 {
		t.Fatal("trong nhóm thì không được gọi GHN")
	}
	p := say("42", "42", "private", "/khach grltst01")
	txt := p["text"].(string)
	if hits != 1 || !strings.Contains(txt, "GRLTST01</b>: Khách &lt;Mẫu&gt;") || strings.Contains(txt, "0900") || p["protect_content"] != true {
		t.Fatalf("%d %v", hits, p)
	}
	if l := loadDelLocked(); len(l) != 1 || l[0].ID != 77 || l[0].Mins != 10 {
		t.Errorf("phải tự xoá sau 10 phút: %+v", l)
	}
	if p := say("42", "42", "private", "tên khách GRLTST01"); hits != 1 || !strings.Contains(p["text"].(string), "chờ vài giây") {
		t.Errorf("gọi dồn: %d %v", hits, p["text"])
	}
	press := func(who, chat string) string {
		khachMu.Lock()
		khachHits = nil
		khachMu.Unlock()
		handleCallback(cfg, &tgCallback{ID: "1", From: user(who), Data: khachPrefix + "GRLTST01", Message: &tgIncoming{MessageID: 77, Chat: tgChat{ID: json.RawMessage(chat)}}}, time.Now())
		aiWG.Wait()
		mu.Lock()
		defer mu.Unlock()
		return sent[len(sent)-1]["text"].(string)
	}
	if p["reply_markup"] == nil {
		t.Error("phải có nút hiện số")
	}
	if s := press("7", "-100") + press("42", "-100"); hits != 1 || strings.Contains(s, "0900") {
		t.Error("người khác / trong nhóm bấm thì không được gọi GHN", hits)
	}
	if s := press("42", "42"); hits != 2 || !strings.Contains(s, "0900000001") {
		t.Error(hits, s)
	}
	mu.Lock()
	if sent[len(sent)-1]["protect_content"] != true {
		t.Error("tin có số phải cấm chuyển tiếp")
	}
	mu.Unlock()
	if len(loadDelLocked()) != 2 {
		t.Error("tin có số phải tự xoá")
	}
	if s, _ := khachReply(cfg, []string{"GRLTST01", "GRLTST02"}, true, time.Now()); !strings.Contains(s, "Mỗi lần tra 1 mã") {
		t.Error(s)
	}
	_ = filepath.WalkDir(exeDir, func(path string, d os.DirEntry, _ error) error { // không để lại gì trên đĩa
		if b, err := os.ReadFile(path); err == nil && (strings.Contains(string(b), "Mẫu>") || strings.Contains(string(b), "0900000001")) {
			t.Error("lộ thông tin khách trong", path)
		}
		return nil
	})
}

// GHN che tên nhưng vẫn trả số: có số là đủ để gọi. Che cả hai thì báo rõ.
func TestKhachNameHidden(t *testing.T) {
	name, tel, err := khachParse(200, []byte(`{"code":200,"data":{"receiver_name":"***","receiver_phone":"0900000001"}}`), true)
	if err != nil || name != khachHidden || tel != "0900000001" {
		t.Error(name, tel, err)
	}
	if _, _, err = khachParse(200, []byte(`{"code":200,"data":{"receiver_name":"***","receiver_phone":"***"}}`), true); err == nil {
		t.Error("che cả hai phải báo")
	}
}

func TestKhachAddr(t *testing.T) {
	wrap := func(obj string) []byte { return []byte(`{"status":"OK","data":[` + obj + `]}`) }
	const other = `"sender":{"address":"1 Người Gửi"},"pickWarehouse":{"to_address":"2 Kho Lấy"}`
	for _, c := range []struct{ obj, want string }{
		{`{` + other + `,"opsOrder":{"delivery":{"name":"Khách Mẫu","address":" 12 Đường <Thử>,\n Huế "}}}`, "12 Đường <Thử>, Huế"},
		{`{` + other + `,"opsOrder":{"to_address":"5 Ngõ Thử"}}`, "5 Ngõ Thử"},
		{`{"receiverInfo":{"fullAddress":"6 Ngõ Thử"}}`, "6 Ngõ Thử"},
		{`{` + other + `,"address":"3 Không Rõ Của Ai"}`, ""},
		{`{"delivery":{"address":"*** ***","warehouse":{"address":"4 Kho Giao"}}}`, ""},
	} {
		a, names, err := khachAddr(200, wrap(c.obj), "GRLTST01")
		if err != nil || a != c.want {
			t.Errorf("%s: %q %v", c.obj, a, err)
		}
		if s := strings.Join(names, ","); strings.Contains(s, "Thử") || strings.Contains(s, "Gửi") || strings.Contains(s, "Mẫu") {
			t.Error("tên mục lẫn nội dung:", s)
		}
	}
	two := `{"moneyInfo":{"order_code":"GRLTST02"},"to_address":"7 Đơn Khác"},{"moneyInfo":{"order_code":"GRLTST01"},"to_address":"8 Đúng Đơn"}`
	if a, _, _ := khachAddr(200, wrap(two), "GRLTST01"); a != "8 Đúng Đơn" {
		t.Error("nhiều đơn phải lấy đúng mã:", a)
	}
	for _, bad := range []struct {
		st   int
		body string
	}{{401, `{}`}, {500, `{}`}, {200, `{"status":"FAIL"}`}, {200, `x`}} {
		if _, _, err := khachAddr(bad.st, []byte(bad.body), "GRLTST01"); err == nil {
			t.Error("phải báo lỗi:", bad.body)
		}
	}
}

// Nút «Hiện địa chỉ»: chỉ chủ app trong chat riêng mới gọi GHN; địa chỉ ra 1 tin riêng tự xoá; GHN không trả thì báo rõ.
func TestKhachAddrButton(t *testing.T) {
	defer botTestDir(t)()
	var mu sync.Mutex
	var sent, pops []map[string]interface{}
	hits, body := 0, `{"status":"OK","data":[{"opsOrder":{"delivery":{"name":"Khách Mẫu","address":"12 Đường Thử, Huế"}}}]}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if strings.HasPrefix(khachInfoPath, r.URL.Path+"?") {
			if r.Method != "GET" || r.URL.Query().Get("orderCode") != "GRLTST01" || r.Header.Get("User-Agent") != "ghn-tele/"+version {
				t.Error("sai yêu cầu:", r.Method, r.URL, r.Header.Get("User-Agent"))
			}
			hits++
			_, _ = w.Write([]byte(body))
			return
		}
		var p map[string]interface{}
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &p)
		switch {
		case strings.HasSuffix(r.URL.Path, "/sendMessage"):
			sent = append(sent, p)
		case strings.HasSuffix(r.URL.Path, "/answerCallbackQuery"):
			pops = append(pops, p)
		}
		_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":77}}`))
	}))
	defer srv.Close()
	oi, ot := khachInfoBase, tgBase
	khachInfoBase, tgBase = srv.URL, srv.URL
	khachHits = nil
	defer func() { khachInfoBase, tgBase, khachHits = oi, ot, nil }()
	cfg := Config{Session: "S", LocationID: "22127000", TelegramToken: "T", TelegramChat: "-100", TelegramPersonal: "42"}
	_ = saveCfg(cfg)
	press := func(who, chat string) {
		handleCallback(cfg, &tgCallback{ID: "1", From: user(who), Data: khachAddrPre + "GRLTST01", Message: &tgIncoming{MessageID: 5, Chat: tgChat{ID: json.RawMessage(chat)}}}, time.Now())
		aiWG.Wait()
	}
	for _, c := range [][2]string{{"42", "-100"}, {"7", "-100"}, {"7", `"7"`}} { // trong nhóm, người lạ: không gọi GHN, không gửi gì
		press(c[0], c[1])
	}
	mu.Lock()
	if hits != 0 || len(sent) != 0 || len(pops) != 3 || pops[0]["text"] != khachPrivate {
		t.Fatalf("hits=%d sent=%d pops=%v", hits, len(sent), pops)
	}
	mu.Unlock()
	press("42", `"42"`)
	mu.Lock()
	if hits != 1 || len(sent) != 1 || !strings.Contains(sent[0]["text"].(string), "🏠 <b>GRLTST01</b>\n12 Đường Thử, Huế\n") || sent[0]["chat_id"] != "42" {
		t.Fatalf("hits=%d sent=%v", hits, sent)
	}
	body, khachHits = `{"status":"OK","data":[{"moneyInfo":{}}]}`, nil // GHN không trả địa chỉ
	mu.Unlock()
	press("42", `"42"`)
	mu.Lock()
	defer mu.Unlock()
	if len(sent) != 1 || !strings.Contains(pops[len(pops)-1]["text"].(string), "chưa thấy mục địa chỉ") {
		t.Errorf("sent=%d pops=%v", len(sent), pops[len(pops)-1])
	}
	_ = filepath.WalkDir(exeDir, func(path string, d os.DirEntry, _ error) error { // không để lại gì trên đĩa, kể cả nhật ký
		if b, err := os.ReadFile(path); err == nil && (strings.Contains(string(b), "Đường Thử") || strings.Contains(string(b), "Khách Mẫu")) {
			t.Error("lộ địa chỉ hoặc tên khách trong", path)
		}
		return nil
	})
}
