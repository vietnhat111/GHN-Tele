package main

import (
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestLucky(t *testing.T) {
	morning := time.Date(2026, 12, 4, 11, 24, 0, 0, time.Local)
	evening := time.Date(2026, 12, 4, 19, 0, 0, 0, time.Local)
	for _, q := range []string{"Bót cho anh con số đẹp coi", "Cho a duy con số anh Tất tay 😂", "Hôm nay số gì bot", "bot phán số đi"} {
		if !wantsLucky(q, morning) {
			t.Errorf("%q phải là xin số", q)
		}
	}
	if !wantsLucky("hôm nay về con gì", morning) || wantsLucky("hôm nay về con gì", evening) {
		t.Error("hỏi kết quả: trước giờ quay → cho số; sau giờ quay → tra web")
	}
	for _, q := range []string{"xe nào sắp đến", "giá vàng hôm nay", "tổng số kiện"} {
		if wantsLucky(q, morning) {
			t.Errorf("%q không phải xin số", q)
		}
	}
	if lottoResultQ("hôm nay số gì bot", morning) != "" || lottoResultQ("hôm nay số gì bot", evening) != "hôm nay số gì bot kết quả xổ số" {
		t.Error("sau giờ quay hỏi số gì → tra kết quả xổ số")
	}
	b := luckyBlock("cho con số đẹp", "3041592 - DUY - NVPTTT-306 Lê Duẩn", morning)
	if !regexp.MustCompile(`cho Duy: \d\d · \d\d · \d\d`).MatchString(b) || !strings.Contains(b, "miền Bắc 18:15") {
		t.Errorf("khối số may mắn sai:\n%s", b)
	}
}
