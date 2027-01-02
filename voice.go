package main

// 🎤 Tin nhắn thoại: chép lời ra chữ (Groq Whisper — nhanh, miễn phí; không có thì Gemini nghe),
// rồi xử lý như tin chữ: gọi "bot ơi …" trong tin thoại / trả lời tin của bot / nhắn riêng → AI trả lời.

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"mime/multipart"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	voiceMaxSec   = 60
	voiceMaxBytes = 12 << 20 // video tròn 1 phút ~ 5–10 MB
	voicePerHour  = 120      // chép lời tối đa / giờ (cả nhóm)
)

var (
	voiceMu  sync.Mutex
	voiceLog []time.Time
)

func voiceAllow(now time.Time) bool {
	voiceMu.Lock()
	defer voiceMu.Unlock()
	var keep []time.Time
	for _, t := range voiceLog {
		if now.Sub(t) < time.Hour {
			keep = append(keep, t)
		}
	}
	if len(keep) >= voicePerHour {
		voiceLog = keep
		return false
	}
	voiceLog = append(keep, now)
	return true
}

// groqTranscribe: Whisper trên Groq (gửi tệp dạng multipart).
func groqTranscribe(key string, audio []byte, fname string) (string, error) {
	var last error
	for _, model := range []string{"whisper-large-v3-turbo", "whisper-large-v3"} {
		var buf bytes.Buffer
		w := multipart.NewWriter(&buf)
		_ = w.WriteField("model", model)
		_ = w.WriteField("language", "vi")
		_ = w.WriteField("response_format", "json")
		fw, _ := w.CreateFormFile("file", fname)
		_, _ = fw.Write(audio)
		_ = w.Close()
		req, _ := http.NewRequest("POST", groqBase+"/audio/transcriptions", &buf)
		req.Header.Set("Authorization", "Bearer "+key)
		req.Header.Set("Content-Type", w.FormDataContentType())
		resp, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
		if err != nil {
			err = hideErr(err)
			last = err
			continue
		}
		var r struct {
			Text  string `json:"text"`
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&r)
		resp.Body.Close()
		if resp.StatusCode == 200 {
			return strings.TrimSpace(r.Text), nil
		}
		last = aiHTTPError{resp.StatusCode, clip(r.Error.Message, 200)}
		if resp.StatusCode != 400 && resp.StatusCode != 404 {
			break // chỉ lỗi "model không có" mới thử model khác
		}
	}
	return "", last
}

// geminiTranscribe: Gemini nghe tệp âm thanh rồi chép lời.
func geminiTranscribe(key, model string, audio []byte, mime string) (string, error) {
	body := map[string]interface{}{
		"contents": []map[string]interface{}{{"role": "user", "parts": []map[string]interface{}{
			{"text": "Chép lại NGUYÊN VĂN lời nói tiếng Việt trong đoạn ghi âm. Chỉ trả về lời nói, không thêm gì khác. Không nghe rõ thì trả về chuỗi rỗng."},
			{"inline_data": map[string]string{"mime_type": mime, "data": base64.StdEncoding.EncodeToString(audio)}},
		}}},
		"generationConfig": map[string]interface{}{"maxOutputTokens": 2048, "thinkingConfig": geminiThinking(model)},
	}
	data, err := aiPostT(geminiBase+"/v1beta/models/"+model+":generateContent", map[string]string{"x-goog-api-key": key}, body, geminiTimeout)
	if err != nil {
		return "", err
	}
	var r struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text    string `json:"text"`
					Thought bool   `json:"thought"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	_ = json.Unmarshal(data, &r)
	var b strings.Builder
	if len(r.Candidates) > 0 { // chỉ dùng câu trả lời đầu
		for _, p := range r.Candidates[0].Content.Parts {
			if !p.Thought {
				b.WriteString(p.Text)
			}
		}
	}
	return strings.TrimSpace(b.String()), nil
}

func transcribe(cfg Config, audio []byte, mime string, now time.Time) (string, error) {
	var errs []string
	if k, err := openSecret(cfg.GroqKey); err == nil && k != "" && !aiIsBad("groq-voice", now) {
		fname := "voice.ogg"
		if strings.HasPrefix(mime, "video/") {
			fname = "video.mp4"
		}
		t, err := groqTranscribe(k, audio, fname)
		if err == nil {
			aiRecordCall("groq", aiUsage{}, true, now)
			return t, nil
		}
		if transient(err) {
			aiMarkBad("groq-voice", now)
		}
		errs = append(errs, "Groq: "+err.Error())
	}
	if k, err := openSecret(cfg.GeminiKey); err == nil && k != "" {
		m := cfg.GeminiModel
		if m == "" {
			m = defGeminiModel
		}
		t, err := geminiTranscribe(k, m, audio, mime)
		if err == nil {
			aiRecordCall("gemini", aiUsage{}, true, now)
			return t, nil
		}
		errs = append(errs, "Gemini: "+err.Error())
	}
	if len(errs) == 0 {
		return "", errors.New("cần key Groq hoặc Gemini để nghe tin thoại")
	}
	return "", errors.New(strings.Join(errs, " · "))
}

// handleVoice: tin thoại trong nhóm / chat riêng. true = đã nhận xử lý.
func handleVoice(cfg Config, m *tgIncoming, now time.Time) bool {
	if m.Voice == nil && m.VideoNote != nil { // video tròn → nghe phần tiếng
		v := *m.VideoNote
		v.MimeType = "video/mp4"
		m.Voice = &v
	}
	if m.Voice == nil || m.From == nil || m.From.IsBot {
		return false
	}
	chatID := rawIDString(m.Chat.ID)
	if !cfg.AIEnabled {
		chatAdd(chatID, chatLine{Name: m.From.name(), Text: "[🎤 tin thoại]"}, now)
		return true
	}
	id, _ := botIdentity()
	direct := (m.Chat.Type == "private" && chatID == cfg.TelegramPersonal) ||
		(m.ReplyTo != nil && m.ReplyTo.From != nil && id != "" && rawIDString(m.ReplyTo.From.ID) == id)
	hasGroq := cfg.GroqKey != ""
	t := chatTarget{chat: chatID, thread: m.MessageThreadID}
	// không gọi trực tiếp và không có Groq (chép lời rẻ) → không nghe tin thoại thường trong nhóm
	if !direct && !hasGroq {
		chatAdd(chatID, chatLine{Name: m.From.name(), Text: "[🎤 tin thoại]"}, now)
		return true
	}
	if m.Voice.Duration > voiceMaxSec || m.Voice.FileSize > voiceMaxBytes {
		if direct {
			aiReply(cfg, t, m.MessageID, "🎤 Tin thoại dài quá, em nghe tối đa 1 phút thôi anh ơi 😅")
		}
		return true
	}
	if !voiceAllow(now) {
		if direct {
			aiReply(cfg, t, m.MessageID, "🎤 Giờ này em nghe nhiều quá rồi, anh gõ chữ giúp em nha!")
		}
		return true
	}
	aiWG.Add(1)
	safeGo("tin thoại", func() {
		defer aiWG.Done()
		audio, err := tgDownload(cfg.TelegramToken, m.Voice.FileID, voiceMaxBytes)
		if err == nil {
			mime := m.Voice.MimeType
			if mime == "" {
				mime = "audio/ogg"
			}
			var text string
			text, err = transcribe(cfg, audio, mime, now)
			if err == nil && text != "" {
				chatAdd(chatID, chatLine{Name: m.From.name(), Text: "🎤 " + text}, now)
				m2 := *m
				m2.Voice, m2.VideoNote, m2.Text, m2.heard = nil, nil, text, text
				maybeAI(cfg, &m2, now)
				return
			}
			if err == nil {
				err = errors.New("không nghe rõ")
			}
		}
		logf("[🎤] Không chép được lời: %v", err)
		if direct {
			msg := "🎤 Em nghe không rõ, anh nói lại hoặc gõ chữ giúp em nha!"
			if isOwner(cfg, m.From) && chatID == cfg.TelegramPersonal {
				msg += "\n\n🔧 <i>" + esc(clip(err.Error(), 300)) + "</i>"
			}
			aiReply(cfg, t, m.MessageID, msg)
		}
	})
	return true
}
