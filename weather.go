package main

// Thời tiết thật cho bot (Open-Meteo: miễn phí, không cần key) + nhận biết câu hỏi
// cần thông tin mới (thời tiết, giá cả, tin tức, bóng đá…) để Gemini tra Google.

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"
)

var weatherBase = "https://api.open-meteo.com/v1/forecast"

const (
	defWeatherPlace = "Huế"
	defWeatherLat   = 16.4637
	defWeatherLon   = 107.5909
	weatherTTL      = 10 * time.Minute
)

func (c Config) weatherSpot() (string, float64, float64) {
	if c.WeatherLat != 0 || c.WeatherLon != 0 {
		p := c.WeatherPlace
		if p == "" {
			p = "kho"
		}
		return p, c.WeatherLat, c.WeatherLon
	}
	return defWeatherPlace, defWeatherLat, defWeatherLon
}

var weatherWords = []string{"thời tiết", "mưa", "tạnh", "nắng", "bão", "nhiệt độ", "độ ẩm", "lạnh", "nóng",
	"rét", "gió", "lũ", "ngập", "sấm", "sét", "âm u", "trời", "dông", "áp thấp"}

var liveWords = []string{"hôm nay", "bây giờ", "hiện tại", "hiện nay", "mới nhất", "gần đây", "tin tức", "tin mới",
	"giá vàng", "giá xăng", "giá dầu", "tỷ giá", "tỉ giá", "đô la", "usd", "chứng khoán", "bitcoin",
	"bóng đá", "tỉ số", "tỷ số", "kết quả", "lịch thi đấu", "trận", "ai thắng", "vô địch", "xổ số", "xsmt", "xsmb",
	"năm nay", "tuần này", "tháng này", "ngày mai", "tối nay", "sự kiện", "luật mới", "nghỉ lễ", "lịch nghỉ"}

func hasAny(q string, words []string) bool {
	l := strings.ToLower(q)
	for _, w := range words {
		if strings.Contains(l, w) {
			return true
		}
	}
	return false
}

func isWeatherQ(q string) bool { return hasAny(q, weatherWords) }

// khoWords: câu về xe / kho → dùng dữ liệu kho, không tra web.
var khoWords = []string{"xe", "kiện", "chuyến", "kho", "tài xế", "bàn giao", "tuyến", "ca ", "cồng kềnh", "bao rã", "trễ"}

// mustWebWords: chủ đề chắc chắn cần tin trên mạng.
var mustWebWords = []string{"giá vàng", "giá xăng", "giá dầu", "tỷ giá", "tỉ giá", "đô la", "usd", "chứng khoán", "bitcoin",
	"bóng đá", "tỉ số", "tỷ số", "lịch thi đấu", "ai thắng", "vô địch", "xổ số", "xsmt", "xsmb", "tin tức", "tin mới", "giá "}

// needsLive: câu hỏi cần thông tin đang thay đổi → cho AI tra web.
func needsLive(q string) bool {
	if needsWeb(q) {
		return true
	}
	if hasAny(q, khoWords) {
		return false
	}
	return isWeatherQ(q) || hasAny(q, liveWords)
}

// needsWeb: bắt buộc phải có kết quả tra web (không thì đổi AI).
func needsWeb(q string) bool {
	if hasAny(q, mustWebWords) {
		return true
	}
	f := foldVi(q) // gõ thiếu / sai dấu: "gia xẮng", "ty gia"
	for _, w := range mustWebWords {
		if len([]rune(w)) >= 6 && strings.Contains(w, " ") && strings.Contains(f, foldVi(w)) {
			return true
		}
	}
	return false
}

var (
	weatherMu    sync.Mutex
	weatherCache struct {
		key  string
		at   time.Time
		text string
	}
)

var wmoVi = map[int]string{
	0: "trời quang", 1: "ít mây", 2: "có mây", 3: "nhiều mây, âm u", 45: "sương mù", 48: "sương mù",
	51: "mưa phùn nhẹ", 53: "mưa phùn", 55: "mưa phùn dày", 56: "mưa phùn lạnh", 57: "mưa phùn lạnh",
	61: "mưa nhỏ", 63: "mưa vừa", 65: "mưa to", 66: "mưa lạnh", 67: "mưa lạnh to",
	80: "mưa rào nhẹ", 81: "mưa rào", 82: "mưa rào rất to", 95: "dông", 96: "dông kèm mưa đá", 99: "dông mạnh, mưa đá",
}

func wmoText(c int) string {
	if t, ok := wmoVi[c]; ok {
		return t
	}
	return fmt.Sprintf("mã %d", c)
}

// weatherBlock: "[THỜI TIẾT …]" hiện tại + 12 giờ tới; lỗi mạng → "" (bot nói không có số liệu).
func weatherBlock(cfg Config, now time.Time) string {
	place, lat, lon := cfg.weatherSpot()
	key := fmt.Sprintf("%.3f,%.3f", lat, lon)
	weatherMu.Lock()
	if weatherCache.key == key && now.Sub(weatherCache.at) < weatherTTL {
		t := weatherCache.text
		weatherMu.Unlock()
		return t
	}
	weatherMu.Unlock()
	url := fmt.Sprintf("%s?latitude=%.4f&longitude=%.4f&current=temperature_2m,apparent_temperature,relative_humidity_2m,precipitation,weather_code,wind_speed_10m"+
		"&hourly=temperature_2m,precipitation_probability,precipitation,weather_code&forecast_hours=12"+
		"&daily=weather_code,temperature_2m_max,temperature_2m_min,precipitation_probability_max,precipitation_sum,wind_speed_10m_max"+
		"&forecast_days=7&timezone=Asia%%2FHo_Chi_Minh",
		weatherBase, lat, lon)
	code, data, err := httpJSONTimeout("GET", url, nil, nil, 8*time.Second)
	if err != nil || code != 200 {
		logf("[thời tiết] không lấy được: %v (http %d)", err, code)
		return ""
	}
	t := weatherText(place, data)
	if t != "" {
		weatherMu.Lock()
		weatherCache.key, weatherCache.at, weatherCache.text = key, now, t
		weatherMu.Unlock()
	}
	return t
}

func weatherText(place string, data []byte) string {
	var r struct {
		Current struct {
			Time string  `json:"time"`
			Temp float64 `json:"temperature_2m"`
			Feel float64 `json:"apparent_temperature"`
			Hum  float64 `json:"relative_humidity_2m"`
			Rain float64 `json:"precipitation"`
			Code int     `json:"weather_code"`
			Wind float64 `json:"wind_speed_10m"`
		} `json:"current"`
		Hourly struct {
			Time []string  `json:"time"`
			Temp []float64 `json:"temperature_2m"`
			Prob []float64 `json:"precipitation_probability"`
			Rain []float64 `json:"precipitation"`
			Code []int     `json:"weather_code"`
		} `json:"hourly"`
		Daily struct {
			Time []string  `json:"time"`
			Code []int     `json:"weather_code"`
			Max  []float64 `json:"temperature_2m_max"`
			Min  []float64 `json:"temperature_2m_min"`
			Prob []float64 `json:"precipitation_probability_max"`
			Sum  []float64 `json:"precipitation_sum"`
			Wind []float64 `json:"wind_speed_10m_max"`
		} `json:"daily"`
	}
	if json.Unmarshal(data, &r) != nil || r.Current.Time == "" {
		return ""
	}
	c := r.Current
	var b strings.Builder
	b.WriteString(fmt.Sprintf("[THỜI TIẾT %s — số liệu thật lúc %s]\n", strings.ToUpper(place), hhmm(c.Time)))
	b.WriteString(fmt.Sprintf("Bây giờ: %s, %.0f°C (cảm giác %.0f°C), độ ẩm %.0f%%, gió %.0f km/h, mưa %.1f mm/giờ\n",
		wmoText(c.Code), c.Temp, c.Feel, c.Hum, c.Wind, c.Rain))
	b.WriteString("12 giờ tới (giờ: trời, nhiệt độ, khả năng mưa):\n")
	h := r.Hourly
	for i := range h.Time {
		if i >= len(h.Temp) || i >= len(h.Prob) || i >= len(h.Code) {
			break
		}
		b.WriteString(fmt.Sprintf("%s: %s, %.0f°C, mưa %.0f%%\n", hhmm(h.Time[i]), wmoText(h.Code[i]), h.Temp[i], h.Prob[i]))
	}
	d := r.Daily
	if len(d.Time) > 0 {
		b.WriteString("Dự báo theo ngày (ngày: trời, thấp–cao, khả năng mưa, lượng mưa, gió mạnh nhất):\n")
		for i := range d.Time {
			if i >= len(d.Code) || i >= len(d.Max) || i >= len(d.Min) || i >= len(d.Prob) || i >= len(d.Sum) {
				break
			}
			wind := 0.0
			if i < len(d.Wind) {
				wind = d.Wind[i]
			}
			b.WriteString(fmt.Sprintf("%s: %s, %.0f–%.0f°C, mưa %.0f%%, %.1f mm, gió %.0f km/h\n",
				dayLabel(d.Time[i], i), wmoText(d.Code[i]), d.Min[i], d.Max[i], d.Prob[i], d.Sum[i], wind))
		}
	}
	return b.String()
}

// dayLabel: "Hôm nay (CN 29/11)", "Ngày mai (T2 30/11)", "T3 01/12".
func dayLabel(iso string, i int) string {
	t, err := time.Parse("2006-01-02", iso)
	if err != nil {
		return iso
	}
	wd := []string{"CN", "T2", "T3", "T4", "T5", "T6", "T7"}[t.Weekday()]
	l := wd + " " + t.Format("02/01")
	switch i {
	case 0:
		return "Hôm nay (" + l + ")"
	case 1:
		return "Ngày mai (" + l + ")"
	case 2:
		return "Ngày kia (" + l + ")"
	}
	return l
}

func hhmm(iso string) string {
	if i := strings.Index(iso, "T"); i >= 0 && len(iso) >= i+6 {
		return iso[i+1 : i+6]
	}
	return iso
}
