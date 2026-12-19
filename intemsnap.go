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
	"math"
	"mime/multipart"
	"net/http"
	"time"
)

// Ảnh tem (2.65.0, 2.65.1 thành mặc định): chụp trang tem (Chrome ẩn, chỉ chụp không in), cắt lề trắng,
// gửi vào chat riêng của chủ app; vào nhóm chỉ khi chủ app bật /in nhom bat (2.66.0).

const (
	snapW, snapH  = 700, 2400 // cao đủ cho tem 2–3 tờ (trang tem căn giữa → cửa sổ thấp bị mất phần đầu)
	snapTimeout   = 40 * time.Second
	snapPad       = 24  // lề giữ lại quanh tem (px)
	snapWhiteness = 235 // điểm sáng hơn mức này coi là nền trắng
)

var (
	intemSnap   = snapLabel // test thay được
	tgSendPhoto = tgSendPhotoHTTP
)

// cropWhite: thuần — cắt lề trắng quanh nội dung, chừa snapPad. Ảnh toàn trắng → giữ nguyên.
func cropWhite(img image.Image) image.Image { return cropWhitePad(img, snapPad) }

func cropWhitePad(img image.Image, pad int) image.Image {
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
	r := image.Rect(max(minX-pad, b.Min.X), max(minY-pad, b.Min.Y), min(maxX+pad+1, b.Max.X), min(maxY+pad+1, b.Max.Y))
	out := image.NewRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
	draw.Draw(out, out.Bounds(), img, r.Min, draw.Src)
	return out
}

// labelOnly: thuần — ảnh chụp trang tem → 1 tờ tem, cắt sát rồi thêm viền trắng snapPad.
func labelOnly(img image.Image) image.Image {
	t := cropWhitePad(firstCopy(cropWhitePad(img, 0)), 0)
	b := t.Bounds()
	out := image.NewRGBA(image.Rect(0, 0, b.Dx()+2*snapPad, b.Dy()+2*snapPad))
	draw.Draw(out, out.Bounds(), image.White, image.Point{}, draw.Src)
	draw.Draw(out, image.Rect(snapPad, snapPad, snapPad+b.Dx(), snapPad+b.Dy()), t, b.Min, draw.Src)
	return out
}

// firstCopy: thuần — trang tem cồng kềnh có 2–3 tờ GIỐNG NHAU xếp dọc → chỉ giữ tờ đầu.
// Cách làm: đếm điểm đen mỗi hàng, tìm khoảng lặp P mà hàng y và y+P gần như trùng nhau.
// Không thấy lặp rõ (tem 1 tờ) → giữ nguyên.
func firstCopy(img image.Image) image.Image {
	b := img.Bounds()
	h := b.Dy()
	if h < 200 {
		return img
	}
	prof := make([]float64, h)
	total := 0.0
	for y := 0; y < h; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if color.GrayModel.Convert(img.At(x, b.Min.Y+y)).(color.Gray).Y < snapWhiteness {
				prof[y]++
			}
		}
		total += prof[y]
	}
	if total == 0 {
		return img
	}
	mean := total / float64(h)
	score := func(p int) float64 {
		d := 0.0
		for y := 0; y+p < h; y++ {
			d += math.Abs(prof[y] - prof[y+p])
		}
		return d / float64(h-p) / mean
	}
	best, bestP := math.MaxFloat64, 0
	scores := map[int]float64{}
	for p := h / 4; p <= h*3/4; p++ {
		sc := score(p)
		scores[p] = sc
		if sc < best {
			best, bestP = sc, p
		}
	}
	if bestP == 0 || best > copyMatchMax {
		return img
	}
	for p := h / 4; p < bestP; p++ { // 3 tờ: khoảng lặp nhỏ nhất (1 tờ) cũng khớp gần bằng
		if scores[p] <= best*1.3+0.02 && scores[p] <= copyMatchMax {
			bestP = p
			break
		}
	}
	out := image.NewRGBA(image.Rect(0, 0, b.Dx(), bestP))
	draw.Draw(out, out.Bounds(), img, b.Min, draw.Src)
	return out
}

const copyMatchMax = 0.12 // độ lệch trung bình (so với mật độ đen trung bình) để coi 2 đoạn là cùng 1 tem

func cropPNG(data []byte) ([]byte, error) {
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, errors.New("ảnh chụp tem hỏng")
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, labelOnly(img)); err != nil {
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
