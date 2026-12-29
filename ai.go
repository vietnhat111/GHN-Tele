package main

// Trợ lý AI trong nhóm:
//   • Gemini trả lời câu đơn giản (nhanh, rẻ).
//   • Claude trả lời câu phức tạp / cần suy luận / có ảnh (vd. cộng các số viết tay trên ảnh).
//   • Chỉ thiếu một key → dùng key còn lại cho mọi câu. Một bên lỗi / hết lượt → thử bên kia.
// Gọi bot: nhắc @tênbot, trả lời (reply) tin của bot, bắt đầu bằng "bot ơi", hoặc nhắn riêng.
// AI chỉ NÓI CHUYỆN — không chạy lệnh, không đổi cài đặt.

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"
)

var (
	geminiBase = "https://generativelanguage.googleapis.com"
	claudeBase = "https://api.anthropic.com"
)

const (
	aiTimeout           = 45 * time.Second // Claude (câu khó, có ảnh) — được nghĩ lâu hơn
	geminiTimeout       = 25 * time.Second // quá lâu thì chuyển AI khác thay vì bắt người hỏi chờ
	geminiQuick         = 14 * time.Second // chat thường
	geminiPatientWait   = 60 * time.Second // lời bình cuối ngày: nghĩ kỹ, không ai ngồi chờ
	geminiSearchTimeout = 40 * time.Second // có tra Google thì chờ lâu hơn chút
	aiMaxImage          = 4 << 20          // 4 MB
	defGeminiDaily      = 400
	defClaudeDaily      = 40
	defGeminiModel      = "gemini-flash-latest"
	defClaudeModel      = "claude-sonnet-5-5"
	aiPerMinute         = 6 // câu hỏi / người / phút
	aiMaxConcurrent     = 3
	aiChatContextChar   = 7000
)

func (c Config) geminiDaily() int {
	if c.GeminiDaily > 0 {
		return c.GeminiDaily
	}
	return defGeminiDaily
}

func (c Config) claudeDaily() int {
	if c.ClaudeDaily > 0 {
		return c.ClaudeDaily
	}
	return defClaudeDaily
}

// ---------------------------------------------------------------- yêu cầu / ảnh

type aiImage struct {
	Mime string
	Data []byte
}

type aiRequest struct {
	System   string
	Prompt   string
	Image    *aiImage
	MaxToken int
	Usage    *aiUsage          // AI ghi số token đã dùng vào đây (để thống kê)
	Short    string            // prompt rút gọn (ít trò chuyện) cho AI giới hạn token/phút (Groq)
	Search   bool              // câu cần thông tin mới (thời tiết, giá, tin tức…) → Gemini tra Google / Groq Compound
	MustWeb  bool              // bắt buộc có tra web (giá vàng, tin tức…; thời tiết đã có số liệu riêng thì không)
	Fast     bool              // ưu tiên AI nhanh nhất (Groq) — dùng cho câu đã có sẵn kết quả tra web
	Think    bool              // câu cần đọc, tổng hợp nhiều nguồn: AI nghĩ kỹ hơn, viết chắc hơn
	PreNote  string            // lý do bot tự tra web (Tavily) không được — đưa vào báo cáo cho chủ app
	Diag     *[]string         // ghi chú chẩn đoán tra web (báo chủ app khi không AI nào tra được)
	Patient  bool              // không gấp (lời bình cuối ngày): chờ Gemini nghĩ kỹ, thử lại rồi mới dùng AI khác
	OnText   func(full string) // có → AI gửi chữ dần (stream), mỗi mẩu mới gọi với toàn bộ chữ đã có
}

type aiProvider interface {
	name() string
	ask(r aiRequest) (string, error)
}

// errModelGone: model không còn → dò lại model mới.
var errModelGone = errors.New("model không còn")

type aiHTTPError struct {
	Code int
	Msg  string
}

func (e aiHTTPError) Error() string { return fmt.Sprintf("http %d: %s", e.Code, e.Msg) }

func aiPost(url string, headers map[string]string, body interface{}) ([]byte, error) {
	return aiPostT(url, headers, body, aiTimeout)
}

func aiPostT(url string, headers map[string]string, body interface{}, timeout time.Duration) ([]byte, error) {
	code, data, err := httpJSONTimeout("POST", url, headers, body, timeout)
	if err != nil {
		return nil, err
	}
	if code == 404 {
		return nil, errModelGone
	}
	if code != 200 {
		var e struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		_ = json.Unmarshal(data, &e)
		return nil, aiHTTPError{code, clip(e.Error.Message, 200)}
	}
	return data, nil
}

// ---------------------------------------------------------------- chọn AI

var hardWords = []string{"tính", "tổng", "cộng", "trừ", "nhân", "chia", "phần trăm", "trung bình", "so sánh",
	"phân tích", "tại sao", "vì sao", "giải thích", "suy luận", "suy ra", "dự đoán", "ước tính", "kế hoạch",
	"tối ưu", "đề xuất", "soạn", "viết giúp", "thống kê", "chứng minh", "giải bài", "logic", "đếm"}

var mathRe = regexp.MustCompile(`\d\s*[-+*/x×:]\s*\d`)

// needsClaude: câu phức tạp / có ảnh → Claude; còn lại Gemini.
func needsClaude(q string, hasImage bool) bool {
	if hasImage || len([]rune(q)) > 220 || mathRe.MatchString(q) {
		return true
	}
	l := strings.ToLower(q)
	for _, w := range hardWords {
		if strings.Contains(l, w) {
			return true
		}
	}
	return false
}

type aiChoice struct {
	p     aiProvider
	limit int
	key   string // gemini | groq | claude
}

// aiHealth: AI vừa lỗi tạm (quá tải / giới hạn) → 2 phút tới xếp xuống cuối, câu sau không phải chờ nó.
var (
	aiHealthMu sync.Mutex
	aiBadUntil = map[string]time.Time{}
)

const aiCooldown = 2 * time.Minute

func aiMarkBad(key string, now time.Time) {
	aiHealthMu.Lock()
	aiBadUntil[key] = now.Add(aiCooldown)
	aiHealthMu.Unlock()
}

func aiIsBad(key string, now time.Time) bool {
	aiHealthMu.Lock()
	defer aiHealthMu.Unlock()
	return now.Before(aiBadUntil[key])
}

// aiProviders: thứ tự thử. force = "gemini" | "claude" | "groq" | "".
//
//	câu dễ:  Gemini → Groq → Claude
//	câu khó: Claude → Gemini → Groq
//	có ảnh:  Claude → Gemini (Groq không đọc ảnh)
//
// AI vừa lỗi tạm trong 2 phút → xuống cuối hàng.
func aiProviders(cfg Config, q string, hasImage bool, force string) ([]aiChoice, error) {
	return aiProvidersLive(cfg, q, hasImage, force, false)
}

// aiProvidersLive: live = câu cần tra thông tin mới → Gemini (tra được Google) lên đầu.
func aiProvidersLive(cfg Config, q string, hasImage bool, force string, live bool) ([]aiChoice, error) {
	all := map[string]*aiChoice{}
	if k, err := openSecret(cfg.GeminiKey); err == nil && k != "" {
		m := cfg.GeminiModel
		if m == "" {
			m = defGeminiModel
		}
		all["gemini"] = &aiChoice{geminiAI{k, m}, cfg.geminiDaily(), "gemini"}
	}
	if k, err := openSecret(cfg.GroqKey); err == nil && k != "" && !hasImage {
		m := cfg.GroqModel
		if m == "" {
			m = defGroqModel
		}
		all["groq"] = &aiChoice{groqAI{k, m}, cfg.groqDaily(), "groq"}
	}
	if k, err := openSecret(cfg.ClaudeKey); err == nil && k != "" {
		m := cfg.ClaudeModel
		if m == "" {
			m = defClaudeModel
		}
		all["claude"] = &aiChoice{claudeAI{k, m}, cfg.claudeDaily(), "claude"}
	}
	spare := []string(nil)
	if g := all["groq"]; g != nil && !live { // hết lượt model chính thì model nhỏ còn hạn mức riêng
		if p := g.p.(groqAI); p.model != planGroqModel {
			all[groqSpare] = &aiChoice{groqAI{p.key, planGroqModel}, g.limit, groqSpare}
			spare = []string{groqSpare}
		}
	}
	if len(all) == 0 {
		if hasImage && cfg.GroqKey != "" {
			return nil, errors.New("Groq không đọc được ảnh — cần key Gemini hoặc Claude")
		}
		return nil, errors.New("chưa có API key")
	}
	order := []string{"gemini", "groq", "claude"}
	switch {
	case force == "" && live && !hasImage:
		order = []string{"gemini", "groq", "claude"} // 2 AI tra web được lên trước
	case force == "claude" || (force == "" && needsClaude(q, hasImage)):
		order = []string{"claude", "gemini", "groq"}
	case force == "groq":
		order = []string{"groq", "gemini", "claude"}
	}
	now := time.Now()
	var good, bad []aiChoice
	for _, k := range append(order, spare...) {
		if c := all[k]; c != nil {
			if aiIsBad(k, now) && force != k {
				bad = append(bad, *c)
			} else {
				good = append(good, *c)
			}
		}
	}
	return append(good, bad...), nil
}

// groqSpare: Groq bằng model nhỏ, đứng cuối hàng. Groq tính lượt miễn phí riêng cho từng model.
const groqSpare = "groq-du-phong"

// aiFirst: thuần — đưa AI có khoá key lên đầu, giữ thứ tự phần còn lại.
func aiFirst(list []aiChoice, key string) []aiChoice {
	out := make([]aiChoice, 0, len(list))
	for _, c := range list {
		if c.key == key {
			out = append(out, c)
		}
	}
	for _, c := range list {
		if c.key != key {
			out = append(out, c)
		}
	}
	return out
}

// aiAnswer: thử lần lượt; model bị gỡ → dò model mới rồi thử lại 1 lần.
func aiAnswer(cfg Config, r aiRequest, q string, force string, now time.Time) (string, string, error) {
	list, err := aiProvidersLive(cfg, q, r.Image != nil, force, r.Search)
	if err != nil {
		return "", "", err
	}
	if r.Fast && force == "" {
		for i, c := range list {
			if c.key == "groq" && i > 0 {
				list = append([]aiChoice{c}, append(append([]aiChoice{}, list[:i]...), list[i+1:]...)...)
				break
			}
		}
	}
	if r.Patient && force == "" { // Gemini lên đầu dù vừa bị lỗi tạm trong lúc chat
		list = aiFirst(list, "gemini")
	}
	var last error
	limited := 0
	fallback, fbName := "", "" // câu trả lời không tra web (dùng khi AI tra web được đều hỏng)
	var diag []string
	if r.MustWeb && r.PreNote != "" {
		diag = append(diag, r.PreNote)
	}
	if r.MustWeb {
		r.Diag = &diag
		defer func() {
			if r.Usage == nil || !r.Usage.Searched {
				webDiagReport(cfg, q, diag, now)
			}
		}()
	}
	for i, c := range list {
		pname := c.key
		if !aiUse(pname, c.limit, now) {
			limited++
			if r.Diag != nil {
				*r.Diag = append(*r.Diag, c.p.name()+" hết lượt hôm nay")
			}
			continue
		}
		u := &aiUsage{}
		r.Usage = u
		t0 := time.Now()
		// còn AI khác phía sau → lỗi tạm thì chuyển ngay, không chờ thử lại
		hasNext := i < len(list)-1
		if r.Patient && c.key == "gemini" {
			hasNext = false
		}
		ans, err := askRobust(c.p, r, hasNext)
		if errors.Is(err, errModelGone) {
			if p2, ok := refreshModel(c.p); ok {
				ans, err = askRobust(p2, r, hasNext)
			}
		}
		aiRecordCall(pname, *u, err == nil, now)
		if err == nil && r.MustWeb && !u.Searched {
			// cần tin mới mà AI này không tra web → không tin câu trả lời (dễ bịa số), thử AI sau
			r.note("%s trả lời nhưng không tra web", c.p.name())
			if fallback == "" {
				fallback, fbName = noWebAnswer, c.p.name()
			}
			continue
		}
		if err == nil {
			return ans, c.p.name(), nil
		}
		if transient(err) {
			aiMarkBad(c.key, time.Now())
		}
		logf("[ai] %s lỗi sau %v: %v", c.p.name(), time.Since(t0).Round(100*time.Millisecond), err)
		if r.Diag != nil {
			*r.Diag = append(*r.Diag, c.p.name()+" lỗi: "+clip(err.Error(), 160))
		}
		last = fmt.Errorf("%s: %w", c.p.name(), err)
	}
	if fallback != "" {
		return fallback, fbName, nil
	}
	if limited == len(list) {
		return "", "", errAILimit
	}
	return "", "", last
}

var errAILimit = errors.New("hết lượt hôm nay")

// transient: lỗi tạm (quá tải / máy chủ bận / giới hạn tốc độ) → thử lại hoặc đổi model.
func transient(err error) bool {
	var he aiHTTPError
	if errors.As(err, &he) {
		return he.Code == 429 || he.Code == 500 || he.Code == 502 || he.Code == 503 || he.Code == 504 || he.Code == 529
	}
	return err != nil && !errors.Is(err, errModelGone) && strings.Contains(strings.ToLower(err.Error()), "timeout")
}

var aiRetryWait = 2 * time.Second

// askRobust: lỗi tạm → chờ chút thử lại 1 lần; Gemini vẫn quá tải → thử model Flash dự phòng.
func askRobust(p aiProvider, r aiRequest, hasNext bool) (string, error) {
	ans, err := p.ask(r)
	if !transient(err) {
		return ans, err
	}
	if hasNext { // còn AI khác → chuyển ngay; riêng Gemini thử bản nhẹ trước vì nói tiếng Việt tự nhiên hơn
		if g, ok := p.(geminiAI); ok && g.model != planGeminiModel && !r.Search && r.Image == nil {
			if lite, e := (geminiAI{g.key, planGeminiModel}).ask(r); e == nil {
				logf("[ai] %s bận → dùng %s", g.model, planGeminiModel)
				return lite, nil
			}
		}
		return ans, err
	}
	time.Sleep(aiRetryWait)
	r.Patient = false // lần đầu nghĩ kỹ không xong → các lần sau nghĩ ít cho chắc có câu trả lời
	if ans, err2 := p.ask(r); err2 == nil {
		return ans, nil
	}
	g, ok := p.(geminiAI)
	if !ok {
		return "", err
	}
	for _, alt := range []string{"gemini-flash-latest", "gemini-flash-lite-latest"} {
		if alt == g.model {
			continue
		}
		ans, e := geminiAI{g.key, alt}.ask(r)
		if e == nil {
			logf("[ai] %s quá tải → dùng tạm %s", g.model, alt)
			return ans, nil
		}
		if !transient(e) && !errors.Is(e, errModelGone) {
			break
		}
	}
	return "", err
}

// refreshModel: dò model mới, lưu vào config.
func refreshModel(p aiProvider) (aiProvider, bool) {
	switch x := p.(type) {
	case geminiAI:
		if m, err := geminiPickModel(x.key); err == nil && m != x.model {
			_ = updateCfg(func(c *Config) { c.GeminiModel = m })
			return geminiAI{x.key, m}, true
		}
	case claudeAI:
		if m, err := claudePickModel(x.key); err == nil && m != x.model {
			_ = updateCfg(func(c *Config) { c.ClaudeModel = m })
			return claudeAI{x.key, m}, true
		}
	case groqAI:
		if m, err := groqPickModel(x.key); err == nil && m != x.model {
			_ = updateCfg(func(c *Config) { c.GroqModel = m })
			return groqAI{x.key, m}, true
		}
	}
	return nil, false
}
