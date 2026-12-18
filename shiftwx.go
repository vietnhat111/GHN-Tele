package main

// 🌦 Thời tiết trong tin đầu ca (2.61.0): 1 dòng nhiệt độ + khả năng mưa trong khung giờ của ca;
// ca có mưa đáng kể thì thêm lời nhắc che hàng. Nguồn Open-Meteo (miễn phí, không key) như /thoitiet,
// nhớ 30 phút, lỗi mạng thì bỏ dòng (tin đầu ca vẫn gửi bình thường).

import (
	"encoding/json"
	"fmt"
	"sync"
	"time"
)

const (
	wxHourTTL      = 30 * time.Minute
	wxRainProbWarn = 60  // % khả năng mưa từ mức này trong ca → nhắc
	wxRainMMWarn   = 2.0 // mm trong 1 giờ từ mức này → mưa to
)

// hourWx: dự báo 1 giờ.
type hourWx struct {
	At   time.Time
	Temp float64
	Prob float64 // % khả năng mưa
	Rain float64 // mm
	Code int
}

var (
	wxHourMu    sync.Mutex
	wxHourCache []hourWx
	wxHourAt    time.Time
	wxHourFetch = fetchHourWx // thay được khi test
)

// parseHourWx: thuần — đọc phần hourly của Open-Meteo.
func parseHourWx(data []byte) []hourWx {
	var r struct {
		Hourly struct {
			Time []string  `json:"time"`
			Temp []float64 `json:"temperature_2m"`
			Prob []float64 `json:"precipitation_probability"`
			Rain []float64 `json:"precipitation"`
			Code []int     `json:"weather_code"`
		} `json:"hourly"`
	}
	if json.Unmarshal(data, &r) != nil {
		return nil
	}
	h := r.Hourly
	var out []hourWx
	for i, s := range h.Time {
		if i >= len(h.Temp) || i >= len(h.Prob) || i >= len(h.Rain) || i >= len(h.Code) {
			break
		}
		t, err := time.ParseInLocation("2006-01-02T15:04", s, time.Local)
		if err != nil {
			continue
		}
		out = append(out, hourWx{At: t, Temp: h.Temp[i], Prob: h.Prob[i], Rain: h.Rain[i], Code: h.Code[i]})
	}
	return out
}

func fetchHourWx(cfg Config) []hourWx {
	_, lat, lon := cfg.weatherSpot()
	url := fmt.Sprintf("%s?latitude=%.4f&longitude=%.4f&hourly=temperature_2m,precipitation_probability,precipitation,weather_code"+
		"&forecast_hours=24&timezone=Asia%%2FHo_Chi_Minh", weatherBase, lat, lon)
	code, data, err := httpJSONTimeout("GET", url, nil, nil, 8*time.Second)
	if err != nil || code != 200 {
		logf("[thời tiết] Tin đầu ca: không lấy được dự báo: %v (http %d)", err, code)
		return nil
	}
	return parseHourWx(data)
}

// hourWxFor: dự báo 24 giờ tới, nhớ 30 phút.
func hourWxFor(cfg Config, now time.Time) []hourWx {
	wxHourMu.Lock()
	if len(wxHourCache) > 0 && now.Sub(wxHourAt) < wxHourTTL {
		c := wxHourCache
		wxHourMu.Unlock()
		return c
	}
	wxHourMu.Unlock()
	h := wxHourFetch(cfg)
	if len(h) > 0 {
		wxHourMu.Lock()
		wxHourCache, wxHourAt = h, now
		wxHourMu.Unlock()
	}
	return h
}

// shiftWx: thuần — dòng thời tiết cho khung [from, to):
//
//	🌤 Thời tiết ca: 22–25°C, ít khả năng mưa
//	🌧 Thời tiết ca: 21–23°C, mưa 80% khoảng 06:00 — che hàng cồng kềnh
func shiftWx(hours []hourWx, from, to time.Time) string {
	var in []hourWx
	for _, h := range hours {
		if !h.At.Before(from.Truncate(time.Hour)) && h.At.Before(to) {
			in = append(in, h)
		}
	}
	if len(in) == 0 {
		return ""
	}
	lo, hi := in[0].Temp, in[0].Temp
	peak := in[0]
	for _, h := range in {
		if h.Temp < lo {
			lo = h.Temp
		}
		if h.Temp > hi {
			hi = h.Temp
		}
		if h.Prob > peak.Prob || (h.Prob == peak.Prob && h.Rain > peak.Rain) {
			peak = h
		}
	}
	temp := fmt.Sprintf("%.0f–%.0f°C", lo, hi)
	if fmt.Sprintf("%.0f", lo) == fmt.Sprintf("%.0f", hi) {
		temp = fmt.Sprintf("%.0f°C", lo)
	}
	switch {
	case peak.Prob >= wxRainProbWarn || peak.Rain >= wxRainMMWarn:
		what := "mưa"
		if peak.Rain >= wxRainMMWarn || peak.Code == 65 || peak.Code == 82 || peak.Code >= 95 {
			what = "mưa to"
		}
		return fmt.Sprintf("🌧 Thời tiết ca: %s, %s %.0f%% khoảng %s — che hàng cồng kềnh", temp, what, peak.Prob, peak.At.Format("15:04"))
	case peak.Prob >= 30:
		return fmt.Sprintf("🌦 Thời tiết ca: %s, có thể mưa (%.0f%%)", temp, peak.Prob)
	}
	return fmt.Sprintf("🌤 Thời tiết ca: %s, ít khả năng mưa", temp)
}

// shiftWeatherLine: dòng thời tiết cho ca bắt đầu lúc now ("" nếu tắt, không rõ ca hoặc lỗi mạng).
func shiftWeatherLine(cfg Config, name string, now time.Time) string {
	if cfg.NoShiftWeather {
		return ""
	}
	end, ok := shiftWindow(name, now)
	if !ok {
		return ""
	}
	return shiftWx(hourWxFor(cfg, now), now, end)
}
