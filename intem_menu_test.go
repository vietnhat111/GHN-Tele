package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"ghn-tele/inproto"
)

func (r *listRig) menu(data, from, chat string) (toast string) {
	menuCallback(r.cfg, &tgCallback{From: user(from), Data: data, Message: &tgIncoming{MessageID: 77, Chat: tgChat{ID: json.RawMessage(chat)}}},
		func(s string) { toast = s }, time.Now())
	menuWG.Wait()
	listWG.Wait()
	return
}

func (r *listRig) wait(s string) string { listWG.Wait(); return s }

func teamWho() intemWho {
	return intemWho{chat: chatTarget{chat: "-100", thread: 7}, inTeam: true, name: "Nam"}
}

// Mọi nút trên các màn đều phải bấm được, và màn của nhóm không có nút cài đặt.
func TestMenuScreens(t *testing.T) {
	for _, scr := range []string{scrTeam, scrOwner, scrPrint, scrFix} {
		_, rows, ok := menuScreen(scr)
		if !ok || len(rows) == 0 {
			t.Fatal(scr)
		}
		for _, d := range keyData(kb(rows...)) {
			id := strings.TrimPrefix(d, menuPrefix)
			a, act := menuActs[id]
			if _, _, page := menuScreen(id); !act && !page && id != scrSet {
				t.Errorf("%s: nút %q không làm gì", scr, d)
			}
			if act && scr == scrTeam && (a.Owner || intemOwnerOnly(strings.Fields(a.Args))) {
				t.Errorf("nhóm thấy nút của chủ app: %q", d)
			}
			if act && !a.Owner && intemOwnerOnly(strings.Fields(a.Args)) {
				t.Errorf("%q phải ghi là của chủ app", d)
			}
		}
	}
	if d := keyData(menuFollow(Config{PrintGroup: true}, "nhom")); d[0] != "inm:nhomtat" {
		t.Error(d)
	}
	if d := keyData(menuFollow(Config{NoStationWatch: true}, "nhactat")); d[0] != "inm:nhacbat" {
		t.Error(d)
	}
}

func TestMenuOpenAndRights(t *testing.T) {
	r := newListRig(t)
	if s := r.wait(intemReply(r.cfg, teamWho(), nil, time.Now())); s != "" || !strings.Contains(r.log(), "inm:tiep") || strings.Contains(r.log(), "inm:@") {
		t.Error("nhóm:", s, r.log())
	}
	if s := intemReply(r.cfg, ownerAt("42"), nil, time.Now()); s != "" || !strings.Contains(r.log(), "inm:@dat") {
		t.Error("chat riêng:", s)
	}
	if m := r.menu("inm:so", "99", "-200"); !strings.Contains(m, "Chưa được mở quyền") {
		t.Error("chat lạ:", m)
	}
	for _, d := range []string{"inm:nhomtat", "inm:khoa", "inm:@dat", "inm:cuonmoi"} { // cả chủ app cũng không đổi cài đặt ở nhóm
		for _, who := range []string{"99", "42"} {
			if m := r.menu(d, who, "-100"); !strings.Contains(m, "chỉ chủ app") {
				t.Errorf("%s bấm %s trong nhóm: %q", who, d, m)
			}
		}
	}
	if r.menu("inm:so", "99", "-100"); !strings.Contains(r.log(), "Sổ in") {
		t.Error("nhóm xem sổ in")
	}
	r.menu("inm:nhomtat", "42", "42")
	if loadCfg().PrintGroup || !strings.Contains(r.log(), "inm:nhombat") {
		t.Error("tắt quyền nhóm, kèm nút bật lại")
	}
	if m := r.menu("inm:la", "42", "42"); !strings.Contains(m, "cũ rồi") {
		t.Error(m)
	}
}

// Nhóm in lẻ: ra giấy ngay, không ảnh; in rồi thì hỏi; nút in thêm bấm dồn chỉ ra 1 tờ.
func TestTeamPrintOne(t *testing.T) {
	r := newListRig(t)
	now := time.Now()
	if s := r.wait(intemReply(r.cfg, teamWho(), []string{"GRLTST01"}, now)); s != "" || r.got() != "GRLTST01" {
		t.Fatal(s, r.got())
	}
	if s := r.log(); strings.Contains(s, "Photo") || strings.Contains(s, "MediaGroup") || !strings.Contains(s, "inm:them:GRLTST01") {
		t.Error(s)
	}
	r.wait(intemReply(r.cfg, teamWho(), []string{"GRLTST01"}, now)) // gửi lại
	if r.got() != "GRLTST01" || !strings.Contains(r.log(), "🖨 In lại") {
		t.Error("in rồi phải hỏi:", r.got())
	}
	r.menu("inm:them:GRLTST01", "99", "-100")
	if m := r.menu("inm:them:GRLTST01", "99", "-100"); r.got() != "GRLTST01 GRLTST01" || !strings.Contains(m, "đang làm") {
		t.Error("in thêm:", r.got(), m)
	}
	// liền tay lệnh khác: không bắt chờ
	if r.wait(intemReply(r.cfg, teamWho(), []string{"GRLTST02", "GRLBAD03", "GRLTST04"}, now)); !strings.HasSuffix(r.got(), "GRLTST02 GRLTST04") || !strings.Contains(r.log(), "GRLBAD03") {
		t.Error(r.got(), r.log())
	}
	// câu nói thường: hỏi trước
	who := teamWho()
	who.ask = true
	n := len(r.got())
	r.wait(intemReply(r.cfg, who, []string{"GRLTST05"}, now))
	if len(r.got()) != n {
		t.Error("câu nói thường không được tự in")
	}
	r.press(r.lastKey(listGo), "99", "-100")
	listWG.Wait()
	if !strings.HasSuffix(r.got(), "GRLTST05") || !strings.Contains(r.log(), "GRLTST05\\u003c/b\\u003e\\n✅ Đã in") {
		t.Error(r.got(), r.log())
	}
}

func TestTeamPrintTroubleThenResume(t *testing.T) {
	r := newListRig(t)
	r.hook = func(string) (inproto.Reply, error) { return inproto.Reply{Msg: "máy in hết giấy"}, nil }
	r.wait(intemReply(r.cfg, teamWho(), []string{"GRLTST01", "GRLTST02"}, time.Now()))
	if s := r.log(); r.got() != "" || !strings.Contains(s, "hết giấy") || !strings.Contains(s, ":chay") {
		t.Fatal(s)
	}
	r.hook = nil
	r.press(r.lastKey(listResume), "99", "-100")
	listWG.Wait()
	if r.got() != "GRLTST01 GRLTST02" {
		t.Error("in tiếp:", r.got())
	}
	listMu.Lock()
	listHits = []listHit{{time.Now(), listTeamHour}}
	listMu.Unlock()
	n := r.got()
	if s := r.wait(intemReply(r.cfg, teamWho(), []string{"GRLTST09"}, time.Now())); s != "" || r.got() != n || !strings.Contains(r.log(), "trong 1 giờ qua") {
		t.Error("hạn mức nhóm:", s)
	}
}

// Danh sách có dòng trùng và dòng sai: tin cuối cùng phải còn kể ra.
func TestListTellsSkipped(t *testing.T) {
	r := newListRig(t)
	who := teamWho()
	who.text = "/in GRLTST01\nGRLTSTAB\nGRLTSTAB\nSAIMA\nGRLBAD02"
	r.wait(intemReply(r.cfg, who, strings.Fields(who.text)[1:], time.Now()))
	r.press(r.lastKey(listGo), "99", "-100")
	listWG.Wait()
	s := r.log()
	s = s[strings.LastIndex(s, "sendMessage|"):]
	for _, w := range []string{"In còn thiếu", "2/3 đơn", "dòng trùng", "GRLTSTAB", "SAIMA", "GRLBAD02", "Đơn không tồn tại"} {
		if !strings.Contains(s, w) {
			t.Errorf("thiếu %q: %s", w, s)
		}
	}
}

func TestListBadGrouped(t *testing.T) {
	l := listBadText([]string{"A", "B", "C"}, []string{"x", "y", "x"})
	if len(l) != 2 || !strings.Contains(l[0], "2 mã") || !strings.Contains(l[1], "(y)") {
		t.Error(l)
	}
}
