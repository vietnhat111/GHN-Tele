package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestNeedsLive(t *testing.T) {
	for _, q := range []string{"Tr đang mưa hay tạnh rứa bot", "giá vàng hôm nay", "tối nay Việt Nam đá với ai", "trời có lạnh không"} {
		if !needsLive(q) {
			t.Errorf("%q phải cần tra thông tin mới", q)
		}
	}
	for _, q := range []string{"1vs1 k bot", "kể chuyện cười đi", "xe nào sắp đến"} {
		if needsLive(q) {
			t.Errorf("%q không cần tra", q)
		}
	}
	if !isWeatherQ("Tr đang mưa hay tạnh") || isWeatherQ("giá vàng") {
		t.Error("nhận câu hỏi thời tiết sai")
	}
}

func TestWeatherBlock(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.RawQuery, "latitude=16.4637") {
			t.Errorf("mặc định phải lấy Huế: %s", r.URL.RawQuery)
		}
		_, _ = w.Write([]byte(`{"current":{"time":"2026-11-29T17:45","temperature_2m":22.4,"apparent_temperature":24.1,"relative_humidity_2m":93,"precipitation":1.2,"weather_code":61,"wind_speed_10m":9},
"hourly":{"time":["2026-11-29T18:00","2026-11-29T19:00"],"temperature_2m":[22,21.5],"precipitation_probability":[80,35],"precipitation":[1,0],"weather_code":[63,3]},
"daily":{"time":["2026-11-29","2026-11-30"],"weather_code":[61,80],"temperature_2m_max":[24,25.2],"temperature_2m_min":[21,20.6],"precipitation_probability_max":[100,70],"precipitation_sum":[12.3,4],"wind_speed_10m_max":[15,12]}}`))
	}))
	defer srv.Close()
	old := weatherBase
	weatherBase = srv.URL
	defer func() { weatherBase = old; weatherCache.key = "" }()
	weatherCache.key = ""
	b := weatherBlock(Config{}, time.Now())
	for _, w := range []string{"THỜI TIẾT HUẾ", "lúc 17:45", "Bây giờ: mưa nhỏ, 22°C", "18:00: mưa vừa, 22°C, mưa 80%", "19:00: nhiều mây, âm u", "Ngày mai (T2 30/11): mưa rào nhẹ, 21–25°C, mưa 70%, 4.0 mm"} {
		if !strings.Contains(b, w) {
			t.Errorf("thiếu %q:\n%s", w, b)
		}
	}
}

func TestGeminiSearchToolAndFallback(t *testing.T) {
	var bodies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		bodies = append(bodies, string(b))
		if strings.Contains(string(b), "google_search") {
			w.WriteHeader(400)
			_, _ = w.Write([]byte(`{"error":{"message":"Search Grounding is not supported."}}`))
			return
		}
		_, _ = w.Write([]byte(`{"candidates":[{"content":{"parts":[{"text":"ok"}]}}]}`))
	}))
	defer srv.Close()
	old := geminiBase
	geminiBase = srv.URL
	defer func() { geminiBase = old }()
	ans, err := (geminiAI{"k", "gemini-2.5-flash"}).ask(aiRequest{Prompt: "x", Search: true})
	if err != nil || ans != "ok" || len(bodies) != 2 || !strings.Contains(bodies[0], "google_search") {
		t.Fatalf("có Search phải gửi google_search, bị từ chối thì hỏi lại không tra: %v %d", err, len(bodies))
	}
	bodies = nil
	_, _ = (geminiAI{"k", "gemini-2.5-flash"}).ask(aiRequest{Prompt: "x"})
	if strings.Contains(bodies[0], "google_search") {
		t.Error("câu thường không được tra Google")
	}
}

func TestLiveQuestionGeminiFirst(t *testing.T) {
	g, _ := sealSecret("AIza-gemini-key-123456789")
	c, _ := sealSecret("sk-ant-claude-123456789")
	cfg := Config{GeminiKey: g, ClaudeKey: c}
	l, err := aiProvidersLive(cfg, "tính tổng giá vàng hôm nay", false, "", true)
	if err != nil || l[0].key != "gemini" {
		t.Fatalf("câu cần tra phải hỏi Gemini trước: %v %v", err, l)
	}
}

func TestSystemPromptAnswersAnything(t *testing.T) {
	p := aiSystemPrompt(Config{})
	if !strings.Contains(p, "HỎI GÌ CŨNG TRẢ LỜI") || !strings.Contains(p, "1vs1") || !strings.Contains(p, "[THỜI TIẾT]") {
		t.Error("prompt phải cho trả lời ngoài chuyện kho + dùng số liệu thời tiết")
	}
}
