package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestIntemArgs(t *testing.T) {
	if c, again, err := intemArgs([]string{"grl7tst3"}); err != nil || len(c) != 1 || c[0] != "GRL7TST3" || again {
		t.Errorf("%q %v %v", c, again, err)
	}
	if c, again, err := intemArgs([]string{"GRL7TST3", "lai"}); err != nil || !again || len(c) != 1 {
		t.Error("«lai» = in lại")
	}
	if c, _, err := intemArgs([]string{"grl7aaaa,GRL7BBBB", "grl7aaaa", "GRL7CCCC"}); err != nil || strings.Join(c, " ") != "GRL7AAAA GRL7BBBB GRL7CCCC" {
		t.Errorf("nhiều mã, bỏ trùng: %q %v", c, err)
	}
	var eleven []string
	for i := 0; i < 11; i++ {
		eleven = append(eleven, fmt.Sprintf("GRL7AA%02d", i))
	}
	if c, _, err := intemArgs(eleven); err != nil || len(c) != 11 {
		t.Error("hơn 10 mã: để in theo danh sách", err)
	}
	for _, bad := range [][]string{nil, {"lai"}, {"abc"}, {"GRL7TST3;rm -rf"}} {
		if _, _, err := intemArgs(bad); err == nil {
			t.Errorf("phải từ chối %q", bad)
		}
	}
}

func TestIntemParse(t *testing.T) {
	ok := `{"code":0,"message":"https://online-gateway.ghn.vn/a5/public-api/print80x80?token=x","data":"https://online-gateway.ghn.vn/a5/public-api/print80x80?token=x","status":"OK"}`
	if l, err := intemParse(200, []byte(ok)); err != nil || !strings.Contains(l, "print80x80") {
		t.Fatalf("%q %v", l, err)
	}
	if _, err := intemParse(200, []byte(`{"code":0,"data":"https://evil.example/x"}`)); err == nil {
		t.Error("link lạ → không mở")
	}
	if _, err := intemParse(401, []byte(`{}`)); err == nil || !strings.Contains(err.Error(), "phiên") {
		t.Errorf("401: %v", err)
	}
	if _, err := intemParse(200, []byte(`{"code":400,"message":"Đơn không tồn tại"}`)); err == nil || !strings.Contains(err.Error(), "không tồn tại") {
		t.Errorf("lỗi GHN: %v", err)
	}
}

var intemTestKeys map[string]interface{} // nút kèm lần gửi ảnh gần nhất

func intemTestSetup(t *testing.T) (opened *[]string, photos chan string, body *map[string]string) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(body)
		if r.Header.Get("Authorization") != "Bearer S" {
			w.WriteHeader(401)
			_, _ = w.Write([]byte(`{}`))
			return
		}
		_, _ = w.Write([]byte(`{"code":0,"data":"https://online-gateway.ghn.vn/a5/public-api/print80x80?token=t","status":"OK"}`))
	}))
	t.Cleanup(srv.Close)
	oldB, oldO, oldS, oldP, oldM := intemBase, intemOpen, intemSnap, tgSendPhotos, intemMenuSync
	intemMenuSync = func(Config) {}
	opened, photos, body = &[]string{}, make(chan string, 10), &map[string]string{}
	intemBase = srv.URL
	intemOpen = func(link string, _ time.Duration) error { *opened = append(*opened, link); return nil }
	intemSnap = func(string) ([]byte, error) { return pngOf(40, 30, image.Rect(10, 8, 20, 18)), nil }
	tgSendPhotos = func(_ string, to chatTarget, shots []temShot, cap string, keys map[string]interface{}) ([]int64, error) {
		intemTestKeys = keys
		photos <- fmt.Sprintf("%s|%d|%s", to.chat, len(shots), cap)
		ids := []int64{}
		for i := range shots {
			ids = append(ids, int64(500+i))
		}
		return ids, nil
	}
	t.Cleanup(func() { intemBase, intemOpen, intemSnap, tgSendPhotos, intemMenuSync = oldB, oldO, oldS, oldP, oldM })
	intemMu.Lock()
	intemLast, intemAny, intemHits = map[string]time.Time{}, time.Time{}, nil
	intemMu.Unlock()
	return
}

func TestIntemPhotoOnlyByDefault(t *testing.T) {
	defer botTestDir(t)()
	opened, photos, body := intemTestSetup(t)
	cfg := Config{Session: "S", LocationID: "22127000", TelegramPersonal: "42"}
	now := time.Now()
	// gõ trong chat riêng: chỉ có ảnh, không nhắn thêm, không in giấy
	if r := intemReply(cfg, ownerAt("42"), []string{"grl7tst3"}, now); r != "" || len(*opened) != 0 || (*body)["order_codes"] != "GRL7TST3" {
		t.Fatalf("mặc định chỉ gửi ảnh: %q opened=%v body=%v", r, *opened, *body)
	}
	if got := <-photos; !strings.HasPrefix(got, "42|") || !strings.Contains(got, "GRL7TST3") || strings.Contains(got, "online-gateway") {
		t.Errorf("ảnh vào chat riêng, không kèm link: %q", got)
	}
	// gõ trong nhóm: ảnh vẫn vào chat riêng, nhóm chỉ nhận lời báo
	if r := intemReply(cfg, ownerAt("-100"), []string{"GRL7TST3"}, now.Add(10*time.Second)); !strings.Contains(r, "chat riêng") {
		t.Errorf("nhóm: %q", r)
	}
	if got := <-photos; !strings.HasPrefix(got, "42|") {
		t.Errorf("ảnh không được vào nhóm: %q", got)
	}
	if r := intemReply(cfg, ownerAt("42"), []string{"GRL7TST3"}, now.Add(12*time.Second)); !strings.Contains(r, "chờ") {
		t.Errorf("dồn dập: %q", r)
	}
	if r := intemReply(Config{TelegramPersonal: "42"}, ownerAt("42"), []string{"GRL7BBBB"}, now.Add(time.Minute)); !strings.Contains(r, "phiên") {
		t.Errorf("chưa đăng nhập: %q", r)
	}
}

func TestIntemPaperOn(t *testing.T) {
	defer botTestDir(t)()
	opened, photos, _ := intemTestSetup(t)
	cfg := Config{Session: "S", LocationID: "1", TelegramPersonal: "42", PrintPaper: true}
	now := time.Now()
	if r := intemReply(cfg, ownerAt("42"), []string{"GRL7TST3"}, now); !strings.Contains(r, "máy in kho") || len(*opened) != 1 {
		t.Fatalf("bật in giấy: %q %v", r, *opened)
	}
	<-photos
	if r := intemReply(cfg, ownerAt("42"), []string{"GRL7TST3"}, now.Add(10*time.Second)); !strings.Contains(r, "lai") || len(*opened) != 1 {
		t.Errorf("in giấy cùng mã trong 1 phút phải xác nhận: %q", r)
	}
	<-photos // chưa in giấy nhưng ảnh vẫn gửi
	if r := intemReply(cfg, ownerAt("42"), []string{"GRL7TST3", "lai"}, now.Add(20*time.Second)); len(*opened) != 2 || !strings.Contains(r, "máy in kho") {
		t.Errorf("in lại: %q", r)
	}
	<-photos
	intemOpen = func(string, time.Duration) error { return errors.New("không có Chrome") }
	if r := intemReply(cfg, ownerAt("42"), []string{"GRL7AAAA"}, now.Add(40*time.Second)); !strings.Contains(r, "không in giấy") {
		t.Errorf("lỗi máy in vẫn gửi ảnh: %q", r)
	}
	if got := <-photos; !strings.Contains(got, "GRL7AAAA") {
		t.Error("ảnh vẫn phải gửi khi in giấy lỗi")
	}
}

func TestIntemPaperSetting(t *testing.T) {
	defer botTestDir(t)()
	if r := intemReply(Config{}, ownerAt("42"), []string{"may", "bat"}, time.Now()); !strings.Contains(r, "đang bật") || !loadCfg().PrintPaper {
		t.Errorf("bật: %q", r)
	}
	if r := intemReply(loadCfg(), ownerAt("42"), []string{"may", "tat"}, time.Now()); !strings.Contains(r, "đang tắt") || loadCfg().PrintPaper {
		t.Errorf("tắt: %q", r)
	}
}

func pngOf(w, h int, dark image.Rectangle) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Bounds(), image.White, image.Point{}, draw.Src)
	draw.Draw(img, dark, image.Black, image.Point{}, draw.Src)
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}

func TestCropWhite(t *testing.T) {
	out, err := cropPNG(pngOf(200, 150, image.Rect(50, 40, 100, 90)))
	if err != nil {
		t.Fatal(err)
	}
	img, _ := png.Decode(bytes.NewReader(out))
	if b := img.Bounds(); b.Dx() != 50+2*snapPad || b.Dy() != 50+2*snapPad {
		t.Errorf("cắt lề: %v", b)
	}
	blank, _ := cropPNG(pngOf(30, 30, image.Rectangle{}))
	if img, _ := png.Decode(bytes.NewReader(blank)); img.Bounds().Dx() != 30+2*snapPad {
		t.Error("ảnh trắng: giữ nguyên, chỉ thêm viền")
	}
}

func ownerAt(chat string) intemWho { return intemWho{chat: chatTarget{chat: chat}, owner: true} }

func TestIntemTeamMode(t *testing.T) {
	defer botTestDir(t)()
	opened, photos, _ := intemTestSetup(t)
	cfg := Config{Session: "S", LocationID: "1", TelegramPersonal: "42", TelegramChat: "-100", PrintGroup: true, PrintPaper: true}
	member := intemWho{chat: chatTarget{chat: "-100", thread: 7}, inTeam: true}
	now := time.Now()
	if r := intemReply(cfg, member, []string{"GRL7TST3"}, now); r != "" || len(*opened) != 0 {
		t.Fatalf("anh em trong nhóm: chỉ ảnh, không in giấy, không nhắn thêm: %q %v", r, *opened)
	}
	if got := <-photos; !strings.HasPrefix(got, "-100|") {
		t.Errorf("ảnh vào nhóm: %q", got)
	}
	if r := intemReply(cfg, member, []string{"may", "tat"}, now.Add(time.Minute)); !strings.Contains(r, "Chỉ chủ app") {
		t.Errorf("anh em không đổi được cài đặt: %q", r)
	}
	intemMu.Lock()
	intemHits = nil
	for i := 0; i < intemTeamHourMax; i++ {
		intemHits = append(intemHits, now)
	}
	intemMu.Unlock()
	if r := intemReply(cfg, member, []string{"GRL7AAAA"}, now.Add(2*time.Minute)); !strings.Contains(r, "1 giờ") {
		t.Errorf("giới hạn / giờ: %q", r)
	}
	if r := intemReply(Config{}, ownerAt("42"), []string{"nhom", "bat"}, now); !strings.Contains(r, "đang bật") || !loadCfg().PrintGroup {
		t.Errorf("bật nhóm: %q", r)
	}
}

// labelImg: 1 "tem" giả có hoa văn không đều (vạch đen rộng khác nhau), lặp n lần theo chiều dọc.
func labelImg(n int) image.Image {
	const w, lh = 120, 150
	img := image.NewRGBA(image.Rect(0, 0, w+40, lh*n+40))
	draw.Draw(img, img.Bounds(), image.White, image.Point{}, draw.Src)
	bars := []struct{ y, h, wd int }{{5, 8, 100}, {20, 30, 60}, {60, 4, 110}, {70, 12, 30}, {95, 20, 90}, {130, 6, 50}}
	for k := 0; k < n; k++ {
		for _, br := range bars {
			draw.Draw(img, image.Rect(20, 20+k*lh+br.y, 20+br.wd, 20+k*lh+br.y+br.h), image.Black, image.Point{}, draw.Src)
		}
	}
	return img
}

func TestFirstCopy(t *testing.T) {
	one := labelOnly(labelImg(1)).Bounds()
	if one.Dy() != 131+2*snapPad {
		t.Errorf("tem 1 tờ giữ nguyên: %v", one)
	}
	for _, n := range []int{2, 3} {
		if got := labelOnly(labelImg(n)).Bounds(); got != one {
			t.Errorf("tem %d tờ → giữ 1 tờ: %v, muốn %v", n, got, one)
		}
	}
}

func TestIntemAlbumAndAutoDelete(t *testing.T) {
	defer botTestDir(t)()
	_, photos, _ := intemTestSetup(t)
	cfg := Config{Session: "S", LocationID: "1", TelegramPersonal: "42", TelegramChat: "-100", PrintGroup: true}
	member := intemWho{chat: chatTarget{chat: "-100"}, inTeam: true}
	now := time.Now()
	_ = intemReply(cfg, member, []string{"GRL7AAAA", "GRL7BBBB", "GRL7CCCC"}, now)
	got := <-photos
	if !strings.HasPrefix(got, "-100|3|") || !strings.Contains(got, "GRL7BBBB") || !strings.Contains(got, "24 giờ") {
		t.Fatalf("3 mã → 1 album 3 ảnh trong nhóm: %q", got)
	}
	delMu.Lock()
	l := loadDelLocked()
	delMu.Unlock()
	if len(l) != 3 || l[0].Hours != temDelHours {
		t.Fatalf("ảnh tem trong nhóm phải hẹn xoá 24 giờ: %+v", l)
	}
	// «tự dọn tin cũ» đang tắt mà ảnh tem vẫn đến hạn sau 24 giờ
	due, keep := dueDeletes(l, 0, now.Add(25*time.Hour))
	if len(due) != 3 || len(keep) != 0 {
		t.Errorf("đến hạn: %d giữ: %d", len(due), len(keep))
	}
	if ownTTL([]delItem{{ID: 1}, {ID: 2, Hours: 24}})[0].ID != 2 {
		t.Error("tắt tự dọn chỉ giữ tin có hạn riêng")
	}
	// chat riêng: không hẹn xoá
	_ = intemReply(cfg, ownerAt("42"), []string{"GRL7DDDD"}, now.Add(time.Minute))
	<-photos
	delMu.Lock()
	n := len(loadDelLocked())
	delMu.Unlock()
	if n != 3 {
		t.Errorf("ảnh trong chat riêng không xoá: %d", n)
	}
}

func TestMsgIDs(t *testing.T) {
	if ids := msgIDs([]byte(`{"message_id":9}`)); len(ids) != 1 || ids[0] != 9 {
		t.Error(ids)
	}
	if ids := msgIDs([]byte(`[{"message_id":1},{"message_id":2}]`)); len(ids) != 2 || ids[1] != 2 {
		t.Error(ids)
	}
}

func TestIntemIntent(t *testing.T) {
	cases := map[string]string{
		"GRL7TST4 in mã này":             "GRL7TST4",
		"bot ơi in lại tem grl7tst3 nha": "GRL7TST3 lai",
		"In tem GRL7AAAA, GRL7BBBB giúp": "GRL7AAAA GRL7BBBB",
		"lấy phiếu GRL7AAAA":             "GRL7AAAA",
		"mã GRL7TST4 đi đâu rồi":         "",
		"in 22127000":                    "",
		"tem tuyến QB300 đẹp ghê":        "",
		"ca 1 in ấn gì chưa":             "",
		"TONGKET in đi":                  "",
	}
	for in, want := range cases {
		if got := strings.Join(intemIntent(in), " "); got != want {
			t.Errorf("%q → %q, muốn %q", in, got, want)
		}
	}
}

func TestIntemIntentRealGroupMsg(t *testing.T) {
	if got := strings.Join(intemIntent("GRL9TST6\nIn mã này bot"), " "); got != "GRL9TST6" {
		t.Errorf("tin thật trong nhóm 20/12: %q", got)
	}
}

func TestIntemCaptionOneLine(t *testing.T) {
	defer botTestDir(t)()
	_, photos, _ := intemTestSetup(t)
	cfg := Config{Session: "S", LocationID: "1", TelegramPersonal: "42", TelegramChat: "-100", PrintGroup: true}
	_ = intemReply(cfg, intemWho{chat: chatTarget{chat: "-100"}, inTeam: true}, []string{"GRLTST05"}, time.Date(2026, 12, 20, 19, 30, 0, 0, time.Local))
	got := <-photos
	first := strings.SplitN(strings.SplitN(got, "|", 3)[2], "\n", 2)[0]
	if plain(first) != "🖨 Tem GRLTST05 · 19:30 20/12" {
		t.Errorf("dòng đầu chú thích phải gọn 1 dòng trên điện thoại: %q", plain(first))
	}
}
