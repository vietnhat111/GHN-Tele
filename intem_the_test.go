package main

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestPrintedLines(t *testing.T) {
	now := time.Date(2026, 1, 2, 15, 0, 0, 0, time.Local)
	at := func(h, m int) time.Time { return time.Date(2026, 1, 2, h, m, 0, 0, time.Local) }
	log := []soInLine{{At: now.AddDate(0, 0, -1), Code: "D", Who: "Cũ"}, {At: at(8, 15), Code: "A", Who: "Nam<"}, {At: at(8, 15), Code: "A", Who: "Nam<"}, // 2 tờ, 1 lần
		{At: at(9, 0), Code: "B", Who: "Nam"}, {At: at(14, 20), Code: "B", Who: "Tí"}, {At: at(9, 30), Code: "C", Fail: true}, {At: at(10, 0), Code: "E"}}
	l := printedOf([]string{"E", "D", "C", "B", "A"}, log, now)
	s := strings.Join(printedLines(l, false), "\n")
	if want := "♻️ 3 mã hôm nay đã in rồi:\n<code>E</code> · 10:00\n<code>B</code> · Tí 14:20, in 2 lần\n<code>A</code> · Nam&lt; 08:15"; s != want {
		t.Error(s)
	}
	for code, want := range map[string]string{"A": "♻️ Hôm nay Nam&lt; đã in lúc 08:15.", "B": "♻️ Hôm nay in 2 lần, gần nhất Tí lúc 14:20.", "E": "♻️ Hôm nay đã in rồi, lúc 10:00.", "D": ""} {
		if got := strings.Join(printedLines(printedOf([]string{code}, log, now), true), "|"); got != want {
			t.Errorf("%s: %q", code, got)
		}
	}
	var many []soInLine
	for _, c := range codesN(30) {
		many = append(many, soInLine{At: now, Code: c, Who: "Nam"})
	}
	if l := printedLines(printedOf(codesN(30), many, now), false); len(l) != printedShow+2 || !strings.Contains(l[len(l)-1], "20 mã nữa") {
		t.Error(l)
	}
}

// Mở, lật trang, thu gọn: sửa trên cùng 1 tin; đang mở vẫn bấm in được; đưa đi in rồi thì thôi.
func TestViewCard(t *testing.T) {
	r := newListRig(t)
	codes := codesN(107)
	soInAdd([]soInLine{{At: time.Now(), Code: codes[1], Who: "Nam"}}, time.Now())
	listOpen(r.cfg, as("Tí", "2"), listText{Codes: codes}, false, false, time.Now())
	sends := strings.Count(r.log(), "sendMessage|")
	id := strings.TrimSuffix(r.lastKey(listDrop), listDrop)
	see := func(act string) string {
		if m := r.press(id+act, "3", "-100"); m != "" {
			t.Error(act, m)
		}
		return lastText(r.log())
	}
	if s := see("xem0"); !strings.Contains(s, "1. \\u003ccode\\u003eGRLT0000") || !strings.Contains(s, "GRLT0001\\u003c/code\\u003e ♻️") || !strings.Contains(s, "50. ") || strings.Contains(s, "51. ") || !strings.Contains(s, "Trang 1/3") || !strings.Contains(s, "Thu gọn") {
		t.Error(s)
	}
	if s := see("xem2"); !strings.Contains(s, "107. ") || strings.Contains(s, "100. ") || !strings.Contains(s, id+"xem0") {
		t.Error("trang cuối, bấm tiếp thì về trang đầu:", s)
	}
	see("xem99") // số lạ không được sập
	if s := see("thu"); strings.Contains(s, "1. ") || !strings.Contains(s, "Xem mã") || !strings.Contains(s, "106 tem chưa in") {
		t.Error(s)
	}
	if n := strings.Count(r.log(), "sendMessage|"); n != sends {
		t.Error("không được gửi thêm tin")
	}
	see("xem0")
	if m := r.press(id+listRest, "3", "-100"); m != notYours {
		t.Error("người khác xem mã được chứ không in được:", m)
	}
	r.press(id+listRest, "42", "-100") // chủ app in giúp
	listWG.Wait()
	if n := len(strings.Fields(r.got())); n != 106 {
		t.Error(n)
	}
	if m := r.press(id+"xem0", "3", "-100"); m == "" {
		t.Error("in rồi thì thẻ cũ không đổi nữa")
	}
}

// Danh sách dài nhất, mã dài nhất, mở trang: vẫn lọt 1 tin Telegram.
func TestCardFitsTelegram(t *testing.T) {
	now := time.Now()
	j := &printJob{ID: "x", open: true, page: 5}
	var log []soInLine
	for i := 0; i < listMax; i++ {
		c := fmt.Sprintf("VNGH%011d", i)
		j.L.Codes = append(j.L.Codes, c)
		log = append(log, soInLine{At: now, Code: c, Who: "Tên gọi khá là dài"})
	}
	j.L.Bad = codesN(40)
	j.setPrinted(log, now)
	if n := len([]rune(plain(listCardText(j)))); n > 4000 {
		t.Error("dài quá:", n)
	}
	for _, d := range keyData(listCardKeys(j)) {
		if len(d) > 64 {
			t.Error(d)
		}
	}
}

// Gửi mã trong nhóm: In giấy, Xem tem, In thêm, Bỏ chỉ người gửi và chủ app bấm được. Chủ app in giúp thì vẫn là của người gửi.
func TestOnlySenderPresses(t *testing.T) {
	for _, presser := range []string{"1", "42"} {
		r := newListRig(t)
		sent := 0
		photoMu.Lock()
		photoLive = map[string]time.Time{} // ảnh ở vòng trước còn «trong nhóm»
		photoMu.Unlock()
		menuMu.Lock()
		menuBusy = map[string]time.Time{}
		menuMu.Unlock()
		tgSendPhotos = func(string, chatTarget, []temShot, string, map[string]interface{}) ([]int64, error) {
			sent++
			return []int64{501}, nil
		}
		listOpen(r.cfg, as("Nhật", "1"), listText{Codes: []string{"GRLTST01"}}, false, false, time.Now())
		see := codeData(photoAct, "GRLTST01", "1")
		if !strings.Contains(r.log(), see) {
			t.Fatal(r.log())
		}
		for what, m := range map[string]string{"xem": r.menu(see, "2", "-100"), "in": r.press(r.lastKey(listGo), "2", "-100")} {
			if m != notYours {
				t.Error(what, m)
			}
		}
		id := strings.TrimSuffix(r.lastKey(listGo), listGo)
		if m := r.press(id+listDrop, "2", "-100"); !strings.Contains(m, "của Nhật") {
			t.Error("bỏ:", m)
		}
		if r.got() != "" || sent != 0 {
			t.Fatal("người khác bấm mà vẫn chạy", r.got(), sent)
		}
		r.menu(see, presser, "-100")
		r.press(id+listGo, presser, "-100")
		listWG.Wait()
		more := codeData(menuMore, "GRLTST01", "1")
		if s := lastText(r.log()); r.got() != "GRLTST01" || sent != 1 || !strings.Contains(s, "cho Nhật") || !strings.Contains(s, more) {
			t.Fatal(presser, r.got(), sent, s)
		}
		if m := r.menu(more, "2", "-100"); m != notYours {
			t.Error("in thêm:", m)
		}
		if r.menu(more, "1", "-100"); r.got() != "GRLTST01 GRLTST01" {
			t.Error(r.got())
		}
		if m := r.menu(menuPrefix+photoAct+":GRLTST02", "2", "-100"); m == notYours {
			t.Error("nút từ bản cũ không ghi người gửi: vẫn bấm được")
		}
	}
}

func TestJustPrintedAndRedo(t *testing.T) {
	now := time.Date(2026, 12, 29, 17, 50, 0, 0, time.Local)
	at := func(m int) time.Time { return now.Add(-time.Duration(m) * time.Minute) }
	two := []printedCode{{Code: "A", Who: "Tí<", At: at(3)}, {Code: "B", Who: "Tí<", At: at(1)}}
	if s := justPrinted(two, 2, now); !strings.Contains(s, "Cả danh sách này <b>Tí&lt;</b> vừa in xong lúc <b>17:49</b>") {
		t.Error(s)
	}
	if s := justPrinted(two, 3, now); s != "" {
		t.Error("còn mã chưa in thì không nhắc:", s)
	}
	if s := justPrinted(two, 2, now.Add(justPrintedFor)); s != "" {
		t.Error("in lâu rồi thì thôi:", s)
	}
	two[1].Who = "Nam"
	if s := justPrinted(two, 2, now); strings.Contains(s, "Nam") || strings.Contains(s, "Tí") {
		t.Error("2 người in thì không kể tên:", s)
	}
	if s := justPrinted(two[:1], 1, now); !strings.HasPrefix(s, "⚠️ Mã này") {
		t.Error(s)
	}
	for want, r := range map[string]listResult{
		"♻️ <b>In lại xong danh sách của Tí</b>: 6/6": {Total: 6, Done: 6, Redo: 6},
		"✅ <b>In xong danh sách của Tí</b>: 6/6":      {Total: 6, Done: 6, Redo: 2},
		"⏸ <b>Tạm dừng danh sách của Tí</b>":          {Total: 6, Done: 1, Redo: 6, Why: "hết giấy"},
		"♻️ Đã in lại <b>GRLTST01</b> cho Tí":         {Total: 1, Done: 1, Redo: 1, One: "GRLTST01"},
		"✅ Đã in <b>GRLTST01</b> cho Tí":              {Total: 1, Done: 1, One: "GRLTST01"},
	} {
		s := listDoneText(r, "Tí")
		if !strings.HasPrefix(s, want) || strings.Contains(s, "Trong đó 2 mã là in lại") != (r.Redo == 2) {
			t.Errorf("%q", s)
		}
	}
}

// Gửi 2 lần: lần 2 chỉ nhắc; gõ «lai» thì in luôn và tin kết quả ghi rõ là in lại.
func TestListTwiceThenRedo(t *testing.T) {
	r := newListRig(t)
	codes := codesN(3)
	who := intemWho{chat: chatTarget{chat: "-100", thread: 7}, inTeam: true, name: "Nam"}
	send := func(args []string) {
		if s := intemReply(r.cfg, who, args, time.Now()); s != "" {
			t.Fatal(s)
		}
		listWG.Wait()
	}
	send(codes)
	send(codes)
	if s := r.log(); len(strings.Fields(r.got())) != 3 || !strings.Contains(s, "vừa in xong lúc") || !strings.Contains(s, "In lại cả 3 tem") || strings.Contains(s, "In lại xong") {
		t.Error("gửi lại thì nhắc chứ không in:", r.got())
	}
	send(append(append([]string{}, codes...), "lai"))
	if len(strings.Fields(r.got())) != 6 || !strings.Contains(r.log(), "In lại xong danh sách của Nam") {
		t.Error("gõ lai thì in luôn, ghi rõ là in lại:", r.got())
	}
}
