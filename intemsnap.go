package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"mime/multipart"
	"net/http"
	"time"
)

// Ảnh tem vừa in (2.65.0): chụp trang tem (Chrome ẩn, chỉ chụp không in), cắt bỏ lề trắng, gửi vào
// CHAT RIÊNG của chủ app — tem có tên / địa chỉ khách nên không bao giờ gửi vào nhóm.
// Tắt / bật: /in anh tat · /in anh bat.

const (
	snapW, snapH  = 700, 820
	snapTimeout   = 40 * time.Second
	snapPad       = 24  // lề giữ lại quanh tem (px)
	snapWhiteness = 235 // điểm sáng hơn mức này coi là nền trắng
)

var (
	intemSnap   = snapLabel // test thay được
	tgSendPhoto = tgSendPhotoHTTP
)

// cropWhite: thuần — cắt lề trắng quanh nội dung, chừa snapPad. Ảnh toàn trắng → giữ nguyên.
func cropWhite(img image.Image) image.Image {
	b := img.Bounds()
	minX, minY, maxX, maxY := b.Max.X, b.Max.Y, b.Min.X-1, b.Min.Y-1
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			g := color.GrayModel.Convert(img.At(x, y)).(color.Gray)
			if g.Y < snapWhiteness {
				minX, minY = min(minX, x), min(minY, y)
				maxX, maxY = max(maxX, x), max(maxY, y)
			}
		}
	}
	if maxX < minX {
		return img
	}
	r := image.Rect(max(minX-snapPad, b.Min.X), max(minY-snapPad, b.Min.Y), min(maxX+snapPad+1, b.Max.X), min(maxY+snapPad+1, b.Max.Y))
	out := image.NewRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
	draw.Draw(out, out.Bounds(), img, r.Min, draw.Src)
	return out
}

func cropPNG(data []byte) ([]byte, error) {
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, errors.New("ảnh chụp tem hỏng")
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, cropWhite(img)); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// intemSendSnap: chạy nền sau khi in xong.
func intemSendSnap(cfg Config, code, link string, at time.Time) {
	if cfg.NoPrintPhoto || cfg.TelegramPersonal == "" {
		return
	}
	raw, err := intemSnap(link)
	if err == nil {
		raw, err = cropPNG(raw)
	}
	if err != nil {
		logf("[in] Không chụp được tem %s: %v", code, err)
		_ = sendTelegramAt(cfg, chatTarget{chat: cfg.TelegramPersonal}, "🖨 Tem <b>"+code+"</b> đã gửi ra máy in nhưng em không chụp được ảnh tem ("+esc(err.Error())+").", true)
		return
	}
	cap := "🖨 Tem <b>" + code + "</b> · in lúc " + at.Format("15:04 02/01")
	if err := tgSendPhoto(cfg.TelegramToken, cfg.TelegramPersonal, "tem-"+code+".png", raw, cap); err != nil {
		logf("[in] Gửi ảnh tem %s lỗi: %v", code, err)
	}
}

func tgSendPhotoHTTP(token, chat, name string, data []byte, caption string) error {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	_ = w.WriteField("chat_id", chat)
	_ = w.WriteField("caption", caption)
	_ = w.WriteField("parse_mode", "HTML")
	_ = w.WriteField("disable_notification", "true")
	fw, _ := w.CreateFormFile("photo", name)
	_, _ = fw.Write(data)
	_ = w.Close()
	req, _ := http.NewRequest("POST", tgBase+"/bot"+token+"/sendPhoto", &buf)
	req.Header.Set("Content-Type", w.FormDataContentType())
	resp, err := (&http.Client{Timeout: 60 * time.Second}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var r struct {
		Ok          bool   `json:"ok"`
		Description string `json:"description"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&r)
	if !r.Ok {
		return fmt.Errorf("Telegram: %s (http %d)", r.Description, resp.StatusCode)
	}
	return nil
}
