package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"ghn-tele/inproto"
)

func TestListParse(t *testing.T) {
	for _, c := range []struct {
		text     string
		cmd, ok  bool
		codes    string
		dup, bad int
	}{
		{"GRLTST01\ngrltst02 \r\n\nGRLTST01", false, true, "GRLTST01 GRLTST02", 1, 0},
		{"GRLTST01,\nGRLTST02,", false, true, "GRLTST01 GRLTST02", 0, 0},
		{"/in\nGRLTST01\nGRLTST02\nxx", true, true, "GRLTST01 GRLTST02", 0, 1},
		{"/in@bot GRLTST01\nGRLTST02", true, true, "GRLTST01 GRLTST02", 0, 0},
		{"GRLTST01", false, false, "", 0, 0},
		{"0900000001\n0900000002", false, false, "", 0, 0},
		{"GRLTST01 giao chưa\nGRLTST02", false, false, "", 0, 0},
		{"anh em\nGRLTST01\nGRLTST02", false, false, "", 0, 0},
		{"/in chu\nGRLTST01\nGRLTST02", true, false, "", 0, 0},
		{"/in GRLTST01 GRLTST02", true, false, "", 0, 0},
	} {
		l, ok := listParse(c.text, c.cmd)
		if ok != c.ok || ok && (strings.Join(l.Codes, " ") != c.codes || l.Dup != c.dup || len(l.Bad) != c.bad) {
			t.Errorf("%q → %v %+v", c.text, ok, l)
		}
	}
}

func TestOwnerOnly(t *testing.T) {
	for in, want := range map[string]bool{"chinh": true, "khoa 1234": true, "driver": true, "cho": false, "cho bo": true,
		"kiemtra": false, "kiem tra": false, "kiemtra thu": true, "kiem tra thu": true, "cuon 500": false, "cuon tat": true, "so": false, "tiep": false, "GRLTST01": false} {
		if got := intemOwnerOnly(strings.Fields(in)); got != want {
			t.Errorf("%q = %v", in, got)
		}
	}
}

func TestListTexts(t *testing.T) {
	now := time.Now()
	log := []soInLine{{At: now, Code: "A"}, {At: now, Code: "B", Fail: true}, {At: now.AddDate(0, 0, -1), Code: "C"}}
	rest := listLeft([]string{"A", "B", "C"}, log, now)
	if strings.Join(rest, "") != "BC" {
		t.Error(rest)
	}
	j := &printJob{ID: "x", L: listText{Codes: []string{"A", "B", "C"}, Dup: 1, Bad: []string{"<b>"}}}
	j.setPrinted(log, now)
	if s := listCardText(j); !strings.Contains(s, "3 tem") || !strings.Contains(s, "&lt;b&gt;") || !strings.Contains(s, "1 mã hôm nay đã in") {
		t.Error(s)
	}
	if d := keyData(listCardKeys(j)); strings.Join(d, " ") != "ds:x:con ds:x:in ds:x:xem0 ds:x:bo" {
		t.Error(d)
	}
	if s := listDoneText(listResult{Total: 3, Done: 1, Rest: rest, Why: "hết giấy"}, "Nam"); !strings.Contains(s, "Tạm dừng") || !strings.Contains(s, "Còn 2 tem") {
		t.Error(s)
	}
}

// listRig: GHN giả (mã có chữ BAD thì lỗi), trạm in giả ghi lại thứ tự tem.
type listRig struct {
	mu       sync.Mutex
	printed  []string
	hook     func(code string) (inproto.Reply, error)
	hookNext func(code string) (inproto.Reply, error) // ưu tiên hơn hook, đổi được giữa chừng (giữ mu)
	left     int
	log      func() string
	cfg      Config
}

func (r *listRig) got() string { r.mu.Lock(); defer r.mu.Unlock(); return strings.Join(r.printed, " ") }

func newListRig(t *testing.T) *listRig {
	t.Cleanup(botTestDir(t))
	intemTestSetup(t)
	stationTestSetup(t)
	r := &listRig{left: 500, log: tgTap(t)}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if b, _ := io.ReadAll(q.Body); strings.Contains(string(b), "BAD") {
			_, _ = w.Write([]byte(`{"code":400,"message":"Đơn không tồn tại"}`))
			return
		}
		_, _ = w.Write([]byte(`{"code":0,"data":"https://online-gateway.ghn.vn/a5/public-api/print80x80?token=t","status":"OK"}`))
	}))
	t.Cleanup(srv.Close)
	intemBase = srv.URL
	oldD := splitDraw
	splitDraw = func(string, []string, time.Time) ([]byte, error) { return nil, errors.New("test không vẽ") }
	pastMu.Lock()
	pastList = nil
	pastMu.Unlock()
	t.Cleanup(func() { splitDraw = oldD })
	oldC, oldP := stationCall, stationPack
	stationPack = noPack
	stationCall = func(_ string, _ inproto.Key, q inproto.Request, _ time.Duration) (inproto.Reply, error) {
		switch q.Op {
		case inproto.OpRoll:
			return inproto.Reply{OK: true, Roll: &inproto.RollInfo{Size: 500, Left: r.left}}, nil
		case inproto.OpPrint:
			r.mu.Lock()
			next := r.hookNext
			r.mu.Unlock()
			if next != nil {
				if a, err := next(q.Label); err != nil || !a.OK {
					return a, err
				}
			} else if r.hook != nil {
				if a, err := r.hook(q.Label); err != nil || !a.OK {
					return a, err
				}
			}
			r.mu.Lock()
			r.printed = append(r.printed, q.Label)
			r.mu.Unlock()
		}
		return inproto.Reply{OK: true, Ver: "1.14.0", PC: "MAY2"}, nil
	}
	t.Cleanup(func() {
		longWG.Wait()
		photoWG.Wait()
		listWG.Wait()
		stationWG.Wait()
		stationCall, stationPack = oldC, oldP
		listMu.Lock()
		listJobs, listHits, qWait, qRun, qKept, qPause, qHeld, qHeldBy = map[string]*printJob{}, nil, nil, nil, nil, "", false, ""
		listMu.Unlock()
	})
	sealed, _ := sealSecret("ABCDEFGHJKLM")
	r.cfg = Config{TelegramToken: "T", TelegramPersonal: "42", TelegramChat: "-100", PrintGroup: true, Session: "S", LocationID: "1", StationKey: sealed, StationAddr: "10.0.0.7:" + inproto.Port}
	_ = saveCfg(r.cfg)
	return r
}

func (r *listRig) press(data, from, chat string) (toast string) {
	listCallback(r.cfg, &tgCallback{From: user(from), Data: data, Message: &tgIncoming{MessageID: 77, Chat: tgChat{ID: json.RawMessage(chat)}}},
		func(s string) { toast = s }, time.Now())
	return
}

func codesN(n int) (l []string) {
	for i := 0; i < n; i++ {
		l = append(l, fmt.Sprintf("GRLT%04d", i))
	}
	return
}

func (r *listRig) lastKey(act string) string {
	s := r.log()
	i := strings.LastIndex(s, ":"+act+`"`)
	if i < 0 {
		return ""
	}
	return s[strings.LastIndex(s[:i], listPrefix) : i+1+len(act)]
}

func TestListPrintDirect(t *testing.T) {
	r := newListRig(t)
	codes := codesN(107)
	member := intemWho{chat: chatTarget{chat: "-100", thread: 7}, inTeam: true, name: "Nam", text: "/in\n" + strings.Join(codes, "\n")}
	if s := intemReply(r.cfg, member, codes, time.Now()); s != "" {
		t.Fatal(s)
	}
	listWG.Wait()
	if r.got() != strings.Join(codes, " ") {
		t.Fatalf("phải đủ 107 tem đúng thứ tự: %s", r.got())
	}
	if s := r.log(); !strings.Contains(s, "In xong danh sách của Nam") || !strings.Contains(s, "107/107") || strings.Contains(s, "sendPhoto") {
		t.Error(s)
	}
	if !listIdle() || len(soInMissing(loadSoIn(), time.Now())) != 0 {
		t.Error("in xong phải nhả máy, sổ in không thiếu")
	}
	// gửi lại đúng danh sách đó: không tự in lần nữa, hỏi trước
	intemReply(r.cfg, member, codes, time.Now())
	if len(strings.Fields(r.got())) != 107 || !strings.Contains(r.log(), "In lại cả 107 tem") {
		t.Error("in trùng cả danh sách")
	}
}

func TestListPlainCard(t *testing.T) {
	r := newListRig(t)
	send := func(from, chat, text string) bool {
		m := &tgIncoming{MessageID: 9, From: user(from), Text: text, Chat: tgChat{ID: json.RawMessage(chat)}}
		return listPlain(r.cfg, m, time.Now())
	}
	if send("99", "-200", "GRLTST01\nGRLTST02") || send("99", "-100", "ok\nanh") {
		t.Error("chat lạ / tin thường không phải danh sách")
	}
	if !send("99", "-100", "GRLTST01\nGRLBAD02\nGRLTST03") {
		t.Fatal("danh sách trơn trong nhóm kho")
	}
	soon(t, "nút in", func() bool { return r.lastKey(listGo) != "" })
	if r.got() != "" {
		t.Error("chưa bấm thì chưa in")
	}
	key := r.lastKey(listGo)
	if m := r.press(key, "99", "-200"); !strings.Contains(m, "Chưa được mở quyền") {
		t.Error(m)
	}
	if m := r.press(key, "99", "-100"); m != "🖨 Em nhận rồi…" {
		t.Fatal(m)
	}
	listWG.Wait()
	if s := r.log(); r.got() != "GRLTST01 GRLTST03" || !strings.Contains(s, "GRLBAD02") || !strings.Contains(s, "2/3") {
		t.Error(r.got(), s)
	}
	r.cfg.PrintGroup = false
	if send("99", "-100", "GRLTST01\nGRLTST02") {
		t.Error("chưa mở cho nhóm thì im")
	}
}

func TestListPrinterTrouble(t *testing.T) {
	r := newListRig(t)
	codes := codesN(12)
	r.hook = func(c string) (inproto.Reply, error) {
		if c == codes[5] {
			return inproto.Reply{Msg: "máy in hết giấy"}, nil
		}
		return inproto.Reply{OK: true}, nil
	}
	who := ownerAt("42")
	who.text = "/in\n" + strings.Join(codes, "\n")
	intemReply(r.cfg, who, codes, time.Now())
	listWG.Wait()
	if s := r.log(); r.got() != strings.Join(codes[:5], " ") || !strings.Contains(s, "hết giấy") || !strings.Contains(s, "In tiếp 7 tem") {
		t.Fatal(r.got(), s)
	}
	r.hook = nil // thay giấy, bấm in tiếp
	if m := r.press(r.lastKey(listResume), "42", "42"); m != "🖨 Em in tiếp…" {
		t.Fatal(m)
	}
	listWG.Wait()
	if r.got() != strings.Join(codes, " ") {
		t.Error("in tiếp phải đủ, không trùng:", r.got())
	}
	// mất liên lạc giữa chừng: tem đó có thể đã ra → không tự in lại
	r.printed = nil
	r.hook = func(c string) (inproto.Reply, error) {
		if c == "GRLX0002" {
			return inproto.Reply{}, fmt.Errorf("mất mạng: %w", inproto.ErrUnsure)
		}
		return inproto.Reply{OK: true}, nil
	}
	l := []string{"GRLX0001", "GRLX0002", "GRLX0003"}
	if res := listRun(r.cfg, "Nam", l, func(int, string) {}, func(int) string { return "" }); res.Done != 1 || len(res.Unsure) != 1 || strings.Join(res.Rest, "") != "GRLX0003" {
		t.Errorf("%+v", res)
	}
}

func TestListStopAndLimits(t *testing.T) {
	r := newListRig(t)
	codes := codesN(30)
	in, hold := make(chan struct{}), make(chan struct{})
	var once sync.Once
	r.hook = func(c string) (inproto.Reply, error) {
		if c == codes[2] {
			once.Do(func() { close(in) })
			<-hold
		}
		return inproto.Reply{OK: true}, nil
	}
	who := ownerAt("42")
	if s := listOpen(r.cfg, who, listText{Codes: codes}, true, false, time.Now()); s != "" {
		t.Fatal(s)
	}
	<-in
	if listIdle() {
		t.Error("đang in thì chưa được cập nhật bot")
	}
	// danh sách thứ hai: tự xếp hàng, không phải bấm lại
	listOpen(r.cfg, who, listText{Codes: []string{"GRLY0001", "GRLY0002"}}, true, false, time.Now())
	if !strings.Contains(r.log(), "đứng thứ 2") {
		t.Error("phải báo chỗ đứng:", r.log())
	}
	if m := r.press(r.lastKey(listStop), "42", "42"); !strings.Contains(m, "dừng sau tem") {
		t.Error(m)
	}
	close(hold)
	listWG.Wait()
	if s := r.log(); r.got() != strings.Join(codes[:3], " ") || !strings.Contains(s, "In tiếp 27 tem") || !strings.Contains(s, "còn 1 lượt") {
		t.Fatal("tạm dừng là dừng cả máy, lượt sau không được chạy:", r.got(), s)
	}
	r.press(r.lastKey(listResume), "42", "42")
	listWG.Wait()
	if r.got() != strings.Join(codes, " ")+" GRLY0001 GRLY0002" {
		t.Fatal("chạy nốt lượt dở rồi mới tới lượt sau:", r.got())
	}

	if res := listRun(r.cfg, "Nam", []string{"BAD0001", "BAD0002", "BAD0003", "BAD0004", "BAD0005", "GRLZ0001"}, func(int, string) {}, func(int) string { return "" }); len(res.Rest) != 6 || len(res.Bad) != 0 || res.Why == "" {
		t.Errorf("hỏng liền 5 mã thì dừng: %+v", res)
	}
	r.left = 10
	if s := listOpen(r.cfg, who, listText{Codes: codesN(50)}, true, false, time.Now()); s != "" || !strings.Contains(r.log(), "không đủ cho 50 tem") {
		t.Error("thiếu giấy phải hỏi trước")
	}
	if s := listOpen(r.cfg, who, listText{Codes: codesN(listMax + 1)}, true, false, time.Now()); !strings.Contains(s, "tối đa") {
		t.Error(s)
	}
	now := time.Now()
	if m := listSpend(false, listTeamHour*3/4, now); m != "" {
		t.Error(m)
	}
	if m := listSpend(false, listTeamHour*3/4, now); !strings.Contains(m, "1 giờ qua") {
		t.Error("giới hạn nhóm:", m)
	}
	old := &printJob{codes: []string{"GRLTST01"}}
	listPut(old, now)
	if _, _, m := qAdd(old, true, now.Add(3*time.Hour)); m != listOld {
		t.Error(m)
	}
}

// 2.140.6: tin trơn nhiều mã, xuống dòng hay cách nhau (hay trộn) đều là danh sách; câu nói thường thì không.
func TestListParseSpaces(t *testing.T) {
	for text, want := range map[string]string{
		"GRLTST01\nGRLTST02\nGRLTST03 GRLTST04": "GRLTST01 GRLTST02 GRLTST03 GRLTST04", // đúng kiểu tin trong ảnh
		"GRLTST01 GRLTST02":                     "GRLTST01 GRLTST02",
		"GRLTST01, GRLTST02; GRLTST03.":         "GRLTST01 GRLTST02 GRLTST03",
		"grltst01  GRLTST02\tVNGH80000000001":   "GRLTST01 GRLTST02 VNGH80000000001",
		"GRLTST01 GRLTST01\nGRLTST02":           "GRLTST01 GRLTST02",
		"GRLTST01_1 GRLTST01_2 GRLTST02":        "GRLTST01 GRLTST02",
		"GRLTST01 GRLTST02 giao chưa em":        "",
		"GRLTST01 xe 75C00000 tới 17h20":        "",
		"GRLTST01 GRLTST0":                      "", // 1 mã thiếu ký tự: không chắc là danh sách
		"GRLTST01 AB12CD34":                     "", // dạng lạ chỉ nhận khi mỗi dòng 1 mã
		"GRLTST01\nAB12CD34":                    "GRLTST01 AB12CD34",
		"ok anh":                                "",
		"GRLTST01":                              "", // 1 mã: đường oneCode lo
	} {
		l, ok := listParse(text, false)
		if got := strings.Join(l.Codes, " "); ok != (want != "") || ok && got != want {
			t.Errorf("%q → %v %q", text, ok, got)
		}
	}
	if l, ok := listParse("GRLTST01 GRLTST01\nGRLTST02", false); !ok || l.Dup != 1 {
		t.Error("mã gửi trùng trên cùng dòng", l)
	}
	if _, ok := listParse("/in GRLTST01 GRLTST02\nGRLTST03", true); ok {
		t.Error("lệnh /in nhiều mã 1 dòng vẫn đi đường cũ")
	}
}
