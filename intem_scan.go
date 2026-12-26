package main

// 🔁 Người ở máy có máy in quét mã → bot lấy tem và in lại (2.98.0). Chỉ ra giấy, không gửi ảnh vào đâu; ghi sổ in.
// Tắt: /in quet tat.

import (
	"errors"
	"sync"
	"time"

	"ghn-tele/inproto"
)

const (
	scanFresh   = 2 * time.Minute // xin lâu hơn thế này (bot vừa bật lại) thì thôi, khỏi ra tem bất ngờ
	scanHourMax = 120             // đỡ gọi GHN dồn dập
)

var (
	scanMu   sync.Mutex // giữ thứ tự quét
	scanHits []time.Time
	scanShot = func(cfg Config, code string) ([]byte, error) { // test thay được
		link, err := intemFetch(cfg, code)
		if err != nil {
			return nil, err
		}
		return intemShot(link)
	}
)

// scanPrint: in lại 1 tem; lỗi thì nói lại cho người đứng ở máy in.
func scanPrint(cfg Config, code string, now time.Time) {
	scanMu.Lock()
	defer scanMu.Unlock()
	why := scanTry(cfg, code, now)
	if why == "" {
		logf("[in] Đã in lại tem %s theo yêu cầu ở trạm in", code)
		return
	}
	logf("[in] Trạm in xin in lại %s: %s", code, why)
	key, err := stationKeys.open(cfg.StationKey)
	if err == nil {
		_, err = stationCall(cfg.StationAddr, key, inproto.Request{Op: inproto.OpSay, Label: code, Text: why}, stationHello)
	}
	if err != nil {
		logf("[in] Không trả lời được trạm in: %v", err)
	}
}

func scanTry(cfg Config, code string, now time.Time) (why string) {
	if cfg.NoStationScan {
		return "chủ app đang tắt in lại bằng quét mã"
	}
	if !intemCodeRe.MatchString(code) {
		return "mã không giống mã đơn GHN"
	}
	keep := scanHits[:0]
	for _, t := range scanHits {
		if now.Sub(t) < time.Hour {
			keep = append(keep, t)
		}
	}
	if scanHits = keep; len(scanHits) >= scanHourMax {
		return "quét nhiều quá, nghỉ một lát rồi quét tiếp"
	}
	scanHits = append(scanHits, now)
	png, err := scanShot(cfg, code)
	if err != nil {
		return err.Error()
	}
	intemMu.Lock()
	res := stationPrint(cfg, []temShot{{code, png}}, true, now)
	intemMu.Unlock()
	if !res.sent()[code] {
		return errScanPrint.Error()
	}
	return ""
}

var errScanPrint = errors.New("máy in chưa nhận tem, xem dòng báo lỗi ở trên")

// scanCommand: /in quet [bat|tat].
func scanCommand(cfg Config, args []string) string {
	if len(args) > 0 {
		switch foldVi(args[0]) {
		case "bat", "on":
			cfg.NoStationScan = false
		case "tat", "off":
			cfg.NoStationScan = true
		default:
			return "Cách dùng: /in quet bat · /in quet tat"
		}
		if err := updateCfg(func(c *Config) { c.NoStationScan = cfg.NoStationScan }); err != nil {
			return "⚠️ Không lưu được: " + esc(err.Error())
		}
	}
	if cfg.NoStationScan {
		return "🔁 In lại bằng quét mã ở trạm in: <b>đang tắt</b>. Bật: /in quet bat"
	}
	return "🔁 In lại bằng quét mã ở trạm in: <b>đang bật</b> — mở cửa sổ trạm in, quét mã trên tem cũ là ra tem mới. Ai ngồi máy đó cũng dùng được, em ghi vào /in so. Tắt: /in quet tat"
}
