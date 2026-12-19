// ghn-checkin: chương trình phụ của ghn-tele — đăng nhập TÀI KHOẢN Telegram của chủ app (không phải bot)
// và gửi 1 tin (vd. /checkin) cho 1 bot khác để nhận điểm thưởng hằng ngày.
//
// ghn-tele gọi chương trình này, đọc kết quả từng dòng JSON ở stdout, gửi dữ liệu (mã, mật khẩu) qua stdin.
// Mã API và khoá mã hoá phiên đăng nhập truyền qua biến môi trường, không ghi ra đĩa ở dạng rõ.
//
//	ghn-checkin selftest                       → {"ok":true,"ver":"…"} (không cần mạng)
//	ghn-checkin status    <thư-mục>            → {"ok":true,"user":"…"} hoặc {"ok":false,"err":"chưa đăng nhập"}
//	ghn-checkin login-qr  <thư-mục>            → {"qr":"tg://login?token=…","png":"<đường dẫn ảnh>","exp":…} … {"need":"password"} … {"ok":true,"user":"…"}
//	ghn-checkin login-code <thư-mục> <+84…>    → {"need":"code"} … {"need":"password"} … {"ok":true,"user":"…"}
//	ghn-checkin send      <thư-mục> <@bot> <nội dung> → {"ok":true,"reply":"…"}
//	ghn-checkin logout    <thư-mục>            → {"ok":true}
//
// Biến môi trường: GHN_TG_API_ID, GHN_TG_API_HASH (tạo ở my.telegram.org), GHN_CHECKIN_KEY (base64, 32 byte).
package main

import (
	"bufio"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/gotd/td/session"
	"github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/auth"
	"github.com/gotd/td/telegram/auth/qrlogin"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
	qrcode "github.com/skip2/go-qrcode"
)

const (
	version      = "1.1.0"
	loginTimeout = 4 * time.Minute
	sendTimeout  = 90 * time.Second
	replyWait    = 25 * time.Second
	replyPoll    = 2 * time.Second
	sessionFile  = "session.bin"
	qrFile       = "qr.png"
	qrSize       = 512
)

// ---------------------------------------------------------------- xuất kết quả

type out map[string]any

func emit(o out) {
	b, _ := json.Marshal(o)
	fmt.Println(string(b))
}

func fail(err error) {
	emit(out{"ok": false, "err": friendly(err)})
	os.Exit(1)
}

// friendly: lỗi Telegram → câu dễ hiểu.
func friendly(err error) string {
	switch {
	case err == nil:
		return ""
	case tgerr.Is(err, "PASSWORD_HASH_INVALID"):
		return "mật khẩu 2 lớp không đúng"
	case tgerr.Is(err, "PHONE_CODE_INVALID"):
		return "mã đăng nhập không đúng"
	case tgerr.Is(err, "PHONE_CODE_EXPIRED"):
		return "mã đăng nhập đã hết hạn (đừng gửi nguyên mã trong Telegram — gõ có dấu cách giữa các số)"
	case tgerr.Is(err, "PHONE_NUMBER_INVALID"):
		return "số điện thoại không hợp lệ (ghi dạng +84…)"
	case tgerr.Is(err, "API_ID_INVALID"):
		return "api_id / api_hash không đúng"
	case tgerr.Is(err, "USERNAME_NOT_OCCUPIED"), tgerr.Is(err, "USERNAME_INVALID"):
		return "không tìm thấy bot có tên này"
	case tgerr.Is(err, "AUTH_KEY_UNREGISTERED"), tgerr.Is(err, "SESSION_REVOKED"):
		return "phiên đăng nhập đã bị huỷ — đăng nhập lại"
	case errors.Is(err, errNotLogged):
		return "chưa đăng nhập"
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "không kết nối được Telegram (mạng chậm hoặc bị chặn)"
	}
	if d, ok := tgerr.AsFloodWait(err); ok {
		return "Telegram bắt chờ " + d.String() + " rồi mới thử lại"
	}
	s := err.Error()
	if len(s) > 200 {
		s = s[:200]
	}
	return s
}

var errNotLogged = errors.New("chưa đăng nhập")

// ---------------------------------------------------------------- phiên đăng nhập mã hoá

// encStorage: lưu phiên đăng nhập gotd, mã hoá AES-GCM bằng khoá do ghn-tele giữ (DPAPI).
type encStorage struct {
	path string
	key  []byte
}

func (s encStorage) LoadSession(_ context.Context) ([]byte, error) {
	b, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, session.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return open(s.key, b)
}

func (s encStorage) StoreSession(_ context.Context, data []byte) error {
	b, err := seal(s.key, data)
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

func seal(key, plain []byte) ([]byte, error) {
	blk, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	g, err := cipher.NewGCM(blk)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, g.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return g.Seal(nonce, nonce, plain, []byte("ghn-checkin-session-v1")), nil
}

func open(key, b []byte) ([]byte, error) {
	blk, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	g, err := cipher.NewGCM(blk)
	if err != nil {
		return nil, err
	}
	if len(b) < g.NonceSize() {
		return nil, errors.New("tệp phiên hỏng")
	}
	p, err := g.Open(nil, b[:g.NonceSize()], b[g.NonceSize():], []byte("ghn-checkin-session-v1"))
	if err != nil {
		return nil, errors.New("không mở được phiên (khoá sai hoặc tệp hỏng)")
	}
	return p, nil
}

// ---------------------------------------------------------------- cấu hình từ môi trường

type env struct {
	apiID   int
	apiHash string
	key     []byte
	dir     string
}

func loadEnv(dir string) (env, error) {
	var e env
	id, err := strconv.Atoi(strings.TrimSpace(os.Getenv("GHN_TG_API_ID")))
	if err != nil || id <= 0 {
		return e, errors.New("thiếu api_id (GHN_TG_API_ID)")
	}
	e.apiID = id
	e.apiHash = strings.TrimSpace(os.Getenv("GHN_TG_API_HASH"))
	if len(e.apiHash) < 16 {
		return e, errors.New("thiếu api_hash (GHN_TG_API_HASH)")
	}
	e.key, err = base64.StdEncoding.DecodeString(strings.TrimSpace(os.Getenv("GHN_CHECKIN_KEY")))
	if err != nil || len(e.key) != 32 {
		return e, errors.New("thiếu khoá phiên (GHN_CHECKIN_KEY)")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return e, err
	}
	e.dir = dir
	return e, nil
}

func (e env) client(h telegram.UpdateHandler) *telegram.Client {
	return telegram.NewClient(e.apiID, e.apiHash, telegram.Options{
		SessionStorage: encStorage{path: filepath.Join(e.dir, sessionFile), key: e.key},
		UpdateHandler:  h,
		Device: telegram.DeviceConfig{
			DeviceModel:    "Máy kho GHN",
			SystemVersion:  "Windows",
			AppVersion:     "ghn-checkin " + version,
			SystemLangCode: "vi",
			LangCode:       "vi",
		},
	})
}

// ---------------------------------------------------------------- đọc dữ liệu từ ghn-tele

var stdin = bufio.NewScanner(os.Stdin)

// ask: báo ghn-tele cần gì, chờ 1 dòng trả lời (hết giờ → lỗi).
func ask(ctx context.Context, need string, extra out) (string, error) {
	o := out{"need": need}
	for k, v := range extra {
		o[k] = v
	}
	emit(o)
	ch := make(chan string, 1)
	go func() {
		if stdin.Scan() {
			ch <- strings.TrimSpace(stdin.Text())
		} else {
			ch <- ""
		}
	}()
	select {
	case <-ctx.Done():
		return "", errors.New("hết giờ chờ " + need)
	case s := <-ch:
		if s == "" {
			return "", errors.New("đã huỷ")
		}
		return s, nil
	}
}

func selfName(ctx context.Context, c *telegram.Client) string {
	u, err := c.Self(ctx)
	if err != nil {
		return ""
	}
	n := strings.TrimSpace(u.FirstName + " " + u.LastName)
	if u.Username != "" {
		n += " (@" + u.Username + ")"
	}
	return n
}

func needPassword(err error) bool {
	return err != nil && (tgerr.Is(err, "SESSION_PASSWORD_NEEDED") || errors.Is(err, auth.ErrPasswordAuthNeeded))
}

func passwordStep(ctx context.Context, c *telegram.Client) error {
	hint := ""
	if p, err := tg.NewClient(c).AccountGetPassword(ctx); err == nil {
		hint = p.Hint
	}
	pw, err := ask(ctx, "password", out{"hint": hint})
	if err != nil {
		return err
	}
	_, err = c.Auth().Password(ctx, pw)
	return err
}

// ---------------------------------------------------------------- lệnh

func cmdLoginQR(e env) error {
	ctx, cancel := context.WithTimeout(context.Background(), loginTimeout)
	defer cancel()
	d := tg.NewUpdateDispatcher()
	loggedIn := qrlogin.OnLoginToken(d)
	c := e.client(d)
	return c.Run(ctx, func(ctx context.Context) error {
		if st, err := c.Auth().Status(ctx); err == nil && st.Authorized {
			emit(out{"ok": true, "user": selfName(ctx, c), "already": true})
			return nil
		}
		_, err := c.QR().Auth(ctx, loggedIn, func(ctx context.Context, t qrlogin.Token) error {
			png := filepath.Join(e.dir, qrFile)
			if err := qrcode.WriteFile(t.URL(), qrcode.Medium, qrSize, png); err != nil {
				return err
			}
			emit(out{"qr": t.URL(), "png": png, "exp": t.Expires().Unix()})
			return nil
		})
		if needPassword(err) {
			err = passwordStep(ctx, c)
		}
		if err != nil {
			return err
		}
		emit(out{"ok": true, "user": selfName(ctx, c)})
		return nil
	})
}

func cmdLoginCode(e env, phone string) error {
	ctx, cancel := context.WithTimeout(context.Background(), loginTimeout)
	defer cancel()
	c := e.client(nil)
	return c.Run(ctx, func(ctx context.Context) error {
		if st, err := c.Auth().Status(ctx); err == nil && st.Authorized {
			emit(out{"ok": true, "user": selfName(ctx, c), "already": true})
			return nil
		}
		sent, err := c.Auth().SendCode(ctx, phone, auth.SendCodeOptions{})
		if err != nil {
			return err
		}
		sc, ok := sent.(*tg.AuthSentCode)
		if !ok {
			return errors.New("Telegram không gửi mã")
		}
		code, err := ask(ctx, "code", nil)
		if err != nil {
			return err
		}
		code = digits(code)
		_, err = c.Auth().SignIn(ctx, phone, code, sc.PhoneCodeHash)
		if needPassword(err) {
			err = passwordStep(ctx, c)
		}
		if err != nil {
			return err
		}
		emit(out{"ok": true, "user": selfName(ctx, c)})
		return nil
	})
}

// digits: "1 2 3 4 5" / "1.2.3.4.5" → "12345" (gõ có dấu cách để Telegram không huỷ mã khi thấy mã trong tin nhắn).
func digits(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func authorized(ctx context.Context, c *telegram.Client) error {
	st, err := c.Auth().Status(ctx)
	if err != nil {
		return err
	}
	if !st.Authorized {
		return errNotLogged
	}
	return nil
}

func cmdStatus(e env) error {
	ctx, cancel := context.WithTimeout(context.Background(), sendTimeout)
	defer cancel()
	c := e.client(nil)
	return c.Run(ctx, func(ctx context.Context) error {
		if err := authorized(ctx, c); err != nil {
			return err
		}
		emit(out{"ok": true, "user": selfName(ctx, c)})
		return nil
	})
}

func cmdLogout(e env) error {
	ctx, cancel := context.WithTimeout(context.Background(), sendTimeout)
	defer cancel()
	c := e.client(nil)
	err := c.Run(ctx, func(ctx context.Context) error {
		if authorized(ctx, c) == nil {
			_, _ = c.API().AuthLogOut(ctx)
		}
		return nil
	})
	_ = os.Remove(filepath.Join(e.dir, sessionFile))
	_ = os.Remove(filepath.Join(e.dir, qrFile))
	if err != nil {
		return err
	}
	emit(out{"ok": true})
	return nil
}

func randomID() int64 {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return int64(binary.LittleEndian.Uint64(b[:]) >> 1)
}

// cmdSend: gửi text cho bot, chờ bot trả lời (tối đa replyWait).
func cmdSend(e env, to, text string) error {
	ctx, cancel := context.WithTimeout(context.Background(), sendTimeout)
	defer cancel()
	c := e.client(nil)
	return c.Run(ctx, func(ctx context.Context) error {
		if err := authorized(ctx, c); err != nil {
			return err
		}
		api := c.API()
		res, err := api.ContactsResolveUsername(ctx, &tg.ContactsResolveUsernameRequest{Username: strings.TrimPrefix(strings.TrimSpace(to), "@")})
		if err != nil {
			return err
		}
		var peer tg.InputPeerClass
		for _, u := range res.Users {
			if uu, ok := u.(*tg.User); ok {
				peer = &tg.InputPeerUser{UserID: uu.ID, AccessHash: uu.AccessHash}
				break
			}
		}
		if peer == nil {
			return errors.New("không tìm thấy bot có tên này")
		}
		base := lastID(ctx, api, peer)
		if _, err := api.MessagesSendMessage(ctx, &tg.MessagesSendMessageRequest{Peer: peer, Message: text, RandomID: randomID()}); err != nil {
			return err
		}
		reply := ""
		deadline := time.Now().Add(replyWait)
		for reply == "" && time.Now().Before(deadline) {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(replyPoll):
			}
			reply = incomingAfter(ctx, api, peer, base)
		}
		emit(out{"ok": true, "reply": reply})
		return nil
	})
}

// findCallbackButton: thuần — nút bấm thường (callback) có chữ chứa label (không phân biệt hoa thường).
// kind: "" = không thấy; "callback" = bấm được; "other" = có nút đúng chữ nhưng là nút mở link / ứng dụng
// hoặc nút đòi mật khẩu → không bấm.
func findCallbackButton(m *tg.Message, label string) (data []byte, kind string, all []string) {
	want := strings.ToLower(strings.TrimSpace(label))
	mk, ok := m.ReplyMarkup.(*tg.ReplyInlineMarkup)
	if !ok || want == "" {
		return nil, "", nil
	}
	for _, row := range mk.Rows {
		for _, b := range row.Buttons {
			if b.Text != "" {
				all = append(all, b.Text)
			}
			if !strings.Contains(strings.ToLower(b.Text), want) {
				continue
			}
			if cb, ok := b.Type.(*tg.InlineButtonTypeCallback); ok && !cb.RequiresPassword {
				return cb.Data, "callback", all
			}
			kind = "other"
		}
	}
	return nil, kind, all
}

// cmdPress: gửi text cho bot, chờ tin có nút chứa label rồi bấm ĐÚNG nút đó (không bấm nút nào khác),
// rồi đọc câu bot trả lời (thông báo nhỏ của nút + tin mới).
func cmdPress(e env, to, text, label string) error {
	ctx, cancel := context.WithTimeout(context.Background(), sendTimeout)
	defer cancel()
	c := e.client(nil)
	return c.Run(ctx, func(ctx context.Context) error {
		if err := authorized(ctx, c); err != nil {
			return err
		}
		api := c.API()
		peer, err := resolveBot(ctx, api, to)
		if err != nil {
			return err
		}
		base := lastID(ctx, api, peer)
		if _, err := api.MessagesSendMessage(ctx, &tg.MessagesSendMessageRequest{Peer: peer, Message: text, RandomID: randomID()}); err != nil {
			return err
		}
		var target *tg.Message
		var data []byte
		var seen []string
		deadline := time.Now().Add(replyWait)
		for target == nil && time.Now().Before(deadline) {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(replyPoll):
			}
			for _, m := range historyMsgs(ctx, api, peer) {
				mm, ok := m.(*tg.Message)
				if !ok || mm.Out || mm.ID <= base {
					continue
				}
				d, kind, all := findCallbackButton(mm, label)
				seen = append(seen, all...)
				switch kind {
				case "callback":
					target, data = mm, d
				case "other":
					return fmt.Errorf("nút «%s» mở trang / ứng dụng, không bấm tự động được", label)
				}
			}
		}
		if target == nil {
			if len(seen) > 0 {
				return fmt.Errorf("bot trả lời nhưng không có nút «%s» (chỉ có: %s)", label, strings.Join(uniq(seen), ", "))
			}
			return fmt.Errorf("gửi %s xong nhưng bot chưa trả lời", text)
		}
		base2 := lastID(ctx, api, peer)
		toast := ""
		ans, err := api.MessagesGetBotCallbackAnswer(ctx, &tg.MessagesGetBotCallbackAnswerRequest{Peer: peer, MsgID: target.ID, Data: data})
		if err == nil && ans != nil {
			toast = strings.TrimSpace(ans.Message)
		} // lỗi kiểu bot trả lời chậm: vẫn xem có tin mới không
		reply := ""
		deadline = time.Now().Add(replyWait)
		for reply == "" && time.Now().Before(deadline) {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(replyPoll):
			}
			reply = incomingAfter(ctx, api, peer, base2)
		}
		if toast != "" {
			reply = strings.TrimSpace(toast + "\n" + reply)
		}
		if reply == "" && err != nil {
			return fmt.Errorf("đã bấm «%s» nhưng không thấy bot trả lời (%v)", label, err)
		}
		emit(out{"ok": true, "reply": reply, "pressed": label})
		return nil
	})
}

func uniq(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// resolveBot: @tên → peer.
func resolveBot(ctx context.Context, api *tg.Client, to string) (tg.InputPeerClass, error) {
	res, err := api.ContactsResolveUsername(ctx, &tg.ContactsResolveUsernameRequest{Username: strings.TrimPrefix(strings.TrimSpace(to), "@")})
	if err != nil {
		return nil, err
	}
	for _, u := range res.Users {
		if uu, ok := u.(*tg.User); ok {
			return &tg.InputPeerUser{UserID: uu.ID, AccessHash: uu.AccessHash}, nil
		}
	}
	return nil, errors.New("không tìm thấy bot có tên này")
}

func historyMsgs(ctx context.Context, api *tg.Client, peer tg.InputPeerClass) []tg.MessageClass {
	h, err := api.MessagesGetHistory(ctx, &tg.MessagesGetHistoryRequest{Peer: peer, Limit: 5})
	if err != nil {
		return nil
	}
	if m, ok := h.(tg.ModifiedMessagesMessages); ok {
		return m.GetMessages()
	}
	return nil
}

func lastID(ctx context.Context, api *tg.Client, peer tg.InputPeerClass) int {
	top := 0
	for _, m := range historyMsgs(ctx, api, peer) {
		if m.GetID() > top {
			top = m.GetID()
		}
	}
	return top
}

// incomingAfter: tin bot trả lời (không phải tin mình gửi) mới hơn base.
func incomingAfter(ctx context.Context, api *tg.Client, peer tg.InputPeerClass, base int) string {
	var parts []string
	for _, m := range historyMsgs(ctx, api, peer) {
		mm, ok := m.(*tg.Message)
		if !ok || mm.Out || mm.ID <= base {
			continue
		}
		if t := strings.TrimSpace(mm.Message); t != "" {
			parts = append([]string{t}, parts...)
		}
	}
	return strings.Join(parts, "\n")
}

func main() {
	if len(os.Args) < 2 {
		fmt.Println("ghn-checkin " + version + " — chương trình phụ của ghn-tele, không chạy tay.")
		os.Exit(2)
	}
	if os.Args[1] == "selftest" {
		emit(out{"ok": true, "ver": version})
		return
	}
	if len(os.Args) < 3 {
		fail(errors.New("thiếu thư mục phiên"))
	}
	e, err := loadEnv(os.Args[2])
	if err != nil {
		fail(err)
	}
	switch os.Args[1] {
	case "status":
		err = cmdStatus(e)
	case "login-qr":
		err = cmdLoginQR(e)
	case "login-code":
		if len(os.Args) < 4 {
			fail(errors.New("thiếu số điện thoại"))
		}
		err = cmdLoginCode(e, os.Args[3])
	case "send":
		if len(os.Args) < 5 {
			fail(errors.New("thiếu tên bot hoặc nội dung"))
		}
		err = cmdSend(e, os.Args[3], strings.Join(os.Args[4:], " "))
	case "press":
		if len(os.Args) < 6 {
			fail(errors.New("thiếu tên bot, lệnh gửi hoặc chữ trên nút"))
		}
		err = cmdPress(e, os.Args[3], os.Args[4], strings.Join(os.Args[5:], " "))
	case "logout":
		err = cmdLogout(e)
	default:
		err = errors.New("lệnh lạ: " + os.Args[1])
	}
	if err != nil {
		fail(err)
	}
}
