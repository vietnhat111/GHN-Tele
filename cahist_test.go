package main

import (
	"strings"
	"testing"
)

func TestShiftHistOngoingAndLabel(t *testing.T) {
	past := []int{110, 119, 120, 125, 118}
	if h := shiftHist(0, past, true); strings.Contains(h.Cmp, "%") || !strings.Contains(h.Cmp, "mức thường ngày của ca này là khoảng 119") || h.Rate != shiftNotDone {
		t.Errorf("0 kiện, ca chưa hết: %+v", h)
	}
	if h := shiftHist(0, past, false); h.Cmp != "" {
		t.Errorf("0 kiện, ca đã hết: không so: %+v", h)
	}
	if h := shiftHist(40, past, true); strings.Contains(h.Cmp, "ít hơn") || h.Rate != shiftNotDone {
		t.Errorf("ca chưa hết, đang ít: %+v", h)
	}
	if h := shiftHist(240, past, true); !strings.Contains(h.Cmp, "tính tới giờ") {
		t.Errorf("ca chưa hết, đã nhiều: %+v", h)
	}
	if h := shiftHist(40, past, false); !strings.Contains(h.Cmp, "ít hơn") {
		t.Errorf("ca đã hết thì so bình thường: %+v", h)
	}
	segs := surgeSegs(Config{Shifts: "05:00-08:00,11:00-14:00,18:00-21:00"})
	if l := segs[1].label(); l != "ca 2 (11:00–14:00)" || segs[1].End != 18*60 {
		t.Errorf("hiện đúng giờ ca, khung đếm vẫn tới đầu ca sau: %q end=%d", l, segs[1].End)
	}
}
