package main

import (
	"regexp"
	"strings"
	"testing"
)

// Mọi tin "có gì mới" phải là HTML hợp lệ với Telegram (chỉ thẻ cho phép, không có < > & trần).
func TestNoticesAreValidHTML(t *testing.T) {
	tag := regexp.MustCompile(`</?(b|i|code|blockquote)>`)
	for _, r := range changelog {
		for _, from := range []string{"", "2.0.0", "2.38.1"} {
			for _, s := range []string{teamNotice(from, r.Ver), updateNotice(from, r.Ver, ""), approveText(r.Ver, "", verNotes{Detail: updateNotice(from, r.Ver, ""), Team: teamNotice(from, r.Ver)}, true)} {
				rest := tag.ReplaceAllString(s, "")
				if strings.ContainsAny(rest, "<>") {
					t.Fatalf("v%s (từ %q) có ký tự < > không thoát → Telegram từ chối cả tin:\n%s", r.Ver, from, s)
				}
				for _, a := range regexp.MustCompile(`&[^;\s]*;?`).FindAllString(rest, -1) {
					if a != "&lt;" && a != "&gt;" && a != "&amp;" && a != "&quot;" {
						t.Fatalf("v%s có & trần %q", r.Ver, a)
					}
				}
			}
		}
	}
	if safeHTML("gõ /ten <tên> & <i>bot ơi</i>") != "gõ /ten &lt;tên&gt; &amp; <i>bot ơi</i>" {
		t.Error(safeHTML("gõ /ten <tên> & <i>bot ơi</i>"))
	}
}
