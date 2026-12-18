package main

import (
	"strings"
	"testing"
	"time"
)

func TestParseAndShiftWx(t *testing.T) {
	data := []byte(`{"hourly":{"time":["2026-12-18T04:00","2026-12-18T05:00","2026-12-18T06:00","2026-12-18T07:00","2026-12-18T08:00"],
		"temperature_2m":[20.4,21.2,22.6,24.8,26],"precipitation_probability":[90,10,20,80,95],"precipitation":[5,0,0.2,3.1,6],"weather_code":[63,2,3,65,82]}}`)
	h := parseHourWx(data)
	if len(h) != 5 || h[3].At.Hour() != 7 || h[3].Prob != 80 {
		t.Fatalf("đọc dự báo sai: %+v", h)
	}
	day := time.Date(2026, 12, 18, 0, 0, 0, 0, time.Local)
	ca1 := func(hours []hourWx) string { return shiftWx(hours, day.Add(5*time.Hour), day.Add(8*time.Hour)) }
	if got := ca1(h); got != "🌧 Thời tiết ca: 21–25°C, mưa to 80% khoảng 07:00 — che hàng cồng kềnh" {
		t.Errorf("ca có mưa to (chỉ tính 05–08h, bỏ 04h và 08h): %q", got)
	}
	dry := []hourWx{{At: day.Add(5 * time.Hour), Temp: 22, Prob: 10}, {At: day.Add(6 * time.Hour), Temp: 22.3, Prob: 0}}
	if got := ca1(dry); got != "🌤 Thời tiết ca: 22°C, ít khả năng mưa" {
		t.Errorf("ca khô: %q", got)
	}
	maybe := []hourWx{{At: day.Add(6 * time.Hour), Temp: 22, Prob: 40, Code: 61}}
	if got := ca1(maybe); got != "🌦 Thời tiết ca: 22°C, có thể mưa (40%)" {
		t.Errorf("có thể mưa: %q", got)
	}
	light := []hourWx{{At: day.Add(6 * time.Hour), Temp: 22, Prob: 70, Rain: 0.5, Code: 61}}
	if got := ca1(light); !strings.Contains(got, ", mưa 70% khoảng 06:00") {
		t.Errorf("mưa nhỏ không ghi mưa to: %q", got)
	}
	if ca1(nil) != "" {
		t.Error("không có dự báo thì bỏ dòng")
	}
}

func TestShiftWeatherLineCacheAndToggle(t *testing.T) {
	calls := 0
	old := wxHourFetch
	now := time.Date(2026, 12, 18, 5, 0, 0, 0, time.Local)
	wxHourFetch = func(Config) []hourWx {
		calls++
		return []hourWx{{At: now, Temp: 20, Prob: 0}}
	}
	defer func() { wxHourFetch = old; wxHourCache = nil }()
	wxHourCache = nil
	cfg := Config{}
	if got := shiftWeatherLine(cfg, "05:00-08:00", now); !strings.HasPrefix(got, "🌤 Thời tiết ca: 20°C") {
		t.Fatalf("dòng thời tiết: %q", got)
	}
	shiftWeatherLine(cfg, "05:00-08:00", now.Add(10*time.Minute))
	if calls != 1 {
		t.Errorf("trong 30 phút phải dùng bản nhớ, gọi %d lần", calls)
	}
	cfg.NoShiftWeather = true
	if shiftWeatherLine(cfg, "05:00-08:00", now) != "" {
		t.Error("tắt thì không có dòng")
	}
	if shiftWeatherLine(Config{}, "ca lạ", now) != "" {
		t.Error("không rõ khung ca thì bỏ")
	}
}

func TestBacklogDaily(t *testing.T) {
	g, _ := tonParse(200, []byte(tonSample))
	if got := tonDaily(g, nil); got != tonShort(g) {
		t.Errorf("không có số hôm qua thì chỉ 1 dòng: %q", got)
	}
	prev := &blTotals{Pick: 3, Deliver: 1105, Return: 0}
	got := tonDaily(g, prev)
	if !strings.HasSuffix(got, "\n   • so hôm qua: lấy +8, giao −63, trả =") {
		t.Errorf("so hôm qua: %q", got)
	}
	if b := blOf(g); b == nil || b.Pick != 11 || b.Deliver != 1042 || b.Return != 0 {
		t.Errorf("blOf: %+v", b)
	}
	if blOf(nil) != nil || tonDaily(nil, prev) != "" {
		t.Error("không lấy được backlog thì không có dòng, không lưu")
	}
}
