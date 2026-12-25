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
	"strings"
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
	intemSnap    = snapLabel // test thay được
	tgSendPhotos = tgSendPhotosHTTP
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

type temShot struct {
	code string
	png  []byte
}

const temDelHours = 24 // ảnh tem trong nhóm tự xoá sau bấy nhiêu giờ

// intemShot: chụp trang tem → ảnh PNG 1 tờ.
func intemShot(link string) ([]byte, error) {
	raw, err := intemSnap(link)
	if err != nil {
		return nil, err
	}
	return cropPNG(raw)
}

// intemSendShots: gửi ảnh tem (≥2 → 1 album) vào `to`; trong nhóm thì hẹn xoá sau 24 giờ.
// buttons: kèm nút «In giấy». Telegram không cho gắn nút vào album → nút nằm ở tin ngay dưới.
func intemSendShots(cfg Config, to chatTarget, shots []temShot, at time.Time, buttons bool) error {
	if to.chat == "" {
		return errors.New("app chưa có chat riêng của chủ app")
	}
	var codes []string
	for _, s := range shots {
		codes = append(codes, "<b>"+s.code+"</b>")
	}
	cap := "🖨 Tem " + strings.Join(codes, ", ") + " · " + at.Format("15:04 02/01")
	if strings.HasPrefix(to.chat, "-") {
		cap += "\n🧹 Ảnh tự xoá sau 24 giờ"
	}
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
	ids, err := tgSendPhotos(cfg.TelegramToken, to, shots, cap, onPhoto)
	if err != nil {
		logf("[in] Gửi ảnh tem lỗi: %v", err)
		return err
	}
	if keys != nil && onPhoto == nil {
		p := tgSendParams(to.chat, to.thread, "👆 Xem ảnh rồi bấm in:", true)
		p["reply_markup"] = keys
		res, err := tgCallResult(cfg.TelegramToken, "sendMessage", p)
		if err != nil {
			logf("[in] Gửi nút in tem lỗi: %v", err)
			return errors.New("ảnh đã gửi nhưng nút in chưa gửi được, anh gõ /in lại từng mã")
		}
		ids = append(ids, msgIDs(res)...)
	}
	if strings.HasPrefix(to.chat, "-") {
		for _, id := range ids {
			rememberDelAfter(to.chat, id, temDelHours, at)
		}
	}
	return nil
}

// tgSendPhotosHTTP: 1 ảnh → sendPhoto, nhiều ảnh → sendMediaGroup (chú thích ở ảnh đầu). Trả id các tin.
func tgSendPhotosHTTP(token string, to chatTarget, shots []temShot, caption string, keys map[string]interface{}) ([]int64, error) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	_ = w.WriteField("chat_id", to.chat)
	if to.thread > 0 {
		_ = w.WriteField("message_thread_id", fmt.Sprint(to.thread))
	}
	_ = w.WriteField("disable_notification", "true")
	method := "sendPhoto"
	if len(shots) == 1 {
		_ = w.WriteField("caption", caption)
		_ = w.WriteField("parse_mode", "HTML")
		if keys != nil {
			kj, _ := json.Marshal(keys)
			_ = w.WriteField("reply_markup", string(kj))
		}
		fw, _ := w.CreateFormFile("photo", "tem-"+shots[0].code+".png")
		_, _ = fw.Write(shots[0].png)
	} else {
		method = "sendMediaGroup"
		var media []map[string]string
		for i := range shots {
			m := map[string]string{"type": "photo", "media": fmt.Sprintf("attach://p%d", i)}
			if i == 0 {
				m["caption"], m["parse_mode"] = caption, "HTML"
			}
			media = append(media, m)
		}
		mj, _ := json.Marshal(media)
		_ = w.WriteField("media", string(mj))
		for i, s := range shots {
			fw, _ := w.CreateFormFile(fmt.Sprintf("p%d", i), "tem-"+s.code+".png")
			_, _ = fw.Write(s.png)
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
	return msgIDs(r.Result), nil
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
