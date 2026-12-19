package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"image"
	"image/draw"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestIntemArgs(t *testing.T) {
	if c, again, err := intemArgs([]string{"grl7euwe"}); err != nil || c != "GRL7EUWE" || again {
		t.Errorf("%q %v %v", c, again, err)
	}
	if _, again, err := intemArgs([]string{"GRL7EUWE", "lai"}); err != nil || !again {
		t.Error("«lai» = in lại")
	}
	for _, bad := range [][]string{nil, {"abc"}, {"GRL7EUWE;rm"}, {"GRL7EUWE", "GRL7XXXX"}} {
		if _, _, err := intemArgs(bad); err == nil {
			t.Errorf("phải từ chối %q", bad)
		}
	}
}

func TestIntemParse(t *testing.T) {
	ok := `{"code":0,"message":"https://online-gateway.ghn.vn/a5/public-api/print80x80?token=x","data":"https://online-gateway.ghn.vn/a5/public-api/print80x80?token=x","status":"OK"}`
	if l, err := intemParse(200, []byte(ok)); err != nil || !strings.Contains(l, "print80x80") {
		t.Fatalf("%q %v", l, err)
	}
	if _, err := intemParse(200, []byte(`{"code":0,"data":"https://evil.example/x"}`)); err == nil {
		t.Error("link lạ → không mở")
	}
	if _, err := intemParse(401, []byte(`{}`)); err == nil || !strings.Contains(err.Error(), "phiên") {
		t.Errorf("401: %v", err)
	}
	if _, err := intemParse(200, []byte(`{"code":400,"message":"Đơn không tồn tại"}`)); err == nil || !strings.Contains(err.Error(), "không tồn tại") {
		t.Errorf("lỗi GHN: %v", err)
	}
}

func TestIntemReplyFlow(t *testing.T) {
	defer botTestDir(t)()
	var body map[string]string
	var auth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
		_ = json.NewDecoder(r.Body).Decode(&body)
		_, _ = w.Write([]byte(`{"code":0,"data":"https://online-gateway.ghn.vn/a5/public-api/print80x80?token=t","status":"OK"}`))
	}))
	defer srv.Close()
	oldB, oldO := intemBase, intemOpen
	var opened []string
	intemBase = srv.URL
	intemOpen = func(link string, _ time.Duration) error { opened = append(opened, link); return nil }
	defer func() { intemBase, intemOpen = oldB, oldO }()
	intemMu.Lock()
	intemLast, intemAny = map[string]time.Time{}, time.Time{}
	intemMu.Unlock()

	cfg := Config{Session: "S", LocationID: "22127000"}
	now := time.Now()
	r := intemReply(cfg, "-100", []string{"grl7euwe"}, now)
	if !strings.Contains(r, "Đã gửi tem") || body["order_codes"] != "GRL7EUWE" || auth != "Bearer S" || len(opened) != 1 {
		t.Fatalf("in lần đầu: %q %v %q %v", r, body, auth, opened)
	}
	if strings.Contains(r, "online-gateway") {
		t.Error("không đưa link tem (có thông tin khách) lên Telegram")
	}
	if r := intemReply(cfg, "-100", []string{"GRL7EUWE"}, now.Add(2*time.Second)); !strings.Contains(r, "bận") {
		t.Errorf("dồn dập: %q", r)
	}
	if r := intemReply(cfg, "-100", []string{"GRL7EUWE"}, now.Add(10*time.Second)); !strings.Contains(r, "lai") || len(opened) != 1 {
		t.Errorf("cùng mã trong 1 phút phải xác nhận: %q", r)
	}
	if r := intemReply(cfg, "-100", []string{"GRL7EUWE", "lai"}, now.Add(20*time.Second)); !strings.Contains(r, "Đã gửi") || len(opened) != 2 {
		t.Errorf("in lại: %q", r)
	}
	intemOpen = func(string, time.Duration) error { return errors.New("không có Chrome") }
	if r := intemReply(cfg, "-100", []string{"GRL7AAAA"}, now.Add(40*time.Second)); !strings.Contains(r, "không mở được") {
		t.Errorf("lỗi trình duyệt: %q", r)
	}
	if r := intemReply(Config{}, "-100", []string{"GRL7BBBB"}, now.Add(60*time.Second)); !strings.Contains(r, "phiên") {
		t.Errorf("chưa đăng nhập: %q", r)
	}
}

func TestIntemSnapToPrivateOnly(t *testing.T) {
	defer botTestDir(t)()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":0,"data":"https://online-gateway.ghn.vn/a5/public-api/print80x80?token=t"}`))
	}))
	defer srv.Close()
	oldB, oldO, oldS, oldP := intemBase, intemOpen, intemSnap, tgSendPhoto
	intemBase = srv.URL
	intemOpen = func(string, time.Duration) error { return nil }
	intemSnap = func(string) ([]byte, error) { return pngOf(40, 30, image.Rect(10, 8, 20, 18)), nil }
	sent := make(chan string, 2)
	tgSendPhoto = func(_, chat, _ string, data []byte, cap string) error { sent <- chat + "|" + cap; return nil }
	defer func() { intemBase, intemOpen, intemSnap, tgSendPhoto = oldB, oldO, oldS, oldP }()
	intemMu.Lock()
	intemLast, intemAny = map[string]time.Time{}, time.Time{}
	intemMu.Unlock()
	cfg := Config{Session: "S", LocationID: "1", TelegramPersonal: "42"}
	r := intemReply(cfg, "-100", []string{"GRL7EUWE"}, time.Now())
	if !strings.Contains(r, "chat riêng") {
		t.Errorf("gõ trong nhóm → báo ảnh gửi chat riêng: %q", r)
	}
	select {
	case got := <-sent:
		if !strings.HasPrefix(got, "42|") || !strings.Contains(got, "GRL7EUWE") {
			t.Errorf("ảnh tem phải vào chat riêng chủ app: %q", got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("không gửi ảnh tem")
	}
	cfg.NoPrintPhoto = true
	if r := intemReply(cfg, "42", []string{"GRL7AAAA"}, time.Now().Add(time.Minute)); strings.Contains(r, "📷") {
		t.Errorf("đã tắt ảnh: %q", r)
	}
}

func pngOf(w, h int, dark image.Rectangle) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Bounds(), image.White, image.Point{}, draw.Src)
	draw.Draw(img, dark, image.Black, image.Point{}, draw.Src)
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}

func TestCropWhite(t *testing.T) {
	out, err := cropPNG(pngOf(200, 150, image.Rect(50, 40, 100, 90)))
	if err != nil {
		t.Fatal(err)
	}
	img, _ := png.Decode(bytes.NewReader(out))
	if b := img.Bounds(); b.Dx() != 50+2*snapPad || b.Dy() != 50+2*snapPad {
		t.Errorf("cắt lề: %v", b)
	}
	blank, _ := cropPNG(pngOf(30, 30, image.Rectangle{}))
	if img, _ := png.Decode(bytes.NewReader(blank)); img.Bounds().Dx() != 30 {
		t.Error("ảnh trắng giữ nguyên")
	}
}
