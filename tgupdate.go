package main

// Cập nhật qua Telegram: chủ app gửi tệp gói "ghn-tele-<bản>.ghnupd" vào chat riêng với bot.
// Gói = update.json (đã ký) + ghn-tele.exe. App chỉ cài khi CHỮ KÝ đúng khoá phát hành —
// lỡ ai chiếm được tài khoản Telegram cũng không cài được exe lạ.

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
)

const (
	updatePackExt = ".ghnupd"
	tgFileMax     = 20 << 20 // Bot API chỉ cho bot tải tệp ≤ 20 MB
)

func writeUpdatePack(path string, manifest, exe []byte) error {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range []struct {
		name string
		data []byte
	}{{updateAssetJSON, manifest}, {updateAssetExe, exe}} {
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

// readUpdatePack: mở gói, kiểm chữ ký + SHA-256 + dung lượng.
func readUpdatePack(b []byte) (updateManifest, []byte, error) {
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
		case updateAssetExe:
			exe = data
		}
	}
	if mj == nil || exe == nil {
		return m, nil, errors.New("gói thiếu update.json hoặc ghn-tele.exe")
	}
	if err := json.Unmarshal(mj, &m); err != nil {
		return m, nil, errors.New("update.json hỏng")
	}
	if err := verifyManifest(m, updatePubKey); err != nil {
		return m, nil, fmt.Errorf("chữ ký KHÔNG hợp lệ — không cài (%v)", err)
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
	say := func(s string) { _ = sendTelegramAt(cfg, t, s, true) }
	if !isOwner(cfg, m.From) || chatID != cfg.TelegramPersonal {
		say("🔒 Chỉ chủ app cài bản mới, và gửi tệp trong chat RIÊNG với bot.")
		return true
	}
	if m.Document.FileSize > tgFileMax {
		say("❌ Tệp lớn hơn 20 MB — Telegram không cho bot tải. Dùng /capnhat ngay (tải từ GitHub).")
		return true
	}
	say("📦 Nhận gói <b>" + esc(m.Document.FileName) + "</b> — đang kiểm tra chữ ký và chạy thử…")
	safeGo("gói cập nhật", func() {
		b, err := tgDownload(cfg.TelegramToken, m.Document.FileID, tgFileMax)
		if err != nil {
			say("❌ Không tải được tệp: " + esc(err.Error()))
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
		txt := "✅ <b>Bản v" + esc(man.Version) + " hợp lệ</b> (chữ ký đúng, chạy thử đạt)\n"
		if n := strings.TrimSpace(man.Notes); n != "" {
			txt += esc(clip(n, 500)) + "\n"
		}
		txt += "\nCài lúc nào?"
		p := tgSendParams(chatID, 0, txt)
		p["reply_markup"] = kb(
			[]btn{{"⚡ Cài ngay", "cd:upd:now"}, {"🌙 Cài ngoài giờ (" + nextInstallText(loadCfg(), time.Now()) + ")", "cd:upd:later"}},
			[]btn{{"✖️ Huỷ", "cd:upd:cancel"}})
		if err := tgCall(cfg.TelegramToken, "sendMessage", p); err != nil {
			logf("[update] Gửi hỏi cài lỗi: %v", err)
		}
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
