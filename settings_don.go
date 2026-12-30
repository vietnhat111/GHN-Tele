package main

// ⚙️ /caidat → 🔎 Tra đơn (2.136.0): bật tắt tra đơn cho nhóm, xem số khách, sổ xem số, danh sách kho.
// Lệnh gõ (/don nhom, /don sdt, /don so, /kho lay) và nút dùng chung donSetGroup, donSetPhone.

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

const (
	donPage    = "don" // cd:don · cd:don:<nhom|sdt>:<1|0> · cd:don:so · cd:don:kho
	donPageLog = donPage + ":so"

	cardFreshMax = 10 // đổi cài đặt thì sửa nút ngần này thẻ mới nhất trong nhóm
	cardFreshFor = time.Hour
)

func onOffVi(on bool) string { return map[bool]string{true: "bật", false: "tắt"}[on] }

// donSetGroup: cho nhóm tra đơn hay không, đổi luôn menu "/" và nút trên các thẻ mới gửi.
func donSetGroup(cfg Config, on bool) error {
	if err := updateCfg(func(c *Config) { c.DonGroup = on }); err != nil {
		return err
	}
	c, menu := freshCfg(cfg), intemMenuSync
	safeGo("menu-nhom", func() { menu(c) })
	cardsRefresh(c, time.Now())
	return nil
}

func donSetPhone(cfg Config, on bool) error {
	if err := updateCfg(func(c *Config) { c.DonPhone = on }); err != nil {
		return err
	}
	cardsRefresh(freshCfg(cfg), time.Now())
	return nil
}

// cardsRefresh: vẽ lại nút trên các thẻ mới gửi trong nhóm, khỏi phải gửi lại mã.
func cardsRefresh(cfg Config, now time.Time) {
	if cfg.TelegramChat == "" {
		return
	}
	type item struct {
		msg int64
		c   *donCard
	}
	var l []item
	donCardMu.Lock()
	for k, c := range donCards {
		var msg int64
		chat, id, _ := strings.Cut(k, "|")
		if _, err := fmt.Sscan(id, &msg); err == nil && chat == cfg.TelegramChat && now.Sub(c.at) < cardFreshFor {
			l = append(l, item{msg, c})
		}
	}
	donCardMu.Unlock()
	sort.Slice(l, func(i, k int) bool { return l[i].c.at.After(l[k].c.at) })
	l = l[:min(len(l), cardFreshMax)]
	aiWG.Add(1)
	safeGo("sửa nút thẻ mã", func() {
		defer aiWG.Done()
		for _, x := range l {
			x.c.mu.Lock()
			if x.c.keys != nil { // đang in thì thẻ không có nút
				text, keys := donDress(cfg, cfg.TelegramChat, x.c.text, x.c.keys, x.c.d, "")
				listEdit(cfg, chatTarget{chat: cfg.TelegramChat}, x.msg, text, keys)
			}
			x.c.mu.Unlock()
		}
	})
}

// donSettingsView: thuần (trừ đọc danh sách kho) — trang 🔎 Tra đơn.
func donSettingsView(cfg Config) (string, map[string]interface{}) {
	n, at := dsKhoStat()
	hubs := "chưa lấy được"
	if n > 0 {
		hubs = fmt.Sprintf("%d kho, lấy lúc %s", n, at.In(time.Local).Format("15:04 02/01"))
	}
	l := []string{"🔎 <b>TRA ĐƠN</b>\nBấm để bật ✅ / tắt ⬜.", "",
		"👥 <b>Nhóm tra đơn</b>: " + onOffVi(cfg.DonGroup),
		"<i>Gửi 1 mã lên nhóm là có nút 🔎 Tra, ai cũng bấm được. Không có thông tin khách. Tắt thì chỉ anh tra được.</i>", "",
		"📞 <b>Xem số khách trong nhóm</b>: " + onOffVi(cfg.DonPhone),
		fmt.Sprintf("<i>Tra đơn xong hiện nút 📞, số hiện ở bảng nổi. Chỉ người gửi mã và anh thấy, chỉ đơn giao ở %s, mỗi người %d số 1 giờ, có ghi sổ.</i>", esc(mineName(cfg.LocationID)), donTelHour)}
	if cfg.DonPhone && !cfg.DonGroup {
		l = append(l, "⚠️ Nhóm tra đơn đang tắt nên chưa có nút 📞.")
	}
	l = append(l, "", "🏬 <b>Tên kho</b>: "+hubs)
	flip := func(label, key string, on bool) []btn {
		return []btn{{tick(on) + " " + label, "cd:" + donPage + ":" + key + ":" + map[bool]string{true: "0", false: "1"}[on]}}
	}
	return strings.Join(l, "\n"), kb(
		flip("👥 Nhóm tra đơn", "nhom", cfg.DonGroup),
		flip("📞 Xem số khách trong nhóm", "sdt", cfg.DonPhone),
		[]btn{{"📒 Sổ xem số", "cd:" + donPageLog}, {"🔄 Lấy lại tên kho", "cd:" + donPage + ":kho"}},
		backRow())
}

// donLogView: sổ xem số khách.
func donLogView() (string, map[string]interface{}) {
	telLogMu.Lock()
	defer telLogMu.Unlock()
	return telLogText(telLogLoad()), kb([]btn{{"⬅️ Tra đơn", "cd:" + donPage}})
}

// donSettingsSet: 1 nút trên trang Tra đơn. Trả câu báo ngắn và trang hiện tiếp, trang rỗng = tin sẽ được sửa sau.
func donSettingsSet(cfg Config, to chatTarget, msg int64, parts []string, now time.Time) (toast, page string) {
	page = donPage
	if len(parts) < 2 {
		return "", page
	}
	on := len(parts) > 2 && parts[2] == "1"
	var err error
	switch parts[1] {
	case "so":
		if to.chat != cfg.TelegramPersonal {
			return "🔒 Sổ này chỉ xem trong chat riêng.", page
		}
		return "", donPageLog
	case "kho":
		aiWG.Add(1)
		safeGo("lấy tên kho", func() { // vài giây: không để bot đứng chờ
			defer aiWG.Done()
			dsKhoLoad(cfg, true, now)
			text, keys := donSettingsView(freshCfg(cfg))
			if _, at := dsKhoStat(); at.Before(now) {
				text += "\n⚠️ GHN chưa trả danh sách mới, bot dùng danh sách đang có."
			}
			listEdit(cfg, to, msg, text, keys)
		})
		return "🏬 Em đang lấy, vài giây nha…", ""
	case "nhom":
		toast, err = "👥 Nhóm tra đơn: "+onOffVi(on), donSetGroup(cfg, on)
	case "sdt":
		toast, err = "📞 Xem số khách trong nhóm: "+onOffVi(on), donSetPhone(cfg, on)
	}
	if err != nil {
		toast = "⚠️ Không lưu được cài đặt: " + esc(err.Error())
	}
	return toast, page
}
