package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGivenName(t *testing.T) {
	for in, want := range map[string]string{"3076283_HIẾU NGUYỄN": "Hiếu", "3022131_ Nhật Lê": "Nhật", "Đỗ tiến Thành": "Thành", "Hồ Thiện Quang": "Quang",
		"Nguyễn Cửu": "Cửu", "Nguyễn Dương": "Dương", "Nam": "Nam"} {
		if s := callName(in); !strings.HasPrefix(s, "anh/chị "+want+" (") {
			t.Errorf("%q → %s", in, s)
		}
	}
}

func TestGripe(t *testing.T) {
	for _, q := range []string{"Hỏng rồi", "sai rồi bot", "bot ngu ri", "nói chi rứa", "Trật lất!", "xàm"} {
		if gripeNote(q, true) == "" {
			t.Errorf("%q là câu chê", q)
		}
	}
	for _, q := range []string{"hôm nay mấy xe", "xe hỏng rồi à", "sai số điện thoại của tài xế xe QB rồi bot", "chánh án là ai"} {
		if gripeNote(q, true) != "" {
			t.Errorf("%q không phải chê bot", q)
		}
	}
	if gripeNote("Hỏng rồi", false) != "" {
		t.Error("chê tin người khác thì kệ")
	}
}

// Gemini bận mà còn AI khác: thử bản nhẹ 1 lần rồi mới nhường.
func TestGeminiBusyTriesLite(t *testing.T) {
	var calls []string
	liteOK := true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.URL.Path)
		if strings.Contains(r.URL.Path, "lite") && liteOK {
			_, _ = w.Write([]byte(`{"candidates":[{"content":{"parts":[{"text":"dạ có em"}]}}]}`))
			return
		}
		w.WriteHeader(503)
	}))
	defer srv.Close()
	old := geminiBase
	geminiBase = srv.URL
	defer func() { geminiBase = old }()
	g := geminiAI{"k", "gemini-3.8-flash"}
	if s, err := askRobust(g, aiRequest{Prompt: "x"}, true); err != nil || s != "dạ có em" || len(calls) != 2 {
		t.Error(s, err, calls)
	}
	liteOK, calls = false, nil
	if _, err := askRobust(g, aiRequest{Prompt: "x"}, true); !transient(err) || len(calls) != 2 {
		t.Error(err, calls)
	}
}
