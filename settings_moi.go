package main

// ⚙️ /caidat → 🧪 Tính năng mới (2.140.0): bảng cho /backlog, ảnh tem hiện ngay trong nhóm. Cả hai mặc định tắt,
// thử trước rồi mới bật: bảng thì chủ app nhìn bản thử; ảnh tem thì Telegram phải xác nhận ảnh thử là tin riêng.

import (
	"strings"
	"time"
)

const moiPage = "tn" // cd:tn · cd:tn:bang:<1|0> · cd:tn:thu · cd:tn:tem:<1|0>

// moiView: thuần — trang 🧪 Tính năng mới.
func moiView(cfg Config) (string, map[string]interface{}) {
	l := []string{"🧪 <b>TÍNH NĂNG MỚI CỦA TELEGRAM</b>", "Cần Telegram bản mới trên điện thoại. Thử trước rồi hãy bật.", "",
		"📊 <b>Bảng cho /backlog</b>: " + onOffVi(cfg.RichTable),
		"<i>Số liệu xếp thành bảng thẳng cột. Bấm «Xem thử bảng» trước, bảng hiện đúng thì bật. Máy ai trong nhóm hiện sai thì tắt lại, bot quay về chữ thường.</i>", "",
		"👀 <b>Ảnh tem hiện ngay trong nhóm</b>: " + onOffVi(cfg.PeekGroup),
		"<i>Bấm 👀 Tem thì ảnh hiện tại nhóm, chỉ người bấm thấy, khỏi mở chat riêng. Lúc bật, bot gửi 1 ảnh thử vô hại cho riêng anh trong nhóm; Telegram xác nhận đó là tin riêng thì mới bật. Ảnh vẫn cấm lưu và tự xoá sau 10 phút, nhưng người bấm đang mất mạng thì lệnh xoá có thể tới trễ.</i>"}
	flip := func(label, key string, on bool) btn {
		return btn{tick(on) + " " + label, "cd:" + moiPage + ":" + key + ":" + map[bool]string{true: "0", false: "1"}[on]}
	}
	return strings.Join(l, "\n"), kb(
		[]btn{flip("📊 Bảng cho /backlog", "bang", cfg.RichTable)},
		[]btn{{"👁 Xem thử bảng", "cd:" + moiPage + ":thu"}},
		[]btn{flip("👀 Ảnh tem trong nhóm", "tem", cfg.PeekGroup)},
		backRow())
}

// moiSample: bảng thử, số bịa.
func moiSample(now time.Time) string {
	return tonTable([]tonGroup{
		{OrderType: "PICK", TotalOrder: 12, TotalWeight: 8400, Buckets: []tonBucket{{Duration: "0_6", TotalOrder: 12}}},
		{OrderType: "DELIVER", TotalOrder: 1234, TotalWeight: 2345600, Buckets: []tonBucket{{Duration: "0_6", TotalOrder: 1200}, {Duration: "24_36", TotalOrder: 24}, {Duration: "36_48", TotalOrder: 10}}},
		{OrderType: "RETURN", TotalOrder: 5, TotalWeight: 3100},
	}, now, false) + "<p><i>Đây là bảng thử, số không thật.</i></p>"
}

// moiSet: 1 nút trên trang. page rỗng = tin sẽ được sửa sau.
func moiSet(cfg Config, to chatTarget, msg int64, parts []string, now time.Time) (toast, page string) {
	page = moiPage
	if len(parts) < 2 {
		return "", page
	}
	on := len(parts) > 2 && parts[2] == "1"
	var err error
	switch parts[1] {
	case "bang":
		toast, err = "📊 Bảng cho /backlog: "+onOffVi(on), updateCfg(func(c *Config) { c.RichTable = on })
	case "thu":
		if e := sendRich(cfg, to, moiSample(now), nil); e != nil {
			logf("[moi] Bảng thử: %v", e)
			return "⚠️ Telegram chưa nhận bảng, em giữ chữ thường. Chi tiết: /nhatky moi", page
		}
		return "👁 Bảng thử ở ngay dưới.", page
	case "tem":
		if !on {
			toast, err = "👀 Ảnh tem trong nhóm: tắt", updateCfg(func(c *Config) { c.PeekGroup = false })
			break
		}
		if cfg.TelegramChat == "" || cfg.TelegramPersonal == "" {
			return "⚠️ Chưa có nhóm kho hoặc chat riêng của chủ app.", page
		}
		aiWG.Add(1)
		safeGo("thử tin riêng", func() { // gửi ảnh mất vài giây: không để bot đứng chờ
			defer aiWG.Done()
			note := moiProbe(cfg)
			text, keys := moiView(freshCfg(cfg))
			listEdit(cfg, to, msg, text+"\n\n"+note, keys)
		})
		return "👀 Em gửi ảnh thử vào nhóm, vài giây nha…", ""
	}
	if err != nil {
		toast = "⚠️ Không lưu được cài đặt: " + esc(err.Error())
	}
	return toast, page
}

// moiProbe: gửi ảnh thử cho riêng chủ app trong nhóm, đúng đường ảnh tem sẽ đi. Được thì bật.
func moiProbe(cfg Config) string {
	err := ephPhoto(cfg, chatTarget{chat: cfg.TelegramChat}, cfg.TelegramPersonal, temShot{code: "thu", png: probePNG()},
		"🧪 Ảnh thử của bot, không có thông tin gì.\n🔒 Chỉ chủ app thấy · 🧹 tự xoá sau 10 phút", photoLife)
	if err != nil {
		logf("[moi] Thử tin riêng trong nhóm: %v", err)
		return "⚠️ Chưa bật được: " + esc(err.Error()) + ". Ảnh tem vẫn gửi vào chat riêng như cũ."
	}
	if err := updateCfg(func(c *Config) { c.PeekGroup = true }); err != nil {
		return "⚠️ Không lưu được cài đặt: " + esc(err.Error())
	}
	return "✅ Đã bật. Telegram xác nhận ảnh thử là tin riêng. Anh mở nhóm xem giúp em: phải thấy 1 ảnh thử, và hỏi 1 người khác trong nhóm xem họ có thấy không. Họ mà thấy thì anh tắt ngay mục này."
}
