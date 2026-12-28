package main

// 🖨 Trang In tem trong /caidat (2.110.1): bật / tắt bằng 1 lần bấm, dấu ✅ đổi ngay tại chỗ. /in → ⚙️ Cài đặt mở cùng trang này.
// Việc đổi cài đặt đi qua đúng các lệnh /in có sẵn, nên gõ tay hay bấm nút đều như nhau.

import "strings"

const inPage = "in" // cd:in · cd:in:<mục>:<1|0>

// inSwitch: 1 mục bật / tắt.
type inSwitch struct {
	Key, Label, Note string
	On               func(Config) bool
	Set              func(Config, []string) string // lệnh /in nhận bat | tat
}

var inSwitches = []inSwitch{
	{"nhom", "👥 Nhóm được in tem", "anh em gửi mã lên nhóm là in được", func(c Config) bool { return c.PrintGroup }, intemTeamSetting},
	{"chup", "📷 Đọc mã từ ảnh chụp", "gửi ảnh mã vạch là hiện nút in", func(c Config) bool { return !c.NoPhotoCode }, photoCommand},
	{"dt", "📱 Điện thoại gửi là in", "app GHN gửi đủ mã thì in luôn", func(c Config) bool { return c.PhoneAuto }, phoneAutoCommand},
	{"ngan", "🔖 Tem ngăn đầu xấp", "danh sách từ 20 tem in thêm 1 tờ ghi của ai", func(c Config) bool { return !c.NoSplitTag }, splitCommand},
	{"may", "⚡ In thẳng, khỏi xem ảnh", "/in MÃ trong chat riêng ra giấy ngay", func(c Config) bool {
		return c.StationAuto || c.StationKey == "" && c.PrintPaper
	}, intemPaperSetting},
	{"nhac", "🔔 Nhắc mất kết nối", "trạm in tắt hay hết giấy lâu thì nhắn anh", func(c Config) bool { return !c.NoStationWatch }, watchCommand},
}

// inSettingsView: thuần — chữ và nút của trang.
func inSettingsView(cfg Config) (string, map[string]interface{}) {
	l := []string{"🖨 <b>CÀI ĐẶT IN TEM</b>", "Bấm để bật ✅ / tắt ⬜.", ""}
	if cfg.StationKey == "" {
		l = append(l, "⚠️ Chưa có trạm in. "+stationHelp, "")
	}
	var rows [][]btn
	for _, s := range inSwitches {
		on := s.On(cfg)
		l = append(l, tick(on)+" "+s.Label+": "+s.Note)
		rows = append(rows, []btn{{tick(on) + " " + s.Label, "cd:" + inPage + ":" + s.Key + ":" + map[bool]string{true: "0", false: "1"}[on]}})
	}
	rows = append(rows, menuGrid("chinh", "ai", "so", "cho", "cuon", "khoa")...)
	rows = append(rows, []btn{{"⬅️ Quay lại", "cd:main"}, {"🖨 Bảng nút in", menuPrefix + scrOwner}})
	return strings.Join(l, "\n"), kb(rows...)
}

// inSettingsSet: bấm 1 mục. Trả câu báo ngắn; nút cũ hay lạ thì nói rõ.
func inSettingsSet(cfg Config, key, val string) string {
	for _, s := range inSwitches {
		if s.Key != key || val != "0" && val != "1" {
			continue
		}
		word, toast := "tat", "⬜ Đã tắt: "+s.Label
		if val == "1" {
			word, toast = "bat", "✅ Đã bật: "+s.Label
		}
		if r := s.Set(cfg, []string{word}); strings.HasPrefix(r, "⚠️") { // không lưu được
			return r
		}
		return toast
	}
	return "Nút này cũ rồi, mở lại /caidat giúp em nha."
}
