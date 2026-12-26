package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"ghn-tele/inproto"
)

func TestSendDriver(t *testing.T) {
	data := bytes.Repeat([]byte("driver!"), (2*inproto.RawChunk+100)/7)
	m := &fakeMachine{}
	s := newStation(m, settings{Printer: "TEM", Paired: true}, func(kind, string, string) {})
	put := func() { m.pack = filepath.Join(t.TempDir(), "a.zip"); _ = os.WriteFile(m.pack, data, 0o600) }
	ask := func(job string, part int) inproto.Reply {
		return s.handle(inproto.Request{Op: inproto.OpFile, Job: job, Part: part})
	}
	if r := ask("a", 0); r.OK || r.Msg == "" {
		t.Error("không gói được thì báo", r)
	}
	put()
	var got []byte
	sum := sha256.Sum256(data)
	for part := 0; part < 3; part++ {
		r := ask("a", part)
		if !r.OK || r.Total != int64(len(data)) || r.Sum != hex.EncodeToString(sum[:]) {
			t.Fatal(part, r.Msg, r.Total)
		}
		got = append(got, r.Gz...)
	}
	if !bytes.Equal(got, data) {
		t.Error("ghép lại khác bản gốc")
	}
	if _, err := os.Stat(m.pack); err == nil {
		t.Error("gửi xong phải xoá tệp tạm")
	}
	if ask("a", 1).OK {
		t.Error("đã xong thì hết phiên")
	}
	put()
	if !ask("b", 0).OK || ask("c", 1).OK || ask("b", 9).OK {
		t.Error("sai phiên / sai khúc")
	}
	if r := s.handle(inproto.Request{Op: inproto.OpMode}); !r.OK || string(r.Mode) != "cài đặt" || r.Probe.Set.H != 825 {
		t.Error("cài đặt in", r)
	}
	if m.pack = ""; s.handle(inproto.Request{Op: inproto.OpMode}).OK {
		t.Error("không đọc được thì báo")
	}
	if ask("b", 1).OK {
		t.Error("sai khúc thì bỏ phiên")
	}
}
