package main

// 🧻 Cuộn giấy (2.95.0): trạm in đếm mọi tem ra ở máy đó — qua bot, từ máy kho, in thẳng — và báo khi sắp hết.

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"ghn-tele/inproto"
	"ghn-tele/stationpkg"
)

const (
	rollMinVer = "1.9.0"
	rollUsage  = "Lắp cuộn mới 500 tem: <code>/in cuon 500</code> · cuộn mới như cũ: /in cuon moi\nSố đếm bị lệch: <code>/in cuon con 120</code> · thôi theo dõi: /in cuon tat"
)

// rollArgs: thuần — đọc lệnh.
func rollArgs(args []string) (act string, size int, ok bool) {
	if len(args) == 0 {
		return inproto.RollAsk, 0, true
	}
	num := func(s string) (int, bool) {
		n, err := strconv.Atoi(s)
		return n, err == nil && n >= 0 && n <= inproto.RollMax
	}
	switch w := foldVi(args[0]); {
	case (w == inproto.RollOff || w == inproto.RollNew) && len(args) == 1:
		return w, 0, true
	case (w == inproto.RollLeft || w == inproto.RollNew) && len(args) == 2:
		n, good := num(args[1])
		return w, n, good && (n > 0 || w == inproto.RollLeft)
	case len(args) == 1:
		n, good := num(w)
		return inproto.RollNew, n, good && n > 0
	}
	return "", 0, false
}

func rollCommand(cfg Config, args []string) string {
	if cfg.StationKey == "" {
		return "🖨 Chưa có trạm in. " + stationHelp
	}
	act, size, ok := rollArgs(args)
	if !ok {
		return "Cách dùng:\n" + rollUsage
	}
	addr, key, r, err := stationOpen(cfg)
	if err != nil {
		return "⚠️ " + esc(err.Error())
	}
	if r.Ver == "" || stationpkg.Newer(rollMinVer, r.Ver) {
		stationUpgradeSoon(cfg, addr, key, r.Ver)
		return "⬆️ Trạm in là bản cũ, chưa biết đếm cuộn giấy. Em đang tự nâng lên, chừng 1 phút nữa anh gõ lại nha."
	}
	r, err = stationCall(addr, key, inproto.Request{Op: inproto.OpRoll, Roll: act, Size: size}, stationHello)
	if err != nil {
		return "⚠️ " + esc(err.Error())
	}
	if !r.OK || r.Roll == nil {
		return "⚠️ " + upFirst(esc(r.Msg)) + ".\n" + rollUsage
	}
	return rollText(*r.Roll, act)
}

// rollAsk: cuộn giấy đang khai còn mấy tem.
func rollAsk(addr string, key inproto.Key, ver string) (inproto.RollInfo, bool) {
	if ver == "" || stationpkg.Newer(rollMinVer, ver) {
		return inproto.RollInfo{}, false
	}
	r, err := stationCall(addr, key, inproto.Request{Op: inproto.OpRoll, Roll: inproto.RollAsk}, stationHello)
	if err != nil || !r.OK || r.Roll == nil {
		return inproto.RollInfo{}, false
	}
	return *r.Roll, true
}

func rollText(i inproto.RollInfo, act string) string {
	var l []string
	switch {
	case act == inproto.RollOff:
		l = append(l, "👌 Em thôi theo dõi cuộn giấy.")
	case i.Size == 0:
		l = append(l, "🧻 Chưa khai cuộn giấy. Cuộn bao nhiêu tem thường in trên vỏ hộp.")
	case i.Left <= 0:
		l = append(l, fmt.Sprintf("🧻 Cuộn %d tem <b>đã hết</b> theo số đếm.", i.Size))
	default:
		l = append(l, fmt.Sprintf("🧻 Cuộn giấy còn khoảng <b>%d</b>/%d tem.", i.Left, i.Size))
		if act != inproto.RollAsk {
			l = append(l, "Còn khoảng 30 tem em nhắn anh.")
		}
	}
	if i.Size > 0 && i.At > 0 && act == inproto.RollAsk {
		l = append(l, "Lắp lúc "+time.Unix(i.At, 0).In(time.Local).Format("15:04 02/01"))
	}
	if i.Today > 0 {
		s := fmt.Sprintf("Hôm nay ra %d tem", i.Today)
		if i.Direct > 0 {
			s += fmt.Sprintf(", trong đó %d tem in thẳng ở máy đó", i.Direct)
		}
		l = append(l, s+".")
	}
	if act == inproto.RollAsk && i.Size > 0 {
		if i.Sensed {
			l = append(l, "✅ Máy in có báo hết giấy / mở nắp, em tự nhận ra lúc thay cuộn.")
		} else {
			l = append(l, "Chưa thấy máy in báo hết giấy lần nào, nên lúc này thay cuộn vẫn phải bấm hoặc nhắn em.")
		}
	}
	if i.Blind {
		l = append(l, "⚠️ Máy đó không cho đọc hàng đợi in, nên tem in thẳng <b>không được đếm</b>.")
	}
	if i.Guess > 0 {
		l = append(l, fmt.Sprintf("⚠️ Có %d lệnh không rõ mấy tem, em tính tạm mỗi lệnh 1 tem.", i.Guess))
	}
	if act == inproto.RollAsk {
		l = append(l, "", rollUsage)
	}
	return strings.Join(l, "\n")
}
