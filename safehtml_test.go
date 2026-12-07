package main

import (
	"regexp"
	"strings"
	"testing"
	"unicode/utf16"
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

// bản có lời chào viết sẵn → nhóm nhận đúng 1 tin gọn, không kèm danh sách gạch đầu dòng
func TestHelloReplacesTeamList(t *testing.T) {
	g := teamNotice("2.38.1", "2.51.1")
	if !strings.HasPrefix(g, "👋 Em bot nghỉ dưỡng xong") || strings.Contains(g, "BOT VỪA ĐƯỢC NÂNG CẤP") || strings.Contains(g, "\n•") {
		t.Errorf("lời chào:\n%s", g)
	}
	if g := teamNotice("2.49.0", "2.50.0"); !strings.HasPrefix(g, "🆕 <b>BOT VỪA ĐƯỢC NÂNG CẤP</b>") {
		t.Errorf("bản không có lời chào vẫn như cũ:\n%s", g)
	}
	if g := teamList("", "2.51.1"); !strings.HasPrefix(g, "🆕 <b>BOT VỪA ĐƯỢC NÂNG CẤP</b>") || strings.Contains(g, "nghỉ dưỡng") {
		t.Errorf("/moi trong nhóm vẫn là danh sách điểm mới:\n%s", g)
	}
}

// Tin hỏi duyệt phải gọn trong 1 tin Telegram (4096 đơn vị UTF-16) dù nhảy từ bản nào lên — dài hơn là bản cũ gửi không được, bot im.
func TestApproveFitsOneMessage(t *testing.T) {
	froms := []string{""}
	for _, r := range changelog {
		froms = append(froms, r.Ver)
	}
	tag := regexp.MustCompile(`</?(b|i|code|blockquote)>`)
	for _, from := range froms {
		n := verNotes{Detail: updateNoticeBrief(from, version, approveDetailMax), Team: teamNotice(from, version)}
		msg := approveText(version, "", n, true)
		if u := len(utf16.Encode([]rune(msg))); u > 3900 {
			t.Errorf("từ v%s: tin hỏi duyệt dài %d (> 3900)", from, u)
		}
		if rest := tag.ReplaceAllString(n.Detail, ""); strings.ContainsAny(rest, "<>") {
			t.Errorf("từ v%s: bản rút gọn có thẻ lạ", from)
		}
	}
	b := updateNoticeBrief("2.38.1", version, approveDetailMax)
	if !strings.Contains(b, "✨ <b>Mới:</b>") || !strings.Contains(b, "mục khác — cài xong gõ /moi") {
		t.Errorf("nhảy nhiều bản → rút gọn, có ghi còn bao nhiêu mục:\n%s", b)
	}
	if b := updateNoticeBrief(changelog[1].Ver, version, approveDetailMax); strings.Contains(b, "mục khác") || !(strings.Contains(b, "<b>Mới:</b>") || strings.Contains(b, "<b>Đã sửa:</b>")) {
		t.Errorf("nhảy 1 bản → đủ nội dung:\n%s", b)
	}
}

// Tin hỏi duyệt tối giản: chữ trơn (không parse_mode), bản đầu có nút, bản cuối không nút và chỉ cách gõ lệnh.
func TestApproveLastResort(t *testing.T) {
	ps := approveLastResort(Config{}, chatTarget{chat: "42"}, "9.9.9", nil)
	if len(ps) != 2 {
		t.Fatal(len(ps))
	}
	for i, p := range ps {
		if _, has := p["parse_mode"]; has || p["chat_id"] != "42" || !strings.Contains(p["text"].(string), "v9.9.9") {
			t.Errorf("tin %d phải là chữ trơn gửi đúng chat: %v", i, p)
		}
	}
	if _, has := ps[0]["reply_markup"]; !has {
		t.Error("tin đầu phải có nút duyệt")
	}
	if _, has := ps[1]["reply_markup"]; has || !strings.Contains(ps[1]["text"].(string), "/capnhat ngay") {
		t.Error("tin cuối không nút, có hướng dẫn gõ lệnh")
	}
	if g := teamNotice("2.38.1", version); !strings.HasPrefix(g, "👋 Em bot nghỉ dưỡng xong") {
		t.Errorf("lời chào mới nhất được dùng:\n%s", g)
	}
}
