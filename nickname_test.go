package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestNicknameAndScrub(t *testing.T) {
	defer botTestDir(t)()
	nicks = nil
	u := &tgUser{ID: json.RawMessage("555"), FirstName: "Duẩn_0707504259"}
	if u.display() != "Duẩn" {
		t.Fatalf("tên thật đã lọc: %q", u.display())
	}
	if got := scrubAnswer("Dạ em nghe đây anh Duẩn_0707504259 ơi!", u); got != "Dạ em nghe đây anh Duẩn ơi!" {
		t.Errorf("phải bỏ tên thô có số điện thoại: %q", got)
	}
	if got := scrubAnswer("Gọi tài xế 0983340897 nha", u); !strings.Contains(got, "0983340897") {
		t.Error("số điện thoại đứng riêng (tài xế) giữ nguyên")
	}
	// tự đặt tên
	cfg := Config{}
	m := &tgIncoming{From: u}
	if r := cmdTen(cfg, m, []string{"Cửu"}); !strings.Contains(r, "Cửu") || u.display() != "Cửu" {
		t.Fatalf("/ten: %s → %q", r, u.display())
	}
	if got := scrubAnswer("anh Duẩn_0707504259 ơi", u); got != "anh Cửu ơi" {
		t.Errorf("tên thô → tên gọi: %q", got)
	}
	// chủ app đặt tên cho người khác bằng cách trả lời tin
	ownerU := &tgUser{ID: json.RawMessage("1"), FirstName: "Nhật"}
	other := &tgUser{ID: json.RawMessage("777"), FirstName: "Ttb"}
	cfg.TelegramPersonal = "1"
	if !isOwner(cfg, ownerU) {
		t.Skip("không xác định được chủ app trong test")
	}
	cmdTen(cfg, &tgIncoming{From: ownerU, ReplyTo: &tgIncoming{From: other}}, []string{"Thịnh"})
	if other.display() != "Thịnh" || ownerU.display() != "Nhật" {
		t.Errorf("chủ app đặt tên người khác: %q %q", other.display(), ownerU.display())
	}
	cmdTen(cfg, &tgIncoming{From: other}, []string{"-"})
	if other.display() != "Ttb" {
		t.Error("/ten - xoá tên gọi")
	}
}
