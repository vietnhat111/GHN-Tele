package main

// Groq — AI dự phòng miễn phí, rất nhanh (kiểu kết nối chuẩn OpenAI).
// Không đọc ảnh → câu có ảnh không gửi Groq. Groq hay gỡ model → tự dò model mới.

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"
)

var groqBase = "https://api.groq.com/openai/v1"

const (
	defGroqModel  = "openai/gpt-oss-120b"
	defGroqDaily  = 1000
	groqTemp      = 0.5 // cao hơn thì tiếng Việt dễ thành câu vô nghĩa
	thinkTemp     = 0.3 // bám nguồn, bớt bay bổng
	groqTimeout   = 25 * time.Second
	groqChatChars = 3000 // Groq miễn phí giới hạn token/phút → gửi ít trò chuyện hơn
)

func (c Config) groqDaily() int {
	if c.GroqDaily > 0 {
		return c.GroqDaily
	}
	return defGroqDaily
}

type groqAI struct{ key, model string }

func (g groqAI) name() string { return "Groq" }

func groqHeaders(key string) map[string]string {
	return map[string]string{"Authorization": "Bearer " + key}
}

func (g groqAI) ask(r aiRequest) (string, error) {
	prompt := r.Prompt
	if r.Short != "" {
		prompt = r.Short
	}
	body := map[string]interface{}{
		"model": g.model,
		"messages": []map[string]string{
			{"role": "system", "content": r.System},
			{"role": "user", "content": prompt},
		},
		"max_tokens":  max(r.MaxToken, 2048),
		"temperature": groqTemp,
	}
	if strings.Contains(g.model, "gpt-oss") {
		body["reasoning_effort"] = "medium" // nghĩ ít thì hay nói lẫn ai với ai
		if r.Fast {
			body["reasoning_effort"] = "low"
		}
	}
	if r.Think {
		body["temperature"] = thinkTemp
	}
	if streamable(r) {
		if ans, ok, err := g.stream(r, body); ok {
			if errors.Is(err, errModelGone) {
				return "", errModelGone
			}
			return ans, err
		}
	}
	if r.Search && webOff("groq", time.Now()) {
		r.note("Groq: tài khoản không dùng được model tra web (compound)")
	} else if r.Search {
		// Groq Compound: tự tra web (miễn phí trong hạn mức gói free)
		gone := 0
		defer func() {
			if gone == len(groqSearchModels) {
				setWebOff("groq", time.Now())
			}
		}()
		for _, m := range groqSearchModels {
			cb := map[string]interface{}{"model": m, "messages": body["messages"], "max_tokens": 2048, "temperature": 0.6}
			data, err := aiPostT(groqBase+"/chat/completions", groqHeaders(g.key), cb, groqSearchTimeout)
			if errors.Is(err, errModelGone) {
				gone++
				r.note("Groq %s: tài khoản không có / không được dùng model này", m)
				continue
			}
			if err != nil {
				r.note("Groq %s lỗi: %s", m, clip(err.Error(), 160))
				continue
			}
			ans, searched, e := groqParse(data, r)
			if e != nil {
				r.note("Groq %s: %v", m, e)
				continue
			}
			if !searched {
				r.note("Groq %s trả lời nhưng không tra web", m)
				continue
			}
			if r.Usage != nil {
				r.Usage.Searched = true
			}
			logf("[ai] Groq %s đã tra web", m)
			return ans, nil
		}
	}
	data, err := aiPostT(groqBase+"/chat/completions", groqHeaders(g.key), body, groqTimeout)
	var he aiHTTPError
	if errors.As(err, &he) && he.Code == 400 && strings.Contains(strings.ToLower(he.Msg), "reasoning") {
		delete(body, "reasoning_effort")
		data, err = aiPostT(groqBase+"/chat/completions", groqHeaders(g.key), body, groqTimeout)
	}
	if errors.As(err, &he) && he.Code == 400 && (strings.Contains(he.Msg, "decommissioned") || strings.Contains(he.Msg, "does not exist")) {
		return "", errModelGone
	}
	if err != nil {
		return "", err
	}
	ans, _, err := groqParse(data, r)
	return ans, err
}

var (
	groqSearchModels  = []string{"groq/compound-mini", "groq/compound"}
	groqSearchTimeout = 45 * time.Second
)

// groqParse: đọc câu trả lời; searched = Compound đã chạy công cụ tra web.
func groqParse(data []byte, r aiRequest) (string, bool, error) {
	var resp struct {
		Choices []struct {
			Message struct {
				Content       string            `json:"content"`
				ExecutedTools []json.RawMessage `json:"executed_tools"`
			} `json:"message"`
		} `json:"choices"`
		Usage struct {
			In  int64 `json:"prompt_tokens"`
			Out int64 `json:"completion_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(data, &resp); err != nil {
		return "", false, err
	}
	if r.Usage != nil {
		r.Usage.In += resp.Usage.In
		r.Usage.Out += resp.Usage.Out
	}
	if len(resp.Choices) == 0 || strings.TrimSpace(resp.Choices[0].Message.Content) == "" {
		return "", false, errors.New("Groq trả về rỗng")
	}
	m := resp.Choices[0].Message
	return m.Content, len(m.ExecutedTools) > 0, nil
}

// groqPrefer: thứ tự ưu tiên model chat (giỏi tiếng Việt, đủ nhanh). Không có thì lấy model chat có ngữ cảnh lớn nhất.
var groqPrefer = []string{"gpt-oss-120b", "llama-4-maverick", "qwen3", "llama-3.3-70b", "gpt-oss-20b", "llama-4-scout"}

var groqSkip = []string{"whisper", "tts", "guard", "embed", "playai", "compound", "orpheus", "distil", "allam", "safeguard"}

func groqPickModel(key string) (string, error) {
	code, data, err := httpJSONTimeout("GET", groqBase+"/models", groqHeaders(key), nil, 30*time.Second)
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
		Data []struct {
			ID      string `json:"id"`
			Active  *bool  `json:"active"`
			Context int    `json:"context_window"`
		} `json:"data"`
	}
	_ = json.Unmarshal(data, &resp)
	var ids []string
	ctx := map[string]int{}
	for _, m := range resp.Data {
		if m.Active != nil && !*m.Active {
			continue
		}
		l := strings.ToLower(m.ID)
		skip := false
		for _, s := range groqSkip {
			skip = skip || strings.Contains(l, s)
		}
		if !skip {
			ids = append(ids, m.ID)
			ctx[m.ID] = m.Context
		}
	}
	for _, want := range groqPrefer {
		for _, id := range ids {
			if strings.Contains(strings.ToLower(id), want) {
				return id, nil
			}
		}
	}
	if len(ids) == 0 {
		return defGroqModel, nil
	}
	sort.SliceStable(ids, func(i, j int) bool { return ctx[ids[i]] > ctx[ids[j]] })
	return ids[0], nil
}
