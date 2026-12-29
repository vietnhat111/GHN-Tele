package main

import (
	"strings"
	"testing"
)

func TestHueNote(t *testing.T) {
	const speak = "đang nói tiếng Huế"
	for _, c := range []struct {
		in   string
		want []string
		hue  bool
	}{
		{"Cha là nhiều", []string{"trời ơi", "KHÔNG phải người cha"}, true},
		{"A nhật chưa dạy m tiếng huế ak", []string{"«a» = anh", "«m» = mày", "«ak»"}, false},
		{"24 bao răng 700đ đc bây", []string{"«răng» = sao", "«bây» = các bạn"}, true},
		{"răng rứa mi", []string{"«răng»", "«rứa»", "«mi»"}, true},
		{"ốt dột chưa tề", []string{"xấu hổ", "«tê / tề»"}, true},
		{"nhiều hung hỉ", []string{"«hung»", "«hỉ / hè / hí»"}, true},
	} {
		g := hueNote(c.in, dialectVi(c.in), nil)
		for _, w := range c.want {
			if !strings.Contains(g, w) {
				t.Errorf("%q thiếu %q:\n%s", c.in, w, g)
			}
		}
		if strings.Contains(g, speak) != c.hue {
			t.Errorf("%q: nói tiếng Huế = %v, muốn %v", c.in, !c.hue, c.hue)
		}
	}
	for _, in := range []string{"", "xe MT mấy giờ tới", "cha em khoẻ không", "bây giờ có xe nào", "đau răng quá", "chi tiết xe MT",
		"mô hình mới", "mùa hè nóng", "chị Ni ơi", "anh Hung trực ca 3", "hàng dài 2 m", "xe 5 t", "xe E261220I3GM8UM6 tới chưa"} {
		if g := hueNote(in, in, nil); g != "" {
			t.Errorf("câu phổ thông %q không kèm gì:\n%s", in, g)
		}
	}
	if g := hueNote("xe tới mô rồi", dialectVi("xe tới mô rồi"), nil); !strings.Contains(g, "Câu gốc người hỏi gõ: xe tới mô rồi") {
		t.Errorf("kèm câu gốc:\n%s", g)
	}
	if !strings.Contains(aiSystemPrompt(Config{}), "TIẾNG HUẾ") {
		t.Error("lời dặn AI phải có luật tiếng Huế")
	}
}

func TestDialectMore(t *testing.T) {
	for in, want := range map[string]string{
		"xem việc chi tiết":     "xem việc chi tiết",
		"làm chi tiết giúp anh": "làm chi tiết giúp anh",
		"xe nớ vô chưa":         "xe đó vào chưa",
		"răng lâu rứa":          "sao lâu vậy",
		"bữa tê mấy xe":         "hôm kia mấy xe",
		"có chi mới không":      "có gì mới không",
		"nhiều hung":            "nhiều lắm",
	} {
		if g := dialectVi(in); g != want {
			t.Errorf("dialectVi(%q) = %q, muốn %q", in, g, want)
		}
	}
}

func TestAliasKind(t *testing.T) {
	for _, c := range []struct {
		a    alias
		want bool
	}{
		{alias{From: "ốt dột", To: "xấu hổ"}, true}, {alias{From: "Ốt dột", To: "Xấu hổ"}, true}, {alias{From: "mô", To: "đâu"}, true}, {alias{From: "cha là nhiều", To: "trời ơi nhiều quá"}, true},
		{alias{From: "Quảng Bình", To: "QB"}, false}, {alias{From: "xe lớn", To: "xe MT"}, false}, {alias{From: "Quảng Bình", To: "qb"}, false}, {alias{From: "ca khuya", To: "ca 3"}, false},
		{alias{From: "quang binh", To: "QB_HU_01"}, false}, {alias{From: "anh Bình", To: "anh Lê Bình"}, false}, {alias{From: "tuyến biển", To: "tuyến đông"}, false},
	} {
		if a, want := c.a, c.want; a.dialect() != want {
			t.Errorf("%v: dialect = %v, muốn %v", a, !want, want)
		}
	}
}

func TestApplyTaught(t *testing.T) {
	d := []alias{{From: "Mô", To: "đâu"}, {From: "răng", To: "sao"}, {From: "chi", To: "gì"}, {From: "ốt dột", To: "xấu hổ"}, {From: "hung", To: "hung dữ"}, {From: "Quảng Bình", To: "QB"}}
	for in, want := range map[string]string{
		"xe ở mô":                "xe ở đâu",
		"nằm mơ":                 "nằm mơ", // khác dấu → không đổi
		"răng lâu rứa":           "sao lâu rứa",
		"đau răng quá":           "đau răng quá",
		"xem chi tiết, mua chi":  "xem chi tiết, mua gì",
		"mô hình mới":            "mô hình mới",
		"ỐT DỘT chưa":            "xấu hổ chưa",
		"nhiều hung":             "nhiều hung dữ", // nghĩa chứa chính từ đó → đổi đúng 1 lần
		"xe Quảng Bình tới chưa": "xe Quảng Bình tới chưa",
		"":                       "",
	} {
		if g := applyTaught(in, d); g != want {
			t.Errorf("applyTaught(%q) = %q, muốn %q", in, g, want)
		}
	}
	if g := applyDict("ở mô, xe quang binh", d); g != "ở mô, xe QB" {
		t.Errorf("applyDict chỉ lo tên xe / tuyến: %q", g)
	}
}

func TestTeachDialect(t *testing.T) {
	defer botTestDir(t)()
	if r := dictCommand("day", strings.Fields("trấy = kiện"), true); !strings.Contains(r, "từ địa phương") {
		t.Error(r)
	}
	if r := dictCommand("day", strings.Fields("Quảng Bình = QB"), true); strings.Contains(r, "từ địa phương") {
		t.Error(r)
	}
	if l := dictList(); !strings.Contains(l, "trấy → <b>kiện</b> 🗣") || strings.Contains(l, "<b>QB</b> 🗣") {
		t.Error(l)
	}
	d := loadDict()
	said := "xe MT mấy trấy"
	q := applyTaught(said, d)
	if q != "xe MT mấy kiện" {
		t.Error(q)
	}
	if g := hueNote(said, q, d); !strings.Contains(g, "«trấy» = kiện (chủ app dạy") || !strings.Contains(g, "Câu gốc") || !strings.Contains(g, "đang nói tiếng Huế") {
		t.Error(g)
	}
	if g := hueNote("xe Quảng Bình tới chưa", "xe Quảng Bình tới chưa", d); g != "" {
		t.Error("tên tuyến không phải tiếng Huế:", g)
	}
}
