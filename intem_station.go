package main

import (
	"errors"
	"fmt"
	"net"
	"strings"
	"time"

	"ghn-tele/inproto"
	"ghn-tele/lan"
)

// Trạm in (2.81.0): máy in tem cắm ở máy khác cùng mạng LAN. Máy đó chạy tram-in.exe; bot gửi ảnh tem đã mã hoá
// bằng mã ghép nối, trạm in ra giấy bằng driver có sẵn rồi báo lại. Không dùng tới chia sẻ máy in của Windows.

const (
	stationHello     = 6 * time.Second
	stationPrintWait = 60 * time.Second // gồm lúc trạm đợi máy in báo xong
)

var (
	stationCall = inproto.Call // test thay được
	stationScan = func() []string {
		return lan.Find(lan.Targets(lan.OwnIPs()), func(h string) bool { return lan.Open(h, inproto.Port) })
	}
	errNoStation = errors.New("không thấy trạm in trong mạng — xem máy đó đã bật, cửa sổ «Tram in GHN» còn mở, cùng Wi-Fi với máy kho chưa")
)

// stationArgHasCode: thuần — «/in tram MÃ-GHÉP-NỐI» (kể cả gõ sai vài ký tự) → tin phải xoá.
func stationArgHasCode(args []string) bool {
	if len(args) < 2 || (args[0] != "tram" && args[0] != "trạm") {
		return false
	}
	return !stationWord(args[1])
}

func stationWord(s string) bool {
	switch foldVi(s) {
	case "thu", "xoa":
		return true
	}
	return false
}

// stationFind: tìm trạm in đúng mã — thử chỗ cũ trước, không được thì dò cả mạng LAN.
func stationFind(key inproto.Key, last string) (string, inproto.Reply, error) {
	hello := inproto.Request{Op: inproto.OpHello}
	if last != "" {
		if r, err := stationCall(last, key, hello, stationHello); err == nil {
			return last, r, nil
		}
	}
	wrong := false
	for _, h := range stationScan() {
		addr := net.JoinHostPort(h, inproto.Port)
		r, err := stationCall(addr, key, hello, stationHello)
		if err == nil {
			return addr, r, nil
		}
		wrong = wrong || errors.Is(err, inproto.ErrKey)
	}
	if wrong {
		return "", inproto.Reply{}, errors.New("thấy trạm in nhưng mã ghép nối không khớp — lấy mã đang hiện ở cửa sổ trạm in (mục 3) rồi gửi lại")
	}
	return "", inproto.Reply{}, errNoStation
}

// stationOpen: khoá đã lưu + địa chỉ trạm đang sống (nhớ lại nếu IP đổi).
func stationOpen(cfg Config) (string, inproto.Key, inproto.Reply, error) {
	code, err := openSecret(cfg.StationKey)
	if err != nil || inproto.CleanCode(code) == "" {
		return "", inproto.Key{}, inproto.Reply{}, errors.New("không mở được mã ghép nối đã lưu — ghép nối lại: /in tram MÃ")
	}
	key := inproto.NewKey(code)
	addr, r, err := stationFind(key, cfg.StationAddr)
	if err == nil && addr != cfg.StationAddr {
		_ = updateCfg(func(c *Config) { c.StationAddr = addr })
		logf("[in] Trạm in ở địa chỉ mới: %s", addr)
	}
	return addr, key, r, err
}

// stationResult: kết quả in các tem ở trạm in.
type stationResult struct {
	Done, Queued, Unsure []string // in xong · máy in chưa báo xong · mất liên lạc giữa chừng (có thể đã in)
	Warn                 []string // câu nhắn (HTML)
}

// sent: các mã đã (hoặc có thể đã) ra giấy.
func (r stationResult) sent() map[string]bool {
	m := map[string]bool{}
	for _, l := range [][]string{r.Done, r.Queued, r.Unsure} {
		for _, c := range l {
			m[c] = true
		}
	}
	return m
}

func (r stationResult) text() string {
	lines := append([]string{}, r.Warn...)
	if len(r.Done) > 0 {
		lines = append(lines, "🖨 Đã in giấy: <b>"+strings.Join(r.Done, "</b>, <b>")+"</b>")
	}
	if len(r.Queued) > 0 {
		lines = append(lines, "🖨 Đã gửi ra máy in, máy in chưa báo xong: <b>"+strings.Join(r.Queued, "</b>, <b>")+"</b> — anh nhìn giấy giúp em.")
	}
	return strings.Join(lines, "\n")
}

// stationPrint: in giấy các tem ở trạm in (giữ intemMu). Lỗi máy in thì dừng, không thử tiếp các tem sau.
func stationPrint(cfg Config, shots []temShot, again bool, now time.Time) (res stationResult) {
	var todo []temShot
	for _, s := range shots {
		if msg := intemRepeat(s.code, again, now); msg != "" {
			res.Warn = append(res.Warn, msg)
		} else {
			todo = append(todo, s)
		}
	}
	if len(todo) == 0 {
		return res
	}
	if cfg.StationKey == "" {
		res.Warn = append(res.Warn, "🖨 Chưa có trạm in. "+stationHelp)
		return res
	}
	addr, key, hello, err := stationOpen(cfg)
	if err != nil {
		logf("[in] Trạm in: %v", err)
		res.Warn = append(res.Warn, "⚠️ Chưa in giấy được: "+esc(err.Error()))
		return res
	}
	for i, s := range todo {
		r, err := stationCall(addr, key, inproto.Request{Op: inproto.OpPrint, Label: s.code, PNG: s.png}, stationPrintWait)
		if err == nil && r.OK {
			intemLast[s.code] = now
			if r.Queued {
				res.Queued = append(res.Queued, s.code)
			} else {
				res.Done = append(res.Done, s.code)
			}
			continue
		}
		why := r.Msg
		if err != nil {
			why = err.Error()
			if errors.Is(err, inproto.ErrUnsure) {
				intemLast[s.code] = now // có thể đã ra giấy → gõ lệnh in nữa phải «lai»
				res.Unsure = append(res.Unsure, s.code)
			}
		}
		logf("[in] Trạm in, tem %s: %s", s.code, why)
		res.Warn = append(res.Warn, "⚠️ <b>"+s.code+"</b>: chưa in giấy được — "+esc(why))
		if n := len(todo) - i - 1; n > 0 {
			res.Warn = append(res.Warn, fmt.Sprintf("Em dừng lại, còn %d tem chưa in. Xử lý máy in xong anh in tiếp các tem đó.", n))
		}
		break
	}
	safeGo("nâng cấp trạm in", func() { stationUpgrade(cfg, addr, key, hello.Ver, time.Now()) }) // in xong mới nâng cấp
	return res
}

const stationHelp = "Mở <b>tram-in.exe</b> trên máy có cắm máy in tem, nó hiện mã ghép nối. Gửi mã đó cho em trong chat riêng: <code>/in tram XXXX-XXXX-XXXX</code>"

// stationCommand: /in tram · /in tram MÃ · /in tram thu · /in tram xoa — chỉ chủ app; mã chỉ nhận trong chat riêng.
func stationCommand(cfg Config, args []string, private bool) string {
	if len(args) > 0 && !stationWord(args[0]) {
		return stationPair(strings.Join(args, ""), private)
	}
	if cfg.StationKey == "" {
		return "🖨 Chưa có trạm in. " + stationHelp
	}
	if len(args) > 0 && foldVi(args[0]) == "xoa" {
		if err := updateCfg(func(c *Config) { c.StationKey, c.StationAddr, c.StationAuto, c.PrintPaper = "", "", false, false }); err != nil {
			return "⚠️ Không lưu được: " + esc(err.Error())
		}
		return "🗑 Đã bỏ trạm in, /in chỉ gửi ảnh. Trên máy có máy in, chọn mục 9 trong cửa sổ trạm in để gỡ."
	}
	addr, key, r, err := stationOpen(cfg)
	if err != nil {
		return "⚠️ " + esc(err.Error())
	}
	if len(args) > 0 { // thu
		if r, err = stationCall(addr, key, inproto.Request{Op: inproto.OpTest}, stationPrintWait); err != nil {
			return "⚠️ In thử: " + esc(err.Error())
		}
		switch {
		case !r.OK:
			return "⚠️ In thử chưa được: " + esc(r.Msg)
		case r.Queued:
			return "🖨 Đã gửi trang thử, máy in chưa báo xong — anh nhìn giấy giúp em."
		}
		return "✅ Đã in trang thử (khung vuông 80×80, có ô và vạch). Khung bị cắt hoặc nhỏ quá thì khổ giấy trong driver chưa đúng."
	}
	safeGo("nâng cấp trạm in", func() { stationUpgrade(cfg, addr, key, r.Ver, time.Now()) })
	return stationStatus(cfg, r)
}

func stationStatus(cfg Config, r inproto.Reply) string {
	s := "🖨 Trạm in <b>" + esc(r.PC) + "</b> · " + esc(r.Printer) + "\n"
	if r.OK {
		s += "✅ Sẵn sàng"
	} else {
		s += "⚠️ " + esc(r.Msg)
	}
	if p, ok := stationPack(); ok {
		if old, manual := stationOld(r.Ver, p.Version); manual {
			s += "\n⬆️ Trạm in là bản 1.0.0, chưa biết tự nâng cấp: đóng cửa sổ của nó rồi mở tram-in.exe " + p.Version + " một lần, không phải ghép nối lại."
		} else if old {
			s += "\n⬆️ Bản " + esc(r.Ver) + ", em sẽ tự nâng lên " + p.Version
		}
	}
	if cfg.StationAuto {
		s += "\nĐang in thẳng, không qua nút · đổi: /in may tat"
	}
	return s + "\nIn thử: /in tram thu · bỏ: /in tram xoa"
}

func stationPair(raw string, private bool) string {
	if !private {
		return "🔒 Gửi mã ghép nối trong CHAT RIÊNG với bot thôi anh. Mã vừa gửi coi như lộ: chọn mục 3 ở cửa sổ trạm in để lấy mã mới."
	}
	code := inproto.CleanCode(raw)
	if code == "" {
		return "❌ Mã ghép nối phải đủ 12 ký tự, dạng <code>XXXX-XXXX-XXXX</code> (không có số 0, số 1, chữ I, chữ O)."
	}
	addr, r, err := stationFind(inproto.NewKey(code), "")
	if err != nil {
		return "⚠️ Chưa ghép nối được: " + esc(err.Error())
	}
	sealed, err := sealSecret(code)
	if err != nil {
		return "❌ Không mã hoá được mã trên máy kho: " + esc(err.Error())
	}
	if err := updateCfg(func(c *Config) { c.StationKey, c.StationAddr, c.StationAuto = sealed, addr, false }); err != nil {
		return "⚠️ Không lưu được: " + esc(err.Error())
	}
	logf("[in] Đã ghép nối trạm in %s ở %s", r.PC, addr)
	return "✅ Đã ghép nối, tin chứa mã em đã xoá. Gõ /in MÃĐƠN, xem ảnh rồi bấm 🖨 là ra giấy.\n" + stationStatus(Config{}, r)
}
