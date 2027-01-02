package main

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestSearchOrder(t *testing.T) {
	for _, q := range []string{"Tra đi, cuba bị mỹ gõ đầu sao rồi", "tra di", "tìm giúp anh lịch SEA Games", "search coi", "lên mạng coi thử", "check tin Ukraine", "Google giùm cái"} {
		if !searchOrder(q) {
			t.Errorf("%q là bảo tra", q)
		}
	}
	for _, q := range []string{"sắp đập nhau chưa", "tra đơn GRLTST01", "tra giúp đơn này", "kiểm tra xe tới chưa", "thanh tra tới kho", "uống trà đi", "kiểm tra lại giúp anh", "điều tra lại đi", "GRLTST01 tra giúp"} {
		if searchOrder(q) {
			t.Errorf("%q không phải bảo tra web", q)
		}
	}
}

func TestPlanParse(t *testing.T) {
	p, ok := planParse("```json\n" + `{"hoi":"Mỹ và Cuba có sắp xung đột quân sự không?","tra":true,"vi":"Mỹ Cuba xung đột quân sự 0900000001 GRLTST01","en":"US Cuba military conflict","moi":"tuần"}` + "\n```")
	if !ok || !p.Search || p.Vi != "Mỹ Cuba xung đột quân sự" || p.En != "US Cuba military conflict" || p.Range != "week" || !strings.Contains(p.Ask, "Cuba") {
		t.Errorf("%+v %v", p, ok)
	}
	for _, s := range []string{"", "không biết", `{"hoi":"x"}`, `{"tra":"có"}`, "}{"} {
		if _, ok := planParse(s); ok {
			t.Errorf("%q phải bị bỏ qua", s)
		}
	}
	if q := scrubQuery("iPhone17 COVID19 SEA Games 33 giá 2026"); q != "iPhone17 COVID19 SEA Games 33 giá 2026" {
		t.Error("xoá nhầm:", q)
	}
}

func TestChooseSearch(t *testing.T) {
	yes, no := webPlan{Search: true, Vi: "x"}, webPlan{}
	for _, c := range []struct {
		order, must, live, planned bool
		p                          webPlan
		search, need               bool
	}{
		{true, false, false, true, no, true, true},   // bảo tra là tra
		{false, true, false, true, no, true, true},   // «tin tức…» vẫn bắt buộc
		{false, false, true, true, no, false, false}, // «hôm nay mệt ghê»: AI biết là tám
		{false, false, false, true, yes, true, false},
		{false, false, false, true, webPlan{Search: true}, false, false}, // không biết tìm gì thì đừng tìm
		{false, false, true, false, no, true, false},                     // AI đọc ý hỏng → dò từ khoá như cũ
	} {
		if s, n := chooseSearch(c.order, c.must, c.live, c.planned, c.p); s != c.search || n != c.need {
			t.Errorf("%+v: %v %v", c, s, n)
		}
	}
}

func TestPlanQueries(t *testing.T) {
	q := planQueries(webPlan{Vi: "Mỹ Cuba", En: "US Cuba", Range: "week"}, "", "")
	if len(q) != 3 || q[0].Country != "" || q[0].Range != webDay || !q[1].News || q[1].Range != webDay || q[2].Range != webWeek || !q[0].Basic {
		t.Errorf("chuyện nước ngoài: %+v", q)
	}
	if q = planQueries(webPlan{Vi: "bão số 9", Range: "day"}, "", ""); len(q) != 2 || q[0].Range != webDay || q[1].Range != webWeek || q[0].Country != webHome {
		t.Errorf("tin nóng trong nước: %+v", q)
	}
	if q = planQueries(webPlan{Vi: "nghỉ Tết 2027"}, "", ""); len(q) != 1 || q[0].Country != webHome {
		t.Errorf("chuyện trong nước: %+v", q)
	}
	if q = planQueries(webPlan{}, "bot ơi tra đi", "Cuba đang gặp khó khăn kinh tế"); len(q) != 1 || q[0].Query != "Cuba đang gặp khó khăn kinh tế" {
		t.Errorf("không có AI đọc ý thì lấy theo tin đang trả lời: %+v", q)
	}
	if q = planQueries(webPlan{}, "tra đi", ""); q != nil {
		t.Errorf("không có gì để tìm: %+v", q)
	}
}

func TestStaleAndSources(t *testing.T) {
	for _, s := range []string{"Em chưa có thông tin mới nhất về vụ này.", "Kiến thức của em chỉ đến năm 2025", "em có thể tra cứu trên các trang tin quốc tế"} {
		if !staleAnswer(s) {
			t.Errorf("%q: phải đi tra", s)
		}
	}
	if staleAnswer("Dạ chưa có xe nào tới anh.") || staleAnswer("Chưa có số này trong dữ liệu kho.") {
		t.Error("câu về kho không phải đi tra")
	}
	now := time.Date(2026, 12, 29, 10, 24, 0, 0, time.Local)
	f := []webFound{{Hits: []webHit{{URL: "https://www.bbc.com/a"}, {URL: "https://bbc.com/b"}, {URL: "https://tuoitre.vn/c"}}}}
	long := strings.Repeat("Chưa có dấu hiệu. ", 10) + "Hết."
	_, _ = now, f
	for _, tail := range []string{"\n\nNguồn: bao.example, tin.example", "\n\n🔎 Em đọc ở: bbc.com, tuoitre.vn · 10:24 29/12", "\n**Nguồn tham khảo:**\n- bao.example/a\n- tin.example", "\n\nnguồn: bao.example\n"} {
		if s := dropSources(long + tail); s != long {
			t.Errorf("còn phần tham khảo: %q", s[len(long):])
		}
	}
	for _, keep := range []string{long, "Theo tuoitre.vn thì chưa.", "Nguồn: bao.example", "Nguồn nước ở kho: vòi sau nhà.\nAnh em nhớ khoá.", "Dạ.\n\nNguồn: em nghe anh Ba nói.\nMai có xe."} {
		if s := dropSources(keep); s != keep {
			t.Errorf("%q → %q", keep, s)
		}
	}
	if s := dropPromises("Cuba đang khó khăn. Nếu muốn biết tin tức chi tiết hơn (ví dụ: số liệu), em có thể tra cứu trên các trang tin quốc tế như BBC. 🌍"); strings.Contains(s, "BBC") {
		t.Error("còn câu hứa suông:", s)
	}
}

// webRig: Tavily giả, ghi lại các câu tìm.
func webRig(t *testing.T, cfg *Config) (asked func() []map[string]interface{}) {
	var mu sync.Mutex
	var l []map[string]interface{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var q map[string]interface{}
		_ = json.Unmarshal(b, &q)
		mu.Lock()
		l = append(l, q)
		mu.Unlock()
		_, _ = w.Write([]byte(`{"results":[{"title":"Tin thử","url":"https://bao.example/a","content":"Nội dung thử","published_date":"2026-12-28"}]}`))
	}))
	old := tavilyBase
	tavilyBase, webCache, webOffUntil = srv.URL, map[string]webCached{}, map[string]time.Time{}
	t.Cleanup(func() { srv.Close(); tavilyBase, webCache = old, map[string]webCached{} })
	k, _ := sealSecret("tvly-test-key-1234567890")
	g, _ := sealSecret("AIzaGEMINI-test-key-1234567890")
	cfg.TavilyKey, cfg.GeminiKey, cfg.AIEnabled = k, g, true
	_ = saveCfg(*cfg)
	return func() []map[string]interface{} {
		mu.Lock()
		defer mu.Unlock()
		return append([]map[string]interface{}(nil), l...)
	}
}

// Đúng đoạn chat ở nhóm: trả lời vào tin nói về Cuba bằng câu cụt → bot hiểu, tra, trả lời theo kết quả.
func TestAskFollowUpSearches(t *testing.T) {
	f, cfg := setupAI(t)
	asked := webRig(t, &cfg)
	f.gemText = "• Chưa có dấu hiệu xung đột."
	prompt := ""
	planAsk = func(_ Config, p string, _ time.Time) (string, error) {
		prompt = p
		return `{"hoi":"Mỹ và Cuba có sắp xung đột không?","tra":true,"vi":"Mỹ Cuba xung đột","en":"US Cuba conflict","moi":"tuan"}`, nil
	}
	m := &tgIncoming{MessageID: 9, Text: "Sắp đập nhau chuwq", From: user("42"), Chat: tgChat{ID: json.RawMessage("-100"), Type: "supergroup"},
		ReplyTo: &tgIncoming{MessageID: 8, Text: "Mỹ vẫn duy trì áp lực kinh tế lên Cuba", From: &tgUser{ID: json.RawMessage("999"), IsBot: true}}}
	if !maybeAI(cfg, m, time.Now()) {
		t.Fatal("trả lời tin của bot là đang hỏi bot")
	}
	aiWG.Wait()
	if !strings.Contains(prompt, "áp lực kinh tế lên Cuba") || !strings.Contains(prompt, "Sắp đập nhau") {
		t.Error("AI đọc ý phải thấy tin đang được trả lời:", prompt)
	}
	if q := asked(); len(q) != 3 {
		t.Fatalf("phải tìm 3 câu: %+v", q)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if !strings.Contains(f.lastGem, "Nội dung thử") || !strings.Contains(f.lastGem, "CÁCH TRẢ LỜI") || !strings.Contains(f.lastGem, "áp lực kinh tế") || strings.Contains(f.lastGem, "[DỮ LIỆU KHO —") {
		t.Error("câu đưa AI trả lời:", f.lastGem)
	}
	if n := len(f.sent); n != 1 || !strings.Contains(f.sent[0], "Chưa có dấu hiệu") || strings.Contains(f.sent[0], "Em đọc ở") || strings.Contains(f.sent[0], "Nguồn:") {
		t.Errorf("%q", f.sent)
	}
}

// Tám chuyện thì không tra. AI tự nhận chưa có tin mới thì tự tra rồi trả lời lại.
func TestAskChatAndSecondTry(t *testing.T) {
	f, cfg := setupAI(t)
	asked := webRig(t, &cfg)
	planAsk = func(Config, string, time.Time) (string, error) {
		return `{"hoi":"","tra":false,"vi":"","en":"","moi":""}`, nil
	}
	ask := func(text string) {
		maybeAI(cfg, &tgIncoming{MessageID: 9, Text: text, From: user("42"), Chat: tgChat{ID: json.RawMessage("42"), Type: "private"}}, time.Now())
		aiWG.Wait()
	}
	f.gemText = "Dạ mệt thì nghỉ chút anh."
	ask("bot ơi hôm nay mệt ghê")
	if q := asked(); len(q) != 0 {
		t.Errorf("tám chuyện không được tốn lượt tra: %+v", q)
	}
	f.gemText = "Em chưa có thông tin mới nhất về chuyện này."
	ask("bot ơi hãng đó ra máy mới chưa")
	if q := asked(); len(q) != 1 {
		t.Errorf("AI nhận chưa có tin mới thì phải tra: %+v", q)
	}
	if f.gemini != 3 {
		t.Errorf("trả lời lại đúng 1 lần, Gemini gọi %d lần", f.gemini)
	}
}

// Tavily hết lượt: các AI tự tra được thì thử lần lượt; không ai tra được thì câu thường vẫn trả lời, câu bảo tra thì nói thật.
func TestAskWhenSearchRunsOut(t *testing.T) {
	f, cfg := setupAI(t)
	asked := webRig(t, &cfg)
	planAsk = func(Config, string, time.Time) (string, error) {
		return `{"hoi":"x","tra":true,"vi":"tin thử","en":"","moi":""}`, nil
	}
	for i := 0; i < 40; i++ { // không còn giới hạn số câu mỗi ngày
		w := webTurn{cfg: cfg, q: "chuyện đó sao rồi", now: time.Now()}
		w.fits(false)
		webCache = map[string]webCached{}
		if w.before(aiRequest{Prompt: "P", Short: "S"}); w.found == nil {
			t.Fatal("câu thứ", i+1, "không tra")
		}
	}
	n := len(asked())
	setWebOff("tavily", time.Now())
	defer func() { webOffUntil = map[string]time.Time{} }()
	ask := func(text string) string {
		maybeAI(cfg, &tgIncoming{MessageID: 9, Text: text, From: user("42"), Chat: tgChat{ID: json.RawMessage("42"), Type: "private"}}, time.Now())
		aiWG.Wait()
		f.mu.Lock()
		defer f.mu.Unlock()
		return f.sent[len(f.sent)-1]
	}
	f.gemText = "Theo em biết thì vậy."
	if s := ask("bot ơi chuyện đó sao rồi"); !strings.Contains(s, "Theo em biết") || !strings.Contains(f.lastGem, "BOT CHƯA TRA") {
		t.Errorf("câu thường vẫn phải trả lời: %q %s", s, f.lastGem)
	}
	if s := ask("bot ơi tra đi"); !strings.Contains(s, "chưa tra web được") {
		t.Errorf("bảo tra mà không tra được thì nói thật: %q", s)
	}
	if len(asked()) != n {
		t.Error("Tavily hết lượt thì đừng gọi nữa")
	}
	for q, want := range map[string]bool{"giá vàng hôm nay": false, "vì sao giá vàng tăng": true, "mai trời mưa không": false} {
		w := webTurn{q: q, now: time.Now()}
		if w.fits(false) != want {
			t.Error(q)
		}
	}
}

// Groq hết lượt model chính thì còn model nhỏ, luôn đứng cuối và không dùng cho câu cần tra web.
func TestGroqSpareLast(t *testing.T) {
	_, cfg := setupAI(t)
	webRig(t, &cfg)
	k, _ := sealSecret("gsk_groq-key-123456789")
	cfg.GroqKey = k
	l, err := aiProvidersLive(cfg, "chào em", false, "", false)
	if err != nil || len(l) != 3 || l[2].key != groqSpare || l[2].p.(groqAI).model != planGroqModel {
		t.Errorf("%+v %v", l, err)
	}
	if l, _ = aiProvidersLive(cfg, "chào em", false, "", true); len(l) != 2 {
		t.Errorf("%+v", l)
	}
	cfg.GroqModel = planGroqModel
	if l, _ = aiProvidersLive(cfg, "chào em", false, "", false); len(l) != 2 {
		t.Errorf("model chính đã là model nhỏ: %+v", l)
	}
}

// Đọc ý câu hỏi: Groq hỏng thì sang Gemini Lite; cả hai hỏng thì báo lỗi để dùng cách cũ.
func TestPlanAskFallback(t *testing.T) {
	real := planAsk
	_, cfg := setupAI(t)
	planAsk = real
	webRig(t, &cfg)
	hit := 0
	q := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hit++
		w.WriteHeader(429)
	}))
	defer q.Close()
	old := groqBase
	groqBase = q.URL
	defer func() { groqBase = old }()
	k, _ := sealSecret("gsk_groq-key-123456789")
	cfg.GroqKey = k
	now := time.Now()
	if s, err := planAsk(cfg, "x", now); err != nil || !strings.Contains(s, "Hôm nay 1 xe") {
		t.Errorf("%q %v", s, err)
	}
	if _, _ = planAsk(cfg, "x", now); hit != 1 {
		t.Errorf("Groq vừa hỏng thì nghỉ một lát, gọi %d lần", hit)
	}
	if _, err := planAsk(Config{}, "x", now); !errors.Is(err, errNoPlan) {
		t.Error(err)
	}
}

// Lỗi ngày 29/12: hỏi tình hình, bot kể tin cũ mà sót chuyện lớn vừa xảy ra hôm trước.
func TestNewestNewsFirst(t *testing.T) {
	now := time.Date(2026, 12, 29, 10, 56, 0, 0, time.Local)
	f := []webFound{
		{Hits: []webHit{{Title: "Cũ A", Date: "Wed, 23 Dec 2026 08:00:00 GMT"}, {Title: "Không ngày"}, {Title: "Cũ B", Date: "2026-12-24"}}},
		{Hits: []webHit{{Title: "Chuyện lớn", Date: "Mon, 28 Dec 2026 08:00:00 GMT"}, {Title: "Chuyện lớn 2", Date: "2026-12-28T09:00:00Z"}}},
	}
	var l []string
	for _, h := range newestFirst(f) {
		l = append(l, h.Title)
	}
	if s := strings.Join(l, ","); s != "Chuyện lớn,Chuyện lớn 2,Cũ B,Cũ A,Không ngày" {
		t.Error(s)
	}
	b := newsBlock(f, now, 2, 100)
	if !strings.Contains(b, "1. Chuyện lớn (") || !strings.Contains(b, "28/12/2026") || strings.Contains(b, "Cũ A") {
		t.Error("AI ít token vẫn phải thấy tin mới nhất:", b)
	}
	if s := viDates("27 Dec 2026 – A. 3 December 2025: B. 2026-12-24 C. 99 Dec 2026", now); s != "27/12 – A. 03/12/2025: B. 24/12 C. 99 Dec 2026" {
		t.Error(s)
	}
}

// Đúng đoạn chat 11:12 ngày 29/12: chửi đùa mà bot tưởng mã đơn, đi tra web rồi trích trang matcha.
func TestCurseIsNotAQuestion(t *testing.T) {
	for _, q := range []string{"Rứa mã cha mi", "rứa mả cha mi", "mả mẹ m", "ma cha mi bot", "tổ cha mi"} {
		w := webTurn{q: q, said: q, now: time.Now()}
		if w.fits(false) || !strings.Contains(hueNote(q, q, nil), "CHỬI ĐÙA") {
			t.Errorf("%q là chửi đùa, không tra web", q)
		}
	}
	for _, q := range []string{"mã đơn này của ai", "cha mẹ anh khoẻ", "mẹ m khoẻ không", "mã m gửi là chi", "tra mã GRLTST01", "Mạ em nấu chi", "mai mấy giờ có xe"} {
		if hueCurse.MatchString(q) {
			t.Errorf("%q không phải chửi", q)
		}
	}
}

func TestDropTail(t *testing.T) {
	for in, want := range map[string]string{
		"Dạ, em nói luôn nhé anh Quang 😁 rứa.": "Dạ, em nói luôn nhé anh Quang 😁",
		"Dạ em hiểu rồi, rứa!":                 "Dạ em hiểu rồi!",
		"Xe tới rồi. Hí":                       "Xe tới rồi.",
		"Dạ đúng rứa.":                         "Dạ đúng rứa.",
		"Dạ em hiểu rồi anh nờ.":               "Dạ em hiểu rồi anh nờ.",
		"Răng rứa?":                            "Răng rứa?",
	} {
		if g := dropTail(in); g != want {
			t.Errorf("%q → %q, muốn %q", in, g, want)
		}
	}
}
