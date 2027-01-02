package main

import (
	"strings"
	"testing"
	"time"

	"ghn-tele/inproto"
)

func names(l []inproto.BoardJob) string {
	var s []string
	for _, j := range l {
		s = append(s, j.Name)
	}
	return strings.Join(s, ",")
}

// Dừng ở trạm in: cả máy dừng, người gửi thêm cũng phải đợi; tiếp tục thì chạy nốt đúng thứ tự.
func TestStationPause(t *testing.T) {
	r := newListRig(t)
	reached, free := r.holdAt("GRLA0002")
	defer free()
	if stationOrder(r.cfg, inproto.Cmd{Do: inproto.DoPause}, time.Now()); boardOf(time.Now()).Paused {
		t.Error("không có gì để in thì không dừng, khỏi kẹt người sau")
	}
	listOpen(r.cfg, as("Nhật", "1"), listText{Codes: []string{"GRLA0001", "GRLA0002", "GRLA0003", "GRLA0004"}}, true, false, time.Now())
	<-reached
	listOpen(r.cfg, as("Nam", "2"), listText{Codes: []string{"GRLB0001"}}, true, false, time.Now())
	if b := boardOf(time.Now()); b.Paused || b.Now == nil || b.Now.Name != "Nhật" || b.Now.Done != 1 || b.Now.Total != 4 || names(b.Wait) != "Nam" {
		t.Fatalf("%+v", b)
	}
	stationOrder(r.cfg, inproto.Cmd{Do: inproto.DoPause}, time.Now())
	free()
	listWG.Wait()
	b := boardOf(time.Now())
	if r.got() != "GRLA0001 GRLA0002" || !b.Paused || b.By != stationWho || b.Now.Name != "Nhật" || b.Now.Done != 2 || b.Now.Total != 4 || names(b.Wait) != "Nam" {
		t.Fatalf("%s %+v %+v", r.got(), b, b.Now)
	}
	listOpen(r.cfg, as("Tí", "3"), listText{Codes: []string{"GRLC0001"}}, true, false, time.Now())
	listWG.Wait()
	if r.got() != "GRLA0001 GRLA0002" || !strings.Contains(lastText(r.log()), "hàng in đang dừng") {
		t.Error("có người gửi thêm thì không được tự chạy lại:", r.got())
	}
	stationOrder(r.cfg, inproto.Cmd{Do: inproto.DoResume}, time.Now())
	listWG.Wait()
	if r.got() != "GRLA0001 GRLA0002 GRLA0003 GRLA0004 GRLB0001 GRLC0001" || !listIdle() || boardOf(time.Now()).Now != nil {
		t.Error(r.got())
	}
}

// Vừa bấm dừng đã bấm tiếp, tem đang in chưa xong: chạy luôn, không kẹt.
func TestPauseThenResumeQuick(t *testing.T) {
	r := newListRig(t)
	reached, free := r.holdAt("GRLA0001")
	defer free()
	listOpen(r.cfg, as("Nhật", "1"), listText{Codes: []string{"GRLA0001", "GRLA0002"}}, true, false, time.Now())
	<-reached
	stationOrder(r.cfg, inproto.Cmd{Do: inproto.DoPause}, time.Now())
	stationOrder(r.cfg, inproto.Cmd{Do: inproto.DoResume}, time.Now())
	free()
	listWG.Wait()
	if r.got() != "GRLA0001 GRLA0002" || !listIdle() {
		t.Error(r.got())
	}
}

func TestStationDrop(t *testing.T) {
	r := newListRig(t)
	reached, free := r.holdAt("GRLA0002")
	defer free()
	who := as("Nhật", "1")
	who.msgs = []int64{9}
	listOpen(r.cfg, who, listText{Codes: []string{"GRLA0001", "GRLA0002", "GRLA0003", "GRLA0004"}}, true, false, time.Now())
	<-reached
	listOpen(r.cfg, as("Nam", "2"), listText{Codes: []string{"GRLB0001"}}, true, false, time.Now())
	listOpen(r.cfg, as("Tí", "3"), listText{Codes: []string{"GRLC0001"}}, true, false, time.Now())
	b := boardOf(time.Now())
	stationOrder(r.cfg, inproto.Cmd{Do: inproto.DoDrop, ID: b.Wait[0].ID}, time.Now())
	stationOrder(r.cfg, inproto.Cmd{Do: inproto.DoDrop, ID: b.Now.ID}, time.Now())
	stationOrder(r.cfg, inproto.Cmd{Do: inproto.DoDrop, ID: "lạ"}, time.Now())
	soon(t, "báo Nam", func() bool { return strings.Contains(r.log(), "1 tem chưa in của Nam") })
	free()
	listWG.Wait()
	if s := r.log(); r.got() != "GRLA0001 GRLA0002 GRLC0001" || !strings.Contains(s, "Bỏ 2 tem chưa in") || strings.Contains(s, "deleteMessage|") || !listIdle() {
		t.Error(r.got(), s)
	}
}

// In lại từ trạm: ra 1 tem, không nhắn Telegram; không lấy được tem thì báo ở cửa sổ trạm.
func TestStationAgain(t *testing.T) {
	r := newListRig(t)
	for _, c := range []string{"GRLTST01", "GRLTST01", "GRLBAD02", "x;y"} {
		stationOrder(r.cfg, inproto.Cmd{Do: inproto.DoAgain, ID: c}, time.Now())
		listWG.Wait()
		if c == "GRLBAD02" && !strings.Contains(boardText, c) {
			t.Error("phải báo chưa in lại được:", boardText)
		}
	}
	if r.got() != "GRLTST01 GRLTST01" || strings.Contains(r.log(), "sendMessage|") || !strings.Contains(boardText, "mã đơn lạ") {
		t.Error(r.got(), r.log(), boardText)
	}
	if l := loadSoIn(); len(l) == 0 || l[0].Who != stationWho {
		t.Error("sổ in phải ghi in từ trạm", l)
	}
}

func TestBoardOnce(t *testing.T) {
	r := newListRig(t)
	old := stationCall
	defer func() { stationCall = old; boardVer.Store("") }()
	var got []*inproto.Board
	stationCall = func(a string, k inproto.Key, q inproto.Request, w time.Duration) (inproto.Reply, error) {
		if q.Op == inproto.OpBoard {
			got = append(got, q.Board)
			return inproto.Reply{OK: true}, nil
		}
		return old(a, k, q, w)
	}
	now := time.Now()
	boardVer.Store("1.18.2")
	if boardOnce(r.cfg, now); len(got) != 0 {
		t.Error("trạm bản cũ thì không gửi")
	}
	boardVer.Store(boardMinVer)
	boardOnce(r.cfg, now)
	boardOnce(r.cfg, now.Add(time.Second))
	if len(got) != 1 {
		t.Error("không có gì mới thì thôi", len(got))
	}
	boardOnce(r.cfg, now.Add(boardAlive))
	boardKick()
	boardOnce(r.cfg, now.Add(boardAlive))
	if len(got) != 3 {
		t.Error("báo còn sống + có người đang đợi:", len(got))
	}
}

func TestRawHeld(t *testing.T) {
	r := newListRig(t)
	old := rawQ
	rawQ = newRawQueue()
	defer func() { rawQ = old }()
	now := time.Now()
	rawQ.push(rawJob{gz: []byte("x"), size: 1, tem: 30, at: now})
	if !qHold("Nam") {
		t.Fatal("chỉ còn lệnh từ máy kho cũng dừng được")
	}
	if w := rawStep(r.cfg, now); w != rawHeldWait || rawQ.empty() {
		t.Error(w)
	}
	b := boardOf(now)
	if !b.Paused || b.Now == nil || b.Now.Name != rawName || b.Now.Total != 30 {
		t.Fatalf("%+v", b)
	}
	stationOrder(r.cfg, inproto.Cmd{Do: inproto.DoDrop, ID: b.Now.ID}, now)
	if !rawQ.empty() || boardOf(now).Paused {
		t.Error("xoá hết thì thôi dừng")
	}
}

// Lời hỏi tin mang về việc vừa bấm ở trạm: làm ngay, và biết bản trạm để gửi bảng.
func TestListenTakesOrders(t *testing.T) {
	r := newListRig(t)
	old := stationCall
	defer func() { stationCall = old; boardVer.Store("") }()
	stationCall = func(a string, k inproto.Key, q inproto.Request, w time.Duration) (inproto.Reply, error) {
		if q.Op == inproto.OpWait {
			return inproto.Reply{OK: true, Ver: boardMinVer, Cmds: []inproto.Cmd{{Do: inproto.DoAgain, ID: "GRLTST01"}}}, nil
		}
		return old(a, k, q, w)
	}
	stationListenOnce(loadCfg())
	listWG.Wait()
	if r.got() != "GRLTST01" || boardVer.Load() != boardMinVer {
		t.Error(r.got(), boardVer.Load())
	}
}

// Trạm đang tự dừng (chỉ có lệnh in thẳng): có người gửi danh sách thì đợi, bấm In tiếp ở Telegram mới chạy và trạm được báo.
func TestStationHeldAlone(t *testing.T) {
	r := newListRig(t)
	old := stationCall
	defer func() { stationCall = old }()
	from := qGoAt.Load()
	stationCall = func(a string, k inproto.Key, q inproto.Request, w time.Duration) (inproto.Reply, error) {
		held := qGoAt.Load() == from
		if held && q.Op == inproto.OpPrint {
			return inproto.Reply{Msg: "đang tạm dừng ở máy in", Held: true}, nil
		}
		p, err := old(a, k, q, w)
		p.Held = held
		return p, err
	}
	listOpen(r.cfg, as("Nhật", "1"), listText{Codes: []string{"GRLTST01", "GRLTST02"}}, true, false, time.Now())
	listWG.Wait()
	listOpen(r.cfg, as("Nam", "2"), listText{Codes: []string{"GRLTST03"}}, true, false, time.Now())
	listWG.Wait()
	if s := r.log(); r.got() != "" || strings.Count(s, "chưa in giấy được") != 2 {
		t.Error("đang dừng thì không thử in lại khi có người gửi thêm:", r.got(), strings.Count(s, "chưa in giấy được"), s)
	}
	r.press(r.lastKey(listResume), "2", "-100")
	listWG.Wait()
	if r.got() != "GRLTST01 GRLTST02 GRLTST03" {
		t.Error(r.got())
	}
}

// In trước ở trạm: đang chạy thì chen ngay sau tem đang in; đang dừng thì chạy lại là đi đầu. Bảng hiện đúng thứ tự sẽ in.
func TestStationFirst(t *testing.T) {
	for _, paused := range []bool{false, true} {
		r := newListRig(t)
		reached, free := r.holdAt("GRLA0001")
		listOpen(r.cfg, as("Nhật", "1"), listText{Codes: []string{"GRLA0001", "GRLA0002"}}, true, false, time.Now())
		<-reached
		listOpen(r.cfg, as("Nam", "2"), listText{Codes: []string{"GRLB0001"}}, true, false, time.Now())
		listOpen(r.cfg, as("Tí", "3"), listText{Codes: []string{"GRLC0001"}}, true, false, time.Now())
		ti := boardOf(time.Now()).Wait[1]
		if paused {
			stationOrder(r.cfg, inproto.Cmd{Do: inproto.DoPause}, time.Now())
			free()
			listWG.Wait()
		}
		stationOrder(r.cfg, inproto.Cmd{Do: inproto.DoFirst, ID: ti.ID}, time.Now())
		b := boardOf(time.Now())
		if got, want := b.Now.Name+"|"+names(b.Wait), map[bool]string{false: "Nhật|Tí,Nam", true: "Tí|Nhật,Nam"}[paused]; got != want {
			t.Error(got, "≠", want)
		}
		if paused {
			stationOrder(r.cfg, inproto.Cmd{Do: inproto.DoResume}, time.Now())
		}
		free()
		listWG.Wait()
		if r.got() != "GRLA0001 GRLC0001 GRLA0002 GRLB0001" {
			t.Error(paused, r.got())
		}
		if stationOrder(r.cfg, inproto.Cmd{Do: inproto.DoFirst, ID: ti.ID}, time.Now()); !strings.Contains(boardText, "không còn chờ") {
			t.Error(boardText)
		}
	}
}

// Chỉnh tem ở trạm in: lời hỏi tin mang cài đặt bot đang lưu sang, trạm gửi cài đặt mới về thì bot lưu; chữ lạ thì bỏ.
func TestListenTune(t *testing.T) {
	newListRig(t)
	if err := updateCfg(func(c *Config) { c.StationTune = inproto.Tune{Ink: 1} }); err != nil {
		t.Fatal(err)
	}
	old := stationCall
	defer func() { stationCall = old; boardVer.Store("") }()
	var asked inproto.Request
	reply := "0,20,2,95,1"
	stationCall = func(a string, k inproto.Key, q inproto.Request, w time.Duration) (inproto.Reply, error) {
		if q.Op == inproto.OpWait {
			asked = q
			return inproto.Reply{OK: true, Ver: boardMinVer, Cmds: []inproto.Cmd{{Do: inproto.DoTune, ID: reply}}}, nil
		}
		return old(a, k, q, w)
	}
	stationListenOnce(loadCfg())
	want := inproto.Tune{DY: 20, Ink: 2, Zoom: 95, Rot: 1}
	if !asked.Knob || asked.Tune != (inproto.Tune{Ink: 1, Zoom: 100}) || loadCfg().StationTune != want {
		t.Fatalf("hỏi %+v, lưu %+v", asked.Tune, loadCfg().StationTune)
	}
	reply = "phá,1,2"
	stationListenOnce(loadCfg())
	if asked.Tune != want || loadCfg().StationTune != want {
		t.Errorf("chữ lạ phải bỏ qua: hỏi %+v, lưu %+v", asked.Tune, loadCfg().StationTune)
	}
}
