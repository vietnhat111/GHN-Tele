package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"mime/multipart"
	"net/http"
	"strings"
	"time"
)

// Ảnh tem (2.65.0, 2.65.1 thành mặc định): chụp trang tem (Chrome ẩn, chỉ chụp không in), cắt lề trắng,
// gửi vào chat riêng của chủ app. Vào nhóm chỉ khi có người bấm Xem tem (intem_nhom.go).

const (
	snapW, snapH  = 700, 2400 // cao đủ cho tem 2–3 tờ (trang tem căn giữa → cửa sổ thấp bị mất phần đầu)
	snapTimeout   = 40 * time.Second
	snapPad       = 24  // lề giữ lại quanh tem (px)
	snapWhiteness = 235 // điểm sáng hơn mức này coi là nền trắng
)

var (
	intemSnap    = snapLabel // test thay được
	tgSendPhotos = tgSendPhotosHTTP
)

// cropWhite: thuần — cắt lề trắng quanh nội dung, chừa snapPad. Ảnh toàn trắng → giữ nguyên.
func cropWhite(img image.Image) image.Image { return cropWhitePad(img, snapPad) }

func cropWhitePad(img image.Image, pad int) image.Image {
	b, in := img.Bounds(), inkBox(img)
	if in.Empty() {
		return img
	}
	r := image.Rect(in.Min.X-pad, in.Min.Y-pad, in.Max.X+pad, in.Max.Y+pad).Intersect(b)
	out := image.NewGray(image.Rect(0, 0, r.Dx(), r.Dy()))
	draw.Draw(out, out.Bounds(), img, r.Min, draw.Src)
	return out
}

// inkBox: thuần — khung vừa sát phần có chữ. Rỗng = ảnh trắng.
func inkBox(img image.Image) image.Rectangle {
	b := img.Bounds()
	minX, minY, maxX, maxY := b.Max.X, b.Max.Y, b.Min.X-1, b.Min.Y-1
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if grayAt(img, x, y) < snapWhiteness {
				minX, minY = min(minX, x), min(minY, y)
				maxX, maxY = max(maxX, x), max(maxY, y)
			}
		}
	}
	if maxX < minX {
		return image.Rectangle{}
	}
	return image.Rect(minX, minY, maxX+1, maxY+1)
}

// padWhite: thuần — cắt sát nội dung rồi thêm viền trắng snapPad.
func padWhite(img image.Image) image.Image {
	t := cropWhitePad(img, 0)
	b := t.Bounds()
	out := image.NewGray(image.Rect(0, 0, b.Dx()+2*snapPad, b.Dy()+2*snapPad))
	draw.Draw(out, out.Bounds(), image.White, image.Point{}, draw.Src)
	draw.Draw(out, image.Rect(snapPad, snapPad, snapPad+b.Dx(), snapPad+b.Dy()), t, b.Min, draw.Src)
	return out
}

// intemSendShots: gửi ảnh tem (≥2 → 1 album) vào `to` (chat riêng chủ app).
// buttons: kèm nút «In giấy». Telegram không cho gắn nút vào album → nút nằm ở tin ngay dưới.
func intemSendShots(cfg Config, to chatTarget, shots []temShot, at time.Time, buttons bool) error {
	if to.chat == "" {
		return errors.New("app chưa có chat riêng của chủ app")
	}
	var codes []string
	for _, s := range shots {
		codes = append(codes, "<b>"+s.code+"</b>"+s.tag())
	}
	cap := "🖨 Tem " + strings.Join(codes, ", ") + " · " + at.Format("15:04 02/01")
	var keys map[string]interface{}
	if buttons {
		id := temPut(shots, at)
		temMu.Lock()
		keys = temCards[id].keyboard(id)
		temMu.Unlock()
	}
	onPhoto := keys
	if len(shots) > 1 {
		onPhoto = nil
	}
	if _, err := tgSendPhotos(cfg.TelegramToken, to, shots, cap, onPhoto); err != nil {
		logf("[in] Gửi ảnh tem lỗi: %v", err)
		return err
	}
	if keys != nil && onPhoto == nil {
		p := tgSendParams(to.chat, to.thread, "👆 Xem ảnh rồi bấm in:", true)
		p["reply_markup"] = keys
		if err := tgCall(cfg.TelegramToken, "sendMessage", p); err != nil {
			logf("[in] Gửi nút in tem lỗi: %v", err)
			return errors.New("ảnh đã gửi nhưng nút in chưa gửi được, anh gõ /in lại từng mã")
		}
	}
	return nil
}

// captionTop: chữ nằm trên ảnh. Ảnh đứng ngay dưới tin có nút thì Telegram trên Android che mất phần đầu ảnh (28/12/2026).
const captionTop = "show_caption_above_media"

// clockRoom: Telegram đè giờ gửi lên góc dưới bên phải ảnh, cao chừng này phần bề ngang.
const clockRoom = .1

// viewPNG: thuần — tem để xem trên điện thoại: chừa trắng bên dưới cho giờ gửi, khỏi che số kiện; thêm trắng 2 bên cho
// vuông, vì ảnh cao hơn bề ngang thì Telegram cắt mất đầu và đáy ở khung chat. Ảnh đem in không qua đây.
func viewPNG(data []byte) []byte {
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return data
	}
	img = toGray(img)
	b, in := img.Bounds(), inkBox(img)
	if in.Empty() {
		return data
	}
	w := b.Dx()
	h := b.Dy() + max(int(float64(max(w, b.Dy()))*clockRoom)-(b.Max.Y-in.Max.Y), 0)
	if w = max(w, h); w == b.Dx() && h == b.Dy() {
		return data
	}
	left := (w - b.Dx()) / 2
	out := image.NewGray(image.Rect(0, 0, w, h))
	draw.Draw(out, out.Bounds(), image.White, image.Point{}, draw.Src)
	draw.Draw(out, image.Rect(left, 0, left+b.Dx(), b.Dy()), img, b.Min, draw.Src)
	if small, err := pngFast(out); err == nil {
		return small
	}
	return data
}

// tgSendPhotosHTTP: 1 ảnh → sendPhoto, nhiều ảnh → sendMediaGroup (chú thích ở ảnh đầu). Trả id các tin.
func tgSendPhotosHTTP(token string, to chatTarget, shots []temShot, caption string, keys map[string]interface{}) ([]int64, error) {
	if to.only != "" {
		return nil, errors.New("tin riêng trong nhóm phải gửi qua ephPhoto")
	}
	raw, err := tgPhotosRaw(token, to, shots, caption, keys)
	if err != nil {
		return nil, err
	}
	return msgIDs(raw), nil
}

// tgPhotosRaw: gửi ảnh, trả nguyên kết quả của Telegram.
func tgPhotosRaw(token string, to chatTarget, shots []temShot, caption string, keys map[string]interface{}) (json.RawMessage, error) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	_ = w.WriteField("chat_id", to.chat)
	if to.thread > 0 {
		_ = w.WriteField("message_thread_id", fmt.Sprint(to.thread))
	}
	_ = w.WriteField("disable_notification", "true")
	if to.secret {
		_ = w.WriteField("protect_content", "true")
	}
	if to.only != "" {
		_ = w.WriteField("ephemeral_message_parameters", ephParams(to.only))
	}
	method := "sendPhoto"
	if len(shots) == 1 {
		_ = w.WriteField("caption", caption)
		_ = w.WriteField(captionTop, "true")
		_ = w.WriteField("parse_mode", "HTML")
		if keys != nil {
			kj, _ := json.Marshal(keys)
			_ = w.WriteField("reply_markup", string(kj))
		}
		fw, _ := w.CreateFormFile("photo", "tem-"+shots[0].code+".png")
		_, _ = fw.Write(viewPNG(shots[0].png))
	} else {
		method = "sendMediaGroup"
		var media []map[string]interface{}
		for i := range shots {
			m := map[string]interface{}{"type": "photo", "media": fmt.Sprintf("attach://p%d", i)}
			if i == 0 {
				m["caption"], m["parse_mode"], m[captionTop] = caption, "HTML", true
			}
			media = append(media, m)
		}
		mj, _ := json.Marshal(media)
		_ = w.WriteField("media", string(mj))
		for i, s := range shots {
			fw, _ := w.CreateFormFile(fmt.Sprintf("p%d", i), "tem-"+s.code+".png")
			_, _ = fw.Write(viewPNG(s.png))
		}
	}
	_ = w.Close()
	req, _ := http.NewRequest("POST", tgBase+"/bot"+token+"/"+method, &buf)
	req.Header.Set("Content-Type", w.FormDataContentType())
	resp, err := (&http.Client{Timeout: 90 * time.Second}).Do(req)
	if err != nil {
		err = hideErr(err)
		return nil, errors.New(friendlyNetErr(err))
	}
	defer resp.Body.Close()
	var r struct {
		Ok          bool            `json:"ok"`
		Description string          `json:"description"`
		Result      json.RawMessage `json:"result"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&r)
	if !r.Ok {
		return nil, fmt.Errorf("Telegram: %s (http %d)", r.Description, resp.StatusCode)
	}
	return r.Result, nil
}

// msgIDs: thuần — id tin từ kết quả sendPhoto (1 tin) hoặc sendMediaGroup (mảng tin).
func msgIDs(res json.RawMessage) []int64 {
	type m struct {
		ID int64 `json:"message_id"`
	}
	var one m
	if json.Unmarshal(res, &one) == nil && one.ID > 0 {
		return []int64{one.ID}
	}
	var many []m
	_ = json.Unmarshal(res, &many)
	var ids []int64
	for _, x := range many {
		ids = append(ids, x.ID)
	}
	return ids
}
