package main

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Kiểu dữ liệu Telegram nhận về (tin, nút bấm, tệp) và việc lấy tin mới.

// ---------------------------------------------------------------- chọn nơi nhận tin

type tgChat struct {
	ID        json.RawMessage `json:"id"`
	Type      string          `json:"type"`
	Title     string          `json:"title"`
	Username  string          `json:"username"`
	FirstName string          `json:"first_name"`
	LastName  string          `json:"last_name"`
}

func (c tgChat) isGroup() bool {
	return c.Type == "group" || c.Type == "supergroup" || c.Type == "channel"
}

func (c tgChat) kindVi() string {
	switch c.Type {
	case "group":
		return "nhóm"
	case "supergroup":
		return "nhóm lớn"
	case "channel":
		return "kênh"
	}
	return "cá nhân"
}

func (c tgChat) name() string {
	if strings.TrimSpace(c.Title) != "" {
		return c.Title
	}
	if c.Username != "" {
		return "@" + c.Username
	}
	if n := strings.TrimSpace(c.FirstName + " " + c.LastName); n != "" {
		return n
	}
	return "(không tên)"
}

type tgPhoto struct {
	FileID   string `json:"file_id"`
	FileSize int    `json:"file_size"`
	Width    int    `json:"width"`
}

type tgDoc struct {
	FileID   string `json:"file_id"`
	FileName string `json:"file_name"`
	MimeType string `json:"mime_type"`
	FileSize int    `json:"file_size"`
}

type tgSticker struct {
	FileID     string `json:"file_id"`
	Emoji      string `json:"emoji"`
	IsAnimated bool   `json:"is_animated"`
	IsVideo    bool   `json:"is_video"`
}

type tgIncoming struct {
	Photo           []tgPhoto   `json:"photo"`
	Document        *tgDoc      `json:"document"`
	Sticker         *tgSticker  `json:"sticker"`
	ReplyTo         *tgIncoming `json:"reply_to_message"`
	MessageID       int         `json:"message_id"`
	Date            int64       `json:"date"`
	From            *tgUser     `json:"from"`
	Text            string      `json:"text"`
	Caption         string      `json:"caption"`
	Album           string      `json:"media_group_id"`
	MessageThreadID int         `json:"message_thread_id"`
	Chat            tgChat      `json:"chat"`
	Voice           *tgVoice    `json:"voice"`
	VideoNote       *tgVoice    `json:"video_note"` // tin video tròn: nghe phần tiếng như tin thoại
	heard           string      // lời trong tin thoại (đã chép ra chữ) — không có trong JSON
}

type tgVoice struct {
	FileID   string `json:"file_id"`
	Duration int    `json:"duration"`
	MimeType string `json:"mime_type"`
	FileSize int    `json:"file_size"`
}

type tgUpdate struct {
	UpdateID    int64       `json:"update_id"`
	Message     *tgIncoming `json:"message"`
	Callback    *tgCallback `json:"callback_query"`
	ChannelPost *tgIncoming `json:"channel_post"`
}

// tgCallback: người dùng bấm nút dưới tin (inline keyboard).
type tgCallback struct {
	ID      string      `json:"id"`
	From    *tgUser     `json:"from"`
	Message *tgIncoming `json:"message"`
	Data    string      `json:"data"`
}

func rawIDString(raw json.RawMessage) string {
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return cleanChatID(s)
	}
	var n json.Number
	if err := json.Unmarshal(raw, &n); err == nil {
		return n.String()
	}
	return ""
}

func tgBotUsername(token string) string {
	code, data, err := httpJSON("GET", tgBase+"/bot"+token+"/getMe", nil, nil)
	if err != nil || code != 200 {
		return ""
	}
	var r struct {
		Ok     bool `json:"ok"`
		Result struct {
			Username string `json:"username"`
		} `json:"result"`
	}
	if json.Unmarshal(data, &r) != nil || !r.Ok {
		return ""
	}
	return r.Result.Username
}

func fetchTgUpdates(token string) ([]tgUpdate, error) {
	code, data, err := httpJSON("POST", tgBase+"/bot"+token+"/getUpdates", nil, map[string]interface{}{
		"limit":           100,
		"timeout":         0,
		"allowed_updates": []string{"message", "channel_post"},
	})
	if err != nil {
		return nil, err
	}
	var resp struct {
		Ok          bool       `json:"ok"`
		Description string     `json:"description"`
		Result      []tgUpdate `json:"result"`
	}
	if err := json.Unmarshal(data, &resp); err != nil {
		return nil, fmt.Errorf("Telegram trả về dữ liệu lạ (http %d): %s", code, truncate(string(data), 160))
	}
	if code != 200 || !resp.Ok {
		return nil, fmt.Errorf("Telegram: %s (http %d)", resp.Description, code)
	}
	return resp.Result, nil
}
