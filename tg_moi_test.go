package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestBtnStyle(t *testing.T) {
	for text, want := range map[string]string{
		"🖨 In": styleMain, "🖨 In giấy": styleMain, "🖨 In lại": styleMain, "🗑 Bỏ, không in nữa": styleDrop, "❌ Thôi": styleDrop,
		"🖨 In tem": "", "🖨 In thử từ máy kho": "", "🖨 Xem trạm in": "", "🔎 Tra": "", "✅ Nhóm tra đơn": "", "⬅️ Quay lại": "",
	} {
		if got := btnStyle(text); got != want {
			t.Errorf("%q → %q", text, got)
		}
	}
	rows := kb([]btn{{"🖨 In", "a"}, {"🔎 Tra", "b"}})["inline_keyboard"].([][]map[string]string)
	if rows[0][0]["style"] != styleMain || len(rows[0][1]) != 2 {
		t.Error(rows)
	}
}

func tonFake() []tonGroup {
	return []tonGroup{
		{OrderType: "PICK", TotalOrder: 51, TotalWeight: 39500, Buckets: []tonBucket{{Duration: "0_6", TotalOrder: 49}, {Duration: "24_36", TotalOrder: 2}}},
		{OrderType: "DELIVER", TotalOrder: 1892, TotalWeight: 4373000, Buckets: []tonBucket{{Duration: "48_72", TotalOrder: 46}, {Duration: "72_96", TotalOrder: 5}, {Duration: "0_6", TotalOrder: 1765}, {Duration: "24_36", TotalOrder: 60}, {Duration: "36_48", TotalOrder: 16}}},
		{OrderType: "DELIVER_PRIORITY", TotalOrder: 98, TotalWeight: 419400, Buckets: []tonBucket{{Duration: "24_48", TotalOrder: 33}, {Duration: "48", TotalOrder: 9}},
			Shifts: []tonShift{{Shift: "IN_DAY", TotalOrder: 80}, {Shift: "OVERDUE", TotalOrder: 18}, {Shift: "NIGHT"}}},
		{OrderType: "RETURN", TotalOrder: 53, TotalWeight: 45200, Buckets: []tonBucket{{Duration: "6_12", TotalOrder: 53}}},
		{OrderType: "X", TotalOrder: 0},
	}
}

func TestTonBrief(t *testing.T) {
	at := time.Date(2026, 12, 13, 7, 17, 0, 0, time.Local)
	want := "📦 BACKLOG · 07:17\n\n" +
		"📥 Lấy 51 · 39,5 kg\n⚠️ Trễ 24–48h 2\n\n" +
		"🚚 Giao 1.892 · 4.373,0 kg\n⚠️ Trễ 127: 24–48h 76 · >48h 51\n\n" +
		"⚡ Ưu tiên 98 · 419,4 kg\n⚠️ Trễ 42: 24–48h 33 · >48h 9\n⏰ Theo ca: trong ngày 80 · quá hạn 18\n\n" +
		"↩️ Trả 53 · 45,2 kg · ✅\n\n• X 0\n\nTừng mốc giờ: /backlog full"
	if got := strings.NewReplacer("&gt;", ">", "<i>", "", "</i>", "").Replace(plain(tonBrief(tonFake(), at, false))); got != want {
		t.Errorf("\n%s\n---\n%s", got, want)
	}
	if s := tonBrief(nil, at, false); !strings.Contains(s, "không trả số liệu") {
		t.Error(s)
	}
	if s := tonBrief(tonFake(), at, true); !strings.Contains(s, "dùng lại") || !strings.Contains(s, "<b>quá hạn 18</b>") {
		t.Error(s)
	}
	tb := tonTable(tonFake(), at, true)
	for _, w := range []string{"<table striped compact>", `<th align="right">&lt;24h</th><th align="right">24–48h</th><th align="right">&gt;48h</th>`, `<td>🚚 Giao</td><td align="right"><b>1.892</b></td><td align="right">1.765</td><td align="right"><b>76</b></td><td align="right"><b>51</b></td>`,
		`<td>📥 Lấy</td><td align="right"><b>51</b></td><td align="right">49</td><td align="right"><b>2</b></td><td align="right"></td>`,
		`<td>↩️ Trả</td><td align="right"><b>53</b></td><td align="right">53</td><td align="right"></td><td align="right"></td>`, `<td>• X</td><td align="right"><b>0</b></td><td align="right"></td><td align="right"></td><td align="right"></td>`,
		"<p>⚠️ ⚡ Ưu tiên: GHN trả các mốc giờ cộng lại lệch tổng 56 đơn</p>", "<p>⚡ Ưu tiên theo ca: trong ngày 80 · <b>quá hạn 18</b></p>", "<footer>", "dùng lại"} {
		if !strings.Contains(tb, w) {
			t.Errorf("thiếu %q trong\n%s", w, tb)
		}
	}
	if strings.Count(tb, "<tr>") != 6 || strings.Count(tb, "<td") != 25 || strings.Contains(tb, "trễ:") || strings.Contains(tb, "Kg") || strings.Count(tb, "<p>") != 2 {
		t.Error("bảng lệch cột", tb)
	}
	if !tonFull([]string{"full"}) || !tonFull([]string{"Hết"}) || tonFull(nil) || tonFull([]string{"x"}) {
		t.Error("tonFull")
	}
	if tonJoin(tonBrief, nil, time.Time{}, false, "chờ") != "chờ" || !strings.Contains(tonJoin(tonBrief, tonFake(), at, false, "lỗi"), "Số gần nhất") {
		t.Error("tonJoin")
	}
}

func TestEphResult(t *testing.T) {
	for raw, want := range map[string][3]int64{
		`{"message_id":0,"ephemeral_message_id":9,"receiver_user":{"id":42}}`: {9, 0, 1},
		`{"message_id":77}`: {0, 77, 0}, // Telegram bỏ qua tham số: thành tin cả nhóm thấy
		`{"message_id":77,"ephemeral_message_id":9,"receiver_user":{"id":43}}`: {0, 77, 0}, // tới nhầm người
		`{"ephemeral_message_id":9}`: {0, 0, 0},
		`x`:                          {0, 0, 0},
	} {
		eph, pub, ok := ephResult(json.RawMessage(raw), "42")
		if eph != want[0] || pub != want[1] || ok != (want[2] == 1) {
			t.Errorf("%s → %d %d %v", raw, eph, pub, ok)
		}
	}
	if ephParams("42") != `{"receiver_user_id":42}` {
		t.Error(ephParams("42"))
	}
	if img, err := png.Decode(bytes.NewReader(probePNG())); err != nil || img.Bounds().Dx() != 320 {
		t.Error("ảnh thử", err)
	}
}

// ephRig: Telegram giả trả kết quả ảnh tuỳ ý.
func ephRig(t *testing.T, reply string, fail error) (*privRig, *[]chatTarget) {
	r := newPrivRig(t)
	var got []chatTarget
	old := ephSend
	ephSend = func(_ string, to chatTarget, shots []temShot, _ string, keys map[string]interface{}) (json.RawMessage, error) {
		r.mu.Lock()
		defer r.mu.Unlock()
		if keys != nil || len(shots) != 1 {
			t.Error("tin riêng: 1 ảnh, không nút")
		}
		got = append(got, to)
		return json.RawMessage(reply), fail
	}
	t.Cleanup(func() { ephSend = old })
	delMu.Lock()
	saveDelLocked(nil)
	delMu.Unlock()
	return r, &got
}

func ephDue(now time.Time) []delItem {
	delMu.Lock()
	defer delMu.Unlock()
	var out []delItem
	for _, x := range loadDelLocked() {
		if x.User > 0 {
			out = append(out, x)
		}
	}
	return out
}

// Bật: ảnh tem đi vào nhóm cho riêng người bấm, cấm lưu, hẹn xoá 10 phút bằng lệnh xoá tin riêng; không có gì vào chat riêng.
func TestPeekInGroup(t *testing.T) {
	r, got := ephRig(t, `{"message_id":0,"ephemeral_message_id":9,"receiver_user":{"id":1}}`, nil)
	_ = updateCfg(func(c *Config) { c.PeekGroup = true })
	r.cfg.PeekGroup = true
	listOpen(r.cfg, as("Nhật", "1"), listText{Codes: []string{"GRLTST01"}}, false, false, time.Now())
	if m := r.menu(codeData(photoAct, "GRLTST01", "1"), "1", "-100"); !strings.Contains(m, "chỉ mình thấy") {
		t.Error(m)
	}
	if len(*got) != 1 || (*got)[0].chat != "-100" || (*got)[0].only != "1" || !(*got)[0].secret || len(r.sent()) != 0 {
		t.Fatalf("%+v %v", *got, r.sent())
	}
	l := ephDue(time.Now())
	if len(l) != 1 || l[0].ID != 9 || l[0].User != 1 || l[0].Mins != 10 || l[0].Chat != "-100" {
		t.Fatalf("%+v", l)
	}
	forgetDel("-100", 9) // tin thường trùng số không được làm mất hẹn xoá tin riêng
	if len(ephDue(time.Now())) != 1 {
		t.Error("mất hẹn xoá")
	}
	sweepOld(r.cfg, time.Now().Add(11*time.Minute))
	if s := r.log(); !strings.Contains(s, `deleteEphemeralMessage|`) || !strings.Contains(s, `"ephemeral_message_id":9`) || !strings.Contains(s, `"receiver_user_id":1`) || len(ephDue(time.Now())) != 0 {
		t.Error(s)
	}
}

// Telegram không xác nhận tin riêng: gỡ ảnh ngay, tắt tính năng, báo chủ app, rồi gửi vào chat riêng như cũ.
func TestPeekInGroupLeak(t *testing.T) {
	r, _ := ephRig(t, `{"message_id":77}`, nil)
	_ = updateCfg(func(c *Config) { c.PeekGroup = true })
	r.cfg.PeekGroup = true
	listOpen(r.cfg, as("Nhật", "1"), listText{Codes: []string{"GRLTST01"}}, false, false, time.Now())
	if m := r.menu(codeData(photoAct, "GRLTST01", "1"), "1", "-100"); !strings.Contains(m, "chat riêng") {
		t.Error(m)
	}
	s := r.log()
	if !strings.Contains(s, `deleteMessage|{"chat_id":"-100","message_id":77}`) || !strings.Contains(s, "quay về gửi ảnh vào chat riêng") || loadCfg().PeekGroup || len(r.sent()) != 1 || len(ephDue(time.Now())) != 0 {
		t.Error(loadCfg().PeekGroup, r.sent(), s)
	}
}

// Mạng lỗi lúc gửi tin riêng: không tắt tính năng, lần này gửi chat riêng.
func TestPeekInGroupNetErr(t *testing.T) {
	r, _ := ephRig(t, ``, errors.New("mạng chập chờn"))
	_ = updateCfg(func(c *Config) { c.PeekGroup = true })
	r.cfg.PeekGroup = true
	listOpen(r.cfg, as("Nhật", "1"), listText{Codes: []string{"GRLTST01"}}, false, false, time.Now())
	r.menu(codeData(photoAct, "GRLTST01", "1"), "1", "-100")
	if !loadCfg().PeekGroup || len(r.sent()) != 1 {
		t.Error(loadCfg().PeekGroup, r.sent())
	}
}

func TestMoiPage(t *testing.T) {
	r, got := ephRig(t, `{"message_id":0,"ephemeral_message_id":5,"receiver_user":{"id":42}}`, nil)
	text, keys := moiView(r.cfg)
	if !strings.Contains(text, "Bảng cho /backlog</b>: tắt") || strings.Join(keyData(keys), ",") != "cd:tn:bang:1,cd:tn:thu,cd:tn:tem:1,cd:main" {
		t.Error(text, keyData(keys))
	}
	to := chatTarget{chat: "42"}
	if toast, page := moiSet(r.cfg, to, 3, []string{moiPage, "bang", "1"}, time.Now()); page != moiPage || !strings.Contains(toast, "bật") || !loadCfg().RichTable {
		t.Error(toast)
	}
	if toast, _ := moiSet(r.cfg, to, 3, []string{moiPage, "thu"}, time.Now()); !strings.Contains(toast, "ngay dưới") || !strings.Contains(r.log(), `sendRichMessage|`) || !strings.Contains(r.log(), `\u003ctable striped compact\u003e`) {
		t.Error(toast, r.log())
	}
	if toast, page := moiSet(r.cfg, to, 3, []string{moiPage, "tem", "1"}, time.Now()); page != "" || toast == "" {
		t.Error(toast, page)
	}
	aiWG.Wait()
	if !loadCfg().PeekGroup || len(*got) != 1 || (*got)[0].only != "42" || (*got)[0].chat != "-100" || !strings.Contains(r.log(), "Đã bật") {
		t.Error(loadCfg().PeekGroup, *got)
	}
	moiSet(r.cfg, to, 3, []string{moiPage, "tem", "0"}, time.Now())
	if loadCfg().PeekGroup {
		t.Error("tắt")
	}
	// Telegram không xác nhận: không bật được
	ephSend = func(string, chatTarget, []temShot, string, map[string]interface{}) (json.RawMessage, error) {
		return json.RawMessage(`{"message_id":88}`), nil
	}
	moiSet(r.cfg, to, 3, []string{moiPage, "tem", "1"}, time.Now())
	aiWG.Wait()
	if loadCfg().PeekGroup || !strings.Contains(r.log(), "Chưa bật được") || !strings.Contains(r.log(), `"message_id":88`) {
		t.Error("không xác nhận mà vẫn bật")
	}
}

// Đường gửi thật: ảnh tin riêng phải mang tham số «chỉ người này thấy» và cấm lưu; đường gửi ảnh thường không nhận đích tin riêng.
func TestEphPhotoWire(t *testing.T) {
	defer botTestDir(t)()
	var form map[string][]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if strings.HasSuffix(q.URL.Path, "/sendPhoto") {
			_ = q.ParseMultipartForm(1 << 20)
			form = q.MultipartForm.Value
			_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":0,"ephemeral_message_id":4,"receiver_user":{"id":42}}}`))
			return
		}
		_, _ = w.Write([]byte(`{"ok":true,"result":true}`))
	}))
	defer srv.Close()
	old := tgBase
	tgBase = srv.URL
	defer func() { tgBase = old }()
	err := ephPhoto(Config{TelegramToken: "T"}, chatTarget{chat: "-100", thread: 7}, "42", temShot{code: "thu", png: probePNG()}, "thử", photoLife)
	one := func(k string) string { return strings.Join(form[k], "|") }
	if err != nil || one("ephemeral_message_parameters") != `{"receiver_user_id":42}` || one("protect_content") != "true" || one("chat_id") != "-100" || one("message_thread_id") != "7" || one("reply_markup") != "" {
		t.Error(err, form)
	}
	if l := ephDue(time.Now()); len(l) != 1 || l[0].ID != 4 || l[0].User != 42 {
		t.Errorf("%+v", l)
	}
	if _, err := tgSendPhotosHTTP("T", chatTarget{chat: "-100", only: "42"}, []temShot{{code: "thu", png: probePNG()}}, "", nil); err == nil {
		t.Error("đường ảnh thường không được gửi tin riêng: nó không kiểm xác nhận")
	}
	if ephPhoto(Config{}, chatTarget{chat: "-100"}, "khong-phai-so", temShot{}, "", photoLife) == nil {
		t.Error("người nhận lạ")
	}
}
