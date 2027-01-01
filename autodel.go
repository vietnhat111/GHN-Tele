package main

// 🧹 Tự dọn tin cũ của bot trong nhóm: sau N giờ xoá các tin chỉ có giá trị lúc đó
// (xe sắp đến, đổi kiện, trễ, kẹt bàn giao, chuyến huỷ, đầu ca, tin nâng cấp, sticker, câu trả lời AI).
// GIỮ: 🟠 xe đã đến kho, 📊 tổng kết. Telegram chỉ cho bot xoá tin trong 48 giờ.
// Bật / chọn giờ: /caidat → 📣 Tin vào nhóm → 🧹 Tự dọn tin cũ (mặc định tắt).

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"time"
)

const (
	delMaxAge   = 47 * time.Hour // quá 48 giờ Telegram không cho xoá
	delBatch    = 100            // deleteMessages nhận tối đa 100 tin / lần
	delInterval = time.Minute    // ảnh tem phải xoá đúng hẹn
)

// delKinds: loại tin được dọn ("ai" = câu trả lời của trợ lý AI).
var delKinds = map[string]bool{"moi": true, "doikien": true, "tangmanh": true, "tre": true, "bangiao": true, "mat": true,
	"ca": true, "moinhom": true, "ai": true}

var delHourChoices = []int{12, 24, 36}

type delItem struct {
	Chat  string `json:"chat"`
	ID    int64  `json:"id"`
	At    int64  `json:"at"`
	Hours int    `json:"h,omitempty"` // >0: hạn riêng của tin này (giờ), không theo cài đặt chung
	Mins  int    `json:"m,omitempty"` // >0: như trên nhưng tính bằng phút (ảnh tem trong nhóm)
	User  int64  `json:"u,omitempty"` // >0: tin riêng của người này trong nhóm, ID là số của tin riêng
}

var delMu sync.Mutex

func delPath() string { return filepath.Join(exeDir, "tincu.json") }

func loadDelLocked() []delItem {
	var l []delItem
	if b, err := os.ReadFile(delPath()); err == nil {
		_ = json.Unmarshal(b, &l)
	}
	return l
}

func saveDelLocked(l []delItem) {
	b, _ := json.Marshal(l)
	_ = writeFileAtomic(delPath(), b)
}

// rememberDel: ghi lại tin vừa gửi vào nhóm để sau này dọn (chỉ khi đã bật và đúng loại).
func rememberDel(c Config, kind, chat string, id int64, now time.Time) {
	if c.AutoDelHours <= 0 || id <= 0 || !delKinds[kind] || chat != c.TelegramChat {
		return
	}
	delMu.Lock()
	defer delMu.Unlock()
	saveDelLocked(append(loadDelLocked(), delItem{Chat: chat, ID: id, At: now.UnixMilli()}))
}

// rememberDelAfter: tin phải xoá sau đúng `life` dù «tự dọn tin cũ» đang tắt (ảnh tem có thông tin khách).
func rememberDelAfter(chat string, id int64, life time.Duration, now time.Time) {
	if id <= 0 {
		return
	}
	delMu.Lock()
	defer delMu.Unlock()
	saveDelLocked(append(loadDelLocked(), delItem{Chat: chat, ID: id, At: now.UnixMilli(), Mins: int(life / time.Minute)}))
}

// forgetDel: bỏ hẹn xoá của 1 tin (tin không còn gì phải giấu).
func forgetDel(chat string, id int64) {
	delMu.Lock()
	defer delMu.Unlock()
	l := loadDelLocked()
	if keep := slices.DeleteFunc(l, func(x delItem) bool { return x.Chat == chat && x.ID == id && x.User == 0 }); len(keep) < len(l) {
		saveDelLocked(keep)
	}
}

// dueDeletes: tách danh sách thành tin đến hạn xoá, tin còn giữ (tin quá 47 giờ bỏ luôn).
func dueDeletes(l []delItem, hours int, now time.Time) (due, keep []delItem) {
	for _, x := range l {
		age := now.Sub(time.UnixMilli(x.At))
		life := time.Duration(hours) * time.Hour
		if x.Hours > 0 {
			life = time.Duration(x.Hours) * time.Hour
		}
		if x.Mins > 0 {
			life = time.Duration(x.Mins) * time.Minute
		}
		switch {
		case age >= delMaxAge:
			// quá hạn Telegram cho xoá → bỏ
		case life > 0 && age >= life:
			due = append(due, x)
		default:
			keep = append(keep, x)
		}
	}
	return
}

// sweepOld: xoá các tin đến hạn. Lỗi mạng → trả lại danh sách, thử lần sau.
// Không giữ khoá lúc gọi mạng (để gửi tin mới không phải chờ).
func sweepOld(c Config, now time.Time) {
	delMu.Lock()
	l := loadDelLocked()
	due, keep := dueDeletes(l, c.AutoDelHours, now)
	if c.AutoDelHours <= 0 { // đã tắt → quên tin dọn theo cài đặt chung, chỉ giữ tin có hạn riêng (ảnh tem)
		due, keep = ownTTL(due), ownTTL(keep)
	}
	if len(keep) != len(l) { // không đổi thì khỏi ghi đĩa mỗi phút
		saveDelLocked(keep)
	}
	delMu.Unlock()
	if len(due) == 0 {
		return
	}
	byChat := map[string][]delItem{}
	var retry []delItem
	n := 0
	for _, x := range due {
		if x.User == 0 {
			byChat[x.Chat] = append(byChat[x.Chat], x)
			continue
		}
		switch err := ephDelete(c, x); { // tin riêng: xoá từng tin
		case err != nil && !isPermanent(err):
			retry = append(retry, x)
			logf("[dọn] Xoá tin riêng lỗi (thử lại sau): %v", err)
		case err != nil:
			logf("[dọn] Không xoá được tin riêng (đã hết hạn / bị xoá): %v", err)
		}
	}
	for chat, items := range byChat {
		for i := 0; i < len(items); i += delBatch {
			j := i + delBatch
			if j > len(items) {
				j = len(items)
			}
			ids := make([]int64, 0, j-i)
			for _, x := range items[i:j] {
				ids = append(ids, x.ID)
			}
			err := tgCall(c.TelegramToken, "deleteMessages", map[string]interface{}{"chat_id": chat, "message_ids": ids})
			switch {
			case err != nil && !isPermanent(err):
				retry = append(retry, items[i:j]...)
				logf("[dọn] Xoá tin cũ lỗi (thử lại sau): %v", err)
			case err != nil:
				logf("[dọn] Không xoá được %d tin (đã quá hạn / bị xoá tay): %v", j-i, err)
			default:
				n += j - i
			}
		}
	}
	if len(retry) > 0 {
		delMu.Lock()
		saveDelLocked(append(loadDelLocked(), retry...))
		delMu.Unlock()
	}
	if n > 0 {
		logf("[dọn] Đã dọn %d tin cũ trong nhóm", n)
	}
}

// sweeper: chạy nền, 1 phút xem 1 lần.
func sweeper(stop <-chan struct{}) {
	t := time.NewTicker(delInterval)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			safeRun("dọn tin cũ", func() { sweepOld(loadCfg(), time.Now()); temSweep(time.Now()) })
		}
	}
}

func autoDelLabel(c Config) string {
	if c.AutoDelHours <= 0 {
		return "⬜ tắt"
	}
	return "✅ sau " + strconv.Itoa(c.AutoDelHours) + " giờ"
}

// ownTTL: chỉ giữ tin có hạn xoá riêng.
func ownTTL(l []delItem) []delItem {
	var out []delItem
	for _, x := range l {
		if x.Hours > 0 || x.Mins > 0 {
			out = append(out, x)
		}
	}
	return out
}
