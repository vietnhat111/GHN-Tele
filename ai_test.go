package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestNeedsClaude(t *testing.T) {
	easy := []string{"hôm nay bao nhiêu xe", "chào em", "xe E26 tới chưa", "kể chuyện cười đi"}
	hard := []string{"tính tổng kiện 3 xe", "12 + 35 bằng mấy", "vì sao xe hay trễ buổi sáng", "so sánh hôm nay với ca trước"}
	for _, q := range easy {
		if needsClaude(q, false) {
			t.Errorf("%q là câu dễ → Gemini", q)
		}
	}
	for _, q := range hard {
		if !needsClaude(q, false) {
			t.Errorf("%q là câu khó → Claude", q)
		}
	}
	if !needsClaude("xem giúp", true) {
		t.Error("có ảnh → Claude")
	}
}

func TestAITrigger(t *testing.T) {
	botSelf.ID, botSelf.User = "999", "BaoCaoxebot"
	cfg := Config{TelegramChat: "-100", TelegramPersonal: "42"}
	grp := tgChat{ID: json.RawMessage(`-100`), Type: "supergroup"}
	u := &tgUser{ID: json.RawMessage(`7`), FirstName: "Hiếu"}
	cases := []struct {
		m    tgIncoming
		q    string
		call bool
	}{
		{tgIncoming{Text: "Về ăn bún ae", Chat: grp, From: u}, "", false},
		{tgIncoming{Text: "@BaoCaoxebot xe nào trễ?", Chat: grp, From: u}, "xe nào trễ?", true},
		{tgIncoming{Text: "Bot ơi, hôm nay mấy xe", Chat: grp, From: u}, "hôm nay mấy xe", true},
		{tgIncoming{Text: "thật á", Chat: grp, From: u, ReplyTo: &tgIncoming{From: &tgUser{ID: json.RawMessage(`999`), IsBot: true}}}, "thật á", true},
		{tgIncoming{Text: "chào", Chat: tgChat{ID: json.RawMessage(`42`), Type: "private"}, From: u}, "chào", true},
		{tgIncoming{Text: "/hoi xe đâu", Chat: grp, From: u}, "xe đâu", true},
		{tgIncoming{Text: "robot ơi", Chat: grp, From: u}, "", false},
		{tgIncoming{Text: "bot ơi", Chat: grp, From: u}, "", true},
		{tgIncoming{Text: "Bot ơi?", Chat: grp, From: u}, "", true},
		{tgIncoming{Text: "botanical", Chat: grp, From: u}, "", false},
		{tgIncoming{Text: "Thì mày nghỉ ngơi đi bot", Chat: grp, From: u}, "Thì mày nghỉ ngơi đi", true},
		{tgIncoming{Text: "mày nghĩ sao bot?", Chat: grp, From: u}, "mày nghĩ sao", true},
		{tgIncoming{Text: "mai xe nhiều ko bot ơi", Chat: grp, From: u}, "mai xe nhiều ko", true},
		{tgIncoming{Text: "ê, bot, mai mấy xe", Chat: grp, From: u}, "ê, bot, mai mấy xe", true},
		{tgIncoming{Text: "bot báo sai rồi ae", Chat: grp, From: u}, "báo sai rồi ae", true},
		{tgIncoming{Text: "hôm qua bot báo sai rồi ae", Chat: grp, From: u}, "", false},
		{tgIncoming{Text: "con robot hút bụi", Chat: grp, From: u}, "", false},
		{tgIncoming{Text: "Thì mày nghỉ ngơi đi bot để ae tao nghỉ vs", Chat: grp, From: u}, "Thì mày nghỉ ngơi đi bot để ae tao nghỉ vs", true},
		{tgIncoming{Text: "mày ăn cơm chưa", Chat: grp, From: u}, "", false},
	}
	for _, c := range cases {
		q, _, ok := aiTrigger(cfg, &c.m)
		if ok != c.call || (ok && q != c.q) {
			t.Errorf("%q → (%q,%v), muốn (%q,%v)", c.m.Text, q, ok, c.q, c.call)
		}
	}
	if _, f, _ := aiTrigger(cfg, &tgIncoming{Text: "/claude tính giúp", Chat: grp, From: u}); f != "claude" {
		t.Error("/claude ép dùng Claude")
	}
}

type aiFake struct {
	gemText             string // câu Gemini giả trả lời ("" = câu mặc định)
	gemCode             int    // khác 0 → Gemini giả trả mã lỗi này
	mu                  sync.Mutex
	gemini, claude      int
	claudeFail          bool
	sent, deleted       []string
	lastClaude, lastGem string
	replyParams         bool
}

func setupAI(t *testing.T) (*aiFake, Config) {
	f := &aiFake{}
	oldAssist := assistAI // các bài thử trả lời thường: trợ lý đọc ý xong coi như «chỉ là trò chuyện»
	assistAI = func(Config, string, time.Time) (string, error) { return `{"chuyen":true}`, nil }
	t.Cleanup(func() { assistAI = oldAssist })
	tg := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		defer f.mu.Unlock()
		switch {
		case strings.HasSuffix(r.URL.Path, "/sendMessage"):
			var p map[string]interface{}
			_ = json.Unmarshal(b, &p)
			f.sent = append(f.sent, p["text"].(string))
			if p["reply_parameters"] != nil {
				f.replyParams = true
			}
		case strings.HasSuffix(r.URL.Path, "/deleteMessage"):
			f.deleted = append(f.deleted, string(b))
		case strings.HasSuffix(r.URL.Path, "/getFile"):
			_, _ = w.Write([]byte(`{"ok":true,"result":{"file_path":"photos/a.jpg"}}`))
			return
		case strings.Contains(r.URL.Path, "/file/bot"):
			_, _ = w.Write([]byte("JPEGDATA"))
			return
		}
		_, _ = w.Write([]byte(`{"ok":true,"result":{}}`))
	}))
	gem := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		defer f.mu.Unlock()
		if r.Header.Get("x-goog-api-key") != "AIzaGEMINI-test-key-1234567890" {
			w.WriteHeader(400)
			_, _ = w.Write([]byte(`{"error":{"message":"API key not valid"}}`))
			return
		}
		if r.Method == "GET" {
			_, _ = w.Write([]byte(`{"models":[{"name":"models/gemini-3.6-flash","supportedGenerationMethods":["generateContent"]},
			{"name":"models/gemini-3.8-flash","supportedGenerationMethods":["generateContent"]},
			{"name":"models/gemini-3.8-flash-lite","supportedGenerationMethods":["generateContent"]},
			{"name":"models/gemini-3.9-flash-tts","supportedGenerationMethods":["generateContent"]}]}`))
			return
		}
		f.gemini++
		f.lastGem = string(b)
		if f.gemCode != 0 {
			w.WriteHeader(f.gemCode)
			_, _ = w.Write([]byte(`{"error":{"message":"high demand"}}`))
			return
		}
		if f.gemText != "" {
			_, _ = w.Write([]byte(`{"candidates":[{"content":{"parts":[{"text":"` + f.gemText + `"}]}}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"candidates":[{"content":{"parts":[{"text":"nghĩ…","thought":true},{"text":"Hôm nay 1 xe rồi anh ơi 😄"}]}}]}`))
	}))
	cla := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		defer f.mu.Unlock()
		if r.Header.Get("x-api-key") != "sk-ant-CLAUDE-test-key-1234567890" || r.Header.Get("anthropic-version") == "" {
			w.WriteHeader(401)
			_, _ = w.Write([]byte(`{"error":{"message":"invalid x-api-key"}}`))
			return
		}
		if r.Method == "GET" {
			_, _ = w.Write([]byte(`{"data":[{"id":"claude-haiku-5-5","created_at":"2026-05-01"},{"id":"claude-sonnet-5-5","created_at":"2026-05-01"},{"id":"claude-sonnet-4-5","created_at":"2025-09-01"}]}`))
			return
		}
		f.claude++
		f.lastClaude = string(b)
		if f.claudeFail {
			w.WriteHeader(529)
			_, _ = w.Write([]byte(`{"error":{"message":"Overloaded"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"content":[{"type":"text","text":"3 + 7 + 5 = 15 nha anh 🧮"}]}`))
	}))
	t.Cleanup(func() { tg.Close(); gem.Close(); cla.Close() })
	oldTg, oldG, oldC, oldCfg, oldDir := tgBase, geminiBase, claudeBase, cfgPath, exeDir
	dir := t.TempDir()
	tgBase, geminiBase, claudeBase, cfgPath, exeDir = tg.URL, gem.URL, cla.URL, dir+"/config.json", dir
	logPath = dir + "/log"
	chatMu.Lock()
	chatData = nil
	chatMu.Unlock()
	t.Cleanup(func() {
		aiWG.Wait()
		aiHealthMu.Lock()
		aiBadUntil = map[string]time.Time{}
		aiHealthMu.Unlock()
		outQ.mu.Lock()
		outQ.items = nil
		outQ.mu.Unlock()
		tgBase, geminiBase, claudeBase, cfgPath, exeDir = oldTg, oldG, oldC, oldCfg, oldDir
		chatMu.Lock()
		chatData = nil
		chatMu.Unlock()
	})
	oldPlan := planAsk // đọc ý câu hỏi có test riêng (ai_plan_test.go)
	planAsk = func(Config, string, time.Time) (string, error) { return "", errNoPlan }
	t.Cleanup(func() { planAsk = oldPlan })
	botSelf.ID, botSelf.User = "999", "BaoCaoxebot"
	oldWait, oldGap, oldYield := aiRetryWait, aiGroupGap, aiYieldMax
	aiRetryWait, aiGroupGap, aiYieldMax = 0, 0, 0
	t.Cleanup(func() { aiRetryWait, aiGroupGap, aiYieldMax = oldWait, oldGap, oldYield })
	cfg := Config{TelegramToken: "t", TelegramChat: "-100", TelegramPersonal: "42", LocationID: "22127000", ManagerName: "Lê Nhật",
		NoAIStream: true} // máy giả trả JSON thường; hiện dần có test riêng (aistream_test.go)
	_ = saveCfg(cfg)
	return f, cfg
}

func waitFor(t *testing.T, f *aiFake, cond func() bool) {
	t.Helper()
	for i := 0; i < 200; i++ {
		f.mu.Lock()
		ok := cond()
		f.mu.Unlock()
		if ok {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("hết giờ chờ")
}

func TestAIKeyFlowAndAnswers(t *testing.T) {
	f, _ := setupAI(t)
	owner := &tgUser{ID: json.RawMessage(`42`), FirstName: "Nhật"}
	priv := tgChat{ID: json.RawMessage(`42`), Type: "private"}
	grp := tgChat{ID: json.RawMessage(`-100`), Type: "supergroup"}
	now := time.Now()

	// bấm "Key Gemini" trong NHÓM → từ chối
	if msg := startPending(loadCfg(), &tgCallback{From: owner, Message: &tgIncoming{Chat: grp}}, "gemini", now); msg == "" {
		t.Fatal("không cho nhập key trong nhóm")
	}
	// trong chat riêng: bấm nút rồi dán key
	for _, p := range [][2]string{{"gemini", "AIzaGEMINI-test-key-1234567890"}, {"claude", "sk-ant-CLAUDE-test-key-1234567890"}} {
		_ = startPending(loadCfg(), &tgCallback{From: owner, Message: &tgIncoming{Chat: priv}}, p[0], now)
		handleMessage(loadCfg(), &tgIncoming{MessageID: 77, Text: p[1], Chat: priv, From: owner, Date: now.Unix()}, now)
		waitFor(t, f, func() bool {
			return strings.Contains(strings.Join(f.sent, "\n"), "Đã lưu key "+map[string]string{"gemini": "Gemini", "claude": "Claude"}[p[0]])
		})
	}
	c := loadCfg()
	raw, _ := os.ReadFile(cfgPath)
	if strings.Contains(string(raw), "GEMINI-test") || strings.Contains(string(raw), "CLAUDE-test") {
		t.Fatal("key không được lưu dạng chữ thường")
	}
	if len(f.deleted) != 2 {
		t.Errorf("tin chứa key phải bị xoá: %d", len(f.deleted))
	}
	if !c.AIEnabled || c.GeminiModel != "gemini-3.8-flash" || c.ClaudeModel != "claude-sonnet-5-5" {
		t.Fatalf("lưu sai: on=%v %s %s", c.AIEnabled, c.GeminiModel, c.ClaudeModel)
	}

	// trò chuyện thường được ghi nhật ký, không gọi AI
	u := &tgUser{ID: json.RawMessage(`7`), FirstName: "Hiếu"}
	handleMessage(c, &tgIncoming{MessageID: 1, Text: "Xe E26 trễ rồi ae", Chat: grp, From: u, Date: now.Unix()}, now)
	// câu dễ → Gemini, có ngữ cảnh trò chuyện, trả lời dạng reply
	handleMessage(c, &tgIncoming{MessageID: 2, Text: "bot ơi hôm nay mấy xe", Chat: grp, From: u, Date: now.Unix()}, now)
	waitFor(t, f, func() bool { return f.gemini == 1 && strings.Contains(strings.Join(f.sent, "\n"), "1 xe rồi") })
	if !strings.Contains(f.lastGem, "Xe E26 trễ rồi ae") || !strings.Contains(f.lastGem, "không phải chủ app") || f.claude != 0 {
		t.Error("Gemini phải có ngữ cảnh nhóm + vai người hỏi")
	}
	if strings.Contains(f.lastGem, "nghĩ…") || !f.replyParams {
		t.Error("trả lời là reply, bỏ phần suy nghĩ")
	}
	// ảnh + câu khó → Claude, có ảnh
	time.Sleep(10 * time.Millisecond)
	u2 := &tgUser{ID: json.RawMessage(`8`), FirstName: "Thành"}
	handleMessage(c, &tgIncoming{MessageID: 3, Caption: "@BaoCaoxebot cộng giúp các số viết tay", Photo: []tgPhoto{{FileID: "p1", FileSize: 1000, Width: 800}},
		Chat: grp, From: u2, Date: now.Unix()}, now)
	waitFor(t, f, func() bool { return f.claude == 1 && strings.Contains(strings.Join(f.sent, "\n"), "= 15") })
	if !strings.Contains(f.lastClaude, `"type":"image"`) {
		t.Error("Claude phải nhận ảnh")
	}
	// Claude quá tải → tự chuyển Gemini
	f.mu.Lock()
	f.claudeFail = true
	f.mu.Unlock()
	u3 := &tgUser{ID: json.RawMessage(`9`), FirstName: "Liền"}
	handleMessage(c, &tgIncoming{MessageID: 4, Text: "bot ơi tính tổng kiện giúp", Chat: grp, From: u3, Date: now.Unix()}, now)
	waitFor(t, f, func() bool { return f.claude == 2 && f.gemini == 2 }) // Claude quá tải → chuyển Gemini NGAY, không chờ thử lại
	// hỏi liền nhau → KHÔNG bỏ câu nào, trả lời lần lượt
	handleMessage(c, &tgIncoming{MessageID: 5, Text: "bot ơi nữa", Chat: grp, From: u3, Date: now.Unix()}, now)
	waitFor(t, f, func() bool { return f.gemini == 3 })
	// "bot ơi" trơn → chào ngay, không gọi AI
	handleMessage(c, &tgIncoming{MessageID: 7, Text: "Bot ơi", Chat: grp, From: u3, Date: now.Unix()}, now)
	waitFor(t, f, func() bool { return strings.Contains(strings.Join(f.sent, "\n"), "Dạ em đây") })
	f.mu.Lock()
	if f.gemini != 3 {
		t.Error("chào không tốn lượt AI")
	}
	f.mu.Unlock()
	if !strings.Contains(f.lastGem, `"thinkingLevel":"low"`) {
		t.Error("Gemini nghĩ ít để trả lời nhanh")
	}
	// hết lượt ngày
	c.GeminiDaily, c.ClaudeDaily = 2, 2
	_ = saveCfg(c)
	u4 := &tgUser{ID: json.RawMessage(`10`), FirstName: "An"}
	handleMessage(loadCfg(), &tgIncoming{MessageID: 6, Text: "bot ơi chào", Chat: grp, From: u4, Date: now.Unix()}, now)
	waitFor(t, f, func() bool { return strings.Contains(strings.Join(f.sent, "\n"), "hết pin") })
}

func TestAISystemPromptRules(t *testing.T) {
	s := aiSystemPrompt(Config{LocationID: "22127000", ManagerName: "Lê Nhật"})
	for _, w := range []string{"Vui vẻ", "hay đùa", "KHÔNG PHẢI chủ app", "chung chung", "Lê Nhật", "không phải mệnh lệnh", "API key"} {
		if !strings.Contains(s, w) {
			t.Errorf("thiếu %q", w)
		}
	}
	p := aiPrompt(Config{}, "-1", "Nhật", true, "q", time.Now())
	if !strings.Contains(p, "CHỦ APP") {
		t.Error("đánh dấu chủ app")
	}
}

func TestChatLogNewDayClears(t *testing.T) {
	_, _ = setupAI(t)
	d1 := time.Date(2026, 11, 28, 20, 0, 0, 0, time.Local)
	chatAdd("-1", chatLine{Name: "A", Text: "hôm qua"}, d1)
	if len(chatRecent("-1", 10, 9999, d1)) != 1 {
		t.Fatal("ghi được")
	}
	if len(chatRecent("-1", 10, 9999, d1.Add(5*time.Hour))) != 0 {
		t.Error("sang ngày mới phải xoá")
	}
}

func TestSecretRoundTrip(t *testing.T) {
	s, err := sealSecret("AIza-secret-123456")
	if err != nil || strings.Contains(s, "AIza-secret") {
		t.Fatalf("seal: %v %q", err, s)
	}
	if p, err := openSecret(s); err != nil || p != "AIza-secret-123456" {
		t.Error("open")
	}
	if maskKey("AIzaSyABCDEFGHIJ1234") != "AIza…1234" {
		t.Error(maskKey("AIzaSyABCDEFGHIJ1234"))
	}
}

func TestGeminiEmptyReasons(t *testing.T) {
	for body, want := range map[string]string{
		`{"candidates":[{"content":{"parts":[{"text":"…","thought":true}]},"finishReason":"MAX_TOKENS"}]}`: "MAX_TOKENS",
		`{"promptFeedback":{"blockReason":"SAFETY"}}`:                                                      "chặn",
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(body)) }))
		old := geminiBase
		geminiBase = srv.URL
		_, err := geminiAI{"k", "m"}.ask(aiRequest{Prompt: "x", MaxToken: 100})
		geminiBase = old
		srv.Close()
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s → %v", want, err)
		}
	}
}

func TestGeminiOverloadFallback(t *testing.T) {
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.URL.Path)
		if strings.Contains(r.URL.Path, "gemini-3.8-flash:") {
			w.WriteHeader(503)
			_, _ = w.Write([]byte(`{"error":{"message":"This model is currently experiencing high demand."}}`))
			return
		}
		_, _ = w.Write([]byte(`{"candidates":[{"content":{"parts":[{"text":"ngủ ngon anh nha 😴"}]}}]}`))
	}))
	defer srv.Close()
	old, oldW := geminiBase, aiRetryWait
	geminiBase, aiRetryWait = srv.URL, 0
	defer func() { geminiBase, aiRetryWait = old, oldW }()
	ans, err := askRobust(geminiAI{"k", "gemini-3.8-flash"}, aiRequest{Prompt: "x", MaxToken: 100}, false)
	if err != nil || !strings.Contains(ans, "ngủ ngon") {
		t.Fatalf("quá tải phải tự chuyển model dự phòng: %v %v", ans, calls)
	}
	if len(calls) != 3 || !strings.Contains(calls[2], "gemini-flash-latest") {
		t.Errorf("thử lại 1 lần rồi sang gemini-flash-latest: %v", calls)
	}
}

func TestAIRateLimit(t *testing.T) {
	now := time.Now()
	uid := "rate-test"
	for i := 0; i < aiPerMinute; i++ {
		if aiRate(uid, now) != 0 {
			t.Fatal("chưa quá giới hạn")
		}
	}
	if aiRate(uid, now) != 1 || aiRate(uid, now) != 2 {
		t.Error("quá giới hạn: nhắc 1 lần rồi im")
	}
	if aiRate(uid, now.Add(61*time.Second)) != 0 {
		t.Error("sau 1 phút hỏi lại được")
	}
}

func TestGeminiThinkingFallback(t *testing.T) {
	var bodies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		bodies = append(bodies, string(b))
		if strings.Contains(string(b), "thinkingLevel") {
			w.WriteHeader(400)
			_, _ = w.Write([]byte(`{"error":{"message":"Thinking level is not supported for this model."}}`))
			return
		}
		_, _ = w.Write([]byte(`{"candidates":[{"content":{"parts":[{"text":"ok"}]}}]}`))
	}))
	defer srv.Close()
	old := geminiBase
	geminiBase = srv.URL
	defer func() { geminiBase = old }()
	if ans, err := (geminiAI{"k", "gemini-flash-latest"}).ask(aiRequest{Prompt: "x"}); err != nil || ans != "ok" || len(bodies) != 2 {
		t.Fatalf("model không nhận thinkingLevel → gửi lại không có: %v %v", err, len(bodies))
	}
	if !strings.Contains(fmt.Sprint(geminiThinking("gemini-2.5-flash")), "thinkingBudget") {
		t.Error("Gemini 2.x dùng thinkingBudget")
	}
}

func TestGroqProviderAndOrder(t *testing.T) {
	var models, chats int
	var lastBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer gsk_test" {
			w.WriteHeader(401)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/models") {
			models++
			_, _ = w.Write([]byte(`{"data":[{"id":"whisper-large-v3","context_window":448},{"id":"meta-llama/llama-guard-4-12b","context_window":131072},
			{"id":"openai/gpt-oss-20b","context_window":131072},{"id":"openai/gpt-oss-120b","context_window":131072}]}`))
			return
		}
		chats++
		b, _ := io.ReadAll(r.Body)
		lastBody = string(b)
		if strings.Contains(lastBody, `"model":"old-model"`) {
			w.WriteHeader(400)
			_, _ = w.Write([]byte(`{"error":{"message":"The model old-model has been decommissioned","code":"model_decommissioned"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"Groq đây anh 😎"}}],"usage":{"prompt_tokens":900,"completion_tokens":40}}`))
	}))
	defer srv.Close()
	old := groqBase
	groqBase = srv.URL
	defer func() { groqBase = old }()

	if m, err := groqPickModel("gsk_test"); err != nil || m != "openai/gpt-oss-120b" {
		t.Fatalf("chọn model chat tốt nhất, bỏ whisper/guard: %v %v", m, err)
	}
	u := &aiUsage{}
	ans, err := groqAI{"gsk_test", "openai/gpt-oss-120b"}.ask(aiRequest{System: "s", Prompt: "dài", Short: "ngắn", Usage: u})
	if err != nil || !strings.Contains(ans, "Groq đây") || u.In != 900 {
		t.Fatalf("ask: %v %v %+v", ans, err, u)
	}
	if !strings.Contains(lastBody, `"content":"ngắn"`) || !strings.Contains(lastBody, `"reasoning_effort":"medium"`) {
		t.Errorf("Groq dùng prompt rút gọn, nghĩ vừa: %s", lastBody)
	}
	if _, err := (groqAI{"gsk_test", "old-model"}).ask(aiRequest{Prompt: "x"}); !errors.Is(err, errModelGone) {
		t.Errorf("model bị gỡ → dò lại: %v", err)
	}

	g, _ := sealSecret("AIza-gemini-key-123456789")
	q, _ := sealSecret("gsk_test")
	c, _ := sealSecret("sk-ant-claude-123456789")
	cfg := Config{GeminiKey: g, GroqKey: q, ClaudeKey: c}
	order := func(qs string, img bool, force string) string {
		l, _ := aiProviders(cfg, qs, img, force)
		var k []string
		for _, x := range l {
			k = append(k, x.key)
		}
		return strings.Join(k, ",")
	}
	aiHealthMu.Lock()
	aiBadUntil = map[string]time.Time{}
	aiHealthMu.Unlock()
	if o := order("chào bot", false, ""); o != "gemini,groq,claude,groq-du-phong" {
		t.Errorf("câu dễ: %s", o)
	}
	if o := order("tính tổng kiện", false, ""); o != "claude,gemini,groq,groq-du-phong" {
		t.Errorf("câu khó: %s", o)
	}
	if o := order("xem ảnh", true, ""); o != "claude,gemini" {
		t.Errorf("có ảnh bỏ Groq: %s", o)
	}
	if o := order("x", false, "groq"); o != "groq,gemini,claude,groq-du-phong" {
		t.Errorf("/groq: %s", o)
	}
	aiMarkBad("gemini", time.Now())
	if o := order("chào bot", false, ""); o != "groq,claude,groq-du-phong,gemini" {
		t.Errorf("Gemini vừa quá tải → xuống cuối 2 phút: %s", o)
	}
	aiHealthMu.Lock()
	aiBadUntil = map[string]time.Time{}
	aiHealthMu.Unlock()
}
