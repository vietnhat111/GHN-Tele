package main

import (
	"strings"
	"testing"
	"time"

	"ghn-tele/inproto"
)

func TestPhoneText(t *testing.T) {
	l := phoneText(inproto.Notice{Text: "May A", Code: strings.Join(codesN(listMax+2), " ") + " 123", Miss: 2})
	if len(l) != 2 || len(l[0].Codes) != listMax || len(l[1].Codes) != 2 || l[0].Miss != 0 || l[1].Miss != 2 || len(l[1].Bad) != 1 || l[1].Via != "May A" {
		t.Errorf("%d %+v", len(l), l[len(l)-1])
	}
}

// Điện thoại gửi danh sách: hiện nút trong nhóm, chưa in; bấm mới in; nhận lại tin cũ không hiện lần 2.
func TestPhoneListToQueue(t *testing.T) {
	r := newListRig(t)
	old := stationCall
	defer func() { stationCall = old }()
	stationCall = func(a string, k inproto.Key, q inproto.Request, w time.Duration) (inproto.Reply, error) {
		if q.Op == inproto.OpWait {
			return inproto.Reply{OK: true, PC: "MAY2", Notices: []inproto.Notice{{ID: 9, Kind: inproto.NoticeList, Text: "May A", Code: "GRLTST01 GRLTST02", Miss: 1}}}, nil
		}
		return old(a, k, q, w)
	}
	stationListenOnce(loadCfg())
	stationListenOnce(loadCfg())
	s := r.log()
	if strings.Count(s, "Nhận từ điện thoại") != 1 || !strings.Contains(s, `"chat_id":"-100"`) || !strings.Contains(s, "1 tem\\u003c/b\\u003e trong app") {
		t.Error(s)
	}
	if r.got() != "" {
		t.Error("chưa bấm thì chưa in")
	}
	r.press(r.lastKey(listGo), "99", "-100")
	listWG.Wait()
	if r.got() != "GRLTST01 GRLTST02" {
		t.Error(r.got())
	}
	cfg := loadCfg()
	cfg.PrintGroup = false
	phoneListOpen(cfg, inproto.Notice{Text: "May A", Code: "GRLTST05"}, time.Now())
	if s := r.log(); !strings.Contains(s[strings.LastIndex(s, "sendMessage|"):], `"chat_id":"42"`) {
		t.Error("nhóm chưa được mở quyền thì gửi chat riêng")
	}
}
