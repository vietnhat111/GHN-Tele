package main

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// ---------------------------------------------------------------- Gemini

type geminiAI struct{ key, model string }

func (g geminiAI) name() string { return "Gemini" }

func (g geminiAI) ask(r aiRequest) (string, error) {
	parts := []map[string]interface{}{{"text": r.Prompt}}
	if r.Image != nil {
		parts = append(parts, map[string]interface{}{"inline_data": map[string]string{
			"mime_type": r.Image.Mime, "data": base64.StdEncoding.EncodeToString(r.Image.Data)}})
	}
	body := map[string]interface{}{
		"systemInstruction": map[string]interface{}{"parts": []map[string]string{{"text": r.System}}},
		"contents":          []map[string]interface{}{{"role": "user", "parts": parts}},
		// model Gemini mới "suy nghĩ" trước khi trả lời và phần suy nghĩ ăn vào maxOutputTokens
		// → để rộng, độ dài câu trả lời do lời dặn trong prompt giữ ngắn
		"generationConfig": map[string]interface{}{"maxOutputTokens": max(r.MaxToken, 8192),
			"thinkingConfig": geminiThinking(g.model)},
	}
	if r.Patient || r.Think {
		body["generationConfig"].(map[string]interface{})["thinkingConfig"] = geminiThinkMore(g.model)
	}
	url := geminiBase + "/v1beta/models/" + g.model + ":generateContent"
	hdr := map[string]string{"x-goog-api-key": g.key}
	if streamable(r) {
		if ans, ok, err := g.stream(r, body, hdr); ok {
			return ans, err
		}
	}
	timeout := geminiTimeout
	if r.Think {
		timeout = geminiSearchTimeout
	}
	if r.Patient {
		timeout = geminiPatientWait
	}
	useSearch := r.Search && !webOff("gemini", time.Now())
	if useSearch {
		body["tools"] = []map[string]interface{}{{"google_search": map[string]interface{}{}}}
		timeout = geminiSearchTimeout
	}
	data, err := aiPostT(url, hdr, body, timeout)
	var he aiHTTPError
	if useSearch && errors.As(err, &he) && (he.Code == 400 || he.Code == 403 || he.Code == 429) {
		// gói miễn phí không cho tra Google (thường báo 429 hết hạn mức) → hỏi lại không tra
		msg := he.Msg
		delete(body, "tools")
		timeout = geminiTimeout
		data, err = aiPostT(url, hdr, body, timeout)
		if err == nil {
			// không tra thì chạy được → lỗi là do công cụ tra Google: tạm nghỉ tra 6 tiếng
			r.note("Gemini: key này không tra Google được (http %d: %s)", he.Code, clip(msg, 100))
			setWebOff("gemini", time.Now())
		}
	}
	if errors.As(err, &he) && he.Code == 400 && strings.Contains(strings.ToLower(he.Msg), "think") {
		// model không nhận kiểu chỉnh "suy nghĩ" này → gửi lại mặc định
		delete(body["generationConfig"].(map[string]interface{}), "thinkingConfig")
		data, err = aiPostT(url, hdr, body, timeout)
	}
	if err != nil {
		return "", err
	}
	var resp struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text    string `json:"text"`
					Thought bool   `json:"thought"`
				} `json:"parts"`
			} `json:"content"`
			FinishReason      string `json:"finishReason"`
			GroundingMetadata struct {
				Queries []string `json:"webSearchQueries"`
			} `json:"groundingMetadata"`
		} `json:"candidates"`
		PromptFeedback struct {
			BlockReason string `json:"blockReason"`
		} `json:"promptFeedback"`
		UsageMetadata struct {
			Prompt   int64 `json:"promptTokenCount"`
			Cand     int64 `json:"candidatesTokenCount"`
			Thoughts int64 `json:"thoughtsTokenCount"`
		} `json:"usageMetadata"`
	}
	if err := json.Unmarshal(data, &resp); err != nil {
		return "", err
	}
	if r.Usage != nil {
		r.Usage.In += resp.UsageMetadata.Prompt
		r.Usage.Out += resp.UsageMetadata.Cand + resp.UsageMetadata.Thoughts
	}
	var b strings.Builder
	finish := ""
	if len(resp.Candidates) > 0 { // chỉ dùng câu trả lời đầu
		c := resp.Candidates[0]
		for _, p := range c.Content.Parts {
			if !p.Thought {
				b.WriteString(p.Text)
			}
		}
		finish = c.FinishReason
		if q := c.GroundingMetadata.Queries; len(q) > 0 {
			logf("[ai] Gemini đã tra Google: %s", clip(strings.Join(q, " | "), 200))
			if r.Usage != nil {
				r.Usage.Searched = true
			}
		}
	}
	if strings.TrimSpace(b.String()) == "" {
		switch {
		case resp.PromptFeedback.BlockReason != "":
			return "", errors.New("Gemini chặn câu hỏi (" + resp.PromptFeedback.BlockReason + ")")
		case finish == "MAX_TOKENS":
			return "", errors.New("Gemini nghĩ quá lâu, hết lượt chữ (MAX_TOKENS)")
		case finish != "":
			return "", errors.New("Gemini không trả lời (" + finish + ")")
		}
		return "", errors.New("Gemini trả về rỗng")
	}
	return b.String(), nil
}

// geminiThinkMore: câu cần chau chuốt, không gấp → nghĩ kỹ hơn.
func geminiThinkMore(model string) map[string]interface{} {
	if strings.HasPrefix(model, "gemini-2") {
		return map[string]interface{}{"thinkingBudget": 2048}
	}
	return map[string]interface{}{"thinkingLevel": "medium"}
}

// geminiChatWait: tám chuyện mà quá ngần này chưa xong thì chuyển AI khác, đừng bắt người hỏi đợi.
func geminiChatWait(r aiRequest) time.Duration {
	if r.Think || r.Image != nil {
		return geminiTimeout
	}
	return geminiQuick
}

// geminiThinking: chat trong nhóm không cần nghĩ sâu → nghĩ ít, trả lời nhanh.
func geminiThinking(model string) map[string]interface{} {
	if strings.HasPrefix(model, "gemini-2") {
		return map[string]interface{}{"thinkingBudget": 0}
	}
	return map[string]interface{}{"thinkingLevel": "low"}
}

var geminiVerRe = regexp.MustCompile(`gemini-(\d+(?:\.\d+)?)-flash$`)

// geminiPickModel: chọn Flash mới nhất (không lite/tts/live/preview…).
func geminiPickModel(key string) (string, error) {
	code, data, err := httpJSONTimeout("GET", geminiBase+"/v1beta/models?pageSize=1000",
		map[string]string{"x-goog-api-key": key}, nil, 30*time.Second)
	if err != nil {
		return "", err
	}
	if code != 200 {
		var e struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		_ = json.Unmarshal(data, &e)
		return "", aiHTTPError{code, clip(e.Error.Message, 200)}
	}
	var resp struct {
		Models []struct {
			Name    string   `json:"name"`
			Methods []string `json:"supportedGenerationMethods"`
		} `json:"models"`
	}
	_ = json.Unmarshal(data, &resp)
	best, bestV := "", -1.0
	for _, m := range resp.Models {
		id := strings.TrimPrefix(m.Name, "models/")
		ok := false
		for _, x := range m.Methods {
			ok = ok || x == "generateContent"
		}
		mm := geminiVerRe.FindStringSubmatch(id)
		if !ok || mm == nil {
			continue
		}
		if v, _ := strconv.ParseFloat(mm[1], 64); v > bestV {
			best, bestV = id, v
		}
	}
	if best == "" {
		best = defGeminiModel
	}
	return best, nil
}
