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

// Ảnh tem (2.65.0, 2.65.1 thành mặc định): chụp trang tem (Chrome ẩn, chỉ chụp không in), cắt lề trắng,
// gửi vào chat riêng của chủ app; vào nhóm chỉ khi chủ app bật /in nhom bat (2.66.0).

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

// intemSendSnap: chụp tem, gửi vào `to` (chat riêng chủ app, hoặc nhóm khi đã bật /in nhom).
func intemSendSnap(cfg Config, to chatTarget, code, link string, at time.Time) error {
	if to.chat == "" {
		return errors.New("app chưa có chat riêng của chủ app")
	}
	raw, err := intemSnap(link)
	if err == nil {
		raw, err = cropPNG(raw)
	}
	if err != nil {
		logf("[in] Không chụp được tem %s: %v", code, err)
		return err
	}
	cap := "🧾 Tem <b>" + code + "</b> · " + at.Format("15:04 02/01")
	if err := tgSendPhoto(cfg.TelegramToken, to, "tem-"+code+".png", raw, cap); err != nil {
		logf("[in] Gửi ảnh tem %s lỗi: %v", code, err)
		return err
	}
	return nil
}

func tgSendPhotoHTTP(token string, to chatTarget, name string, data []byte, caption string) error {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	_ = w.WriteField("chat_id", to.chat)
	if to.thread > 0 {
		_ = w.WriteField("message_thread_id", fmt.Sprint(to.thread))
	}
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
