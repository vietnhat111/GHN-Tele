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

// Chạy tay: in thẳng (giả làm phần mềm khác) ra TRAM_RAW, xem bộ đếm có thấy đủ không.
func TestSpoolReal(t *testing.T) {
	name := os.Getenv("TRAM_RAW")
	if name == "" {
		t.Skip("không có TRAM_RAW")
	}
	h, err := openPrinter(name)
	if err != nil {
		t.Fatal(err)
	}
	defer pClosePrinter.Call(h)
	s := newStation(win{}, settings{Printer: name, Paired: true, Roll: newRoll(100, time.Now())}, func(k kind, title, note string) { t.Log(title, note) })
	stop := make(chan struct{})
	go countDirect(s, stop)
	time.Sleep(time.Second)
	for i := 0; i < 5; i++ {
		id, err := draw(h, name, "Phần mềm khác", testLabel(), inproto.Tune{})
		if err != nil {
			t.Fatal(err)
		}
		ownJobs.Lock()
		delete(ownJobs.at, id)
		ownJobs.Unlock()
		l, ok := listJobs(h)
		t.Logf("lệnh %d: %+v %v", id, l, ok)
		time.Sleep(700 * time.Millisecond)
	}
	s.handleLocalTest() // của trạm in: chỉ đếm 1 lần
	time.Sleep(3 * time.Second)
	close(stop)
	t.Logf("in thẳng %d, cuộn đã dùng %d, đoán %d", s.get().Direct, s.get().Roll.Used, s.get().Roll.Guess)
}

// Chạy tay: khám máy in TRAM_RAW.
func TestProbeReal(t *testing.T) {
	name := os.Getenv("TRAM_RAW")
	if name == "" {
		t.Skip("không có TRAM_RAW")
	}
	t.Logf("%+v", *probe(name))
	t.Log(usbDevice(1))
}
