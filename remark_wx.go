package main

// 🌦 Thời tiết cả ngày cho lời bình tổng kết (2.78.0): mưa buổi nào, to hay nhỏ, nóng lạnh. Nguồn Open-Meteo như tin đầu ca.
// Lỗi mạng → bỏ qua, lời bình vẫn viết. Lõi thuần: dayWxText.

import (
	"fmt"
	"strings"
	"sync"
	"time"
)

const (
	dayWxMark  = "Thời tiết trong ngày: "
	dayWxRain  = 1.0 // mm cả buổi từ mức này → tính là có mưa
	dayWxCool  = 18  // °C: cao nhất trong ngày dưới mức này → trời lạnh
	dayWxHot   = 34  // °C: cao nhất từ mức này → nắng nóng
	dayWxStale = 30 * time.Minute
)

var dayWxParts = []struct {
	name     string
	from, to int // giờ
}{{"sáng", 5, 11}, {"trưa chiều", 11, 18}, {"tối", 18, 22}}

var (
	dayWxFetch = fetchDayWx // thay được khi test
	dayWxMu    sync.Mutex
	dayWxKey   string
	dayWxAt    time.Time
	dayWxLast  string
)

func fetchDayWx(cfg Config, day time.Time) []hourWx {
	_, lat, lon := cfg.weatherSpot()
	d := day.Format("2006-01-02")
	url := fmt.Sprintf("%s?latitude=%.4f&longitude=%.4f&hourly=temperature_2m,precipitation_probability,precipitation,weather_code"+
		"&start_date=%s&end_date=%s&timezone=Asia%%2FHo_Chi_Minh", weatherBase, lat, lon, d, d)
	code, data, err := httpJSONTimeout("GET", url, nil, nil, 8*time.Second)
	if err != nil || code != 200 {
		logf("[thời tiết] Lời bình: không lấy được thời tiết ngày %s: %v (http %d)", d, err, code)
		return nil
	}
	return parseHourWx(data)
}

// dayWxText: thuần — "19–22°C, mưa to buổi tối" từ các giờ đã qua (until) trong ngày. Rỗng nếu không có số liệu.
func dayWxText(hours []hourWx, until time.Time) string {
	first := true
	var lo, hi float64
	var wet []string
	seen := false
	for _, p := range dayWxParts {
		sum, peak := 0.0, 0.0
		for _, h := range hours {
			if h.At.Hour() < p.from || h.At.Hour() >= p.to || h.At.After(until) {
				continue
			}
			seen = true
			if first || h.Temp < lo {
				lo = h.Temp
			}
			if first || h.Temp > hi {
				hi = h.Temp
			}
			first = false
			sum += h.Rain
			if h.Rain > peak {
				peak = h.Rain
			}
		}
		switch {
		case peak >= wxRainMMWarn:
			wet = append(wet, "mưa to buổi "+p.name)
		case sum >= dayWxRain:
			wet = append(wet, "mưa nhẹ buổi "+p.name)
		}
	}
	if !seen {
		return ""
	}
	out := fmt.Sprintf("%.0f–%.0f°C", lo, hi)
	switch {
	case hi < dayWxCool:
		out += ", trời lạnh"
	case hi >= dayWxHot:
		out += ", nắng nóng"
	}
	if len(wet) == 0 {
		return out + ", khô ráo"
	}
	return out + ", " + strings.Join(wet, ", ")
}

// withDayWx: thêm dòng thời tiết của ngày vào dữ kiện (đã có thì giữ nguyên).
func withDayWx(cfg Config, facts string, day, now time.Time) string {
	if facts == "" || strings.Contains(facts, dayWxMark) {
		return facts
	}
	key := day.Format("2006-01-02")
	dayWxMu.Lock()
	t, fresh := dayWxLast, dayWxKey == key && now.Sub(dayWxAt) < dayWxStale
	dayWxMu.Unlock()
	if !fresh {
		t = dayWxText(dayWxFetch(cfg, day), now)
		if t != "" {
			dayWxMu.Lock()
			dayWxKey, dayWxAt, dayWxLast = key, now, t
			dayWxMu.Unlock()
		}
	}
	if t == "" {
		return facts
	}
	return strings.TrimRight(facts, "\n") + "\n" + dayWxMark + t + "\n"
}
