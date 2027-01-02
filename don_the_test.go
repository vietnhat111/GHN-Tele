package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestDonTeamText(t *testing.T) {
	defer botTestDir(t)()
	_ = tenKhoSet(map[string]string{"1119": "(XX) Mẫu 1", "2220": "(YY) Mẫu 2", "111": "(HUE) Phú Mẫu"})
	base := donInfo{Code: "GRLTST01", Status: "storing", PickID: "1119", DeliverID: "111", CurrentID: "111", ReceiverPay: 68998, Weight: 5000, ConvWeight: 16900, Value: 2760000, Length: 66, Width: 40, Height: 32, Tags: []string{"truck", "bulky"}}
	with := func(f func(d *donInfo)) donInfo { d := base; f(&d); return d }
	for want, d := range map[string]donInfo{
		"📦 GRLTST01 · Đang lưu kho|📍 Kho Phú Mẫu ← (XX) Mẫu 1|💰 68.998đ · 5 kg, cồng kềnh": base,
		"📦 GRLTST01 · Đã giao": with(func(d *donInfo) { d.Status = "DELIVERED" }),
		"📦 GRLTST01 · Đang lưu kho|📍 (XX) Mẫu 1 → Kho Phú Mẫu|💰 68.998đ · 5 kg, cồng kềnh":                                                with(func(d *donInfo) { d.CurrentID = "1119" }),
		"📦 GRLTST01 · Đang lưu kho|⚠️ Đơn này giao ở kho khác: (YY) Mẫu 2|📍 Kho Phú Mẫu ← (XX) Mẫu 1|💰 68.998đ · 5 kg, cồng kềnh, 2 kiện": with(func(d *donInfo) { d.DeliverID = "2220"; d.Items = make([]donItem, 2) }),
		"📦 GRLTST01 · Đang lưu kho|📍 Kho Phú Mẫu → (YY) Mẫu 2|💰 68.998đ · 5 kg, cồng kềnh":                                                with(func(d *donInfo) { d.DeliverID, d.PickID = "2220", "111" }),
		"📦 GRLTST01": {Code: "GRLTST01"},
	} {
		if s := strings.ReplaceAll(plain(donTeam(d, "111", false)), "\n", "|"); s != want {
			t.Errorf("\n%s\n%s", s, want)
		}
	}
	for want, d := range map[string]donInfo{
		"📦 GRLTST01 · Đang lưu kho · Kho Phú Mẫu · thu 68.998đ":          base,
		"📦 GRLTST01 · Đã giao":                                           with(func(d *donInfo) { d.Status = "delivered" }),
		"📦 GRLTST01 · Đang lưu kho · ⚠️ giao ở (YY) Mẫu 2 · thu 68.998đ": with(func(d *donInfo) { d.DeliverID = "2220" }),
	} {
		if s := plain(donTeamRow(d, "111")); s != want {
			t.Errorf("%q", s)
		}
	}
	if s := donCollect(with(func(d *donInfo) { d.Status = "returning" })); s != 0 {
		t.Error("đơn hoàn không thu khách", s)
	}
	done := with(func(d *donInfo) { d.Status = "delivered" })
	if s := plain(donOnCard("📦 <b>GRLTST01</b>"+notPrinted+"\n♻️ dòng", done, "111", "")); s != "📦 GRLTST01 · Đã giao\n⚠️ Đơn này xong rồi, xem lại có cần in không.\n♻️ dòng" {
		t.Errorf("%q", s)
	}
	if s := plain(donOnCard("✅ Đã in <b>GRLTST01</b> cho Hiếu\nthêm", done, "111", "👤 A")); s != "📦 GRLTST01 · Đã giao\n👤 A\n✅ Đã in cho Hiếu\nthêm" {
		t.Errorf("%q", s)
	}
	for _, id := range []string{"storing", "delivered", "returning"} {
		if donTelWhy(with(func(d *donInfo) { d.Status = id }), "111") != "" {
			t.Error("xem số", id)
		}
	}
	if donTelWhy(base, "7") == "" || donTelWhy(donInfo{}, "") == "" {
		t.Error("đơn không giao ở kho mình thì không xem số")
	}
	if telShow("84900000001") != "0900 000 001" || telShow("+84900000001") != "0900 000 001" || telShow("0900000001") != "0900 000 001" {
		t.Error(telShow("84900000001"))
	}
}

func TestTelTake(t *testing.T) {
	telMu.Lock()
	telHits = map[string][]time.Time{}
	telMu.Unlock()
	now := time.Now()
	for i := 0; i < donTelHour; i++ {
		if !telTake("7", now) {
			t.Fatal(i)
		}
	}
	if telTake("7", now) || !telTake("8", now) {
		t.Error("giới hạn theo từng người")
	}
	telBack("7")
	if !telTake("7", now) || telTake("7", now) || !telTake("7", now.Add(time.Hour)) {
		t.Error("trả lượt, qua giờ")
	}
}

// Cả vòng: gửi mã → Tra đơn → Số khách → in, qua đúng đường nhận nút của bot.
func TestDonCardFlow(t *testing.T) {
	r := newListRig(t)
	status, tel, var2 := "storing", "0900000001", sync.Mutex{}
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		var2.Lock()
		defer var2.Unlock()
		switch q.URL.Path {
		case khachPath:
			hits++
			_, _ = w.Write([]byte(`{"code":200,"data":{"receiver_name":"Khách Mẫu","receiver_phone":"` + tel + `"}}`))
		case donCollectPath:
			_, _ = w.Write([]byte(`{"code":200,"data":{"receiverPayAmount":68998}}`))
		case donPath:
			_, _ = w.Write([]byte(`{"code":0,"data":{"orderCode":"GRLTST01","status":"` + status + `","weight":5000,"orderValue":2760000,"currentId":"1","pickId":"1119","deliverId":"1"}}`))
		default:
			_, _ = w.Write([]byte(`{"code":0,"data":"https://online-gateway.ghn.vn/a5/public-api/print80x80?token=t","status":"OK"}`))
		}
	}))
	defer srv.Close()
	oi, ok := intemBase, dsKhoBase
	intemBase, dsKhoBase = srv.URL, srv.URL
	defer func() { intemBase, dsKhoBase = oi, ok }()
	fresh := func() {
		donMu.Lock()
		donCache, donHits, donAny = map[string]donCached{}, nil, time.Time{}
		donMu.Unlock()
		khachMu.Lock()
		khachHits = nil
		khachMu.Unlock()
	}
	clean := func() {
		fresh()
		donCardMu.Lock()
		donCards = map[string]*donCard{}
		donCardMu.Unlock()
		telMu.Lock()
		telHits = map[string][]time.Time{}
		telMu.Unlock()
	}
	clean()
	defer clean()
	_ = tenKhoSet(map[string]string{"1119": "(XX) Mẫu 1"})
	since := func(f func()) string { // các lời gọi Telegram do f gây ra
		n := len(r.log())
		f()
		aiWG.Wait()
		return r.log()[n:]
	}
	press := func(who, chat, data string) string {
		return since(func() {
			handleCallback(loadCfg(), &tgCallback{ID: "1", From: user(who), Data: data, Message: &tgIncoming{MessageID: 77, Chat: tgChat{ID: json.RawMessage(chat)}}}, time.Now())
		})
	}
	open := func(from, chat string) string {
		m := &tgIncoming{MessageID: 5, Text: "GRLTST01", From: user(from), Chat: tgChat{ID: json.RawMessage(chat)}}
		return since(func() {
			n := len(r.log()) // đo trước: thẻ gửi ở luồng nền, có khi ra ngay
			if !listPlain(loadCfg(), m, time.Now()) {
				t.Fatal("không nhận mã")
			}
			soon(t, "thẻ mã", func() bool {
				return strings.Count(r.log()[n:], "chưa in hôm nay") > 0 || strings.Contains(r.log()[n:], "vừa in xong")
			})
			time.Sleep(30 * time.Millisecond)
		})
	}

	// chưa bật tra đơn cho nhóm: thẻ như cũ, bấm nút giả cũng không được
	if s := open("7", "-100"); strings.Contains(s, donCardLook) {
		t.Fatal(s)
	}
	if s := press("7", "-100", donCardLook); !strings.Contains(s, "chưa mở tra đơn") {
		t.Error(s)
	}
	_ = updateCfg(func(c *Config) { c.DonGroup = true })
	s := open("7", "-100")
	if i, j := strings.Index(s, donCardLook), strings.Index(s, listPrefix); i < 0 || i > j {
		t.Fatalf("nút Tra đơn phải nằm trên nút in: %s", s)
	}
	// người khác tra được; xem số đang tắt thì chưa có nút
	s = press("8", "-100", donCardLook)
	if !strings.Contains(s, "editMessageText") || strings.Contains(s, "sendMessage") || !strings.Contains(s, "Kho mình ← (XX) Mẫu 1") || !strings.Contains(s, "68.998đ") || strings.Contains(s, "chưa in hôm nay") {
		t.Fatal(s)
	}
	if !strings.Contains(s, "🔄 Tra lại") { // tra rồi, chưa được xem số: nút đầu hàng vẫn còn, để tra lại
		t.Error("thiếu nút Tra lại:", s)
	}
	for _, bad := range []string{"🔎 Tra", donCardTel, "2.760.000", "Khách Mẫu", "0900"} {
		if strings.Contains(s, bad) {
			t.Errorf("không được có %q: %s", bad, s)
		}
	}
	if s = press("7", "-100", donCardTel); !strings.Contains(s, "đang tắt") || hits != 0 {
		t.Error(s)
	}
	// bật xem số: chỉ người gửi mã, số chỉ ở bảng nổi
	_ = updateCfg(func(c *Config) { c.DonPhone = true })
	clean()
	open("7", "-100")
	if s = press("8", "-100", donCardLook); !strings.Contains(s, donCardTel) {
		t.Fatal(s)
	}
	if s = press("8", "-100", donCardTel); !strings.Contains(s, "người khác gửi") || strings.Contains(s, "0900") || hits != 0 {
		t.Error(s)
	}
	s = press("7", "-100", donCardTel)
	if !strings.HasPrefix(s, "answerCallbackQuery|") || strings.Count(s, "\n") != 1 || !strings.Contains(s, "0900 000 001") || !strings.Contains(s, `"show_alert":true`) || strings.Contains(s, "Khách Mẫu") {
		t.Error(s)
	}
	b, _ := os.ReadFile(telLogPath())
	if l := telLogLoad(); len(l) != 1 || l[0].Code != "GRLTST01" || l[0].ID != "7" || strings.Contains(string(b), "0900") {
		t.Errorf("sổ xem số: %s", b)
	}
	// in xong vẫn còn thông tin đơn
	key := r.lastKey(listGo)
	s = since(func() {
		r.press(key, "7", "-100")
		soon(t, "in xong", func() bool { return strings.Contains(r.log(), "✅ Đã in cho") })
		listWG.Wait()
	})
	if last := s[strings.LastIndex(strings.TrimSpace(s), "\n")+1:]; !strings.Contains(last, `\n✅ Đã in cho Lê`) || !strings.Contains(last, "Kho mình ←") || !strings.Contains(last, donCardTel) {
		t.Errorf("tin in xong: %s", last)
	}
	// GHN che số: báo, không trừ lượt, không ghi sổ
	fresh()
	var2.Lock()
	tel = "*******"
	var2.Unlock()
	if s = press("7", "-100", donCardTel); !strings.Contains(s, "không cho xem số") || !strings.Contains(s, `"show_alert":true`) || len(telLogLoad()) != 1 || len(telHits["7"]) != 1 {
		t.Error(s)
	}
	// đơn đã giao vẫn xem được số, để gọi khi có khiếu nại
	fresh()
	var2.Lock()
	status, tel = "delivered", "0900000001"
	var2.Unlock()
	if s = press("7", "-100", donCardTel); !strings.Contains(s, "0900 000 001") || len(telLogLoad()) != 2 {
		t.Error(s)
	}
	// chat lạ
	if s = press("7", "7", donCardTel); strings.Contains(s, "0900") {
		t.Error(s)
	}
	// chat riêng chủ app: có nút, bấm ra tin đầy đủ kèm tên
	clean()
	if s = open("42", "42"); !strings.Contains(s, donCardLook) {
		t.Fatal(s)
	}
	if s = press("42", "42", donCardLook); strings.Contains(s, "sendMessage") || !strings.Contains(s, "👤 Khách Mẫu") || strings.Contains(s, "0900") || !strings.Contains(s, donCardTel) {
		t.Error(s)
	}
	khachMu.Lock()
	khachHits = nil
	khachMu.Unlock()
	if s = press("42", "42", donCardTel); !strings.Contains(s, "editMessageText") || !strings.Contains(s, "0900000001") || strings.Contains(s, donCardTel) {
		t.Error(s)
	}
	if l := loadDelLocked(); len(l) != 1 || l[0].Mins != 11 {
		t.Errorf("bot tắt ngang thì tin phải tự xoá: %+v", l)
	}
	own := donCardAt("42", 77, time.Now())
	hide := func(at time.Time) string { return since(func() { cardHide(chatTarget{chat: "42"}, 77, own, at) }) }
	if s = hide(time.Now()); s != "" {
		t.Error("chưa hết giờ mà ẩn", s)
	}
	if s = hide(time.Now().Add(khachLife)); !strings.Contains(s, "editMessageText") || strings.Contains(s, "👤") || strings.Contains(s, "0900") || !strings.Contains(s, "GRLTST01") || !strings.Contains(s, donCardTel) || len(loadDelLocked()) != 0 {
		t.Error(s, loadDelLocked())
	}
	// bot mở lại: thẻ in còn giữ thì nút vẫn dùng được
	clean()
	r.cfg = loadCfg()
	listMu.Lock()
	listJobs = map[string]*printJob{"x": {ID: "x", L: listText{Codes: []string{"GRLTST01"}}, From: "7", to: chatTarget{chat: "-100"}, msgID: 77}}
	listMu.Unlock()
	if s = press("8", "-100", donCardLook); !strings.Contains(s, "editMessageText") || !strings.Contains(s, "Đã giao") {
		t.Error(s)
	}
	donCardMu.Lock()
	donCards = map[string]*donCard{}
	donCardMu.Unlock()
	listMu.Lock()
	listJobs = map[string]*printJob{}
	listMu.Unlock()
	if s = press("8", "-100", donCardLook); !strings.Contains(s, "cũ rồi") {
		t.Error(s)
	}
}

func TestDonPhoneCmd(t *testing.T) {
	defer botTestDir(t)()
	cfg := Config{TelegramToken: "T", TelegramPersonal: "42", TelegramChat: "-100"}
	_ = saveCfg(cfg)
	if _, ok := donPhoneCmd(cfg, "42", true, []string{"GRLTST01"}); ok {
		t.Error("mã đơn không phải lệnh")
	}
	for _, c := range []struct {
		chat  string
		owner bool
	}{{"-100", true}, {"-100", false}, {"7", false}} {
		if s, ok := donPhoneCmd(cfg, c.chat, c.owner, []string{"sdt", "bat"}); !ok || !strings.Contains(s, "chỉ chủ app") || loadCfg().DonPhone {
			t.Errorf("%v %q", c, s)
		}
	}
	if s, _ := donPhoneCmd(cfg, "42", true, []string{"sdt", "bat"}); !strings.Contains(s, "đang bật") || !strings.Contains(s, "/don nhom bat") || !loadCfg().DonPhone {
		t.Error(s)
	}
	if s, _ := donPhoneCmd(loadCfg(), "42", true, []string{"sdt", "gi"}); !strings.Contains(s, "Cách dùng") {
		t.Error(s)
	}
	if s, _ := donPhoneCmd(loadCfg(), "42", true, []string{"sdt", "tat"}); !strings.Contains(s, "đang tắt") || loadCfg().DonPhone {
		t.Error(s)
	}
	_ = telLogAdd(telLine{At: time.Now(), Code: "GRLTST01", Who: "Anh <A>", ID: "7"})
	if s, _ := donPhoneCmd(cfg, "42", true, []string{"so"}); !strings.Contains(s, "Anh &lt;A&gt;") || !strings.Contains(s, "GRLTST01") {
		t.Error(s)
	}
}

// 2.142.0: thẻ 1 mã một kiểu: 📦 mã (· trạng thái) ở đầu, tuyến, cân nặng, khách, kết quả in ở cuối; nút đầu hàng luôn có.
func TestCardOneShape(t *testing.T) {
	cfg := Config{TelegramChat: "-100", TelegramPersonal: "42", DonGroup: true, DonPhone: true, LocationID: "111"}
	keys := kb([]btn{{"🖨 In lại", "l:1:in"}, {"👀 Tem", menuPrefix + photoAct + ":GRLTST01:1"}})
	first := func(k map[string]interface{}) string {
		return k["inline_keyboard"].([][]map[string]string)[0][0]["text"]
	}
	printed := "✅ Đã in <b>GRLTST01</b> cho Nhật · <b>2 tờ</b>"
	text, k := donDress(cfg, "42", printed, keys, nil, "")
	if plain(text) != "📦 GRLTST01\n✅ Đã in cho Nhật · 2 tờ" || first(k) != "🔎 Tra" || len(k["inline_keyboard"].([][]map[string]string)[0]) != 3 {
		t.Errorf("%q %v", plain(text), k)
	}
	if s, _ := donDress(Config{}, "9", printed, keys, nil, ""); plain(s) != "📦 GRLTST01\n✅ Đã in cho Nhật · 2 tờ" {
		t.Error("chat không có nút tra cũng cùng kiểu:", plain(s))
	}
	if s := cardPlain("🖨 Đang in tem <b>GRLTST01</b> cho Nhật…\nđợi chút"); plain(s) != "📦 GRLTST01\n🖨 Đang in tem cho Nhật…\nđợi chút" {
		t.Errorf("%q", plain(s))
	}
	for _, same := range []string{"📦 <b>GRLTST01</b>" + notPrinted, "📋 <b>Danh sách 3 tem</b>", "✅ Đã in xong danh sách", ""} {
		if cardPlain(same) != same {
			t.Error("không phải kết quả in 1 mã thì để nguyên:", same)
		}
	}
	d := donInfo{Code: "GRLTST01", Status: "Transiting", DeliverID: "111", Weight: 10000}
	text, k = donDress(cfg, "42", printed, keys, &d, "")
	l := strings.Split(plain(text), "\n")
	if l[0] != "📦 GRLTST01 · Đang luân chuyển" || l[len(l)-1] != "✅ Đã in cho Nhật · 2 tờ" || first(k) != "📞 Số" {
		t.Errorf("%q %s", l, first(k))
	}
	text, k = donDress(cfg, "42", printed, keys, &d, "👤 Khách Mẫu · "+telMark+" 0900000001")
	l = strings.Split(plain(text), "\n")
	if !strings.HasPrefix(l[len(l)-2], "👤 Khách Mẫu") || l[len(l)-1] != "✅ Đã in cho Nhật · 2 tờ" || first(k) != "🔄 Tra lại" {
		t.Errorf("%q %s", l, first(k))
	}
	other := d
	other.DeliverID = "7" // không giao ở kho mình: nhóm không được xem số, vẫn có nút đầu hàng
	if _, k = donDress(cfg, "-100", printed, keys, &other, ""); first(k) != "🔄 Tra lại" {
		t.Error(first(k))
	}
	if _, k = donDress(cfg, "-100", printed, keys, &d, ""); first(k) != "📞 Số" {
		t.Error(first(k))
	}
}

func TestTelCard(t *testing.T) {
	d := donInfo{Code: "GRLTST01", Status: "delivering", DeliverID: "111", ReceiverPay: 300000}
	got := telCard("84900000001", "GRLTST01", &d)
	if !strings.HasPrefix(got, "📞  0900 000 001\n\n📦 GRLTST01 · Đang giao\n") || !strings.HasSuffix(got, "\n🔒 Chỉ mình thấy số này") || len([]rune(got)) > telPopupMax {
		t.Errorf("%q", got)
	}
	if s := telCard("0900000001", "GRLTST01", nil); s != "📞  0900 000 001\n\n📦 GRLTST01\n🔒 Chỉ mình thấy số này" {
		t.Errorf("%q", s)
	}
}
