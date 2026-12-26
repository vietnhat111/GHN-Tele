package main

import (
	"strings"
	"time"

	"ghn-tele/inproto"
	"ghn-tele/temcheck"
	"ghn-tele/winkit"
)

const statWait = 5 * time.Second

// check: xem từng chặng, tốt hết thì in thử 1 tem rồi theo nó tới máy in.
func check() {
	l, w, h, err := temcheck.Probe()
	if err != nil {
		warn("Không xem được máy in: " + err.Error())
		return
	}
	info, bot := askBot()
	steps := temcheck.Walk(l, w, h, bot, info)
	if !temcheck.Good(steps) {
		warn("Chưa in được, sửa chỗ HỎNG trước:\n\n" + walkText(steps))
		return
	}
	if !winkit.Box(title, walkText(steps)+"\n\nMọi chặng đều tốt. In thử 1 tem ra máy "+info.PC+"?", winkit.BoxAsk) {
		return
	}
	last, tem := temcheck.Follow(func() (s inproto.RawState, ok bool) {
		ok = ask(inproto.RawStat, statWait, &s)
		return s, ok
	}, temcheck.TestPage)
	steps = append(steps, last)
	if last.Fix != "" {
		warn(walkText(steps))
		return
	}
	note := ""
	if tem == 0 {
		note = "\n\nBot không đếm được số tem của driver này; in vẫn bình thường."
	}
	winkit.Box(title, walkText(steps)+"\n\nTem thử đã ra máy in. Nhìn tem: khung phải đủ 4 cạnh.\nTrong phần mềm bấm In (Ctrl+P), chọn «"+printerName+"»."+note, winkit.BoxInfo)
}

func walkText(l []temcheck.Step) string {
	var b strings.Builder
	for _, s := range l {
		if s.Fix == "" {
			b.WriteString("[Tốt]  " + s.Name + "\n")
		} else {
			b.WriteString("[HỎNG]  " + s.Name + ": " + s.Fix + "\n")
		}
	}
	return strings.TrimSpace(b.String())
}
