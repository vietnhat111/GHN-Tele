package main

import (
	"errors"
	"strings"
	"testing"
	"time"

	"ghn-tele/inproto"
)

func TestStationListen(t *testing.T) {
	defer botTestDir(t)()
	log := tgTap(t)
	old := stationCall
	defer func() { stationCall = old }()
	var acks []int64
	reply, err := inproto.Reply{OK: true, PC: "MAY2", Notices: []inproto.Notice{{ID: 5, At: time.Now().Unix(), Text: "đổi máy in"}, {ID: 9, At: time.Now().Unix(), Text: "tắt trạm in"}}}, error(nil)
	stationCall = func(_ string, _ inproto.Key, q inproto.Request, _ time.Duration) (inproto.Reply, error) {
		acks = append(acks, q.Ack)
		return reply, err
	}
	sealed, _ := sealSecret("ABCDEFGHJKLM")
	_ = saveCfg(Config{TelegramToken: "T", TelegramPersonal: "42", StationKey: sealed, StationAddr: "x:1"})
	if w := stationListenOnce(loadCfg()); w != listenGap || strings.Count(log(), "sendMessage|") != 2 || !strings.Contains(log(), "MAY2") {
		t.Fatal(w, log())
	}
	stationListenOnce(loadCfg()) // trạm gửi lại tin cũ → không nhắn lần 2
	if strings.Count(log(), "sendMessage|") != 2 || acks[1] != 9 || loadCfg().StationSeen != 9 {
		t.Error(acks, loadCfg().StationSeen)
	}
	reply = inproto.Reply{Msg: "trạm in bản cũ, chưa hiểu lệnh này"}
	if w := stationListenOnce(loadCfg()); w != listenOld {
		t.Error("bản cũ thì hỏi thưa", w)
	}
	err = errors.New("x")
	if w := stationListenOnce(loadCfg()); w != listenRetry {
		t.Error(w)
	}
	if w := stationListenOnce(Config{}); w != listenRetry {
		t.Error("chưa có trạm in", w)
	}
}

func TestStationListenKeepsWhenTelegramFails(t *testing.T) {
	defer botTestDir(t)()
	oldB, old := tgBase, stationCall
	defer func() { tgBase, stationCall = oldB, old }()
	tgBase = "http://127.0.0.1:1"
	stationCall = func(string, inproto.Key, inproto.Request, time.Duration) (inproto.Reply, error) {
		return inproto.Reply{OK: true, Notices: []inproto.Notice{{ID: 5, Text: "x"}}}, nil
	}
	sealed, _ := sealSecret("ABCDEFGHJKLM")
	_ = saveCfg(Config{TelegramToken: "T", TelegramPersonal: "42", StationKey: sealed, StationAddr: "x:1"})
	if w := stationListenOnce(loadCfg()); w != listenRetry || loadCfg().StationSeen != 0 {
		t.Error("chưa nhắn được thì phải giữ tin lại", w)
	}
}

func TestLockCommand(t *testing.T) {
	defer botTestDir(t)()
	got, reply := stationTestSetup(t)
	oldP := stationPack
	stationPack = noPack
	defer func() { stationWG.Wait(); stationPack = oldP }()
	sealed, _ := sealSecret("ABCDEFGHJKLM")
	cfg := Config{TelegramPersonal: "42", StationKey: sealed, StationAddr: "10.0.0.7:" + inproto.Port}
	now := time.Now()
	say := func(who intemWho, s string) string { return intemReply(cfg, who, strings.Fields(s), now) }
	reply.Ver = "1.5.0"
	if r := say(ownerAt("42"), "khoá 4821"); !strings.Contains(r, "bản cũ") || len(*got) != 0 {
		t.Error(r)
	}
	reply.Ver = "1.6.0"
	if r := say(ownerAt("-100"), "khoa 4821"); !strings.Contains(r, "CHAT RIÊNG") || len(*got) != 0 {
		t.Error(r)
	}
	for _, bad := range []string{"khoa 12", "khoa abcd", "khoa 4821 5", "khoa 123456789"} {
		if r := say(ownerAt("42"), bad); !strings.Contains(r, "chữ số") || len(*got) != 0 {
			t.Error(bad, r)
		}
	}
	if r := say(ownerAt("42"), "khoa 4821"); !strings.Contains(r, "Đã đặt PIN") || strings.Contains(r, "4821") || (*got)[0].PIN != "4821" {
		t.Error(r)
	}
	if r := say(ownerAt("42"), "khoá tắt"); !strings.Contains(r, "Đã bỏ PIN") || (*got)[1].PIN != "" {
		t.Error(r)
	}
	if !stationArgHasCode([]string{"khoá", "4821"}) || stationArgHasCode([]string{"khoa", "tắt"}) || stationArgHasCode([]string{"khoa"}) {
		t.Error("tin có PIN phải bị xoá")
	}
}
