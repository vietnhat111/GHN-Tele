package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"strings"
	"sync"
	"testing"
	"time"

	"ghn-tele/inproto"
)

func as(name, id string) intemWho {
	return intemWho{chat: chatTarget{chat: "-100"}, inTeam: true, name: name, from: id}
}

// holdAt: trạm in giả dừng lại ở mã code cho tới khi gọi free.
func (r *listRig) holdAt(code string) (reached chan struct{}, free func()) {
	reached = make(chan struct{})
	hold := make(chan struct{})
	var once, once2 sync.Once
	r.hook = func(c string) (inproto.Reply, error) {
		if c == code {
			once.Do(func() { close(reached) })
			<-hold
		}
		return inproto.Reply{OK: true}, nil
	}
	return reached, func() { once2.Do(func() { close(hold) }) }
}

// 3 người gửi cùng lúc: in đủ, đúng thứ tự gửi, không lẫn; người được «In trước» chen giữa và 2 bên đều được báo.
func TestQueueOrderAndRush(t *testing.T) {
	r := newListRig(t)
	reached, free := r.holdAt("GRLA0002")
	defer free()
	send := func(who intemWho, codes ...string) {
		if s := listOpen(r.cfg, who, listText{Codes: codes}, true, false, time.Now()); s != "" {
			t.Fatal(s)
		}
	}
	send(as("Nhật", "1"), "GRLA0001", "GRLA0002", "GRLA0003")
	<-reached
	send(as("Nam", "2"), "GRLB0001", "GRLB0002")
	send(as("Hùng", "3"), "GRLC0001")
	send(as("Tí", "4"), "GRLD0001")
	if s := r.log(); !strings.Contains(s, "đứng thứ 2") || !strings.Contains(s, "đứng thứ 4") {
		t.Error(s)
	}
	if q := qText(); !strings.Contains(q, "Nhật") || !strings.Contains(q, "3. Tí") {
		t.Error(q)
	}
	listMu.Lock()
	hung, ti := qWait[1], qWait[2]
	listMu.Unlock()
	if m := r.press(ti.btn("", listDrop).Data, "2", "-100"); !strings.Contains(m, "của Tí") {
		t.Error("người khác không được bỏ lượt của Tí:", m)
	}
	if m := r.press(ti.btn("", listDrop).Data, "4", "-100"); m != "Đã bỏ." {
		t.Error(m)
	}
	r.press(hung.btn("", listRush).Data, "3", "-100")
	free()
	listWG.Wait()
	if g := r.got(); g != "GRLA0001 GRLA0002 GRLC0001 GRLA0003 GRLB0001 GRLB0002" {
		t.Fatal(g)
	}
	if s := r.log(); !strings.Contains(s, "nằm giữa xấp của Nhật") || !strings.Contains(s, "Có 1 tem của Hùng nằm giữa xấp này") {
		t.Error(s)
	}
	if !listIdle() || qText() != "" {
		t.Error("xong thì hàng phải trống")
	}
}

// Hết giấy: cả hàng dừng, giữ thứ tự; In tiếp thì chạy hết, không trùng, không sót.
func TestQueuePauseResume(t *testing.T) {
	r := newListRig(t)
	reached, free := r.holdAt("GRLA0002")
	defer free()
	listOpen(r.cfg, as("Nhật", "1"), listText{Codes: []string{"GRLA0001", "GRLA0002", "GRLA0003"}}, true, false, time.Now())
	<-reached
	listOpen(r.cfg, as("Nam", "2"), listText{Codes: []string{"GRLB0001"}}, true, false, time.Now())
	r.mu.Lock()
	r.hookNext = func(string) (inproto.Reply, error) { return inproto.Reply{Msg: "máy in hết giấy"}, nil }
	r.mu.Unlock()
	free()
	listWG.Wait()
	if g := r.got(); g != "GRLA0001 GRLA0002" {
		t.Fatal(g)
	}
	if s := r.log(); !strings.Contains(s, "In tiếp 1 tem") || !strings.Contains(s, "còn 1 lượt đang chờ") {
		t.Fatal(s)
	}
	if !listIdle() {
		t.Error("hàng đang dừng thì không được chặn cập nhật")
	}
	r.mu.Lock()
	r.hookNext = nil
	r.mu.Unlock()
	r.press(r.lastKey(listResume), "2", "-100")
	listWG.Wait()
	if g := r.got(); g != "GRLA0001 GRLA0002 GRLA0003 GRLB0001" {
		t.Error(g)
	}
}

// Hai người cùng gửi 1 mã: chỉ ra 1 tem. Hàng dừng quá lâu: tem cũ không tự ra.
func TestQueueSameCodeAndStale(t *testing.T) {
	r := newListRig(t)
	reached, free := r.holdAt("GRLTST01")
	defer free()
	listOpen(r.cfg, as("Nhật", "1"), listText{Codes: []string{"GRLTST01"}}, true, false, time.Now())
	<-reached
	listOpen(r.cfg, as("Nam", "2"), listText{Codes: []string{"GRLTST01"}}, true, false, time.Now())
	listOpen(r.cfg, as("Tí", "4"), listText{Codes: []string{"GRLTST02"}}, true, false, time.Now())
	listMu.Lock()
	qWait[1].queued = time.Now().Add(-3 * time.Hour)
	listMu.Unlock()
	free()
	listWG.Wait()
	if s := r.log(); r.got() != "GRLTST01" || !strings.Contains(s, "Không có tem nào phải in") || !strings.Contains(s, "chờ quá 2 giờ") {
		t.Error(r.got(), s)
	}
}

func TestQueueClear(t *testing.T) {
	r := newListRig(t)
	reached, free := r.holdAt("GRLTST01")
	defer free()
	listOpen(r.cfg, as("Nhật", "1"), listText{Codes: []string{"GRLTST01"}}, true, false, time.Now())
	<-reached
	listOpen(r.cfg, as("Nam", "2"), listText{Codes: []string{"GRLTST02"}}, true, false, time.Now())
	if s := queueCommand([]string{"bo"}, true, time.Now()); !strings.Contains(s, "huỷ 1 lượt") {
		t.Error(s)
	}
	free()
	listWG.Wait()
	if r.got() != "GRLTST01" {
		t.Error(r.got())
	}
}

func TestOneCode(t *testing.T) {
	for in, want := range map[string]string{"GRLTST01": "GRLTST01", " grltstab. ": "GRLTSTAB", "GRLTST01 giao chưa": "",
		"29H12345": "", "26C12250001ABC": "", "GRLTST0": "", "greeting": "GREETING", "GRLTST01\nGRLTST02": ""} {
		if got := oneCode(in); got != want {
			t.Errorf("%q → %q", in, got)
		}
	}
}

// Gửi trơn 1 mã: 2 nút, chưa in. Xem ảnh: chặn lưu, hẹn xoá 10 phút, không gửi trùng. Bấm in thì dùng lại ảnh đã lấy.
func TestOneCodeCardAndPhoto(t *testing.T) {
	r := newListRig(t)
	shots := 0
	oldSnap, oldSend := intemSnap, tgSendPhotos
	defer func() { intemSnap, tgSendPhotos = oldSnap, oldSend }()
	intemSnap = func(l string) ([]byte, error) { shots++; return oldSnap(l) }
	var to []chatTarget
	tgSendPhotos = func(_ string, x chatTarget, _ []temShot, _ string, _ map[string]interface{}) ([]int64, error) {
		to = append(to, x)
		return []int64{501}, nil
	}
	m := &tgIncoming{MessageID: 9, From: user("99"), Text: "GRLTST01", Chat: tgChat{ID: json.RawMessage("-100")}}
	if !listPlain(r.cfg, m, time.Now()) {
		t.Fatal("1 mã trơn phải hiện nút")
	}
	soon(t, "2 nút", func() bool { return r.lastKey(listGo) != "" && strings.Contains(r.log(), "inm:anh:GRLTST01") })
	if r.got() != "" || len(to) != 0 {
		t.Error("chưa bấm thì chưa in, chưa có ảnh")
	}
	r.menu("inm:anh:GRLTST01", "99", "-100")
	if len(to) != 1 || to[0].chat != "99" || !to[0].secret { // vào chat riêng người bấm, không ra nhóm
		t.Fatal(to)
	}
	delMu.Lock()
	l := loadDelLocked()
	delMu.Unlock()
	now := time.Now()
	if due, _ := dueDeletes(l, 0, now.Add(9*time.Minute)); len(due) != 1 || due[0].Chat != "-100" {
		t.Error("9 phút: mới chỉ xoá câu báo ở nhóm", due)
	}
	if due, _ := dueDeletes(ownTTL(l), 0, now.Add(photoLife+time.Second)); len(due) != 2 {
		t.Errorf("10 phút phải xoá: %+v", l)
	}
	menuMu.Lock()
	menuBusy = map[string]time.Time{}
	menuMu.Unlock()
	if s := r.menu("inm:anh:GRLTST01", "99", "-100"); !strings.Contains(s, "mới gửi") || len(to) != 1 {
		t.Error("ảnh còn trong chat thì không gửi nữa:", s)
	}
	if s := r.menu("inm:anh:GRLTST01", "99", "-200"); !strings.Contains(s, "Chưa được mở quyền") {
		t.Error(s)
	}
	r.press(r.lastKey(listGo), "99", "-100")
	listWG.Wait()
	if r.got() != "GRLTST01" || shots != 1 {
		t.Error("in dùng lại ảnh vừa lấy:", r.got(), shots)
	}
}

func TestTemKeepLimit(t *testing.T) {
	intemTestSetup(t)
	now := time.Now()
	temKeepMu.Lock()
	for i, c := range codesN(temKeepMax + 5) {
		temKeeps[c] = temKept{temShot{code: c}, now.Add(time.Duration(i) * time.Second)}
	}
	temKeepMu.Unlock()
	temSweep(now)
	if _, first := temKeeps["GRLT0000"]; len(temKeeps) != temKeepMax || first {
		t.Error(len(temKeeps), first)
	}
	if temSweep(now.Add(time.Hour)); len(temKeeps) != 0 {
		t.Error("ảnh có thông tin khách không được giữ quá hạn")
	}
}

// 12 người gửi cùng một lúc, mỗi người 5 mã: đủ 60 tem, không trùng, tem mỗi người nằm liền nhau.
func TestQueueCrowd(t *testing.T) {
	r := newListRig(t)
	var wg sync.WaitGroup
	for p := 0; p < 12; p++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var codes []string
			for k := 0; k < 5; k++ {
				codes = append(codes, fmt.Sprintf("GRL%c000%d", 'A'+p, k))
			}
			listOpen(r.cfg, as(fmt.Sprint("người ", p), fmt.Sprint(p)), listText{Codes: codes}, true, false, time.Now())
		}()
	}
	wg.Wait()
	listWG.Wait()
	l := strings.Fields(r.got())
	if len(l) != 60 {
		t.Fatal(len(l))
	}
	for i, c := range l {
		if c[3] != l[i/5*5][3] || int(c[7]-'0') != i%5 {
			t.Fatalf("lẫn tem ở %d: %v", i, l)
		}
	}
	if !listIdle() {
		t.Error("hàng phải trống")
	}
}

func TestSecretPhotoProtected(t *testing.T) {
	log := tgTap(t)
	for _, secret := range []bool{true, false} {
		n := len(log())
		if _, err := tgSendPhotosHTTP("T", chatTarget{chat: "-100", secret: secret}, []temShot{{code: "GRLTST01", png: []byte("x")}}, "", nil); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(log()[n:], "protect_content") != secret {
			t.Error("chặn chuyển tiếp:", secret)
		}
	}
}

// Chữ nằm trên ảnh, cả 1 ảnh lẫn album; tem luôn có viền trắng 4 phía.
func TestPhotoCaptionAbove(t *testing.T) {
	log := tgTap(t)
	one := temShot{code: "GRLTST01", png: []byte("x")}
	for _, shots := range [][]temShot{{one}, {one, one}} {
		n := len(log())
		if _, err := tgSendPhotosHTTP("T", chatTarget{chat: "42"}, shots, "chữ", nil); err != nil {
			t.Fatal(err)
		}
		if strings.Count(log()[n:], captionTop) != 1 {
			t.Error(len(shots), "ảnh:", log()[n:])
		}
	}
	src := image.NewGray(image.Rect(0, 0, 300, 200)) // đen kín tới mép
	if in, b := inkBox(padWhite(src)), padWhite(src).Bounds(); in.Min.X != snapPad || in.Min.Y != snapPad || b.Max.X-in.Max.X != snapPad || b.Max.Y-in.Max.Y != snapPad {
		t.Error(in, b)
	}
}

func TestViewPNG(t *testing.T) {
	src := pngOf(500, 400, image.Rect(20, 20, 480, 390))
	img, err := png.Decode(bytes.NewReader(viewPNG(src)))
	if err != nil {
		t.Fatal(err)
	}
	if b, in := img.Bounds(), inkBox(img); b.Dx() != 500 || b.Max.Y-in.Max.Y != 50 || in != image.Rect(20, 20, 480, 390) {
		t.Error("chỉ được thêm trắng bên dưới:", b, in)
	}
	tall, _ := png.Decode(bytes.NewReader(viewPNG(pngOf(700, 800, image.Rect(24, 24, 676, 776)))))
	if b, in := tall.Bounds(), inkBox(tall); b.Dx() < b.Dy() || in.Dx() != 652 || in.Dy() != 752 || b.Max.Y-in.Max.Y < 70 || in.Min.X-(b.Max.X-in.Max.X) > 1 {
		t.Error("tem cao phải thành vuông, không mất nét:", b, in)
	}
	for name, p := range map[string][]byte{"đủ trắng rồi": pngOf(100, 100, image.Rect(5, 5, 60, 60)), "trắng tinh": pngOf(50, 50, image.Rectangle{}), "hỏng": []byte("x")} {
		if !bytes.Equal(viewPNG(p), p) {
			t.Error(name)
		}
	}
}
