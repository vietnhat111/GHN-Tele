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
// «/in may bat» mới in giấy ra máy kho.
//
// Giống hệt anh bấm «In nhiệt (80×80)» trên nhanh.ghn.vn/lastmile/print-return:
//  1. hỏi GHN link tem: POST nhanh-api…/order/gen-link-80x80 {"order_codes":"MÃ"} (phiên đăng nhập của app)
//  2. mở link online-gateway.ghn.vn/…/print80x80 bằng Chrome/Edge chế độ in thẳng (--kiosk-printing)
//     → in ra MÁY IN MẶC ĐỊNH của Windows, cửa sổ tự đóng sau vài giây.
//
// Tem có tên / địa chỉ khách → ảnh tem chỉ vào chat riêng chủ app, không vào nhóm.
// Chỉ chủ app; mỗi lần 1 mã; cùng mã trong 1 phút phải gõ «/in MÃ lai» (tránh bấm nhầm in 2 tem).

var (
	intemBase = "https://nhanh-api.ghn.vn" // biến để test thay được
	intemOpen = openPrintWindow            // mở trình duyệt in thẳng (proc_*.go); test thay được
)

const (
	intemPath       = "/api/lastmile/v2/order/gen-link-80x80"
	intemLinkHost   = "online-gateway.ghn.vn"
	intemRepeatGap  = time.Minute      // cùng mã trong khoảng này → phải xác nhận in lại
	intemMinGap     = 5 * time.Second  // giữa 2 lần in bất kỳ
	intemWindowLife = 20 * time.Second // cửa sổ in mở bấy lâu rồi tự đóng
)

var intemCodeRe = regexp.MustCompile(`^[A-Z0-9]{6,16}$`)

// intemArgs: thuần — "/in grl7euwe", "/in GRL7EUWE lai" → mã (viết hoa), có xác nhận in lại không.
func intemArgs(args []string) (code string, again bool, err error) {
	if len(args) == 0 {
		return "", false, errors.New("thiếu mã đơn")
	}
	code = strings.ToUpper(strings.TrimSpace(args[0]))
	if !intemCodeRe.MatchString(code) {
		return "", false, fmt.Errorf("mã «%s» không giống mã đơn GHN", clip(args[0], 20))
	}
	if len(args) > 1 {
		switch strings.ToLower(args[1]) {
		case "lai", "lại", "again":
			again = true
		default:
			return "", false, errors.New("mỗi lần chỉ in 1 mã")
		}
	}
	return code, again, nil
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

// intemGate: thuần theo trạng thái — chặn dồn dập; in GIẤY cùng mã trong 1 phút phải xác nhận (tránh 2 tờ).
func intemGate(code string, again, paper bool, now time.Time) string {
	if now.Sub(intemAny) < intemMinGap {
		return "⏳ Em đang lấy tem trước, anh chờ vài giây rồi gõ lại."
	}
	if t, ok := intemLast[code]; paper && ok && now.Sub(t) < intemRepeatGap && !again {
		return fmt.Sprintf("🖨 Tem <b>%s</b> vừa in giấy lúc %s. In thêm tờ nữa thì gõ: <code>/in %s lai</code>", code, t.Format("15:04"), code)
	}
	return ""
}

// intemWho: ai gõ /in, gõ ở đâu (bot.go quyết định quyền).
type intemWho struct {
	chat   chatTarget // nơi gõ lệnh
	owner  bool
	inTeam bool // gõ trong nhóm kho và chủ app đã bật /in nhom bat → ảnh tem gửi thẳng vào nhóm
}

// photoTo: nơi gửi ảnh tem — nhóm (đã cho phép) hoặc chat riêng chủ app.
func (w intemWho) photoTo(cfg Config) chatTarget {
	if w.inTeam {
		return w.chat
	}
	return chatTarget{chat: cfg.TelegramPersonal}
}

// intemReply: lấy tem → gửi ẢNH tem; chủ app bật «in máy kho» thì CHỈ lệnh của chủ app in giấy thêm.
// Trả "" khi không cần nhắn thêm (ảnh đã gửi ngay chỗ gõ lệnh).
func intemReply(cfg Config, who intemWho, args []string, now time.Time) string {
	if len(args) > 0 {
		switch args[0] {
		case "may", "máy", "nhom", "nhóm":
			if !who.owner {
				return "🔒 Chỉ chủ app đổi cài đặt in tem."
			}
			if args[0] == "may" || args[0] == "máy" {
				return intemPaperSetting(cfg, args[1:])
			}
			return intemTeamSetting(cfg, args[1:])
		}
	}
	code, again, err := intemArgs(args)
	if err != nil {
		return "🧾 " + esc(err.Error()) + "\nCách dùng: <code>/in GRL7EUWE</code> — gửi ảnh tem nhiệt 80×80."
	}
	paper := cfg.PrintPaper && who.owner
	to := who.photoTo(cfg)
	intemMu.Lock()
	defer intemMu.Unlock()
	if msg := intemGate(code, again, paper, now); msg != "" {
		return msg
	}
	if !who.owner && intemHourCount(now) >= intemTeamHourMax {
		return "⏳ Cả nhóm đã lấy nhiều tem trong 1 giờ qua, anh em chờ chút rồi gõ lại nha."
	}
	intemAny = now
	intemHits = append(intemHits, now)
	link, err := intemFetch(cfg, code)
	if err != nil {
		logf("[in] Tem %s: %v", code, err)
		return "⚠️ Chưa lấy được tem <b>" + code + "</b>: " + esc(err.Error())
	}
	var lines []string
	if paper {
		if err := intemOpen(link, intemWindowLife); err != nil {
			logf("[in] Mở trình duyệt in tem %s lỗi: %v", code, err)
			lines = append(lines, "⚠️ Không in giấy được: "+esc(err.Error()))
		} else {
			intemLast[code] = now
			logf("[in] Đã gửi tem %s ra máy in", code)
			lines = append(lines, "🖨 Đã gửi tem <b>"+code+"</b> ra máy in kho.")
		}
	}
	switch err := intemSendSnap(cfg, to, code, link, now); {
	case err != nil:
		lines = append(lines, "⚠️ Chưa gửi được ảnh tem <b>"+code+"</b>: "+esc(err.Error()))
	case to.chat != who.chat.chat:
		lines = append(lines, "📷 Ảnh tem <b>"+code+"</b> em gửi vào chat riêng của anh (tem có thông tin khách).")
	}
	return strings.Join(lines, "\n")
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
	}
	if cfg.PrintGroup {
		return "👥 /in cho nhóm: <b>đang bật</b> — ai trong nhóm kho gõ /in MÃ thì ảnh tem gửi thẳng vào nhóm (chỉ ảnh, không in giấy; tối đa 40 tem/giờ). Tắt: /in nhom tat"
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
		if err := updateCfg(func(c *Config) { c.PrintPaper = on }); err != nil {
			return "⚠️ Không lưu được cài đặt: " + esc(err.Error())
		}
		cfg.PrintPaper = on
	}
	if cfg.PrintPaper {
		return "🖨 In giấy ra máy kho: <b>đang bật</b> — /in vừa gửi ảnh vừa in ra máy in mặc định của máy kho. Tắt: /in may tat"
	}
	return "🖨 In giấy ra máy kho: <b>đang tắt</b> — /in chỉ gửi ảnh tem vào chat riêng. Bật: /in may bat"
}
