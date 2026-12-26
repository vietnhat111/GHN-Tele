package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ghn-tele/inproto"
)

func TestNhanParse(t *testing.T) {
	for in, want := range map[string]struct {
		big, icon string
		copies    int
		warn      bool
	}{
		"dễ vỡ":              {"DỄ VỠ", "ly", 1, true},
		"de vo x3":           {"DỄ VỠ", "ly", 3, true},
		"hàng dễ vỡ":         {"HÀNG DỄ VỠ", "ly", 1, true},
		"hang kenh":          {"HÀNG KỀNH", "kenh", 1, true},
		"kệ b2 X5":           {"B2", "ke", 5, false},
		"TUYẾN 03":           {"03", "xe", 1, false},
		"ca 2":               {"2", "cho", 1, false},
		"kính vỡ cẩn thận":   {"KÍNH VỠ CẨN THẬN", "ly", 1, true},
		"không tắt máy này":  {"KHÔNG TẮT MÁY NÀY", "cam", 1, true},
		"vỏ xe":              {"VỎ XE", "hop", 1, false},
		"kệ để đồ ăn anh em": {"KỆ ĐỂ ĐỒ ĂN ANH EM", "hop", 1, false},
		"x5":                 {"X5", "hop", 1, false},
		"lồng hoàn x999":     {"LỒNG HOÀN", "hoan", nhanCopyMax, false},
	} {
		l, n, ok := nhanParse(strings.Fields(in))
		if !ok || l.Big != want.big || l.Icon != want.icon || n != want.copies || l.Warn != want.warn {
			t.Errorf("%q → %+v %d %v", in, l, n, ok)
		}
		if nhanIcons[l.Icon] == "" || l.Say == "" || l.Mood == "" {
			t.Errorf("%q thiếu hình hoặc lời", in)
		}
	}
	if _, _, ok := nhanParse([]string{strings.Repeat("Ấ", nhanTextMax+1)}); ok {
		t.Error("quá dài")
	}
}

func TestNhanHTMLSafe(t *testing.T) {
	l, _, _ := nhanParse([]string{`<script>alert(1)</script>`, `"&`})
	for s := 1; s <= len(nhanStyles); s++ {
		h := nhanHTML(l, s, time.Now())
		if strings.Contains(strings.ToUpper(h), "<SCRIPT>ALERT") {
			t.Error("chữ gõ vào phải được thoát, kiểu", s)
		}
		if strings.Contains(h, "%!") || !strings.Contains(h, "base64,d09G") {
			t.Error("trang vẽ hỏng, kiểu", s)
		}
	}
	if u := fileURL("/tmp/a b.html"); u != "file:///tmp/a%20b.html" {
		t.Error(u)
	}
}

func nhanTestSetup(t *testing.T) (edits chan string) {
	oldS, oldE := nhanSnap, nhanEdit
	edits = make(chan string, 9)
	nhanSnap = func(link string) ([]byte, error) {
		return pngOf(nhanWinW*nhanScale, nhanWinH*nhanScale, image.Rect(100, 100, 900, 900)), nil
	}
	nhanEdit = func(_, _ string, _ int, img []byte, caption string, keys map[string]interface{}) error {
		intemTestKeys = keys
		edits <- caption
		return nil
	}
	t.Cleanup(func() { nhanSnap, nhanEdit = oldS, oldE })
	return
}

func TestNhanFlow(t *testing.T) {
	defer botTestDir(t)()
	_, photos, _ := intemTestSetup(t)
	got, reply := stationTestSetup(t)
	edits := nhanTestSetup(t)
	log := tgTap(t)
	oldP := stationPack
	stationPack = noPack
	defer func() { stationWG.Wait(); stationPack = oldP }()
	sealed, _ := sealSecret("ABCDEFGHJKLM")
	cfg := Config{TelegramToken: "T", TelegramPersonal: "42", StationKey: sealed, StationAddr: "10.0.0.7:" + inproto.Port}
	_ = saveCfg(cfg)
	press := func(data, from string) (toast string) {
		nhanCallback(loadCfg(), &tgCallback{From: user(from), Data: data, Message: &tgIncoming{MessageID: 5, Chat: tgChat{ID: json.RawMessage("42")}}},
			func(s string) { toast = s }, time.Now())
		return
	}
	find := func(suffix string) string {
		for _, d := range keyData(intemTestKeys) {
			if strings.HasSuffix(d, ":"+suffix) {
				return d
			}
		}
		t.Fatalf("không có nút %s trong %v", suffix, keyData(intemTestKeys))
		return ""
	}
	// bảng mẫu
	if r := intemReply(cfg, ownerAt("42"), []string{"chữ"}, time.Now()); r != "" || !strings.Contains(log(), "nhan:mau:0") {
		t.Fatal(r, log())
	}
	// gõ chữ riêng, 2 tờ
	if r := intemReply(cfg, ownerAt("42"), []string{"chu", "dễ", "vỡ", "x2"}, time.Now()); r != "" || len(*got) != 0 {
		t.Fatal("chưa bấm thì chưa in", r)
	}
	if c := <-photos; !strings.Contains(c, "DỄ VỠ") {
		t.Error(c)
	}
	k4, in0, plus := find("k4"), find("in0"), find("cong")
	if m := press(in0, "99"); !strings.Contains(m, "Chưa được mở quyền") || len(*got) != 0 {
		t.Error(m)
	}
	press(k4, "42")
	if c := <-edits; !strings.Contains(c, "Con dấu") {
		t.Error(c)
	}
	soon(t, "nhớ kiểu", func() bool { return loadCfg().NhanStyle == 4 })
	soon(t, "bấm tăng tờ", func() bool { return press(plus, "42") == "" })
	press(in0, "42")
	soon(t, "in xong", func() bool { return strings.Contains(log(), "Đã in 3") })
	if len(*got) != 3 || (*got)[0].Label != "DỄ VỠ" || len((*got)[0].PNG) == 0 {
		t.Errorf("%d", len(*got))
	}
	if m := press(in0, "42"); m != temStale || len(*got) != 3 {
		t.Error("bấm lại nút cũ:", m)
	}
	if len(loadSoIn()) != 0 {
		t.Error("nhãn không được lẫn vào sổ mã đơn")
	}
	// hết giấy
	*reply = inproto.Reply{Msg: "máy in hết giấy"}
	press(strings.TrimSuffix(in0, "in0")+"in3", "42")
	soon(t, "báo hết giấy", func() bool { return strings.Contains(log(), "in được 0/3 tờ") })
	// mẫu bấm sẵn, mở ra kiểu dùng lần trước
	press("nhan:mau:2", "42")
	if c := <-photos; !strings.Contains(c, "HÀNG KỀNH") || !strings.Contains(c, "Con dấu") {
		t.Error(c)
	}
	if m := press("nhan:cu-1:in0", "42"); !strings.Contains(m, "hết hạn") {
		t.Error(m)
	}
}

func TestNhanEditFailsKeepsOldStyle(t *testing.T) {
	defer botTestDir(t)()
	intemTestSetup(t)
	nhanTestSetup(t)
	tgTap(t)
	nhanEdit = func(string, string, int, []byte, string, map[string]interface{}) error { return errors.New("x") }
	c := &nhanCard{Label: nhanPresets[0], Style: 1, Copies: 1, Imgs: map[int][]byte{1: {1}}, At: time.Now(), Busy: true}
	n := &nhanJob{cfg: Config{TelegramToken: "T"}, to: chatTarget{chat: "42"}, id: nhanPut(c), c: c}
	n.restyle(3)
	if c.Style != 1 || c.Busy {
		t.Error("ảnh chưa đổi thì in vẫn phải ra kiểu đang hiện", c.Style)
	}
}

func TestNhanCardsLimited(t *testing.T) {
	for i := 0; i < nhanCardMax+5; i++ {
		nhanPut(&nhanCard{At: time.Now().Add(time.Duration(i) * time.Second)})
	}
	nhanMu.Lock()
	defer nhanMu.Unlock()
	if len(nhanCards) > nhanCardMax {
		t.Error(len(nhanCards))
	}
}

// Vẽ thật bằng Chrome: GHN_TEST_CHROME=/usr/bin/google-chrome NHAN_OUT=/tmp/nhan go test -run NhanReal
func TestNhanReal(t *testing.T) {
	if os.Getenv("GHN_TEST_CHROME") == "" {
		t.Skip("chưa đặt GHN_TEST_CHROME")
	}
	defer botTestDir(t)()
	snapExtra = []string{"--no-sandbox"}
	defer func() { snapExtra = nil }()
	for i, s := range strings.Split(os.Getenv("NHAN_TEXT"), "|") {
		l, _, _ := nhanParse(strings.Fields(s))
		for k := 1; k <= len(nhanStyles); k++ {
			b, err := nhanRender(l, k, time.Now())
			if err != nil {
				t.Fatal(err)
			}
			img, err := png.Decode(bytes.NewReader(b))
			if err != nil || img.Bounds().Dx() != nhanSize*nhanScale {
				t.Fatal(err)
			}
			_ = os.WriteFile(filepath.Join(os.Getenv("NHAN_OUT"), string(rune('a'+i))+string(rune('0'+k))+".png"), b, 0o600)
		}
	}
}
