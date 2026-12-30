package main

import (
	"errors"
	"image"
	"image/color"
	"math/rand"
	"testing"
	"time"
)

// slowDisk: ghi đĩa chậm / hỏng.
type slowDisk struct {
	fakeMachine
	gate  chan struct{}
	saves int
	bad   error
}

func (d *slowDisk) Save(s settings) error {
	d.saves++
	if d.gate != nil {
		<-d.gate
	}
	d.saved = s
	return d.bad
}

func TestSlowDiskDoesNotBlockReaders(t *testing.T) {
	d := &slowDisk{gate: make(chan struct{})}
	s := newStation(d, settings{Printer: "XP"}, func(kind, string, string) {})
	done := make(chan error, 1)
	go func() { done <- s.edit(func(c *settings) { c.Count = 7 }) }()
	for end := time.Now().Add(2 * time.Second); s.get().Count != 7; time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("đang ghi đĩa mà không đọc được cài đặt")
		}
	}
	close(d.gate)
	if err := <-done; err != nil || d.saved.Count != 7 {
		t.Error(err, d.saved)
	}
	n := d.saves
	if _ = s.edit(func(*settings) {}); d.saves != n {
		t.Error("không đổi gì thì không ghi")
	}
	d.bad = errors.New("đầy đĩa")
	if s.edit(func(c *settings) { c.Count = 8 }) == nil {
		t.Error("ghi hỏng phải báo")
	}
	d.bad = nil
	if err := s.edit(func(*settings) {}); err != nil || d.saved.Count != 8 {
		t.Error("lần trước ghi hỏng thì lần sau phải ghi lại", d.saved)
	}
}

func TestSafely(t *testing.T) {
	said := ""
	s := newStation(&fakeMachine{}, settings{}, func(_ kind, title, _ string) { said = title })
	safely(s, "Việc A", func() { panic("x") })
	if said != "Việc A gặp lỗi lạ" {
		t.Error(said)
	}
}

// Đường tắt cho ảnh xám phải ra đúng từng điểm như cách cũ, kể cả ảnh cắt từ ảnh lớn hơn.
func TestGrayShortcut(t *testing.T) {
	g := image.NewGray(image.Rect(0, 0, 61, 47))
	for i := range g.Pix {
		g.Pix[i] = uint8(rand.Intn(256))
	}
	for _, img := range []image.Image{g, g.SubImage(image.Rect(5, 9, 40, 33))} {
		b := img.Bounds()
		got := grayOf(img)
		for y := 0; y < b.Dy(); y++ {
			for x := 0; x < b.Dx(); x++ {
				if want := color.GrayModel.Convert(img.At(b.Min.X+x, b.Min.Y+y)).(color.Gray).Y; got[y*b.Dx()+x] != want {
					t.Fatal(b, x, y)
				}
			}
		}
	}
}
