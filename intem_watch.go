package main

// 🔔 Nhắc khi trạm in mất kết nối (2.85.0): trong khung giờ theo dõi, 5 phút hỏi trạm in 1 lần. Chỉ nhắc khi hôm đó
// ĐÃ thấy chạy rồi mới hỏng (máy chưa bật buổi sáng không nhắc), mỗi lần hỏng nhắc 1 lần. Lõi thuần: watchState.step.

import (
	"time"

	"ghn-tele/inproto"
)

const (
	watchEvery   = 5 * time.Minute
	watchFirst   = 2 * time.Minute // sau khi bot khởi động
	watchFailMax = 2               // hỏng liên tiếp bấy nhiêu lần mới nhắc
)

// watchState: chỉ vòng stationLoop đụng tới.
type watchState struct {
	Seen bool   // hôm nay đã thấy chạy tốt
	Fail int    // số lần hỏng liên tiếp
	Told bool   // đã nhắc lần hỏng này
	Why  string // lý do lần hỏng gần nhất
}

// step: thuần — kết quả 1 lần hỏi. alert = cần nhắc; back = đã có lại sau khi nhắc.
func (s *watchState) step(why string) (alert, back bool) {
	if why == "" {
		back = s.Told
		*s = watchState{Seen: true}
		return false, back
	}
	s.Fail, s.Why = s.Fail+1, why
	if s.Seen && !s.Told && s.Fail >= watchFailMax {
		s.Told = true
		return true, false
	}
	return false, false
}

// stationLoop: canh trạm in trong giờ làm + nâng cấp khi nó cũ hơn bản trong bot.
func stationLoop(stop <-chan struct{}) {
	t := time.NewTimer(watchFirst)
	defer t.Stop()
	var st watchState
	var looked time.Time
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			safeRun("trạm in", func() { stationTick(loadCfg(), &st, &looked, time.Now()) })
			t.Reset(watchEvery)
		}
	}
}

func stationTick(cfg Config, st *watchState, looked *time.Time, now time.Time) {
	if cfg.StationKey == "" {
		*st = watchState{}
		return
	}
	if now.Sub(*looked) >= stationLookEvery {
		*looked = now
		stationLook(cfg, now)
	}
	if cfg.NoStationWatch || cfg.Paused || cfg.TelegramPersonal == "" || !inWatchWindow(now, cfg) {
		*st = watchState{} // hết giờ: mai thấy chạy lại rồi mới canh
		return
	}
	why := stationHealth(cfg, st.Fail == watchFailMax-1)
	alert, back := st.step(why)
	to := chatTarget{chat: cfg.TelegramPersonal}
	switch {
	case alert:
		logf("[in] Trạm in: %s", why)
		_ = sendTelegramAt(cfg, to, "🔔 Trạm in đang hỏng: "+esc(why)+".\nCó lại em báo. Tắt nhắc: /in nhac tat", false)
	case back:
		text := "✅ Trạm in chạy lại rồi."
		if n := len(soInMissing(loadSoIn(), now)); n > 0 {
			text += " Còn tem chưa in, gõ /in tiep để in."
		}
		_ = sendTelegramAt(cfg, to, text, true)
	}
}

// stationHealth: "" = tốt. scan: dò lại cả mạng (IP có thể đã đổi) — chỉ làm ngay trước khi nhắc.
func stationHealth(cfg Config, scan bool) string {
	if scan {
		_, _, r, err := stationOpen(cfg)
		if err != nil {
			return err.Error()
		}
		return r.Msg
	}
	code, err := openSecret(cfg.StationKey)
	if err != nil {
		return "không mở được mã ghép nối đã lưu"
	}
	r, err := stationCall(cfg.StationAddr, inproto.NewKey(code), inproto.Request{Op: inproto.OpHello}, stationHello)
	if err != nil {
		return "không liên lạc được"
	}
	return r.Msg
}

// watchCommand: /in nhac · /in nhac bat · /in nhac tat.
func watchCommand(cfg Config, args []string) string {
	if len(args) > 0 {
		switch foldVi(args[0]) {
		case "bat", "on":
			cfg.NoStationWatch = false
		case "tat", "off":
			cfg.NoStationWatch = true
		default:
			return "Cách dùng: /in nhac bat · /in nhac tat"
		}
		if err := updateCfg(func(c *Config) { c.NoStationWatch = cfg.NoStationWatch }); err != nil {
			return "⚠️ Không lưu được: " + esc(err.Error())
		}
	}
	if cfg.NoStationWatch {
		return "🔕 Nhắc trạm in: <b>đang tắt</b>. Bật: /in nhac bat"
	}
	return "🔔 Nhắc trạm in: <b>đang bật</b> — trong giờ làm, đang chạy mà mất kết nối, hết giấy hoặc tắt máy in chừng 10 phút thì em nhắn anh. Tắt: /in nhac tat"
}
