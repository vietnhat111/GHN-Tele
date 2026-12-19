package main

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"
)

// ---------------------------------------------------------------- Claude

type claudeAI struct{ key, model string }

func (c claudeAI) name() string { return "Claude" }

func claudeHeaders(key string) map[string]string {
	return map[string]string{"x-api-key": key, "anthropic-version": "2023-06-01"}
}

func (c claudeAI) ask(r aiRequest) (string, error) {
	var content []map[string]interface{}
	if r.Image != nil {
		content = append(content, map[string]interface{}{"type": "image", "source": map[string]string{
			"type": "base64", "media_type": r.Image.Mime, "data": base64.StdEncoding.EncodeToString(r.Image.Data)}})
	}
	content = append(content, map[string]interface{}{"type": "text", "text": r.Prompt})
	body := map[string]interface{}{
		"model": c.model, "max_tokens": r.MaxToken, "system": r.System,
		"messages": []map[string]interface{}{{"role": "user", "content": content}},
	}
	if streamable(r) {
		if ans, ok, err := c.stream(r, body); ok {
			return ans, err
		}
	}
	if r.Search {
		// công cụ tra web chạy phía Anthropic (tính vào tín dụng API)
		body["tools"] = []map[string]interface{}{{"type": "web_search_20250305", "name": "web_search", "max_uses": 3,
			"user_location": map[string]string{"type": "approximate", "country": "VN", "timezone": "Asia/Ho_Chi_Minh"}}}
	}
	data, err := aiPost(claudeBase+"/v1/messages", claudeHeaders(c.key), body)
	var he aiHTTPError
	if r.Search && errors.As(err, &he) && he.Code == 400 {
		r.note("Claude không tra web được: %s", clip(he.Msg, 160))
		delete(body, "tools")
		data, err = aiPost(claudeBase+"/v1/messages", claudeHeaders(c.key), body)
	}
	if err != nil {
		return "", err
	}
	var resp struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		Usage struct {
			In  int64 `json:"input_tokens"`
			Out int64 `json:"output_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(data, &resp); err != nil {
		return "", err
	}
	if r.Usage != nil {
		r.Usage.In += resp.Usage.In
		r.Usage.Out += resp.Usage.Out
	}
	var b strings.Builder
	for _, p := range resp.Content {
		switch p.Type {
		case "text":
			b.WriteString(p.Text)
		case "server_tool_use":
			if r.Usage != nil {
				r.Usage.Searched = true
			}
		}
	}
	if strings.TrimSpace(b.String()) == "" {
		return "", errors.New("Claude không trả lời")
	}
	return b.String(), nil
}

// claudePickModel: Sonnet mới nhất (danh sách trả về mới → cũ).
func claudePickModel(key string) (string, error) {
	code, data, err := httpJSONTimeout("GET", claudeBase+"/v1/models?limit=100", claudeHeaders(key), nil, 30*time.Second)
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
			ID        string `json:"id"`
			CreatedAt string `json:"created_at"`
		} `json:"data"`
	}
	_ = json.Unmarshal(data, &resp)
	sort.SliceStable(resp.Data, func(i, j int) bool { return resp.Data[i].CreatedAt > resp.Data[j].CreatedAt })
	for _, m := range resp.Data {
		if strings.Contains(m.ID, "sonnet") {
			return m.ID, nil
		}
	}
	return defClaudeModel, nil
}
