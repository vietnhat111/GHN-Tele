package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestSelfTestTelegramRetries(t *testing.T) {
	n, drop, code := 0, 2, 200
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if n++; n <= drop { // rớt mạng giữa chừng
			c, _, _ := w.(http.Hijacker).Hijack()
			_ = c.Close()
			return
		}
		w.WriteHeader(code)
	}))
	defer srv.Close()
	ot, of, or := tgBase, selfTestFor, selfTestRest
	tgBase, selfTestRest = srv.URL, time.Millisecond
	defer func() { tgBase, selfTestFor, selfTestRest = ot, of, or }()
	if s := selfTestTelegram("T"); s != "" || n < 3 {
		t.Error("rớt vài lần rồi được thì phải qua:", s, n)
	}
	n, drop, code = 0, 0, 401
	if s := selfTestTelegram("T"); !strings.Contains(s, "token") || n != 1 {
		t.Error("sai token thì báo ngay:", s, n)
	}
	n, drop, selfTestFor = 0, 1<<30, 20*time.Millisecond
	if s := selfTestTelegram("T"); !strings.Contains(s, "mạng ở kho") || len([]rune(s)) > 140 {
		t.Error(s)
	}
}
