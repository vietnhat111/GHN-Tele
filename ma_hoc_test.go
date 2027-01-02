package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func maTeach(t *testing.T, data string) {
	t.Helper()
	if err := maEdit(func(r *maRules) error { _, err := maLearn(r, data); return err }); err != nil {
		t.Fatal(data, err)
	}
}

// Chưa dạy thì mã có đuôi chữ không phải mã đơn; dạy xong thì in, tra, danh sách, AI đều nhận; bỏ thì hết.
func TestMaTail(t *testing.T) {
	defer botTestDir(t)()
	const code = "GRLTST01_PR"
	if orderCode(code, true) != "" || codeShape(code) || oneCode(code) != "" {
		t.Fatal("chưa dạy mà đã nhận")
	}
	if _, _, err := intemArgs([]string{code}); err == nil {
		t.Error("chưa dạy: /in phải báo không giống mã đơn")
	}
	if idea := maGuess("grltst01_pr"); idea.Tail != "PR" {
		t.Fatalf("%+v", idea)
	}
	text, keys := maCommand([]string{code})
	if !strings.Contains(text, "đuôi <b>_PR</b>") || strings.Join(keyData(keys), ",") != "ma:t:PR,ma:x" {
		t.Error(text, keyData(keys))
	}
	if len(maGet().Tails) != 0 {
		t.Fatal("chưa bấm ✅ mà đã nhớ")
	}
	maTeach(t, "t:PR")
	if orderCode(code, false) != code || oneCode(code) != code || !codeSure(code) || codeFault(code) != "" || coreOf(code) != "GRLTST01" {
		t.Error("dạy rồi mà chưa nhận", orderCode(code, false), oneCode(code))
	}
	if c, _, err := intemArgs([]string{"grltst01_pr", "GRLTST02_1"}); err != nil || strings.Join(c, " ") != "GRLTST01_PR GRLTST02" {
		t.Error(c, err)
	}
	if l, ok := listParse("GRLTST01_PR GRLTST02\nGRLTST03_PR", false); !ok || strings.Join(l.Codes, " ") != "GRLTST01_PR GRLTST02 GRLTST03_PR" {
		t.Error(l, ok)
	}
	if c := orderCodesIn("đơn GRLTST01_PR giao chưa"); len(c) != 1 || c[0] != code {
		t.Error(c)
	}
	if orderCode("GRLTST0_PR", false) != "" && codeSure("GRLTST0_PR") { // lõi thiếu ký tự vẫn bị soát
		t.Error("lõi sai mà vẫn chắc")
	}
	if orderCode("GRLTST01_XY", true) != "" {
		t.Error("đuôi chưa dạy")
	}
	if s := maChange(true, "PR"); !strings.Contains(s, "bỏ đuôi khi hỏi GHN") || orderCode(code, false) != "GRLTST01" {
		t.Error(s, orderCode(code, false))
	}
	if !strings.Contains(maListText(maGet()), "đuôi <b>_PR</b> (bỏ đuôi khi hỏi GHN)") {
		t.Error(maListText(maGet()))
	}
	if s := maChange(false, "PR"); !strings.Contains(s, "Đã bỏ") || orderCode(code, true) != "" {
		t.Error(s)
	}
	if !strings.Contains(maChange(false, "PR"), "chưa được dạy") {
		t.Error("bỏ thứ chưa dạy")
	}
	if strings.Contains(scrubQuery("tra GRLTST01_PR giúp"), "GRLTST01") {
		t.Error("mã đơn có đuôi chữ lọt ra câu tìm trên mạng")
	}
}

func TestMaHead(t *testing.T) {
	defer botTestDir(t)()
	const code = "ABCD0000000000000001" // 20 ký tự: dài hơn mức bot vốn nhận
	if codeShape(code) || oneCode("XYZ000000001") != "" {
		t.Fatal("chưa dạy")
	}
	idea := maGuess(code)
	if idea.Head != (codeForm{Head: "ABCD", Len: 20, Numbers: true}) {
		t.Fatalf("%+v", idea)
	}
	_, keys := maCommand([]string{code})
	if keyData(keys)[0] != "ma:h:ABCD:20:1" {
		t.Error(keyData(keys))
	}
	maTeach(t, "h:ABCD:20:1")
	if oneCode(code) != code || codeFault(code[:19]) != "thiếu 1 ký tự" || codeFault("ABCD000000000000000X") != "lẫn chữ trong dãy số" {
		t.Error(oneCode(code), codeFault(code[:19]))
	}
	if _, ok := listParse(code+" GRLTST01", false); !ok {
		t.Error("danh sách")
	}
	for data, want := range map[string]string{"h:GRX:10:0": "đụng", "h:AB:30:0": "không đọc", "h:A1:10:0": "không đọc", "t:12": "không đọc", "t:ABCDE": "không đọc", "z": "không đọc", "h:ABCD:20:1": "đụng"} {
		err := maEdit(func(r *maRules) error { _, err := maLearn(r, data); return err })
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Error(data, err)
		}
	}
	for sample, want := range map[string]string{
		"GRLTST01": "hiểu sẵn", "GRLTST012": "đang biết mã bắt đầu bằng <b>GR</b>", "12345678": "chữ cái đầu", "AB1": "dài 3", "A_B C": "chỉ gồm",
		"GRLTST01_12": "hiểu sẵn", "GRLTST01_ABCDE": "dài tối đa", "KHONGPHAI_PR": "chưa coi là mã đơn", "QWERTYUIOP": "toàn chữ",
	} {
		if idea := maGuess(sample); !strings.Contains(idea.Note, want) || idea.Tail != "" || idea.Head.Head != "" {
			t.Errorf("%q → %+v", sample, idea)
		}
	}
	if s := maChange(false, "ABCD"); !strings.Contains(s, "Đã bỏ dạng") || codeShape(code) {
		t.Error(s)
	}
	if text, _ := maCommand(nil); !strings.Contains(text, "chưa dạy thêm") || !strings.Contains(text, "<b>VNGH</b> + 11 số") {
		t.Error(text)
	}
}

// Nút ✅ chỉ chủ app bấm mới nhớ; người khác bấm thì không có gì đổi.
func TestMaCallbackOwnerOnly(t *testing.T) {
	cfg := newPrivRig(t).cfg
	if cfg.TelegramPersonal != "42" {
		t.Fatal("bài thử cần chủ app là 42")
	}
	press := func(who, data string) {
		handleCallback(cfg, &tgCallback{ID: "1", From: user(who), Data: data, Message: &tgIncoming{MessageID: 88, Chat: tgChat{ID: json.RawMessage(`"-100"`)}}}, time.Now())
	}
	press("7", maPrefix+"t:PR")
	if len(maGet().Tails) != 0 {
		t.Fatal("người lạ bấm mà bot nhớ")
	}
	press("42", maPrefix+"x")
	if len(maGet().Tails) != 0 {
		t.Fatal("bấm Thôi mà bot nhớ")
	}
	press("42", maPrefix+"t:PR")
	if r := maGet(); len(r.Tails) != 1 || r.Tails[0].Tail != "PR" || orderCode("GRLTST01_PR", false) == "" {
		t.Fatalf("%+v", r)
	}
}
