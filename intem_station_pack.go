package main

// Trạm in tự lên bản (2.83.0): bản trạm in mới nằm sẵn trong bot. Bot lên bản, thấy trạm in cũ hơn thì gửi sang;
// trạm in kiểm chữ ký, chạy thử rồi mới thay.

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"ghn-tele/inproto"
	"ghn-tele/stationpkg"
)

//go:embed stationfiles
var stationFS embed.FS

const (
	stationDir       = "stationfiles"
	stationPackMeta  = "tram-in.json"
	stationPackGz    = "tram-in.gz"
	stationSendWait  = 2 * time.Minute
	stationUpWait    = 90 * time.Second // đợi bản mới lên tiếng
	stationUpPoll    = 5 * time.Second
	stationFirstLook = 2 * time.Minute  // sau khi bot khởi động
	stationLookEvery = 30 * time.Minute // máy đó có thể đang tắt → thử lại
	stationRetryGap  = 25 * time.Minute // hỏng thì nghỉ, khỏi gửi đi gửi lại
)

// stationPack: bản trạm in nhúng trong exe (biến để test). false = exe này không kèm.
var stationPack = func() (stationpkg.Pack, bool) {
	var p stationpkg.Pack
	meta, e1 := stationFS.ReadFile(stationDir + "/" + stationPackMeta)
	gz, e2 := stationFS.ReadFile(stationDir + "/" + stationPackGz)
	if e1 != nil || e2 != nil || json.Unmarshal(meta, &p) != nil {
		return p, false
	}
	p.Gz = gz
	return p, true
}

var (
	stationUpMu   sync.Mutex // 1 lần nâng cấp một lúc
	stationUpLast time.Time  // lần thử gần nhất
	stationUpSaid string     // bản đã báo lỗi cho chủ app (báo 1 lần)
	stationSleep  = time.Sleep
)

// stationOld: thuần — trạm in cần lên bản không; manual = bản đầu tiên chưa biết tự nâng cấp.
func stationOld(have, latest string) (old, manual bool) {
	if have == "" {
		return true, true
	}
	return stationpkg.Newer(latest, have), false
}

// stationUpgrade: trạm in cũ hơn bản trong bot thì gửi bản mới sang, đợi nó chạy lại, báo chủ app.
func stationUpgrade(cfg Config, addr string, key inproto.Key, have string, now time.Time) {
	p, ok := stationPack()
	if !ok {
		return
	}
	if old, manual := stationOld(have, p.Version); !old || manual {
		return
	}
	if !stationUpMu.TryLock() {
		return
	}
	defer stationUpMu.Unlock()
	if now.Sub(stationUpLast) < stationRetryGap {
		return
	}
	stationUpLast = now
	logf("[in] Gửi bản %s sang trạm in (đang chạy %s)", p.Version, have)
	err := stationSend(addr, key, p)
	if err == nil {
		logf("[in] Trạm in đã lên bản %s", p.Version)
		_ = sendTelegramAt(cfg, chatTarget{chat: cfg.TelegramPersonal}, "🖨 Trạm in đã tự lên bản <b>"+esc(p.Version)+"</b>.", true)
		return
	}
	logf("[in] Trạm in chưa lên được bản %s: %v", p.Version, err)
	if stationUpSaid != p.Version {
		stationUpSaid = p.Version
		_ = sendTelegramAt(cfg, chatTarget{chat: cfg.TelegramPersonal}, "⚠️ Trạm in chưa lên được bản "+esc(p.Version)+": "+esc(err.Error())+". Bản cũ vẫn in bình thường, em sẽ thử lại sau.", true)
	}
}

func stationSend(addr string, key inproto.Key, p stationpkg.Pack) error {
	r, err := stationCall(addr, key, inproto.Request{Op: inproto.OpNew, Ver: p.Version, Sig: p.Sig, Gz: p.Gz}, stationSendWait)
	if err != nil {
		return err
	}
	if !r.OK {
		return errors.New(r.Msg)
	}
	for waited := time.Duration(0); waited < stationUpWait; waited += stationUpPoll {
		stationSleep(stationUpPoll)
		if r, err = stationCall(addr, key, inproto.Request{Op: inproto.OpHello}, stationHello); err == nil && r.Ver == p.Version {
			return nil
		}
	}
	return errors.New("đã gửi nhưng chưa thấy bản mới chạy")
}

// stationLoop: sau khi bot lên bản, đợi lúc máy kia bật thì nâng cấp. Chỉ hỏi địa chỉ đã biết, không dò cả mạng.
func stationLoop(stop <-chan struct{}) {
	t := time.NewTimer(stationFirstLook)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			safeRun("trạm in", func() { stationLook(loadCfg(), time.Now()) })
			t.Reset(stationLookEvery)
		}
	}
}

func stationLook(cfg Config, now time.Time) {
	if cfg.StationKey == "" || cfg.StationAddr == "" {
		return
	}
	if _, ok := stationPack(); !ok {
		return
	}
	code, err := openSecret(cfg.StationKey)
	if err != nil || inproto.CleanCode(code) == "" {
		return
	}
	key := inproto.NewKey(code)
	if r, err := stationCall(cfg.StationAddr, key, inproto.Request{Op: inproto.OpHello}, stationHello); err == nil {
		stationUpgrade(cfg, cfg.StationAddr, key, r.Ver, now)
	}
}

// --sign-station <khoá-bí-mật> <tram-in.exe> <bản> <thư mục>: nén + ký để nhúng vào bot (máy phát hành).
func cmdSignStation(args []string) {
	die := func(err error) {
		if err != nil {
			fmt.Println("❌", err)
			os.Exit(1)
		}
	}
	if len(args) != 4 {
		die(errors.New("dùng: --sign-station <khoá.secret> <tram-in.exe> <1.1.0> <thư mục>"))
	}
	priv := releaseKey(args[0])
	exe, err := os.ReadFile(args[1])
	die(err)
	p, err := stationpkg.Make(priv, args[2], exe)
	die(err)
	_, err = stationpkg.Open(p, stationpkg.PubKey)
	die(err)
	meta, err := json.Marshal(p)
	die(err)
	die(os.WriteFile(filepath.Join(args[3], stationPackGz), p.Gz, 0o644))
	die(os.WriteFile(filepath.Join(args[3], stationPackMeta), meta, 0o644))
	fmt.Printf("✅ trạm in %s: %d KB\n", p.Version, len(p.Gz)/1024)
}
