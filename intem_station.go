package main

import (
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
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
	stationCall = func(addr string, key inproto.Key, q inproto.Request, wait time.Duration) (inproto.Reply, error) { // test thay được
		if q.Go == 0 {
			q.Go = qGoAt.Load()
		}
		return inproto.Call(addr, key, q, wait)
	}
	stationScan = func() []string {
		return lan.Find(lan.Targets(lan.OwnIPs()), func(h string) bool { return lan.Open(h, inproto.Port) })
	}
	errNoStation = errors.New("không thấy trạm in trong mạng — xem máy đó đã bật, biểu tượng máy in cạnh đồng hồ còn không, cùng Wi-Fi với máy kho chưa")
)

// stationArgHasCode: thuần — «/in tram MÃ-GHÉP-NỐI» (kể cả gõ sai vài ký tự) → tin phải xoá.
func stationArgHasCode(args []string) bool {
	if len(args) >= 2 && (foldVi(args[0]) == "khoa" || foldVi(args[0]) == "pin") { // /in khoa <PIN>
		return foldVi(args[1]) != "tat"
	}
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
		return "", inproto.Reply{}, errors.New("thấy trạm in nhưng mã ghép nối không khớp — mở cửa sổ trạm in, bấm «Mã ghép nối mới» rồi gửi lại")
	}
	return "", inproto.Reply{}, errNoStation
}

// keyCache: tính khoá từ mã ghép nối cố ý chậm → nhớ lại, in cả trăm lệnh chỉ tính 1 lần. Đổi mã thì tự tính lại.
type keyCache struct {
	mu     sync.Mutex
	sealed string
	key    inproto.Key
}

var stationKeys keyCache

func (k *keyCache) open(sealed string) (inproto.Key, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if sealed != "" && sealed == k.sealed {
		return k.key, nil
	}
	code, err := openSecret(sealed)
	if err != nil || inproto.CleanCode(code) == "" {
		return inproto.Key{}, errors.New("không mở được mã ghép nối đã lưu — ghép nối lại: /in tram MÃ")
	}
	k.sealed, k.key = sealed, inproto.NewKey(code)
	return k.key, nil
}

// stationOpen: khoá đã lưu + địa chỉ trạm đang sống (nhớ lại nếu IP đổi).
func stationOpen(cfg Config) (string, inproto.Key, inproto.Reply, error) {
	key, err := stationKeys.open(cfg.StationKey)
	if err != nil {
		return "", inproto.Key{}, inproto.Reply{}, err
	}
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
// stationPages: in mọi tờ của 1 mã. out = số tờ đã ra trước khi có chuyện.
func stationPages(cfg Config, addr string, key inproto.Key, s temShot) (r inproto.Reply, out int, err error) {
	queued := false
	for _, p := range s.pages() {
		r, err = stationCall(addr, key, inproto.Request{Op: inproto.OpPrint, Label: s.code, PNG: p, Tune: cfg.StationTune}, stationPrintWait)
		if err != nil || !r.OK {
			return r, out, err
		}
		queued = queued || r.Queued
		out++
	}
	r.Queued = queued
	return r, out, nil
}

func stationPrint(cfg Config, who string, shots []temShot, again bool, now time.Time) (res stationResult) {
	var todo []temShot
	defer func() { // sổ in: tem nào ra giấy, tem nào còn thiếu
		sent := res.sent()
		var log []soInLine
		for _, s := range todo {
			n := 1
			if sent[s.code] {
				n = len(s.pages())
			}
			for ; n > 0; n-- { // mỗi tờ 1 dòng
				log = append(log, soInLine{At: now, Code: s.code, Fail: !sent[s.code], Who: who})
			}
		}
		soInAdd(log, now)
	}()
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
		start := time.Now()
		r, out, err := stationPages(cfg, addr, key, s)
		if err == nil && r.OK {
			logf("[in] Tem %s: ra %d tờ trong %.1f giây", s.code, out, time.Since(start).Seconds())
			intemLast[s.code] = now
			pastAdd(s.code, now)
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
		}
		if out > 0 {
			why += fmt.Sprintf(" (đã ra %d/%d tem của mã này, in lại sẽ in đủ từ đầu)", out, len(s.pages()))
		}
		if err != nil {
			if errors.Is(err, inproto.ErrUnsure) {
				pastAdd(s.code, now)
				intemLast[s.code] = now // có thể đã ra giấy → gõ lệnh in nữa phải «lai»
				res.Unsure = append(res.Unsure, s.code)
			}
		}
		logf("[in] Trạm in, tem %s: %s", s.code, why)
		res.Warn = append(res.Warn, "⚠️ <b>"+s.code+"</b>: chưa in giấy được — "+esc(why))
		if n := len(todo) - i - 1; n > 0 {
			res.Warn = append(res.Warn, fmt.Sprintf("Em dừng lại, còn %d tem chưa in. Xử lý máy in xong anh gõ /in tiep.", n))
		}
		break
	}
	stationUpgradeSoon(cfg, addr, key, hello.Ver) // in xong mới nâng cấp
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
		return "🗑 Đã bỏ trạm in, /in chỉ gửi ảnh. Trên máy có máy in, mở cửa sổ trạm in, bấm Thêm… → «Gỡ trạm in». Máy chưa đặt PIN thì khoảng 30 phút nữa mục này mới hiện."
	}
	addr, key, r, err := stationOpen(cfg)
	if err != nil {
		return "⚠️ " + esc(err.Error())
	}
	if len(args) > 0 { // thu
		if r, err = stationCall(addr, key, inproto.Request{Op: inproto.OpTest, Tune: cfg.StationTune}, stationPrintWait); err != nil {
			return "⚠️ In thử: " + esc(err.Error())
		}
		switch {
		case !r.OK:
			return "⚠️ In thử chưa được: " + esc(r.Msg)
		case r.Queued:
			return "🖨 Đã gửi trang thử, máy in chưa báo xong — anh nhìn giấy giúp em."
		}
		return "✅ Đã in trang thử. Lấy máy quét thử từng mã:\n• Đọc được <b>A</b>: hướng này tốt, để nguyên.\n• Chỉ đọc được <b>B</b>: vào /in chinh bấm 🔄 Xoay 90°.\n• Không đọc được mã nào: lau đầu in rồi in lại.\nVạch đen trên cùng có sọc trắng là điểm in bẩn hoặc hỏng, thước mm cho biết ở chỗ nào (chỉ soi được khi in hướng thẳng). Khung lệch hoặc mất cạnh cũng chỉnh ở /in chinh."
	}
	stationUpgradeSoon(cfg, addr, key, r.Ver)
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
	if len(r.Phone) > 0 {
		s += "\n📱 <b>Nhận in từ điện thoại</b>\n<code>" + esc(strings.Join(r.Phone, "\n")) + "</code>"
	}
	return s + "\nIn thử: /in tram thu · chỉnh tem: /in chinh · sổ in: /in so\nNhắc khi mất kết nối: /in nhac · khoá PIN: /in khoa · bỏ trạm in: /in tram xoa"
}

func stationPair(raw string, private bool) string {
	if !private {
		return "🔒 Gửi mã ghép nối trong CHAT RIÊNG với bot thôi anh. Mã vừa gửi coi như lộ: mở cửa sổ trạm in, bấm «Mã ghép nối mới»."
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
	if err := updateCfg(func(c *Config) { c.StationKey, c.StationAddr, c.StationAuto, c.StationSeen = sealed, addr, false, 0 }); err != nil {
		return "⚠️ Không lưu được: " + esc(err.Error())
	}
	logf("[in] Đã ghép nối trạm in %s ở %s", r.PC, addr)
	return "✅ Đã ghép nối, tin chứa mã em đã xoá. Gõ /in MÃĐƠN, xem ảnh rồi bấm 🖨 là ra giấy.\n" + stationStatus(Config{}, r)
}
