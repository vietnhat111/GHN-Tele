package main

// Thống kê dùng trợ lý AI theo ngày (giữ 30 ngày): lượt gọi, token, ai hỏi nhiều.
// Chủ app nhận: cảnh báo khi dùng tới 80% / hết lượt, và báo cáo mỗi ngày lúc nửa đêm.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

type aiUsage struct {
	In, Out  int64
	Searched bool // câu trả lời có tra web thật (Gemini Google / Groq Compound)
}

type aiProvStat struct {
	Calls int   `json:"calls"`
	Fails int   `json:"fails"`
	In    int64 `json:"in"`
	Out   int64 `json:"out"`
}

type aiDayStat struct {
	Prov     map[string]*aiProvStat `json:"prov"`
	Users    map[string]int         `json:"users"`
	Warned   map[string]bool        `json:"warned,omitempty"`
	Reported bool                   `json:"reported,omitempty"`
}

var aiStatMu sync.Mutex

func aiStatPath() string { return filepath.Join(exeDir, "aistats.json") }

func aiStatLoad() map[string]*aiDayStat {
	m := map[string]*aiDayStat{}
	if b, err := os.ReadFile(aiStatPath()); err == nil {
		_ = json.Unmarshal(b, &m)
	}
	return m
}

// aiStatEdit: sửa thống kê một ngày (giữ 30 ngày gần nhất).
func aiStatEdit(day string, fn func(*aiDayStat)) {
	aiStatMu.Lock()
	defer aiStatMu.Unlock()
	m := aiStatLoad()
	d := m[day]
	if d == nil {
		d = &aiDayStat{}
	}
	if d.Prov == nil {
		d.Prov = map[string]*aiProvStat{}
	}
	if d.Users == nil {
		d.Users = map[string]int{}
	}
	if d.Warned == nil {
		d.Warned = map[string]bool{}
	}
	fn(d)
	m[day] = d
	if len(m) > 30 {
		var days []string
		for k := range m {
			days = append(days, k)
		}
		sort.Strings(days)
		for _, k := range days[:len(days)-30] {
			delete(m, k)
		}
	}
	if b, err := json.Marshal(m); err == nil {
		_ = writeFileAtomic(aiStatPath(), b)
	}
}

func dayKey(t time.Time) string { return t.Format("2006-01-02") }

// aiRecordCall: một lần gọi AI (thành công hay lỗi) + token.
func aiRecordCall(provider string, u aiUsage, ok bool, now time.Time) {
	aiStatEdit(dayKey(now), func(d *aiDayStat) {
		p := d.Prov[provider]
		if p == nil {
			p = &aiProvStat{}
			d.Prov[provider] = p
		}
		p.Calls++
		if !ok {
			p.Fails++
		}
		p.In += u.In
		p.Out += u.Out
	})
}

func aiRecordUser(name string, now time.Time) {
	aiStatEdit(dayKey(now), func(d *aiDayStat) { d.Users[name]++ })
}

// aiQuotaWatch: gọi sau mỗi lượt dùng — tới 80% hoặc hết lượt thì báo chủ app (mỗi mốc 1 lần/ngày).
func aiQuotaWatch(provider string, used, limit int, now time.Time) {
	name := map[string]string{"gemini": "Gemini", "claude": "Claude", "groq": "Groq"}[provider]
	if name == "" { // bộ đếm nội bộ, không phải lượt AI trả lời
		return
	}
	var key, msg string
	switch {
	case used >= limit:
		key = provider + ":100"
		msg = fmt.Sprintf("🔋 <b>%s đã hết lượt hôm nay</b> (%d/%d)\nBot sẽ dùng AI còn lại (nếu có key) hoặc nghỉ tới mai.\n"+
			"Nâng giới hạn: /caidat → 🤖 Trợ lý AI", name, used, limit)
	case used*10 >= limit*8:
		key = provider + ":80"
		msg = fmt.Sprintf("🤖 <b>%s đã dùng %d/%d lượt hôm nay</b> (≥ 80%%)\nAnh em hỏi nhiều — xem thống kê: /caidat → 🤖 Trợ lý AI → 📊", name, used, limit)
	default:
		return
	}
	send := false
	aiStatEdit(dayKey(now), func(d *aiDayStat) {
		if !d.Warned[key] {
			d.Warned[key] = true
			send = true
		}
	})
	if send {
		enqueue(quiet(msg).as("aibaocao"))
	}
}

func fmtTokens(n int64) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1f triệu", float64(n)/1e6)
	case n >= 1000:
		return fmt.Sprintf("%.0f nghìn", float64(n)/1e3)
	}
	return fmt.Sprintf("%d", n)
}

// aiDayLines: các dòng thống kê một ngày.
func aiDayLines(cfg Config, d *aiDayStat, topUsers int) string {
	var b strings.Builder
	for _, p := range []struct {
		key, name string
		limit     int
	}{{"gemini", "Gemini", cfg.geminiDaily()}, {"claude", "Claude", cfg.claudeDaily()}} {
		s := d.Prov[p.key]
		if s == nil || s.Calls == 0 {
			continue
		}
		b.WriteString(fmt.Sprintf("• %s: <b>%d</b>/%d lượt", p.name, s.Calls, p.limit))
		if s.Fails > 0 {
			b.WriteString(fmt.Sprintf(" (lỗi %d)", s.Fails))
		}
		b.WriteString(" · " + fmtTokens(s.In+s.Out) + " token\n")
	}
	if b.Len() == 0 {
		return "• Không ai hỏi AI\n"
	}
	type uc struct {
		n string
		c int
	}
	var us []uc
	total := 0
	for n, c := range d.Users {
		us = append(us, uc{n, c})
		total += c
	}
	sort.Slice(us, func(i, j int) bool { return us[i].c > us[j].c || (us[i].c == us[j].c && us[i].n < us[j].n) })
	if len(us) > 0 && topUsers > 0 {
		var parts []string
		for i, u := range us {
			if i >= topUsers {
				break
			}
			parts = append(parts, fmt.Sprintf("%s %d", esc(u.n), u.c))
		}
		b.WriteString(fmt.Sprintf("• %d câu hỏi từ %d người — nhiều nhất: %s\n", total, len(us), strings.Join(parts, ", ")))
	}
	return b.String()
}

// aiReportYesterday: báo cáo ngày hôm qua (1 lần) — gửi lúc qua nửa đêm.
func aiReportYesterday(cfg Config, now time.Time) (string, bool) {
	day := dayKey(now.AddDate(0, 0, -1))
	var d *aiDayStat
	aiStatMu.Lock()
	d = aiStatLoad()[day]
	aiStatMu.Unlock()
	if d == nil || d.Reported {
		return "", false
	}
	calls := 0
	for _, p := range d.Prov {
		calls += p.Calls
	}
	aiStatEdit(day, func(x *aiDayStat) { x.Reported = true })
	if calls == 0 {
		return "", false
	}
	t, _ := time.ParseInLocation("2006-01-02", day, time.Local)
	return "🤖 <b>TRỢ LÝ AI — NGÀY " + t.Format("02/01") + "</b>\n" + aiDayLines(cfg, d, 3) +
		"Xem 7 ngày: /caidat → 🤖 Trợ lý AI → 📊", true
}

// aiWeekText: thống kê 7 ngày (nút 📊 trong /caidat).
func aiWeekText(cfg Config, now time.Time) string {
	aiStatMu.Lock()
	m := aiStatLoad()
	aiStatMu.Unlock()
	var b strings.Builder
	b.WriteString("📊 <b>TRỢ LÝ AI — 7 NGÀY</b>\n")
	var g, q, c int
	var tok int64
	for i := 0; i < 7; i++ {
		t := now.AddDate(0, 0, -i)
		d := m[dayKey(t)]
		label := t.Format("02/01")
		if i == 0 {
			label += " (hôm nay)"
		}
		if d == nil {
			b.WriteString("\n<b>" + label + "</b>: không ai hỏi\n")
			continue
		}
		b.WriteString("\n<b>" + label + "</b>\n" + aiDayLines(cfg, d, 3))
		for k, p := range d.Prov {
			tok += p.In + p.Out
			switch k {
			case "gemini":
				g += p.Calls
			case "groq":
				q += p.Calls
			default:
				c += p.Calls
			}
		}
	}
	b.WriteString(fmt.Sprintf("\n<b>Cộng 7 ngày:</b> Gemini %d lượt · Groq %d lượt · Claude %d lượt · %s token", g, q, c, fmtTokens(tok)))
	if cfg.GeminiKey != "" {
		b.WriteString("\n<i>Gemini gói miễn phí không tính tiền; bật thanh toán thì xem chi phí thật trong trang Google AI Studio.</i>")
	}
	if cfg.ClaudeKey != "" {
		b.WriteString("\n<i>Chi phí Claude xem tại console.anthropic.com → Usage.</i>")
	}
	return b.String()
}
