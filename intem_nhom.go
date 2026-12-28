package main

// 👥 In trong nhóm kho. 2.104.0: gửi /in MÃ là ra giấy. 2.105.0: gửi trơn mã đơn thì hiện nút 🖨 In giấy, 👀 Xem tem.
// Ảnh tem có tên, SĐT, địa chỉ khách: chỉ gửi vào nhóm khi có người bấm, chặn chuyển tiếp / lưu, tự xoá sau photoLife.
// Ảnh tem giữ tạm trong bộ nhớ (temGet), không bao giờ ghi ra đĩa.

import (
	"strings"
	"sync"
	"time"
)

const (
	photoLife    = 10 * time.Minute // ảnh tem nằm trong nhóm bao lâu
	photoTeamMax = 40               // ảnh / giờ cả nhóm
	photoAct     = "anh"

	temKeep    = 10 * time.Minute // xem ảnh rồi bấm in, in thêm… khỏi lấy lại từ GHN
	temKeepMax = 40
)

// from = người gửi mã: chỉ người đó và chủ app bấm được.
func photoBtn(code, from string) btn { return btn{"👀 Xem tem", codeData(photoAct, code, from)} }

func moreBtn(code, from string) btn {
	return btn{"🖨 In thêm 1 tem", codeData(menuMore, code, from)}
}

func codeData(act, code, from string) string {
	d := menuPrefix + act + ":" + code
	if from != "" {
		d += ":" + from
	}
	return d
}

const notYours = "Mã này người khác gửi. Anh em gửi lại mã là có nút của mình nha."

// notSender: thuần — người bấm không phải người gửi mã. from rỗng = không rõ ai gửi, ai có quyền in cũng bấm được.
func notSender(from, presser string, owner bool) bool { return from != "" && from != presser && !owner }

// teamPrint: /in MÃ trong nhóm → vào hàng đợi in. Trả câu nhắn, "" = đã tự gửi tin.
func teamPrint(cfg Config, who intemWho, codes []string, again bool, now time.Time) string {
	if cfg.StationKey == "" {
		return "🖨 Trong nhóm chỉ in ra giấy qua trạm in, mà kho chưa có trạm in. Nhờ chủ app gõ /in tram."
	}
	return listOpen(cfg, who, listText{Codes: codes}, !who.ask, again, now)
}

type temKept struct {
	shot temShot
	at   time.Time
}

var (
	temKeepMu sync.Mutex
	temKeeps  = map[string]temKept{}
)

// temGet: ảnh tem của 1 mã, lấy lại trong temKeep thì dùng ảnh đã có.
func temGet(cfg Config, code string) (temShot, error) {
	now := time.Now()
	temKeepMu.Lock()
	k, ok := temKeeps[code]
	temKeepMu.Unlock()
	if ok && now.Sub(k.at) < temKeep {
		return k.shot, nil
	}
	s, err := temLoad(cfg, code)
	if err != nil {
		return s, err
	}
	temKeepMu.Lock()
	defer temKeepMu.Unlock()
	temKeeps[code] = temKept{s, time.Now()}
	temSweepLocked(time.Now())
	return s, nil
}

// temSweepLocked: bỏ ảnh quá hạn, rồi bỏ ảnh cũ nhất cho tới khi còn temKeepMax.
func temSweepLocked(now time.Time) {
	for c, k := range temKeeps {
		if now.Sub(k.at) >= temKeep {
			delete(temKeeps, c)
		}
	}
	for len(temKeeps) > temKeepMax {
		old := ""
		for c, k := range temKeeps {
			if old == "" || k.at.Before(temKeeps[old].at) {
				old = c
			}
		}
		delete(temKeeps, old)
	}
}

func temSweep(now time.Time) {
	temKeepMu.Lock()
	defer temKeepMu.Unlock()
	temSweepLocked(now)
}

var (
	photoMu   sync.Mutex
	photoLive = map[string]time.Time{} // chat|mã → gửi lúc nào
)

// photoTake: thuần (trừ sổ photoLive) — được gửi ảnh mã này vào nhóm không. msg khác rỗng = không.
func photoTake(key string, now time.Time) (msg string) {
	photoMu.Lock()
	defer photoMu.Unlock()
	hour := 0
	for k, at := range photoLive {
		if now.Sub(at) >= time.Hour {
			delete(photoLive, k)
			continue
		}
		hour++
	}
	switch at, ok := photoLive[key]; {
	case ok && now.Sub(at) < photoLife:
		return "Ảnh tem này em mới gửi, anh em kéo xem trong nhóm nha."
	case hour >= photoTeamMax:
		return "Nhóm xem nhiều ảnh quá rồi, chờ chút nha."
	}
	photoLive[key] = now
	return ""
}

func photoFree(key string) {
	photoMu.Lock()
	defer photoMu.Unlock()
	delete(photoLive, key)
}

// teamPhoto: gửi ảnh tem vào nhóm, hẹn xoá.
func teamPhoto(cfg Config, to chatTarget, code, key string) {
	fail := func(err error) {
		photoFree(key)
		logf("[in] Ảnh tem %s trong nhóm: %v", code, err)
		menuSend(cfg, to, "⚠️ <b>"+esc(code)+"</b>: chưa xem được ảnh tem, "+esc(err.Error()), nil)
	}
	shot, err := temGet(cfg, code)
	if err != nil {
		fail(err)
		return
	}
	to.secret = true
	now := time.Now()
	ids, err := tgSendPhotos(cfg.TelegramToken, to, []temShot{shot}, "👀 Tem <b>"+esc(code)+"</b>"+shot.tag()+"\n🧹 Ảnh tự xoá sau 10 phút", nil)
	if err != nil {
		fail(err)
		return
	}
	for _, id := range ids {
		rememberDelAfter(to.chat, id, photoLife, now)
	}
}

// oneCode: thuần — tin chỉ có đúng 1 mã đơn. Chặt hơn orderCode để biển số, mã chuyến gửi trơn không hiện nút in.
func oneCode(text string) string {
	f := strings.Fields(text)
	if len(f) != 1 {
		return ""
	}
	c := orderCode(strings.Trim(f[0], ".,;"), false)
	if c == "" || !codeSure(c) {
		return ""
	}
	return c
}
