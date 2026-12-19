package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestSSEEachAndDeltas(t *testing.T) {
	in := "event: x\ndata: {\"a\":1}\n\n: ping\ndata: [DONE]\ndata:  {\"b\":2} \n"
	var got []string
	if err := sseEach(strings.NewReader(in), func(d []byte) bool { got = append(got, string(d)); return true }); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != `{"a":1}` || got[1] != `{"b":2}` {
		t.Fatalf("sse: %q", got)
	}
	txt, searched, inT, outT, fin := geminiDelta([]byte(`{"candidates":[{"content":{"parts":[{"text":"nghĩ","thought":true},{"text":"Chào"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":10,"candidatesTokenCount":3,"thoughtsTokenCount":2}}`))
	if txt != "Chào" || searched || inT != 10 || outT != 5 || fin != "STOP" {
		t.Errorf("gemini: %q %v %d %d %q", txt, searched, inT, outT, fin)
	}
	if c, _, _, _ := claudeDelta([]byte(`{"type":"content_block_delta","delta":{"type":"text_delta","text":"xe"}}`)); c != "xe" {
		t.Errorf("claude: %q", c)
	}
	if _, _, _, em := claudeDelta([]byte(`{"type":"error","error":{"message":"Overloaded"}}`)); em != "Overloaded" {
		t.Errorf("claude lỗi: %q", em)
	}
	if g, _, _ := groqDelta([]byte(`{"choices":[{"delta":{"content":"ok"}}]}`)); g != "ok" {
		t.Errorf("groq: %q", g)
	}
}

func sseServer(t *testing.T, chunks []string, hits *int) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*hits++
		var body map[string]interface{}
		_ = json.NewDecoder(r.Body).Decode(&body)
		stream := strings.Contains(r.URL.String(), "alt=sse") || body["stream"] == true
		if !stream {
			fmt.Fprint(w, `{"candidates":[{"content":{"parts":[{"text":"kiểu cũ"}]}}],"choices":[{"message":{"content":"kiểu cũ"}}]}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		for _, c := range chunks {
			fmt.Fprintf(w, "data: %s\n\n", c)
			w.(http.Flusher).Flush()
		}
	}))
}

func TestGeminiStreamCallsOnText(t *testing.T) {
	hits := 0
	srv := sseServer(t, []string{
		`{"candidates":[{"content":{"parts":[{"text":"Hôm nay "}]}}]}`,
		`{"candidates":[{"content":{"parts":[{"text":"có 5 xe."}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":7,"candidatesTokenCount":4}}`,
	}, &hits)
	defer srv.Close()
	old := geminiBase
	geminiBase = srv.URL
	defer func() { geminiBase = old }()
	var seen []string
	u := &aiUsage{}
	ans, err := geminiAI{"k", "m"}.ask(aiRequest{Prompt: "x", Usage: u, OnText: func(s string) { seen = append(seen, s) }})
	if err != nil || ans != "Hôm nay có 5 xe." || hits != 1 {
		t.Fatalf("stream: %q %v hits=%d", ans, err, hits)
	}
	if len(seen) != 2 || seen[0] != "Hôm nay " || seen[1] != ans {
		t.Errorf("OnText phải nhận chữ dồn dần: %q", seen)
	}
	if u.In != 7 || u.Out != 4 {
		t.Errorf("token: %+v", *u)
	}
	// câu tra web → không stream (đường cũ)
	seen = nil
	if ans, _ := (geminiAI{"k", "m"}).ask(aiRequest{Prompt: "x", Search: true, OnText: func(s string) { seen = append(seen, s) }}); ans != "kiểu cũ" || len(seen) != 0 {
		t.Errorf("tra web giữ kiểu cũ: %q %q", ans, seen)
	}
}

func TestGroqStreamEmptyFallsBack(t *testing.T) {
	hits := 0
	srv := sseServer(t, nil, &hits) // stream không ra chữ nào → hỏi lại kiểu cũ
	defer srv.Close()
	old := groqBase
	groqBase = srv.URL
	defer func() { groqBase = old }()
	ans, err := groqAI{"k", "m"}.ask(aiRequest{Prompt: "x", OnText: func(string) {}})
	if err != nil || ans != "kiểu cũ" || hits != 2 {
		t.Fatalf("rỗng → kiểu cũ: %q %v hits=%d", ans, err, hits)
	}
}

func TestStreamCollectFallBack(t *testing.T) {
	s := &streamCollect{r: aiRequest{OnText: func(string) {}}}
	if !s.fallBack(errors.New("read: connection reset")) || !s.fallBack(aiHTTPError{400, "stream"}) {
		t.Error("lỗi mạng / 400 trước khi có chữ → hỏi kiểu cũ")
	}
	if s.fallBack(aiHTTPError{429, "quota"}) || s.fallBack(errModelGone) {
		t.Error("hết lượt / model mất → không hỏi lại vô ích")
	}
	s.add("a")
	if s.fallBack(errors.New("reset")) {
		t.Error("đã hiện chữ rồi → không hỏi lại kiểu cũ (để chuyển AI khác)")
	}
}

type fakeTg struct {
	mu    sync.Mutex
	calls []string
	texts []string
}

func (f *fakeTg) send(method string, p map[string]interface{}) (json.RawMessage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, method)
	f.texts = append(f.texts, fmt.Sprint(p["text"]))
	if method == "sendMessage" {
		return json.RawMessage(`{"message_id":77}`), nil
	}
	return json.RawMessage(`true`), nil
}

func (f *fakeTg) snapshot() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string{}, f.calls...)
}

func testStreamer(chat string, start time.Time, f *fakeTg) *aiStreamer {
	s := &aiStreamer{chat: chat, replyTo: 5, private: !strings.HasPrefix(chat, "-"), start: start, send: f.send,
		kick: make(chan struct{}, 1), done: make(chan struct{}), stopped: make(chan struct{})}
	go s.loop()
	return s
}

func TestStreamerPrivateDrafts(t *testing.T) {
	f := &fakeTg{}
	s := testStreamer("123", time.Now(), f)
	s.OnText("Chào **anh**")
	time.Sleep(100 * time.Millisecond)
	if s.finish(Config{}, "xong") {
		t.Error("chat riêng: không có tin sửa dần → gửi tin mới")
	}
	c := f.snapshot()
	if len(c) != 1 || c[0] != "sendMessageDraft" || f.texts[0] != "Chào anh"+streamCursor {
		t.Errorf("bản nháp: %v %q", c, f.texts)
	}
}

func TestStreamerGroupShortAnswerNoMessage(t *testing.T) {
	f := &fakeTg{}
	s := testStreamer("-100", time.Now(), f)
	s.OnText("Ngắn thôi.")
	time.Sleep(50 * time.Millisecond)
	if s.finish(Config{}, "Ngắn thôi.") || len(f.snapshot()) != 0 {
		t.Errorf("câu ngắn trong nhóm: gửi 1 lần như cũ, không hiện dần: %v", f.snapshot())
	}
}

func TestStreamerGroupLongAnswerEdits(t *testing.T) {
	defer botTestDir(t)()
	f := &fakeTg{}
	s := testStreamer("-100", time.Now().Add(-10*time.Second), f) // AI đã chạy lâu
	long := strings.Repeat("xe vào kho ", 20)
	s.OnText(long)
	time.Sleep(100 * time.Millisecond)
	if !s.finish(Config{}, "<b>bản cuối</b>") {
		t.Fatal("nhóm: đã có tin sửa dần → sửa thành bản cuối")
	}
	c := f.snapshot()
	if len(c) != 2 || c[0] != "sendMessage" || c[1] != "editMessageText" || f.texts[1] != "<b>bản cuối</b>" {
		t.Errorf("nhóm: %v %q", c, f.texts)
	}
	s.stop() // gọi lại lần nữa không được treo
}
