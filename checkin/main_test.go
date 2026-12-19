package main

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/gotd/td/session"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
)

func TestSessionEncrypted(t *testing.T) {
	key := bytes.Repeat([]byte{7}, 32)
	s := encStorage{path: filepath.Join(t.TempDir(), sessionFile), key: key}
	if _, err := s.LoadSession(context.Background()); !errors.Is(err, session.ErrNotFound) {
		t.Fatal("chưa có phiên → ErrNotFound", err)
	}
	if err := s.StoreSession(context.Background(), []byte("bí mật phiên")); err != nil {
		t.Fatal(err)
	}
	got, err := s.LoadSession(context.Background())
	if err != nil || string(got) != "bí mật phiên" {
		t.Fatal(got, err)
	}
	bad := encStorage{path: s.path, key: bytes.Repeat([]byte{8}, 32)}
	if _, err := bad.LoadSession(context.Background()); err == nil {
		t.Error("khoá sai không mở được phiên")
	}
}

func TestDigitsAndFriendly(t *testing.T) {
	if digits("1 2 3.4-5") != "12345" {
		t.Error(digits("1 2 3.4-5"))
	}
	if friendly(tgerr.New(400, "PHONE_CODE_INVALID")) != "mã đăng nhập không đúng" {
		t.Error("lỗi mã")
	}
	if friendly(errNotLogged) != "chưa đăng nhập" {
		t.Error("chưa đăng nhập")
	}
}

func TestFindCallbackButton(t *testing.T) {
	m := &tg.Message{ReplyMarkup: &tg.ReplyInlineMarkup{Rows: []tg.KeyboardInlineButtonRow{
		{Buttons: []tg.KeyboardInlineButton{{Text: "📤 Chia sẻ cho nhóm/bạn bè", Type: &tg.InlineButtonTypeURL{URL: "https://t.me/x"}}}},
		{Buttons: []tg.KeyboardInlineButton{{Text: "💎 Mua điểm", Type: &tg.InlineButtonTypeCallback{Data: []byte("buy")}}}},
		{Buttons: []tg.KeyboardInlineButton{{Text: "🗑 Xóa hết, bắt đầu lại", Type: &tg.InlineButtonTypeCallback{Data: []byte("reset")}}}},
		{Buttons: []tg.KeyboardInlineButton{{Text: "Quà mỗi ngày", Type: &tg.InlineButtonTypeCallback{Data: []byte("daily")}}}},
	}}}
	d, kind, all := findCallbackButton(m, "quà mỗi ngày")
	if kind != "callback" || string(d) != "daily" {
		t.Fatalf("phải bấm đúng nút quà: %q %q", kind, d)
	}
	if len(all) != 4 {
		t.Errorf("phải liệt kê các nút đã thấy: %v", all)
	}
	if _, kind, _ := findCallbackButton(m, "Quà tuần"); kind != "" {
		t.Error("không có nút đúng chữ thì không bấm gì")
	}
	if _, kind, _ := findCallbackButton(m, "Chia sẻ"); kind != "other" {
		t.Error("nút mở link không được bấm")
	}
	pw := &tg.Message{ReplyMarkup: &tg.ReplyInlineMarkup{Rows: []tg.KeyboardInlineButtonRow{{Buttons: []tg.KeyboardInlineButton{
		{Text: "Quà mỗi ngày", Type: &tg.InlineButtonTypeCallback{Data: []byte("x"), RequiresPassword: true}}}}}}}
	if _, kind, _ := findCallbackButton(pw, "Quà mỗi ngày"); kind != "other" {
		t.Error("nút đòi mật khẩu không được bấm")
	}
	if _, kind, _ := findCallbackButton(&tg.Message{}, "Quà mỗi ngày"); kind != "" {
		t.Error("tin không có nút")
	}
}
