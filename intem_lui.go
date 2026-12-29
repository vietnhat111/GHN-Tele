package main

// ↩️ Lùi mấy tem cuối (2.117.0): kẹt giấy thường hỏng vài tem vừa ra. Lúc máy đang dừng, bấm ở trạm in thì các tem đó
// đứng đầu hàng, bấm Tiếp tục là in lại rồi chạy tiếp phần dở. 🔖 Tem ngăn: tờ đầu mỗi xấp dài ghi xấp của ai.

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"ghn-tele/inproto"
)

const (
	pastKeep   = 20      // nhớ mấy mã vừa ra giấy
	pastLife   = listTTL // tem ra lâu rồi thì không còn là «vừa ra»
	sheetFrom  = 20      // xấp từ bấy nhiêu tem mới có tem ngăn
	splitTagOn = "🔖 Tem ngăn xấp: <b>đang bật</b>. Danh sách từ 20 tem thì em in trước 1 tờ ghi xấp của ai, mấy tem. Tắt: /in ngan tat"
	splitTagNo = "🔖 Tem ngăn xấp: <b>đang tắt</b>. Bật: /in ngan bat"
)

type pastTem struct {
	code string
	at   time.Time
}

var (
	pastMu   sync.Mutex
	pastList []pastTem // cũ trước
)

// pastAdd: mã vừa (hoặc có thể vừa) ra giấy. In lại thì tính là lần mới nhất.
func pastAdd(code string, now time.Time) {
	pastMu.Lock()
	defer pastMu.Unlock()
	pastList = slices.DeleteFunc(pastList, func(p pastTem) bool { return p.code == code })
	pastList = append(pastList, pastTem{code, now})
	pastList = pastList[max(len(pastList)-pastKeep, 0):]
}

// pastLast: n mã ra giấy gần nhất, đúng thứ tự đã in.
func pastLast(n int, now time.Time) (out []string) {
	pastMu.Lock()
	defer pastMu.Unlock()
	for _, p := range pastList[max(len(pastList)-n, 0):] {
		if now.Sub(p.at) < pastLife {
			out = append(out, p.code)
		}
	}
	return out
}

// qBack: đặt n tem cuối lên đầu hàng để in lại. Bấm lần nữa thì thay số cũ. Chỉ khi máy đang dừng hẳn.
func qBack(cfg Config, n int, now time.Time) string {
	codes := pastLast(min(max(n, 0), inproto.BackMax), now)
	if len(codes) == 0 {
		return "Không có tem nào vừa in để in lại"
	}
	j := &printJob{L: listText{Codes: codes}, Name: stationWho, cfg: cfg, to: chatTarget{chat: cfg.TelegramPersonal}, codes: codes, again: true, quiet: true, back: true, rush: true, queued: now}
	listPut(j, now)
	listMu.Lock()
	defer listMu.Unlock()
	if qPause == "" || len(qRun) > 0 {
		delete(listJobs, j.ID)
		return "Bấm Tạm dừng, đợi máy dừng hẳn rồi mới in lại tem cuối được"
	}
	qWait = slices.DeleteFunc(qWait, func(x *printJob) bool {
		if x.back {
			delete(listJobs, x.ID)
		}
		return x.back
	})
	j.state = jobWait
	qWait = slices.Insert(qWait, 0, j)
	return ""
}

// backIdle: máy rảnh, in lại mấy tem cuối (2.132.0). codes = các mã người ở trạm đã xem và đồng ý; có tem mới ra xen vào
// thì không còn là «mấy tem cuối» nữa, để họ xem lại cho chắc.
func backIdle(cfg Config, codes []string, now time.Time) string {
	if n := len(codes); n > inproto.BackMax || !slices.Equal(codes, pastLast(n, now)) {
		return "Vừa có tem mới ra, xem lại rồi bấm lần nữa"
	}
	j := &printJob{L: listText{Codes: codes}, Name: stationWho, cfg: cfg, to: chatTarget{chat: cfg.TelegramPersonal}, codes: codes, again: true, quiet: true, back: true}
	listPut(j, now)
	return qSubmit(j, true, now)
}

// ---- tem ngăn

func splitCommand(cfg Config, args []string) string {
	return switchCommand(cfg, args, "ngan", func(c *Config, on bool) { c.NoSplitTag = !on }, func(c Config) string {
		if c.NoSplitTag {
			return splitTagNo
		}
		return splitTagOn
	})
}

// splitWanted: thuần — lượt này có in tem ngăn không: chỉ đầu xấp, không in lại lúc chạy tiếp.
func splitWanted(cfg Config, j *printJob, n int) bool {
	return !cfg.NoSplitTag && n >= sheetFrom && j.base == 0 && !j.tagged && !j.quiet
}

// splitBody: hình tem ngăn: sọc đen tràn 2 mép để nhìn cạnh xấp cũng thấy.
func splitBody(name string, codes []string, now time.Time) string {
	const k, w = "#000", "#fff"
	return `<defs><pattern id="h" width="44" height="44" patternUnits="userSpaceOnUse" patternTransform="rotate(35)"><rect width="23" height="44"/></pattern></defs>` +
		`<rect x="0" y="0" width="640" height="58" fill="url(#h)"/><rect x="0" y="582" width="640" height="58" fill="url(#h)"/>` +
		nhanText(320, 116, 38, 600, "middle", k, "XẤP TEM CỦA") + nhanBig(24, 134, 592, 220, k, strings.ToUpper(name)) +
		`<rect x="24" y="378" width="592" height="104" rx="18"/>` + nhanText(320, 448, 60, 560, "middle", w, fmt.Sprintf("%d TEM · %s", len(codes), now.Format("15:04 02/01"))) +
		nhanText(320, 544, 34, 600, "middle", k, codes[0]+" → "+codes[len(codes)-1])
}

var splitDraw = func(name string, codes []string, now time.Time) ([]byte, error) { // test thay được
	intemMu.Lock()
	defer intemMu.Unlock()
	return nhanShoot(nhanPage(splitBody(name, codes, now)))
}

// splitPrint: in tem ngăn. Không in được thì thôi: máy in có chuyện thì tem đầu tiên sẽ báo.
func splitPrint(cfg Config, name string, codes []string, now time.Time) {
	img, err := splitDraw(name, codes, now)
	if err != nil {
		logf("[in] Vẽ tem ngăn: %v", err)
		return
	}
	if done, msg := nhanPrint(cfg, "ngăn xấp của "+name, img, 1); done == 0 {
		logf("[in] Tem ngăn: %s", msg)
	}
}
