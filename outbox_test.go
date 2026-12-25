package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"
)

func outboxPeek() []outboxItem {
	outQ.mu.Lock()
	defer outQ.mu.Unlock()
	outQ.load()
	return append([]outboxItem(nil), outQ.items...)
}

// fakeTG: máy chủ Telegram giả, trả lời theo reply(chat, chữ) → mã http (0 = ngắt ngang).
type fakeTG struct {
	mu    sync.Mutex
	got   []string // "chat|chữ"
	edits []string
	reply func(chat, text string) int
}

func newFakeTG(t *testing.T) *fakeTG {
	t.Helper()
	f := &fakeTG{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var p struct {
			Chat string `json:"chat_id"`
			Text string `json:"text"`
		}
		_ = json.NewDecoder(r.Body).Decode(&p)
		f.mu.Lock()
		defer f.mu.Unlock()
		code := 200
		if f.reply != nil {
			code = f.reply(p.Chat, p.Text)
		}
		switch {
		case code == 0:
			panic(http.ErrAbortHandler)
		case code != 200:
			w.WriteHeader(code)
			fmt.Fprintf(w, `{"ok":false,"description":"lỗi %d"}`, code)
			return
		case strings.HasSuffix(r.URL.Path, "/editMessageText"):
			f.edits = append(f.edits, p.Chat+"|"+p.Text)
		default:
			f.got = append(f.got, p.Chat+"|"+p.Text)
		}
		fmt.Fprintf(w, `{"ok":true,"result":{"message_id":%d}}`, len(f.got)+100)
	}))
	oldB, oldW, oldD, oldR := tgBase, sendBackoff, editDelay, tgRetryStep
	tgRetryStep = time.Millisecond
	tgBase, sendBackoff, editDelay = srv.URL, []time.Duration{time.Hour}, 0
	t.Cleanup(func() { srv.Close(); tgBase, sendBackoff, editDelay, tgRetryStep = oldB, oldW, oldD, oldR })
	return f
}

func (f *fakeTG) set(r func(chat, text string) int) { f.mu.Lock(); f.reply = r; f.mu.Unlock() }
func (f *fakeTG) all() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.got...)
}

var tgTestCfg = Config{TelegramToken: "t", TelegramChat: "-100", TelegramPersonal: "42"}

func pump(o *outbox, now time.Time) {
	for {
		if did, _ := o.step(tgTestCfg, now); !did {
			return
		}
	}
}

func permanentAware(code int, chat string) func(string, string) int {
	return func(c, _ string) int {
		if c == chat {
			return code
		}
		return 200
	}
}

func TestOutboxDurable(t *testing.T) {
	defer botTestDir(t)()
	tg := newFakeTG(t)
	now := time.Now()
	tg.set(permanentAware(503, "-100")) // nhóm lỗi tạm, chat riêng tốt
	two := []chatTarget{{chat: "-100"}, {chat: "42"}}
	enqueue(outMsg{Text: "A", To: two})
	enqueue(outMsg{Text: "B", To: two})
	pump(outQ, now)
	if g := strings.Join(tg.all(), ","); g != "42|A,42|B" {
		t.Errorf("nơi lỗi không được giữ chân nơi khác: %s", g)
	}
	// khởi động lại: đọc từ đĩa
	o := newOutbox()
	if o.load(); len(o.items) != 2 || o.items[0].To[0].Tries != 1 || len(o.items[0].To) != 1 {
		t.Fatalf("%+v", o.items)
	}
	if did, _ := o.step(tgTestCfg, now); did {
		t.Error("chưa tới giờ thử lại")
	}
	tg.set(nil)
	pump(o, now.Add(2*time.Hour))
	g := tg.all()
	if len(g) != 4 || !strings.Contains(g[2], "Gửi bù") || !strings.HasSuffix(g[2], "\nA") || !strings.HasSuffix(g[3], "\nB") {
		t.Errorf("%q", g)
	}
	if _, err := os.Stat(outboxPath()); !errors.Is(err, os.ErrNotExist) {
		t.Error("gửi hết thì hàng đợi trống")
	}
}

func TestOutboxLongMessageResumes(t *testing.T) {
	defer botTestDir(t)()
	tg := newFakeTG(t)
	long := strings.Repeat("dòng số liệu dài của kho\n", 400)
	parts := splitMsg(long)
	if len(parts) < 2 {
		t.Skip("không chia")
	}
	n := 0
	tg.set(func(string, string) int {
		if n++; n > 1 {
			return 503
		}
		return 200
	})
	enqueue(outMsg{Text: long, To: []chatTarget{{chat: "42"}}})
	pump(outQ, time.Now())
	tg.set(nil)
	o := newOutbox()
	pump(o, time.Now().Add(2*time.Hour)) // giờ đã muộn nhưng phần đầu đi rồi → chia phần phải như cũ
	if g := tg.all(); len(g) != len(parts) || g[len(g)-1] != "42|"+parts[len(parts)-1] {
		t.Errorf("nhận %d phần, cần %d, không lặp", len(g), len(parts))
	}
}

func TestOutboxRejectAndToken(t *testing.T) {
	defer botTestDir(t)()
	tg := newFakeTG(t)
	rejectMu.Lock()
	rejectLast = map[string]time.Time{}
	rejectMu.Unlock()
	now := time.Now()
	tg.set(permanentAware(401, "-100"))
	enqueue(outMsg{Text: "giữ", To: []chatTarget{{chat: "-100"}}})
	pump(outQ, now)
	if len(outboxPeek()) != 1 {
		t.Error("token hỏng thì giữ tin")
	}
	tg.set(permanentAware(403, "-100"))
	pump(outQ, now.Add(2*time.Hour))
	told := func() bool { // báo chủ app: đang chờ, hoặc đã kịp gửi luôn
		for _, it := range outboxPeek() {
			if strings.Contains(it.Text, "từ chối") {
				return true
			}
		}
		return strings.Contains(strings.Join(tg.all(), ""), "từ chối")
	}
	for i := 0; i < 200 && !told(); i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if !told() || strings.Contains(fmt.Sprint(outboxPeek()), "giữ") {
		t.Errorf("bị từ chối hẳn thì bỏ và báo chủ app: %+v", outboxPeek())
	}
	if did, w := outQ.step(Config{}, now); did || w != noCfgWait {
		t.Error("mất cấu hình tạm: giữ tin")
	}
}

func TestOutboxOldFileAndLimits(t *testing.T) {
	defer botTestDir(t)()
	tg := newFakeTG(t)
	now := time.Now()
	old := fmt.Sprintf(`[{"text":"🟠 cũ","to":[{"chat":"42"}],"at":%d,"ref":"E1","kind":"den"},{"text":"quá hạn","to":[{"chat":"42"}],"at":%d}]`,
		now.Add(-20*time.Minute).UnixMilli(), now.Add(-13*time.Hour).UnixMilli())
	_ = os.WriteFile(outboxPath(), []byte(old), 0o600)
	o := newOutbox()
	pump(o, now)
	if g := tg.all(); len(g) != 1 || !strings.HasSuffix(g[0], "🟠 cũ") || !strings.Contains(g[0], "Gửi bù") {
		t.Errorf("%q", g)
	}
	if o.takeLost() != 1 {
		t.Error("tin quá hạn phải được đếm để báo")
	}
	// đầy: bỏ tin phụ trước
	o.items = nil
	o.add(newOutboxItem(loud("🟠 quan trọng")))
	for i := 0; i < outboxMax-1; i++ {
		o.items = append(o.items, newOutboxItem(quiet("phụ")))
	}
	o.add(newOutboxItem(loud("🟠 mới")))
	if len(o.items) != outboxMax || o.items[0].Text != "🟠 quan trọng" || o.items[outboxMax-1].Text != "🟠 mới" || o.lost != 1 {
		t.Error("bỏ nhầm tin quan trọng")
	}
	// tệp hỏng: cất lại, không ghi đè
	_ = os.WriteFile(outboxPath(), []byte("[{hỏng"), 0o600)
	if o = newOutbox(); func() bool { o.load(); return len(o.items) != 0 }() || !fileExists(outboxPath()+".hong") {
		t.Error("tệp hỏng")
	}
}

func TestOutboxDedupesRef(t *testing.T) {
	defer botTestDir(t)()
	m := outMsg{Text: "🟠", Ref: "E1", Kind: "den", To: []chatTarget{{chat: "9"}}}
	enqueue(m)
	enqueue(m)
	if n := len(outboxPeek()); n != 1 {
		t.Error(n)
	}
	m.To = []chatTarget{{chat: "-100"}}
	enqueue(m)
	if n := len(outboxPeek()); n != 2 {
		t.Error("khác nơi nhận thì giữ riêng:", n)
	}
	if !outQ.hasRef("E1") || outQ.hasRef("E2") {
		t.Error("hasRef")
	}
}

func TestOutboxEditWaitsForOriginal(t *testing.T) {
	defer botTestDir(t)()
	sentMu.Lock()
	sentRefs = nil
	sentMu.Unlock()
	tg := newFakeTG(t)
	now := time.Now()
	tg.set(func(string, string) int { return 503 })
	enqueue(outMsg{Text: "🟠 xe E9", Ref: "E9", To: []chatTarget{{chat: "-100"}}})
	enqueue(outMsg{Done: []doneHit{{Code: "E9", Mins: 20}}, Kind: "den"})
	pump(outQ, now)
	if doneUnsent([]doneHit{{Code: "E9"}}) != nil {
		t.Error("tin gốc còn chờ gửi thì chưa phải là không có tin để sửa")
	}
	tg.set(func(_, text string) int { // mạng về, nhưng lần sửa đầu lại lỗi
		if strings.Contains(text, "✅") {
			return 503
		}
		return 200
	})
	outQ.step(tgTestCfg, now.Add(2*time.Hour)) // gửi tin gốc
	outQ.step(tgTestCfg, now.Add(2*time.Hour)) // sửa: lỗi
	if len(tg.all()) != 1 || len(outboxPeek()) != 1 {
		t.Fatalf("%q %+v", tg.all(), outboxPeek())
	}
	tg.set(nil)
	pump(outQ, now.Add(4*time.Hour))
	if len(tg.edits) != 1 || !strings.Contains(tg.edits[0], "✅") || len(outboxPeek()) != 0 {
		t.Errorf("phải sửa tin sau khi có mạng: %q", tg.edits)
	}
}

// Tắt máy ở từng bước của commitMsgs.
func TestCommitCrashPoints(t *testing.T) {
	defer botTestDir(t)()
	seen := newSeen()
	seen.Arrived["E1"] = 1
	it := newOutboxItem(outMsg{Text: "🟠 E1", Ref: "E1", To: []chatTarget{{chat: "42"}}})
	// chết sau khi ghi trạng thái, trước khi vào hàng đợi
	seen.Out = []outboxItem{it}
	saveSeen(seen)
	s2 := loadSeen()
	if replayMsgs(s2); len(outboxPeek()) != 1 || len(loadSeen().Out) != 0 {
		t.Fatal("mất tin")
	}
	// chết sau khi vào hàng đợi, trước khi dọn trạng thái
	saveSeen(seen)
	if replayMsgs(loadSeen()); len(outboxPeek()) != 1 {
		t.Error("nhân đôi tin")
	}
	// vòng quét lỗi lạ: lần đầu trả trạng thái về, lặp lại thì chấp nhận đi tiếp
	s := loadSeen()
	s.Arrived["E2"] = 2
	if undoPoll(s, 1); s.Arrived["E2"] != 0 || s.Arrived["E1"] != 1 {
		t.Error("phải quay về trạng thái đã ghi")
	}
	s.Arrived["E2"] = 2
	if undoPoll(s, 2); loadSeen().Arrived["E2"] != 2 {
		t.Error("lỗi lặp lại thì đi tiếp")
	}
}

const killMsgs = 400

// Tiến trình con cho TestKillAnywhere: "quét" từng xe, ghi nhớ và gửi tin.
func TestKillChild(t *testing.T) {
	dir, base := os.Getenv("KILL_DIR"), os.Getenv("KILL_TG")
	if dir == "" {
		t.Skip("chỉ chạy từ TestKillAnywhere")
	}
	exeDir, cfgPath, logPath, tgBase = dir, dir+"/config.json", dir+"/log", base
	sendBackoff = []time.Duration{20 * time.Millisecond}
	tgRetryStep = time.Millisecond
	seen := loadSeen()
	replayMsgs(seen)
	go func() {
		for {
			if did, w := outQ.step(tgTestCfg, time.Now()); !did {
				time.Sleep(min(w, 5*time.Millisecond))
			}
		}
	}()
	for i := len(seen.Arrived); i < killMsgs; i++ {
		code := fmt.Sprintf("E%03d", i)
		seen.Arrived[code] = time.Now().UnixMilli()
		commitMsgs(seen, []outMsg{{Text: "xe " + code, Ref: code, Kind: "den", To: []chatTarget{{chat: "42"}}}})
		time.Sleep(3 * time.Millisecond)
	}
	for outQ.busy() || len(outboxPeek()) > 0 {
		time.Sleep(5 * time.Millisecond)
	}
	fmt.Println("CHILD-DONE")
}

// Rút điện bất kỳ lúc nào (kill -9 lặp lại): mọi tin đều tới, tin trùng chỉ có khi chết đúng lúc đang gửi.
func TestKillAnywhere(t *testing.T) {
	tg := newFakeTG(t)
	dir := t.TempDir()
	rng := rand.New(rand.NewSource(7))
	kills := 0
	for try := 0; ; try++ {
		if try > 200 {
			t.Fatal("không xong")
		}
		cmd := exec.Command(os.Args[0], "-test.run", "^TestKillChild$", "-test.v")
		cmd.Env = append(os.Environ(), "KILL_DIR="+dir, "KILL_TG="+tgBase)
		out, _ := cmd.StdoutPipe()
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		tm := time.AfterFunc(time.Duration(60+rng.Intn(200))*time.Millisecond*time.Duration(1+try/40), func() { _ = cmd.Process.Kill() })
		b, _ := io.ReadAll(out)
		_ = cmd.Wait()
		tm.Stop()
		if strings.Contains(string(b), "CHILD-DONE") {
			break
		}
		kills++
	}
	n := map[string]int{}
	for _, g := range tg.all() {
		_, body, _ := strings.Cut(g, "|")
		n[body[strings.LastIndex(body, "xe "):]]++
	}
	dup := 0
	for i := 0; i < killMsgs; i++ {
		k := fmt.Sprintf("xe E%03d", i)
		if n[k] == 0 {
			t.Errorf("mất tin %s", k)
		}
		dup += max(0, n[k]-1)
	}
	t.Logf("tắt ngang %d lần: đủ %d tin, trùng %d", kills, killMsgs, dup)
	if kills < 5 || dup > kills {
		t.Errorf("tắt %d lần, trùng %d", kills, dup)
	}
}

func TestHTMLToPlain(t *testing.T) {
	if got := htmlToPlain("🚚 <b>A &amp; B</b> &lt;x&gt;"); got != "🚚 A & B <x>" {
		t.Errorf("got %q", got)
	}
}

type fakeTimeout struct{}

func (fakeTimeout) Error() string { return "Client.Timeout exceeded while awaiting headers" }
func (fakeTimeout) Timeout() bool { return true }

func TestIsTimeoutErr(t *testing.T) {
	if !isTimeoutErr(fakeTimeout{}) || !isTimeoutErr(errors.New("context deadline exceeded")) || isTimeoutErr(errors.New("connection refused")) {
		t.Error("nhận diện lỗi quá hạn chờ sai")
	}
}

func forgetSent(code string) []sentRef {
	l := peekSent(code)
	for _, r := range l {
		dropSent(code, r, time.Now())
	}
	return l
}
