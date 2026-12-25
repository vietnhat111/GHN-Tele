package main

// ✅ Bàn giao xong: không gửi tin mới vào nhóm — sửa luôn tin "XE ĐÃ ĐẾN KHO" của chuyến đó
// (dòng 📋 trạng thái → "✅ Đã bàn giao xong 13:20 · 49 phút"); chủ app nhận thêm 1 dòng không chuông.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type doneHit struct {
	Code  string `json:"code"`
	At    int64  `json:"at"`   // ms lúc thấy xong
	Mins  int    `json:"mins"` // phút từ lúc đến kho (-1 = không rõ)
	Route string `json:"route,omitempty"`
	Stuck bool   `json:"stuck,omitempty"` // xe này đã bị báo ⏳ kẹt bàn giao
}

// stuckRef: khoá nhớ tin ⏳ kẹt bàn giao của 1 chuyến (riêng với tin 🟠 xe đến kho).
func stuckRef(code string) string { return "ket/" + code }

func newDoneHit(it Transport, k inKho) doneHit {
	mins := -1
	if k.DoneAt > 0 && k.ArrivedAt > 0 && k.DoneAt >= k.ArrivedAt {
		mins = int((k.DoneAt - k.ArrivedAt) / 60000)
	}
	r := ""
	if !blank(it.RouteScheduleName) {
		r = it.RouteScheduleName
	}
	return doneHit{Code: it.PartnerTransportationCode, At: k.DoneAt, Mins: mins, Route: r, Stuck: k.Stuck}
}

func doneLine(h doneHit) string {
	s := "✅ Đã bàn giao xong " + time.UnixMilli(h.At).Format("15:04")
	if h.Mins >= 0 {
		s += " · " + shortDur(h.Mins)
	}
	return s
}

// doneMsg: 1 dòng cho chủ app.
func doneMsg(list []doneHit) string {
	var l []string
	for _, h := range list {
		s := "✅ <b>" + esc(h.Code) + "</b>"
		if h.Route != "" {
			s = "✅ <b>" + esc(h.Route) + "</b> (" + esc(h.Code) + ")"
		}
		if h.Stuck {
			s += " hết kẹt:"
		}
		s += " bàn giao xong " + time.UnixMilli(h.At).Format("15:04")
		if h.Mins >= 0 {
			s += " · " + shortDur(h.Mins)
		}
		l = append(l, s)
	}
	return strings.Join(l, "\n")
}

// ---- nhớ tin "xe đã đến kho" đã gửi ----

type sentRef struct {
	Chat   string `json:"chat"`
	Thread int    `json:"thread,omitempty"`
	ID     int64  `json:"id"`
	Text   string `json:"text"`
	At     int64  `json:"at"`
}

const sentKeep = 47 * time.Hour // Telegram cho bot sửa tin trong 48 giờ

var (
	sentMu   sync.Mutex
	sentRefs map[string][]sentRef
)

func sentPath() string { return filepath.Join(exeDir, "tinden.json") }

func loadSentLocked() {
	if sentRefs != nil {
		return
	}
	sentRefs = map[string][]sentRef{}
	if b, err := os.ReadFile(sentPath()); err == nil {
		_ = json.Unmarshal(b, &sentRefs)
	}
}

func saveSentLocked(now time.Time) {
	for k, l := range sentRefs {
		var keep []sentRef
		for _, r := range l {
			if now.Sub(time.UnixMilli(r.At)) < sentKeep {
				keep = append(keep, r)
			}
		}
		if len(keep) == 0 {
			delete(sentRefs, k)
		} else {
			sentRefs[k] = keep
		}
	}
	b, _ := json.Marshal(sentRefs)
	_ = writeFileAtomic(sentPath(), b)
}

func rememberSent(code string, t chatTarget, id int64, text string, now time.Time) {
	sentMu.Lock()
	defer sentMu.Unlock()
	loadSentLocked()
	sentRefs[code] = append(sentRefs[code], sentRef{Chat: t.chat, Thread: t.thread, ID: id, Text: text, At: now.UnixMilli()})
	saveSentLocked(now)
}

func peekSent(code string) []sentRef {
	sentMu.Lock()
	defer sentMu.Unlock()
	loadSentLocked()
	return append([]sentRef(nil), sentRefs[code]...)
}

// dropSent: tin đã sửa xong (hoặc không sửa được nữa) → quên.
func dropSent(code string, r sentRef, now time.Time) {
	sentMu.Lock()
	defer sentMu.Unlock()
	loadSentLocked()
	var keep []sentRef
	for _, x := range sentRefs[code] {
		if x.Chat != r.Chat || x.ID != r.ID {
			keep = append(keep, x)
		}
	}
	sentRefs[code] = keep
	saveSentLocked(now)
}

// doneUnsent: các xe bàn giao xong mà bot không còn nhớ tin "xe đã đến kho" nào để sửa.
func doneUnsent(list []doneHit) []doneHit {
	sentMu.Lock()
	defer sentMu.Unlock()
	loadSentLocked()
	var out []doneHit
	for _, h := range list {
		if len(sentRefs[h.Code]) == 0 && !outQ.hasRef(h.Code) {
			out = append(out, h)
		}
	}
	return out
}

// withDone: thay dòng "📋 trạng thái" cuối tin bằng dòng ✅ (không có thì thêm vào cuối).
func withDone(text string, h doneHit) string {
	if i := strings.LastIndex(text, "\n📋 "); i >= 0 && !strings.Contains(text[i+1:], "\n") {
		text = text[:i]
	}
	return text + "\n" + doneLine(h)
}

var editDelay = 1100 * time.Millisecond

// editDone: sửa các tin xe đến kho của những chuyến vừa bàn giao xong. Mất mạng thì trả lại các xe chưa sửa để thử tiếp.
func editDone(c Config, list []doneHit) (left []doneHit, err error) {
	n := 0
	for i, h := range list {
		codes := []string{h.Code}
		if h.Stuck {
			codes = append(codes, stuckRef(h.Code)) // tin ⏳ kẹt cũng thêm dòng ✅
		}
		for _, code := range codes {
			for _, r := range peekSent(code) {
				if n > 0 {
					time.Sleep(editDelay)
				}
				n++
				p := map[string]interface{}{"chat_id": r.Chat, "message_id": r.ID, "text": withDone(r.Text, h),
					"parse_mode": "HTML", "disable_web_page_preview": true}
				err := tgCall(c.TelegramToken, "editMessageText", p)
				if err != nil && (!isPermanent(err) || badToken(err)) {
					return list[i:], err
				}
				dropSent(code, r, time.Now())
				if err != nil {
					logf("[telegram] Không sửa được tin xe %s (%s/%d): %v", h.Code, r.Chat, r.ID, err)
					continue
				}
				logf("[watch] Đã sửa tin xe %s → bàn giao xong", h.Code)
			}
		}
	}
	return nil, nil
}

// sentDupWindow: trong khoảng này đã gửi tin "xe đến kho" của 1 chuyến tới 1 nơi thì không gửi lại.
const sentDupWindow = revisitGap // lượt về thật của tuyến "Giao và lấy" luôn cách xa hơn

// sentRecently: đã có tin "xe đến kho" của chuyến code gửi tới chat trong sentDupWindow chưa.
func sentRecently(code, chat string, now time.Time) bool {
	sentMu.Lock()
	defer sentMu.Unlock()
	loadSentLocked()
	for _, r := range sentRefs[code] {
		if r.Chat == chat && now.Sub(time.UnixMilli(r.At)) < sentDupWindow {
			return true
		}
	}
	return false
}

// doneNotice: xe cần 1 dòng báo riêng khi bàn giao xong — không còn tin 🟠 để sửa, HOẶC đã từng bị báo ⏳ kẹt
// (tin kẹt có chuông, nên lúc hết kẹt cũng phải cho anh em thấy, không chỉ sửa tin cũ trong im lặng).
func doneNotice(list []doneHit) []doneHit {
	unsent := map[string]bool{}
	for _, h := range doneUnsent(list) {
		unsent[h.Code] = true
	}
	var out []doneHit
	for _, h := range list {
		if h.Stuck || unsent[h.Code] {
			out = append(out, h)
		}
	}
	return out
}
