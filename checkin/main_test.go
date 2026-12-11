package main

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/gotd/td/session"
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
