package main

import (
	"encoding/json"
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	"ghn-tele/inproto"
	"ghn-tele/temcheck"
)

func TestCheckCommand(t *testing.T) {
	defer botTestDir(t)()
	hello, _, _, tele := rawTestSetup(t)
	oldPack, oldProbe, oldPrint, oldPort := stationPack, temProbe, temPrint, portOpen
	stationPack = noPack
	defer func() {
		stationWG.Wait()
		rawTellWG.Wait()
		stationPack, temProbe, temPrint, portOpen = oldPack, oldProbe, oldPrint, oldPort
	}()
	cfg := rawTestCfg()
	_ = saveCfg(cfg)
	hello.Ver = "1.14.0"
	look := temcheck.Look{Drv: "HPRT LPQ80", To: "127.0.0.1:47881", State: "Normal", Spooler: "Running"}
	size, open := 800, true
	var bad error
	temProbe = func() (temcheck.Look, int, int, error) { return look, size, size, bad }
	portOpen = func() bool { return open }
	next := func() string {
		select {
		case s := <-tele:
			return s
		case <-time.After(5 * time.Second):
			t.Fatal("không thấy tin")
			return ""
		}
	}
	if s := checkCommand(cfg, []string{"tra"}, true); s != "" {
		t.Error(s)
	}
	if s := next(); !strings.Contains(s, checkBtn) || strings.Count(s, "✅") != 5 {
		t.Error(s)
	}
	if s := checkCommand(cfg, nil, false); !strings.Contains(s, "/in kiemtra thu") {
		t.Error("trong nhóm không có nút", s)
	}
	temPrint = func() error {
		j := rawTestJob("tem", time.Now())
		j.tem = 1
		rawQ.push(j)
		rawStep(cfg, time.Now())
		return nil
	}
	if s := checkCommand(cfg, []string{"thu"}, true); !strings.Contains(s, "đang in thử") {
		t.Error(s)
	}
	if s := next(); !strings.Contains(s, "✅ In thử") || !strings.Contains(s, "đã ra máy in") {
		t.Error(s)
	}
	rawTellWG.Wait()
	printed := false
	temPrint = func() error { printed = true; return nil }
	open = false
	checkPrint(cfg)
	if s := next(); !strings.Contains(s, "Khởi động lại bot") || printed {
		t.Error("chặng hỏng thì không in thử", s)
	}
	rawTellWG.Wait()
	open, size = true, 1000
	if s := checkCommand(cfg, nil, true); !strings.Contains(s, "100 x 100") {
		t.Error(s)
	}
	if bad = errors.New("hỏng"); !strings.Contains(checkCommand(cfg, nil, true), "hỏng") {
		t.Error("không xem được thì báo")
	}
}

func TestTakeReport(t *testing.T) {
	defer botTestDir(t)()
	rawTestSetup(t)
	_ = saveCfg(rawTestCfg())
	var name, body, caption string
	var fail error
	old := tgSendDoc
	defer func() { tgSendDoc = old }()
	tgSendDoc = func(_, _, n string, data []byte, c string) error {
		name, body, caption = n, string(data), c
		return fail
	}
	send := func(r inproto.RawReport) bool {
		a, b := net.Pipe()
		go rawServe(b, time.Now())
		defer a.Close()
		_, _ = a.Write([]byte(inproto.RawLog))
		d := json.NewDecoder(a)
		var h inproto.DrvHead
		if d.Decode(&h) != nil || !h.OK {
			return false
		}
		_ = json.NewEncoder(a).Encode(r)
		h = inproto.DrvHead{}
		return d.Decode(&h) == nil && h.OK
	}
	reset := func() { reportGate.mu.Lock(); reportGate.last = time.Time{}; reportGate.mu.Unlock() }
	reset()
	r := inproto.RawReport{Ver: "1.4.0", Driver: "HPRT LPQ80", Err: "DRV <0x80070490>", Log: "dòng 1\ndòng 2"}
	if !send(r) || name != reportName || !strings.Contains(body, "dòng 2") || !strings.Contains(caption, "&lt;0x80070490&gt;") {
		t.Error(name, body, caption)
	}
	if send(r) {
		t.Error("gửi dồn dập phải chặn")
	}
	reset()
	if send(inproto.RawReport{}) {
		t.Error("thiếu câu lỗi")
	}
	reset()
	if fail = errors.New("mất mạng"); send(r) {
		t.Error("Telegram chưa nhận thì không được nói đã gửi")
	}
	reset()
	if len(rawQ.jobs) != 0 {
		t.Error("không được thành lệnh in")
	}
}
