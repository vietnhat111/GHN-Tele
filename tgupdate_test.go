package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func makePack(t *testing.T, priv ed25519.PrivateKey, ver string, exe []byte) []byte {
	sum := sha256.Sum256(exe)
	m := updateManifest{Version: ver, URL: "https://github.com/x/y/releases/download/v" + ver + "/ghn-tele.exe",
		Size: int64(len(exe)), SHA256: hex.EncodeToString(sum[:]), Notes: "thử"}
	m.Sig = base64.StdEncoding.EncodeToString(ed25519.Sign(priv, m.payload()))
	mj, _ := json.Marshal(m)
	p := filepath.Join(t.TempDir(), "p"+updatePackExt)
	if err := writeUpdatePack(p, mj, exe); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	return b
}

func TestUpdatePackSignature(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	_, other, _ := ed25519.GenerateKey(rand.Reader)
	old := updatePubKey
	updatePubKey = base64.StdEncoding.EncodeToString(pub)
	defer func() { updatePubKey = old }()

	exe := []byte("MZ fake exe")
	m, got, err := readUpdatePack(makePack(t, priv, "9.1.0", exe))
	if err != nil || m.Version != "9.1.0" || string(got) != string(exe) {
		t.Fatalf("gói hợp lệ phải mở được: %v", err)
	}
	if _, _, err := readUpdatePack(makePack(t, other, "9.1.0", exe)); err == nil || !strings.Contains(err.Error(), "chữ ký") {
		t.Fatalf("gói ký bằng khoá lạ phải bị từ chối: %v", err)
	}
	if _, _, err := readUpdatePack([]byte("not a zip")); err == nil {
		t.Fatal("tệp rác phải bị từ chối")
	}
	// exe bị tráo sau khi ký → SHA sai khi chuẩn bị
	if _, err := prepareFromBytes(m, []byte("MZ evil exe")); err == nil {
		t.Fatal("exe bị tráo phải bị từ chối")
	}
}

func TestUpdateFileOnlyOwnerPrivate(t *testing.T) {
	f, cfg := setupAI(t)
	grp := tgChat{ID: json.RawMessage(`-100`), Type: "supergroup"}
	owner := &tgUser{ID: json.RawMessage(`42`), FirstName: "Nhật"}
	other := &tgUser{ID: json.RawMessage(`7`), FirstName: "Khách"}
	doc := &tgDoc{FileID: "f", FileName: "ghn-tele-9.9.9.ghnupd", FileSize: 1000}
	now := time.Now()
	for _, m := range []*tgIncoming{
		{Document: doc, Chat: grp, From: owner, Date: now.Unix()},
		{Document: doc, Chat: tgChat{ID: json.RawMessage(`7`), Type: "private"}, From: other, Date: now.Unix()},
	} {
		if !handleUpdateFile(cfg, m, now) {
			t.Fatal("tệp .ghnupd phải được xử lý (từ chối)")
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.sent) != 2 || !strings.Contains(f.sent[0], "Chỉ chủ app") {
		t.Errorf("phải từ chối: %v", f.sent)
	}
	if handleUpdateFile(cfg, &tgIncoming{Document: &tgDoc{FileName: "anh.jpg"}, Chat: grp, From: owner}, now) {
		t.Error("tệp khác không phải gói cập nhật")
	}
}

func TestUpdateButtons(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "x.exe")
	_ = os.WriteFile(p, []byte("x"), 0600)
	upd.mu.Lock()
	upd.prepared, upd.prepVer = p, "9.9.9"
	upd.mu.Unlock()
	if r := updateButton("later"); !strings.Contains(r, "ngoài giờ") {
		t.Error(r)
	}
	cfg := Config{AutoUpdate: boolPtr(false), WatchFrom: "05:00", WatchTo: "21:00"}
	night := time.Date(2026, 11, 28, 23, 0, 0, 0, time.Local)
	if _, _, ok := upd.takePrepared(cfg, time.Date(2026, 11, 28, 10, 0, 0, 0, time.Local)); ok {
		t.Error("cài ngoài giờ: giữa giờ làm không cài")
	}
	if _, v, ok := upd.takePrepared(cfg, night); !ok || v != "9.9.9" {
		t.Error("chủ app đã chọn cài → ngoài giờ vẫn cài dù tắt tự cập nhật")
	}
	upd.mu.Lock()
	upd.prepared, upd.prepVer = p, "9.9.9"
	upd.mu.Unlock()
	if r := updateButton("cancel"); !strings.Contains(r, "huỷ") || fileExists(p) {
		t.Error("huỷ phải xoá bản chờ")
	}
	if r := updateButton("now"); !strings.Contains(r, "Không có") {
		t.Error(r)
	}
}

func TestUpdateNeedsApproval(t *testing.T) {
	old := exeDir
	exeDir = t.TempDir()
	defer func() { exeDir = old }()
	p := filepath.Join(exeDir, "x.exe")
	_ = os.WriteFile(p, []byte("x"), 0600)
	cfg := Config{TelegramPersonal: "42", WatchFrom: "05:00", WatchTo: "21:00"}
	night := time.Date(2026, 11, 29, 23, 0, 0, 0, time.Local)
	upd.mu.Lock()
	upd.prepared, upd.prepVer, upd.force, upd.manual = p, "9.9.9", false, false
	upd.mu.Unlock()
	if _, _, ok := upd.takePrepared(cfg, night); ok {
		t.Fatal("bật duyệt: chưa bấm thì không cài, kể cả ngoài giờ")
	}
	off := false
	if _, _, ok := upd.takePrepared(Config{TelegramPersonal: "42", UpdateApprove: &off}, night); !ok {
		t.Fatal("tắt duyệt: tự cài ngoài giờ như cũ")
	}
	upd.mu.Lock()
	upd.prepared, upd.prepVer = p, "9.9.9"
	upd.mu.Unlock()
	updateButton("later") // anh bấm "Cài ngoài giờ"
	if _, v, ok := upd.takePrepared(cfg, night); !ok || v != "9.9.9" {
		t.Fatal("đã duyệt → cài ngoài giờ")
	}
	upd.mu.Lock()
	upd.prepared, upd.prepVer = p, "9.9.8"
	upd.mu.Unlock()
	if r := updateButton("skip"); !strings.Contains(r, "Bỏ qua bản v9.9.8") || !loadUpdateState().skipped("9.9.8") {
		t.Errorf("bỏ qua bản này: %q", r)
	}
	if (Config{}).approveOn() {
		t.Error("không có chat riêng chủ app → không bắt duyệt (không ai bấm được)")
	}
}
