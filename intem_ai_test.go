package main

import (
	"strings"
	"testing"
	"time"

	"ghn-tele/inproto"
)

func TestWhoText(t *testing.T) {
	now := time.Date(2026, 1, 2, 10, 0, 0, 0, time.Local)
	at := func(m int) time.Time { return now.Add(time.Duration(m) * time.Minute) }
	l := []soInLine{{At: at(1), Code: "GRLTST01", Who: "Nam"}, {At: at(1), Code: "GRLTST01", Who: "Nam"}, // 1 lần, 2 tờ
		{At: at(2), Code: "GRLTST02", Who: "Nam"}, {At: at(3), Code: "GRLTST01", Who: "Tí<"}, {At: at(4), Code: "GRLTST03", Fail: true, Who: "Nam"}, {At: at(5), Code: "GRLTST04"}}
	s := htmlToPlain(whoText(l, now, true))
	for _, w := range []string{"Nam: 2 lần in, 3 tờ", "Tí<: 1 lần in", "không rõ: 1", "GRLTST01 2 lần: Nam 10:01, Tí< 10:03"} {
		if !strings.Contains(s, w) {
			t.Errorf("thiếu %q: %s", w, s)
		}
	}
	if strings.Contains(s, "GRLTST03") {
		t.Error("tem hỏng không tính")
	}
	if s := whoText(l, now.AddDate(0, 0, 1), false); !strings.Contains(s, "chưa ai in") {
		t.Error(s)
	}
	var many []soInLine // ngày rất bận: vẫn lọt 1 tin Telegram
	for p := 0; p < 30; p++ {
		for i := 0; i < 40; i++ {
			many = append(many, soInLine{At: at(p*40 + i), Code: codesN(40)[i], Who: "người số " + string(rune('A'+p))})
		}
	}
	many = soInDay(many, now)
	if s := []rune(plain(whoText(many, now, true))); len(s) > 4000 {
		t.Error("dài quá:", len(s))
	}
}

func TestWhoRecordedAndRights(t *testing.T) {
	r := newListRig(t)
	listOpen(r.cfg, as("Nam", "2"), listText{Codes: []string{"GRLTST01"}}, true, false, time.Now())
	listWG.Wait()
	owner := ownerAt("42")
	if s := intemReply(r.cfg, owner, []string{"ai"}, time.Now()); !strings.Contains(s, "<b>Nam</b>: 1 lần") {
		t.Error(s)
	}
	if s := intemReply(r.cfg, owner, []string{"ai", "grltst01"}, time.Now()); !strings.Contains(s, "đã in 1 lần: Nam") {
		t.Error(s)
	}
	if s := intemReply(r.cfg, owner, []string{"ai", "xyz"}, time.Now()); s != whoUsage {
		t.Error(s)
	}
	if s := intemReply(r.cfg, teamWho(), []string{"ai"}, time.Now()); strings.Contains(s, "Nam") || s == "" {
		t.Error("anh em không xem được:", s)
	}
	if s := whoCommand(nil, false, time.Now()); strings.Contains(s, "Nam") {
		t.Error("không hiện trong nhóm")
	}
}

// Danh sách điện thoại tự in: đợi đủ, bỏ mã đã in, vẫn chỉ 1 tin trong chat riêng.
func TestPhoneAuto(t *testing.T) {
	r := newListRig(t)
	if s := phoneAutoCommand(r.cfg, []string{"bật"}); !strings.Contains(s, "tự in") || !loadCfg().PhoneAuto {
		t.Fatal(s)
	}
	r.cfg = loadCfg()
	now := time.Now()
	soInAdd([]soInLine{{At: now, Code: "GRLTST02"}}, now)
	phoneListOpen(r.cfg, phoneNote(1, true, 0, "GRLTST01", "GRLTST02"), now)
	listWG.Wait()
	if r.got() != "" {
		t.Error("app còn gửi thì chưa in")
	}
	phoneListOpen(r.cfg, phoneNote(1, false, 1, "GRLTST03"), now.Add(time.Minute))
	listWG.Wait()
	if r.got() != "GRLTST01 GRLTST03" {
		t.Error(r.got())
	}
	s := r.log()
	if strings.Contains(s, `"chat_id":"-100"`) || !strings.Contains(lastText(s), "1 mã hôm nay đã in rồi") || !strings.Contains(lastText(s), "không đọc được mã") {
		t.Error(lastText(s))
	}
	phoneListOpen(r.cfg, phoneNote(2, false, 0, "GRLTST01"), now.Add(2*time.Minute)) // in rồi: chờ bấm
	listWG.Wait()
	if r.got() != "GRLTST01 GRLTST03" || !strings.Contains(lastText(r.log()), "In lại") {
		t.Error(r.got())
	}
	r.left = 1 // thiếu giấy: hỏi
	phoneListOpen(r.cfg, phoneNote(3, false, 0, "GRLTST07", "GRLTST08"), now.Add(3*time.Minute))
	listWG.Wait()
	if r.got() != "GRLTST01 GRLTST03" || !strings.Contains(lastText(r.log()), "không đủ") {
		t.Error("thiếu giấy phải hỏi:", r.got())
	}
	r.press(r.lastKey(listGo), "42", "42")
	listWG.Wait()
	if r.got() != "GRLTST01 GRLTST03 GRLTST07 GRLTST08" {
		t.Error(r.got())
	}
}

func TestTuneNoCut(t *testing.T) {
	x := inproto.Tune{}
	for i := 0; i < 4; i++ {
		x, _ = inproto.TuneApply(x, "phai")
	}
	if x.DX != 40 || x.Zoom != 90 || inproto.TuneCut(x) != "" {
		t.Error(x, inproto.TuneCut(x))
	}
	for i := 0; i < 4; i++ {
		x, _ = inproto.TuneApply(x, "trai")
	}
	if x.DX != 0 || x.Zoom != 100 {
		t.Error("về giữa thì to lại:", x)
	}
	x = inproto.Tune{Zoom: 80} // tự thu nhỏ: dịch không làm to ra
	if x, _ = inproto.TuneApply(x, "len"); x.Zoom != 80 {
		t.Error(x)
	}
	if s := tuneText(inproto.Tune{DX: 40, DY: -20, Zoom: 100}); !strings.Contains(s, "4 mm mép phải, 2 mm mép trên") {
		t.Error(s) // cài đặt lưu từ bản cũ
	}
	if x, _ = inproto.TuneApply(inproto.Tune{DX: 40, Zoom: 100}, "phai"); x.Zoom != 87 {
		t.Error("cài đặt cũ đang mất mép: bấm dịch là tự vừa", x)
	}
	for i := 0; i < 20; i++ {
		x, _ = inproto.TuneApply(x, "xuong")
	}
	if x.DY != inproto.TuneMove || inproto.TuneCut(x) != "" || x.Zoom < inproto.TuneZoomMin {
		t.Error("dịch hết cỡ:", x)
	}
}
