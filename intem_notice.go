package main

// 🔧 Tin từ trạm in (2.89.0): có người đổi cài đặt ở máy đó → nhắn chủ app. Bot giữ sẵn 1 lời hỏi, trạm in có tin là
// trả lời ngay. 🔐 /in khoa: đặt PIN cho các việc đổi cài đặt trên trạm in.

import (
	"fmt"
	"time"

	"ghn-tele/inproto"
	"ghn-tele/stationpkg"
)

const (
	listenWait  = 70 * time.Second       // trạm giữ tối đa 50 giây
	listenRetry = time.Minute            // không liên lạc được / chưa ghép nối
	listenOld   = 5 * time.Minute        // trạm in bản cũ chưa biết báo tin
	listenGap   = 500 * time.Millisecond // ngắn hơn lúc trạm in đợi giao tin trước khi tắt
	lockMinVer  = "1.6.0"
)

func stationListen(stop <-chan struct{}) {
	for {
		wait := listenRetry
		safeRun("tin trạm in", func() { wait = stationListenOnce(loadCfg()) })
		select {
		case <-stop:
			return
		case <-time.After(wait):
		}
	}
}

// stationListenOnce: hỏi 1 lần, trả thời gian nghỉ trước lần sau.
func stationListenOnce(cfg Config) time.Duration {
	if cfg.StationKey == "" || cfg.StationAddr == "" || cfg.TelegramPersonal == "" {
		return listenRetry
	}
	key, err := stationKeys.open(cfg.StationKey)
	if err != nil {
		return listenRetry
	}
	r, err := stationCall(cfg.StationAddr, key, inproto.Request{Op: inproto.OpWait, Ack: cfg.StationSeen, Tune: cfg.StationTune.Clamp(), Knob: true}, listenWait)
	if err != nil {
		boardVer.Store("") // nối lại được thì gửi bảng từ đầu, trạm có thể vừa mở lại
		boardMu.Lock()
		boardForce = true
		boardMu.Unlock()
		return listenRetry
	}
	boardVer.Store(r.Ver)
	for _, c := range r.Cmds {
		stationOrder(cfg, c, time.Now())
	}
	if !r.OK {
		return listenOld
	}
	for _, n := range r.Notices {
		if n.ID <= cfg.StationSeen { // nhận lại tin cũ
			continue
		}
		if n.Kind == inproto.NoticeDone { // 2.149.1: in xong thì không nhắn chủ app, chỉ nhắn khi có sự cố
			logf("[in] Trạm in %s: %s", r.PC, n.Text)
		}
		if n.Kind == inproto.NoticeWant || n.Kind == inproto.NoticeDone { // NoticeWant: trạm in cũ nhận nhầm mã đang quét vào phần mềm khác → không in
			if err := updateCfg(func(c *Config) { c.StationSeen = n.ID }); err != nil {
				logf("[in] Không lưu được số tin trạm in: %v", err)
			}
			cfg.StationSeen = n.ID
			continue
		}
		if n.Kind == inproto.NoticeList { // ghi đã nhận trước, để lỗi giữa chừng không hiện nút 2 lần
			if err := updateCfg(func(c *Config) { c.StationSeen = n.ID }); err != nil {
				logf("[in] Không lưu được số tin trạm in: %v", err)
			}
			cfg.StationSeen = n.ID
			phoneListOpen(cfg, n, time.Now())
			continue
		}
		if _, _, err := sendParts(cfg, chatTarget{chat: cfg.TelegramPersonal}, noticeText(r.PC, n), false, 0, noticeKeys(n)); err != nil {
			logf("[in] Chưa báo được tin trạm in: %v", err)
			return listenRetry // chưa đánh dấu đã nhận → lần sau gửi lại
		}
		logf("[in] Trạm in %s: %s", r.PC, n.Text)
		cfg.StationSeen = n.ID
		if err := updateCfg(func(c *Config) { c.StationSeen = n.ID }); err != nil {
			logf("[in] Không lưu được số tin trạm in: %v", err)
		}
	}
	return listenGap
}

// noticeKeys: nút đi kèm tin của trạm in, nil = không có.
func noticeKeys(n inproto.Notice) map[string]interface{} {
	if n.Kind != inproto.NoticeRoll {
		return nil
	}
	return kb(menuGrid("cuonco", "cuoncu")...)
}

func noticeText(pc string, n inproto.Notice) string {
	if n.Kind == inproto.NoticeRoll {
		return "🧻 Trạm in <b>" + esc(pc) + "</b> " + esc(n.Text) + ". Có phải vừa lắp cuộn mới không anh?"
	}
	return fmt.Sprintf("🔧 Trạm in <b>%s</b>, lúc %s: %s.", esc(pc), time.Unix(n.At, 0).In(time.Local).Format("15:04 02/01"), esc(n.Text))
}

// lockCommand: /in khoa · /in khoa 4821 · /in khoa tat. Tin có PIN đã được bot.go xoá.
func lockCommand(cfg Config, args []string, private bool) string {
	if cfg.StationKey == "" {
		return "🖨 Chưa có trạm in. " + stationHelp
	}
	if len(args) > 0 && !private {
		return "🔒 Đặt PIN trong CHAT RIÊNG với bot thôi anh. PIN vừa gửi coi như lộ, chọn số khác nha."
	}
	pin, off := "", false
	if len(args) > 0 {
		if off = foldVi(args[0]) == "tat"; !off {
			if pin = args[0]; len(args) > 1 || !inproto.ValidPIN(pin) {
				return fmt.Sprintf("❌ PIN phải từ %d tới %d chữ số, ví dụ <code>/in khoa 4821</code>. Bỏ PIN: /in khoa tat", inproto.PINMin, inproto.PINMax)
			}
		}
	}
	addr, key, r, err := stationOpen(cfg)
	if err != nil {
		return "⚠️ " + esc(err.Error())
	}
	if r.Ver == "" || stationpkg.Newer(lockMinVer, r.Ver) {
		stationUpgradeSoon(cfg, addr, key, r.Ver)
		return "⬆️ Trạm in là bản cũ, chưa có khoá PIN. Bản từ 1.1.0 em đang tự nâng lên, chừng 1 phút nữa anh thử lại; bản 1.0.0 thì mở tram-in.exe mới một lần."
	}
	if len(args) == 0 {
		if r.Locked {
			return "🔐 Trạm in <b>đang khoá PIN</b>: đổi máy in, xóa lượt in, in lại, mã ghép nối mới, gỡ, thoát đều phải nhập PIN. Đổi PIN: <code>/in khoa số-mới</code> · bỏ: /in khoa tat"
		}
		return "🔓 Trạm in <b>chưa khoá PIN</b>. Đặt: <code>/in khoa 4821</code> (4–8 chữ số, em xoá tin ngay). Có người đổi cài đặt thì em vẫn báo anh."
	}
	if r, err = stationCall(addr, key, inproto.Request{Op: inproto.OpLock, PIN: pin}, stationHello); err != nil {
		return "⚠️ " + esc(err.Error())
	}
	switch {
	case !r.OK:
		return "⚠️ " + esc(r.Msg)
	case off:
		return "🔓 Đã bỏ PIN trạm in. Có người đổi cài đặt em vẫn báo anh."
	}
	return "🔐 Đã đặt PIN cho trạm in, tin có PIN em đã xoá. Đổi máy in, xóa lượt in, in lại, mã ghép nối mới, gỡ, thoát đều phải nhập PIN. Quên thì đặt lại bằng lệnh này."
}
