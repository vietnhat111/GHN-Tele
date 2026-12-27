package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"ghn-tele/inproto"
)

func phoneNote(id int64, more bool, miss int, codes ...string) inproto.Notice {
	return inproto.Notice{Kind: inproto.NoticeList, Text: "May A", Batch: id, More: more, Miss: miss, Code: strings.Join(codes, " ")}
}

func lastText(s string) string {
	l := strings.Split(strings.TrimSpace(s), "\n")
	return l[len(l)-1]
}

// Danh sách dài dần trên 1 tin; chưa bấm thì chưa in; chốt rồi bấm mới in đủ.
func TestPhoneListGrows(t *testing.T) {
	r := newListRig(t)
	now := time.Now()
	phoneListOpen(r.cfg, phoneNote(1, true, 0, "GRLTST01", "GRLTST02"), now)
	if s := lastText(r.log()); !strings.HasPrefix(s, "sendMessage|") || !strings.Contains(s, `"chat_id":"42"`) || !strings.Contains(s, "Danh sách 2 tem") || !strings.Contains(s, "Đang nhận thêm") {
		t.Error(s)
	}
	phoneListOpen(r.cfg, phoneNote(1, true, 1, "GRLTST03"), now.Add(time.Second)) // vừa sửa xong: gộp, chưa sửa tin
	if s := lastText(r.log()); strings.Contains(s, "Danh sách 3 tem") {
		t.Error("sửa tin dồn dập quá")
	}
	phoneListOpen(r.cfg, phoneNote(1, true, 0, "GRLTST04"), now.Add(phoneCardEdit))
	if s := lastText(r.log()); !strings.HasPrefix(s, "editMessageText|") || !strings.Contains(s, "Danh sách 4 tem") {
		t.Error(s)
	}
	phoneListOpen(r.cfg, phoneNote(1, false, 0), now.Add(phoneCardEdit+time.Second))
	s := lastText(r.log())
	if strings.Contains(s, "Đang nhận thêm") || !strings.Contains(s, "1 tem\\u003c/b\\u003e trong app") || r.got() != "" {
		t.Error("chốt:", s, r.got())
	}
	if n := strings.Count(r.log(), "sendMessage|"); n != 1 {
		t.Errorf("phải chỉ có 1 tin, đang %d", n)
	}
	r.press(r.lastKey(listGo), "42", "42")
	listWG.Wait()
	if r.got() != "GRLTST01 GRLTST02 GRLTST03 GRLTST04" {
		t.Error(r.got())
	}
}

// Bấm in sớm khi app còn gửi: in phần đã có, phần sau sang tin mới, không mất mã nào.
func TestPhonePressEarly(t *testing.T) {
	r := newListRig(t)
	now := time.Now()
	phoneListOpen(r.cfg, phoneNote(2, true, 0, "GRLTST01", "GRLTST02"), now)
	r.press(r.lastKey(listGo), "42", "42")
	listWG.Wait()
	phoneListOpen(r.cfg, phoneNote(2, true, 0, "GRLTST03"), now.Add(time.Minute))
	phoneListOpen(r.cfg, phoneNote(2, false, 0), now.Add(2*time.Minute))
	r.press(r.lastKey(listGo), "42", "42")
	listWG.Wait()
	if r.got() != "GRLTST01 GRLTST02 GRLTST03" {
		t.Error(r.got())
	}
}

func TestPhoneOverflowAndNothing(t *testing.T) {
	r := newListRig(t)
	now := time.Now()
	phoneListOpen(r.cfg, phoneNote(3, false, 0, codesN(listMax+5)...), now)
	if s := r.log(); strings.Count(s, "sendMessage|") != 2 || !strings.Contains(s, fmt.Sprintf("Danh sách %d tem", listMax)) || !strings.Contains(s, "Danh sách 5 tem") {
		t.Error("quá listMax phải chia 2 tin")
	}
	phoneListOpen(r.cfg, phoneNote(4, true, 2), now)
	phoneListOpen(r.cfg, phoneNote(4, false, 0), now)
	if s := lastText(r.log()); !strings.Contains(s, "không đọc được mã nào") {
		t.Error(s)
	}
	if strings.Contains(r.log(), `"chat_id":"-100"`) {
		t.Error("không được gửi vào nhóm")
	}
}

// Nhận lại tin cũ không hiện lần 2.
func TestPhoneNoticeOnce(t *testing.T) {
	r := newListRig(t)
	old := stationCall
	defer func() { stationCall = old }()
	stationCall = func(a string, k inproto.Key, q inproto.Request, w time.Duration) (inproto.Reply, error) {
		if q.Op == inproto.OpWait {
			n := phoneNote(6, false, 0, "GRLTST01", "GRLTST02")
			n.ID = 9
			return inproto.Reply{OK: true, PC: "MAY2", Notices: []inproto.Notice{n}}, nil
		}
		return old(a, k, q, w)
	}
	stationListenOnce(loadCfg())
	stationListenOnce(loadCfg())
	if s := r.log(); strings.Count(s, "Nhận từ điện thoại") != 1 {
		t.Error(s)
	}
}

func TestPhonePaceText(t *testing.T) {
	if s := phonePaceText(inproto.Notice{Send: 40200, Idle: 85000}); !strings.Contains(s, "125 giây: truyền 40 giây, app nghỉ giữa các tem 85 giây") {
		t.Error(s)
	}
	if phonePaceText(inproto.Notice{Send: 40200, More: true}) != "" || phonePaceText(inproto.Notice{Send: 1200}) != "" {
		t.Error("chưa chốt hoặc nhanh sẵn thì khỏi kể")
	}
	r := newListRig(t)
	phoneListOpen(r.cfg, phoneNote(8, true, 0, "GRLTST01"), time.Now())
	n := phoneNote(8, false, 0)
	n.Send, n.Idle = 9000, 1000
	phoneListOpen(r.cfg, n, time.Now())
	if s := lastText(r.log()); !strings.Contains(s, "gửi mất 10 giây") {
		t.Error(s)
	}
}
