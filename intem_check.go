package main

// 🩺 /in kiemtra (2.101.0): đường in máy kho → bot → trạm in, xem và in thử từ điện thoại. Và nhận tệp lỗi của tiện ích
// cài máy in, chuyển vào chat riêng chủ app.

import (
	"encoding/json"
	"errors"
	"io"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"ghn-tele/inproto"
	"ghn-tele/temcheck"
)

const (
	checkBtn    = "ktin"
	reportMax   = 512 << 10
	reportEvery = 20 * time.Second
	reportWait  = 15 * time.Second
	reportName  = "loi-cai-may-in.txt"
)

var ( // test thay được
	temProbe = temcheck.Probe
	temPrint = temcheck.TestPage
	portOpen = func() bool {
		c, err := net.DialTimeout("tcp", rawAddr, 2*time.Second)
		if err == nil {
			c.Close()
		}
		return err == nil
	}
	checkBusy atomic.Bool // đang in thử
)

// checkSteps: các chặng, xem ngay trên máy kho.
func checkSteps(cfg Config) ([]temcheck.Step, error) {
	l, w, h, err := temProbe()
	if err != nil {
		return nil, err
	}
	steps := temcheck.Walk(l, w, h, true, rawInfo(cfg))
	if !portOpen() {
		steps[temcheck.StepBot].Fix = "Cổng nhận lệnh in chưa mở. Khởi động lại bot."
	}
	return steps, nil
}

func checkText(l []temcheck.Step) string {
	lines := []string{"🩺 <b>Đường in từ máy kho</b>"}
	for _, s := range l {
		if s.Fix == "" {
			lines = append(lines, "✅ "+esc(s.Name))
		} else {
			lines = append(lines, "❌ "+esc(s.Name)+": "+esc(s.Fix))
		}
	}
	return strings.Join(lines, "\n")
}

// checkCommand: /in kiemtra [thu]. Chat riêng thì kèm nút in thử (tự gửi, trả "").
func checkCommand(cfg Config, args []string, private bool) string {
	if len(args) > 0 && foldVi(args[0]) == "tra" { // «/in kiểm tra»
		args = args[1:]
	}
	if len(args) > 0 {
		if foldVi(args[0]) != "thu" {
			return "Cách dùng: /in kiemtra · /in kiemtra thu (in thử 1 tem)"
		}
		return checkPrint(cfg)
	}
	steps, err := checkSteps(cfg)
	if err != nil {
		return "⚠️ Không xem được máy in trên máy kho: " + esc(err.Error())
	}
	text := checkText(steps)
	if !temcheck.Good(steps) {
		return text
	}
	if !private {
		return text + "\nIn thử 1 tem: /in kiemtra thu"
	}
	rawTell(text, kb([]btn{{"🖨 In thử 1 tem", checkBtn}}))
	return ""
}

// checkPrint: in thử ở nền, kết quả nhắn vào chat riêng.
func checkPrint(cfg Config) string {
	if !checkBusy.CompareAndSwap(false, true) {
		return "⏳ Em đang in thử rồi, đợi kết quả chút nha."
	}
	rawTellWG.Add(1)
	safeGo("in thử từ máy kho", func() {
		defer rawTellWG.Done()
		defer checkBusy.Store(false)
		steps, err := checkSteps(cfg)
		if err != nil {
			rawTell("⚠️ Không xem được máy in trên máy kho: "+esc(err.Error()), nil)
			return
		}
		if !temcheck.Good(steps) {
			rawTell(checkText(steps), nil)
			return
		}
		last, tem := temcheck.Follow(func() (inproto.RawState, bool) { return rawQ.state(), true }, temPrint)
		text := checkText(append(steps, last))
		if last.Fix == "" {
			text += "\n\nTem thử đã ra máy in. Khung đủ 4 cạnh là đúng khổ."
			if tem == 0 {
				text += "\nEm không đếm được số tem của driver này, in vẫn bình thường."
			}
		}
		rawTell(text, nil)
	})
	return "🖨 Em đang in thử 1 tem, xong em nhắn vào chat riêng."
}

func checkCallback(cfg Config, cb *tgCallback, answer func(string)) {
	if !isOwner(cfg, cb.From) {
		answer("🔒 Chỉ chủ app bấm được.")
		return
	}
	answer(checkPrint(cfg))
}

// ---- tệp lỗi của tiện ích

var reportGate struct { // chương trình khác trên máy có gọi dồn dập cũng không làm ngập chat
	mu   sync.Mutex
	last time.Time
}

func reportPass(now time.Time) bool {
	reportGate.mu.Lock()
	defer reportGate.mu.Unlock()
	if d := now.Sub(reportGate.last); d >= 0 && d < reportEvery {
		return false
	}
	reportGate.last = now
	return true
}

// rawTakeReport: nhận lỗi, trả lời khi Telegram đã nhận.
func rawTakeReport(cfg Config, c net.Conn, now time.Time) {
	out := json.NewEncoder(c)
	if cfg.TelegramPersonal == "" || !reportPass(now) {
		_ = out.Encode(inproto.DrvHead{Msg: "chưa nhận được"})
		return
	}
	_ = c.SetDeadline(time.Now().Add(reportWait))
	if out.Encode(inproto.DrvHead{OK: true}) != nil {
		return
	}
	var r inproto.RawReport
	err := json.NewDecoder(io.LimitReader(c, reportMax)).Decode(&r)
	if err == nil && r.Err == "" {
		err = errors.New("thiếu câu lỗi")
	}
	if err == nil {
		err = tgSendDoc(cfg.TelegramToken, cfg.TelegramPersonal, reportName, []byte(reportText(r, now)), reportCaption(r))
	}
	if err != nil {
		logf("[in] Tệp lỗi cài máy in: %v", err)
	}
	_ = c.SetDeadline(time.Now().Add(reportWait))
	_ = out.Encode(inproto.DrvHead{OK: err == nil})
}

const reportCapMax = 300

func reportCaption(r inproto.RawReport) string {
	e := []rune(hideSecrets(r.Err))
	if len(e) > reportCapMax {
		e = append(e[:reportCapMax], '…')
	}
	return "❌ <b>Máy kho chưa cài được máy in tem</b>\n" + esc(string(e)) + "\nChi tiết trong tệp này."
}

func reportText(r inproto.RawReport, now time.Time) string {
	l := strings.Split("Lúc: "+now.Format("15:04:05 02/01/2006")+"\nTiện ích: "+r.Ver+"\nBot: "+version+"\nDriver: "+r.Driver+"\nLỗi: "+r.Err+"\n\n"+r.Log, "\n")
	for i := range l {
		l[i] = hideSecrets(l[i])
	}
	return "\ufeff" + strings.Join(l, "\n") // có dấu BOM để Notepad đọc đúng tiếng Việt
}
