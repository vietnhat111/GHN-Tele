package main

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"testing"

	"ghn-tele/inproto"
	"ghn-tele/vach"
)

// ghnLabel: tờ tem 80 × 80 mm vẽ 16 điểm / mm như bot gửi sang: mã vạch rộng 54 mm, chữ dựng đứng 2 bên.
func ghnLabel(code string) image.Image {
	const side, x0, wide = 1282, 208, 868
	img := image.NewGray(image.Rect(0, 0, side, side))
	for i := range img.Pix {
		img.Pix[i] = 255
	}
	pat, units := vach.Bars(code), 0
	for _, c := range pat {
		units += int(c - '0')
	}
	at := 0
	for i, c := range pat {
		next := at + int(c-'0')
		if i%2 == 0 {
			for x := x0 + at*wide/units; x < x0+next*wide/units; x++ {
				for y := 212; y < 390; y++ {
					img.SetGray(x, y, color.Gray{})
				}
			}
		}
		at = next
	}
	for y := 220; y < 400; y += 9 {
		for x := 0; x < 18; x++ {
			img.SetGray(90+x, y, color.Gray{})
			img.SetGray(1168+x, y, color.Gray{})
		}
	}
	return img
}

type seen struct {
	w, h int
	ink  []bool
}

func (s seen) Size() (int, int)  { return s.w, s.h }
func (s seen) Ink(x, y int) bool { return s.ink[y*s.w+x] }

// Mọi cỡ và hướng chỉnh được ở /in chinh: mã vạch vẫn đọc ra, các vạch rộng tròn chấm.
func TestRenderBarcodeEven(t *testing.T) {
	const code = "GRLTST01_1"
	img := ghnLabel(code)
	for zoom := 80; zoom <= 100; zoom += 2 {
		for rot := 0; rot < 4; rot++ {
			ink, w, h := render(img, page{640, 640, 203, 203}, inproto.Tune{Zoom: zoom, Rot: rot, Ink: rot - 1})
			again := append([]bool(nil), ink...)
			n := vach.Sharpen(again, w, h)
			if zoom >= 90 && n != 1 {
				t.Errorf("cỡ %d%% xoay %d: thấy %d mã", zoom, rot, n)
			}
			if l := vach.Read(seen{w, h, ink}); len(l) != 1 || l[0].Text != code {
				t.Errorf("cỡ %d%% xoay %d: đọc ra %v", zoom, rot, l)
			}
			for i := range ink {
				if ink[i] != again[i] {
					t.Fatalf("cỡ %d%% xoay %d: vạch chưa tròn chấm", zoom, rot)
				}
			}
			if out := os.Getenv("RENDER_OUT"); out != "" && rot == 0 && zoom == 88 {
				g := image.NewGray(image.Rect(0, 0, w, h))
				for i, b := range ink {
					if !b {
						g.Pix[i] = 255
					}
				}
				f, _ := os.Create(out)
				_ = png.Encode(f, g)
				f.Close()
			}
		}
	}
}
