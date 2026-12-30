package main

// Sao lưu / khôi phục qua Telegram.
// /saoluu (chat riêng chủ app) → bot gửi tệp .ghnbak khoá bằng PIN (AES-256-GCM, khoá tạo từ PIN bằng PBKDF2).
// Khôi phục: chuyển tiếp tệp .ghnbak cho bot → gõ PIN → cài đặt, key AI, PIN, lịch sử xe tăng cường, sổ tay trở lại.
// Không chứa phiên đăng nhập GHN (máy mới đăng nhập lại 1 lần).
// Tự sao lưu: chỉ khi CHƯA có bản sao lưu nào.

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	backupExt  = ".ghnbak"
	backupIter = 200000
	backupApp  = "ghn-tele-backup"
)

// pbkdf2SHA256: PBKDF2-HMAC-SHA256 (RFC 8018) — viết tay vì go.mod còn 1.22.
func pbkdf2SHA256(pass, salt []byte, iter, keyLen int) []byte {
	prf := hmac.New(sha256.New, pass)
	var out []byte
	for block := uint32(1); len(out) < keyLen; block++ {
		prf.Reset()
		prf.Write(salt)
		var b [4]byte
		binary.BigEndian.PutUint32(b[:], block)
		prf.Write(b[:])
		u := prf.Sum(nil)
		t := append([]byte(nil), u...)
		for i := 1; i < iter; i++ {
			prf.Reset()
			prf.Write(u)
			u = prf.Sum(u[:0])
			for j := range t {
				t[j] ^= u[j]
			}
		}
		out = append(out, t...)
	}
	return out[:keyLen]
}

type backupFile struct {
	App   string `json:"app"`
	V     int    `json:"v"`
	Iter  int    `json:"iter"`
	Salt  string `json:"salt"`
	Nonce string `json:"nonce"`
	Data  string `json:"data"`
}

type backupBundle struct {
	Ver   string            `json:"ver"`
	At    int64             `json:"at"`
	Cfg   Config            `json:"cfg"`
	Keys  map[string]string `json:"keys"`  // key AI dạng chữ (chỉ nằm trong tệp đã mã hoá)
	Files map[string]string `json:"files"` // tangcuong.json, sotay.json
}

var backupFiles = []string{"tangcuong.json", "sotay.json", "tengoi.json", "ngay.json", "cahist.json", "tudien.json", "truc.json", "nhip.json", "maubinh.json", "soin.json", "soinkho.json", "xelog.json", "vap.json", "viec.json", "khoten.json", "xemso.json"}

func backupKeyFields(c *Config) map[string]*string {
	return map[string]*string{"gemini": &c.GeminiKey, "groq": &c.GroqKey, "claude": &c.ClaudeKey, "tavily": &c.TavilyKey}
}

// makeBundle: ảnh chụp cấu hình + dữ liệu, key AI mở ra dạng chữ, bỏ phiên GHN.
func makeBundle(cfg Config, now time.Time) backupBundle {
	c := cfg
	c.Session, c.BackupSalt, c.BackupKey = "", "", ""
	keys := map[string]string{}
	for name, p := range backupKeyFields(&c) {
		if k, err := openSecret(*p); err == nil && k != "" {
			keys[name] = k
		}
		*p = ""
	}
	files := map[string]string{}
	for _, f := range backupFiles {
		if b, err := os.ReadFile(filepath.Join(exeDir, f)); err == nil && len(b) > 0 {
			files[f] = string(b)
		}
	}
	return backupBundle{Ver: version, At: now.UnixMilli(), Cfg: c, Keys: keys, Files: files}
}

func sealWithKey(plain, key, salt []byte) ([]byte, error) {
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
	enc := g.Seal(nil, nonce, plain, []byte(backupApp))
	b64 := base64.StdEncoding.EncodeToString
	return json.MarshalIndent(backupFile{App: backupApp, V: 1, Iter: backupIter, Salt: b64(salt), Nonce: b64(nonce), Data: b64(enc)}, "", " ")
}

func newBackupKey(pin string) (key, salt []byte) {
	salt = make([]byte, 16)
	_, _ = rand.Read(salt)
	return pbkdf2SHA256([]byte(strings.TrimSpace(pin)), salt, backupIter, 32), salt
}

// openBackup: giải mã tệp .ghnbak bằng PIN.
func openBackup(file []byte, pin string) (backupBundle, error) {
	var bf backupFile
	var bb backupBundle
	if json.Unmarshal(file, &bf) != nil || bf.App != backupApp {
		return bb, errors.New("không phải tệp sao lưu của ghn-tele")
	}
	if bf.Iter < 1000 || bf.Iter > 5000000 {
		return bb, errors.New("tệp sao lưu hỏng")
	}
	salt, e1 := base64.StdEncoding.DecodeString(bf.Salt)
	nonce, e2 := base64.StdEncoding.DecodeString(bf.Nonce)
	data, e3 := base64.StdEncoding.DecodeString(bf.Data)
	if e1 != nil || e2 != nil || e3 != nil {
		return bb, errors.New("tệp sao lưu hỏng")
	}
	key := pbkdf2SHA256([]byte(strings.TrimSpace(pin)), salt, bf.Iter, 32)
	blk, _ := aes.NewCipher(key)
	g, _ := cipher.NewGCM(blk)
	if len(nonce) != g.NonceSize() {
		return bb, errors.New("tệp sao lưu hỏng")
	}
	plain, err := g.Open(nil, nonce, data, []byte(backupApp))
	if err != nil {
		return bb, errors.New("sai PIN (hoặc tệp bị sửa)")
	}
	if json.Unmarshal(plain, &bb) != nil {
		return bb, errors.New("tệp sao lưu hỏng")
	}
	return bb, nil
}

// rememberBackupKey: biết PIN (vừa đặt / vừa gõ đúng) → lưu khoá sao lưu (DPAPI) để tự sao lưu sau này.
func rememberBackupKey(c *Config, pin string) {
	key, salt := newBackupKey(pin)
	sealed, err := sealSecret(hex.EncodeToString(key))
	if err != nil {
		return
	}
	c.BackupSalt, c.BackupKey = base64.StdEncoding.EncodeToString(salt), sealed
}

// storedBackupKey: khoá sao lưu có sẵn (đã nhớ, hoặc PIN còn mặc định 1234).
func storedBackupKey(c *Config) (key, salt []byte, ok bool) {
	if c.BackupKey != "" {
		if h, err := openSecret(c.BackupKey); err == nil {
			k, e1 := hex.DecodeString(h)
			s, e2 := base64.StdEncoding.DecodeString(c.BackupSalt)
			if e1 == nil && e2 == nil && len(k) == 32 && len(s) > 0 && pinKeyMatches(*c) {
				return k, s, true
			}
		}
	}
	if c.PinHash == "" {
		k, s := newBackupKey(defaultPIN)
		return k, s, true
	}
	return nil, nil, false
}

// pinKeyMatches: khoá đã nhớ thuộc PIN hiện tại? (đổi PIN mà chưa nhớ lại khoá → không dùng khoá cũ)
func pinKeyMatches(c Config) bool { return c.BackupPin == "" || c.BackupPin == c.PinHash }

// buildBackup: tạo tệp sao lưu với khoá cho sẵn.
func buildBackup(cfg Config, key, salt []byte, now time.Time) ([]byte, error) {
	plain, err := json.Marshal(makeBundle(cfg, now))
	if err != nil {
		return nil, err
	}
	return sealWithKey(plain, key, salt)
}

func backupName(now time.Time) string {
	return "ghn-tele-saoluu-" + now.Format("2006-01-02-1504") + backupExt
}

// ---- trạng thái: đã có bản sao lưu chưa ----

type backupState struct {
	LastAt    int64  `json:"lastAt"`
	RemindDay string `json:"remindDay,omitempty"`
}

func backupStatePath() string { return filepath.Join(exeDir, "saoluu.json") }

func loadBackupState() backupState {
	var st backupState
	if b, err := os.ReadFile(backupStatePath()); err == nil {
		_ = json.Unmarshal(b, &st)
	}
	return st
}

func saveBackupState(st backupState) {
	b, _ := json.Marshal(st)
	_ = writeFileAtomic(backupStatePath(), b)
}

// ---- gửi tệp ----

var tgSendDoc = func(token, chat, name string, data []byte, caption string) error {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	_ = w.WriteField("chat_id", chat)
	_ = w.WriteField("caption", caption)
	_ = w.WriteField("parse_mode", "HTML")
	fw, _ := w.CreateFormFile("document", name)
	_, _ = fw.Write(data)
	_ = w.Close()
	req, _ := http.NewRequest("POST", tgBase+"/bot"+token+"/sendDocument", &buf)
	req.Header.Set("Content-Type", w.FormDataContentType())
	resp, err := (&http.Client{Timeout: 60 * time.Second}).Do(req)
	if err != nil {
		err = hideErr(err)
		return err
	}
	defer resp.Body.Close()
	var r struct {
		Ok          bool   `json:"ok"`
		Description string `json:"description"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&r)
	if !r.Ok {
		return fmt.Errorf("Telegram: %s (http %d)", r.Description, resp.StatusCode)
	}
	return nil
}

// sendBackup: tạo + gửi tệp vào chat riêng chủ app.
func sendBackup(cfg Config, key, salt []byte, now time.Time, auto bool) error {
	data, err := buildBackup(cfg, key, salt, now)
	if err != nil {
		return err
	}
	b := makeBundle(cfg, now)
	cap := "💾 <b>Bản sao lưu ghn-tele</b> (v" + version + ", " + now.Format("15:04 02/01") + ")\n" +
		backupContents(b) + "\n🔒 Khoá bằng PIN dừng app. Không có phiên đăng nhập GHN.\n" +
		"Khôi phục: chuyển tiếp tệp này cho bot rồi gõ PIN."
	if auto {
		cap = "💾 <b>Tự sao lưu lần đầu</b> — app chưa có bản sao lưu nào.\n" + strings.TrimPrefix(cap, "💾 <b>Bản sao lưu ghn-tele</b> ")
	}
	if err := tgSendDoc(cfg.TelegramToken, cfg.TelegramPersonal, backupName(now), data, cap); err != nil {
		return err
	}
	st := loadBackupState()
	st.LastAt = now.UnixMilli()
	saveBackupState(st)
	logf("[saoluu] Đã gửi bản sao lưu (%d byte, tự động=%v)", len(data), auto)
	return nil
}

func backupContents(b backupBundle) string {
	grp := "chưa có nhóm"
	if b.Cfg.TelegramChat != "" {
		grp = "nhóm báo"
	}
	days := 0
	if s, ok := b.Files["tangcuong.json"]; ok {
		var h surgeData
		if json.Unmarshal([]byte(s), &h) == nil {
			days = len(h.Days)
		}
	}
	notes := 0
	if s, ok := b.Files["sotay.json"]; ok {
		var n []note
		if json.Unmarshal([]byte(s), &n) == nil {
			notes = len(n)
		}
	}
	return fmt.Sprintf("Gồm: kho %s · %s · %d key AI · PIN · cài đặt · %d ngày lịch sử xe tăng cường · %d ghi chú /nho",
		esc(b.Cfg.LocationID), grp, len(b.Keys), days, notes)
}

// autoBackup: gọi mỗi vòng quét. Chỉ làm khi CHƯA có bản sao lưu nào.
func autoBackup(cfg Config, now time.Time) {
	if cfg.TelegramPersonal == "" || cfg.TelegramToken == "" {
		return
	}
	st := loadBackupState()
	if st.LastAt != 0 {
		return
	}
	if key, salt, ok := storedBackupKey(&cfg); ok {
		if err := sendBackup(cfg, key, salt, now, true); err != nil {
			logf("[saoluu] Tự sao lưu lỗi: %v", err)
		}
		return
	}
	day := now.Format("2006-01-02")
	if st.RemindDay == day {
		return
	}
	st.RemindDay = day
	saveBackupState(st)
	_ = sendKind(cfg, "kythuat", "💾 <b>Chưa có bản sao lưu nào</b>\nGõ /saoluu trong chat riêng, nhập PIN — bot gửi tệp sao lưu. "+
		"Máy kho hỏng thì cài máy mới, chuyển tiếp tệp đó cho bot là chạy lại như cũ.")
}

// ---- lệnh /saoluu và khôi phục ----

// cmdBackup: /saoluu — cần PIN (gõ ở tin tiếp theo, tin bị xoá ngay).
func cmdBackup(cfg Config, m *tgIncoming, now time.Time) string {
	chatID := rawIDString(m.Chat.ID)
	if !isOwner(cfg, m.From) || chatID != cfg.TelegramPersonal {
		return "🔒 Chỉ chủ app sao lưu được, và gõ /saoluu trong chat RIÊNG với bot."
	}
	setPending(rawIDString(m.From.ID), pendingIn{What: "saoluu", Until: now.Add(5 * time.Minute), Chat: chatID})
	return pendPrompt["saoluu"]
}

// doBackupWithPIN: bước 2 của /saoluu.
func doBackupWithPIN(cfg Config, pin string, now time.Time) string {
	st := loadPinState()
	ok, locked, nst := pinAttempt(cfg, st, pin, now)
	savePinState(nst)
	if !ok {
		if locked {
			return fmt.Sprintf("❌ Sai PIN %d lần — khoá %d phút.", pinMaxFails, int(pinLockFor.Minutes()))
		}
		return "❌ Sai PIN — chưa sao lưu. Gõ /saoluu để thử lại."
	}
	c := loadCfg()
	cBase := cloneCfg(c)
	rememberBackupKey(&c, pin)
	c.BackupPin = c.PinHash
	_ = saveCfgEdit(cBase, c)
	key, salt, _ := storedBackupKey(&c)
	if err := sendBackup(c, key, salt, now, false); err != nil {
		return "❌ Không gửi được tệp sao lưu: " + esc(err.Error())
	}
	return ""
}

var restoreWait = map[string][]byte{} // uid → tệp chờ PIN (giữ trong RAM, tối đa 5 phút)

// handleBackupFile: chủ app gửi tệp .ghnbak → hỏi PIN để khôi phục.
func handleBackupFile(cfg Config, m *tgIncoming, now time.Time) bool {
	if m.Document == nil || !strings.HasSuffix(strings.ToLower(m.Document.FileName), backupExt) {
		return false
	}
	chatID := rawIDString(m.Chat.ID)
	t := chatTarget{chat: chatID, thread: m.MessageThreadID}
	say := func(s string) { _ = sendTelegramAt(cfg, t, s, true) }
	if !isOwner(cfg, m.From) || chatID != cfg.TelegramPersonal {
		say("🔒 Chỉ chủ app khôi phục được, và gửi tệp trong chat RIÊNG với bot.")
		return true
	}
	b, err := tgDownloadRetry(cfg.TelegramToken, m.Document.FileID, 5<<20, nil)
	if err != nil {
		say("❌ Không tải được tệp: " + esc(friendlyNetErr(err)) + ". Anh gửi lại giúp em nha.")
		return true
	}
	uid := rawIDString(m.From.ID)
	pendMu.Lock()
	restoreWait[uid] = b
	pendMu.Unlock()
	setPending(uid, pendingIn{What: "khoiphuc", Until: now.Add(5 * time.Minute), Chat: chatID})
	say(pendPrompt["khoiphuc"])
	return true
}

func takeRestoreFile(uid string) []byte {
	pendMu.Lock()
	defer pendMu.Unlock()
	b := restoreWait[uid]
	delete(restoreWait, uid)
	return b
}

// restoreWithPIN: bước 2 khôi phục.
func restoreWithPIN(uid, pin string, now time.Time) string {
	file := takeRestoreFile(uid)
	if file == nil {
		return "ℹ️ Hết thời gian chờ — gửi lại tệp sao lưu."
	}
	b, err := openBackup(file, pin)
	if err != nil {
		return "❌ " + esc(err.Error()) + ". Gửi lại tệp để thử lại."
	}
	return applyBundle(b, pin, now)
}

// applyBundle: ghi lại cấu hình + dữ liệu. Giữ phiên GHN, token bot, chat chủ app đang dùng trên máy này.
func applyBundle(b backupBundle, pin string, now time.Time) string {
	cur := loadCfg()
	n := b.Cfg
	n.Session = cur.Session
	if cur.TelegramToken != "" {
		n.TelegramToken = cur.TelegramToken
	}
	if cur.TelegramPersonal != "" {
		n.TelegramPersonal = cur.TelegramPersonal
	}
	nk := 0
	for name, p := range backupKeyFields(&n) {
		*p = ""
		if k := b.Keys[name]; k != "" {
			if s, err := sealSecret(k); err == nil {
				*p = s
				nk++
			}
		}
	}
	n.PinHash = hashPIN(pin)
	rememberBackupKey(&n, pin)
	n.BackupPin = n.PinHash
	if err := saveCfg(n); err != nil {
		return "❌ Không ghi được cấu hình: " + esc(err.Error())
	}
	for f, s := range b.Files {
		ok := false
		for _, allow := range backupFiles {
			ok = ok || f == allow
		}
		if ok {
			_ = writeFileAtomic(filepath.Join(exeDir, f), []byte(s))
		}
	}
	st := loadBackupState()
	if st.LastAt == 0 {
		st.LastAt = now.UnixMilli() // đã có bản sao lưu (chính tệp vừa dùng) → khỏi tự sao lưu
		saveBackupState(st)
	}
	logf("[saoluu] Đã khôi phục từ bản %s (v%s)", time.UnixMilli(b.At).Format("02/01 15:04"), b.Ver)
	msg := "✅ <b>Đã khôi phục</b> bản sao lưu lúc " + time.UnixMilli(b.At).Format("15:04 02/01/2006") + " (v" + esc(b.Ver) + ")\n" +
		backupContents(b) + "\nPIN dừng app = PIN vừa gõ."
	if n.Session == "" {
		msg += "\n⚠️ Máy này chưa đăng nhập GHN — mở app trên máy kho, chọn đăng nhập lại để bắt đầu theo dõi."
	}
	return msg
}
