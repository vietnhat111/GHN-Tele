package main

import (
	"strings"
	"testing"
	"time"
)

func TestApplyDict(t *testing.T) {
	d := []alias{{From: "Quảng Bình", To: "QB"}, {From: "xe lớn", To: "xe MT"}, {From: "bình", To: "BINH"}}
	for q, want := range map[string]string{
		"xe Quảng Bình mấy kiện":       "xe QB mấy kiện",
		"xe quang binh tới chưa":       "xe QB tới chưa",
		"XE LỚN ai lái":                "xe MT ai lái",
		"anh Bình ơi":                  "anh BINH ơi", // khớp nguyên từ
		"bình thường thôi, Quảng Bình": "BINH thường thôi, QB",
		"xe bìnhminh":                  "xe bìnhminh", // nằm trong từ khác thì không thay
		"":                             "",
	} {
		if g := applyDict(q, d); g != want {
			t.Errorf("applyDict(%q) = %q, muốn %q", q, g, want)
		}
	}
	if applyDict("xe QB", nil) != "xe QB" {
		t.Error("từ điển trống → giữ nguyên")
	}
}

func TestDictCommand(t *testing.T) {
	defer botTestDir(t)()
	if r := dictCommand("day", []string{"Quảng", "Bình", "=", "QB"}, false); !strings.Contains(r, "Chỉ chủ app") {
		t.Error("người thường không dạy được bot:", r)
	}
	if r := dictCommand("day", []string{"Quảng", "Bình", "=", "QB"}, true); !strings.Contains(r, "Đã học (mục 1): Quảng Bình → <b>QB</b>") {
		t.Error(r)
	}
	if r := dictCommand("day", []string{"quang", "binh=QB_HU_01"}, true); !strings.Contains(r, "Đã sửa") || len(loadDict()) != 1 {
		t.Error("dạy lại cụm cũ → sửa, không thêm mục:", r)
	}
	for _, bad := range []string{"Quảng Bình QB", "a = QB", "QB = qb", "= QB", "Quảng Bình ="} {
		if r := dictCommand("day", strings.Fields(bad), true); !strings.Contains(r, "Gõ theo dạng") {
			t.Errorf("%q phải bị từ chối: %s", bad, r)
		}
	}
	if l := dictCommand("tudien", nil, false); !strings.Contains(l, "1. quang binh → <b>QB_HU_01</b>") {
		t.Error(l)
	}
	if !strings.Contains(dictAIText(), "quang binh = QB_HU_01") {
		t.Error("AI phải thấy từ điển")
	}
	if r := dictCommand("boday", []string{"1"}, true); !strings.Contains(r, "Đã bỏ") || len(loadDict()) != 0 || dictAIText() != "" {
		t.Error(r)
	}
	if r := dictCommand("boday", []string{"9"}, true); !strings.Contains(r, "Không có mục") {
		t.Error(r)
	}
}

// dạy "Quảng Bình = QB_HU_DN_01" → câu hỏi về xe khớp đúng xe
func TestDictFeedsXeQuestion(t *testing.T) {
	now := time.Date(2026, 12, 7, 18, 3, 0, 0, time.Local)
	s := xeSnap(now)
	d := []alias{{From: "xe Đà Nẵng", To: "xe QB_HU_DN_01"}}
	q := applyDict("xe đà nẵng mấy giờ tới", d)
	a, sel, ok := xeMatch(Config{}, q, s, now)
	if !ok || len(sel.List) != 1 || sel.List[0].RouteScheduleName != "QB_HU_DN_01" || !a.Time {
		t.Fatalf("q=%q ok=%v sel=%+v", q, ok, sel.List)
	}
	if _, sel0, _ := xeMatch(Config{}, "xe đà nẵng mấy giờ tới", s, now); sel0.Named {
		t.Error("chưa dạy thì không biết xe Đà Nẵng là xe nào")
	}
}

func TestParseCorrection(t *testing.T) {
	for q, want := range map[string]string{
		"sai rồi, hàng cồng kềnh để khu C":            "hàng cồng kềnh để khu C",
		"Sai, phải là khu C chứ":                      "khu C chứ",
		"không đúng, ca 2 bắt đầu 11h30":              "ca 2 bắt đầu 11h30",
		"ko đúng. Xe QB là xe Quảng Bình":             "Xe QB là xe Quảng Bình",
		"nhầm rồi đúng ra là anh Tuấn trực tối thứ 7": "anh Tuấn trực tối thứ 7",
		"sai rồi":                  "",
		"sai":                      "",
		"sáng mai mấy xe":          "",
		"saigon hôm nay mưa không": "",
		"xe MT mấy kiện":           "",
		"không phải, số điều phối là 0901": "số điều phối là 0901",
	} {
		g, ok := parseCorrection(q)
		if g != want || ok != (want != "") {
			t.Errorf("parseCorrection(%q) = %q %v, muốn %q", q, g, ok, want)
		}
	}
}

func TestFixFlow(t *testing.T) {
	defer botTestDir(t)()
	now := time.Now()
	note := fixNote("hàng cồng kềnh để khu C", "Dạ, hàng cồng kềnh\nđể khu B nha anh")
	if note != "Hàng cồng kềnh để khu C (đính chính câu bot từng trả lời: «Dạ, hàng cồng kềnh để khu B nha anh»)" {
		t.Fatal(note)
	}
	id := fixPut(note, now)
	if toast, text := fixCallback(fixPrefix+"ok:"+id, false, now); !strings.Contains(toast, "Chỉ chủ app") || text != "" || len(loadNotes()) != 0 {
		t.Error("người khác bấm không được ghi")
	}
	if _, text := fixCallback(fixPrefix+"ok:"+id, true, now); !strings.Contains(text, "Đã nhớ (mục 1)") || len(loadNotes()) != 1 ||
		!strings.Contains(notesAIText(""), "Hàng cồng kềnh để khu C") {
		t.Errorf("bấm ✅ → ghi sổ tay, AI thấy: %s", text)
	}
	if _, text := fixCallback(fixPrefix+"ok:"+id, true, now); !strings.Contains(text, "hết hạn") || len(loadNotes()) != 1 {
		t.Error("bấm lần 2 không ghi trùng")
	}
	id2 := fixPut("x y z t", now)
	if _, text := fixCallback(fixPrefix+"no:"+id2, true, now); !strings.Contains(text, "không ghi") || len(loadNotes()) != 1 {
		t.Error("bấm ❌ → không ghi")
	}
	id3 := fixPut("a b c d", now)
	if _, text := fixCallback(fixPrefix+"ok:"+id3, true, now.Add(25*time.Hour)); !strings.Contains(text, "hết hạn") {
		t.Error("quá 1 ngày → hết hạn")
	}
}

func TestUnknownXePhrase(t *testing.T) {
	for q, want := range map[string]string{
		"xe Đà Nẵng mấy giờ tới":                       "Đà Nẵng",
		"tài xế xe quảng trị là ai":                    "quảng trị",
		"xe Lao Bảo, mấy kiện":                         "Lao Bảo",
		"xe MT_HU_01 tới chưa":                         "", // tên tuyến / mã → không phải cụm cần dạy
		"xe 19h30 mấy kiện":                            "",
		"xe nào sắp tới":                               "",
		"xe ca 2 nhiều không":                          "",
		"xe tới chưa":                                  "",
		"xe mấy giờ tới":                               "",
		"hôm nay ăn gì":                                "",
		"xe tiếp theo ai lái":                          "",
		"xe sắp đến bao nhiêu kiện":                    "",
		"có xe không bot":                              "",
		"xe Huế Đà Nẵng Quảng Nam Quảng Ngãi mấy kiện": "Huế Đà Nẵng",
	} {
		if g := unknownXePhrase(q); g != want {
			t.Errorf("unknownXePhrase(%q) = %q, muốn %q", q, g, want)
		}
	}
}

func TestNeedList(t *testing.T) {
	defer botTestDir(t)()
	now := time.Now()
	noteNeed("Đà Nẵng", "xe Đà Nẵng mấy giờ tới", "Hiếu", now)
	noteNeed("đà nẵng", "xe đà nẵng mấy kiện", "Bình", now)
	noteNeed("Lao Bảo", "xe Lao Bảo tới chưa", "Hiếu", now)
	if needCommand(nil, false) != "🔒 Chỉ chủ app xem được mục này." {
		t.Error("chỉ chủ app xem")
	}
	d, fresh := needDigest()
	if len(fresh) != 2 {
		t.Fatalf("2 cụm mới: %+v", fresh)
	}
	if !strings.Contains(d, "1. <b>Đà Nẵng</b> — «xe Đà Nẵng mấy giờ tới» (Hiếu) · 2 lần") || !strings.Contains(d, "2. <b>Lao Bảo</b>") ||
		!strings.Contains(d, "/day Đà Nẵng = mã tuyến") {
		t.Errorf("tin cuối ngày:\n%s", d)
	}
	if again, _ := needDigest(); again != "" {
		t.Error("đã báo rồi thì hôm sau không báo lại")
	}
	if l := needCommand(nil, true); !strings.Contains(l, "Đà Nẵng") || !strings.Contains(l, "Lao Bảo") {
		t.Error("/canday vẫn xem được:", l)
	}
	// dạy xong → mục đó tự mất, và không ghi lại nữa
	dictCommand("day", strings.Fields("xe Đà Nẵng = xe QB_HU_DN_01"), true)
	if l := needCommand(nil, true); strings.Contains(l, "Đà Nẵng") || !strings.Contains(l, "Lao Bảo") {
		t.Error("dạy xong phải bỏ khỏi danh sách:", l)
	}
	noteNeed("Đà Nẵng", "xe Đà Nẵng đâu", "Hiếu", now)
	if l := needCommand(nil, true); strings.Contains(l, "Đà Nẵng") {
		t.Error("cụm đã có trong từ điển thì không ghi:", l)
	}
	needCommand([]string{"xoá"}, true)
	if l := needCommand(nil, true); !strings.Contains(l, "Chưa có cụm nào") {
		t.Error(l)
	}
}

func TestFixAskCooldown(t *testing.T) {
	now := time.Now()
	if !fixAllowAsk("u-cool", now) || fixAllowAsk("u-cool", now.Add(10*time.Second)) || !fixAllowAsk("u-cool", now.Add(2*time.Minute)) {
		t.Error("mỗi người góp ý cách nhau 1 phút")
	}
	if !fixAllowAsk("u-other", now) {
		t.Error("người khác không bị ảnh hưởng")
	}
}

func TestRouteChoices(t *testing.T) {
	now := time.Date(2026, 12, 7, 18, 3, 0, 0, time.Local)
	got := strings.Join(routeChoices(xeSnap(now)), ",")
	if got != "MT,QB,MT_HU_01,QB_HU_01,QB_HU_DN_01" {
		t.Errorf("lựa chọn tuyến: %s", got)
	}
	if len(routeChoices(snapshot{})) != 0 {
		t.Error("không có xe → không có lựa chọn")
	}
}

// tin gợi ý → bấm 🎓 → chọn tuyến → bot học, hỏi lại là hiểu
func TestNeedTeachByButtons(t *testing.T) {
	defer botTestDir(t)()
	now := time.Date(2026, 12, 7, 18, 3, 0, 0, time.Local)
	s := xeSnap(now)
	noteNeed("Đà Nẵng", "xe Đà Nẵng mấy giờ tới", "Hiếu", now)
	noteNeed("ông Sáu", "xe ông Sáu tới chưa", "Bình", now)
	_, fresh := needDigest()
	rows, _ := needButtons(fresh, now)["inline_keyboard"].([][]map[string]string)
	if len(rows) != 2 || rows[0][0]["text"] != "🎓 Dạy «Đà Nẵng»" {
		t.Fatalf("nút dạy: %+v", rows)
	}
	pick := rows[0][0]["callback_data"]
	if toast, send, _, edit := needCallback(pick, false, s, now); !strings.Contains(toast, "Chỉ chủ app") || send != "" || edit != "" {
		t.Error("người khác bấm không được")
	}
	_, send, markup, _ := needCallback(pick, true, s, now)
	rr, _ := markup["inline_keyboard"].([][]map[string]string)
	if !strings.Contains(send, "«<b>Đà Nẵng</b>» là xe tuyến nào") || len(rr) != 3 || len(rr[0]) != 3 || rr[1][1]["text"] != "QB_HU_DN_01" {
		t.Fatalf("hỏi tuyến: %s %+v", send, rr)
	}
	_, _, _, edit := needCallback(rr[1][1]["callback_data"], true, s, now)
	if !strings.Contains(edit, "Đã học") || !strings.Contains(edit, "xe QB_HU_DN_01") {
		t.Fatalf("học xong: %s", edit)
	}
	q := applyDict("xe đà nẵng mấy giờ tới", loadDict())
	if _, sel, ok := xeMatch(Config{}, q, s, now); !ok || len(sel.List) != 1 || sel.List[0].RouteScheduleName != "QB_HU_DN_01" {
		t.Errorf("dạy xong phải hiểu: %q", q)
	}
	if l := needCommand(nil, true); strings.Contains(l, "Đà Nẵng") || !strings.Contains(l, "ông Sáu") {
		t.Error("cụm đã dạy phải mất khỏi danh sách:", l)
	}
	if _, _, _, e := needCallback(rr[1][1]["callback_data"], true, s, now); !strings.Contains(e, "hết hạn") {
		t.Error("bấm lại nút cũ → hết hạn, không học trùng")
	}
	// cụm không phải tên xe → bỏ qua
	_, send, markup, _ = needCallback(rows[1][0]["callback_data"], true, s, now)
	rr, _ = markup["inline_keyboard"].([][]map[string]string)
	if _, _, _, e := needCallback(rr[len(rr)-1][0]["callback_data"], true, s, now); !strings.Contains(e, "Đã bỏ qua «ông Sáu»") || send == "" {
		t.Error("bỏ qua:", e)
	}
	if l := needCommand(nil, true); !strings.Contains(l, "Chưa có cụm nào") {
		t.Error(l)
	}
	// không có tuyến nào hôm nay → nhắc gõ tay
	noteNeed("Lao Bảo", "xe Lao Bảo đâu", "Hiếu", now)
	_, items := needCommandItems(nil, true)
	rows, _ = needButtons(items, now)["inline_keyboard"].([][]map[string]string)
	if _, send, markup, _ := needCallback(rows[0][0]["callback_data"], true, snapshot{}, now); markup != nil || !strings.Contains(send, "/day Lao Bảo = mã tuyến") {
		t.Error("không có tuyến:", send)
	}
}
