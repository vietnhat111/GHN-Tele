package inproto

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestCode(t *testing.T) {
	c, err := NewCode()
	if err != nil || len(c) != 14 || CleanCode(strings.ToLower(c)) != strings.ReplaceAll(c, "-", "") {
		t.Fatal(c, err)
	}
	for _, bad := range []string{"", "ABCD", "ABCD-EFGH-JK10", "ABCD-EFGH-JKLMN"} {
		if CleanCode(bad) != "" {
			t.Error(bad)
		}
	}
}

func TestCall(t *testing.T) {
	good, bad := NewKey("ABCD-EFGH-JKLM"), NewKey("ABCD-EFGH-JKLN")
	var got []Request
	s := &Server{Handle: func(q Request) Reply { got = append(got, q); return Reply{OK: true, PC: "KHO2"} }}
	s.SetKey(good)
	var seen []byte
	var nonce string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			seen, _ = io.ReadAll(r.Body)
			nonce = r.Header.Get("X-So")
			r.Body = io.NopCloser(bytes.NewReader(seen))
		}
		s.ServeHTTP(w, r)
	}))
	defer srv.Close()
	addr := strings.TrimPrefix(srv.URL, "http://")

	r, err := Call(addr, good, Request{Op: OpPrint, Label: "GRL7TST3", PNG: []byte("ANH")}, time.Second*5)
	if err != nil || !r.OK || r.PC != "KHO2" || len(got) != 1 || string(got[0].PNG) != "ANH" {
		t.Fatalf("%+v %v %+v", r, err, got)
	}
	if bytes.Contains(seen, []byte("GRL7TST3")) {
		t.Error("gói tin phải được mã hoá")
	}
	// gửi lại y nguyên gói cũ, kể cả với số mới → không in
	fresh, _ := getNonce(addr)
	for _, n := range []string{nonce, fresh} {
		req, _ := http.NewRequest("POST", srv.URL+cmdPath, bytes.NewReader(seen))
		req.Header.Set("X-So", n)
		resp, err := http.DefaultClient.Do(req)
		if err != nil || resp.StatusCode != 403 {
			t.Errorf("gửi lại phải bị từ chối: %v %v", resp, err)
		}
	}
	if _, err := Call(addr, bad, Request{Op: OpPrint}, time.Second*5); err != ErrKey {
		t.Errorf("sai mã: %v", err)
	}
	if len(got) != 1 {
		t.Errorf("chỉ được in 1 lần, đã %d", len(got))
	}
}

func TestCallNotStation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("<html>")) }))
	defer srv.Close()
	if _, err := Call(strings.TrimPrefix(srv.URL, "http://"), NewKey("ABCDEFGHJKLM"), Request{}, time.Second); err != ErrStation {
		t.Error(err)
	}
}

func TestCallUnsure(t *testing.T) {
	k := NewKey("ABCDEFGHJKLM")
	s := &Server{Handle: func(Request) Reply { time.Sleep(300 * time.Millisecond); return Reply{OK: true} }}
	s.SetKey(k)
	srv := httptest.NewServer(s)
	defer srv.Close()
	if _, err := Call(strings.TrimPrefix(srv.URL, "http://"), k, Request{Op: OpPrint}, 50*time.Millisecond); err != ErrUnsure {
		t.Error(err)
	}
}

func TestNonceLimit(t *testing.T) {
	s := &Server{}
	now := time.Now()
	for i := 0; i < maxNonces; i++ {
		s.issue(now)
	}
	if _, ok := s.issue(now); ok {
		t.Error("phải chặn khi quá nhiều")
	}
	n, ok := s.issue(now.Add(2 * nonceLife))
	if !ok {
		t.Error("số cũ phải tự hết hạn")
	}
	if _, ok := s.take(n, now.Add(5*nonceLife)); ok {
		t.Error("số quá hạn")
	}
}
