package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
)

// /in MÃ — tem nhiệt 80×80 của 1 đơn (2.64.0). Từ 2.65.1: mặc định CHỈ gửi ảnh tem vào chat riêng chủ app;
// «/in may bat» mới in giấy ra máy kho. Từ 2.81.0: có trạm in (/in tram) thì giấy ra ở trạm in — intem_station.go.
//
// Giống hệt anh bấm «In nhiệt (80×80)» trên nhanh.ghn.vn/lastmile/print-return:
//  1. hỏi GHN link tem: POST nhanh-api…/order/gen-link-80x80 {"order_codes":"MÃ"} (phiên đăng nhập của app)
//  2. mở link online-gateway.ghn.vn/…/print80x80 bằng Chrome/Edge chế độ in thẳng (--kiosk-printing)
//     → in ra MÁY IN MẶC ĐỊNH của Windows, cửa sổ tự đóng sau vài giây.
//
// Tem có tên / địa chỉ khách → ảnh tem chỉ vào chat riêng chủ app, không vào nhóm.
// Chủ app; từ 2.103.0 cả anh em trong nhóm kho (đã /in nhom bat) xem và in giấy được, cài đặt vẫn của chủ app.
// Mỗi dòng 1 mã → in theo danh sách (intem_list.go); cùng mã trong 1 phút phải gõ «/in MÃ lai» (tránh bấm nhầm in 2 tem).

var (
	intemBase     = "https://nhanh-api.ghn.vn" // biến để test thay được
	intemOpen     = openPrintWindow            // mở trình duyệt in thẳng (printwin_*.go); test thay được
	intemMenuSync = syncGroupMenu
)

const (
	intemPath       = "/api/lastmile/v2/order/gen-link-80x80"
	intemLinkHost   = "online-gateway.ghn.vn"
	intemRepeatGap  = time.Minute      // cùng mã trong khoảng này → phải xác nhận in lại
	intemMinGap     = 5 * time.Second  // giữa 2 lần in bất kỳ
	intemWindowLife = 20 * time.Second // cửa sổ in mở bấy lâu rồi tự đóng
)

var intemCodeRe = regexp.MustCompile(`^[A-Z0-9]{6,16}$`)

const intemMaxCodes = 10 // nhiều hơn thì in theo danh sách (1 album Telegram tối đa 10 ảnh)

// intemArgs: thuần — "/in grl7tst3", "/in M1 M2 M3", "/in M1 lai" → các mã (viết hoa, bỏ trùng), có xác nhận in lại không.
// Mã cách nhau bằng dấu cách, dấu phẩy hoặc xuống dòng.
func intemArgs(args []string) (codes []string, again bool, err error) {
	var toks []string
	for _, a := range args {
		toks = append(toks, strings.FieldsFunc(a, func(r rune) bool { return r == ',' || r == ';' || r == '\n' || r == ' ' })...)
	}
	if n := len(toks); n > 0 {
		switch strings.ToLower(toks[n-1]) {
		case "lai", "lại", "again":
			again, toks = true, toks[:n-1]
		}
	}
	if len(toks) == 0 {
		return nil, false, errors.New("thiếu mã đơn")
	}
	seen := map[string]bool{}
	for _, t := range toks {
		c := strings.ToUpper(strings.TrimSpace(t))
		if !intemCodeRe.MatchString(c) {
			return nil, false, fmt.Errorf("mã «%s» không giống mã đơn GHN", clip(t, 20))
		}
		if !seen[c] {
			seen[c] = true
			codes = append(codes, c)
		}
	}
	return codes, again, nil
}

// intemParse: thuần — đọc trả lời GHN, chỉ nhận link tem của đúng máy chủ in GHN.
func intemParse(code int, data []byte) (string, error) {
	var r struct {
		Code    int    `json:"code"`
		Status  string `json:"status"`
		Message string `json:"message"`
		Data    string `json:"data"`
	}
	if json.Unmarshal(data, &r) != nil {
		return "", fmt.Errorf("GHN trả lời lạ (http %d)", code)
	}
	if code == 401 || code == 403 {
		return "", errors.New("phiên đăng nhập GHN của app hết hạn hoặc không đủ quyền")
	}
	if code != 200 || r.Code != 0 || r.Data == "" {
		msg := r.Message
		if strings.HasPrefix(msg, "http") {
			msg = ""
		}
		return "", fmt.Errorf("GHN không tạo được tem (http %d %s)", code, clip(msg, 120))
	}
	u, err := url.Parse(r.Data)
	if err != nil || u.Scheme != "https" || u.Host != intemLinkHost {
		return "", errors.New("link tem không phải của máy chủ in GHN — em không mở")
	}
	return r.Data, nil
}

func intemFetch(cfg Config, code string) (string, error) {
	if cfg.Session == "" || cfg.LocationID == "" {
		return "", errors.New("app chưa có phiên đăng nhập GHN hoặc mã kho")
	}
	st, data, err := httpJSON("POST", intemBase+intemPath, map[string]string{
		"Authorization": "Bearer " + cfg.Session,
		"Origin":        "https://nhanh.ghn.vn",
		"Referer":       "https://nhanh.ghn.vn/",
		"X-WarehouseId": cfg.LocationID,
	}, map[string]string{"order_codes": code})
	if err != nil {
		return "", errors.New(friendlyNetErr(err))
	}
	return intemParse(st, data)
}

var (
	intemMu   sync.Mutex // 1 lần in một lúc
	intemLast = map[string]time.Time{}
	intemAny  time.Time
)

// intemWho: ai gõ /in, gõ ở đâu (bot.go quyết định quyền).
type intemWho struct {
	chat   chatTarget // nơi gõ lệnh
	owner  bool
	inTeam bool   // gõ trong nhóm kho và chủ app đã bật /in nhom bat → xem và in như chủ app, ảnh tem gửi thẳng vào nhóm
	text   string // nguyên tin nhắn (để đọc danh sách mỗi dòng 1 mã)
	name   string
}

// print: được in giấy không.
func (w intemWho) print() bool { return w.owner || w.inTeam }

// photoTo: nơi gửi ảnh tem — nhóm (đã cho phép) hoặc chat riêng chủ app.
func (w intemWho) photoTo(cfg Config) chatTarget {
	if w.inTeam {
		return w.chat
	}
	return chatTarget{chat: cfg.TelegramPersonal}
}

// intemReply: lấy tem từng mã → gửi ẢNH tem (nhiều mã = 1 album); chủ app bật «in máy kho» thì CHỈ lệnh
// của chủ app in giấy thêm. Ảnh tem trong nhóm tự xoá sau 24 giờ. Trả "" khi không cần nhắn thêm.
func intemReply(cfg Config, who intemWho, args []string, now time.Time) string {
	if l, ok := listParse(who.text, true); ok && who.print() && strings.Contains(strings.TrimSpace(who.text), "\n") {
		return listOpen(cfg, who, l, true, now)
	}
	if len(args) > 0 {
		switch args[0] {
		case "may", "máy", "nhom", "nhóm", "tram", "trạm":
			if !who.owner {
				return "🔒 Chỉ chủ app đổi cài đặt in tem."
			}
			if args[0] == "tram" || args[0] == "trạm" {
				return stationCommand(cfg, args[1:], who.chat.chat == cfg.TelegramPersonal)
			}
			if args[0] == "may" || args[0] == "máy" {
				return intemPaperSetting(cfg, args[1:])
			}
			return intemTeamSetting(cfg, args[1:])
		}
	}
	if who.print() && len(args) > 0 {
		if !who.owner && intemOwnerOnly(args) {
			return "🔒 Mục này chỉ chủ app dùng được."
		}
		if k := foldVi(args[0]); k == "chu" || k == "nhan" { // 🏷 nhãn chữ to
			return nhanCommand(cfg, who.chat, args[1:], now)
		}
		text, codes, ok := intemTools(cfg, args, who.chat.chat == cfg.TelegramPersonal, now)
		if ok && len(codes) == 0 {
			return text
		}
		if ok {
			args = codes // /in tiep · /in lai → in như gõ các mã đó
		}
	}
	codes, again, err := intemArgs(args)
	if err != nil {
		help := "🖨 " + esc(upFirst(err.Error())) + "\nXem tem: <code>/in GRL7TST3</code> hoặc <code>/in MÃ1 MÃ2 MÃ3</code>"
		if who.print() && cfg.StationKey != "" {
			help += "\nIn theo danh sách: gửi mỗi dòng 1 mã, tối đa " + fmt.Sprint(listMax) + " mã."
		}
		if !who.owner && who.print() && cfg.StationKey != "" {
			help += "\nTiện ích: /in so (sổ in) · /in tiep (in các tem còn thiếu) · /in lai (in lại tem cuối) · /in chu (nhãn chữ to) · /in cho (lệnh in máy kho đang chờ) · /in kiemtra (đường in từ máy kho) · /in doan (in lại một đoạn danh sách máy kho) · /in cuon (cuộn giấy)"
		}
		if who.owner && cfg.StationKey != "" {
			help += "\nTiện ích: /in so (sổ in) · /in tiep (in các tem còn thiếu) · /in lai (in lại tem cuối) · /in chinh (chỉnh tem) · /in chu (nhãn chữ to) · /in cho (lệnh in máy kho đang chờ) · /in kiemtra (đường in từ máy kho có thông không) · /in doan (in lại một đoạn danh sách) · /in quet (quét mã in lại ở trạm in) · /in cuon (cuộn giấy còn mấy tem) · /in driver (khám driver máy in) · /in tram"
		}
		return help
	}
	if len(codes) > intemMaxCodes {
		if !who.print() || cfg.StationKey == "" {
			return fmt.Sprintf("🖨 Mỗi lần xem tối đa %d tem (vừa gửi %d mã).", intemMaxCodes, len(codes))
		}
		return listOpen(cfg, who, listText{Codes: codes}, true, now)
	}
	station := cfg.StationKey != "" && who.print() // có trạm in: xem ảnh rồi bấm nút, hoặc in thẳng nếu /in may bat
	paper := cfg.PrintPaper && who.owner && !station
	to := who.photoTo(cfg)
	intemMu.Lock()
	defer intemMu.Unlock()
	if now.Sub(intemAny) < intemMinGap {
		return "⏳ Em đang lấy tem trước, anh chờ vài giây rồi gõ lại."
	}
	if !who.owner && intemHourCount(now)+len(codes) > intemTeamHourMax {
		return "⏳ Cả nhóm đã lấy nhiều tem trong 1 giờ qua, anh em chờ chút rồi gõ lại nha."
	}
	intemAny = now
	if len(codes) > 2 {
		_ = sendTelegramAt(cfg, who.chat, fmt.Sprintf("⏳ Em đang lấy %d tem…", len(codes)), true)
	}
	var lines []string
	var shots []temShot
	for _, code := range codes {
		intemHits = append(intemHits, now)
		link, err := intemFetch(cfg, code)
		if err != nil {
			logf("[in] Tem %s: %v", code, err)
			lines = append(lines, "⚠️ <b>"+code+"</b>: "+esc(err.Error()))
			continue
		}
		if paper {
			lines = append(lines, intemPaper(code, link, again, now)...)
		}
		img, err := intemShot(link)
		if err != nil {
			logf("[in] Không chụp được tem %s: %v", code, err)
			lines = append(lines, "⚠️ <b>"+code+"</b>: chưa chụp được tem ("+esc(err.Error())+")")
			continue
		}
		shots = append(shots, temShot{code, img})
	}
	if station && cfg.StationAuto && len(shots) > 0 {
		if t := stationPrint(cfg, shots, again, now).text(); t != "" {
			lines = append(lines, t)
		}
	}
	if len(shots) > 0 {
		if err := intemSendShots(cfg, to, shots, now, station && !cfg.StationAuto); err != nil {
			lines = append(lines, "⚠️ Chưa gửi được ảnh tem: "+esc(err.Error()))
		} else if to.chat != who.chat.chat {
			lines = append(lines, fmt.Sprintf("📷 %d ảnh tem em gửi vào chat riêng của anh (tem có thông tin khách).", len(shots)))
		}
	}
	return strings.Join(lines, "\n")
}

// intemRepeat: vừa in giấy mã này trong 1 phút mà không gõ «lai» → câu nhắc (giữ intemMu).
func intemRepeat(code string, again bool, now time.Time) string {
	if t, ok := intemLast[code]; ok && now.Sub(t) < intemRepeatGap && !again {
		return fmt.Sprintf("🖨 <b>%s</b> vừa in giấy lúc %s — in thêm: <code>/in %s lai</code>", code, t.Format("15:04"), code)
	}
	return ""
}

// intemPaper: in giấy 1 tem (giữ intemMu). Cùng mã trong 1 phút phải «lai».
func intemPaper(code, link string, again bool, now time.Time) []string {
	if msg := intemRepeat(code, again, now); msg != "" {
		return []string{msg}
	}
	if err := intemOpen(link, intemWindowLife); err != nil {
		logf("[in] Mở trình duyệt in tem %s lỗi: %v", code, err)
		return []string{"⚠️ <b>" + code + "</b>: không in giấy được: " + esc(err.Error())}
	}
	intemLast[code] = now
	logf("[in] Đã gửi tem %s ra máy in", code)
	return []string{"🖨 Đã gửi tem <b>" + code + "</b> ra máy in kho."}
}

// intemOwnerOnly: thuần — mục cài đặt, dò máy, huỷ lệnh của người khác: anh em trong nhóm không dùng.
func intemOwnerOnly(args []string) bool {
	sub := ""
	if len(args) > 1 {
		sub = foldVi(args[1])
	}
	switch foldVi(args[0]) {
	case "chinh", "khoa", "pin", "nhac", "driver", "kham":
		return true
	case "quet", "cho": // xem thì được
		return sub != ""
	case "kiemtra", "kiem", "check":
		return sub != "" && sub != "tra" || len(args) > 2
	case "cuon", "giay":
		return sub == "tat"
	}
	return false
}

var intemHits []time.Time // các lần lấy tem trong 1 giờ qua (giữ intemMu)

const intemTeamHourMax = 40 // anh em trong nhóm: tối đa bấy nhiêu tem / giờ (đỡ gọi GHN dồn dập)

func intemHourCount(now time.Time) int {
	keep := intemHits[:0]
	for _, t := range intemHits {
		if now.Sub(t) < time.Hour {
			keep = append(keep, t)
		}
	}
	intemHits = keep
	return len(keep)
}

// handleIntem: chạy nền, không chặn vòng nhận tin.
func handleIntem(cfg Config, who intemWho, args []string) {
	safeGo("in", func() {
		if r := intemReply(freshCfg(cfg), who, args, time.Now()); r != "" {
			_ = sendTelegramAt(cfg, who.chat, r, true)
		}
	})
}

// intemTeamSetting: /in nhom · /in nhom bat · /in nhom tat — cho anh em trong nhóm kho dùng /in (ảnh tem gửi vào nhóm).
func intemTeamSetting(cfg Config, args []string) string {
	if len(args) > 0 {
		var on bool
		switch args[0] {
		case "bat", "bật", "on":
			on = true
		case "tat", "tắt", "off":
		default:
			return "Cách dùng: /in nhom · /in nhom bat · /in nhom tat"
		}
		if err := updateCfg(func(c *Config) { c.PrintGroup = on }); err != nil {
			return "⚠️ Không lưu được cài đặt: " + esc(err.Error())
		}
		cfg.PrintGroup = on
		c, menu := cfg, intemMenuSync
		safeGo("menu-nhom", func() { menu(c) }) // thêm / bỏ /in trong menu "/" của nhóm
	}
	if cfg.PrintGroup {
		return "👥 /in cho nhóm: <b>đang bật</b> — ai trong nhóm kho gõ /in MÃ thì ảnh tem gửi vào nhóm, bấm nút là ra giấy ở trạm in. Gửi mỗi dòng 1 mã thì in theo danh sách. Cài đặt máy in vẫn chỉ mình anh đổi được. Tắt: /in nhom tat"
	}
	return "👥 /in cho nhóm: <b>đang tắt</b> — chỉ chủ app dùng được. Bật: /in nhom bat"
}

// intemPaperSetting: /in may · /in may bat · /in may tat — in giấy ra máy kho (mặc định tắt, chỉ gửi ảnh).
func intemPaperSetting(cfg Config, args []string) string {
	if len(args) > 0 {
		var on bool
		switch args[0] {
		case "bat", "bật", "on":
			on = true
		case "tat", "tắt", "off":
		default:
			return "Cách dùng: /in may · /in may bat · /in may tat"
		}
		set := func(c *Config) {
			if c.StationKey != "" {
				c.StationAuto = on
			} else {
				c.PrintPaper = on
			}
		}
		if err := updateCfg(set); err != nil {
			return "⚠️ Không lưu được cài đặt: " + esc(err.Error())
		}
		set(&cfg)
	}
	if cfg.StationKey != "" {
		if cfg.StationAuto {
			return "🖨 Trạm in: <b>in thẳng</b> — gõ /in là ra giấy ngay. Muốn xem ảnh rồi mới bấm in: /in may tat"
		}
		return "🖨 Trạm in: <b>xem trước</b> — /in gửi ảnh, anh bấm nút 🖨 dưới ảnh mới ra giấy. Muốn in thẳng: /in may bat"
	}
	if cfg.PrintPaper {
		return "🖨 In giấy ra máy kho: <b>đang bật</b> — /in vừa gửi ảnh vừa in ra máy in mặc định của máy kho. Tắt: /in may tat"
	}
	return "🖨 In giấy ra máy kho: <b>đang tắt</b> — /in chỉ gửi ảnh tem vào chat riêng. Bật: /in may bat"
}

// intemIntent: thuần — câu nói thường có ý lấy tem không ("GRL7TST4 in mã này", "in tem giúp GRL7AAAA GRL7BBBB",
// "bot ơi in lại tem grl7tst3"). Cần CẢ mã đơn (có cả chữ lẫn số, 6–16 ký tự) LẪN từ «in» / «tem» / «phiếu».
// Trả các mã (đã đủ để gọi intemReply) + "lai" nếu câu có «in lại».
func intemIntent(text string) []string {
	low := strings.ToLower(text)
	words := strings.FieldsFunc(low, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r > 127)
	})
	kw, again := false, false
	for i, w := range words {
		switch w {
		case "in", "tem", "phiếu", "phieu":
			kw = true
			if w == "in" && i+1 < len(words) && (words[i+1] == "lại" || words[i+1] == "lai") {
				again = true
			}
		}
	}
	if !kw {
		return nil
	}
	var codes []string
	seen := map[string]bool{}
	for _, w := range strings.FieldsFunc(text, func(r rune) bool { return !(r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9') }) {
		c := strings.ToUpper(w)
		if !intemCodeRe.MatchString(c) || !strings.ContainsAny(c, "0123456789") || !strings.ContainsAny(c, "ABCDEFGHIJKLMNOPQRSTUVWXYZ") || seen[c] {
			continue
		}
		seen[c] = true
		codes = append(codes, c)
	}
	if len(codes) == 0 || len(codes) > intemMaxCodes {
		return nil
	}
	if again {
		codes = append(codes, "lai")
	}
	return codes
}
