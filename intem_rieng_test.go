package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

type privRig struct {
	*listRig
	mu     sync.Mutex
	lines  []string
	closed map[string]bool // ai chưa mở bot
	photos []string        // chat nhận ảnh | nút
}

// newPrivRig: Telegram giả từ chối người chưa bấm Start.
func newPrivRig(t *testing.T) *privRig {
	p := &privRig{listRig: newListRig(t), closed: map[string]bool{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var m struct {
			Chat json.RawMessage `json:"chat_id"`
		}
		_ = json.Unmarshal(b, &m)
		p.mu.Lock()
		defer p.mu.Unlock()
		p.lines = append(p.lines, r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]+"|"+string(b))
		if p.closed[rawIDString(m.Chat)] {
			w.WriteHeader(403)
			_, _ = w.Write([]byte(`{"ok":false,"description":"Forbidden: bot can't initiate conversation with a user"}`))
			return
		}
		_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":77}}`))
	}))
	old := tgBase
	tgBase = srv.URL
	t.Cleanup(func() { listWG.Wait(); tgBase = old; srv.Close() })
	p.log = func() string { p.mu.Lock(); defer p.mu.Unlock(); return strings.Join(p.lines, "\n") }
	tgSendPhotos = func(_ string, to chatTarget, _ []temShot, _ string, keys map[string]interface{}) ([]int64, error) {
		p.mu.Lock()
		defer p.mu.Unlock()
		p.photos = append(p.photos, to.chat+"|"+strings.Join(keyData(keys), ","))
		return []int64{501}, nil
	}
	menuMu.Lock()
	menuBusy = map[string]time.Time{}
	menuMu.Unlock()
	botSelf.Lock()
	botSelf.User = "kho_bot"
	botSelf.Unlock()
	t.Cleanup(func() { botSelf.Lock(); botSelf.User = ""; botSelf.Unlock() })
	return p
}

func (p *privRig) sent() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.photos...)
}

func (p *privRig) priv(data, from string) (toast string) {
	peekCallback(p.cfg, &tgCallback{From: user(from), Data: data, Message: &tgIncoming{MessageID: 501, Chat: tgChat{ID: json.RawMessage(from)}}}, func(s string) { toast = s }, time.Now())
	listWG.Wait()
	return
}

// Người đã mở bot: ảnh vào chat riêng, nhóm có 1 câu báo; in từ chat riêng thì thẻ ở nhóm đổi thành đã in, không in được lần 2.
func TestPeekPrivate(t *testing.T) {
	r := newPrivRig(t)
	listOpen(r.cfg, as("Nhật", "1"), listText{Codes: []string{"GRLTST01"}}, false, false, time.Now())
	if m := r.menu(codeData(photoAct, "GRLTST01", "1"), "1", "-100"); !strings.Contains(m, "chat riêng") {
		t.Error(m)
	}
	l := r.sent()
	if len(l) != 1 || !strings.HasPrefix(l[0], "1|"+peekPrefix) {
		t.Fatal(l)
	}
	if s := lastText(r.log()); !strings.Contains(s, `"chat_id":"-100"`) || !strings.Contains(s, "gửi vào chat riêng rồi") || !strings.Contains(s, "https://t.me/kho_bot\"") || !strings.Contains(s, `"message_id":77`) {
		t.Error("câu báo ở nhóm:", s)
	}
	key := strings.TrimPrefix(l[0], "1|")
	if m := r.priv(key, "2"); m != peekOld || r.got() != "" {
		t.Error("người khác dùng vé này:", m)
	}
	if m := r.priv(key, "1"); !strings.Contains(m, "kết quả ở nhóm") {
		t.Error(m)
	}
	if s := r.log(); r.got() != "GRLTST01" || !strings.Contains(s, "GRLTST01\\u003c/b\\u003e\\n✅ Đã in cho") || !strings.Contains(s, "Đã đưa đi in") {
		t.Error(r.got(), s)
	}
	listMu.Lock()
	n := len(listJobs)
	listMu.Unlock()
	if m := r.priv(key, "1"); m != peekOld || r.got() != "GRLTST01" || n != 0 {
		t.Error("bấm lần 2:", m, r.got(), n)
	}
}

// Lúc xem ghi «In giấy», trong lúc đó người khác đã in: không ra tem thứ 2. Tắt quyền nhóm thì vé cũ hết dùng được.
func TestPeekNoDouble(t *testing.T) {
	r := newPrivRig(t)
	listOpen(r.cfg, as("Nhật", "1"), listText{Codes: []string{"GRLTST01"}}, false, false, time.Now())
	r.menu(codeData(photoAct, "GRLTST01", "1"), "1", "-100")
	soInAdd([]soInLine{{At: time.Now(), Code: "GRLTST01", Who: "Nam"}}, time.Now())
	if r.priv(strings.TrimPrefix(r.sent()[0], "1|"), "1"); r.got() != "" || !strings.Contains(r.log(), "Không có tem nào phải in") {
		t.Error(r.got())
	}
	r.menu(codeData(photoAct, "GRLTST02", "1"), "1", "-100")
	r.cfg.PrintGroup = false
	if m := r.priv(strings.TrimPrefix(r.sent()[1], "1|"), "1"); m != peekOld || r.got() != "" {
		t.Error(m)
	}
}

// Người chưa mở bot: Telegram mở thẳng chat; bấm Start là có ảnh. Người khác nhặt được đường dẫn thì không xem được.
func TestPeekStart(t *testing.T) {
	r := newPrivRig(t)
	r.closed["1"] = true
	listOpen(r.cfg, as("Nhật", "1"), listText{Codes: []string{"GRLTST01"}}, false, false, time.Now())
	r.menu(codeData(photoAct, "GRLTST01", "1"), "1", "-100")
	s := r.log()
	i := strings.Index(s, "?start=")
	if len(r.sent()) != 0 || i < 0 || !strings.Contains(s, "answerCallbackQuery|") || !strings.Contains(s, "chưa mở chat riêng") {
		t.Fatal(s)
	}
	start := s[i+7 : i+7+len(peekStart)+24]
	r.mu.Lock()
	r.closed["1"] = false
	r.mu.Unlock()
	open := func(from, chat, arg string) {
		handleMessage(r.cfg, &tgIncoming{MessageID: 3, From: user(from), Text: "/start " + arg, Chat: tgChat{ID: json.RawMessage(chat)}}, time.Now())
		menuWG.Wait()
	}
	open("2", "2", start)
	soon(t, "báo hết hạn", func() bool { return strings.Contains(r.log(), "Nút này hết hạn") })
	if len(r.sent()) != 0 {
		t.Fatal("người khác xem được")
	}
	open("1", "1", start)
	soon(t, "ảnh", func() bool { return len(r.sent()) == 1 })
	open("1", "1", start)
	if l := r.sent(); len(l) != 1 || !strings.HasPrefix(l[0], "1|"+peekPrefix) {
		t.Error("bấm Start 2 lần chỉ 1 ảnh:", l)
	}
	n := len(r.log())
	open("3", "3", "abc")
	if r.log()[n:] != "" {
		t.Error("người lạ mở bot thì vẫn im", r.log()[n:])
	}
	if _, ok := peekGet(start[len(peekStart):], "1", false, time.Now().Add(photoLife)); ok {
		t.Error("vé hết hạn cùng ảnh")
	}
}

func TestRushName(t *testing.T) {
	r := newListRig(t)
	reached, free := r.holdAt("GRLA0001")
	defer free()
	listOpen(r.cfg, as("Nhật", "1"), listText{Codes: []string{"GRLA0001", "GRLA0002"}}, true, false, time.Now())
	<-reached
	listOpen(r.cfg, as("Nam", "2"), listText{Codes: []string{"GRLB0001"}}, true, false, time.Now())
	key := r.lastKey(listRush)
	r.press(key, "3", "-100")
	soon(t, "ghi tên", func() bool { return strings.Contains(r.log(), "Lê\\u003c/b\\u003e cho in trước") })
	if !strings.Contains(qText(), "⚡ Lê cho in trước") {
		t.Error(qText())
	}
	if m := r.press(key, "4", "-100"); !strings.Contains(m, "trước rồi") {
		t.Error(m)
	}
	free()
	listWG.Wait()
	if s := lastText(r.log()); strings.Contains(s, "Đã nhận") {
		t.Error("câu chờ không được đè lên kết quả:", s)
	}
}
