package main

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"ghn-tele/inproto"
)

func TestScanPrint(t *testing.T) {
	defer botTestDir(t)()
	hello, _, _, tele := rawTestSetup(t)
	cfg := rawTestCfg()
	_ = saveCfg(cfg)
	oldShot := scanShot
	defer func() { scanShot, scanHits = oldShot, nil }()
	var printed, said []string
	var notices []inproto.Notice
	stationCall = func(a string, k inproto.Key, q inproto.Request, d time.Duration) (inproto.Reply, error) {
		switch q.Op {
		case inproto.OpWait:
			return inproto.Reply{OK: true, PC: "MAY2", Notices: notices}, nil
		case inproto.OpPrint:
			printed = append(printed, q.Label)
			return inproto.Reply{OK: true}, nil
		case inproto.OpSay:
			said = append(said, q.Label+"|"+q.Text)
			return inproto.Reply{OK: true}, nil
		}
		return *hello, nil
	}
	scanShot = func(_ Config, code string) ([]byte, error) {
		if code == "GRLTST09" {
			return nil, errors.New("GHN không tạo được tem")
		}
		return []byte("png"), nil
	}
	now := time.Now()
	notices = []inproto.Notice{
		{ID: 1, At: now.Add(-time.Hour).Unix(), Kind: inproto.NoticeWant, Code: "GRLOLD01"}, // bot vừa bật lại: bỏ yêu cầu cũ
		{ID: 2, At: now.Unix(), Kind: inproto.NoticeWant, Code: "GRLTST01"},
		{ID: 3, At: now.Unix(), Kind: inproto.NoticeWant, Code: "GRLTST09"},
		{ID: 4, At: now.Unix(), Kind: inproto.NoticeDone, Text: "đã in xong 120 tem từ máy kho"},
	}
	stationListenOnce(loadCfg())
	botWG.Wait()
	stationListenOnce(loadCfg()) // trạm in đưa lại tin cũ: không in lần nữa
	botWG.Wait()
	if strings.Join(printed, ",") != "GRLTST01" || len(said) != 1 || !strings.Contains(said[0], "GRLTST09|GHN không tạo được tem") {
		t.Errorf("%v %v", printed, said)
	}
	if s := <-tele; !strings.Contains(s, "120 tem") || len(tele) != 0 {
		t.Error("chỉ nhắn tin in xong:", s)
	}
	if l := loadSoIn(); len(l) != 1 || l[0].Code != "GRLTST01" || l[0].Fail {
		t.Errorf("sổ in: %+v", l)
	}
	if s := scanCommand(loadCfg(), []string{"tắt"}); !strings.Contains(s, "đang tắt") || scanTry(loadCfg(), "GRLTST01", now) == "" {
		t.Error(s)
	}
	scanHits = make([]time.Time, scanHourMax)
	for i := range scanHits {
		scanHits[i] = now
	}
	if why := scanTry(cfg, "GRLTST01", now); !strings.Contains(why, "nhiều quá") {
		t.Error(why)
	}
}

func keepTestLabel(i int) string {
	return fmt.Sprintf("CLS\r\nTEXT 1,1,\"3\",0,1,1,\"T%03d\"\r\nPRINT 1,1\r\n", i)
}

func TestKeepRange(t *testing.T) {
	for in, want := range map[string][2]int{"57 80": {57, 80}, "57-80": {57, 80}, "57": {57, 57}, "57 - 80": {57, 80}} {
		if a, b, ok := keepRange(strings.Fields(in)); !ok || a != want[0] || b != want[1] {
			t.Error(in, a, b, ok)
		}
	}
	for _, in := range []string{"", "80 57", "0 5", "a b", "1 2 3"} {
		if _, _, ok := keepRange(strings.Fields(in)); ok {
			t.Error(in)
		}
	}
}

func TestKeepReprint(t *testing.T) {
	defer botTestDir(t)()
	_, got, _, _ := rawTestSetup(t)
	cfg := rawTestCfg()
	_ = saveCfg(cfg)
	rawKept = keptStore{}
	defer func() { rawKept = keptStore{} }()
	now := time.Now()
	run := func() {
		for rawStep(cfg, time.Now()) == 0 {
		}
	}
	job := func(data string, tem int) rawJob { j := rawTestJob(data, now); j.tem = tem; return j }
	if s := keepCommand(nil, now); !strings.Contains(s, "Chưa có danh sách") {
		t.Error(s)
	}
	// kiểu 1: cả danh sách trong 1 lệnh
	var b strings.Builder
	b.WriteString("SIZE 80 mm,80 mm\r\n")
	for i := 1; i <= 120; i++ {
		b.WriteString(keepTestLabel(i))
	}
	rawQ.push(job(b.String(), 120))
	run()
	if s := keepCommand([]string{"57", "80"}, time.Now()); !strings.Contains(s, "(24 tem)") {
		t.Fatal(s)
	}
	run()
	out := (*got)[len(*got)-1]
	if !strings.HasPrefix(out, "SIZE") || strings.Count(out, "PRINT") != 24 || !strings.Contains(out, "T057") || !strings.Contains(out, "T080") || strings.Contains(out, "T056") || strings.Contains(out, "T081") {
		t.Errorf("%q", out[:100])
	}
	// kiểu 2: mỗi tem 1 lệnh; in lại không tạo danh sách mới
	n := len(*got)
	for i := 1; i <= 30; i++ {
		rawQ.push(job("SIZE 80 mm,80 mm\r\n"+keepTestLabel(i), 1))
	}
	run()
	if s := keepCommand([]string{"5-7"}, time.Now()); !strings.Contains(s, "(3 tem)") {
		t.Fatal(s)
	}
	run()
	if l := (*got)[n+30:]; len(l) != 3 || !strings.Contains(l[0], "T005") || !strings.Contains(l[2], "T007") {
		t.Errorf("%d", len(l))
	}
	if len(rawKept.lists) != 2 {
		t.Errorf("%d danh sách", len(rawKept.lists))
	}
	// tem thứ 100: chỉ danh sách 120 tem có
	if s := keepCommand([]string{"100"}, time.Now()); !strings.Contains(s, "(1 tem)") {
		t.Error(s)
	}
	if s := keepCommand([]string{"500"}, time.Now()); !strings.Contains(s, "Không có danh sách nào đủ 500") {
		t.Error(s)
	}
	// hết hạn: xoá khỏi bộ nhớ
	if s := keepCommand([]string{"5"}, time.Now().Add(rawKeep+time.Minute)); !strings.Contains(s, "Không còn") || rawKept.lists != nil {
		t.Error(s)
	}
	// giới hạn bộ nhớ
	big := rawJob{gz: bytes.Repeat([]byte{1}, keepBytes/2), tem: 100}
	for i := 0; i < 4; i++ {
		rawKept.add(big, time.Now())
	}
	if rawKept.size() > keepBytes {
		t.Error("quá bộ nhớ")
	}
	rawKept.add(rawJob{gz: []byte("x")}, time.Now()) // không đếm được tem
	if l := rawKept.lists; l[len(l)-1].tem != 100 {
		t.Error("không cắt được thì không giữ")
	}
}
