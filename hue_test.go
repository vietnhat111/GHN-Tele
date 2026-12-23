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
		g := hueNote(c.in, dialectVi(c.in))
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
		if g := hueNote(in, in); g != "" {
			t.Errorf("câu phổ thông %q không kèm gì:\n%s", in, g)
		}
	}
	if g := hueNote("xe tới mô rồi", dialectVi("xe tới mô rồi")); !strings.Contains(g, "Câu gốc người hỏi gõ: xe tới mô rồi") {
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
