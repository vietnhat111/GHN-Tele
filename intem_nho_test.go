package main

import (
	"os"
	"strings"
	"testing"
	"time"

	"ghn-tele/inproto"
)

// restart: bot tắt ngang rồi mở lại: trong bộ nhớ mất hết, chỉ còn tệp.
func (r *listRig) restart() {
	listMu.Lock()
	listJobs, qWait, qRun, qKept, qPause, qHeld, qHeldBy = map[string]*printJob{}, nil, nil, nil, "", false, ""
	listMu.Unlock()
	qLoad(r.cfg, time.Now())
	cardsLoad(r.cfg, time.Now())
	qAskKept(r.cfg)
}

// Tắt ngang giữa lúc in: chụp tệp ghi trên đĩa đúng lúc tem thứ 2 đang ở máy in, rồi mở lại từ tệp đó.
func TestQueueSurvivesRestart(t *testing.T) {
	r := newListRig(t)
	reached, free := r.holdAt("GRLA0002")
	defer free()
	listOpen(r.cfg, as("Nhật", "1"), listText{Codes: []string{"GRLA0001", "GRLA0002", "GRLA0003"}}, true, false, time.Now())
	<-reached
	listOpen(r.cfg, as("Nam", "2"), listText{Codes: []string{"GRLB0001"}}, true, false, time.Now())
	disk, err := os.ReadFile(keptPath())
	if err != nil {
		t.Fatal(err)
	}
	qClear()
	free()
	listWG.Wait()
	if fileExists(keptPath()) {
		t.Error("in xong thì không còn gì để nhớ")
	}
	_ = os.Remove(soInPath()) // như thể tắt trước khi máy in trả lời
	soInAdd([]soInLine{{At: time.Now(), Code: "GRLA0001"}}, time.Now())
	r.mu.Lock()
	r.printed = nil
	r.mu.Unlock()
	if err := os.WriteFile(keptPath(), disk, 0o600); err != nil {
		t.Fatal(err)
	}
	r.restart()
	s := lastText(r.log())
	for _, w := range []string{"còn \\u003cb\\u003e2 tem", "Nhật: 1 tem", "Nam: 1 tem", "GRLA0002\\u003c/code\\u003e đang in dở", "inm:them:GRLA0002", `"chat_id":"-100"`} {
		if !strings.Contains(s, w) {
			t.Errorf("thiếu %q: %s", w, s)
		}
	}
	if r.got() != "" || !listIdle() {
		t.Error("chưa bấm thì chưa in, và không cản cập nhật")
	}
	r.restart() // tắt thêm lần nữa trước khi có người bấm: vẫn còn
	if s := lastText(r.log()); !strings.Contains(s, "2 tem") || !strings.Contains(s, "GRLA0002") {
		t.Fatal("lần 2:", s)
	}
	if m := r.press(listPrefix+"0:"+listKeptGo, "3", "-100"); !strings.Contains(m, "in tiếp") {
		t.Error(m)
	}
	listWG.Wait()
	if r.got() != "GRLA0003 GRLB0001" {
		t.Error(r.got())
	}
	if !strings.Contains(r.log(), "kết quả ở tin dưới") {
		t.Error("tin hỏi phải đổi, tem in dở vẫn còn nút")
	}
	if m := r.press(listPrefix+"0:"+listKeptGo, "3", "-100"); m != listOld || fileExists(keptPath()) {
		t.Error("bấm lần 2:", m)
	}
}

func TestKeptOpen(t *testing.T) {
	now := time.Now()
	k := keptJob{Codes: []string{"B", "C"}, Live: "A", LiveAt: now.Add(-time.Minute), Queued: now.Add(-2 * time.Minute)}
	for name, c := range map[string]struct {
		log    []soInLine
		codes  string
		unsure string
	}{
		"không rõ":            {nil, "BC", "A"},
		"đã ra giấy":          {[]soInLine{{At: now, Code: "A"}}, "BC", ""},
		"chưa ra":             {[]soInLine{{At: now, Code: "A", Fail: true}}, "ABC", ""},
		"lần in trước đó":     {[]soInLine{{At: now.Add(-time.Hour), Code: "A"}}, "BC", "A"},
		"người khác in rồi B": {[]soInLine{{At: now, Code: "B"}}, "C", "A"},
	} {
		codes, unsure, ok := keptOpen(k, c.log, now)
		if !ok || strings.Join(codes, "") != c.codes || unsure != c.unsure {
			t.Error(name, codes, unsure, ok)
		}
	}
	k.Again = true
	if codes, _, _ := keptOpen(k, []soInLine{{At: now, Code: "B"}}, now); len(codes) != 2 {
		t.Error("đã đồng ý in lại thì giữ:", codes)
	}
	if _, _, ok := keptOpen(k, nil, now.Add(3*time.Hour)); ok {
		t.Error("quá 2 giờ thì bỏ")
	}
}

// Bỏ: anh em chỉ bỏ được lượt của mình, chủ app bỏ hết. Tệp hỏng không làm bot chết.
func TestKeptDropAndBroken(t *testing.T) {
	r := newListRig(t)
	now := time.Now()
	listMu.Lock()
	for i, n := range []string{"Nhật", "Nam"} {
		j := &printJob{Name: n, From: string(rune('1' + i)), codes: []string{"GRLTST0" + string(rune('1'+i))}, queued: now, to: chatTarget{chat: "-100"}}
		qKept = append(qKept, j)
	}
	listMu.Unlock()
	qSave()
	r.restart()
	drop := listPrefix + "0:" + listKeptDrop
	if m := r.press(drop, "9", "-100"); !strings.Contains(m, "người khác") {
		t.Error(m)
	}
	if m := r.press(drop, "2", "-100"); m != "Đã bỏ." || !strings.Contains(lastText(r.log()), "Nhật: 1 tem") || strings.Contains(lastText(r.log()), "Nam") {
		t.Error(m, lastText(r.log()))
	}
	if s := qText(); !strings.Contains(s, "1 lượt còn từ trước") {
		t.Error(s)
	}
	if m := r.press(drop, "42", "-100"); m != "Đã bỏ." || fileExists(keptPath()) {
		t.Error(m)
	}
	_ = os.WriteFile(keptPath(), []byte("{hỏng"), 0o600)
	r.restart()
	if r.got() != "" {
		t.Error(r.got())
	}
}

// Hết giấy rồi bot tắt: phần còn lại vẫn nhớ.
func TestKeptAfterPause(t *testing.T) {
	r := newListRig(t)
	r.hook = func(c string) (inproto.Reply, error) {
		if c == "GRLTST02" {
			return inproto.Reply{Msg: "máy in hết giấy"}, nil
		}
		return inproto.Reply{OK: true}, nil
	}
	listOpen(r.cfg, as("Nhật", "1"), listText{Codes: []string{"GRLTST01", "GRLTST02", "GRLTST03"}}, true, false, time.Now())
	listWG.Wait()
	r.hook = nil
	r.restart()
	if s := lastText(r.log()); !strings.Contains(s, "2 tem") || strings.Contains(s, "in dở") {
		t.Error(s)
	}
	r.press(listPrefix+"0:"+listKeptGo, "1", "-100")
	listWG.Wait()
	if r.got() != "GRLTST01 GRLTST02 GRLTST03" {
		t.Error(r.got())
	}
}

// Bấm Tạm dừng giữa danh sách, bot khởi động lại, sang chiều bấm In tiếp ở đúng tin cũ: in đủ, không trùng, rồi mới xoá tin mã.
func TestPauseSurvivesRestart(t *testing.T) {
	r := newListRig(t)
	reached, free := r.holdAt("GRLTST02")
	defer free()
	who := as("Nhật", "1")
	who.msgs = []int64{9}
	listOpen(r.cfg, who, listText{Codes: []string{"GRLTST01", "GRLTST02", "GRLTST03", "GRLTST04"}}, true, false, time.Now())
	<-reached
	if !strings.Contains(r.log(), "⏸ Tạm dừng") {
		t.Error("thiếu nút Tạm dừng")
	}
	r.press(r.lastKey(listStop), "2", "-100")
	free()
	listWG.Wait()
	key := r.lastKey(listResume)
	if s := lastText(r.log()); r.got() != "GRLTST01 GRLTST02" || !strings.Contains(s, "In tiếp 2 tem") || !strings.Contains(s, "Theo lệnh của") || !strings.Contains(qText(), "Nhật · 2 tem") {
		t.Fatal(r.got(), s, qText())
	}
	n := len(r.log())
	r.restart()
	r.restart()
	if r.log()[n:] != "" || !listIdle() {
		t.Error("đang tạm dừng thì không hỏi lại, không cản cập nhật:", r.log()[n:])
	}
	if m := r.press(key, "1", "-100"); !strings.Contains(m, "in tiếp") {
		t.Fatal(m)
	}
	listWG.Wait()
	if s := r.log(); r.got() != "GRLTST01 GRLTST02 GRLTST03 GRLTST04" || !strings.Contains(s, "deleteMessage|") {
		t.Error(r.got())
	}
	if fileExists(keptPath()) || qText() != "" {
		t.Error("in xong thì không còn gì để nhớ")
	}
	if m := r.press(key, "1", "-100"); m != "Không còn lượt nào đang chờ." {
		t.Error("nút cũ bấm lại:", m)
	}
}

func TestListExpired(t *testing.T) {
	day := func(d, h int) time.Time { return time.Date(2026, 1, d, h, 0, 0, 0, time.Local) }
	for _, c := range []struct {
		at, now time.Time
		long    bool
		want    bool
	}{{day(2, 8), day(2, 9), false, false}, {day(2, 8), day(2, 11), false, true}, {day(2, 8), day(2, 22), true, false},
		{day(2, 23), day(3, 0), true, false}, {day(2, 23), day(3, 3), true, true}} {
		if got := listExpired(c.at, c.long, c.now); got != c.want {
			t.Error(c, got)
		}
	}
}

// Lượt đang tạm dừng: ai cũng In tiếp được, nhưng chỉ người gửi và chủ app bỏ được; người khác In tiếp giúp thì lượt vẫn của người gửi.
func TestPausedDropRights(t *testing.T) {
	for _, dropper := range []string{"1", "42"} {
		r := newListRig(t)
		reached, free := r.holdAt("GRLTST01")
		listOpen(r.cfg, as("Nhật", "1"), listText{Codes: []string{"GRLTST01", "GRLTST02", "GRLTST03", "GRLTST04"}}, true, false, time.Now())
		<-reached
		r.press(r.lastKey(listStop), "2", "-100")
		free()
		listWG.Wait()
		if m := r.press(r.lastKey(listDrop), "2", "-100"); !strings.Contains(m, "của Nhật") {
			t.Error("người khác bỏ được:", m)
		}
		reached, free = r.holdAt("GRLTST02")
		if m := r.press(r.lastKey(listResume), "2", "-100"); !strings.Contains(m, "in tiếp") {
			t.Error("người khác phải in tiếp được:", m)
		}
		<-reached
		r.press(r.lastKey(listStop), "2", "-100")
		free()
		listWG.Wait()
		if m := r.press(r.lastKey(listDrop), "2", "-100"); !strings.Contains(m, "của Nhật") {
			t.Error("bấm in tiếp giúp không được thành chủ lượt:", m)
		}
		if m := r.press(r.lastKey(listDrop), dropper, "-100"); m != "Đã bỏ." || r.got() != "GRLTST01 GRLTST02" || fileExists(keptPath()) {
			t.Error(dropper, m, r.got())
		}
	}
}
