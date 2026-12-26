package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"

	"ghn-tele/inproto"
)

func TestReceive(t *testing.T) {
	var z bytes.Buffer
	w := zip.NewWriter(&z)
	f, _ := w.Create("HPRT.inf")
	_, _ = f.Write([]byte("Class=Printer\r\n\"HPRT LPQ80\" = C\r\n"))
	_ = w.Close()
	sum := sha256.Sum256(z.Bytes())
	good := inproto.DrvHead{OK: true, Size: int64(z.Len()), Sum: hex.EncodeToString(sum[:])}
	send := func(h inproto.DrvHead, body []byte, want string) error {
		b, _ := json.Marshal(h)
		_, err := receive(bytes.NewReader(append(append(b, '\n'), body...)), t.TempDir(), want)
		return err
	}
	if err := send(good, z.Bytes(), "HPRT LPQ80"); err != nil {
		t.Fatal(err)
	}
	bad := good
	bad.Sum = "00"
	huge := good
	huge.Size = 1 << 40
	for name, c := range map[string]struct {
		h    inproto.DrvHead
		b    []byte
		want string
		say  string
	}{
		"đứt":         {good, z.Bytes()[:z.Len()-5], "HPRT LPQ80", "đứt giữa chừng"},
		"sai mã":      {bad, z.Bytes(), "HPRT LPQ80", "bị sai"},
		"cỡ lạ":       {huge, z.Bytes(), "HPRT LPQ80", "cỡ lạ"},
		"bot báo":     {inproto.DrvHead{Msg: "máy tắt"}, nil, "HPRT LPQ80", "máy tắt"},
		"khác driver": {good, z.Bytes(), "Zebra ZD220", "không có"},
	} {
		if err := send(c.h, c.b, c.want); err == nil || !strings.Contains(err.Error(), c.say) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := receive(strings.NewReader("abc"), t.TempDir(), ""); err == nil {
		t.Error("không phải bot")
	}
}

func TestTrimLog(t *testing.T) {
	if trimLog("ngắn") != "ngắn" {
		t.Error("ngắn thì giữ nguyên")
	}
	s := trimLog("đầu" + strings.Repeat("ạ", logHead+logTail) + "cuối")
	if len(s) > logHead+logTail+10 || !strings.HasPrefix(s, "đầu") || !strings.HasSuffix(s, "cuối") {
		t.Error(len(s))
	}
}
