package main

import (
	"strings"
	"testing"
	"time"
)

func testRoster() roster {
	return roster{Groups: [][]string{{"An", "Nguyễn Văn Bình", "Cường"}, {"Dũng", "Em", "Phúc", "Giang"}, {"Hải", "Khoa", "Lâm"}, {"Minh", "Nam", "Trần Bình"}},
		Anchor: "2026-12-07", AnchorGroup: 2, RemindAt: "17:00", RemindSet: true} // thứ hai 07/12/2026: nhóm 2
}

func TestRosterRotation(t *testing.T) {
	r := testRoster()
	day := func(d int) time.Time { return time.Date(2026, 12, d, 9, 0, 0, 0, time.Local) }
	for d, want := range map[int]int{7: 2, 8: 3, 9: 4, 10: 1, 11: 2, 15: 2, 6: 1, 5: 4, 3: 2, 31: 2} {
		if g := r.groupOn(day(d)); g != want {
			t.Errorf("ngày %d/12 → nhóm %d, muốn %d", d, g, want)
		}
	}
	if g := r.groupOn(time.Date(2027, 1, 1, 0, 0, 0, 0, time.Local)); g != 3 {
		t.Errorf("qua năm vẫn xoay đúng: %d", g)
	}
	r.Swaps = map[string]int{"2026-12-09": 1}
	if r.groupOn(day(9)) != 1 || r.groupOn(day(10)) != 1 || r.groupOn(day(11)) != 2 {
		t.Error("đổi lẻ 1 ngày không làm lệch vòng")
	}
	if (roster{}).groupOn(day(7)) != 0 {
		t.Error("chưa khai → 0")
	}
}

func TestTrucAnswer(t *testing.T) {
	r := testRoster()
	now := time.Date(2026, 12, 7, 11, 30, 0, 0, time.Local) // thứ hai
	for q, want := range map[string]string{
		"tối nay ai trực":            "Dạ, hôm nay (thứ hai 07/12) trực là nhóm 2: Dũng, Em, Phúc, Giang.",
		"ca trực tối nay nhóm nào":   "hôm nay (thứ hai 07/12) trực là nhóm 2",
		"mai ai trực":                "Dạ, ngày mai (thứ ba 08/12) trực là nhóm 3: Hải, Khoa, Lâm.",
		"thứ 7 này nhóm nào trực":    "Dạ, thứ bảy (thứ bảy 12/12) trực là nhóm 3",
		"chủ nhật ai trực":           "(chủ nhật 13/12) trực là nhóm 4: Minh, Nam, Trần Bình.",
		"ngày 10/12 ai trực":         "Dạ, thứ năm 10/12 trực là nhóm 1: An, Nguyễn Văn Bình, Cường.",
		"hôm qua ai trực":            "Dạ, hôm qua (chủ nhật 06/12) đã trực là nhóm 1",
		"3 ngày nữa ai trực":         "(thứ năm 10/12) trực là nhóm 1",
		"bao giờ tới lượt anh Khoa":  "Dạ, Khoa ở nhóm 3: Hải, Khoa, Lâm. Lượt trực gần nhất là ngày mai (08/12).",
		"khi nào Dũng trực":          "Lượt trực gần nhất là hôm nay (07/12).",
		"An trực hôm nào":            "Dạ, An ở nhóm 1: An, Nguyễn Văn Bình, Cường. Lượt trực gần nhất là thứ năm 10/12, còn 3 ngày nữa.",
		"nhóm 4 trực hôm nào":        "Dạ, nhóm 4: Minh, Nam, Trần Bình. Lượt trực gần nhất là thứ tư 09/12, còn 2 ngày nữa.",
		"bao giờ tới lượt Trần Bình": "Dạ, Trần Bình ở nhóm 4",
		"nhóm 9 trực hôm nào":        "chỉ có 4 nhóm",
		"toi nay ai truc":            "hôm nay (thứ hai 07/12) trực là nhóm 2",
	} {
		if g := plain(trucAnswer(r, q, now)); !strings.Contains(g, want) {
			t.Errorf("%q:\n có: %s\ncần: %s", q, g, want)
		}
	}
	// "Bình" trùng 2 người (2 nhóm) → không đoán; hỏi theo ngày thì vẫn trả lời ngày
	if g := plain(trucAnswer(r, "bao giờ tới lượt Bình", now)); strings.Contains(g, "Lượt trực gần nhất") {
		t.Errorf("tên trùng không được đoán: %s", g)
	}
	for _, q := range []string{"xe MT mấy kiện", "ca 2 thế nào", "hôm nay ăn gì", "trục xe bị gãy", "ca trực tối nay bao nhiêu kiện", "anh Trúc đâu rồi"} {
		if g := trucAnswer(r, q, now); g != "" {
			t.Errorf("%q không phải hỏi lịch trực: %s", q, g)
		}
	}
	if trucAnswer(roster{}, "tối nay ai trực", now) != "" {
		t.Error("chưa khai lịch → để AI / sổ tay trả lời")
	}
}

func TestRosterEditAndCommand(t *testing.T) {
	defer botTestDir(t)()
	now := time.Date(2026, 12, 7, 11, 30, 0, 0, time.Local)
	if g := trucCommand(nil, true, now); !strings.Contains(g, "chưa khai") || !strings.Contains(g, "/truc nhom 1 =") {
		t.Error(g)
	}
	if g := trucCommand(strings.Fields("nhom 1 = An, Bình"), false, now); !strings.Contains(g, "Chỉ chủ app") {
		t.Error("người thường không sửa được:", g)
	}
	steps := []struct{ arg, want string }{
		{"nhóm 1 = An, Nguyễn Văn Bình , Cường", "Đã ghi <b>nhóm 1</b>: An, Nguyễn Văn Bình, Cường (3 người). Đang có 1 nhóm."},
		{"nhom 3 = X", "nhóm kế tiếp là nhóm 2"},
		{"nhom 2 = Dũng, Em, Phúc, Giang", "(4 người). Đang có 2 nhóm."},
		{"nhom 3 = Hải, Khoa, Lâm", "Đang có 3 nhóm"},
		{"nhom 4 = Minh, Nam", "Đang có 4 nhóm"},
		{"homnay 9", "gõ số nhóm trực hôm nay"},
		{"homnay 2", "Đã đặt mốc: hôm nay <b>nhóm 2</b>: Dũng, Em, Phúc, Giang.\nNgày mai tới <b>nhóm 3</b>"},
		{"nhom 4 = Minh, Nam, Oanh", "(3 người). Đang có 4 nhóm."},
		{"doi 9/12 = 1", "Đã đổi: thứ tư 09/12 <b>nhóm 1</b>"},
		{"doi 32/12 = 1", "Ngày không hợp lệ"},
		{"nhac 16h30", "Mỗi ngày lúc 16:30"},
		{"abc xyz", "Em chưa hiểu lệnh này"},
	}
	for _, s := range steps {
		if g := trucCommand(strings.Fields(s.arg), true, now); !strings.Contains(g, s.want) {
			t.Errorf("/truc %s:\n có: %s\ncần: %s", s.arg, g, s.want)
		}
	}
	r := loadRoster()
	if len(r.Groups) != 4 || r.groupOn(now) != 2 || r.groupOn(now.AddDate(0, 0, 2)) != 1 || r.RemindAt != "16:30" || !r.RemindSet {
		t.Fatalf("lịch sau khi khai: %+v", r)
	}
	ov := plain(trucCommand(nil, false, now))
	if !strings.Contains(ov, "👉 Thứ hai 07/12 — nhóm 2: Dũng, Em, Phúc, Giang") || !strings.Contains(ov, "• Thứ tư 09/12 — nhóm 1: An, Nguyễn Văn Bình, Cường <i>(đổi)</i>") ||
		!strings.Contains(ov, "Nhắc mỗi ngày lúc 16:30") || strings.Contains(ov, "Sửa:") {
		t.Errorf("/truc:\n%s", ov)
	}
	if g := plain(trucCommand([]string{"mai"}, false, now)); !strings.Contains(g, "ngày mai (thứ ba 08/12) trực là nhóm 3") {
		t.Errorf("/truc mai: %s", g)
	}
	if g := plain(trucCommand([]string{"Khoa"}, false, now)); !strings.Contains(g, "Khoa ở nhóm 3") {
		t.Errorf("/truc Khoa: %s", g)
	}
	if g := plain(trucCommand(strings.Fields("nhóm 2"), false, now)); !strings.Contains(g, "nhóm 2: Dũng, Em, Phúc, Giang. Lượt trực gần nhất là hôm nay") {
		t.Errorf("/truc nhóm 2: %s", g)
	}
	if g := trucCommand(strings.Fields("homnay 3"), false, now); !strings.Contains(g, "Chỉ chủ app") || loadRoster().groupOn(now) != 2 {
		t.Error("người thường không đổi được mốc:", g)
	}
	if g := trucCommand(strings.Fields("doi 9/12 = bo"), true, now); !strings.Contains(g, "trở lại <b>nhóm 4</b>") {
		t.Error(g)
	}
	if g := trucCommand(strings.Fields("nhom 4 ="), true, now); !strings.Contains(g, "Đã xoá nhóm 4 — còn 3 nhóm") {
		t.Error(g)
	}
	if !strings.Contains(trucAIText(now), "Thứ hai 07/12: nhóm 2 (Dũng, Em, Phúc, Giang)") {
		t.Error("AI phải thấy lịch đã tính sẵn:", trucAIText(now))
	}
}

// mặc định KHÔNG nhắc riêng (lịch trực đã có trong tổng kết); tệp cũ của 2.52 có sẵn "17:00" cũng coi như tắt
func TestTrucRemindDefaultOff(t *testing.T) {
	defer botTestDir(t)()
	now := time.Date(2026, 12, 7, 18, 0, 0, 0, time.Local)
	old := testRoster()
	old.RemindSet = false // tệp do bản 2.52 ghi: có remindAt 17:00 nhưng chủ app chưa từng tự bật
	saveRoster(old)
	r := loadRoster()
	if _, due := trucReminder(r, now); due || r.RemindAt != "" {
		t.Errorf("mặc định không nhắc riêng: %+v", r)
	}
	if ov := trucCommand(nil, true, now); !strings.Contains(ov, "báo trong tổng kết cuối ngày") {
		t.Error(ov)
	}
	trucCommand(strings.Fields("nhac 17:00"), true, now)
	if _, due := trucReminder(loadRoster(), now); !due {
		t.Error("chủ app tự bật thì nhắc")
	}
	if g := trucCommand(strings.Fields("nhac tat"), true, now); !strings.Contains(g, "vẫn có trong") {
		t.Error(g)
	}
	if _, due := trucReminder(loadRoster(), now); due {
		t.Error("tắt lại thì thôi")
	}
}

func TestTrucReminder(t *testing.T) {
	r := testRoster()
	at := func(h, m int) time.Time { return time.Date(2026, 12, 7, h, m, 0, 0, time.Local) }
	if _, due := trucReminder(r, at(16, 59)); due {
		t.Error("chưa tới giờ")
	}
	msg, due := trucReminder(r, at(17, 0))
	if !due || plain(msg) != "🔔 NHẮC LỊCH TRỰC\n👉 Tối nay (thứ hai 07/12): nhóm 2: Dũng, Em, Phúc, Giang\n• Ngày mai (thứ ba 08/12): nhóm 3: Hải, Khoa, Lâm" {
		t.Errorf("tin nhắc: %v\n%s", due, plain(msg))
	}
	r.LastRemind = "2026-12-07"
	if _, due := trucReminder(r, at(18, 0)); due {
		t.Error("mỗi ngày nhắc 1 lần")
	}
	if _, due := trucReminder(r, at(18, 0).AddDate(0, 0, 1)); !due {
		t.Error("hôm sau nhắc tiếp (kể cả app bật trễ sau giờ nhắc)")
	}
	r.RemindAt = ""
	if _, due := trucReminder(r, at(18, 0).AddDate(0, 0, 1)); due {
		t.Error("tắt nhắc")
	}
	if _, due := trucReminder(roster{RemindAt: "17:00"}, at(18, 0)); due {
		t.Error("chưa khai lịch thì không nhắc")
	}
	// loại tin nhắc có trong danh sách và mặc định vào nhóm, kể cả khi 🤫 hỏi mới trả lời
	c := Config{TelegramChat: "-100", TelegramPersonal: "42", NotifyMode: "both", AskOnly: true}
	in := false
	for _, tg := range c.targetsFor("nhactruc") {
		if tg.chat == "-100" {
			in = true
		}
	}
	if !in {
		t.Error("🔔 nhắc trực phải vào nhóm dù đang im lặng")
	}
}
