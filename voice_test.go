package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestVoiceFlow(t *testing.T) {
	f, cfg := setupAI(t)
	var whisper int32
	var audioMu sync.Mutex // máy chủ giả ghi trong luồng riêng, test đọc ở luồng chính
	var lastAudioV string
	lastAudio := func() string { audioMu.Lock(); defer audioMu.Unlock(); return lastAudioV }
	gq := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/audio/transcriptions") {
			_ = r.ParseMultipartForm(1 << 20)
			fl, _, _ := r.FormFile("file")
			b, _ := io.ReadAll(fl)
			audioMu.Lock()
			lastAudioV = string(b) + "|" + r.FormValue("language") + "|" + r.FormValue("model")
			audioMu.Unlock()
			atomic.AddInt32(&whisper, 1) // tăng SAU khi ghi xong, để test chờ đếm rồi đọc là thấy bản mới
			text := "bot ơi hôm nay mấy xe"
			if strings.Contains(string(b), "JPEG") && r.Header.Get("X-Quiet") != "" {
				text = ""
			}
			_ = json.NewEncoder(w).Encode(map[string]string{"text": text})
			return
		}
		w.WriteHeader(404)
	}))
	defer gq.Close()
	old := groqBase
	groqBase = gq.URL
	defer func() { groqBase = old }()

	gk, _ := sealSecret("AIzaGEMINI-test-key-1234567890")
	qk, _ := sealSecret("gsk_test")
	cfg.AIEnabled, cfg.GeminiKey, cfg.GeminiModel, cfg.GroqKey = true, gk, "gemini-3.8-flash", qk
	_ = saveCfg(cfg)
	grp := tgChat{ID: json.RawMessage(`-100`), Type: "supergroup"}
	u := &tgUser{ID: json.RawMessage(`7`), FirstName: "Hiếu"}
	now := time.Now()

	// tin thoại trong nhóm, có "bot ơi" → chép lời bằng Groq → Gemini trả lời, ghi lại lời đã nghe
	handleMessage(cfg, &tgIncoming{MessageID: 1, Chat: grp, From: u, Date: now.Unix(),
		Voice: &tgVoice{FileID: "v1", Duration: 4, MimeType: "audio/ogg", FileSize: 9000}}, now)
	waitFor(t, f, func() bool { return strings.Contains(strings.Join(f.sent, "\n"), "«bot ơi hôm nay mấy xe»") })
	if atomic.LoadInt32(&whisper) != 1 || !strings.Contains(lastAudio(), "|vi|whisper-large-v3-turbo") {
		t.Errorf("chép lời tiếng Việt bằng Whisper: %q", lastAudio())
	}
	if lines := chatRecent("-100", 10, 9999, now); len(lines) == 0 || !strings.Contains(lines[0].Text, "🎤 bot ơi hôm nay mấy xe") {
		t.Errorf("lời thoại vào nhật ký trò chuyện: %+v", lines)
	}
	// video tròn (bấm nhầm nút camera) cũng nghe được phần tiếng
	handleMessage(cfg, &tgIncoming{MessageID: 9, Chat: grp, From: &tgUser{ID: json.RawMessage(`11`), FirstName: "Bình"}, Date: now.Unix(),
		VideoNote: &tgVoice{FileID: "vn1", Duration: 6, FileSize: 400000}}, now)
	waitFor(t, f, func() bool { return atomic.LoadInt32(&whisper) == 2 })
	if !strings.Contains(lastAudio(), "|vi|") {
		t.Error("video tròn → chép lời")
	}
	// tin thoại quá dài khi gọi trực tiếp (trả lời tin bot) → báo dài quá
	reply := &tgIncoming{From: &tgUser{ID: json.RawMessage(`999`), IsBot: true}}
	handleMessage(cfg, &tgIncoming{MessageID: 2, Chat: grp, From: &tgUser{ID: json.RawMessage(`8`), FirstName: "Duy"}, Date: now.Unix(), ReplyTo: reply,
		Voice: &tgVoice{FileID: "v2", Duration: 95}}, now)
	waitFor(t, f, func() bool { return strings.Contains(strings.Join(f.sent, "\n"), "tối đa 1 phút") })

	// không có Groq: tin thoại thường trong nhóm KHÔNG đem đi chép lời (đỡ tốn lượt)
	cfg.GroqKey = ""
	_ = saveCfg(cfg)
	before := atomic.LoadInt32(&whisper)
	handleMessage(cfg, &tgIncoming{MessageID: 3, Chat: grp, From: &tgUser{ID: json.RawMessage(`9`), FirstName: "An"}, Date: now.Unix(),
		Voice: &tgVoice{FileID: "v3", Duration: 5}}, now)
	time.Sleep(50 * time.Millisecond)
	if atomic.LoadInt32(&whisper) != before {
		t.Error("không có Groq → không nghe tin thoại thường")
	}
}
