package main

// Chủ app xem + sửa tin "có gì mới" gửi nhóm TRƯỚC khi cài bản mới.
// Nội dung lấy từ chính exe mới (chạy "--notes-json"), sửa xong lưu notes-override.json;
// exe mới khởi động thì dùng bản đã sửa (hoặc không báo nhóm nếu anh chọn vậy).

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type verNotes struct {
	Detail string `json:"detail"` // tin chi tiết cho chủ app (HTML)
	Team   string `json:"team"`   // tin tóm tắt cho nhóm (HTML) — "" = không báo nhóm
}

// cmdNotesJSON: "--notes-json <bản cũ>" — exe in ra tin có gì mới của chính nó (để bản cũ hỏi trước khi cài).
func cmdNotesJSON(args []string) {
	from := ""
	if len(args) > 0 {
		from = args[0]
	}
	// bản rút gọn: tin hỏi duyệt (kèm tin nhóm + nút) phải nằm gọn trong 1 tin Telegram, nếu không bản cũ gửi không được → bot im
	b, _ := json.Marshal(verNotes{Detail: updateNoticeBrief(from, version, approveDetailMax), Team: teamNotice(from, version)})
	os.Stdout.Write(b)
}

// askNotes: hỏi exe mới nội dung "có gì mới" (exe cũ hơn 2.30.1 không biết lệnh này → rỗng).
func askNotes(path string) (verNotes, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "--notes-json", version)
	detach(cmd)
	out, err := cmd.Output()
	var n verNotes
	if err != nil || json.Unmarshal(out, &n) != nil || n.Detail == "" {
		return n, false
	}
	return n, true
}

// ---------------------------------------------------------------- bản đã sửa

type noteOverride struct {
	Team   string `json:"team"`
	NoTeam bool   `json:"noTeam,omitempty"` // không báo nhóm bản này
	At     int64  `json:"at"`
}

var overrideMu sync.Mutex

func overridePath() string { return filepath.Join(exeDir, "notes-override.json") }

func loadOverrides() map[string]noteOverride {
	m := map[string]noteOverride{}
	if b, err := os.ReadFile(overridePath()); err == nil {
		_ = json.Unmarshal(b, &m)
	}
	return m
}

func setOverride(ver string, o noteOverride) {
	overrideMu.Lock()
	defer overrideMu.Unlock()
	m := loadOverrides()
	o.At = time.Now().UnixMilli()
	m[ver] = o
	for k, v := range m { // giữ 30 ngày
		if time.Since(time.UnixMilli(v.At)) > 30*24*time.Hour {
			delete(m, k)
		}
	}
	if b, err := json.Marshal(m); err == nil {
		_ = writeFileAtomic(overridePath(), b)
	}
}

func getOverride(ver string) (noteOverride, bool) {
	overrideMu.Lock()
	defer overrideMu.Unlock()
	o, ok := loadOverrides()[ver]
	return o, ok
}

// teamText: tin nhóm cuối cùng của bản ver (đã tính bản anh sửa). "" = không báo nhóm.
func teamText(ver, auto string) string {
	o, ok := getOverride(ver)
	switch {
	case !ok:
		return auto
	case o.NoTeam:
		return ""
	}
	return "🆕 <b>BOT VỪA ĐƯỢC NÂNG CẤP</b> (v" + esc(ver) + ")\n" + esc(strings.TrimSpace(o.Team))
}

// teamPreview: phần "tin sẽ gửi nhóm" trong tin hỏi duyệt.
func teamPreview(ver, auto string) string {
	t := teamText(ver, auto)
	if t == "" {
		return "📣 <b>Tin gửi nhóm:</b> <i>không báo nhóm</i>"
	}
	return "📣 <b>Tin sẽ gửi nhóm:</b>\n" + "<blockquote>" + t + "</blockquote>"
}

func approveButtons(cfg Config) map[string]interface{} {
	return kb(
		[]btn{{"⚡ Cài ngay", "cd:upd:now"}, {"🌙 Cài ngoài giờ (" + nextInstallText(cfg, time.Now()) + ")", "cd:upd:later"}},
		[]btn{{"✏️ Sửa tin gửi nhóm", "cd:key:tinmoi"}, {"🔕 Không báo nhóm", "cd:upd:noteam"}},
		[]btn{{"⏭ Bỏ qua bản này", "cd:upd:skip"}})
}

// approveText: tin hỏi duyệt (gửi lại sau khi sửa để anh xem bản cuối).
func approveText(ver, notes string, n verNotes, hasN bool) string {
	msg := "⬆️ <b>CÓ BẢN MỚI v" + esc(ver) + "</b> — chờ anh duyệt\n(đang chạy v" + version + ")\n"
	if hasN {
		msg += "\n" + n.Detail + "\n\n" + teamPreview(ver, n.Team) + "\n"
	} else if s := strings.TrimSpace(notes); s != "" {
		msg += "\n" + esc(truncate(s, 1500)) + "\n"
		if _, ok := getOverride(ver); ok {
			msg += "\n" + teamPreview(ver, "") + "\n"
		}
	}
	return msg + "\n✅ Đã tải và chạy thử đạt. <b>Chưa duyệt thì không cài.</b>"
}

// sendApprove: gửi (lại) tin hỏi duyệt cho chủ app.
func sendApprove(cfg Config) {
	upd.mu.Lock()
	ver, notes, n, hasN := upd.prepVer, upd.prepNotesRaw, upd.prepNotes, upd.hasPrepNotes
	upd.mu.Unlock()
	if ver == "" {
		return
	}
	t, ok := cfg.techTarget()
	if !ok {
		logf("[update] Không có chat riêng của chủ app để hỏi duyệt v%s", ver)
		return
	}
	text := approveText(ver, notes, n, hasN)
	p := tgSendParams(t.chat, t.thread, text)
	p["reply_markup"] = approveButtons(cfg)
	err := tgCall(cfg.TelegramToken, "sendMessage", p)
	if err == nil {
		return
	}
	logf("[update] Gửi hỏi duyệt lỗi: %v → gửi bản rút gọn", err)
	// dự phòng: bỏ định dạng, rút gọn — vẫn có nút duyệt, không bao giờ im lặng
	short := "⬆️ CÓ BẢN MỚI v" + ver + " — chờ anh duyệt (đang chạy v" + version + ")\n\n" +
		truncate(htmlToPlain(text), 3000) + "\n\n(Tin rút gọn vì bản đầy đủ lỗi định dạng: " + clip(err.Error(), 120) + ")"
	p2 := map[string]interface{}{"chat_id": t.chat, "text": short, "reply_markup": approveButtons(cfg)}
	if t.thread > 0 {
		p2["message_thread_id"] = t.thread
	}
	err2 := tgCall(cfg.TelegramToken, "sendMessage", p2)
	if err2 == nil {
		return
	}
	logf("[update] Gửi hỏi duyệt rút gọn cũng lỗi: %v → gửi bản tối giản", err2)
	for _, p3 := range approveLastResort(cfg, t, ver, err2) { // có nút trước, không nút sau — được cái nào thì dừng
		if err3 := tgCall(cfg.TelegramToken, "sendMessage", p3); err3 == nil {
			return
		} else {
			logf("[update] Gửi hỏi duyệt tối giản lỗi: %v", err3)
		}
	}
}

// approveLastResort: 2 tin tối giản (chữ trơn) để hỏi duyệt khi mọi bản đầy đủ đều gửi lỗi:
// (1) vài dòng + nút; (2) không nút, chỉ dẫn gõ lệnh. Bot không bao giờ được im sau khi nhận gói.
func approveLastResort(cfg Config, t chatTarget, ver string, cause error) []map[string]interface{} {
	why := ""
	if cause != nil {
		why = "\n(Tin đầy đủ gửi lỗi: " + clip(cause.Error(), 120) + ")"
	}
	base := func(text string) map[string]interface{} {
		p := map[string]interface{}{"chat_id": t.chat, "text": text}
		if t.thread > 0 {
			p["message_thread_id"] = t.thread
		}
		return p
	}
	withBtn := base("⬆️ CÓ BẢN MỚI v" + ver + " (đang chạy v" + version + "). Đã tải và chạy thử đạt — chưa duyệt thì không cài." + why)
	withBtn["reply_markup"] = approveButtons(cfg)
	noBtn := base("⬆️ CÓ BẢN MỚI v" + ver + " (đang chạy v" + version + "). Đã tải và chạy thử đạt.\nGõ /capnhat ngay để cài, hoặc /capnhat để xem." + why)
	return []map[string]interface{}{withBtn, noBtn}
}
