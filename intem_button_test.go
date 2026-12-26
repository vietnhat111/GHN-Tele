package main

import (
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"ghn-tele/inproto"
	"ghn-tele/stationpkg"
)

// tgTap: Telegram giả, ghi lại mọi lời gọi "phương thức|nội dung".
func tgTap(t *testing.T) func() string {
	var mu sync.Mutex
	var b strings.Builder
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		b.WriteString(r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:] + "|" + string(body) + "\n")
		mu.Unlock()
		_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":77}}`))
	}))
	old := tgBase
	tgBase = srv.URL
	t.Cleanup(func() { tgBase = old; srv.Close() })
	return func() string { mu.Lock(); defer mu.Unlock(); return b.String() }
}

func soon(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for i := 0; i < 500; i++ {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("chờ mãi không thấy: " + what)
}

func keyData(m map[string]interface{}) []string {
	j, _ := json.Marshal(m)
	var out []string
	for _, f := range regexp.MustCompile(`"callback_data":"([^"]+)"`).FindAllStringSubmatch(string(j), -1) {
		out = append(out, f[1])
	}
	return out
}

func TestTemButtonFlow(t *testing.T) {
	defer botTestDir(t)()
	_, photos, _ := intemTestSetup(t)
	got, reply := stationTestSetup(t)
	log := tgTap(t)
	sealed, _ := sealSecret("ABCDEFGHJKLM")
	cfg := Config{TelegramToken: "T", TelegramPersonal: "42", Session: "S", LocationID: "1", StationKey: sealed, StationAddr: "10.0.0.7:" + inproto.Port, PrintPaper: true}
	_ = saveCfg(cfg)
	if r := intemReply(cfg, ownerAt("42"), []string{"GRL7AAAA"}, time.Now()); r != "" || len(*got) != 0 {
		t.Fatalf("chưa bấm nút thì chưa in: %q %d", r, len(*got))
	}
	<-photos
	d := keyData(intemTestKeys)
	if len(d) != 1 {
		t.Fatal(d)
	}
	press := func(data, from string) string {
		toast := ""
		temCallback(cfg, &tgCallback{From: user(from), Data: data, Message: &tgIncoming{MessageID: 5, Chat: tgChat{ID: json.RawMessage("42")}}},
			func(s string) { toast = s }, time.Now())
		return toast
	}
	if m := press(d[0], "99"); !strings.Contains(m, "Chưa được mở quyền") || len(*got) != 0 {
		t.Error("người khác không được in:", m)
	}
	press(d[0], "42")
	soon(t, "nút đổi sang đã in", func() bool { return strings.Contains(log(), "Đã in 1 tờ") })
	if len(*got) != 1 || (*got)[0].Label != "GRL7AAAA" || strings.Contains(log(), "sendMessage|") {
		t.Errorf("%d %s", len(*got), log())
	}
	if m := press(d[0], "42"); m != temStale || len(*got) != 1 {
		t.Error("bấm lại nút cũ không được in thêm:", m)
	}
	// hết giấy → nút trở lại, có lời báo, bấm lại được
	*reply = inproto.Reply{Msg: "máy in hết giấy"}
	again := strings.TrimSuffix(d[0], "0") + "1"
	press(again, "42")
	soon(t, "báo hết giấy", func() bool { return strings.Contains(log(), "hết giấy") })
	*reply = inproto.Reply{OK: true}
	soon(t, "nút dùng lại được", func() bool { return press(again, "42") == "🖨 Đang in…" })
	soon(t, "in thêm tờ", func() bool { return strings.Contains(log(), "Đã in 2 tờ") })
	if m := press("tem:mat-1:0:0", "42"); m != temExpired {
		t.Error(m)
	}
}

func TestTemCard(t *testing.T) {
	c := &temCard{Shots: []temShot{{code: "A"}, {code: "B"}, {code: "C"}}, Copies: []int{0, 1, 0}}
	if p := c.pick(temAll); len(p) != 2 || p[1] != 2 {
		t.Error("in các tem còn lại", p)
	}
	j, _ := json.Marshal(c.keyboard("x"))
	if s := string(j); !strings.Contains(s, "In 2 tem còn lại") || !strings.Contains(s, "✅ B") || !strings.Contains(s, "tem:x:het:1") {
		t.Error(s)
	}
	c.Copies = []int{1, 1, 1}
	if len(c.pick(temAll)) != 3 || c.pick("9") != nil || c.pick("x") != nil {
		t.Error("pick")
	}
	// giới hạn ảnh giữ trong bộ nhớ, thẻ mới nhất luôn còn
	now := time.Now()
	var last string
	for i := 0; i < temImgMax+10; i++ {
		last = temPut([]temShot{{code: "Z"}}, now.Add(time.Duration(i)*time.Second))
	}
	temMu.Lock()
	n, ok := len(temCards), temCards[last] != nil
	temMu.Unlock()
	if n > temImgMax || !ok {
		t.Error(n, ok)
	}
}

func TestIntemAlbumButtons(t *testing.T) {
	defer botTestDir(t)()
	_, photos, _ := intemTestSetup(t)
	stationTestSetup(t)
	log := tgTap(t)
	sealed, _ := sealSecret("ABCDEFGHJKLM")
	cfg := Config{TelegramToken: "T", TelegramPersonal: "42", Session: "S", LocationID: "1", StationKey: sealed}
	intemReply(cfg, ownerAt("42"), []string{"GRL7AAAA", "GRL7BBBB"}, time.Now())
	<-photos
	if intemTestKeys != nil || !strings.Contains(log(), "In cả 2 tem") {
		t.Error("album: nút phải ở tin riêng", log())
	}
	// anh em trong nhóm (đã /in nhom bat) cũng có nút in, bấm được
	intemTestKeys = nil
	cfg.PrintGroup = true
	intemReply(cfg, intemWho{chat: chatTarget{chat: "-100"}, inTeam: true}, []string{"GRL7CCCC"}, time.Now().Add(time.Minute))
	<-photos
	d := keyData(intemTestKeys)
	if len(d) != 1 {
		t.Fatal("nhóm phải có nút in", d)
	}
	cfg.TelegramChat = "-100"
	press := func(chat string) (toast string) {
		temCallback(cfg, &tgCallback{From: user("99"), Data: d[0], Message: &tgIncoming{MessageID: 5, Chat: tgChat{ID: json.RawMessage(chat)}}},
			func(s string) { toast = s }, time.Now())
		return
	}
	if m := press("-200"); !strings.Contains(m, "Chưa được mở quyền") {
		t.Error("nhóm khác:", m)
	}
	if m := press("-100"); m != "🖨 Đang in…" {
		t.Error("nhóm kho:", m)
	}
	soon(t, "in xong", func() bool { return strings.Contains(log(), "Đã in 1 tờ") })
}

func TestStationUpgradeFlow(t *testing.T) {
	defer botTestDir(t)()
	log := tgTap(t)
	_, priv, _ := ed25519.GenerateKey(nil)
	p, _ := stationpkg.Make(priv, "1.2.0", []byte("exe"))
	oldP, oldC, oldS := stationPack, stationCall, stationSleep
	defer func() { stationPack, stationCall, stationSleep = oldP, oldC, oldS }()
	stationPack = func() (stationpkg.Pack, bool) { return p, true }
	stationSleep = func(time.Duration) {}
	ver, sent, fail := "1.1.0", 0, ""
	stationCall = func(_ string, _ inproto.Key, q inproto.Request, _ time.Duration) (inproto.Reply, error) {
		if q.Op == inproto.OpNew {
			sent++
			if fail != "" {
				return inproto.Reply{Msg: fail}, nil
			}
			ver = q.Ver
			return inproto.Reply{OK: true, Ver: "1.1.0"}, nil
		}
		if sent == 0 && q.Op == inproto.OpPrint {
			return inproto.Reply{}, errors.New("x")
		}
		return inproto.Reply{OK: true, Ver: ver}, nil
	}
	sealed, _ := sealSecret("ABCDEFGHJKLM")
	cfg := Config{TelegramToken: "T", TelegramPersonal: "42", StationKey: sealed, StationAddr: "x:1"}
	now := time.Now()
	fail = "chạy thử không được"
	stationUpLast, stationUpSaid = time.Time{}, ""
	stationLook(cfg, now)
	stationLook(cfg, now.Add(time.Minute)) // còn trong lúc nghỉ
	if sent != 1 || !strings.Contains(log(), "chạy thử không được") {
		t.Fatal(sent, log())
	}
	fail = ""
	stationLook(cfg, now.Add(time.Hour))
	if sent != 2 || !strings.Contains(log(), "đã tự lên bản") {
		t.Fatal(sent, log())
	}
	stationLook(cfg, now.Add(2*time.Hour)) // đã mới
	ver = ""                               // bản 1.0.0 không tự nâng được
	stationLook(cfg, now.Add(3*time.Hour))
	if sent != 2 {
		t.Error("không được gửi thừa", sent)
	}
}

// Bản nhúng trong bot (nếu có) phải đúng chữ ký phát hành và đúng số bản đang viết trong mã nguồn.
func TestEmbeddedStation(t *testing.T) {
	p, ok := stationPack()
	if !ok {
		t.Skip("chưa chạy build-station.sh")
	}
	if _, err := stationpkg.Open(p, stationpkg.PubKey); err != nil {
		t.Fatal(err)
	}
	src, _ := os.ReadFile("tramin/station.go")
	if !strings.Contains(string(src), `const version = "`+p.Version+`"`) {
		t.Errorf("bản nhúng %s cũ hơn mã nguồn — chạy lại build-station.sh", p.Version)
	}
}

func noPack() (stationpkg.Pack, bool) { return stationpkg.Pack{}, false }
