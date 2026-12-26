package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"ghn-tele/inproto"
	"ghn-tele/stationpkg"
)

func TestGiveDriver(t *testing.T) {
	defer botTestDir(t)()
	hello, _, _, _ := rawTestSetup(t)
	oldPack := stationPack
	stationPack = func() (stationpkg.Pack, bool) { return stationpkg.Pack{}, false }
	defer func() { stationWG.Wait(); stationPack = oldPack }()
	_ = saveCfg(rawTestCfg())
	hello.Ver = fileMinVer
	data := []byte(strings.Repeat("0123456789", 100))
	const cut = 400
	mode := ""
	old := stationCall
	stationCall = func(a string, k inproto.Key, q inproto.Request, d time.Duration) (inproto.Reply, error) {
		if q.Op != inproto.OpFile {
			return old(a, k, q, d)
		}
		switch {
		case mode == "tắt":
			return inproto.Reply{Msg: "không thấy bộ driver"}, nil
		case mode == "đứt" && q.Part == 1:
			return inproto.Reply{}, inproto.ErrUnsure
		case mode == "thừa":
			return inproto.Reply{OK: true, Total: 10, Gz: data[:cut]}, nil
		}
		at := q.Part * cut
		return inproto.Reply{OK: true, Total: int64(len(data)), Sum: "s", Gz: data[at:min(at+cut, len(data))]}, nil
	}
	ask := func(q string) (string, []byte) {
		a, b := net.Pipe()
		go rawServe(b, time.Now())
		_, _ = io.WriteString(a, q)
		r := bufio.NewReader(a)
		line, _ := r.ReadString('\n')
		rest, _ := io.ReadAll(r)
		return line, rest
	}
	head := func(s string) (h inproto.DrvHead) { _ = json.Unmarshal([]byte(s), &h); return }

	var info inproto.RawInfo
	line, _ := ask(inproto.RawAsk)
	if _ = json.Unmarshal([]byte(line), &info); !info.OK || !info.Drv {
		t.Error(line)
	}
	line, body := ask(inproto.RawWant)
	if h := head(line); !h.OK || h.Size != int64(len(data)) || h.Sum != "s" || !bytes.Equal(body, data) {
		t.Error(line, len(body))
	}
	mode = "tắt"
	if line, _ = ask(inproto.RawWant); head(line).OK || !strings.Contains(line, "không thấy bộ driver") {
		t.Error(line)
	}
	mode = "đứt"
	if line, body = ask(inproto.RawWant); !head(line).OK || len(body) != cut {
		t.Error("đứt giữa chừng: đóng kết nối, tiện ích tự thấy thiếu", line, len(body))
	}
	mode = "thừa"
	if line, _ = ask(inproto.RawWant); head(line).OK {
		t.Error(line)
	}
	if len(rawQ.jobs) != 0 {
		t.Error("câu xin driver không được thành lệnh in")
	}
	hello.Ver = "1.12.1"
	line, _ = ask(inproto.RawAsk)
	info = inproto.RawInfo{}
	if _ = json.Unmarshal([]byte(line), &info); !info.OK || info.Drv || info.DrvMsg == "" {
		t.Error("trạm in cũ:", line)
	}
}
