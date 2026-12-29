package main

// 👤 /khach MÃ — tên người nhận của 1 đơn (2.129.0), đúng API mà trang Kiểm đơn trên nhanh.ghn.vn gọi khi bấm xem.
// Thông tin khách nên giữ kín: CHỈ chủ app, CHỈ chat riêng, mỗi lần 1 mã, chỉ gọi khi được hỏi.
// Chỉ đọc tên: số điện thoại GHN trả kèm thì bỏ ngay, không đưa vào biến nào. Không nhớ, không ghi đĩa, không ghi nhật ký,
// không đưa AI. Tin trả lời cấm chuyển tiếp và tự xoá sau khachLife.
// Lõi thuần: khachParse, khachIntent, khachGate.

import (
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"
)

const (
	khachPath    = "/api/lastmile/order/search/receiver-info"
	khachLife    = 10 * time.Minute
	khachGap     = 3 * time.Second
	khachHourMax = 30
	khachNameMax = 80
)

const khachPrivate = "🔒 Tên khách là thông tin riêng, chỉ chủ app xem được trong chat riêng với bot."

// khachParse: thuần — chỉ lấy tên.
func khachParse(httpCode int, data []byte) (string, error) {
	if refused(httpCode) {
		return "", errors.New("GHN không cho app xem phần này, anh xem trên trang Kiểm đơn nha")
	}
	var r struct {
		Code int `json:"code"`
		Data struct {
			Name string `json:"receiver_name"`
		} `json:"data"`
	}
	if json.Unmarshal(data, &r) != nil || !ghnOK(httpCode, r.Code) {
		return "", errors.New("GHN không trả tên khách của đơn này")
	}
	name := oneLine(r.Data.Name, khachNameMax)
	if strings.Trim(name, "* ") == "" {
		return "", errors.New("đơn này GHN che tên khách")
	}
	return name, nil
}

// khachIntent: thuần — «tên khách GRLTST01», «GRLTST01 khách tên gì». Trả về các mã; nil = không phải hỏi tên khách.
func khachIntent(text string) []string {
	if !hasAnyFold(" "+sayKey(text)+" ", " ten khach ", " khach ten ", " ten nguoi nhan ", " nguoi nhan ten ") {
		return nil
	}
	return orderCodesIn(text)
}

var (
	khachMu   sync.Mutex
	khachHits []time.Time
)

// khachGate: giãn cách các lần gọi GHN. "" = được gọi.
func khachGate(now time.Time) string {
	khachMu.Lock()
	defer khachMu.Unlock()
	keep := khachHits[:0]
	for _, t := range khachHits {
		if now.Sub(t) < time.Hour {
			keep = append(keep, t)
		}
	}
	khachHits = keep
	switch n := len(keep); {
	case n > 0 && now.Sub(keep[n-1]) < khachGap:
		return "vừa tra xong, anh chờ vài giây nha"
	case n >= khachHourMax:
		return "1 giờ qua tra nhiều rồi, anh chờ chút nha"
	}
	khachHits = append(khachHits, now)
	return ""
}

// khachReply: found = tin có tên khách, phải bảo vệ và tự xoá.
func khachReply(cfg Config, codes []string, now time.Time) (html string, found bool) {
	if len(codes) != 1 {
		return "👤 Mỗi lần tra 1 mã: <code>/khach GRLTST01</code>", false
	}
	warn := "⚠️ <b>" + esc(codes[0]) + "</b>: "
	if cfg.Session == "" || cfg.LocationID == "" {
		return warn + "app chưa có phiên đăng nhập GHN hoặc mã kho", false
	}
	if why := khachGate(now); why != "" {
		return warn + why, false
	}
	st, data, err := donPost(cfg, khachPath, map[string]string{"order_code": codes[0]})
	if err != nil {
		return warn + esc(friendlyNetErr(err)), false
	}
	name, err := khachParse(st, data)
	if err != nil {
		logf("[khach] %s: http %d, không lấy được tên", codes[0], st) // không ghi nội dung GHN trả
		return warn + esc(err.Error()), false
	}
	return "👤 <b>" + esc(codes[0]) + "</b>: " + esc(name) + "\n<i>Tin tự xoá sau 10 phút.</i>", true
}

// handleKhach: trả lời ở luồng nền.
func handleKhach(cfg Config, m *tgIncoming, args []string) {
	chat := rawIDString(m.Chat.ID)
	t := chatTarget{chat: chat, thread: m.MessageThreadID}
	if !isOwner(cfg, m.From) || chat != cfg.TelegramPersonal {
		_ = sendTelegramAt(cfg, t, khachPrivate, true)
		return
	}
	aiWG.Add(1)
	safeGo("khach", func() {
		defer aiWG.Done()
		now := time.Now()
		codes, _, err := intemArgs(args)
		if err != nil {
			codes = nil
		}
		html, found := khachReply(freshCfg(cfg), codes, now)
		if !found {
			_ = sendTelegramAt(cfg, t, html, true)
			return
		}
		p := tgSendParams(t.chat, t.thread, html, true)
		p["protect_content"] = true
		res, err := tgCallResult(cfg.TelegramToken, "sendMessage", p)
		if err != nil {
			logf("[khach] Gửi trả lời lỗi: %v", err)
			return
		}
		var r struct {
			ID int64 `json:"message_id"`
		}
		_ = json.Unmarshal(res, &r)
		rememberDelAfter(t.chat, r.ID, khachLife, now)
	})
}
