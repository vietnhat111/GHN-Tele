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
	oldG := ghnSheets
	ghnSheets = func(string) ([]image.Image, error) { return nil, errors.New("test không có Chrome") }
	t.Cleanup(func() { ghnSheets = oldG; trangBad.n, trangBad.until = 0, time.Time{} })
	t.Cleanup(func() { intemBase, intemOpen, intemSnap, tgSendPhotos, intemMenuSync = oldB, oldO, oldS, oldP, oldM })
	temKeepMu.Lock()
	temKeeps = map[string]temKept{}
	temKeepMu.Unlock()
	photoMu.Lock()
	photoLive = map[string]time.Time{}
	photoMu.Unlock()
	intemMu.Lock()
	intemLast, intemAny = map[string]time.Time{}, time.Time{}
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
	img, _ := png.Decode(bytes.NewReader(pngOf(200, 150, image.Rect(50, 40, 100, 90))))
	if b := padWhite(img).Bounds(); b.Dx() != 50+2*snapPad || b.Dy() != 50+2*snapPad {
		t.Errorf("cắt lề: %v", b)
	}
}

func ownerAt(chat string) intemWho { return intemWho{chat: chatTarget{chat: chat}, owner: true} }

func TestIntemTeamMode(t *testing.T) {
	defer botTestDir(t)()
	opened, photos, _ := intemTestSetup(t)
	cfg := Config{Session: "S", LocationID: "1", TelegramPersonal: "42", TelegramChat: "-100", PrintGroup: true, PrintPaper: true}
	member := intemWho{chat: chatTarget{chat: "-100", thread: 7}, inTeam: true}
	now := time.Now()
	// chưa có trạm in: nhóm không in được, và tuyệt đối không có ảnh tem trong nhóm
	if r := intemReply(cfg, member, []string{"GRL7TST3"}, now); !strings.Contains(r, "chưa có trạm in") || len(*opened) != 0 || len(photos) != 0 {
		t.Fatalf("%q %v", r, *opened)
	}
	if r := intemReply(cfg, member, []string{"may", "tat"}, now.Add(time.Minute)); !strings.Contains(r, "Chỉ chủ app") {
		t.Errorf("anh em không đổi được cài đặt: %q", r)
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

func TestSheetSplitSizes(t *testing.T) {
	one := padWhite(sheetSplit(labelImg(1))[0]).Bounds()
	if one.Dy() != 131+2*snapPad {
		t.Errorf("tem 1 tờ giữ nguyên: %v", one)
	}
	for _, n := range []int{2, 3} {
		l := sheetSplit(labelImg(n))
		if len(l) != n {
			t.Fatalf("%d tờ, tách được %d", n, len(l))
		}
		for _, x := range l {
			if got := padWhite(x).Bounds(); got != one {
				t.Errorf("tờ của tem %d tờ: %v, muốn %v", n, got, one)
			}
		}
	}
}

func TestIntemAlbumPrivateOnly(t *testing.T) {
	defer botTestDir(t)()
	_, photos, _ := intemTestSetup(t)
	cfg := Config{Session: "S", LocationID: "1", TelegramPersonal: "42", TelegramChat: "-100", PrintGroup: true}
	now := time.Now()
	// chủ app gõ trong nhóm, chưa có trạm in: ảnh vẫn chỉ vào chat riêng
	who := intemWho{chat: chatTarget{chat: "-100"}, owner: true, inTeam: true}
	_ = intemReply(cfg, who, []string{"GRL7AAAA", "GRL7BBBB", "GRL7CCCC"}, now)
	if got := <-photos; !strings.HasPrefix(got, "42|3|") || !strings.Contains(got, "GRL7BBBB") {
		t.Fatalf("3 mã → 1 album 3 ảnh trong chat riêng: %q", got)
	}
	// ảnh bản cũ đã gửi vào nhóm vẫn đến hạn xoá sau 24 giờ dù «tự dọn tin cũ» đang tắt
	l := []delItem{{Chat: "-100", ID: 5, At: now.UnixMilli(), Hours: 24}}
	if due, keep := dueDeletes(l, 0, now.Add(25*time.Hour)); len(due) != 1 || len(keep) != 0 {
		t.Errorf("đến hạn: %d giữ: %d", len(due), len(keep))
	}
	if ownTTL([]delItem{{ID: 1}, {ID: 2, Hours: 24}})[0].ID != 2 {
		t.Error("tắt tự dọn chỉ giữ tin có hạn riêng")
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
	_ = intemReply(cfg, ownerAt("42"), []string{"GRLTST05"}, time.Date(2026, 12, 20, 19, 30, 0, 0, time.Local))
	got := <-photos
	first := strings.SplitN(strings.SplitN(got, "|", 3)[2], "\n", 2)[0]
	if plain(first) != "🖨 Tem GRLTST05 · 19:30 20/12" {
		t.Errorf("dòng đầu chú thích phải gọn 1 dòng trên điện thoại: %q", plain(first))
	}
}
