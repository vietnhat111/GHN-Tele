package main

// 👥 In trong nhóm kho (2.104.0): gửi mã là ra giấy ở trạm in, bot chỉ nhắn mã và kết quả.
// Ảnh tem có tên, SĐT, địa chỉ khách nên KHÔNG BAO GIỜ vào nhóm; muốn xem ảnh thì chủ app gõ /in trong chat riêng.

import (
	"strings"
	"sync"
	"time"
)

var teamMu sync.Mutex // lệnh in lẻ của nhóm: từng lệnh một, tem ra đúng thứ tự

// teamPrint: in 1–intemMaxCodes tem, không gửi ảnh. Phải hỏi lại (câu nói thường, tem hôm nay in rồi) thì hiện nút.
// Trả câu nhắn, "" = đã tự gửi tin.
func teamPrint(cfg Config, who intemWho, codes []string, again bool, now time.Time) string {
	if cfg.StationKey == "" {
		return "🖨 Trong nhóm chỉ in ra giấy qua trạm in, mà kho chưa có trạm in. Nhờ chủ app gõ /in tram."
	}
	teamMu.Lock()
	defer teamMu.Unlock()
	if who.ask || !again && len(listLeft(codes, loadSoIn(), now)) < len(codes) {
		return listOpen(cfg, who, listText{Codes: codes}, false, now)
	}
	if msg := listSpend(who.owner, len(codes), now); msg != "" {
		return msg
	}
	var lines []string
	var shots []temShot
	for _, code := range codes {
		link, err := intemFetch(cfg, code)
		var img []byte
		if err == nil {
			img, err = intemShot(link)
		}
		if err != nil {
			logf("[in] Nhóm, tem %s: %v", code, err)
			lines = append(lines, "⚠️ <b>"+code+"</b> chưa in: "+esc(err.Error()))
			continue
		}
		shots = append(shots, temShot{code, img})
	}
	var keys map[string]interface{}
	if len(shots) > 0 {
		intemMu.Lock()
		res := stationPrint(cfg, shots, again, time.Now())
		intemMu.Unlock()
		lines = append([]string{res.text()}, lines...)
		switch {
		case len(res.sent()) < len(shots):
			keys = kb([]btn{{"🔁 In tiếp tem thiếu", menuPrefix + "tiep"}})
		case len(codes) == 1:
			keys = kb([]btn{{"🖨 In thêm 1 tem", menuPrefix + menuMore + ":" + codes[0]}})
		}
	}
	menuSend(cfg, who.chat, strings.Join(lines, "\n"), keys)
	return ""
}
