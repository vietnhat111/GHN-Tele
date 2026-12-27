package main

// 📷 Chụp tem là in lại (2.110.0): ảnh có mã vạch hoặc mã QR (2.111.0) → đọc mã, hiện nút như lúc gửi trơn mã. Ảnh đọc xong bỏ ngay, không ghi ra đĩa.
// Ảnh không có mã thì im như trước (hoặc để AI trả lời nếu có gọi bot). Gửi cả album thì gom thành 1 danh sách.

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/jpeg"
	_ "image/png"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"ghn-tele/qr"
	"ghn-tele/rung"
	"ghn-tele/vach"
)

const (
	codePhotoMax = 12 << 20   // dung lượng 1 ảnh
	codePhotoPix = 50_000_000 // số điểm ảnh
	codePhotoSet = 40         // album quá ngần này ảnh thì thôi
)

var (
	albumWait = 2 * time.Second // Telegram gửi từng ảnh của album thành từng tin
	photoGet  = func(cfg Config, id string) ([]byte, error) { return tgDownload(cfg.TelegramToken, id, codePhotoMax) }

	albumMu   sync.Mutex
	albums    = map[string][]*tgIncoming{}
	photoRead sync.Mutex // đọc lần lượt, khỏi chiếm hết máy
	photoWG   sync.WaitGroup
)

// codePhotoID: ảnh nét nhất trong tin. Rỗng = tin không có ảnh đọc được.
func codePhotoID(m *tgIncoming) string {
	if m == nil {
		return ""
	}
	best := tgPhoto{}
	for _, p := range m.Photo {
		if p.FileSize <= codePhotoMax && p.Width >= best.Width {
			best = p
		}
	}
	if d := m.Document; best.FileID == "" && d != nil && d.FileSize <= codePhotoMax && (d.MimeType == "image/jpeg" || d.MimeType == "image/png") {
		return d.FileID
	}
	return best.FileID
}

// photoAsk: thuần — lời kèm ảnh muốn gì. cmd = «/in» trơn: in luôn. ask = có nhắc tới in, tem.
// said = nói rõ chữ «in»: đọc không ra thì phải trả lời. Có lời khác hẳn («hàng bể», «/in chu…») thì không phải nhờ in.
func photoAsk(caption string) (cmd, ask, said bool) {
	if c, args := cmdArgs(caption); c != "" {
		cmd = c == "in" && len(args) == 0
		return cmd, cmd, cmd
	}
	for _, w := range strings.FieldsFunc(strings.ToLower(caption), func(r rune) bool { return strings.ContainsRune(" \t\n.,!?:;", r) }) {
		said = said || w == "in"
		ask = ask || w == "in" || w == "tem"
	}
	return false, ask, said
}

// photoGray: ảnh → xám. Ảnh hỏng hay to bất thường thì báo lỗi.
func photoGray(data []byte) (g vach.Gray, err error) {
	c, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || c.Width < 1 || c.Height < 1 || c.Width > codePhotoPix/c.Height {
		return g, errors.New("ảnh hỏng hoặc quá lớn")
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return g, errors.New("ảnh hỏng")
	}
	b := img.Bounds()
	g = vach.Gray{W: b.Dx(), H: b.Dy(), Pix: make([]uint8, b.Dx()*b.Dy())}
	y, fast := img.(*image.YCbCr) // ảnh chụp: kênh sáng có sẵn
	for r := 0; r < g.H; r++ {
		if fast {
			at := y.YOffset(b.Min.X, b.Min.Y+r)
			copy(g.Pix[r*g.W:(r+1)*g.W], y.Y[at:at+g.W])
			continue
		}
		for x := 0; x < g.W; x++ {
			g.Pix[r*g.W+x] = color.GrayModel.Convert(img.At(b.Min.X+x, b.Min.Y+r)).(color.Gray).Y
		}
	}
	return g, nil
}

// photoCodes: thuần — các mã đơn trong ảnh, từ trên xuống. Đọc cả QR lẫn mã vạch: tem GHN in cùng 1 mã ở cả hai,
// rách hay loá mất cái này thì còn cái kia. Mã vạch hàng hoá, link quảng cáo… không tính.
// Không thấy mã nào mà ảnh bị rung tay thì gỡ nhoè rồi đọc lại.
func photoCodes(g vach.Gray) []string {
	out := mixCodes(qrFound(qr.Read(qr.Gray(g))), vach.Find(g))
	if len(out) == 0 {
		out = mixCodes(nil, vach.FindShaken(g, isLabelCode))
	}
	if len(out) == 0 {
		rung.Each(rung.Gray(g), func(r rung.Restored) bool {
			codes, bars := qrFound(qr.Quick(qr.Gray(r.Gray))), vach.Find(vach.Gray(r.Gray))
			for _, l := range [][]vach.Found{codes, bars} {
				for i := range l {
					l[i].X, l[i].Y = r.Source(l[i].X, l[i].Y)
				}
			}
			out = mixCodes(codes, bars)
			return len(out) > 0
		})
	}
	return out
}

func qrFound(l []qr.Code) (out []vach.Found) {
	for _, c := range l {
		out = append(out, vach.Found(c))
	}
	return out
}

// mixCodes: thuần — gộp mã từ QR và từ mã vạch. QR có phần tự sửa lỗi nên đáng tin hơn: mã vạch chỉ lệch 1–2 ký tự
// so với 1 mã QR mà không có mã vạch nào khớp QR đó thì là mã vạch đọc nhầm.
func mixCodes(codes, bars []vach.Found) (out []string) {
	codes, bars = orderCodes(codes), orderCodes(bars)
	have := func(l []vach.Found, c string) bool {
		return slices.ContainsFunc(l, func(f vach.Found) bool { return f.Text == c })
	}
	all := codes
	for _, b := range bars {
		wrong := slices.ContainsFunc(codes, func(q vach.Found) bool {
			return !have(bars, q.Text) && codeDiff(q.Text, b.Text) <= barSlip
		})
		if !wrong && !have(codes, b.Text) {
			all = append(all, b)
		}
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].Y+all[i].X/20 < all[j].Y+all[j].X/20 })
	for _, f := range all {
		if !slices.Contains(out, f.Text) {
			out = append(out, f.Text)
		}
	}
	return out
}

const barSlip = 2 // ký tự

// orderCodes: chỉ giữ mã đơn. GHN in mã toàn chữ hoa: có chữ thường là đọc nhầm.
func orderCodes(l []vach.Found) (out []vach.Found) {
	for _, f := range l {
		if raw := strings.TrimSpace(f.Text); isLabelCode(raw) {
			f.Text = orderCode(raw, false)
			out = append(out, f)
		}
	}
	return out
}

func isLabelCode(raw string) bool {
	c := orderCode(raw, false)
	return c != "" && raw == strings.ToUpper(raw) && codeSure(c)
}

// codeDiff: số ký tự khác nhau; độ dài khác nhau thì coi như khác hẳn.
func codeDiff(a, b string) (n int) {
	if len(a) != len(b) {
		return len(a) + len(b)
	}
	for i := range a {
		if a[i] != b[i] {
			n++
		}
	}
	return n
}

// photoIn: tin có ảnh gửi ở nơi được in tem → đọc mã chạy nền. false = để chỗ khác xử lý.
func photoIn(cfg Config, m *tgIncoming, now time.Time) bool {
	if cfg.StationKey == "" || !canPrint(cfg, m.From, rawIDString(m.Chat.ID)) || codePhotoID(m) == "" {
		return false
	}
	if m.Album == "" {
		if _, ask, _ := photoAsk(m.Caption); !ask && (cfg.NoPhotoCode || strings.TrimSpace(m.Caption) != "") {
			return false
		}
		photoStart(cfg, []*tgIncoming{m}, now)
		return true
	}
	key := rawIDString(m.Chat.ID) + "|" + m.Album
	albumMu.Lock()
	defer albumMu.Unlock()
	albums[key] = append(albums[key], m)
	if len(albums[key]) > 1 {
		return true
	}
	photoWG.Add(1)
	safeGo("gom album ảnh", func() {
		defer photoWG.Done()
		time.Sleep(albumWait)
		albumMu.Lock()
		l := albums[key]
		delete(albums, key)
		albumMu.Unlock()
		sort.SliceStable(l, func(i, k int) bool { return l[i].MessageID < l[k].MessageID })
		photoStart(cfg, l, now)
	})
	return true
}

// photoStart: đọc 1 ảnh hay 1 album rồi hiện nút in. Không có mã thì trả tin lại cho AI.
func photoStart(cfg Config, l []*tgIncoming, now time.Time) {
	caption := ""
	for _, m := range l {
		if caption == "" {
			caption = strings.TrimSpace(m.Caption)
		}
	}
	cmd, ask, said := photoAsk(caption)
	photoWG.Add(1)
	safeGo("đọc mã trong ảnh", func() {
		defer photoWG.Done()
		m, cfg := l[0], freshCfg(cfg)
		to := chatTarget{chat: rawIDString(m.Chat.ID), thread: m.MessageThreadID}
		var list listText
		var err error
		if (ask || caption == "" && !cfg.NoPhotoCode) && len(l) <= codePhotoSet {
			list, err = photoList(cfg, l)
		}
		if len(list.Codes) > 0 {
			owner := isOwner(cfg, m.From)
			who := intemWho{chat: to, owner: owner, inTeam: to.chat == cfg.TelegramChat, name: friendlyName(m.From.display()), from: rawIDString(m.From.ID)}
			if s := listOpen(cfg, who, list, cmd, false, now); s != "" {
				_ = sendTelegramAt(cfg, to, s, true)
			}
			return
		}
		taken := cmd
		for _, x := range l {
			taken = !cmd && maybeAI(cfg, x, now) || taken
		}
		if said && (cmd || !taken) {
			why := "chụp gần hơn, thẳng và đủ sáng, thấy trọn mã vạch hoặc mã QR"
			if err != nil {
				why = err.Error()
			}
			_ = sendTelegramAt(cfg, to, "📷 Em không đọc được mã đơn trong ảnh: "+esc(why)+". Hoặc gõ mã giúp em.", true)
		}
	})
}

func photoList(cfg Config, l []*tgIncoming) (out listText, err error) {
	photoRead.Lock()
	defer photoRead.Unlock()
	out.Shots = len(l)
	seen := map[string]bool{}
	for _, m := range l {
		data, e := photoGet(cfg, codePhotoID(m))
		var g vach.Gray
		if e == nil {
			g, e = photoGray(data)
		}
		var codes []string
		if e == nil {
			codes = photoCodes(g)
		} else {
			err = e
			logf("[in] Ảnh gửi để đọc mã: %v", e)
		}
		if len(codes) == 0 {
			out.Blank++
		}
		for _, c := range codes {
			if !seen[c] {
				seen[c] = true
				out.Codes = append(out.Codes, c)
			}
		}
	}
	return out, err
}

// photoHead: thuần — dòng đầu thẻ in đọc từ ảnh.
func photoHead(l listText) string {
	s := "📷 Đọc từ ảnh"
	if l.Shots > 1 {
		s = fmt.Sprintf("📷 Đọc từ %d ảnh", l.Shots)
	} else if len(l.Codes) > 1 {
		s += ", thiếu tem nào thì chụp gần hơn giúp em"
	}
	return s
}
