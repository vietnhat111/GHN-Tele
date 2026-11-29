package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTeamOverride(t *testing.T) {
	old := exeDir
	exeDir = t.TempDir()
	defer func() { exeDir = old }()
	auto := "🆕 <b>BOT VỪA ĐƯỢC NÂNG CẤP</b> (v9.0.0)\n• tự động"
	if teamText("9.0.0", auto) != auto {
		t.Fatal("chưa sửa → dùng nội dung tự động")
	}
	setOverride("9.0.0", noteOverride{Team: "• Bot báo gọn hơn\n• Có xe tăng cường"})
	if got := teamText("9.0.0", auto); !strings.Contains(got, "BOT VỪA ĐƯỢC NÂNG CẤP</b> (v9.0.0)\n• Bot báo gọn hơn") || strings.Contains(got, "tự động") {
		t.Errorf("dùng bản anh sửa: %q", got)
	}
	setOverride("9.0.0", noteOverride{NoTeam: true})
	if teamText("9.0.0", auto) != "" {
		t.Error("chọn không báo nhóm")
	}
	if !strings.Contains(teamPreview("9.0.0", auto), "không báo nhóm") {
		t.Error("xem trước ghi rõ không báo nhóm")
	}
}

func TestEditTeamNotesFlow(t *testing.T) {
	f, cfg := setupAI(t)
	owner := &tgUser{ID: json.RawMessage(`42`), FirstName: "Nhật"}
	priv := tgChat{ID: json.RawMessage(`42`), Type: "private"}
	now := time.Now()
	upd.mu.Lock()
	upd.prepared, upd.prepVer, upd.hasPrepNotes = "/tmp/x", "9.1.0", true
	upd.prepNotes = verNotes{Detail: "🆕 <b>ĐÃ LÊN BẢN v9.1.0</b>", Team: "🆕 <b>BOT VỪA ĐƯỢC NÂNG CẤP</b> (v9.1.0)\n• gốc"}
	upd.mu.Unlock()
	defer func() {
		upd.mu.Lock()
		upd.prepared, upd.prepVer, upd.hasPrepNotes = "", "", false
		upd.mu.Unlock()
	}()
	_ = startPending(cfg, &tgCallback{From: owner, Message: &tgIncoming{Chat: priv}}, "tinmoi", now)
	handleMessage(cfg, &tgIncoming{MessageID: 5, Text: "Bot báo gọn hơn\nCó thêm xe tăng cường", Chat: priv, From: owner, Date: now.Unix()}, now)
	waitFor(t, f, func() bool { return strings.Contains(strings.Join(f.sent, "\n"), "chờ anh duyệt") })
	all := strings.Join(f.sent, "\n")
	if !strings.Contains(all, "• Bot báo gọn hơn\n• Có thêm xe tăng cường") || strings.Contains(all, "• gốc") {
		t.Errorf("tin hỏi duyệt phải hiện bản đã sửa:\n%s", all)
	}
	if o, ok := getOverride("9.1.0"); !ok || !strings.Contains(o.Team, "xe tăng cường") {
		t.Error("lưu bản sửa cho exe mới dùng")
	}
}

// exe mới trả lời --notes-json đúng nội dung của chính nó
func TestNotesJSONFromNewExe(t *testing.T) {
	if testing.Short() {
		t.Skip()
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "ghn-tele")
	if out, err := exec.Command("go", "build", "-ldflags", "-X main.version=2.30.1", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v %s", err, out)
	}
	oldV := version
	version = "2.30.0"
	defer func() { version = oldV }()
	n, ok := askNotes(bin)
	if !ok || !strings.Contains(n.Detail, "ĐÃ LÊN BẢN v2.30.1") {
		t.Fatalf("hỏi exe mới: %v %+v", ok, n)
	}
	_ = os.Remove(bin)
}
