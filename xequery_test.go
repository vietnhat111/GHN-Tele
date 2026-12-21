package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func xeSnap(now time.Time) snapshot {
	iso := func(d time.Duration) string { return now.Add(d).UTC().Format("2006-01-02T15:04:05Z") }
	a := Transport{PartnerTransportationCode: "E261205OD0TN64W", RouteScheduleName: "QB_HU_01", ArrivalTime: iso(-30 * time.Minute),
		ExpectedArrivalTime: iso(-20 * time.Minute), DriverName: "Lân NCC", DriverPhone: "0983340897", VehiclePlate: "73E-00254",
		WillDropOff: WillDropOff{NumOfPkg: 18, NumOfPkgBulky: 94}}
	b := Transport{PartnerTransportationCode: "E2612011TNIKG3Y", RouteScheduleName: "MT_HU_01", ExpectedArrivalTime: iso(87 * time.Minute),
		DriverName: "Đạt Minh Đăng", DriverPhone: "0334142566", VehiclePlate: "43H-02327", WillDropOff: WillDropOff{NumOfPkg: 2}}
	c := Transport{PartnerTransportationCode: "E2612013I36E1L5", RouteScheduleName: "QB_HU_DN_01", ExpectedArrivalTime: iso(107 * time.Minute)}
	return snapshot{Arr: []Transport{a}, Up: []Transport{b, c}, At: now}
}

func TestQuickXe(t *testing.T) {
	now := time.Date(2026, 12, 7, 18, 3, 0, 0, time.Local)
	s := xeSnap(now)
	ask := func(q string) string { return plain(quickXe(Config{}, q, s, true, now)) }

	if a := ask("tài xế xe MT là ai"); !strings.Contains(a, "E2612011TNIKG3Y · MT_HU_01") || !strings.Contains(a, "👤 Đạt Minh Đăng · 📞 0334142566") ||
		!strings.Contains(a, "còn 1h27p") || strings.Contains(a, "kiện") || strings.Contains(a, "Lân") {
		t.Errorf("hỏi tài xế theo tuyến:\n%s", a)
	}
	if a := ask("xe 19h30 mấy kiện"); !strings.Contains(a, "MT_HU_01") || !strings.Contains(a, "📦 2 kiện (rã 2)") || strings.Contains(a, "👤") {
		t.Errorf("hỏi kiện theo giờ:\n%s", a)
	}
	if a := ask("xe N64W cồng kềnh nhiều không"); !strings.Contains(a, "🟠 Trong kho từ 17:33") || !strings.Contains(a, "112 kiện (rã 18 · kềnh 94)") {
		t.Errorf("hỏi theo 4 ký tự cuối mã:\n%s", a)
	}
	if a := ask("xe QB tới chưa"); !strings.Contains(a, "E261205OD0TN64W") || !strings.Contains(a, "E2612013I36E1L5") || strings.Contains(a, "MT_HU_01") {
		t.Errorf("QB khớp 2 xe, không lẫn MT:\n%s", a)
	}
	if a := ask("xe DN khi nào tới"); !strings.Contains(a, "E2612013I36E1L5") || strings.Contains(a, "N64W") {
		t.Errorf("DN chỉ 1 xe:\n%s", a)
	}
	if a := ask("hôm nay bao nhiêu kiện"); !strings.Contains(a, "Đang có: 3 xe · tổng 114 kiện (kềnh 94)") {
		t.Errorf("hỏi chung → liệt kê + tổng:\n%s", a)
	}
	if a := ask("xe tiếp theo tài xế là ai"); !strings.Contains(a, "Đạt Minh Đăng") || strings.Contains(a, "Lân") {
		t.Errorf("xe tiếp theo:\n%s", a)
	}
	if a := plain(quickXe(Config{}, "sđt tài xế xe MT", s, false, now)); strings.Contains(a, "0334142566") || !strings.Contains(a, "Đạt Minh Đăng") {
		t.Errorf("chat lạ không được đưa SĐT:\n%s", a)
	}
	// theo ca (mặc định: ca 1 05:00, ca 2 11:00, ca 3 18:00)
	if a := ask("xe ca 3 kiện ít hay nhiều"); !strings.Contains(a, "Ca 3 (18:00") || !strings.Contains(a, "2 xe · tổng 2 kiện → 😎 ít") ||
		!strings.Contains(a, "MT_HU_01") || strings.Contains(a, "N64W") || !strings.Contains(a, "Mốc: nhiều từ 150 kiện") {
		t.Errorf("hỏi theo ca + ít hay nhiều:\n%s", a)
	}
	if a := ask("xe ca 2 bao kiện"); !strings.Contains(a, "Ca 2 (11:00–14:00): 1 xe · tổng 112 kiện (kềnh 94)") || !strings.Contains(a, "N64W") {
		t.Errorf("ca 2:\n%s", a)
	}
	if a := ask("xe QB_HU_01 nhiều không"); !strings.Contains(a, "112 kiện (rã 18 · kềnh 94) → ⚡ vừa") {
		t.Errorf("1 xe + nhận định:\n%s", a)
	}
	if a := ask("cả 2 xe sắp đến mấy kiện"); strings.Contains(a, "Ca 2") || !strings.Contains(a, "Xe sắp đến: 2 xe · tổng 2 kiện") {
		t.Errorf("\"cả 2\" không phải ca 2:\n%s", a)
	}
	g := Transport{PartnerTransportationCode: "E26GONE0001", RouteScheduleName: "QB_HU_DN_01", ArrivalTime: s.Arr[0].ArrivalTime,
		ExpectedArrivalTime: now.Add(-12 * time.Hour).UTC().Format("2006-01-02T15:04:05Z"), WillDropOff: WillDropOff{NumOfPkg: 26, NumOfPkgBulky: 129}}
	s2 := s
	s2.Gone = []Transport{g}
	if a := plain(quickXe(Config{}, "xe ca 1 kiện nhiều không", s2, true, now)); !strings.Contains(a, "Ca 1 (05:00–08:00): 1 xe · tổng 155 kiện (kềnh 129) → 🔥 NHIỀU") ||
		!strings.Contains(a, "✅ đã rời kho") {
		t.Errorf("xe đã rời kho vẫn trả lời được theo ca:\n%s", a)
	}
	if a := ask("xe ca 1 mấy kiện"); !strings.Contains(a, "Ca 1 (05:00–08:00): không có xe nào") {
		t.Errorf("ca không có xe:\n%s", a)
	}
	for _, q := range []string{"mấy giờ rồi bot", "khi nào được nghỉ", "giá vàng hôm nay", "hôm qua xe QB mấy kiện", "kể chuyện cười đi",
		"cho con số đẹp", "tổng kết tuần này bao nhiêu kiện", "thời tiết mai thế nào"} {
		if a := ask(q); a != "" {
			t.Errorf("%q không phải câu hỏi xe hiện tại → để AI, nhưng bot trả: %s", q, a)
		}
	}
	if quickXe(Config{}, "xe MT mấy kiện", snapshot{}, true, now) != "" {
		t.Error("chưa quét lần nào → để AI / lệnh khác trả lời")
	}
	if a := plain(xeCard(Config{}, "QB_HU_DN_01", s, now)); !strings.Contains(a, "E2612013I36E1L5") || !strings.Contains(a, "👤 chưa gán") || !strings.Contains(a, "🚛 chưa gán") || strings.Contains(a, "N64W") {
		t.Errorf("/xe <tuyến đầy đủ>:\n%s", a)
	}
	if a := xeCard(Config{}, "zzz", s, now); !strings.Contains(a, "Không thấy xe nào khớp") {
		t.Error(a)
	}
}

func TestAskOnlyMode(t *testing.T) {
	c := Config{TelegramChat: "-100", TelegramPersonal: "42", NotifyMode: "both", AskOnly: true}
	inGroup := func(cfg Config, kind string) bool {
		for _, t := range cfg.targetsFor(kind) {
			if t.chat == "-100" {
				return true
			}
		}
		return false
	}
	for kind, want := range map[string]bool{"moi": false, "doikien": false, "ca": false, "mat": false, "bangiao": false,
		"tre": false, "tangmanh": false, "tongket": false, "den": false, "moinhom": false, "caidat": false, "batapp": false} {
		if inGroup(c, kind) != want {
			t.Errorf("🤫 loại %s vào nhóm = %v, muốn %v", kind, !want, want)
		}
		if kind != "moinhom" {
			got := false
			for _, tg := range c.targetsFor(kind) {
				got = got || tg.chat == "42"
			}
			if !got {
				t.Errorf("chủ app vẫn phải nhận %s", kind)
			}
		}
	}
	c.AskKeep = map[string]bool{"bangiao": true, "tongket": true}
	if !inGroup(c, "bangiao") || !inGroup(c, "tongket") || inGroup(c, "den") {
		t.Error("chỉnh loại giữ lại")
	}
	off := Config{TelegramChat: "-100", TelegramPersonal: "42", NotifyMode: "both", GroupMsg: map[string]bool{"doikien": false}}
	if !inGroup(off, "moi") || inGroup(off, "tangmanh") {
		t.Error("tắt chế độ → như cũ; tăng mạnh theo cài đặt đổi kiện")
	}
	it := trip("E1", 155)
	it.RouteScheduleName = "QB_HU_01"
	if s := plain(arrivedShort(it)); !strings.HasPrefix(s, "🟠 Xe đến kho: E1 · QB_HU_01 · 155 kiện") || strings.Contains(s, "\n") {
		t.Errorf("tin xe đến 1 dòng: %q", s)
	}
}

func TestAskOnlyShortArrivalInGroup(t *testing.T) {
	defer botTestDir(t)()
	sentRefs = nil
	got := map[string]map[string]interface{}{}
	tg := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if strings.HasSuffix(r.URL.Path, "/sendMessage") {
			var p map[string]interface{}
			_ = json.Unmarshal(b, &p)
			got[p["chat_id"].(string)] = p
		}
		_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":9}}`))
	}))
	defer tg.Close()
	ot := tgBase
	tgBase = tg.URL
	defer func() { tgBase = ot }()
	cfg := Config{TelegramToken: "t", TelegramChat: "-100", TelegramPersonal: "42", NotifyMode: "both", AskOnly: true, NoReact: true,
		AskKeep: map[string]bool{"den": true}}
	silent := cfg
	silent.AskKeep = nil
	it := trip("E1", 155)
	it.ArrivalTime = it.ExpectedArrivalTime
	var m outMsg
	for _, x := range diffMessages(scanDiff{Arrived: []Transport{it}}, time.Now()) {
		if x.Kind == "den" {
			m = x
		}
	}
	deliver(silent, m)
	if got["-100"] != nil || got["42"] == nil {
		t.Fatalf("im lặng hoàn toàn: nhóm không nhận, chủ app vẫn nhận: %v", got)
	}
	got = map[string]map[string]interface{}{}
	takeSent("E1", time.Now()) // quên tin lần trước (thử lại cùng chuyến với cấu hình khác)
	deliver(cfg, m)
	g, p := got["-100"], got["42"]
	if g == nil || p == nil {
		t.Fatalf("cả nhóm và chủ app phải nhận: %v", got)
	}
	if gt := g["text"].(string); !strings.HasPrefix(gt, "🟠 Xe đến kho:") || strings.Contains(gt, "Tài xế") || g["disable_notification"] != true {
		t.Errorf("nhóm: 1 dòng, không chuông: %v", g)
	}
	if pt := p["text"].(string); !strings.Contains(pt, "XE ĐÃ ĐẾN KHO") || !strings.Contains(pt, "📦 ") {
		t.Errorf("chủ app nhận bản đầy đủ: %s", pt)
	}
}

func TestDayLogKeepsGoneTrips(t *testing.T) {
	defer botTestDir(t)()
	dayLog = nil
	y, mo, d := time.Now().Date()
	now := time.Date(y, mo, d, 12, 0, 0, 0, time.Local) // giữa ngày: +10 phút không sang ngày mới (test chạy lúc 23:55 từng trượt)
	iso := now.UTC().Format("2006-01-02T15:04:05Z")
	a := Transport{PartnerTransportationCode: "LOG1", ExpectedArrivalTime: iso, WillDropOff: WillDropOff{NumOfPkg: 7}}
	b := Transport{PartnerTransportationCode: "LOG2", ExpectedArrivalTime: iso}
	if g := noteToday([]Transport{a}, []Transport{b}, now); len(g) != 0 {
		t.Fatalf("còn trong danh sách thì chưa 'rời': %v", g)
	}
	a.ArrivalTime = iso
	g := noteToday(nil, []Transport{b}, now.Add(5*time.Minute))
	if len(g) != 1 || g[0].PartnerTransportationCode != "LOG1" || g[0].WillDropOff.NumOfPkg != 7 {
		t.Fatalf("xe rời kho vẫn nhớ thông tin cuối: %+v", g)
	}
	dayLog = nil // khởi động lại app → đọc lại từ tệp
	if g := noteToday(nil, []Transport{b}, now.Add(10*time.Minute)); len(g) != 1 {
		t.Fatalf("khởi động lại vẫn còn sổ: %v", g)
	}
	if g := noteToday(nil, nil, now.AddDate(0, 0, 1)); len(g) != 0 {
		t.Fatalf("sang ngày mới → sổ mới: %v", g)
	}
}
