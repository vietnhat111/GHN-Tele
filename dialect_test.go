package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestDialectVi(t *testing.T) {
	for in, want := range map[string]string{
		"Bót ngày ni số chi b":   "Bót ngày này số gì b",
		"bữa ni đánh con chi":    "hôm nay đánh con gì",
		"ca 2 răng rồi":          "ca 2 sao rồi",
		"xe MT_HU_01 tới mô rồi": "xe MT_HU_01 tới đâu rồi",
		"tối ni ai trực rứa":     "tối nay ai trực vậy",
		"chừ có xe mô không":     "giờ có xe nào không",
		"Ca ni ra răng?":         "ca này ra sao?",
		"chi tiền ăn trưa":       "chi tiền ăn trưa", // chi đứng 1 mình → giữ
		"đau răng quá":           "đau răng quá",
		"mô hình mới":            "mô hình mới",
		"chị Ni ơi":              "chị Ni ơi",
		"":                       "",
	} {
		if g := dialectVi(in); g != want && !(in == "Ca ni ra răng?" && g == "Ca này ra sao?") {
			t.Errorf("dialectVi(%q) = %q, muốn %q", in, g, want)
		}
	}
}

// đúng câu trong nhóm: xin số may mắn, không phải hỏi xe
func TestDialectLuckyNotXe(t *testing.T) {
	now := time.Date(2026, 12, 8, 11, 44, 0, 0, time.Local)
	q := dialectVi("Bót ngày ni số chi b")
	if !wantsLucky(q, now) || luckyBlock(q, "Duy", now) == "" {
		t.Errorf("«%s» phải là xin số may mắn", q)
	}
	if _, _, ok := xeMatch(Config{}, q, xeSnap(now), now); ok {
		t.Errorf("«%s» không phải hỏi tình hình xe", q)
	}
	if _, sel, ok := xeMatch(Config{}, dialectVi("ca 3 răng rồi"), xeSnap(now), now); !ok || sel.Ca != 3 {
		t.Error("«ca 3 răng rồi» là hỏi tình hình ca 3")
	}
	if trucAnswer(testRoster(), dialectVi("tối ni ai trực rứa"), now) == "" {
		t.Error("«tối ni ai trực rứa» là hỏi lịch trực")
	}
}

func TestReplyContext(t *testing.T) {
	g := replyContext("35 · 13 · 39 — vì 35 là giờ\n“cái gì cũng có thể tới”", true, "")
	if !strings.Contains(g, "TIN CỦA CHÍNH EM") || !strings.Contains(g, "«35 · 13 · 39 — vì 35 là giờ “cái gì cũng có thể tới”»") || !strings.Contains(g, "KHÔNG tự kể tình hình xe") {
		t.Errorf("trả lời tin bot:\n%s", g)
	}
	if g := replyContext("đi chơi gái lub", false, "Duy"); !strings.HasPrefix(g, "[ĐANG TRẢ LỜI TIN CỦA Duy: «đi chơi gái lub»]") {
		t.Error(g)
	}
	if replyContext("  ", true, "") != "" || replyContextOf(&tgIncoming{}) != "" {
		t.Error("không có tin được trả lời → rỗng")
	}
	if len([]rune(replyContext(strings.Repeat("a ", 600), true, ""))) > 900 {
		t.Error("trích tin dài phải cắt ngắn")
	}
}

func TestLuckyAskPhrases(t *testing.T) {
	now := time.Date(2026, 12, 10, 13, 57, 0, 0, time.Local)
	for q, want := range map[string]bool{
		"Cho anh số coi": true, "cho em số đi": true, "xin anh con số": true, "số coi bot": true, "số đi bot": true,
		"số nào đẹp": true, "bot phán số": true, "cho tui xin số": true, "số hôm nay": true,
		"cho anh số điện thoại tài xế xe MT": false, "cho anh số kiện xe MT": false, "biển số xe MT": false,
		"số bao xe QB": false, "cho anh số tài khoản": false, "xe MT tới chưa": false, "ca 2 thế nào": false,
	} {
		if g := wantsLucky(dialectVi(q), now); g != want {
			t.Errorf("wantsLucky(%q) = %v, muốn %v", q, g, want)
		}
	}
	if luckyBlock("Cho anh số coi", "Duy", now) == "" {
		t.Error("«Cho anh số coi» phải có khối số may mắn cho AI")
	}
}

func TestPackDownloadRetry(t *testing.T) {
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "getFile") {
			_, _ = w.Write([]byte(`{"ok":true,"result":{"file_path":"x.ghnupd"}}`))
			return
		}
		n++
		if n < 3 { // 2 lần đầu mạng hỏng
			w.WriteHeader(502)
			return
		}
		_, _ = w.Write([]byte("PACK"))
	}))
	defer srv.Close()
	old := tgBase
	tgBase = srv.URL
	defer func() { tgBase = old }()
	var tries []int
	b, err := tgDownloadRetryWait("T", "F", 100, 0, func(try int, err error) { tries = append(tries, try) })
	if err != nil || string(b) != "PACK" || len(tries) != 2 || tries[1] != 3 {
		t.Fatalf("thử lại tới khi được: %q %v %v", b, err, tries)
	}
	if g := friendlyNetErr(errors.New("context deadline exceeded (Client.Timeout or context cancellation while reading body)")); g != "mạng chậm, tải quá lâu" {
		t.Error(g)
	}
}
