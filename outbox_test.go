package main

import (
	"strings"
	"testing"
	"time"
)

func TestOutboxKeepsAndResends(t *testing.T) {
	old := exeDir
	exeDir = t.TempDir()
	defer func() { exeDir = old }()
	now := time.Now()
	outboxAdd(outMsg{Text: "🟠 <b>XE ĐÃ ĐẾN KHO</b>", To: []chatTarget{{"-100", 0}}, At: now.Add(-20 * time.Minute).UnixMilli()})
	outboxAdd(outMsg{Text: "cũ", To: []chatTarget{{"-100", 0}}, At: now.Add(-13 * time.Hour).UnixMilli()})
	got := outboxTake(now)
	if len(got) != 1 {
		t.Fatalf("giữ tin còn hạn, bỏ tin quá 12 giờ: %d", len(got))
	}
	if !strings.HasPrefix(got[0].Text, "⌛") || !strings.Contains(got[0].Text, "XE ĐÃ ĐẾN KHO") || got[0].To[0].chat != "-100" {
		t.Errorf("tin gửi bù sai: %+v", got[0])
	}
	if len(outboxTake(now)) != 0 {
		t.Error("lấy rồi thì xoá khỏi hộp thư chờ")
	}
}

func TestHTMLToPlain(t *testing.T) {
	if got := htmlToPlain("🚚 <b>A &amp; B</b> &lt;x&gt;"); got != "🚚 A & B <x>" {
		t.Errorf("got %q", got)
	}
}
