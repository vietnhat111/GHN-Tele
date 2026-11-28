package main

import (
	"os"
	"strings"
	"testing"
	"time"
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

func TestTeamNoticeShortAndGroupOnly(t *testing.T) {
	team := teamNotice("2.14.2", "2.23.0")
	if !strings.Contains(team, "BOT VỪA ĐƯỢC NÂNG CẤP") || !strings.Contains(team, "bot ơi") || !strings.Contains(team, "cồng kềnh") {
		t.Fatalf("tóm tắt nhóm thiếu ý:\n%s", team)
	}
	for _, w := range []string{"API key", "SESSION", "DPAPI", "/caidat", "Đã sửa"} {
		if strings.Contains(team, w) {
			t.Errorf("tin nhóm không được có chi tiết kỹ thuật %q", w)
		}
	}
	if strings.Count(team, "\n• ") > 5 {
		t.Error("tin nhóm tối đa 5 ý")
	}
	if teamNotice("2.20.2", "2.21.0") != "" {
		t.Error("bản chỉ sửa bên trong → không báo nhóm")
	}
	detail := updateNotice("2.14.2", "2.23.0", "")
	if strings.Contains(detail, "mục khác") || !strings.Contains(detail, "API key") {
		t.Error("tin chủ app phải đầy đủ, không cắt")
	}
	c := Config{TelegramChat: "-100", TelegramPersonal: "42", NotifyMode: "both"}
	if got := chats(c.targetsFor("moinhom")); got != "-100" {
		t.Errorf("tóm tắt chỉ vào nhóm (chủ app đã có bản chi tiết), được %s", got)
	}
	if got := chats(c.targetsFor("capnhat")); got != "42" {
		t.Errorf("chi tiết chỉ tới chủ app, được %s", got)
	}
}

func TestDayClock(t *testing.T) {
	now := time.Date(2026, 11, 28, 16, 0, 0, 0, time.Local)
	for in, want := range map[time.Time]string{
		time.Date(2026, 11, 28, 17, 19, 0, 0, time.Local): "17:19 hôm nay",
		time.Date(2026, 11, 27, 20, 5, 0, 0, time.Local):  "20:05 hôm qua",
		time.Date(2026, 11, 29, 6, 25, 0, 0, time.Local):  "06:25 ngày mai",
		time.Date(2026, 11, 22, 6, 44, 0, 0, time.Local):  "06:44 ngày 22/11",
		time.Date(2026, 12, 1, 0, 30, 0, 0, time.Local):   "00:30 ngày 01/12",
	} {
		if got := dayClock(in, now); got != want {
			t.Errorf("%v → %q, muốn %q", in, got, want)
		}
	}
}

func TestHelpNoDefaultPIN(t *testing.T) {
	if strings.Contains(helpText(), "1234") {
		t.Error("/lenh hiện trong nhóm — không được lộ PIN mặc định")
	}
	c := Config{GroupMsg: map[string]bool{"doikien": false, "mat": false}}
	intro := introText(c)
	if strings.Contains(intro, "Số kiện của chuyến sắp đến thay đổi") || strings.Contains(intro, "không còn ở") {
		t.Error("/gioithieu chỉ liệt kê tin nhóm thật sự nhận")
	}
}

func TestTeamNoticeNoUsageLine(t *testing.T) {
	if strings.Contains(teamNotice("2.14.2", "2.24.4"), "Cách dùng bot") {
		t.Error("bỏ dòng Cách dùng bot")
	}
}
