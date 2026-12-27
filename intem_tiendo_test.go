package main

import (
	"strings"
	"testing"
	"time"
)

func TestPrintProgressText(t *testing.T) {
	for _, c := range []struct{ done, total, full, head int }{{0, 40, 0, 1}, {1, 300, 0, 1}, {20, 40, 5, 1}, {39, 40, 9, 1}, {40, 40, 10, 0}, {0, 0, 0, 0}} {
		for beat, head := range []string{"🏷", "🔸"} {
			b := printBar(c.done, c.total, beat)
			if strings.Count(b, "🟧") != c.full || strings.Count(b, head) != c.head || len([]rune(b)) != barCells {
				t.Errorf("%d/%d: %s", c.done, c.total, b)
			}
		}
	}
	for _, c := range []struct {
		done, total int
		spent       time.Duration
		want        string
	}{{2, 40, time.Minute, ""}, {10, 40, time.Minute, "còn khoảng 3 phút"}, {38, 40, 4 * time.Minute, "còn chưa tới 1 phút"}, {40, 40, time.Minute, ""}} {
		if got := printEta(c.done, c.total, c.spent); got != c.want {
			t.Errorf("%q ≠ %q", got, c.want)
		}
	}
	s := printProgress("<b>x", 12, 40, 0, "GRLTST12", 2*time.Minute)
	if strings.Count(s, "\n") != 2 || !strings.Contains(s, "&lt;b&gt;x") || !strings.Contains(s, "GRLTST12</code> · còn khoảng 5 phút") {
		t.Error(s)
	}
}
