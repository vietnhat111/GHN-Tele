package main

// 🎁 Tự gửi /checkin nhận điểm thưởng: mỗi ngày tới giờ hẹn, app nhờ chương trình phụ ghn-checkin.exe
// (đăng nhập bằng TÀI KHOẢN Telegram của chủ app) gửi 1 tin cho 1 bot khác, rồi báo lại bot trả lời gì.
//
// Chương trình phụ cài 1 lần bằng tệp gói ".ghnchk" (có chữ ký như gói cập nhật) gửi vào chat riêng.
// Mã API (api_id, api_hash) và khoá mã hoá phiên giữ trong cấu hình, mã hoá DPAPI; chỉ truyền cho
// chương trình phụ qua biến môi trường. Tin chứa mã / mật khẩu bị xoá ngay khỏi chat.
//
// Lõi thuần: ckParseAt, ckDue, ckStatusText, ckLine.

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	ckHelperName    = "ghn-checkin.exe"
	ckPackExt       = ".ghnchk"
	ckManifestURL   = "https://checkin.local/" + ckHelperName // đánh dấu gói chương trình phụ — gói cập nhật app chính không được có
	ckDefaultBot    = "@zakadeep3_bot"
	ckDefaultText   = "/me"          // bot Zaka đổi cách: /me hiện tin có nút "Quà mỗi ngày"
	ckDefaultButton = "Quà mỗi ngày" // chữ trên nút cần bấm
	ckNoButton      = "-"            // CkButton = "-" → chỉ gửi lệnh, không bấm nút
	ckDefaultAt     = "12:05"
	ckTries         = 3                // thử tối đa mỗi ngày
	ckRetryAfter    = 10 * time.Minute // gửi hỏng thì thử lại sau
	ckSendTimeout   = 2 * time.Minute
	ckLoginTimeout  = 5 * time.Minute
	ckSelftestLimit = 30 * time.Second
	ckReplyClip     = 300
)

// ---------------------------------------------------------------- trạng thái

type ckState struct {
	Day   string    `json:"day"`   // ngày đang xét (yyyy-mm-dd)
	Done  bool      `json:"done"`  // đã gửi được hôm nay
	Tries int       `json:"tries"` // số lần đã thử hôm nay
	Next  time.Time `json:"next"`  // lần thử kế (sau khi hỏng)
	Last  string    `json:"last"`  // kết quả gần nhất (để /checkin xem)
}

var (
	ckMu         sync.Mutex
	ckBusy       bool // đang gửi / đang đăng nhập — không chạy chồng
	ckHelper     = func() string { return filepath.Join(exeDir, ckHelperName) }
	ckHelperArgs []string // test: tham số chen trước lệnh (chạy tiến trình test giả làm chương trình phụ)
)

func ckDir() string       { return filepath.Join(exeDir, "ckphien") } // phiên đăng nhập (đã mã hoá)
func ckStatePath() string { return filepath.Join(exeDir, "ckstate.json") }

func loadCkState() ckState {
	var s ckState
	if b, err := os.ReadFile(ckStatePath()); err == nil {
		_ = json.Unmarshal(b, &s)
	}
	return s
}

func saveCkState(s ckState) {
	if b, err := json.Marshal(s); err == nil {
		_ = writeFileAtomic(ckStatePath(), b)
	}
}

func (c Config) ckBot() string {
	if strings.TrimSpace(c.CkBot) == "" {
		return ckDefaultBot
	}
	return c.CkBot
}

func (c Config) ckText() string {
	if strings.TrimSpace(c.CkText) == "" {
		return ckDefaultText
	}
	return c.CkText
}

// ckButton: chữ trên nút cần bấm; "" = không bấm (chỉ gửi lệnh).
func (c Config) ckButton() string {
	switch b := strings.TrimSpace(c.CkButton); b {
	case "":
		return ckDefaultButton
	case ckNoButton:
		return ""
	default:
		return b
	}
}

// ckWhat: mô tả việc làm mỗi ngày, cho tin báo.
func (c Config) ckWhat() string {
	if b := c.ckButton(); b != "" {
		return "bấm «" + esc(b) + "» (sau khi gửi <code>" + esc(c.ckText()) + "</code>) ở " + esc(c.ckBot())
	}
	return "gửi <code>" + esc(c.ckText()) + "</code> cho " + esc(c.ckBot())
}

func (c Config) ckAt() string {
	if _, ok := ckParseAt(c.CkAt); !ok {
		return ckDefaultAt
	}
	return c.CkAt
}

func ckHelperReady() bool {
	st, err := os.Stat(ckHelper())
	return err == nil && st.Size() > 0
}

// ---------------------------------------------------------------- lõi thuần

var ckAtRe = regexp.MustCompile(`^(\d{1,2})(?:[:hg.](\d{0,2})p?)?$`)

// ckParseAt: "12:05", "12h05", "12h05p", "7h" → phút trong ngày.
func ckParseAt(s string) (int, bool) {
	m := ckAtRe.FindStringSubmatch(strings.ToLower(strings.TrimSpace(s)))
	if m == nil {
		return 0, false
	}
	h, _ := strconv.Atoi(m[1])
	mi := 0
	if m[2] != "" {
		mi, _ = strconv.Atoi(m[2])
	}
	if h > 23 || mi > 59 {
		return 0, false
	}
	return h*60 + mi, true
}

// ckDue: tới lúc gửi chưa. st đã được chuyển sang ngày hôm nay (ckToday).
func ckDue(cfg Config, st ckState, now time.Time) bool {
	at, ok := ckParseAt(cfg.ckAt())
	if !ok || cfg.CkOff || cfg.CkUser == "" || st.Done || st.Tries >= ckTries {
		return false
	}
	if now.Hour()*60+now.Minute() < at {
		return false
	}
	return st.Next.IsZero() || !now.Before(st.Next)
}

// ckToday: sang ngày mới thì làm lại từ đầu.
func ckToday(st ckState, now time.Time) ckState {
	if d := dayKey(now); st.Day != d {
		return ckState{Day: d, Last: st.Last}
	}
	return st
}

// ckStatusText: /checkin — xem tình trạng + hướng dẫn bước còn thiếu.
func ckStatusText(cfg Config, helper bool, st ckState, now time.Time) string {
	var b strings.Builder
	b.WriteString("🎁 <b>TỰ NHẬN QUÀ MỖI NGÀY</b>\n")
	b.WriteString("• Mỗi ngày lúc <b>" + esc(cfg.ckAt()) + "</b>: " + cfg.ckWhat() + "\n")
	switch {
	case !helper:
		b.WriteString("\n1️⃣ Chưa cài chương trình phụ: anh chuyển tiếp tệp <b>ghn-checkin-….ghnchk</b> cho em (chat riêng).")
		return b.String()
	case cfg.CkAPIID == "" || cfg.CkAPIHash == "":
		b.WriteString("\n2️⃣ Chưa có mã API Telegram của anh: gõ /checkin api để em hướng dẫn.")
		return b.String()
	case cfg.CkUser == "":
		b.WriteString("\n3️⃣ Chưa đăng nhập tài khoản Telegram: gõ /checkin sdt +84… (số của anh), hoặc /checkin dangnhap để quét mã QR từ màn hình khác.")
		return b.String()
	}
	b.WriteString("• Tài khoản: " + esc(cfg.CkUser) + "\n")
	if cfg.CkOff {
		b.WriteString("• ⏸ Đang tạm tắt — bật lại: /checkin bat\n")
	} else if st.Day == dayKey(now) && st.Done {
		b.WriteString("• ✅ Hôm nay đã nhận\n")
	} else {
		b.WriteString("• ⏳ Hôm nay chưa nhận\n")
	}
	if st.Last != "" {
		b.WriteString("• Lần gần nhất: " + esc(st.Last) + "\n")
	}
	b.WriteString("\n<i>/checkin thu — gửi ngay · /checkin gio 12:05 · /checkin bot @ten_bot · /checkin noidung /me · /checkin nut Quà mỗi ngày · /checkin tat | bat · /checkin thoat — đăng xuất</i>")
	return b.String()
}

// ckAlready: bot trả lời kiểu "đã nhận rồi / đã điểm danh" (không phải nhận thành công).
func ckAlready(reply string) bool {
	return hasAnyFold(" "+foldVi(reply)+" ", "da nhan roi", "da nhan qua dot nay", "da diem danh", "da check", "da nhan qua", "da nhan thuong", "already", "nhan roi", "quay lai sau", "quay lai nhe")
}

// ckSecretLike: tin trông như mật khẩu / mã đăng nhập: 1 cụm liền có chữ số, hoặc toàn số cách nhau ("1 2 3 4 5").
func ckSecretLike(text string) bool {
	text = strings.TrimSpace(text)
	if text == "" || strings.HasPrefix(text, "/") || strings.Contains(text, "\n") || len([]rune(text)) > 64 {
		return false
	}
	if digits := strings.ReplaceAll(text, " ", ""); regexp.MustCompile(`^\d{4,}$`).MatchString(digits) {
		return true
	}
	return !strings.Contains(text, " ") && len([]rune(text)) >= 6 && strings.ContainsAny(text, "0123456789")
}

const ckGuardAfter = 10 * time.Minute // sau lần đăng nhập gần nhất, còn canh tin trông như mật khẩu bấy lâu

var ckGuardUntil time.Time // dùng chung ckLoginMu

func ckGuardTouch(now time.Time) {
	ckLoginMu.Lock()
	ckGuardUntil = now.Add(ckGuardAfter)
	ckLoginMu.Unlock()
}

// ckGuardSecret: quanh lúc đăng nhập check-in, chủ app lỡ gõ mật khẩu / mã khi bot KHÔNG hỏi → xoá tin, không đưa cho AI. true = đã chặn.
func ckGuardSecret(cfg Config, m *tgIncoming, now time.Time) bool {
	chatID := rawIDString(m.Chat.ID)
	if !isOwner(cfg, m.From) || chatID != cfg.TelegramPersonal || !ckSecretLike(m.Text) {
		return false
	}
	ckLoginMu.Lock()
	on := ckLoginCur != nil || now.Before(ckGuardUntil)
	ckLoginMu.Unlock()
	if !on {
		return false
	}
	_ = tgCall(cfg.TelegramToken, "deleteMessage", map[string]interface{}{"chat_id": chatID, "message_id": m.MessageID})
	_ = sendTelegramAt(cfg, chatTarget{chat: chatID}, "🔐 Em vừa xoá tin của anh vì trông như mật khẩu / mã đăng nhập mà em chưa hỏi. Khi cần, em sẽ hỏi rõ «gõ mật khẩu» hoặc «gõ mã» rồi anh mới gõ nha.", true)
	return true
}

// ckLine: 1 dòng JSON chương trình phụ in ra.
type ckLine struct {
	OK      *bool  `json:"ok"`
	Err     string `json:"err"`
	User    string `json:"user"`
	Already bool   `json:"already"`
	Reply   string `json:"reply"`
	Need    string `json:"need"`
	Hint    string `json:"hint"`
	QR      string `json:"qr"`
	PNG     string `json:"png"`
	Ver     string `json:"ver"`
}

func parseCkLine(s string) (ckLine, bool) {
	var l ckLine
	s = strings.TrimSpace(s)
	if !strings.HasPrefix(s, "{") || json.Unmarshal([]byte(s), &l) != nil {
		return l, false
	}
	return l, true
}

// ---------------------------------------------------------------- chạy chương trình phụ

// ckEnv: mã API + khoá phiên cho chương trình phụ (chỉ qua biến môi trường).
func ckEnv(cfg Config) ([]string, error) {
	hash, err := openSecret(cfg.CkAPIHash)
	if err != nil || hash == "" {
		return nil, errors.New("chưa có api_hash — /checkin api")
	}
	key, err := openSecret(cfg.CkKey)
	if err != nil || key == "" {
		return nil, errors.New("thiếu khoá phiên — /checkin dangnhap lại")
	}
	return append(os.Environ(), "GHN_TG_API_ID="+cfg.CkAPIID, "GHN_TG_API_HASH="+hash, "GHN_CHECKIN_KEY="+key), nil
}

func ckCommand(ctx context.Context, env []string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, ckHelper(), append(append([]string{}, ckHelperArgs...), args...)...)
	cmd.Env = env
	cmd.Dir = exeDir
	noWindow(cmd)
	return cmd
}

// ckRun: chạy 1 lệnh không cần nhập gì, trả dòng kết quả cuối.
func ckRun(cfg Config, timeout time.Duration, args ...string) (ckLine, error) {
	env, err := ckEnv(cfg)
	if err != nil {
		return ckLine{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	outB, runErr := ckCommand(ctx, env, args...).Output()
	var last ckLine
	got := false
	for _, s := range strings.Split(string(outB), "\n") {
		if l, ok := parseCkLine(s); ok {
			last, got = l, true
		}
	}
	switch {
	case got && last.OK != nil && *last.OK:
		return last, nil
	case got && last.Err != "":
		return last, errors.New(last.Err)
	case ctx.Err() != nil:
		return last, errors.New("quá " + timeout.String() + " không xong (mạng?)")
	case runErr != nil:
		return last, fmt.Errorf("chương trình phụ lỗi: %v", runErr)
	}
	return last, errors.New("chương trình phụ không trả kết quả")
}

// ---------------------------------------------------------------- gửi hằng ngày

// ckTick: gọi mỗi vòng theo dõi — tới giờ thì gửi (chạy nền, không chặn vòng quét).
func ckTick(now time.Time) {
	cfg := loadCfg()
	if cfg.CkUser == "" || !ckHelperReady() {
		return
	}
	ckMu.Lock()
	st := ckToday(loadCkState(), now)
	if ckBusy || !ckDue(cfg, st, now) {
		ckMu.Unlock()
		return
	}
	ckBusy = true
	st.Tries++
	saveCkState(st)
	ckMu.Unlock()
	safeGo("tự check-in", func() { ckSendNow(cfg, false) })
}

// ckSendNow: gửi ngay, báo kết quả cho chủ app. manual = do chủ app bấm /checkin thu.
func ckSendNow(cfg Config, manual bool) {
	defer func() {
		ckMu.Lock()
		ckBusy = false
		ckMu.Unlock()
	}()
	now := time.Now()
	args := []string{"send", ckDir(), cfg.ckBot(), cfg.ckText()}
	if b := cfg.ckButton(); b != "" {
		args = []string{"press", ckDir(), cfg.ckBot(), cfg.ckText(), b}
	}
	l, err := ckRun(cfg, ckSendTimeout, args...)
	ckMu.Lock()
	st := ckToday(loadCkState(), now)
	owner := chatTarget{chat: cfg.TelegramPersonal}
	if err == nil {
		already := ckAlready(l.Reply)
		if !manual { // gửi thử bằng tay không tính là lần gửi tự động của ngày
			st.Done, st.Next = true, time.Time{}
		}
		st.Last = now.Format("15:04 02/01") + " ✅"
		if already {
			st.Last = now.Format("15:04 02/01") + " ℹ️ bot báo đã nhận rồi"
		}
		saveCkState(st)
		ckMu.Unlock()
		msg := "🎁 Đã " + cfg.ckWhat() + " lúc " + now.Format("15:04") + "."
		if already {
			msg = "ℹ️ Đã " + cfg.ckWhat() + " lúc " + now.Format("15:04") + " — bot báo <b>đã nhận rồi</b>, lần này không có thêm quà."
		}
		if r := strings.TrimSpace(l.Reply); r != "" {
			msg += "\n💬 Bot trả lời: «" + esc(clip(r, ckReplyClip)) + "»"
		} else {
			msg += "\n<i>(bot chưa trả lời trong 25 giây)</i>"
		}
		_ = sendTelegramAt(cfg, owner, msg, true)
		return
	}
	st.Last = now.Format("15:04 02/01") + " ❌ " + err.Error()
	expired := strings.Contains(err.Error(), "đăng nhập")
	if !manual && !expired && st.Tries < ckTries {
		st.Next = now.Add(ckRetryAfter)
		saveCkState(st)
		ckMu.Unlock()
		logf("[checkin] Gửi lỗi (%v) — thử lại lúc %s", err, st.Next.Format("15:04"))
		return
	}
	if expired { // phiên bị huỷ → khỏi thử nữa hôm nay
		st.Tries = ckTries
	}
	saveCkState(st)
	ckMu.Unlock()
	msg := "❌ Chưa " + cfg.ckWhat() + " được: " + esc(err.Error())
	if expired {
		msg += "\nAnh đăng nhập lại: /checkin dangnhap"
	} else if !manual {
		msg += fmt.Sprintf("\n(đã thử %d lần hôm nay — gửi tay: /checkin thu)", ckTries)
	}
	_ = sendTelegramAt(cfg, owner, msg, true)
}

// ---------------------------------------------------------------- đăng nhập

type ckLoginRun struct {
	cancel context.CancelFunc
	in     io.WriteCloser
	photo  int64 // tin ảnh QR đang hiện (để xoá khi có mã mới)
}

var (
	ckLoginMu  sync.Mutex
	ckLoginCur *ckLoginRun
)

// ckLoginStop: dừng lần đăng nhập đang chạy (để bắt đầu lần mới), chờ nó dọn xong.
func ckLoginStop() {
	ckLoginMu.Lock()
	cur := ckLoginCur
	ckLoginMu.Unlock()
	if cur == nil {
		return
	}
	cur.cancel()
	for i := 0; i < 100; i++ {
		ckMu.Lock()
		busy := ckBusy
		ckMu.Unlock()
		if !busy {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// ckFeed: gửi mã / mật khẩu cho lần đăng nhập đang chạy.
func ckFeed(s string) bool {
	ckLoginMu.Lock()
	defer ckLoginMu.Unlock()
	if ckLoginCur == nil {
		return false
	}
	_, err := io.WriteString(ckLoginCur.in, strings.TrimSpace(s)+"\n")
	return err == nil
}

// ckLogin: đăng nhập bằng QR (phone == "") hoặc bằng mã gửi về Telegram (phone = "+84…").
func ckLogin(cfg Config, uid, phone string) {
	ckLoginStop() // đang đăng nhập dở kiểu khác → bỏ, làm lại
	ckGuardTouch(time.Now())
	defer func() { ckGuardTouch(time.Now()) }()
	ckMu.Lock()
	if ckBusy {
		ckMu.Unlock()
		_ = sendTelegramAt(cfg, chatTarget{chat: cfg.TelegramPersonal}, "⏳ Em đang bận gửi / đăng nhập, anh thử lại sau ít phút.", true)
		return
	}
	ckBusy = true
	ckMu.Unlock()
	defer func() {
		ckMu.Lock()
		ckBusy = false
		ckMu.Unlock()
	}()
	owner := chatTarget{chat: cfg.TelegramPersonal}
	say := func(s string) { _ = sendTelegramAt(cfg, owner, s, true) }
	if cfg.CkKey == "" { // khoá mã hoá phiên: tạo 1 lần
		k := make([]byte, 32)
		_, _ = rand.Read(k)
		sealed, err := sealSecret(base64.StdEncoding.EncodeToString(k))
		if err != nil {
			say("❌ Không tạo được khoá phiên: " + esc(err.Error()))
			return
		}
		_ = updateCfg(func(c *Config) { c.CkKey = sealed })
		cfg.CkKey = sealed
	}
	env, err := ckEnv(cfg)
	if err != nil {
		say("❌ " + esc(err.Error()))
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), ckLoginTimeout)
	defer cancel()
	args := []string{"login-qr", ckDir()}
	if phone != "" {
		args = []string{"login-code", ckDir(), phone}
	}
	cmd := ckCommand(ctx, env, args...)
	in, _ := cmd.StdinPipe()
	outP, _ := cmd.StdoutPipe()
	if err := cmd.Start(); err != nil {
		say("❌ Không chạy được chương trình phụ: " + esc(err.Error()))
		return
	}
	run := &ckLoginRun{in: in, cancel: cancel}
	ckLoginMu.Lock()
	ckLoginCur = run
	ckLoginMu.Unlock()
	defer func() {
		ckLoginMu.Lock()
		ckLoginCur = nil
		ckLoginMu.Unlock()
		setPending(uid, pendingIn{})
		_ = in.Close()
		_ = cmd.Wait()
		if run.photo != 0 {
			_ = tgCall(cfg.TelegramToken, "deleteMessage", map[string]interface{}{"chat_id": owner.chat, "message_id": run.photo})
		}
	}()
	sc := bufio.NewScanner(outP)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	done := false
	stopped := false
	for sc.Scan() {
		l, ok := parseCkLine(sc.Text())
		if !ok {
			continue
		}
		switch {
		case l.QR != "":
			if run.photo != 0 {
				_ = tgCall(cfg.TelegramToken, "deleteMessage", map[string]interface{}{"chat_id": owner.chat, "message_id": run.photo})
				run.photo = 0
			}
			id, err := ckSendQR(cfg, owner.chat, l.QR, l.PNG)
			if err != nil {
				say("❌ Không gửi được mã QR: " + esc(err.Error()))
			}
			run.photo = id
		case l.Need == "password":
			setPending(uid, pendingIn{What: "ckpw", Until: time.Now().Add(ckLoginTimeout), Chat: owner.chat})
			p := "🔐 Tài khoản có <b>mật khẩu 2 lớp</b>. Anh gõ mật khẩu (tin sẽ bị xoá ngay)."
			if l.Hint != "" {
				p += "\nGợi ý: " + esc(l.Hint)
			}
			say(p + "\nHuỷ: /huy")
		case l.Need == "code":
			setPending(uid, pendingIn{What: "ckcode", Until: time.Now().Add(ckLoginTimeout), Chat: owner.chat})
			say("📩 Telegram vừa gửi <b>mã đăng nhập</b> vào app Telegram của anh.\nAnh gõ mã <b>CÓ DẤU CÁCH</b> giữa các số, vd. <code>1 2 3 4 5</code> — gõ liền Telegram sẽ tự huỷ mã.\nHuỷ: /huy")
		case l.OK != nil && *l.OK:
			done = true
			name := strings.TrimSpace(l.User)
			if name == "" {
				name = "(đã đăng nhập)"
			}
			_ = updateCfg(func(c *Config) { c.CkUser = name })
			c := loadCfg()
			say("✅ Đã đăng nhập: <b>" + esc(c.CkUser) + "</b>\nMỗi ngày lúc " + esc(c.ckAt()) + " em gửi <code>" + esc(c.ckText()) + "</code> cho " +
				esc(c.ckBot()) + " rồi báo anh bot trả lời gì. Thử ngay: /checkin thu")
		case l.Err != "":
			done = true
			say("❌ Đăng nhập không được: " + esc(l.Err) + "\nThử lại: /checkin dangnhap")
		}
	}
	stopped = ctx.Err() == context.Canceled
	if !done && !stopped {
		say("⌛ Hết giờ đăng nhập (5 phút). Thử lại: /checkin dangnhap")
	}
}

// ckSendQR: gửi ảnh QR + nút bấm đăng nhập. Trả id tin ảnh.
var ckSendQR = func(cfg Config, chat, link, png string) (int64, error) {
	cap := "🔑 <b>Đăng nhập Telegram cho việc tự check-in</b>\n" +
		"Mở tin này trên MÀN HÌNH KHÁC (máy tính / điện thoại khác), rồi trên điện thoại của anh: Telegram → Cài đặt → Thiết bị → <b>Liên kết thiết bị máy tính</b> → quét mã.\n" +
		"<i>Mã đổi mới sau khoảng 30 giây. Chỉ có 1 điện thoại thì dùng: /checkin sdt +84… (gõ được ngay, không cần chờ)</i>"
	kbJSON, _ := json.Marshal(map[string]interface{}{"inline_keyboard": [][]map[string]string{{{"text": "🔑 Bấm để đăng nhập", "url": link}}}})
	data, err := os.ReadFile(png)
	if err != nil {
		return 0, err
	}
	send := func(withKB bool) (int64, error) {
		var buf bytes.Buffer
		w := multipart.NewWriter(&buf)
		_ = w.WriteField("chat_id", chat)
		_ = w.WriteField("caption", cap)
		_ = w.WriteField("parse_mode", "HTML")
		if withKB {
			_ = w.WriteField("reply_markup", string(kbJSON))
		}
		fw, _ := w.CreateFormFile("photo", "dangnhap.png")
		_, _ = fw.Write(data)
		_ = w.Close()
		req, _ := http.NewRequest("POST", tgBase+"/bot"+cfg.TelegramToken+"/sendPhoto", &buf)
		req.Header.Set("Content-Type", w.FormDataContentType())
		resp, err := (&http.Client{Timeout: 60 * time.Second}).Do(req)
		if err != nil {
			return 0, err
		}
		defer resp.Body.Close()
		var r struct {
			Ok          bool   `json:"ok"`
			Description string `json:"description"`
			Result      struct {
				MessageID int64 `json:"message_id"`
			} `json:"result"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&r)
		if !r.Ok {
			return 0, fmt.Errorf("Telegram: %s", r.Description)
		}
		return r.Result.MessageID, nil
	}
	id, err := send(false)
	if err != nil && false { // Telegram không nhận nút tg:// → gửi ảnh không nút, kèm link dạng chữ
		logf("[checkin] Gửi QR có nút lỗi (%v) → gửi không nút", err)
		cap += "\nLink: " + esc(link)
		return send(false)
	}
	return id, nil
}

// ---------------------------------------------------------------- cài chương trình phụ (.ghnchk)

// handleCheckinPack: chủ app gửi tệp .ghnchk vào chat riêng. true = đã xử lý.
func handleCheckinPack(cfg Config, m *tgIncoming) bool {
	if m.Document == nil || !strings.HasSuffix(strings.ToLower(m.Document.FileName), ckPackExt) {
		return false
	}
	chatID := rawIDString(m.Chat.ID)
	say := func(s string) { _ = sendTelegramAt(cfg, chatTarget{chat: chatID}, s, true) }
	if !isOwner(cfg, m.From) || chatID != cfg.TelegramPersonal {
		say("🔒 Chỉ chủ app cài được, và gửi tệp trong chat RIÊNG với bot.")
		return true
	}
	say("📦 Nhận <b>" + esc(m.Document.FileName) + "</b> — đang kiểm tra chữ ký (tối đa vài phút nếu mạng chậm)…")
	safeGo("cài ghn-checkin", func() {
		b, err := tgDownloadRetry(cfg.TelegramToken, m.Document.FileID, tgFileMax, nil)
		if err != nil {
			say("❌ Không tải được tệp: " + esc(friendlyNetErr(err)) + ". Anh gửi lại giúp em.")
			return
		}
		ver, err := installCheckinPack(b)
		if err != nil {
			say("❌ Không cài: " + esc(err.Error()))
			return
		}
		say("✅ Đã cài chương trình check-in v" + esc(ver) + ".\n\n" + ckStatusText(loadCfg(), true, loadCkState(), time.Now()))
	})
	return true
}

// installCheckinPack: kiểm chữ ký + đúng loại gói + chạy thử, rồi đặt cạnh ghn-tele.exe.
func installCheckinPack(b []byte) (string, error) {
	man, exe, err := readPack(b, ckHelperName)
	if err != nil {
		return "", err
	}
	if man.URL != ckManifestURL {
		return "", errors.New("đây không phải gói chương trình check-in")
	}
	tmp := ckHelper() + ".new"
	if err := os.WriteFile(tmp, exe, 0755); err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), ckSelftestLimit)
	defer cancel()
	cmd := exec.CommandContext(ctx, tmp, append(append([]string{}, ckHelperArgs...), "selftest")...)
	noWindow(cmd)
	outB, err := cmd.Output()
	l, ok := parseCkLine(ckLastLine(string(outB)))
	if err != nil || !ok || l.OK == nil || !*l.OK {
		_ = os.Remove(tmp)
		return "", errors.New("chạy thử không đạt")
	}
	_ = os.Remove(ckHelper())
	if err := os.Rename(tmp, ckHelper()); err != nil {
		return "", err
	}
	return man.Version, nil
}

func ckLastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return lines[len(lines)-1]
}

// ---------------------------------------------------------------- lệnh /checkin (chủ app, chat riêng)

func checkinCommand(cfg Config, m *tgIncoming, args []string, now time.Time) string {
	chatID := rawIDString(m.Chat.ID)
	if !isOwner(cfg, m.From) {
		return "🔒 Lệnh này chỉ chủ app dùng được."
	}
	cfg = loadCfg() // luôn đọc cấu hình mới nhất (vừa đăng nhập / vừa lưu mã API xong)
	if chatID != cfg.TelegramPersonal {
		return "🔐 Cài đặt check-in trong CHAT RIÊNG với bot."
	}
	uid := rawIDString(m.From.ID)
	sub := ""
	if len(args) > 0 {
		sub = foldVi(args[0])
	}
	rest := strings.TrimSpace(strings.Join(args[min(1, len(args)):], " "))
	if regexp.MustCompile(`^\+?\d{9,15}$`).MatchString(strings.ReplaceAll(strings.Join(args, ""), ".", "")) { // "/checkin +84…" quên chữ sdt
		sub, rest = "sdt", strings.Join(args, "")
	}
	switch sub {
	case "":
		return ckStatusText(cfg, ckHelperReady(), ckToday(loadCkState(), now), now)
	case "api":
		_ = tgCall(cfg.TelegramToken, "deleteMessage", map[string]interface{}{"chat_id": chatID, "message_id": m.MessageID})
		if rest != "" {
			return saveCkAPI(rest)
		}
		setPending(uid, pendingIn{What: "ckapi", Until: now.Add(10 * time.Minute), Chat: chatID})
		return "🔑 <b>Lấy mã API Telegram</b> (làm 1 lần, trên trình duyệt điện thoại):\n" +
			"1. Mở <b>my.telegram.org</b> → nhập số điện thoại → nhập mã Telegram gửi về.\n" +
			"2. Bấm <b>API development tools</b> → điền App title (vd. <code>ghn checkin</code>), Short name (vd. <code>ghnck</code>), Platform: Desktop → <b>Create application</b>.\n" +
			"3. Chép 2 dòng <b>App api_id</b> và <b>App api_hash</b>.\n\n" +
			"Rồi gõ vào đây: <code>api_id api_hash</code> (cách nhau dấu cách). Tin sẽ bị xoá ngay.\nHuỷ: /huy"
	case "dangnhap", "login":
		if !ckHelperReady() {
			return "1️⃣ Chưa cài chương trình phụ — anh chuyển tiếp tệp ghn-checkin-….ghnchk cho em trước."
		}
		if cfg.CkAPIID == "" {
			return "2️⃣ Chưa có mã API — gõ /checkin api trước."
		}
		safeGo("đăng nhập check-in", func() { ckLogin(loadCfg(), uid, "") })
		return "⏳ Đang tạo mã đăng nhập…"
	case "sdt":
		_ = tgCall(cfg.TelegramToken, "deleteMessage", map[string]interface{}{"chat_id": chatID, "message_id": m.MessageID})
		phone := strings.ReplaceAll(strings.ReplaceAll(rest, " ", ""), ".", "")
		if strings.HasPrefix(phone, "0") {
			phone = "+84" + phone[1:]
		}
		if !regexp.MustCompile(`^\+\d{9,15}$`).MatchString(phone) {
			return "Gõ: <code>/checkin sdt +84912345678</code>"
		}
		if !ckHelperReady() || cfg.CkAPIID == "" {
			return "Cài chương trình phụ và mã API trước — xem /checkin"
		}
		safeGo("đăng nhập check-in", func() { ckLogin(loadCfg(), uid, phone) })
		return "⏳ Đang nhờ Telegram gửi mã…"
	case "thu", "gui":
		if cfg.CkUser == "" {
			return "Chưa đăng nhập — /checkin dangnhap"
		}
		ckMu.Lock()
		if ckBusy {
			ckMu.Unlock()
			return "⏳ Đang gửi rồi, anh chờ chút."
		}
		ckBusy = true
		ckMu.Unlock()
		safeGo("check-in tay", func() { ckSendNow(cfg, true) })
		return "⏳ Đang " + cfg.ckWhat() + "…"
	case "gio":
		at, ok := ckParseAt(rest)
		if !ok {
			return "Gõ giờ kiểu <code>/checkin gio 12:05</code>"
		}
		c := loadCfg()
		c.CkAt = fmt.Sprintf("%02d:%02d", at/60, at%60)
		_ = saveCfg(c)
		return "⏰ Mỗi ngày gửi lúc <b>" + c.CkAt + "</b>."
	case "bot":
		u := strings.TrimSpace(rest)
		if !regexp.MustCompile(`^@?[A-Za-z][A-Za-z0-9_]{3,31}$`).MatchString(u) {
			return "Gõ: <code>/checkin bot @ten_bot</code>"
		}
		if !strings.HasPrefix(u, "@") {
			u = "@" + u
		}
		c := loadCfg()
		c.CkBot = u
		_ = saveCfg(c)
		return "🤖 Gửi cho <b>" + esc(u) + "</b>."
	case "noidung":
		if rest == "" || len([]rune(rest)) > 100 {
			return "Gõ: <code>/checkin noidung /me</code>"
		}
		c := loadCfg()
		c.CkText = rest
		_ = saveCfg(c)
		return "✏️ Nội dung gửi: <code>" + esc(rest) + "</code>"
	case "nut":
		b := strings.TrimSpace(rest)
		if b == "" || len([]rune(b)) > 40 {
			return "Gõ: <code>/checkin nut Quà mỗi ngày</code> (chữ trên nút cần bấm) · <code>/checkin nut -</code> = chỉ gửi lệnh, không bấm"
		}
		if err := updateCfg(func(c *Config) { c.CkButton = b }); err != nil {
			return "⚠️ Không lưu được: " + esc(err.Error())
		}
		if b == ckNoButton {
			return "✏️ Chỉ gửi lệnh, không bấm nút."
		}
		return "🔘 Bấm nút có chữ: <b>" + esc(b) + "</b>"
	case "tat":
		c := loadCfg()
		c.CkOff = true
		_ = saveCfg(c)
		return "⏸ Đã tạm tắt tự check-in. Bật lại: /checkin bat"
	case "bat":
		c := loadCfg()
		c.CkOff = false
		_ = saveCfg(c)
		return "▶️ Đã bật tự check-in lúc " + esc(c.ckAt()) + " mỗi ngày."
	case "thoat", "logout":
		safeGo("đăng xuất check-in", func() {
			_, err := ckRun(cfg, ckSendTimeout, "logout", ckDir())
			c := loadCfg()
			c.CkUser = ""
			_ = saveCfg(c)
			msg := "👋 Đã đăng xuất tài khoản khỏi máy kho và xoá phiên."
			if err != nil {
				msg = "👋 Đã xoá phiên trên máy kho (đăng xuất với Telegram lỗi: " + esc(err.Error()) + " — anh vào Cài đặt → Thiết bị để gỡ nếu còn)."
			}
			_ = sendTelegramAt(cfg, chatTarget{chat: chatID}, msg, true)
		})
		return "⏳ Đang đăng xuất…"
	}
	return ckStatusText(cfg, ckHelperReady(), ckToday(loadCkState(), now), now)
}

var ckAPIRe = regexp.MustCompile(`^(\d{4,12})\s+([0-9a-fA-F]{32})$`)

// saveCkAPI: "12345678 0123456789abcdef0123456789abcdef" → lưu (hash mã hoá).
func saveCkAPI(s string) string {
	m := ckAPIRe.FindStringSubmatch(strings.TrimSpace(strings.Join(strings.Fields(s), " ")))
	if m == nil {
		return "❌ Sai dạng. Gõ: <code>api_id api_hash</code> — api_id là số, api_hash 32 ký tự. Gõ lại bằng /checkin api"
	}
	sealed, err := sealSecret(strings.ToLower(m[2]))
	if err != nil {
		return "❌ Không mã hoá được: " + esc(err.Error())
	}
	c := loadCfg()
	c.CkAPIID, c.CkAPIHash = m[1], sealed
	_ = saveCfg(c)
	return "✅ Đã lưu mã API (api_hash " + maskKey(m[2]) + ", đã mã hoá).\nBước tiếp: /checkin dangnhap"
}
