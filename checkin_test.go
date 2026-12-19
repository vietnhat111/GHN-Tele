package main

import (
	"bufio"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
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

// TestCkHelperProcess: tiến trình test giả làm ghn-checkin.exe (chỉ chạy khi GHN_CK_FAKE=1).
func TestCkHelperProcess(t *testing.T) {
	if os.Getenv("GHN_CK_FAKE") != "1" {
		return
	}
	args := os.Args
	for i, a := range args {
		if a == "--" {
			args = args[i+1:]
			break
		}
	}
	say := func(v map[string]any) { b, _ := json.Marshal(v); fmt.Println(string(b)) }
	in := bufio.NewScanner(os.Stdin)
	switch args[0] {
	case "selftest":
		say(map[string]any{"ok": true, "ver": "9.9"})
	case "send", "press":
		if os.Getenv("GHN_TG_API_HASH") == "" || os.Getenv("GHN_CHECKIN_KEY") == "" {
			say(map[string]any{"ok": false, "err": "thiếu mã"})
			os.Exit(1)
		}
		if os.Getenv("GHN_CK_FAIL") == "1" {
			say(map[string]any{"ok": false, "err": "phiên đăng nhập đã bị huỷ — đăng nhập lại"})
			os.Exit(1)
		}
		if args[0] == "press" {
			say(map[string]any{"ok": true, "reply": "Bạn đã nhận quà đợt này (gửi " + args[2] + " → " + args[3] + ", bấm " + strings.Join(args[4:], " ") + ")"})
			break
		}
		say(map[string]any{"ok": true, "reply": "Điểm danh thành công +10 điểm (gửi " + args[2] + " → " + args[3] + ")"})
	case "login-qr":
		png := filepath.Join(args[1], "qr.png")
		_ = os.MkdirAll(args[1], 0700)
		_ = os.WriteFile(png, []byte("PNG"), 0600)
		say(map[string]any{"qr": "tg://login?token=abc", "png": png})
		say(map[string]any{"need": "password", "hint": "tên con mèo"})
		in.Scan()
		if in.Text() != "meo123" {
			say(map[string]any{"ok": false, "err": "mật khẩu 2 lớp không đúng"})
			os.Exit(1)
		}
		say(map[string]any{"ok": true, "user": "Nhật Lê (@nhatle)"})
	}
	os.Exit(0)
}

func ckFakeSetup(t *testing.T) (Config, *[]string, func()) {
	restore := botTestDir(t)
	t.Setenv("GHN_CK_FAKE", "1")
	oh, oa := ckHelper, ckHelperArgs
	ckHelper = func() string { return os.Args[0] }
	ckHelperArgs = []string{"-test.run=^TestCkHelperProcess$", "--"}
	var mu sync.Mutex
	var sent []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var p map[string]any
		_ = json.Unmarshal(b, &p)
		if txt, ok := p["text"].(string); ok {
			mu.Lock()
			sent = append(sent, txt)
			mu.Unlock()
		}
		_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":7}}`))
	}))
	ob := tgBase
	tgBase = srv.URL
	hash, _ := sealSecret("0123456789abcdef0123456789abcdef")
	key, _ := sealSecret(base64.StdEncoding.EncodeToString(make([]byte, 32)))
	cfg := Config{TelegramToken: "T", TelegramPersonal: "42", CkAPIID: "123456", CkAPIHash: hash, CkKey: key, CkUser: "Nhật Lê"}
	_ = saveCfg(cfg)
	_ = os.WriteFile(filepath.Join(exeDir, ckHelperName), []byte("x"), 0755)
	return cfg, &sent, func() {
		srv.Close()
		tgBase = ob
		ckHelper, ckHelperArgs = oh, oa
		restore()
	}
}

func TestCkParseAtAndDue(t *testing.T) {
	for s, want := range map[string]int{"12:05": 725, "12h05": 725, "12h05p": 725, "7h": 420, "07.30": 450} {
		if g, ok := ckParseAt(s); !ok || g != want {
			t.Errorf("ckParseAt(%q) = %d %v", s, g, ok)
		}
	}
	for _, bad := range []string{"25:00", "12:61", "trưa", ""} {
		if _, ok := ckParseAt(bad); ok {
			t.Errorf("%q phải sai", bad)
		}
	}
	cfg := Config{CkUser: "x", CkAt: "12h05p"}
	day := time.Date(2026, 12, 12, 0, 0, 0, 0, time.Local)
	st := ckToday(ckState{}, day)
	if ckDue(cfg, st, day.Add(12*time.Hour+4*time.Minute)) || !ckDue(cfg, st, day.Add(12*time.Hour+5*time.Minute)) || !ckDue(cfg, st, day.Add(20*time.Hour)) {
		t.Error("tới 12:05 mới gửi, app bật trễ vẫn gửi bù trong ngày")
	}
	st.Done = true
	if ckDue(cfg, st, day.Add(13*time.Hour)) {
		t.Error("đã gửi hôm nay")
	}
	if st2 := ckToday(st, day.AddDate(0, 0, 1)); st2.Done || st2.Tries != 0 {
		t.Error("sang ngày mới làm lại")
	}
	st = ckToday(ckState{}, day)
	st.Tries, st.Next = 1, day.Add(12*time.Hour+15*time.Minute)
	if ckDue(cfg, st, day.Add(12*time.Hour+10*time.Minute)) || !ckDue(cfg, st, day.Add(12*time.Hour+15*time.Minute)) {
		t.Error("hỏng thì chờ tới giờ thử lại")
	}
	st.Tries = ckTries
	if ckDue(cfg, st, day.Add(14*time.Hour)) {
		t.Error("thử đủ 3 lần thì thôi")
	}
	if ckDue(Config{CkUser: "x", CkOff: true}, ckState{Day: dayKey(day)}, day.Add(13*time.Hour)) || ckDue(Config{}, ckState{Day: dayKey(day)}, day.Add(13*time.Hour)) {
		t.Error("tắt / chưa đăng nhập thì không gửi")
	}
	if (Config{}).ckBot() != "@zakadeep3_bot" || (Config{}).ckText() != "/me" || (Config{}).ckButton() != "Quà mỗi ngày" || (Config{CkButton: "-"}).ckButton() != "" || (Config{}).ckAt() != "12:05" {
		t.Error("mặc định theo ý chủ app")
	}
}

func TestCkStatusSteps(t *testing.T) {
	now := time.Now()
	if g := ckStatusText(Config{}, false, ckState{}, now); !strings.Contains(g, "ghnchk") {
		t.Error(g)
	}
	if g := ckStatusText(Config{}, true, ckState{}, now); !strings.Contains(g, "/checkin api") {
		t.Error(g)
	}
	if g := ckStatusText(Config{CkAPIID: "1", CkAPIHash: "x"}, true, ckState{}, now); !strings.Contains(g, "/checkin dangnhap") {
		t.Error(g)
	}
	g := ckStatusText(Config{CkAPIID: "1", CkAPIHash: "x", CkUser: "Nhật Lê"}, true, ckState{Day: dayKey(now), Done: true}, now)
	if !strings.Contains(g, "Mỗi ngày lúc <b>12:05</b>: bấm «Quà mỗi ngày» (sau khi gửi <code>/me</code>) ở @zakadeep3_bot") || !strings.Contains(g, "Tài khoản: Nhật Lê") || !strings.Contains(g, "✅ Hôm nay đã nhận") {
		t.Error(g)
	}
}

func TestSaveCkAPI(t *testing.T) {
	defer botTestDir(t)()
	if g := saveCkAPI("12345 abc"); !strings.Contains(g, "Sai dạng") {
		t.Error(g)
	}
	if g := saveCkAPI(" 1234567   0123456789ABCDEF0123456789abcdef "); !strings.Contains(g, "Đã lưu mã API") || strings.Contains(g, "0123456789abcdef0123") {
		t.Error("lưu được, không lộ nguyên hash:", g)
	}
	c := loadCfg()
	if h, _ := openSecret(c.CkAPIHash); c.CkAPIID != "1234567" || h != "0123456789abcdef0123456789abcdef" || strings.Contains(c.CkAPIHash, "0123456789abcdef") {
		t.Errorf("api lưu mã hoá: %+v", c)
	}
}

func TestCkSendNowReportsReply(t *testing.T) {
	cfg, sent, done := ckFakeSetup(t)
	defer done()
	ckBusy = true
	ckSendNow(cfg, false)
	if len(*sent) != 1 || !strings.Contains((*sent)[0], "ℹ️ Đã bấm «Quà mỗi ngày» (sau khi gửi <code>/me</code>) ở @zakadeep3_bot") ||
		!strings.Contains((*sent)[0], "Bot trả lời: «Bạn đã nhận quà đợt này (gửi @zakadeep3_bot → /me, bấm Quà mỗi ngày)»") ||
		!strings.Contains((*sent)[0], "đã nhận rồi") {
		t.Fatalf("báo kết quả: %v", *sent)
	}
	if st := loadCkState(); !st.Done || ckBusy {
		t.Error("đánh dấu đã gửi, nhả cờ bận")
	}
	// chỉ gửi lệnh, không bấm nút (kiểu /checkin cũ)
	saveCkState(ckState{})
	*sent = nil
	ckBusy = true
	old := cfg
	cfg.CkButton, cfg.CkText = "-", "/checkin"
	ckSendNow(cfg, false)
	if len(*sent) != 1 || !strings.Contains((*sent)[0], "🎁 Đã gửi <code>/checkin</code> cho @zakadeep3_bot") || !strings.Contains((*sent)[0], "Điểm danh thành công") {
		t.Fatalf("chỉ gửi lệnh: %v", *sent)
	}
	cfg = old
	// gửi thử bằng tay: không tính là lần gửi của ngày
	saveCkState(ckState{})
	ckBusy = true
	ckSendNow(cfg, true)
	if loadCkState().Done {
		t.Error("gửi tay không được đánh dấu đã gửi hôm nay")
	}
	// phiên bị huỷ → báo đăng nhập lại ngay, không thử lại
	t.Setenv("GHN_CK_FAIL", "1")
	saveCkState(ckState{})
	*sent = nil
	ckSendNow(cfg, false)
	if len(*sent) != 1 || !strings.Contains((*sent)[0], "/checkin dangnhap") || loadCkState().Tries != ckTries {
		t.Errorf("phiên huỷ: %v %+v", *sent, loadCkState())
	}
}

func TestCkLoginQRWithPassword(t *testing.T) {
	cfg, sent, done := ckFakeSetup(t)
	defer done()
	cfg.CkUser = ""
	cfg.CkKey = "" // lần đầu: tự tạo khoá phiên
	_ = saveCfg(cfg)
	var qrLink string
	oq := ckSendQR
	ckSendQR = func(_ Config, _, link, png string) (int64, error) { qrLink = link; return 9, nil }
	defer func() { ckSendQR = oq }()
	fin := make(chan struct{})
	go func() { ckLogin(cfg, "42", ""); close(fin) }()
	deadline := time.Now().Add(20 * time.Second)
	for {
		if p, ok := getPending("42", time.Now()); ok && p.What == "ckpw" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("không hỏi mật khẩu 2 lớp: %v", *sent)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !ckFeed("meo123") {
		t.Fatal("không gửi được mật khẩu cho chương trình phụ")
	}
	<-fin
	c := loadCfg()
	if qrLink != "tg://login?token=abc" || c.CkUser != "Nhật Lê (@nhatle)" || c.CkKey == "" {
		t.Errorf("đăng nhập QR: link=%q cfg=%+v", qrLink, c)
	}
	all := strings.Join(*sent, "\n")
	if !strings.Contains(all, "mật khẩu 2 lớp") || !strings.Contains(all, "Gợi ý: tên con mèo") || !strings.Contains(all, "✅ Đã đăng nhập: <b>Nhật Lê (@nhatle)</b>") {
		t.Errorf("tin báo:\n%s", all)
	}
	if ckFeed("x") {
		t.Error("xong rồi thì không còn lần đăng nhập nào")
	}
}

// gói .ghnchk: đúng chữ ký + đúng loại mới cài; gói app chính không cài làm chương trình phụ và ngược lại
func TestCheckinPackInstall(t *testing.T) {
	_, _, done := ckFakeSetup(t)
	defer done()
	oh := ckHelper // đang trỏ vào chính tiến trình test → đổi sang đường dẫn thật trong thư mục test
	ckHelper = func() string { return filepath.Join(exeDir, ckHelperName) }
	defer func() { ckHelper = oh }()
	_ = os.Remove(ckHelper())
	self, err := os.ReadFile(os.Args[0])
	if err != nil || len(self) == 0 {
		t.Fatalf("đọc tiến trình test: %v (%s)", err, os.Args[0])
	}
	pub, priv, _ := ed25519.GenerateKey(nil)
	op := updatePubKey
	updatePubKey = base64.StdEncoding.EncodeToString(pub)
	defer func() { updatePubKey = op }()
	pack := func(url, name string, exe []byte) []byte {
		sum := sha256.Sum256(exe)
		m := updateManifest{Version: "1.0.0", URL: url, Size: int64(len(exe)), SHA256: hex.EncodeToString(sum[:])}
		m.Sig = base64.StdEncoding.EncodeToString(ed25519.Sign(priv, m.payload()))
		b, _ := json.Marshal(m)
		p := filepath.Join(t.TempDir(), "p.zip")
		if err := writePack(p, b, name, exe); err != nil {
			t.Fatal(err)
		}
		data, _ := os.ReadFile(p)
		return data
	}
	if _, err := installCheckinPack(pack("https://github.com/x/releases/download/v1/ghn-tele.exe", ckHelperName, self)); err == nil || !strings.Contains(err.Error(), "không phải gói chương trình check-in") {
		t.Errorf("gói không đánh dấu check-in: %v", err)
	}
	if _, _, err := readUpdatePack(pack(ckManifestURL, updateAssetExe, self)); err == nil {
		t.Error("gói check-in không được cài làm bản cập nhật app")
	}
	bad := pack(ckManifestURL, ckHelperName, self)
	bad[len(bad)/2] ^= 0xff
	if _, err := installCheckinPack(bad); err == nil {
		t.Error("gói hỏng không cài")
	}
	ver, err := installCheckinPack(pack(ckManifestURL, ckHelperName, self))
	if err != nil || ver != "1.0.0" || !ckHelperReady() {
		t.Fatalf("cài gói đúng: %q %v", ver, err)
	}
}

func TestCkAlreadyAndSecretLike(t *testing.T) {
	if !ckAlready("Bạn đã nhận rồi. Quà đặt lại vào 12 giờ trưa (giờ Bắc Kinh), lúc đó quay lại nhé~ Hiện bạn có 70 điểm") || ckAlready("Điểm danh thành công +10 điểm") {
		t.Error("nhận diện «đã nhận rồi»")
	}
	for s, want := range map[string]bool{"30111987": true, "1 2 3 4 5": true, "Meo123!x": true, "matkhau": false,
		"xe MT mấy kiện": false, "/checkin thu": false, "ca 2": false, "123": false, "ok": false} {
		if ckSecretLike(s) != want {
			t.Errorf("ckSecretLike(%q) phải = %v", s, want)
		}
	}
}

func TestCkGuardSecret(t *testing.T) {
	cfg, sent, done := ckFakeSetup(t)
	defer done()
	now := time.Now()
	msg := func(text, from, chat string) *tgIncoming {
		return &tgIncoming{MessageID: 5, Text: text, From: user(from), Chat: tgChat{ID: json.RawMessage(chat)}}
	}
	ckLoginMu.Lock()
	ckGuardUntil = time.Time{}
	ckLoginMu.Unlock()
	if ckGuardSecret(cfg, msg("30111987", "42", "42"), now) {
		t.Error("không quanh lúc đăng nhập thì không chặn (vd. hỏi mã đơn)")
	}
	ckGuardTouch(now)
	if !ckGuardSecret(cfg, msg("30111987", "42", "42"), now) || len(*sent) != 1 || !strings.Contains((*sent)[0], "vừa xoá tin") {
		t.Errorf("quanh lúc đăng nhập: xoá + nhắc: %v", *sent)
	}
	if ckGuardSecret(cfg, msg("xe MT mấy kiện", "42", "42"), now) || ckGuardSecret(cfg, msg("30111987", "7", "-100"), now) {
		t.Error("câu hỏi thường / người khác / trong nhóm thì không chặn")
	}
	if ckGuardSecret(cfg, msg("30111987", "42", "42"), now.Add(11*time.Minute)) {
		t.Error("quá 10 phút thì thôi canh")
	}
}
