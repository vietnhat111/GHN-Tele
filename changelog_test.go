package main

import (
	"os"
	"strings"
	"testing"
)

func TestChangelogTopIsCurrentVersion(t *testing.T) {
	if changelog[0].Ver != version {
		t.Fatalf("đổi version %s thì phải thêm mục đầu changelog (đang là %s)", version, changelog[0].Ver)
	}
	for i := 1; i < len(changelog); i++ {
		if !verLess(changelog[i].Ver, changelog[i-1].Ver) {
			t.Errorf("changelog phải xếp mới → cũ: %s trước %s", changelog[i-1].Ver, changelog[i].Ver)
		}
	}
}

func TestNotesBetween(t *testing.T) {
	got := notesBetween("2.20.0", "2.20.2")
	if len(got) != 2 || got[0].Ver != "2.20.2" || got[1].Ver != "2.20.1" {
		t.Fatalf("(2.20.0, 2.20.2] sai: %+v", got)
	}
	txt := updateNotice("2.14.2", "2.20.2", "")
	for _, w := range []string{"ĐÃ LÊN BẢN v2.20.2", "từ v2.14.2", "Đã sửa", "Mới", "cồng kềnh"} {
		if !strings.Contains(txt, w) {
			t.Errorf("thiếu %q trong:\n%s", w, txt)
		}
	}
	if n := updateNotice("1.0.0", "9.9.9", "ghi chú GitHub"); !strings.Contains(n, "ghi chú GitHub") && !strings.Contains(n, "Đã sửa") {
		t.Error("không có ghi chú nhúng thì dùng ghi chú GitHub")
	}
}

func TestVersionNoticeOnce(t *testing.T) {
	old := exeDir
	exeDir = t.TempDir()
	defer func() { exeDir = old }()
	if _, ok := versionNotice(); ok {
		t.Error("cài mới tinh (chưa có dữ liệu) không báo")
	}
	_ = os.WriteFile(lastVerPath(), []byte("2.20.0"), 0600)
	txt, ok := versionNotice()
	if !ok || !strings.Contains(txt, "từ v2.20.0") || !strings.Contains(txt, "v"+version) {
		t.Fatalf("chép exe bản mới phải báo: %q", txt)
	}
	if _, ok := versionNotice(); ok {
		t.Error("chỉ báo 1 lần")
	}
	// nâng từ bản cũ chưa có version.txt nhưng đã chạy (có seen.json)
	_ = os.Remove(lastVerPath())
	saveSeen(newSeen())
	if txt, ok := versionNotice(); !ok || strings.Contains(txt, "(từ") {
		t.Errorf("bản cũ chưa ghi số bản vẫn phải báo: %q", txt)
	}
}
