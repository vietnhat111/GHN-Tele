package main

import (
	"bytes"
	"errors"
	"net/http"
	"os"
	"testing"
	"time"

	"ghn-tele/inproto"
)

// Chạy tay: đặt TRAM_RAW = tên máy in thật để thử đẩy dữ liệu thô.
func TestRawReal(t *testing.T) {
	name := os.Getenv("TRAM_RAW")
	if name == "" {
		t.Skip("không có TRAM_RAW")
	}
	t.Logf("driver=%q tình trạng=%q", win{}.Driver(name), win{}.Trouble(name))
	data := append([]byte("SIZE 80 mm,80 mm\r\n\x00\xff"), bytes.Repeat([]byte("BITMAP\x01"), 200000)...)
	if err := (win{}).Raw(name, rawTitle, data); err != nil && !errors.Is(err, errQueued) {
		t.Error(err)
	}
}

// Chạy tay: trạm in thật, không cửa sổ, in ra TRAM_RAW trong TRAM_SEC — để bot (TestRawStation) gửi danh sách dài sang.
func TestRawStationServe(t *testing.T) {
	name, sec := os.Getenv("TRAM_RAW"), os.Getenv("TRAM_SEC")
	if name == "" || sec == "" {
		t.Skip("không có TRAM_RAW, TRAM_SEC")
	}
	d, err := time.ParseDuration(sec + "s")
	if err != nil {
		t.Fatal(err)
	}
	s := newStation(win{}, settings{Printer: name, Paired: true}, func(k kind, title, note string) { t.Log(title, note) })
	s.srv.SetKey(inproto.NewKey("ABCDEFGHJKLM"))
	srv := &http.Server{Addr: ":" + inproto.Port, Handler: &s.srv, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: readWait}
	time.AfterFunc(d, func() { srv.Close() })
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		t.Error(err)
	}
}
