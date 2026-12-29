package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

// AI trả lời "hiện dần từng chữ" (2.63.0).
//
// Phía AI: Gemini / Claude / Groq gửi câu trả lời theo dòng SSE ("data: {...}"); mỗi mẩu chữ mới
// gọi r.OnText(toàn bộ chữ đã có). Câu cần tra web vẫn đi đường cũ (không stream) cho chắc.
// Stream hỏng trước khi có chữ nào → hỏi lại kiểu cũ, người dùng không thấy khác gì.
//
// Phía Telegram (aiStreamer):
//   - chat riêng: sendMessageDraft — bản nháp động, xong thì sendMessage bản chính (draft tự biến mất).
//   - nhóm: Telegram chưa cho draft → câu dài thì gửi 1 tin rồi sửa dần (giãn cách, có giới hạn số lần sửa
//     để không lấn tin báo xe); câu ngắn trả lời một lần như cũ.

const (
	streamPrivateGap  = 700 * time.Millisecond // chat riêng: cập nhật bản nháp tối đa ~1,4 lần/giây
	streamGroupGap    = 2500 * time.Millisecond
	streamGroupWait   = 3 * time.Second // nhóm: AI chạy quá chừng này mà câu còn dài mới bắt đầu hiện dần
	streamGroupMinLen = 120             // …và đã có ít nhất bấy nhiêu ký tự
	streamGroupEdits  = 8               // nhóm: tối đa bấy nhiêu lần sửa / 1 câu trả lời
	streamTgTimeout   = 10 * time.Second
	streamCursor      = " ✍️"
)

// ------------------------------------------------------------------ đọc SSE (lõi, test được)

// sseEach: đọc luồng SSE, gọi fn với phần sau "data:" của từng sự kiện. fn trả false → dừng.
func sseEach(r io.Reader, fn func(data []byte) bool) error {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 4<<20)
	for sc.Scan() {
		line := sc.Bytes()
		if !bytes.HasPrefix(line, []byte("data:")) {
			continue
		}
		d := bytes.TrimSpace(line[5:])
		if len(d) == 0 || string(d) == "[DONE]" {
			continue
		}
		if !fn(d) {
			return nil
		}
	}
	return sc.Err()
}

// geminiDelta: một mẩu stream Gemini → chữ (bỏ phần "suy nghĩ"), đã tra Google chưa, token, lý do dừng.
func geminiDelta(d []byte) (text string, searched bool, in, out int64, finish string) {
	var c struct {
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
		UsageMetadata struct {
			Prompt   int64 `json:"promptTokenCount"`
			Cand     int64 `json:"candidatesTokenCount"`
			Thoughts int64 `json:"thoughtsTokenCount"`
		} `json:"usageMetadata"`
	}
	if json.Unmarshal(d, &c) != nil {
		return
	}
	if len(c.Candidates) > 0 {
		for _, p := range c.Candidates[0].Content.Parts {
			if !p.Thought {
				text += p.Text
			}
		}
		finish = c.Candidates[0].FinishReason
		searched = len(c.Candidates[0].GroundingMetadata.Queries) > 0
	}
	return text, searched, c.UsageMetadata.Prompt, c.UsageMetadata.Cand + c.UsageMetadata.Thoughts, finish
}

// claudeDelta: sự kiện stream Claude → chữ mới, token vào/ra (message_start / message_delta).
func claudeDelta(d []byte) (text string, in, out int64, errMsg string) {
	var e struct {
		Type  string `json:"type"`
		Delta struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"delta"`
		Message struct {
			Usage struct {
				In int64 `json:"input_tokens"`
			} `json:"usage"`
		} `json:"message"`
		Usage struct {
			Out int64 `json:"output_tokens"`
		} `json:"usage"`
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(d, &e) != nil {
		return
	}
	switch e.Type {
	case "content_block_delta":
		if e.Delta.Type == "text_delta" {
			text = e.Delta.Text
		}
	case "message_start":
		in = e.Message.Usage.In
	case "message_delta":
		out = e.Usage.Out
	case "error":
		errMsg = e.Error.Message
	}
	return
}

// groqDelta: mẩu stream kiểu OpenAI (Groq) → chữ mới, token (Groq gửi ở mẩu cuối trong x_groq.usage).
func groqDelta(d []byte) (text string, in, out int64) {
	var c struct {
		Choices []struct {
			Delta struct {
				Content string `json:"content"`
			} `json:"delta"`
		} `json:"choices"`
		XGroq struct {
			Usage struct {
				In  int64 `json:"prompt_tokens"`
				Out int64 `json:"completion_tokens"`
			} `json:"usage"`
		} `json:"x_groq"`
		Usage struct {
			In  int64 `json:"prompt_tokens"`
			Out int64 `json:"completion_tokens"`
		} `json:"usage"`
	}
	if json.Unmarshal(d, &c) != nil {
		return
	}
	if len(c.Choices) > 0 {
		text = c.Choices[0].Delta.Content
	}
	in, out = c.Usage.In+c.XGroq.Usage.In, c.Usage.Out+c.XGroq.Usage.Out
	return
}

// ------------------------------------------------------------------ gọi AI kiểu stream

// aiPostStream: POST rồi đọc SSE. Lỗi HTTP trả như aiPostT (404 → errModelGone, khác 200 → aiHTTPError).
func aiPostStream(url string, headers map[string]string, body interface{}, timeout time.Duration, fn func(d []byte) bool) error {
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequest("POST", url, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := (&http.Client{Timeout: timeout}).Do(req)
	if err != nil {
		err = hideErr(err)
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == 404 {
		return errModelGone
	}
	if resp.StatusCode != 200 {
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		var e struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		_ = json.Unmarshal(data, &e)
		return aiHTTPError{resp.StatusCode, clip(e.Error.Message, 200)}
	}
	return sseEach(resp.Body, fn)
}

// streamable: câu này có hiện dần được không (câu tra web giữ đường cũ: công cụ tra chạy lâu, kết quả lạ).
func streamable(r aiRequest) bool { return r.OnText != nil && !r.Search }

// streamCollect: gom chữ từ stream, báo OnText; got = đã có chữ (stream hỏng sau đó thì không hỏi lại kiểu cũ).
type streamCollect struct {
	r   aiRequest
	b   strings.Builder
	got bool
}

func (s *streamCollect) add(t string) {
	if t == "" {
		return
	}
	s.b.WriteString(t)
	s.got = true
	s.r.OnText(s.b.String())
}

// fallBack: stream hỏng mà CHƯA có chữ → hỏi lại kiểu cũ. Lỗi HTTP (sai key, hết lượt, model mất)
// thì kiểu cũ cũng hỏng y vậy, trừ lỗi 400 (có thể do tham số stream) → vẫn thử kiểu cũ.
func (s *streamCollect) fallBack(err error) bool {
	if err == nil || s.got {
		return false
	}
	s.resetUsage()
	var he aiHTTPError
	if errors.As(err, &he) {
		return he.Code == 400
	}
	if transient(err) { // chờ lâu mà không có chữ nào: hỏi lại kiểu cũ cũng chờ y vậy → để AI khác trả lời
		return false
	}
	return !errors.Is(err, errModelGone)
}

// resetUsage: hỏi lại kiểu cũ → bỏ số token stream đã ghi (kiểu cũ tự cộng), tránh đếm 2 lần.
func (s *streamCollect) resetUsage() {
	if s.r.Usage != nil {
		*s.r.Usage = aiUsage{}
	}
}

func (g geminiAI) stream(r aiRequest, body map[string]interface{}, hdr map[string]string) (ans string, ok bool, err error) {
	s := &streamCollect{r: r}
	finish := ""
	err = aiPostStream(geminiBase+"/v1beta/models/"+g.model+":streamGenerateContent?alt=sse", hdr, body, geminiChatWait(r), func(d []byte) bool {
		t, _, in, out, f := geminiDelta(d)
		if r.Usage != nil && (in > 0 || out > 0) { // Gemini gửi tổng dồn → lấy số mới nhất
			r.Usage.In, r.Usage.Out = in, out
		}
		if f != "" {
			finish = f
		}
		s.add(t)
		return true
	})
	if s.fallBack(err) {
		logf("[ai] Gemini hiện dần lỗi (%v) → hỏi kiểu cũ", err)
		return "", false, nil
	}
	if err != nil {
		return "", true, err
	}
	if strings.TrimSpace(s.b.String()) == "" {
		s.resetUsage()
		if finish == "MAX_TOKENS" {
			return "", true, errors.New("Gemini nghĩ quá lâu, hết lượt chữ (MAX_TOKENS)")
		}
		return "", false, nil // rỗng (bị chặn…) → kiểu cũ báo lỗi rõ hơn
	}
	return s.b.String(), true, nil
}

func (c claudeAI) stream(r aiRequest, body map[string]interface{}) (ans string, ok bool, err error) {
	s := &streamCollect{r: r}
	sb := map[string]interface{}{"stream": true}
	for k, v := range body {
		sb[k] = v
	}
	var apiErr string
	err = aiPostStream(claudeBase+"/v1/messages", claudeHeaders(c.key), sb, aiTimeout, func(d []byte) bool {
		t, in, out, em := claudeDelta(d)
		if r.Usage != nil {
			r.Usage.In += in
			if out > 0 {
				r.Usage.Out = out
			}
		}
		if em != "" {
			apiErr = em
			return false
		}
		s.add(t)
		return true
	})
	if err == nil && apiErr != "" {
		err = aiHTTPError{529, clip(apiErr, 200)} // lỗi giữa chừng (thường là quá tải) → coi như lỗi tạm
	}
	if s.fallBack(err) {
		logf("[ai] Claude hiện dần lỗi (%v) → hỏi kiểu cũ", err)
		return "", false, nil
	}
	if err != nil {
		return "", true, err
	}
	if strings.TrimSpace(s.b.String()) == "" {
		s.resetUsage()
		return "", false, nil
	}
	return s.b.String(), true, nil
}

func (g groqAI) stream(r aiRequest, body map[string]interface{}) (ans string, ok bool, err error) {
	s := &streamCollect{r: r}
	sb := map[string]interface{}{"stream": true}
	for k, v := range body {
		sb[k] = v
	}
	err = aiPostStream(groqBase+"/chat/completions", groqHeaders(g.key), sb, groqTimeout, func(d []byte) bool {
		t, in, out := groqDelta(d)
		if r.Usage != nil {
			r.Usage.In += in
			r.Usage.Out += out
		}
		s.add(t)
		return true
	})
	if s.fallBack(err) {
		logf("[ai] Groq hiện dần lỗi (%v) → hỏi kiểu cũ", err)
		return "", false, nil
	}
	if err != nil {
		return "", true, err
	}
	if strings.TrimSpace(s.b.String()) == "" {
		s.resetUsage()
		return "", false, nil
	}
	return s.b.String(), true, nil
}

// ------------------------------------------------------------------ hiện lên Telegram

// streamText: chữ đang viết dở → chữ hiện (bỏ ** markdown, cắt cho vừa 1 tin).
func streamText(partial string) string {
	t := strings.TrimSpace(strings.ReplaceAll(partial, "**", ""))
	return clip(t, 3500)
}

// aiStreamer: nhận chữ đang viết (OnText, gọi từ luồng đọc AI) và đẩy lên Telegram ở 1 luồng riêng,
// giãn cách — luồng đọc AI không bao giờ chờ mạng Telegram.
type aiStreamer struct {
	token, chat string
	thread      int
	replyTo     int
	private     bool
	start       time.Time
	send        func(method string, p map[string]interface{}) (json.RawMessage, error)

	mu      sync.Mutex
	latest  string
	kick    chan struct{}
	done    chan struct{}
	stopped chan struct{}

	// chỉ luồng đẩy dùng (đến khi stopped đóng)
	shown   string
	msgID   int64 // nhóm: tin đang sửa dần
	edits   int
	drafted bool
}

func newAIStreamer(cfg Config, t chatTarget, replyTo int, now time.Time) *aiStreamer {
	s := &aiStreamer{token: cfg.TelegramToken, chat: t.chat, thread: t.thread, replyTo: replyTo,
		private: !strings.HasPrefix(t.chat, "-"), start: now,
		send: func(method string, p map[string]interface{}) (json.RawMessage, error) {
			return tgQuick(cfg.TelegramToken, method, p)
		},
		kick: make(chan struct{}, 1), done: make(chan struct{}), stopped: make(chan struct{})}
	go s.loop()
	return s
}

// OnText: gắn vào aiRequest.OnText.
func (s *aiStreamer) OnText(full string) {
	s.mu.Lock()
	s.latest = full
	s.mu.Unlock()
	select {
	case s.kick <- struct{}{}:
	default:
	}
}

func (s *aiStreamer) gap() time.Duration {
	if s.private {
		return streamPrivateGap
	}
	return streamGroupGap
}

func (s *aiStreamer) loop() {
	defer close(s.stopped)
	var last time.Time
	for {
		select {
		case <-s.done:
			return
		case <-s.kick:
		}
		if w := s.gap() - time.Since(last); w > 0 {
			select {
			case <-s.done:
				return
			case <-time.After(w):
			}
		}
		s.mu.Lock()
		txt := streamText(s.latest)
		s.mu.Unlock()
		if txt == "" || txt == s.shown {
			continue
		}
		last = time.Now()
		s.push(txt)
	}
}

// push: đẩy 1 lần (chỉ luồng loop gọi).
func (s *aiStreamer) push(txt string) {
	if s.private {
		p := map[string]interface{}{"chat_id": s.chat, "draft_id": s.draftID(), "text": txt + streamCursor}
		if s.thread > 0 {
			p["message_thread_id"] = s.thread
		}
		if _, err := s.send("sendMessageDraft", p); err == nil {
			s.shown, s.drafted = txt, true
		}
		return
	}
	if s.edits >= streamGroupEdits {
		return
	}
	if s.msgID == 0 {
		if time.Since(s.start) < streamGroupWait || len([]rune(txt)) < streamGroupMinLen {
			return // câu ngắn / AI trả lời nhanh → gửi 1 lần lúc xong như cũ
		}
		aiSendSlot(s.chat)
		p := map[string]interface{}{"chat_id": s.chat, "text": txt + streamCursor, "disable_web_page_preview": true}
		if s.thread > 0 {
			p["message_thread_id"] = s.thread
		}
		if s.replyTo > 0 {
			p["reply_parameters"] = map[string]interface{}{"message_id": s.replyTo, "allow_sending_without_reply": true}
		}
		res, err := s.send("sendMessage", p)
		var r struct {
			ID int64 `json:"message_id"`
		}
		if err == nil && json.Unmarshal(res, &r) == nil && r.ID > 0 {
			s.msgID, s.shown = r.ID, txt
		}
		return
	}
	p := map[string]interface{}{"chat_id": s.chat, "message_id": s.msgID, "text": txt + streamCursor, "disable_web_page_preview": true}
	if _, err := s.send("editMessageText", p); err == nil {
		s.shown = txt
		s.edits++
	}
}

func (s *aiStreamer) draftID() int64 {
	if s.replyTo > 0 {
		return int64(s.replyTo)
	}
	return s.start.UnixNano()%1_000_000_000 + 1
}

// stop: dừng đẩy, chờ luồng đẩy xong. Trả id tin nhóm đang sửa dần (0 = chưa có tin nào).
func (s *aiStreamer) stop() int64 {
	select {
	case <-s.done:
	default:
		close(s.done)
	}
	<-s.stopped
	return s.msgID
}

// finish: bản trả lời cuối (HTML). Nhóm đã có tin sửa dần → sửa thành bản cuối (lỗi định dạng thì gửi chữ thường);
// không thì trả false để gửi tin mới như cũ (chat riêng: tin mới thay bản nháp).
func (s *aiStreamer) finish(cfg Config, html string) bool {
	id := s.stop()
	if id == 0 {
		return false
	}
	p := map[string]interface{}{"chat_id": s.chat, "message_id": id, "text": clip(html, 3800),
		"parse_mode": "HTML", "disable_web_page_preview": true}
	_, err := s.send("editMessageText", p)
	if err != nil && strings.Contains(err.Error(), "parse") {
		delete(p, "parse_mode")
		p["text"] = clip(htmlToPlain(html), 3800)
		_, err = s.send("editMessageText", p)
	}
	if err != nil && !strings.Contains(err.Error(), "not modified") {
		logf("[ai] Sửa tin trả lời lần cuối lỗi: %v → gửi tin mới", err)
		return false
	}
	rememberDel(cfg, "ai", s.chat, id, time.Now())
	return true
}

// tgQuick: gọi Telegram 1 lần, không thử lại (hiện dần: lỡ 1 nhịp thì nhịp sau bù, không được làm chậm câu trả lời).
func tgQuick(token, method string, params map[string]interface{}) (json.RawMessage, error) {
	code, data, err := httpJSONTimeout("POST", tgBase+"/bot"+token+"/"+method, nil, params, streamTgTimeout)
	if err != nil {
		return nil, err
	}
	var resp struct {
		Result      json.RawMessage `json:"result"`
		Ok          bool            `json:"ok"`
		Description string          `json:"description"`
	}
	_ = json.Unmarshal(data, &resp)
	if code != 200 || !resp.Ok {
		return nil, fmt.Errorf("Telegram: %s (http %d)", resp.Description, code)
	}
	return resp.Result, nil
}
