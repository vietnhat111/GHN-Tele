package main

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"ghn-tele/inproto"
)

func boardView(paused bool) view {
	b := &inproto.Board{Now: &inproto.BoardJob{ID: "a", Name: "Nhật", Done: 420, Total: 1100}, Eta: 34, Paused: paused,
		Wait: []inproto.BoardJob{{ID: "b", Name: "Nam", Total: 12}, {ID: "raw:3", Name: "Máy kho"}}}
	if paused {
		b.By, b.Eta, b.Back = "Hùng", 0, 4
	}
	ev := []event{{noon, kGood, "Tem GRLTST02", "Đã in"}, {noon, kBad, "Tem GRLTST03", "Máy in hết giấy"}, {noon, kGood, "Đã ghép nối với bot", ""}, {noon, kGood, "Tem GRLTST01", "Đã in"}, {noon, kGood, "Tem GRLTST04", "Đã in"}, {noon, kGood, "Tem GRLTST05", "Đã in"}}
	return view{St: settings{Printer: "HPRT LPQ80", Paired: true, Opened: true, Day: dayOf(noon), Count: 452, Roll: roll{Size: 500, Used: 120}}, Today: dayOf(noon), Events: ev, Board: b, Linked: true}
}

func TestBoardView(t *testing.T) {
	for _, paused := range []bool{false, true} {
		v := boardView(paused)
		v.Scroll = v.clampScroll(99)
		for _, scroll := range []int{0, v.Scroll} {
			v.Scroll = scroll
			l := v.compose()
			seen := map[action]bool{}
			for _, s := range l {
				if s.R.X < 0 || s.R.W <= 0 || s.R.H <= 0 || s.R.X+s.R.W > viewW || s.R.Y+s.R.H > viewH {
					t.Errorf("ra ngoài: %+v", s)
				}
				if s.Type == shButton {
					if seen[s.Act] || hitShape(l, s.R.X+s.R.W/2, s.R.Y+s.R.H/2) != s {
						t.Errorf("nút trùng hay đè nhau: %+v", s)
					}
					seen[s.Act] = true
				}
			}
			first := 0
			for a := range seen {
				if a >= actFirst {
					first++
				}
			}
			if scroll == 0 && first != 1 { // Nam có, Máy kho không
				t.Error("nút In trước", seen)
			}
			if seen[actBack+1] != paused || seen[actBack+3] != paused || seen[actBack+5] {
				t.Error("chỉ hiện nút in lại khi dừng, và không quá số tem đã in", seen)
			}
			if !seen[actDrop] || seen[actPause] == paused || seen[actGo] != paused {
				t.Error("nút trên thẻ", seen)
			}
		}
		v.Scroll = 0
		s := texts(v.compose())
		for _, w := range []string{"Nhật", "420/1100 tem", "Còn 680 tem", "Đang chờ", "Nam", "12 tem", "Không rõ mấy tem", "Hôm nay 452 tem"} {
			if !strings.Contains(s, w) {
				t.Errorf("thiếu %q:\n%s", w, s)
			}
		}
		if strings.Contains(s, "khoảng 34 phút") == paused || strings.Contains(s, "Hùng bấm") != paused {
			t.Error(s)
		}
	}
	v := boardView(false)
	var again []string
	for i := range v.Events {
		if c := v.again(&v.Events[i]); c != "" {
			again = append(again, c)
		}
	}
	if strings.Join(again, " ") != "GRLTST02 GRLTST01 GRLTST04 GRLTST05" {
		t.Error("chỉ tem bot đã in mới có nút In lại:", again)
	}
	v.Board, v.Linked = nil, false
	if s := texts(v.compose()); strings.Contains(s, "In lại") || !strings.Contains(s, "Sẵn sàng in") {
		t.Error("mất bot thì về màn hình cũ", s)
	}
	if v = boardView(true); true {
		v.Trouble = "máy in hết giấy"
	}
	if k, h, _ := v.headline(); k != kBad || h != "Máy in hết giấy" {
		t.Error("lỗi máy in đứng trước", h)
	}
}

func TestDesk(t *testing.T) {
	var d desk
	c := inproto.Cmd{Do: inproto.DoPause}
	if !d.push(c, noon) || d.push(c, noon) {
		t.Error("bấm 2 lần liền chỉ tính 1")
	}
	if len(d.pop(noon.Add(orderLife+time.Second))) != 0 {
		t.Error("việc bấm lâu rồi không được tự chạy")
	}
	if !d.lost(noon.Add(orderLife+time.Second)) || d.lost(noon.Add(time.Hour)) {
		t.Error("báo bot chưa trả lời đúng 1 lần")
	}
	b := &inproto.Board{Say: "x", SayID: 5}
	if d.set(b, noon) != "x" || d.set(b, noon) != "" {
		t.Error("câu báo chỉ hiện 1 lần")
	}
	d.push(c, noon)
	if _, asking := d.get(noon); !asking {
		t.Error("phải thấy đang đợi")
	}
	if d.set(b, noon); len(d.pop(noon)) != 1 || len(d.pop(noon)) != 0 {
		t.Error("mỗi việc giao 1 lần")
	}
	if b, _ := d.get(noon.Add(boardLife + time.Second)); b != nil {
		t.Error("bot im lâu thì bỏ bảng cũ")
	}
}

// Bấm ở cửa sổ thì lời hỏi đang treo của bot được trả lời ngay.
func TestOrderOverHTTP(t *testing.T) {
	s := newStation(&fakeMachine{}, settings{Printer: "XP", Code: "ABCD-EFGH-JKLM", Paired: true}, func(kind, string, string) {})
	drawn := make(chan bool, 4)
	s.fresh = func() { drawn <- true }
	srv := httptest.NewServer(&s.srv)
	defer srv.Close()
	addr, k := strings.TrimPrefix(srv.URL, "http://"), inproto.NewKey("ABCD-EFGH-JKLM")
	if r, err := inproto.Call(addr, k, inproto.Request{Op: inproto.OpBoard, Board: boardView(false).Board}, 5*time.Second); err != nil || !r.OK || len(drawn) != 1 {
		t.Fatal(r, err)
	}
	got := make(chan inproto.Reply, 1)
	go func() {
		r, _ := inproto.Call(addr, k, inproto.Request{Op: inproto.OpWait}, 20*time.Second)
		got <- r
	}()
	time.Sleep(100 * time.Millisecond)
	start := time.Now()
	s.order(inproto.Cmd{Do: inproto.DoDrop, ID: "a"})
	r := <-got
	if len(r.Cmds) != 1 || r.Cmds[0] != (inproto.Cmd{Do: inproto.DoDrop, ID: "a"}) || time.Since(start) > 2*time.Second {
		t.Errorf("%+v %v", r, time.Since(start))
	}
}

// Máy rảnh: có nút in lại tem cuối, kèm đúng mã để hỏi lại; đang in, đang dừng, mất bot thì không.
func TestIdleBackRow(t *testing.T) {
	idle := func(codes ...string) view {
		v := boardView(false)
		v.Board = &inproto.Board{Last: codes}
		return v
	}
	btns := func(v view) map[action]shape {
		m := map[action]shape{}
		l := v.compose()
		for _, s := range l {
			if s.R.X < 0 || s.R.X+s.R.W > viewW || s.R.Y+s.R.H > viewH || s.R.H <= 0 {
				t.Errorf("ra ngoài: %+v", s)
			}
			if s.Type == shButton {
				if _, dup := m[s.Act]; dup || hitShape(l, s.R.X+s.R.W/2, s.R.Y+s.R.H/2) != s {
					t.Errorf("nút trùng hay đè nhau: %+v", s)
				}
				m[s.Act] = s
			}
		}
		return m
	}
	m := btns(idle("A", "B", "C", "D"))
	if s := m[actBack+3]; s.Arg != "B,C,D" || s.Name != "In lại 3 tem cuối?\n\nB\nC\nD" {
		t.Errorf("%+v", s)
	}
	if m[actBack+1].Arg != "D" || m[actBack+5].Act != 0 || m[actTest].Act == 0 {
		t.Error("đúng số tem đang có, vẫn còn nút In thử", m)
	}
	if btns(idle("A", "B", "C", "D", "E"))[actBack+5].Arg != "A,B,C,D,E" {
		t.Error("đủ 5 tem")
	}
	busy, held, lost := boardView(false), idle("A"), idle("A")
	busy.Board.Last = []string{"A"}
	held.Board.Paused = true
	lost.Linked = false
	for i, v := range []view{idle(), busy, held, lost} {
		if btns(v)[actBack+1].Act != 0 {
			t.Error("không được có nút", i)
		}
	}
	if s := merge(&inproto.Board{Last: []string{"A"}}, []spoolJob{{ID: 1, Doc: "x", Pages: 1}}, false, ""); s.Now == nil {
		t.Error("đang in thẳng từ máy này thì là bận")
	}
	for _, s := range boardView(true).compose() { // lúc dừng: bấm là đặt luôn như cũ, không hỏi
		if s.Act > actBack && s.Act <= actBack+inproto.BackMax && s.Arg != "" {
			t.Error("lúc dừng không kèm mã", s)
		}
	}
}
