package main

// Cập nhật qua Telegram: chủ app gửi tệp gói "ghn-tele-<bản>.ghnupd" vào chat riêng với bot.
// Gói = update.json (đã ký) + ghn-tele.exe. App chỉ cài khi CHỮ KÝ đúng khoá phát hành —
// lỡ ai chiếm được tài khoản Telegram cũng không cài được exe lạ.

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	updatePackExt = ".ghnupd"
	tgFileMax     = 20 << 20 // Bot API chỉ cho bot tải tệp ≤ 20 MB
)

func writeUpdatePack(path string, manifest, exe []byte) error {
	return writePack(path, manifest, updateAssetExe, exe)
}

func writePack(path string, manifest []byte, exeName string, exe []byte) error {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range []struct {
		name string
		data []byte
	}{{updateAssetJSON, manifest}, {exeName, exe}} {
		w, err := zw.Create(f.name)
		if err != nil {
			return err
		}
		if _, err := w.Write(f.data); err != nil {
			return err
		}
	}
	if err := zw.Close(); err != nil {
		return err
	}
	return os.WriteFile(path, buf.Bytes(), 0644)
}

// readUpdatePack: mở gói cập nhật app chính, kiểm chữ ký + SHA-256 + dung lượng.
func readUpdatePack(b []byte) (updateManifest, []byte, error) {
	m, exe, err := readPack(b, updateAssetExe)
	if err == nil && m.URL == ckManifestURL {
		return m, nil, errors.New("đây là gói chương trình check-in, không phải bản cập nhật app")
	}
	return m, exe, err
}

// readPack: mở gói (update.json đã ký + 1 tệp exe tên exeName), kiểm chữ ký + SHA-256 + dung lượng.
func readPack(b []byte, exeName string) (updateManifest, []byte, error) {
	var m updateManifest
	zr, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return m, nil, errors.New("không phải gói cập nhật hợp lệ")
	}
	var mj, exe []byte
	for _, f := range zr.File {
		if f.UncompressedSize64 > updateMaxExe {
			return m, nil, errors.New("gói quá lớn")
		}
		rc, err := f.Open()
		if err != nil {
			return m, nil, err
		}
		data, err := io.ReadAll(io.LimitReader(rc, updateMaxExe+1))
		rc.Close()
		if err != nil {
			return m, nil, err
		}
		switch f.Name {
		case updateAssetJSON:
			mj = data
		case exeName:
			exe = data
		}
	}
	if mj == nil || exe == nil {
		return m, nil, errors.New("gói thiếu update.json hoặc " + exeName)
	}
	if err := json.Unmarshal(mj, &m); err != nil {
		return m, nil, errors.New("update.json hỏng")
	}
	if err := verifyManifest(m, updatePubKey); err != nil {
		return m, nil, fmt.Errorf("chữ ký KHÔNG hợp lệ — không cài (%v)", err)
	}
	if sum := sha256.Sum256(exe); int64(len(exe)) != m.Size || hex.EncodeToString(sum[:]) != strings.ToLower(m.SHA256) {
		return m, nil, errors.New("tệp trong gói không khớp chữ ký — không cài")
	}
	return m, exe, nil
}

// handleUpdateFile: chủ app gửi tệp .ghnupd. true = đã xử lý tin này.
func handleUpdateFile(cfg Config, m *tgIncoming, now time.Time) bool {
	if m.Document == nil || !strings.HasSuffix(strings.ToLower(m.Document.FileName), updatePackExt) {
		return false
	}
	chatID := rawIDString(m.Chat.ID)
	t := chatTarget{chat: chatID, thread: m.MessageThreadID}
	say := func(s string) { // gửi lỗi định dạng thì gửi lại chữ trơn — không được im
		if err := sendTelegramAt(cfg, t, s, true); err != nil {
			logf("[update] Gửi tin về gói cập nhật lỗi: %v → gửi chữ trơn", err)
			_ = tgCall(cfg.TelegramToken, "sendMessage", map[string]interface{}{"chat_id": t.chat, "text": truncate(htmlToPlain(s), 3500)})
		}
	}
	if !isOwner(cfg, m.From) || chatID != cfg.TelegramPersonal {
		say("🔒 Chỉ chủ app cài bản mới, và gửi tệp trong chat RIÊNG với bot.")
		return true
	}
	if m.Document.FileSize > tgFileMax {
		say("❌ Tệp lớn hơn 20 MB — Telegram không cho bot tải. Dùng /capnhat ngay (tải từ GitHub).")
		return true
	}
	say("📦 Nhận gói <b>" + esc(m.Document.FileName) + "</b> — đang kiểm tra chữ ký và chạy thử (tối đa 2 phút)…")
	safeGo("gói cập nhật", func() {
		defer func() { // lỗi lạ giữa chừng → báo, không im
			if r := recover(); r != nil {
				logf("[update] LỖI LẠ khi xử lý gói Telegram: %v", r)
				say("❌ Xử lý gói bị lỗi lạ: " + esc(clip(fmt.Sprint(r), 200)) + "\nBản đang chạy vẫn bình thường. Anh gửi lại tệp giúp em, hoặc chụp tin này gửi người viết app.")
			}
		}()
		b, err := tgDownloadRetry(cfg.TelegramToken, m.Document.FileID, tgFileMax, func(try int, err error) {
			say(fmt.Sprintf("🔁 Tải tệp chưa được (%s) — em thử lại lần %d/%d…", esc(friendlyNetErr(err)), try, tgPackTries))
		})
		if err != nil {
			say("❌ Không tải được tệp sau " + strconv.Itoa(tgPackTries) + " lần thử: " + esc(friendlyNetErr(err)) +
				".\nBản đang chạy vẫn bình thường — anh gửi lại tệp lúc mạng ổn hơn nha.")
			return
		}
		man, exe, err := readUpdatePack(b)
		if err != nil {
			logf("[update] Gói Telegram bị từ chối: %v", err)
			say("❌ " + esc(err.Error()))
			return
		}
		if !isNewer(man.Version, version) {
			say(fmt.Sprintf("ℹ️ Gói là v%s, máy kho đang chạy v%s — không cần cài.", esc(man.Version), version))
			return
		}
		path, err := prepareFromBytes(man, exe)
		if err != nil {
			say("❌ Bản v" + esc(man.Version) + " không qua kiểm tra: " + esc(clip(err.Error(), 200)) + "\nBản đang chạy vẫn bình thường.")
			return
		}
		upd.mu.Lock()
		upd.prepared, upd.prepVer, upd.force, upd.manual = path, man.Version, false, false
		upd.mu.Unlock()
		st := loadUpdateState()
		if st.skipped(man.Version) { // chủ app tự gửi → bỏ khỏi danh sách "bỏ qua"
			var keep []string
			for _, v := range st.Skip {
				if v != man.Version {
					keep = append(keep, v)
				}
			}
			st.Skip = keep
			saveUpdateState(st)
		}
		logf("[update] Gói Telegram v%s hợp lệ, chờ cài", man.Version)
		sendApprove(loadCfg())
	})
	return true
}

// updateButton: bấm nút sau khi gửi gói.
func updateButton(action string) string {
	upd.mu.Lock()
	defer upd.mu.Unlock()
	if upd.prepared == "" {
		return "Không có bản nào đang chờ cài"
	}
	switch action {
	case "now":
		upd.force, upd.manual = true, true
		wakeWatch()
		return "⚡ Đang cài v" + upd.prepVer + " — app tự khởi động lại, xong sẽ báo"
	case "later":
		upd.force, upd.manual = false, true
		return "🌙 Sẽ cài v" + upd.prepVer + " ngoài giờ theo dõi"
	case "noteam":
		setOverride(upd.prepVer, noteOverride{NoTeam: true})
		return "🔕 Bản v" + upd.prepVer + " sẽ không báo nhóm — vẫn chờ anh bấm cài"
	case "skip":
		v := upd.prepVer
		_ = os.Remove(upd.prepared)
		upd.prepared, upd.prepVer, upd.force, upd.manual = "", "", false, false
		st := loadUpdateState()
		if !st.skipped(v) {
			st.Skip = append(st.Skip, v)
			saveUpdateState(st)
		}
		return "⏭ Bỏ qua bản v" + v + " — sẽ không hỏi lại bản này (bản sau vẫn báo)"
	case "cancel":
		_ = os.Remove(upd.prepared)
		v := upd.prepVer
		upd.prepared, upd.prepVer, upd.force, upd.manual = "", "", false, false
		return "✖️ Đã huỷ bản v" + v
	}
	return ""
}
