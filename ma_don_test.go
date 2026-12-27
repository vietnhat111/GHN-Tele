package main

import (
	"strings"
	"testing"
)

func TestOrderCode(t *testing.T) {
	for _, c := range []struct {
		raw   string
		loose bool
		want  string
	}{
		{"GRLTST01", false, "GRLTST01"},
		{"grltst01", false, "GRLTST01"},
		{"GRLTSTAB", false, "GRLTSTAB"}, // mã toàn chữ
		{"grltstab", false, "GRLTSTAB"},
		{"GYETSTAB", false, "GYETSTAB"}, // đầu GY gặp trên tem thật tháng 11/2026
		{"gyetst01", false, "GYETST01"},
		{"VNGHABCD", false, ""}, // sau VNGH phải là số
		{"LTSTABCD", false, ""}, // toàn chữ, đầu lạ: chỉ nhận trong danh sách /in
		{"LTSTABCD", true, "LTSTABCD"},
		{"ltstabcd", true, ""},
		{"GRLTSTA", true, ""},
		{"kiemtra", true, ""},
		{"0900000001", true, ""},
		{"GR", true, ""},
	} {
		if got := orderCode(c.raw, c.loose); got != c.want {
			t.Errorf("orderCode(%q, %v) = %q, cần %q", c.raw, c.loose, got, c.want)
		}
	}
}

// Danh sách có mã toàn chữ, lặp 2 lần: in đủ 4 tem, bỏ 1 dòng trùng, không báo sai.
func TestAllLetterCodeEverywhere(t *testing.T) {
	list := "GRLTST7F\nGRLTSTAB\nGRLT93YA\nGRLTSTAB\nGRL6TT3G"
	for _, cmd := range []bool{true, false} {
		text := list
		if cmd {
			text = "/in " + list
		}
		l, ok := listParse(text, cmd)
		if !ok || strings.Join(l.Codes, " ") != "GRLTST7F GRLTSTAB GRLT93YA GRL6TT3G" || l.Dup != 1 || len(l.Bad) != 0 {
			t.Errorf("cmd=%v: %+v %v", cmd, l, ok)
		}
	}
	if l, _ := listParse("/in GRLTST01\nsai\nsai\nGRLTST02", true); len(l.Bad) != 1 {
		t.Errorf("dòng sai lặp lại chỉ kể 1 lần: %v", l.Bad)
	}
	if got := intemIntent("in giúp em đơn GRLTSTAB"); strings.Join(got, " ") != "GRLTSTAB" {
		t.Errorf("câu in: %v", got)
	}
	if got := donIntent("GRLTSTAB tới đâu rồi"); strings.Join(got, " ") != "GRLTSTAB" {
		t.Errorf("câu tra: %v", got)
	}
}

// Tin trơn 1 mã: đủ các đầu mã gặp trên tem thật.
func TestOneCodeForms(t *testing.T) {
	for in, want := range map[string]string{"GYETST01": "GYETST01", "GYETSTAB": "GYETSTAB", "GYETST0": "", "NVS000000001": "NVS000000001", "NVS00000001": "", "NVS00000000A": ""} {
		if got := oneCode(in); got != want {
			t.Errorf("%q → %q", in, got)
		}
	}
}
