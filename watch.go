package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// App chỉ làm 3 việc: báo xe sắp đến, báo xe đã đến, và không báo trùng.

var (
	lastScanUnix atomic.Int64
)

// ---------------------------------------------------------------- đã báo gì

type SeenStore struct {
	Arrived map[string]int64     `json:"arrived"` // mã chuyến → đã báo đến
	Sig     map[string]string    `json:"sig"`     // chữ ký số kiện đã báo gần nhất
	SigAt   map[string]int64     `json:"sigAt"`   // lần cuối thấy chuyến ở Sắp đến (để dọn chuyến huỷ)
	Late    map[string]int64     `json:"late"`    // chuyến đã báo ⏰ trễ (báo 1 lần)
	Last    map[string]Transport `json:"last"`    // bản cuối thấy ở Sắp đến (để báo khi chuyến biến mất)
	Missing map[string]int       `json:"missing"` // số lần quét liên tiếp không thấy chuyến
	InKho   map[string]inKho     `json:"inKho"`   // xe đang ở tab Đã đến kho (theo dõi bàn giao)
	Gone    map[string]int64     `json:"gone"`    // chuyến đã báo ❔ (biến mất) — vẫn báo 🟠 nếu sau đó vào kho
	Visit   map[string]int64     `json:"visit"`   // mã chuyến quay lại lượt mới → lần cuối ở kho của lượt trước

	// số liệu cho 📊 tổng kết — cộng dồn trong khung giờ, xoá khi đã gửi
	Day DayStats `json:"day"`
}

type DayStats struct {
	Pending bool           `json:"pending"` // đã quét trong khung, chưa gửi tổng kết
	From    int64          `json:"from"`    // lần quét đầu của phiên (ms)
	Arrived map[string]int `json:"arrived"` // mã chuyến vào kho → số kiện
	Late    int            `json:"late"`    // số chuyến đã báo trễ
	Done    map[string]int `json:"done"`    // mã chuyến → phút bàn giao (-1 = không rõ)
	Stuck   int            `json:"stuck"`   // số xe đã báo kẹt bàn giao
	LastUp  int            `json:"lastUp"`  // số xe ở Sắp đến lần quét cuối
	LateNow int            `json:"lateNow"` // trong đó đang trễ
}

func newSeen() *SeenStore {
	return &SeenStore{Arrived: map[string]int64{}, Sig: map[string]string{}, SigAt: map[string]int64{},
		Late: map[string]int64{}, Last: map[string]Transport{}, Missing: map[string]int{},
		InKho: map[string]inKho{}, Gone: map[string]int64{}, Visit: map[string]int64{}, Day: newDay()}
}

func newDay() DayStats {
	return DayStats{Arrived: map[string]int{}, Done: map[string]int{}}
}

func seenFile() string { return filepath.Join(exeDir, "seen.json") }

func loadSeen() *SeenStore {
	s := newSeen()
	if b, err := os.ReadFile(seenFile()); err == nil {
		_ = json.Unmarshal(b, s)
	}
	if s.Arrived == nil {
		s.Arrived = map[string]int64{}
	}
	if s.Sig == nil {
		s.Sig = map[string]string{}
	}
	if s.SigAt == nil {
		s.SigAt = map[string]int64{}
	}
	if s.Late == nil {
		s.Late = map[string]int64{}
	}
	if s.Last == nil {
		s.Last = map[string]Transport{}
	}
	if s.Missing == nil {
		s.Missing = map[string]int{}
	}
	if s.InKho == nil {
		s.InKho = map[string]inKho{}
	}
	if s.Gone == nil {
		s.Gone = map[string]int64{}
	}
	if s.Visit == nil {
		s.Visit = map[string]int64{}
	}
	if s.Day.Done == nil {
		s.Day.Done = map[string]int{}
	}
	if s.Day.Arrived == nil {
		s.Day.Arrived = map[string]int{}
	}
	// seen.json bản cũ (≤2.2.0) chưa có sigAt → coi như vừa thấy, 3 ngày sau mới dọn
	now := time.Now().UnixMilli()
	for k := range s.Sig {
		if _, ok := s.SigAt[k]; !ok {
			s.SigAt[k] = now
		}
	}
	return s
}

func saveSeen(s *SeenStore) {
	if b, err := json.MarshalIndent(s, "", " "); err == nil {
		_ = writeFileAtomic(seenFile(), b)
	}
}

// cleanSeen: quên chuyến quá 3 ngày — cả chuyến đã đến lẫn chuyến
// biến mất khỏi Sắp đến mà không bao giờ vào kho (huỷ, đổi kho...).
func cleanSeen(s *SeenStore) {
	cut := time.Now().AddDate(0, 0, -3).UnixMilli()
	for k, t := range s.Arrived {
		if t < cut {
			delete(s.Arrived, k)
			delete(s.Sig, k)
			delete(s.SigAt, k)
		}
	}
	for k := range s.Sig {
		if t, ok := s.SigAt[k]; !ok || t < cut {
			delete(s.Sig, k)
			delete(s.SigAt, k)
		}
	}
	for k := range s.SigAt {
		if _, ok := s.Sig[k]; !ok {
			delete(s.SigAt, k)
		}
	}
	for k := range s.Late {
		if _, ok := s.Sig[k]; !ok {
			delete(s.Late, k) // đã vào kho hoặc biến mất
		}
	}
	for k := range s.Last {
		if _, ok := s.Sig[k]; !ok {
			delete(s.Last, k)
		}
	}
	for k := range s.Missing {
		if _, ok := s.Sig[k]; !ok {
			delete(s.Missing, k)
		}
	}
	for k, t := range s.Gone {
		if t < cut {
			delete(s.Gone, k)
		}
	}
	for k, t := range s.Visit {
		if t < cut {
			delete(s.Visit, k)
		}
	}
}

func markScan() {
	now := time.Now()
	lastScanUnix.Store(now.Unix())
	b, _ := json.Marshal(map[string]int64{"lastScan": now.Unix()})
	_ = os.WriteFile(filepath.Join(exeDir, "lastscan.json"), b, 0600)
}

func lastScanTime() time.Time {
	if b, err := os.ReadFile(filepath.Join(exeDir, "lastscan.json")); err == nil {
		var v struct {
			LastScan int64 `json:"lastScan"`
		}
		if json.Unmarshal(b, &v) == nil && v.LastScan > 0 {
			return time.Unix(v.LastScan, 0)
		}
	}
	if v := lastScanUnix.Load(); v > 0 {
		return time.Unix(v, 0)
	}
	return time.Time{}
}

// ---------------------------------------------------------------- giờ / ca

// parseHHMM: "HH:MM" → số phút trong ngày.
func parseHHMM(s string) (int, bool) {
	parts := strings.Split(strings.TrimSpace(s), ":")
	if len(parts) != 2 {
		return 0, false
	}
	hh, e1 := strconv.Atoi(strings.TrimSpace(parts[0]))
	mm, e2 := strconv.Atoi(strings.TrimSpace(parts[1]))
	if e1 != nil || e2 != nil || hh < 0 || hh > 23 || mm < 0 || mm > 59 {
		return 0, false
	}
	return hh*60 + mm, true
}

// có hàng trong xe = có ít nhất 1 kiện
func hasCargo(it Transport) bool {
	return totalPkg(it.WillDropOff) != 0
}

func hhmmToMin(s string) int {
	if m, ok := parseHHMM(s); ok {
		return m
	}
	return -1
}

func inSpan(nowMin, start, end int) bool {
	if start == end {
		return true
	}
	if start < end {
		return nowMin >= start && nowMin < end
	}
	return nowMin >= start || nowMin < end
}

func inWatchWindow(now time.Time, cfg Config) bool {
	from := hhmmToMin(cfg.watchFrom())
	to := hhmmToMin(cfg.watchTo())
	if from < 0 || to < 0 {
		return true
	}
	return inSpan(now.Hour()*60+now.Minute(), from, to)
}

// ---------------------------------------------------------------- ca

type Shift struct {
	Name  string
	Start int
	End   int
}

func parseShifts(s string) []Shift {
	var out []Shift
	for _, p := range strings.Split(s, ",") {
		p = strings.TrimSpace(p)
		segs := strings.SplitN(p, "-", 2)
		if len(segs) != 2 {
			continue
		}
		st, ok1 := parseHHMM(segs[0])
		en, ok2 := parseHHMM(segs[1])
		if !ok1 || !ok2 {
			continue
		}
		out = append(out, Shift{
			Name:  fmt.Sprintf("%02d:%02d-%02d:%02d", st/60, st%60, en/60, en%60),
			Start: st,
			End:   en,
		})
	}
	return out
}

func currentShift(now time.Time, cfg Config) (Shift, bool) {
	nm := now.Hour()*60 + now.Minute()
	var best *Shift
	bestLen := -1
	shifts := parseShifts(cfg.shiftsRaw())
	for i := range shifts {
		sh := shifts[i]
		if !inSpan(nm, sh.Start, sh.End) {
			continue
		}
		length := sh.End - sh.Start
		if length < 0 {
			length += 24 * 60
		}
		if length > bestLen {
			bestLen = length
			best = &shifts[i]
		}
	}
	if best == nil {
		return Shift{}, false
	}
	return *best, true
}

// ---------------------------------------------------------------- vòng quét

// resumeWithin: bật lại trong khoảng này kể từ lần quét cuối thì "tiếp tục" —
// báo bù mọi thay đổi trong lúc tắt (tin đã gộp nên không bị dội).
// Quá lâu (hoặc chưa từng chạy) thì lần đầu chỉ ghi nhớ, không báo.
const resumeWithin = 24 * time.Hour

// canResume: seen.json còn mới và có dữ liệu.
func canResume(seen *SeenStore, last, now time.Time) bool {
	if last.IsZero() || now.Sub(last) > resumeWithin || now.Before(last) {
		return false
	}
	return len(seen.Arrived)+len(seen.Sig) > 0
}

func watch() {
	cfg := loadCfg()
	if !cfgReady(cfg) {
		fmt.Println("Chưa đủ cấu hình. Mở exe (không tham số) để cài trước.")
		waitEnter()
		return
	}
	release, err := acquireWatchLock()
	if err != nil {
		fmt.Println("⚠️ " + err.Error())
		fmt.Println("   Đang có tiến trình khác theo dõi. Xem mục 5 để dừng nó.")
		waitEnter()
		return
	}
	defer release()
	reason := restartReason(fileExists(runningFlagPath()) && !stopIntended(), lastScanTime(), bootTime())
	clearStopIntent()
	markRunning()
	defer clearRunning() // thoát đúng cách → không tính là bị tắt ngang
	ensureTasks(cfg)
	refreshStopShortcut()
	updMsgs, rolledBack := updateOnStart(cfg, reason)
	if rolledBack {
		return // bản cũ đã được đặt lại và sẽ nhận vòng theo dõi
	}
	botStop := make(chan struct{})
	startBot(botStop) // nghe lệnh /xe, /app, /tat… trong lúc theo dõi
	startUpdater(botStop)
	defer close(botStop)
	for _, m := range updMsgs {
		enqueue(m)
	}
	if txt, team, ok := versionNotices(); ok { // chép exe bằng tay cũng báo: chi tiết cho chủ app, tóm tắt cho nhóm
		enqueue(quiet(txt).as("capnhat"))
		if team != "" {
			enqueue(quiet(team).as("moinhom"))
		}
	}
	if m, ok := restartNotice(cfg, reason, lastScanTime(), time.Now()); ok {
		logf("[guard] Lần trước kết thúc bất thường (%s) → báo vào nhóm", reason)
		enqueue(m)
	}

	fmt.Printf("👀 Theo dõi mỗi %d phút (nhanh %s) | Khung %s–%s | Ca: %s | Báo trễ: %s\n",
		cfg.liveMin(), minOrOff(cfg.fastMin()), cfg.watchFrom(), cfg.watchTo(), cfg.shiftsRaw(), minOrOff(cfg.lateMin()))
	if !inWatchWindow(time.Now(), cfg) {
		fmt.Printf("⚠️ %s nằm ngoài khung → chờ tới %s mới quét.\n",
			time.Now().Format("15:04"), cfg.watchFrom())
	}
	logf("[watch] Bắt đầu: mỗi %d phút (nhanh %s), khung %s-%s, ca %s, báo trễ %s",
		cfg.liveMin(), minOrOff(cfg.fastMin()), cfg.watchFrom(), cfg.watchTo(), cfg.shiftsRaw(), minOrOff(cfg.lateMin()))

	seen := loadSeen()
	last := lastScanTime()
	// silent = chưa có gốc để so. Chỉ hạ cờ khi quét THÀNH CÔNG, nếu không lần
	// quét đầu lỗi sẽ làm lần sau coi mọi chuyến là mới.
	silent := !canResume(seen, last, time.Now())
	opening := true // tin mở đầu (👀 hoặc ▶️) chưa gửi
	if silent {
		logf("[watch] Chưa có dữ liệu gần đây → lần quét đầu chỉ ghi nhớ")
	} else {
		logf("[watch] Tiếp tục từ lần quét %s → báo bù thay đổi", last.Format("02/01 15:04"))
	}
	curShift := ""
	for {
		now := time.Now()
		if fileExists(forceFlagPath()) { // --update gõ trên máy kho
			upd.requestNow(true)
		}
		if p, v, ok := upd.takePrepared(cfg, now); ok {
			latest, _, _, _, _ := upd.snapshot()
			if err := installUpdate(p, v, latest.Notes); err != nil {
				logf("[update] Cài v%s lỗi: %v", v, err)
				alert(cfg, "update", "⚠️ <b>Chưa cài được bản v"+esc(v)+"</b>\n"+esc(truncate(err.Error(), 200))+"\nBản hiện tại vẫn chạy bình thường.")
			} else {
				drainQueue(10 * time.Second)
				return // bản mới (--finish-update) nhận vòng theo dõi
			}
		}
		var up []Transport
		inWin := inWatchWindow(now, cfg)
		if summaryDue(cfg, seen.Day, now, inWin) {
			// hết khung giờ (hoặc máy bật lại sau giờ / qua ngày) → tổng kết một lần
			enqueue(quiet(summaryMsg(cfg, seen.Day, now)).as("tongket"))
			logf("[watch] Đã gửi tổng kết: %d xe vào kho", len(seen.Day.Arrived))
			seen.Day = newDay()
			saveSeen(seen)
		}
		outboxFlush(now)    // tin chưa gửi được lúc mất mạng → gửi bù
		heartbeat(cfg, now) // 💓 báo "còn sống" cho healthchecks.io
		if cfg.AIEnabled || cfg.GeminiKey != "" || cfg.ClaudeKey != "" {
			if txt, ok := aiReportYesterday(cfg, now); ok { // qua nửa đêm: báo cáo AI hôm qua cho chủ app
				enqueue(quiet(txt).as("aibaocao"))
			}
		}
		if inWin && !cfg.Paused {
			arr, upList, msgs, ok := safePoll(&cfg, seen, silent)
			up = upList
			if ok {
				setSnapshot(arr, upList, time.Now())
				confirmUpdate() // bản mới quét thành công → hết thử việc
			}
			sh, hasShift := currentShift(now, cfg)
			if ok {
				if opening {
					opening = false
					if silent {
						enqueue(quiet(startMsg(cfg, arr, up)).as("batapp"))
					} else {
						enqueue(quiet(resumeMsg(cfg, last, len(msgs), arr, up)).as("batapp"))
					}
					if hasShift {
						curShift = sh.Name // vừa bật: tin mở đầu đã có tóm tắt
					}
				}
				silent = false
				for _, m := range msgs {
					enqueue(m)
				}
				switch {
				case !hasShift:
					curShift = "" // ra khỏi ca → ca sau lại báo đầu ca
				case sh.Name != curShift:
					curShift = sh.Name
					enqueue(quiet(shiftMsg(cfg, sh.Name, arr, up)).as("ca")) // qua hàng đợi để đúng thứ tự
				}
			}
			// quét lỗi: không đổi ca, không gửi tóm tắt rỗng — vòng sau thử lại
		}
		select { // ngủ tới vòng sau — "Cài ngay" đánh thức sớm
		case <-time.After(nextSleep(cfg, up, time.Now())):
		case <-watchWake:
		}

		cfg = loadCfg()
		if !cfgReady(cfg) {
			logf("[watch] Mất cấu hình, chờ 1 phút")
			time.Sleep(time.Minute)
			continue
		}
		if cfg.liveMin() <= 0 {
			logf("[watch] Đã tắt theo dõi trong config")
			return
		}
	}
}

// safePoll: một vòng quét lỗi không được làm chết cả tiến trình.
func safePoll(cfg *Config, seen *SeenStore, silent bool) (arr, up []Transport, msgs []outMsg, ok bool) {
	defer func() {
		if r := recover(); r != nil {
			logf("[watch] LỖI NGHIÊM TRỌNG: %v", r)
			alert(*cfg, "panic", "⚠️ <b>Vòng quét bị lỗi</b>\n"+esc(fmt.Sprint(r))+"\nApp vẫn chạy tiếp.")
			ok = false
		}
	}()
	return pollLive(cfg, seen, silent)
}

// ---------------------------------------------------------------- lỗi mạng kéo dài

// netAlertAfter: số lần quét lỗi mạng liên tiếp mới báo (≈ 15 phút với chu kỳ 5 phút).
const netAlertAfter = 3

var (
	netMu    sync.Mutex
	netFails int
	netSince time.Time
)

// netFailed: ghi 1 lần lỗi mạng; trả về số phút đã lỗi và có tới lúc báo chưa.
func netFailed(now time.Time) (time.Duration, bool) {
	netMu.Lock()
	defer netMu.Unlock()
	if netFails == 0 {
		netSince = now
	}
	netFails++
	return now.Sub(netSince), netFails >= netAlertAfter
}

// netRecovered: quét thành công → xoá bộ đếm, trả về đã gián đoạn bao lâu (0 nếu không lỗi).
func netRecovered(now time.Time) time.Duration {
	netMu.Lock()
	defer netMu.Unlock()
	var d time.Duration
	if netFails > 0 {
		d = now.Sub(netSince)
	}
	netFails = 0
	return d
}

// netReason: lỗi kỹ thuật → câu dễ hiểu.
func netReason(err error) string {
	s := strings.ToLower(err.Error())
	switch {
	case strings.Contains(s, "no such host"), strings.Contains(s, "network is unreachable"),
		strings.Contains(s, "connection refused"), strings.Contains(s, "connectex"), strings.Contains(s, "dial tcp"):
		return "máy kho mất mạng (không kết nối được Internet)"
	case strings.Contains(s, "timeout"), strings.Contains(s, "deadline"):
		return "mạng chậm hoặc máy chủ GHN không phản hồi"
	case strings.Contains(s, "http 5"), strings.Contains(s, "502"), strings.Contains(s, "503"), strings.Contains(s, "504"):
		return "máy chủ GHN đang lỗi"
	}
	return "lỗi kết nối tới GHN"
}

func netAlertMsg(err error, d time.Duration) string {
	return "⚠️ <b>Không kết nối được GHN " + durVi(d.Round(time.Minute)) + "</b>\n" +
		"Nguyên nhân: " + netReason(err) + ".\n" +
		"App vẫn tự thử lại mỗi vòng quét. Nếu kéo dài, kiểm tra mạng máy kho.\n" +
		"Có kết nối lại sẽ báo ✅ và bù các thay đổi."
}

// ---------------------------------------------------------------- cảnh báo không spam

// Mỗi loại lỗi chỉ nhắn tối đa 1 lần / alertEvery. Trước đây SESSION hết hạn
// lúc đêm sẽ nhắn mỗi 5 phút cho tới sáng.
const alertEvery = time.Hour

var (
	alertMu   sync.Mutex
	alertLast = map[string]time.Time{}
)

// alertDue: true nếu loại cảnh báo này chưa gửi trong alertEvery.
func alertDue(key string, now time.Time) bool {
	alertMu.Lock()
	defer alertMu.Unlock()
	if t, ok := alertLast[key]; ok && now.Sub(t) < alertEvery {
		return false
	}
	alertLast[key] = now
	return true
}

func alert(cfg Config, key, text string) {
	now := time.Now()
	if !alertDue(key, now) {
		logf("[watch] Bỏ qua cảnh báo trùng (%s)", key)
		return
	}
	_ = sendKind(cfg, alertKind(key, alertStart(key, now), now), text)
}

// alertSince: lần đầu mỗi loại lỗi xuất hiện (xoá khi quét lại được).
var alertSince = map[string]time.Time{}

func alertStart(key string, now time.Time) time.Time {
	alertMu.Lock()
	defer alertMu.Unlock()
	if t, ok := alertSince[key]; ok {
		return t
	}
	alertSince[key] = now
	return now
}

// alertsClear: quét thành công → xoá trạng thái lỗi; trả về true nếu trước đó có lỗi
// (để báo "đã kết nối lại").
func alertsClear() bool {
	alertMu.Lock()
	defer alertMu.Unlock()
	had := false
	for k := range alertLast {
		if k != "panic" {
			had = true
		}
		delete(alertLast, k)
	}
	for k := range alertSince {
		delete(alertSince, k)
	}
	return had
}

// ---------------------------------------------------------------- so sánh 1 vòng quét

type pkgChange struct {
	It       Transport
	Old, New string
}

// scanDiff: việc cần báo sau một vòng quét.
type scanDiff struct {
	Arrived  []Transport       // vừa vào kho
	NewTrips []Transport       // lần đầu thấy ở Sắp đến
	Changes  []pkgChange       // số kiện đổi
	Late     []Transport       // quá giờ dự kiến > lateMin mà chưa vào kho
	LateMap  map[string]string // mã chuyến → link vị trí xe (điền trong pollLive)
	Departed []departedHit     // biến khỏi Sắp đến, tìm thấy ở "Đã rời kho" (sót lúc trong kho)
	Gone     []Transport       // biến mất, không thấy ở đâu (huỷ / đổi kho / đổi lịch)
	Stuck    []Transport       // trong kho quá handoverMin chưa bàn giao xong
	StuckMin int
	Surge    map[string]string // mã chuyến → dòng "➕ XE TĂNG CƯỜNG" (điền trong pollLive)
}

// isLate: xe đã quá giờ dự kiến hơn lateMin phút.
func isLate(it Transport, now time.Time, lateMin int) bool {
	if lateMin <= 0 {
		return false
	}
	eta, ok := parseISO(it.ExpectedArrivalTime)
	return ok && now.Sub(eta) >= time.Duration(lateMin)*time.Minute
}

// diffScan: hàm thuần — cập nhật seen và trả về những gì cần báo.
// silent = lần quét gốc (chỉ ghi nhớ, không báo).
func diffScan(seen *SeenStore, arr, up []Transport, now time.Time, silent bool, lateMin int) scanDiff {
	var d scanDiff
	ms := now.UnixMilli()

	inWarehouse := map[string]bool{}
	for _, it := range arr {
		code := it.PartnerTransportationCode
		if code == "" {
			continue
		}
		inWarehouse[code] = true
		at, was := seen.Arrived[code]
		if _, still := seen.InKho[code]; was && !still && isNewArrival(it, at, ms) {
			// cùng mã quay lại kho lượt mới mà không kịp thấy ở Sắp đến → vẫn báo 🟠
			was = false
			seen.Visit[code] = at
			delete(seen.Day.Done, code)
		}
		seen.Arrived[code] = ms
		delete(seen.Sig, code) // chốt: không báo số kiện nữa
		delete(seen.SigAt, code)
		delete(seen.Late, code)
		delete(seen.Last, code)
		delete(seen.Missing, code)
		delete(seen.Gone, code) // từng báo ❔ nhưng giờ vào kho thật → vẫn báo 🟠
		if !was && !silent {
			d.Arrived = append(d.Arrived, it)
			seen.Day.Arrived[code] = totalPkg(it.WillDropOff)
		}
	}

	lateNow := 0
	for _, it := range up {
		code := it.PartnerTransportationCode
		if code == "" || inWarehouse[code] {
			continue
		}
		if at, done := seen.Arrived[code]; done {
			if !isNewVisit(it, at) {
				continue // đã báo vào kho rồi → không báo lại dù GHN còn để ở Sắp đến
			}
			// cùng mã chuyến quay lại kho lượt mới (tuyến "Giao và lấy" đi rồi về)
			// → theo dõi lại từ đầu như chuyến mới
			seen.Visit[code] = at
			delete(seen.Arrived, code)
			delete(seen.Gone, code)
			delete(seen.Sig, code)
			delete(seen.Day.Done, code)
		}
		sig := pkgSig(it.WillDropOff)
		if _, g := seen.Gone[code]; g {
			// từng báo ❔ rồi GHN hiện lại → theo dõi tiếp, không báo 🔵 lần nữa
			delete(seen.Gone, code)
			seen.Sig[code], seen.SigAt[code], seen.Last[code] = sig, ms, it
			continue
		}
		old, seenBefore := seen.Sig[code]
		seen.SigAt[code] = ms
		seen.Last[code] = it
		delete(seen.Missing, code)
		quiet := silent || !seenBefore // xe mới: tin 🔵 đã ghi "trễ N phút" rồi
		switch {
		case !seenBefore:
			seen.Sig[code] = sig
			if !silent {
				d.NewTrips = append(d.NewTrips, it)
			}
		case old != sig:
			seen.Sig[code] = sig
			if !silent {
				d.Changes = append(d.Changes, pkgChange{It: it, Old: old, New: sig})
			}
		}
		if isLate(it, now, lateMin) {
			lateNow++
			if _, told := seen.Late[code]; !told {
				seen.Late[code] = ms
				if !quiet {
					d.Late = append(d.Late, it)
					seen.Day.Late++
				}
			}
		}
	}
	seen.Day.LastUp = len(up)
	seen.Day.LateNow = lateNow
	return d
}

// revisitGap: giờ dự kiến đến phải sau lần cuối thấy xe trong kho ít nhất ngần này
// mới coi là lượt mới (tránh nhầm khi GHN còn để chuyến vừa đến ở tab Sắp đến).
const revisitGap = 60 * time.Minute

// isNewVisit: chuyến đã từng vào kho (lần cuối thấy trong kho lúc lastInKho) nay lại
// ở Sắp đến với giờ dự kiến muộn hơn hẳn → GHN dùng lại mã cho lượt về.
func isNewVisit(it Transport, lastInKho int64) bool {
	eta, ok := parseISO(it.ExpectedArrivalTime)
	return ok && eta.UnixMilli()-lastInKho >= revisitGap.Milliseconds()
}

// isNewArrival: xe đang ở tab Đã đến có giờ vào kho SAU lần cuối app thấy nó trong kho
// → lượt mới (xe ở liên tục trong kho thì giờ vào kho luôn trước lần thấy cuối).
func isNewArrival(it Transport, lastInKho, now int64) bool {
	t, ok := parseISO(it.ArrivalTime)
	if !ok || t.UnixMilli() > now+10*60000 {
		return false // không có giờ vào kho hoặc giờ lạ (sai múi giờ) → không đoán
	}
	return t.UnixMilli() > lastInKho
}

// departedFresh: dòng ở "Đã rời kho" thuộc lượt đang theo dõi, không phải lượt trước
// của cùng mã chuyến (GHN dùng lại mã cho lượt về).
func departedFresh(t DepartedTrip, prevVisit int64) bool {
	if prevVisit == 0 {
		return true
	}
	for _, s := range []flexTime{t.ArrivalTime, t.DepartureTime} {
		if tm, ok := parseISO(string(s)); ok {
			return tm.UnixMilli() > prevVisit
		}
	}
	return false
}

// departedHit: chuyến sót lúc trong kho, đã thấy ở "Đã rời kho".
type departedHit struct {
	It  Transport
	Dep DepartedTrip
}

// vanishAfter: số lần quét liên tiếp không thấy chuyến thì mới coi là biến mất
// (tránh báo nhầm khi GHN trả thiếu một lần).
const vanishAfter = 2

// findVanished: hàm thuần — chuyến đang theo dõi (có chữ ký) mà vanishAfter lần quét
// liên tiếp không có ở cả Sắp đến lẫn Đã đến. Chuyến trả về được chốt luôn (đánh dấu
// đã xử lý) để không báo lại dù sau này GHN hiện lại.
// Chỉ xét chuyến có giờ dự kiến trong hôm nay — giống bộ lọc ngày của tab Sắp đến,
// để chuyến đổi lịch sang ngày khác không bị báo nhầm.
func findVanished(seen *SeenStore, arr, up []Transport, now time.Time) []Transport {
	present := map[string]bool{}
	for _, it := range arr {
		present[it.PartnerTransportationCode] = true
	}
	for _, it := range up {
		present[it.PartnerTransportationCode] = true
	}
	y, m, dd := now.Date()
	var out []Transport
	for code := range seen.Sig {
		if present[code] {
			delete(seen.Missing, code)
			continue
		}
		last, ok := seen.Last[code]
		if !ok {
			continue // dữ liệu bản cũ chưa có thông tin chuyến → để cleanSeen tự dọn
		}
		if eta, ok := parseISO(last.ExpectedArrivalTime); ok {
			if ey, em, ed := eta.Date(); ey != y || em != m || ed != dd {
				continue
			}
		}
		seen.Missing[code]++
		if seen.Missing[code] < vanishAfter {
			continue
		}
		out = append(out, last)
		seen.Gone[code] = now.UnixMilli() // pollLive đổi thành Arrived nếu thấy ở Đã rời kho
		delete(seen.Sig, code)
		delete(seen.SigAt, code)
		delete(seen.Late, code)
		delete(seen.Last, code)
		delete(seen.Missing, code)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].PartnerTransportationCode < out[j].PartnerTransportationCode })
	return out
}

// departedMsg: xe đã vào rồi rời kho giữa 2 lần quét — vẫn là tin 🟠 (có chuông).
func departedMsg(h departedHit) string {
	it := h.It
	msg := "🟠 <b>XE ĐÃ ĐẾN KHO</b>\n" +
		"<i>(xe vào rồi rời kho nhanh giữa 2 lần quét)</i>\n" +
		tripHead(it) + "\n"
	if t := string(h.Dep.ArrivalTime); t != "" {
		msg += "🕐 Đến kho lúc: <b>" + fmtTime(t) + "</b>\n"
	}
	if t := string(h.Dep.DepartureTime); t != "" {
		msg += "🚪 Rời kho lúc: " + fmtTime(t) + "\n"
	}
	return msg + driverLine(it) + "\n" + cargoLine(it)
}

// goneMsg: chuyến biến mất, không thấy ở Đã đến / Đã rời kho — tin im lặng.
func goneMsg(list []Transport) string {
	var b strings.Builder
	if len(list) == 1 {
		it := list[0]
		b.WriteString("❔ <b>CHUYẾN KHÔNG CÒN Ở \"SẮP ĐẾN KHO\"</b>\n")
		b.WriteString(tripHead(it) + "\n")
		b.WriteString("🕐 Dự kiến đến: " + fmtTime(it.ExpectedArrivalTime) + "\n")
		b.WriteString(fmt.Sprintf("📦 Cần nhận: %d kiện\n", totalPkg(it.WillDropOff)))
	} else {
		b.WriteString(fmt.Sprintf("❔ <b>%d CHUYẾN KHÔNG CÒN Ở \"SẮP ĐẾN KHO\"</b>\n", len(list)))
		for i, it := range list {
			if i >= 10 {
				b.WriteString(fmt.Sprintf("… và %d chuyến khác\n", len(list)-i))
				break
			}
			b.WriteString(listItem(it, "Dự kiến đến "+fmtTimeShort(it.ExpectedArrivalTime)))
		}
	}
	b.WriteString("Không thấy ở \"Đã đến kho\" lẫn \"Đã rời kho\" — có thể bị huỷ, đổi kho hoặc đổi lịch. Kiểm tra trên web nếu cần.")
	return b.String()
}

// arrivedGroupMin: từ ngần này xe vào kho cùng vòng thì gộp 1 tin
// (vd. sáng ra bù các xe vào trong đêm). Ít hơn thì vẫn báo chi tiết từng xe.
const arrivedGroupMin = 4

// diffMessages: dựng tin từ kết quả so sánh (gộp khi nhiều chuyến).
// Chuông: 🟠 xe vào kho, 🔵 xe mới, ⏰ xe trễ. Im lặng: 🔄 đổi số kiện.
func diffMessages(d scanDiff, now time.Time) []outMsg {
	var out []outMsg
	if len(d.Arrived) >= arrivedGroupMin {
		out = append(out, loud(arrivedListMsg(d.Arrived)).as("den"))
	} else {
		for _, it := range d.Arrived {
			out = append(out, loud(arrivedMsg(it)).as("den"))
		}
	}
	for _, h := range d.Departed {
		out = append(out, loud(departedMsg(h)).as("den"))
	}
	switch len(d.NewTrips) {
	case 0:
	case 1:
		out = append(out, loud(firstMsgNote(d.NewTrips[0], now, d.Surge[d.NewTrips[0].PartnerTransportationCode])).as("moi"))
	default:
		out = append(out, loud(newTripsMsgNote(d.NewTrips, now, d.Surge)).as("moi"))
	}
	switch len(d.Changes) {
	case 0:
	case 1:
		c := d.Changes[0]
		out = append(out, quiet(updateMsg(c.It, c.Old, c.New)).as("doikien"))
	default:
		out = append(out, quiet(updatesMsg(d.Changes)).as("doikien"))
	}
	switch len(d.Late) {
	case 0:
	case 1:
		out = append(out, loud(lateMsg(d.Late[0], now, d.LateMap[d.Late[0].PartnerTransportationCode])).as("tre"))
	default:
		out = append(out, loud(lateListMsg(d.Late, now, d.LateMap)).as("tre"))
	}
	switch len(d.Stuck) {
	case 0:
	case 1:
		out = append(out, loud(stuckMsg(d.Stuck[0], now, d.StuckMin)).as("bangiao"))
	default:
		out = append(out, loud(stuckListMsg(d.Stuck, now, d.StuckMin)).as("bangiao"))
	}
	if len(d.Gone) > 0 {
		out = append(out, quiet(goneMsg(d.Gone)).as("mat"))
	}
	return out
}

// nextSleep: có xe dự kiến tới trong 30 phút tới (hoặc trễ dưới 1 giờ)
// thì quét nhanh để báo 🟠 sớm; còn lại quét theo liveMin.
func nextSleep(cfg Config, up []Transport, now time.Time) time.Duration {
	normal := time.Duration(cfg.liveMin()) * time.Minute
	fast := cfg.fastMin()
	if fast <= 0 {
		return normal
	}
	for _, it := range up {
		eta, ok := parseISO(it.ExpectedArrivalTime)
		if !ok {
			continue
		}
		if d := eta.Sub(now); d <= 30*time.Minute && d >= -time.Hour {
			return time.Duration(fast) * time.Minute
		}
	}
	return normal
}

// pollLive: một vòng quét. Trả về các tin cần gửi (chưa gửi) — watch() quyết
// định thứ tự và tin mở đầu. ok=false khi không lấy được dữ liệu GHN.
func pollLive(cfg *Config, seen *SeenStore, silent bool) (arr, up []Transport, msgs []outMsg, ok bool) {
	if err := ensureSession(cfg); err != nil {
		lastErr = err.Error()
		logf("[watch] SESSION: %v", err)
		alert(*cfg, "session", "⚠️ <b>Không lấy được SESSION GHN</b>\n"+esc(err.Error())+"\nMở app → mục 7 để lấy lại.")
		return nil, nil, nil, false
	}
	now := time.Now()

	arrResp, err := fetchArrived(*cfg)
	if err != nil && isAuthErr(err) && cfg.autoSessionOn() {
		// GHN từ chối SESSION → lấy SESSION mới từ Chrome rồi thử lại ngay
		old := cfg.Session
		if bErr := tryBrowserSession(cfg, true); bErr == nil && cfg.Session != old {
			logf("[watch] SESSION bị từ chối → đã lấy SESSION mới từ trình duyệt, thử lại")
			arrResp, err = fetchArrived(*cfg)
		} else if bErr != nil {
			logf("[watch] SESSION bị từ chối, lấy từ trình duyệt lỗi: %v", bErr)
		}
	}
	if err != nil {
		lastErr = err.Error()
		logf("[watch] Lỗi đã đến: %v", err)
		if isAuthErr(err) {
			alert(*cfg, "auth", "⚠️ <b>SESSION GHN hết hạn</b>\n"+
				"App đã thử lấy SESSION mới từ Chrome nhưng không được.\n"+
				"Trên máy kho: mở Chrome → vào nhanh.ghn.vn → đăng nhập lại. App tự lấy ở lần quét sau.")
		} else if mins, due := netFailed(now); due {
			// lỗi mạng: chỉ báo khi kéo dài netAlertAfter lần quét liên tiếp — lỗi chớp nhoáng tự hết thì im
			alert(*cfg, "ghn", netAlertMsg(err, mins))
		}
		return nil, nil, nil, false
	}
	arr = arrResp.list()

	upOK := true
	if cfg.upcomingOn() {
		upResp, err := fetchUpcoming(*cfg)
		if err != nil {
			upOK = false
			lastErr = err.Error()
			logf("[watch] Lỗi sắp đến: %v", err)
		} else {
			up = upResp.list()
		}
	}

	if !seen.Day.Pending {
		seen.Day.Pending = true
		seen.Day.From = now.UnixMilli()
	}
	d := diffScan(seen, arr, up, now, silent, cfg.lateMin())
	// chống sót: chỉ khi đã có gốc, tab Sắp đến lấy đủ (không lỗi, không chạm trần)
	if !silent && upOK && cfg.upcomingOn() && len(up) < maxFetch {
		if gone := findVanished(seen, arr, up, now); len(gone) > 0 {
			dep, err := fetchDeparted(*cfg)
			if err != nil {
				logf("[watch] Lỗi tra Đã rời kho: %v", err)
			}
			for _, it := range gone {
				code := it.PartnerTransportationCode
				if t, ok := dep[code]; ok && departedFresh(t, seen.Visit[code]) {
					delete(seen.Gone, code)
					seen.Arrived[code] = now.UnixMilli()
					d.Departed = append(d.Departed, departedHit{It: it, Dep: t})
					seen.Day.Arrived[code] = totalPkg(it.WillDropOff)
					// đã rời kho = bàn giao xong; thời gian = đến → rời (nếu GHN có)
					mins := -1
					a, okA := parseISO(string(t.ArrivalTime))
					dp, okD := parseISO(string(t.DepartureTime))
					if okA && okD && !dp.Before(a) {
						mins = int(dp.Sub(a).Minutes())
					}
					seen.Day.Done[code] = mins
				} else {
					d.Gone = append(d.Gone, it)
				}
			}
			logf("[watch] Chuyến biến mất: %d (thấy ở Đã rời kho: %d)", len(gone), len(d.Departed))
		}
	}
	d.Stuck = trackHandover(seen, arr, now, silent, cfg.handoverMin())
	d.StuckMin = cfg.handoverMin()
	cleanSeen(seen)
	saveSeen(seen)
	markScan()

	// Lần gốc phải lấy đủ cả 2 tab: nếu tab Sắp đến lỗi thì phần đã đến
	// được ghi nhớ im lặng, nhưng vẫn giữ "lần gốc" để vòng sau làm tiếp —
	// không thì mọi xe sắp đến sẽ bị coi là mới.
	if silent && !upOK {
		return arr, up, nil, false
	}
	if upOK {
		lastErr = ""
	}
	if len(d.Late) > 0 {
		d.LateMap = map[string]string{}
		for i, it := range d.Late {
			if i >= 5 {
				break // tối đa 5 lệnh gọi / vòng
			}
			if u := fetchVehicleMap(*cfg, it.VehiclePlate); u != "" {
				d.LateMap[it.PartnerTransportationCode] = u
			}
		}
	}
	if upOK {
		d.Surge = surgeNotes(*cfg, arr, up, d.NewTrips, now) // học số xe mỗi ca + đánh dấu xe tăng cường
	}
	msgs = diffMessages(d, now)
	down := netRecovered(now)
	if alertsClear() && !silent {
		txt := "✅ <b>Đã kết nối lại GHN</b>"
		if down > 0 {
			txt += " sau " + durVi(down)
		}
		k := "kythuat"
		if down >= time.Hour {
			k = "loidai" // nhóm đã nhận tin mất kết nối → cũng báo đã có lại
		}
		msgs = append([]outMsg{quiet(txt + " — tiếp tục theo dõi, đã bù các thay đổi.").as(k)}, msgs...)
	}
	return arr, up, msgs, true
}

// pkgSig: chữ ký số kiện để phát hiện thay đổi.
func pkgSig(w WillDropOff) string {
	return fmt.Sprintf("%d %d %d %d", w.NumOfPkg, w.NumOfPkgBulky, w.NumOfPkgFwd, w.NumOfPkgFragile)
}

func sigToPkg(sig string) WillDropOff {
	var w WillDropOff
	fmt.Sscanf(sig, "%d %d %d %d", &w.NumOfPkg, &w.NumOfPkgBulky, &w.NumOfPkgFwd, &w.NumOfPkgFragile)
	return w
}

// ---------------------------------------------------------------- tin nhắn

func tripHead(it Transport) string {
	line := "🚚 Chuyến: <b>" + esc(it.PartnerTransportationCode) + "</b>"
	t := typeOpsVi(it.TypeOps)
	switch {
	case !blank(it.RouteScheduleName):
		line += "\n🛣 Tuyến: " + esc(it.RouteScheduleName)
		if t != "-" {
			line += " (" + esc(t) + ")"
		}
	case t != "-":
		line += "\n🛣 Loại chuyến: " + esc(t)
	}
	return line
}

// blank: GHN để trống hoặc "-" khi chưa gán tài xế / xe.
func blank(s string) bool {
	s = strings.TrimSpace(s)
	return s == "" || s == "-" || s == "--"
}

// driverLine: tài xế + xe; chưa gán thì ghi rõ thay vì in "-".
func driverLine(it Transport) string {
	noDriver, noCar := blank(it.DriverName), blank(it.VehiclePlate)
	if noDriver && noCar && blank(it.DriverPhone) {
		return "👤 Tài xế, xe: chưa gán"
	}
	var lines []string
	if noDriver {
		lines = append(lines, "👤 Tài xế: chưa gán")
	} else {
		lines = append(lines, "👤 Tài xế: "+esc(strings.TrimSpace(it.DriverName)))
	}
	if !blank(it.DriverPhone) {
		lines = append(lines, "📞 SĐT: "+esc(strings.TrimSpace(it.DriverPhone)))
	}
	if noCar {
		lines = append(lines, "🚛 Xe: chưa gán")
	} else {
		v := "🚛 Xe: " + esc(strings.TrimSpace(it.VehiclePlate))
		if kg := kgStr(it.Capacity); kg != "" {
			v += " (" + kg + ")"
		}
		lines = append(lines, v)
	}
	return strings.Join(lines, "\n")
}

// kgStr: tải trọng "1.900 kg"; trống / 0 / "-" → "".
func kgStr(v interface{}) string {
	c := strings.TrimSpace(capStr(v))
	if blank(c) || c == "0" {
		return ""
	}
	n, err := strconv.Atoi(c)
	if err != nil {
		return esc(c) + " kg"
	}
	return thousands(n) + " kg"
}

func thousands(n int) string {
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "." + s[i:]
	}
	return s
}

// pkgDetail: "cồng kềnh 1 · cần rã 8 · chuyển tiếp 5" — đúng 3 nhóm như web GHN.
func pkgDetail(w WillDropOff) string {
	var p []string
	if w.NumOfPkg > 0 {
		p = append(p, fmt.Sprintf("  • Bao cần rã: %d", w.NumOfPkg))
	}
	if w.NumOfPkgBulky > 0 {
		p = append(p, fmt.Sprintf("  • Kiện cồng kềnh: %d", w.NumOfPkgBulky))
	}
	if w.NumOfPkgFwd > 0 {
		p = append(p, fmt.Sprintf("  • Bao chuyển tiếp: %d", w.NumOfPkgFwd))
	}
	return strings.Join(p, "\n")
}

func cargoLine(it Transport) string {
	n := totalPkg(it.WillDropOff)
	if n == 0 {
		return "📦 Cần nhận: chưa có kiện" + extraLines(it)
	}
	line := fmt.Sprintf("📦 Cần nhận: <b>%d</b> kiện", n)
	if d := pkgDetail(it.WillDropOff); d != "" {
		line += "\n" + d
	}
	return line + extraLines(it)
}

// extraLines: dễ vỡ (GHN đếm riêng, không cộng vào tổng) + nhóm hàng.
func extraLines(it Transport) string {
	out := ""
	if n := it.WillDropOff.NumOfPkgFragile; n > 0 {
		out += fmt.Sprintf("\n⚠️ <b>Có %d kiện dễ vỡ</b>", n)
	}
	if g := groupLine(it); g != "" {
		out += "\n" + g
	}
	return out
}

// groupLine: nhóm hàng của chuyến, như cột "Nhóm hàng" trên web.
func groupLine(it Transport) string {
	clean := func(in []string) []string {
		var out []string
		for _, x := range in {
			if !blank(x) {
				out = append(out, esc(strings.TrimSpace(x)))
			}
		}
		return out
	}
	if ex := clean(it.ExcludeSortGroupCodes); len(ex) > 0 {
		return "🏷 Ngoại trừ nhóm: " + strings.Join(ex, ", ")
	}
	if in := clean(it.IncludeSortGroupCodes); len(in) > 0 {
		return "🏷 Thuộc nhóm: " + strings.Join(in, ", ")
	}
	return ""
}

// etaLeft: "còn 40 phút" / "còn 1 giờ 5 phút" / "trễ 15 phút" so với giờ dự kiến.
func etaLeft(iso string, now time.Time) string {
	eta, ok := parseISO(iso)
	if !ok {
		return ""
	}
	diff := int(eta.Sub(now).Round(time.Minute).Minutes())
	if diff == 0 {
		return "sắp tới nơi"
	}
	abs := diff
	if abs < 0 {
		abs = -abs
	}
	txt := fmt.Sprintf("%d phút", abs%60)
	if h := abs / 60; h > 0 {
		txt = fmt.Sprintf("%d giờ", h)
		if abs%60 > 0 {
			txt += fmt.Sprintf(" %d phút", abs%60)
		}
	}
	if diff > 0 {
		return "còn " + txt
	}
	return "trễ " + txt
}

// etaShort: dạng gọn cho danh sách: "40'", "1h05", "trễ 15'".
func etaShort(iso string, now time.Time) string {
	eta, ok := parseISO(iso)
	if !ok {
		return ""
	}
	diff := int(eta.Sub(now).Round(time.Minute).Minutes())
	abs := diff
	if abs < 0 {
		abs = -abs
	}
	txt := fmt.Sprintf("%d'", abs)
	if abs >= 60 {
		txt = fmt.Sprintf("%dh%02d", abs/60, abs%60)
	}
	if diff < 0 {
		return "trễ " + txt
	}
	return txt
}

// firstMsg: lần đầu thấy chuyến trong "Sắp đến kho" (kể cả 0 kiện).
func firstMsg(it Transport) string { return firstMsgAt(it, time.Now()) }

func firstMsgAt(it Transport, now time.Time) string { return firstMsgNote(it, now, "") }

// firstMsgNote: tin 🔵 + dòng ghi chú (vd. "➕ XE TĂNG CƯỜNG…") ngay dưới giờ dự kiến.
func firstMsgNote(it Transport, now time.Time, note string) string {
	head := "🔵 <b>XE SẮP ĐẾN KHO</b>\n"
	if note != "" {
		head = "🔵 <b>XE TĂNG CƯỜNG SẮP ĐẾN KHO</b>\n"
		note += "\n"
	}
	return head +
		tripHead(it) + "\n" +
		etaBlock(it, now) + "\n" +
		note +
		driverLine(it) + "\n" +
		cargoLine(it)
}

// etaBlock: "🕐 Dự kiến đến: …" + dòng "⏳ Còn … / Đã trễ …".
func etaBlock(it Transport, now time.Time) string {
	out := "🕐 Dự kiến đến: " + fmtTime(it.ExpectedArrivalTime)
	if left := etaLeft(it.ExpectedArrivalTime, now); left != "" {
		switch {
		case strings.HasPrefix(left, "trễ "):
			out += "\n⏳ Đã trễ <b>" + strings.TrimPrefix(left, "trễ ") + "</b> so với dự kiến"
		case strings.HasPrefix(left, "còn "):
			out += "\n⏳ Còn <b>" + strings.TrimPrefix(left, "còn ") + "</b> nữa"
		default:
			out += "\n⏳ Sắp tới nơi"
		}
	}
	return out
}

// pkgInline: "Bao cần rã 2 · Kiện cồng kềnh 19" (bỏ loại = 0); "" nếu chưa có kiện.
func pkgInline(w WillDropOff) string {
	var p []string
	if w.NumOfPkg > 0 {
		p = append(p, fmt.Sprintf("Bao cần rã %d", w.NumOfPkg))
	}
	if w.NumOfPkgBulky > 0 {
		p = append(p, fmt.Sprintf("Kiện cồng kềnh %d", w.NumOfPkgBulky))
	}
	if w.NumOfPkgFwd > 0 {
		p = append(p, fmt.Sprintf("Bao chuyển tiếp %d", w.NumOfPkgFwd))
	}
	if w.NumOfPkgFragile > 0 {
		p = append(p, fmt.Sprintf("⚠️ dễ vỡ %d", w.NumOfPkgFragile))
	}
	return strings.Join(p, " · ")
}

// sumPkg: cộng kiện của cả danh sách.
func sumPkg(list []Transport) WillDropOff {
	var s WillDropOff
	for _, it := range list {
		s.NumOfPkg += it.WillDropOff.NumOfPkg
		s.NumOfPkgBulky += it.WillDropOff.NumOfPkgBulky
		s.NumOfPkgFwd += it.WillDropOff.NumOfPkgFwd
		s.NumOfPkgFragile += it.WillDropOff.NumOfPkgFragile
	}
	return s
}

// listHead: "🔵 Sắp đến kho: 4 xe · 21 kiện" + dòng chi tiết loại kiện.
func listHead(icon, label string, list []Transport) string {
	w := sumPkg(list)
	line := fmt.Sprintf("%s %s: <b>%d</b> xe", icon, label, len(list))
	if n := totalPkg(w); n > 0 {
		line += fmt.Sprintf(" · <b>%d</b> kiện\n   📦 %s", n, pkgInline(w))
	}
	return line + "\n"
}

// listItemPkg: như listItem, thêm dòng 📦 chi tiết loại kiện khi xe đã có kiện.
func listItemPkg(it Transport, detail string) string {
	s := listItem(it, detail)
	if d := pkgInline(it.WillDropOff); d != "" {
		s += "   📦 " + d + "\n"
	}
	return s
}

// listItem: một xe trong tin gộp — 2 dòng: mã + tuyến, rồi chi tiết.
func listItem(it Transport, detail string) string {
	line := "• <b>" + esc(it.PartnerTransportationCode) + "</b>"
	if !blank(it.RouteScheduleName) {
		line += " — " + esc(it.RouteScheduleName)
	}
	return line + "\n   " + detail + "\n"
}

// upDetail: "Dự kiến đến 17:19 (còn 40 phút) · 14 kiện" / "(⏰ trễ 45 phút)".
func upDetail(it Transport, now time.Time) string {
	d := "Dự kiến đến " + fmtTimeShort(it.ExpectedArrivalTime)
	if l := etaLeft(it.ExpectedArrivalTime, now); l != "" {
		if strings.HasPrefix(l, "trễ ") {
			d += " (⏰ " + l + ")"
		} else {
			d += " (" + l + ")"
		}
	}
	return d + " · " + strconv.Itoa(totalPkg(it.WillDropOff)) + " kiện"
}

// inDetail: "Đến kho lúc 16:39 (trễ 15 phút) · 15 kiện · Chưa bàn giao".
func inDetail(it Transport, withStatus bool) string {
	d := "Đến kho lúc " + fmtTimeShort(it.ArrivalTime)
	if lt := lateText(it); strings.HasPrefix(lt, "Đến trễ") {
		d += " (" + esc(strings.ToLower(strings.TrimPrefix(lt, "Đến "))) + ")"
	}
	d += " · " + strconv.Itoa(totalPkg(it.WillDropOff)) + " kiện"
	if withStatus {
		if st := statusVi(it.StopSessionStatus); st != "-" {
			d += " · " + esc(st)
		}
	}
	return d
}

// totalLine: "📦 Tổng cần nhận: 60 kiện (Bao cần rã 48 · Kiện cồng kềnh 12)".
func totalLine(list []Transport) string {
	w := sumPkg(list)
	t := "📦 Tổng cần nhận: <b>" + strconv.Itoa(totalPkg(w)) + "</b> kiện"
	if p := pkgInline(w); p != "" {
		t += "\n   " + p
	}
	return t
}

// newTripsMsg: nhiều chuyến cùng xuất hiện trong một vòng quét → một tin.
func newTripsMsg(list []Transport) string { return newTripsMsgAt(list, time.Now()) }

func newTripsMsgAt(list []Transport, now time.Time) string { return newTripsMsgNote(list, now, nil) }

func newTripsMsgNote(list []Transport, now time.Time, notes map[string]string) string {
	var b strings.Builder
	b.WriteString(fmt.Sprintf("🔵 <b>%d XE MỚI SẮP ĐẾN KHO</b>\n", len(list)))
	for i, it := range list {
		if i >= 8 {
			b.WriteString(fmt.Sprintf("… và %d chuyến khác\n", len(list)-i))
			break
		}
		b.WriteString(listItemPkg(it, upDetail(it, now)))
		if n := notes[it.PartnerTransportationCode]; n != "" {
			b.WriteString("   " + n + "\n")
		}
	}
	if sumPkg(list) != (WillDropOff{}) {
		b.WriteString(totalLine(list))
	}
	return strings.TrimRight(b.String(), "\n")
}

// updatesMsg: nhiều chuyến đổi số kiện trong cùng vòng quét → một tin.
func updatesMsg(list []pkgChange) string {
	var b strings.Builder
	b.WriteString(fmt.Sprintf("🔄 <b>CẬP NHẬT SỐ KIỆN — %d CHUYẾN</b>\n", len(list)))
	for i, c := range list {
		if i >= 10 {
			b.WriteString(fmt.Sprintf("… và %d chuyến khác\n", len(list)-i))
			break
		}
		o, n := totalPkg(sigToPkg(c.Old)), totalPkg(sigToPkg(c.New))
		d := fmt.Sprintf("Cần nhận: %d → <b>%d</b> kiện", o, n)
		if diff := n - o; diff > 0 {
			d += fmt.Sprintf(" (+%d)", diff)
		} else if diff < 0 {
			d += fmt.Sprintf(" (%d)", diff)
		}
		b.WriteString(listItem(c.It, d))
		if p := pkgInline(sigToPkg(c.New)); p != "" {
			b.WriteString("   📦 " + p + "\n")
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

// updateMsg: số kiện thay đổi (báo mỗi lần đổi, tới khi xe vào kho).
func updateMsg(it Transport, oldSig, newSig string) string {
	o, nw := sigToPkg(oldSig), sigToPkg(newSig)
	line := func(label string, a, b int) string {
		if a == b {
			return ""
		}
		return fmt.Sprintf("  • %s: %d → <b>%d</b>\n", label, a, b)
	}
	body := line("Bao cần rã", o.NumOfPkg, nw.NumOfPkg) +
		line("Kiện cồng kềnh", o.NumOfPkgBulky, nw.NumOfPkgBulky) +
		line("Bao chuyển tiếp", o.NumOfPkgFwd, nw.NumOfPkgFwd) +
		line("Kiện dễ vỡ", o.NumOfPkgFragile, nw.NumOfPkgFragile)
	if body == "" {
		body = "  • Số kiện không đổi\n"
	}
	return "🔄 <b>CẬP NHẬT SỐ KIỆN</b>\n" +
		tripHead(it) + "\n" +
		"🕐 Dự kiến đến: " + fmtTime(it.ExpectedArrivalTime) + etaParen(it.ExpectedArrivalTime) + "\n" +
		driverLine(it) + "\n" +
		"📦 Thay đổi:\n" + body +
		fmt.Sprintf("📦 Tổng cần nhận: %d → <b>%d</b> kiện", totalPkg(o), totalPkg(nw))
}

// etaParen: " (còn 40 phút)" / " (đã trễ 45 phút)".
func etaParen(iso string) string {
	l := etaLeft(iso, time.Now())
	if l == "" {
		return ""
	}
	if strings.HasPrefix(l, "trễ ") {
		return " (đã " + l + ")"
	}
	return " (" + l + ")"
}

// arrivedMsg: xe đã vào kho — chốt, không báo nữa.
func arrivedMsg(it Transport) string {
	msg := "🟠 <b>XE ĐÃ ĐẾN KHO</b>\n" +
		tripHead(it) + "\n" +
		"🕐 Đến kho lúc: <b>" + fmtTime(it.ArrivalTime) + "</b>"
	if lt := lateText(it); lt != "" {
		msg += "\n⏱ " + esc(lt) + " so với dự kiến (" + fmtTimeShort(it.ExpectedArrivalTime) + ")"
	}
	if st := statusVi(it.StopSessionStatus); st != "-" {
		msg += "\n📋 Bàn giao: " + esc(st)
	}
	return msg + "\n" + driverLine(it) + "\n" + cargoLine(it)
}

// startMsg: tin duy nhất khi mới bật theo dõi (chưa có dữ liệu cũ).
func startMsg(cfg Config, arr, up []Transport) string {
	msg := "👀 <b>BẮT ĐẦU THEO DÕI</b>\n" +
		"🏭 Kho: <code>" + esc(cfg.LocationID) + "</code>\n" +
		fmt.Sprintf("🟠 Trong kho: <b>%d</b> • 🔵 Sắp đến: <b>%d</b>\n", len(arr), len(up))
	msg += "Mỗi chuyến: báo lần đầu khi xuất hiện → báo khi số kiện đổi → dừng khi xe vào kho."
	return msg
}

// resumeMsg: bật lại khi còn dữ liệu cũ → các tin bù đi ngay sau tin này.
func resumeMsg(cfg Config, last time.Time, n int, arr, up []Transport) string {
	msg := "▶️ <b>TIẾP TỤC THEO DÕI</b>\n" +
		"🏭 Kho: <code>" + esc(cfg.LocationID) + "</code> • quét lần cuối " + last.Format("02/01 15:04") + "\n" +
		fmt.Sprintf("🟠 Trong kho: <b>%d</b> • 🔵 Sắp đến: <b>%d</b>\n", len(arr), len(up))
	if n > 0 {
		msg += fmt.Sprintf("Bù %d tin thay đổi trong lúc tắt ↓", n)
	} else {
		msg += "Không có thay đổi trong lúc tắt."
	}
	return msg
}

// arrivedListMsg: nhiều xe vào kho cùng vòng (thường là sáng ra, bù đêm) → 1 tin.
func arrivedListMsg(list []Transport) string {
	var b strings.Builder
	b.WriteString(fmt.Sprintf("🟠 <b>%d XE ĐÃ ĐẾN KHO</b>\n", len(list)))
	total := 0
	for i, it := range list {
		total += totalPkg(it.WillDropOff)
		if i >= 15 {
			continue
		}
		b.WriteString(listItemPkg(it, inDetail(it, false)))
	}
	if len(list) > 15 {
		b.WriteString(fmt.Sprintf("… và %d chuyến khác\n", len(list)-15))
	}
	_ = total
	b.WriteString(totalLine(list))
	return b.String()
}

// lateBy: "45 phút" / "1 giờ 10 phút" xe đã trễ.
func lateBy(it Transport, now time.Time) string {
	l := etaLeft(it.ExpectedArrivalTime, now)
	return strings.TrimPrefix(l, "trễ ")
}

// lateMsg: xe quá giờ dự kiến mà chưa vào kho — báo 1 lần, kèm SĐT tài xế để gọi
// và link vị trí xe hiện tại (nếu GHN có toạ độ).
func lateMsg(it Transport, now time.Time, mapURL string) string {
	msg := "⏰ <b>XE TRỄ " + strings.ToUpper(esc(lateBy(it, now))) + " — CHƯA VÀO KHO</b>\n" +
		tripHead(it) + "\n" +
		"🕐 Dự kiến đến: " + fmtTime(it.ExpectedArrivalTime) + "\n" +
		driverLine(it) + "\n" +
		cargoLine(it)
	if mapURL != "" {
		msg += "\n📍 <a href=\"" + esc(mapURL) + "\">Xem xe đang ở đâu</a>"
	}
	return msg
}

func lateListMsg(list []Transport, now time.Time, maps map[string]string) string {
	var b strings.Builder
	b.WriteString(fmt.Sprintf("⏰ <b>%d XE TRỄ — CHƯA VÀO KHO</b>\n", len(list)))
	for i, it := range list {
		if i >= 10 {
			b.WriteString(fmt.Sprintf("… và %d chuyến khác\n", len(list)-i))
			break
		}
		d := "Dự kiến đến " + fmtTimeShort(it.ExpectedArrivalTime) + ", đã trễ " + esc(lateBy(it, now))
		if !blank(it.DriverPhone) {
			d += "\n   📞 SĐT: " + esc(strings.TrimSpace(it.DriverPhone))
		}
		if u := maps[it.PartnerTransportationCode]; u != "" {
			d += " · <a href=\"" + esc(u) + "\">📍 vị trí xe</a>"
		}
		b.WriteString(listItem(it, d))
	}
	return strings.TrimRight(b.String(), "\n")
}

// summaryMsg: 📊 tổng kết khi hết khung giờ. Cũng là tín hiệu "app còn sống":
// hôm nào không thấy tin này là app đã chết.
func summaryMsg(cfg Config, d DayStats, now time.Time) string {
	pkg := 0
	for _, n := range d.Arrived {
		pkg += n
	}
	from, to := "-", now.Format("15:04")
	if d.From > 0 {
		f := time.UnixMilli(d.From)
		from = f.Format("02/01 15:04")
		if f.YearDay() != now.YearDay() {
			to = now.Format("02/01 15:04")
		}
	}
	msg := "📊 <b>TỔNG KẾT</b> " + from + " → " + to + "\n" +
		"🏭 Kho: <code>" + esc(cfg.LocationID) + "</code>\n" +
		fmt.Sprintf("🟠 Xe vào kho: <b>%d</b> • 📦 <b>%d</b> kiện\n", len(d.Arrived), pkg)
	if h := handoverSummary(d); h != "" {
		msg += h + "\n"
	}
	if cfg.lateMin() > 0 {
		msg += fmt.Sprintf("⏰ Đã báo trễ: <b>%d</b> xe\n", d.Late)
	}
	msg += fmt.Sprintf("🔵 Còn ở Sắp đến: <b>%d</b>", d.LastUp)
	if d.LateNow > 0 {
		msg += fmt.Sprintf(" (trễ: %d)", d.LateNow)
	}
	msg += "\n✅ App vẫn chạy"
	if !fullDay(cfg) {
		msg += " — quét lại lúc " + cfg.watchFrom()
	}
	return msg
}

// fullDay: khung theo dõi cả ngày (không có lúc "hết khung").
func fullDay(cfg Config) bool {
	from, to := hhmmToMin(cfg.watchFrom()), hhmmToMin(cfg.watchTo())
	if from < 0 || to < 0 || from == to {
		return true
	}
	span := to - from
	if span < 0 {
		span += 24 * 60
	}
	return span >= 24*60-30 // vd. 00:00–23:59
}

// summaryDue: lúc gửi 📊. Bình thường = vừa ra khỏi khung giờ.
// Khung cả ngày thì gửi khi qua ngày mới; phòng hờ: phiên kéo dài quá 20 giờ.
func summaryDue(cfg Config, d DayStats, now time.Time, inWindow bool) bool {
	if !d.Pending || d.From == 0 {
		return false
	}
	from := time.UnixMilli(d.From)
	if !inWindow && !fullDay(cfg) {
		return true
	}
	if fullDay(cfg) && from.YearDay() != now.YearDay() {
		return true
	}
	return now.Sub(from) > 20*time.Hour
}

// shiftMsg: tóm tắt đầu ca — lặp lại mỗi ca.
func shiftMsg(cfg Config, name string, arr, up []Transport) string {
	var b strings.Builder
	b.WriteString("🕐 <b>BẮT ĐẦU CA " + esc(name) + "</b>\n")
	b.WriteString("🏭 Kho: <code>" + esc(cfg.LocationID) + "</code>\n")
	if sv := surgeSummary(cfg, time.Now()); sv != "" {
		b.WriteString(sv + "\n")
	}
	b.WriteString(listHead("🟠", "Đang trong kho", arr))
	for i, it := range arr {
		if i >= 4 {
			b.WriteString(fmt.Sprintf("… và %d xe khác\n", len(arr)-i))
			break
		}
		b.WriteString(listItemPkg(it, inDetail(it, true)))
	}
	b.WriteString(listHead("🔵", "Sắp đến kho", up))
	for i, it := range up {
		if i >= 6 {
			b.WriteString(fmt.Sprintf("… và %d chuyến khác\n", len(up)-i))
			break
		}
		b.WriteString(listItemPkg(it, upDetail(it, time.Now())))
	}
	return strings.TrimRight(b.String(), "\n")
}

// ---------------------------------------------------------------- gửi tin

// outMsg: một tin cần gửi. Quiet = tin phụ (🔄 🕐 📊 ▶️ ✅): vẫn hiện trong nhóm
// nhưng không rung/chuông, để điện thoại chỉ kêu khi xe đến / xe trễ / có lỗi.
type outMsg struct {
	Text  string
	Quiet bool
	Kind  string       // loại tin (notify.go) — quyết định nơi nhận
	To    []chatTarget // nil = theo loại tin (tin gửi bù thì chỉ nơi còn thiếu)
	At    int64        // ms lúc tạo tin gốc (tin gửi bù)
}

func loud(t string) outMsg  { return outMsg{Text: t} }
func quiet(t string) outMsg { return outMsg{Text: t, Quiet: true} }

var liveQueue = make(chan outMsg, 200)
var liveOnce sync.Once

// sendBackoff: thử lại nơi bị lỗi (mất mạng tạm) — tổng ~3 phút rồi mới bỏ.
var sendBackoff = []time.Duration{5 * time.Second, 15 * time.Second, 40 * time.Second, 2 * time.Minute}

// deliver: gửi một tin tới mọi nơi nhận; nơi lỗi tạm thời thì thử lại riêng nơi đó.
// Thử hết mà vẫn lỗi (mất mạng / Telegram bị chặn lâu) → cất vào hộp thư chờ, gửi bù sau
// chứ không bỏ tin — app đã ghi nhớ "đã báo" nên bỏ tin là mất hẳn.
func deliver(c Config, m outMsg) {
	targets := m.To
	if targets == nil {
		targets = c.targetsFor(m.Kind)
	}
	if len(targets) == 0 {
		return // loại tin này đã tắt ở mọi nơi
	}
	for attempt := 0; ; attempt++ {
		failed, errs := sendTelegramTo(c, targets, m.Text, m.Quiet)
		if len(failed) == 0 {
			return
		}
		var retry []chatTarget
		for i, t := range failed {
			if isPermanent(errs[i]) {
				logf("[telegram] Bỏ %s: %v", t.chat, errs[i])
				continue
			}
			retry = append(retry, t)
		}
		if len(retry) == 0 {
			return
		}
		if attempt >= len(sendBackoff) {
			logf("[telegram] Chưa gửi được sau %d lần thử: %v → cất vào hộp thư chờ", attempt+1, errs[0])
			m.To = retry
			if m.At == 0 {
				m.At = time.Now().UnixMilli()
			}
			outboxAdd(m)
			return
		}
		logf("[telegram] Gửi lỗi (%v) — thử lại %d nơi sau %v", errs[0], len(retry), sendBackoff[attempt])
		time.Sleep(sendBackoff[attempt])
		targets = retry
	}
}

func sendLive(cfg Config, text string) { enqueue(loud(text)) }

// drainQueue: chờ hàng đợi gửi hết (trước khi thoát để cập nhật).
func drainQueue(max time.Duration) {
	end := time.Now().Add(max)
	for len(liveQueue) > 0 && time.Now().Before(end) {
		time.Sleep(200 * time.Millisecond)
	}
	time.Sleep(1500 * time.Millisecond) // tin đang gửi dở
}
func sendQuiet(cfg Config, text string) { enqueue(quiet(text)) }

// watchWake: đánh thức vòng theo dõi (vd. chủ app bấm "Cài ngay").
var watchWake = make(chan struct{}, 1)

func wakeWatch() {
	select {
	case watchWake <- struct{}{}:
	default:
	}
}

func enqueue(m outMsg) {
	liveOnce.Do(func() {
		go func() {
			for m := range liveQueue {
				deliver(loadCfg(), m)
				time.Sleep(tgGap)
			}
		}()
	})
	if k, ok := kindInfo(m.Kind); m.At == 0 && ok && !k.Tech {
		logBotEvent(loadCfg(), m) // để trợ lý AI biết hôm nay bot đã báo gì
	}
	select {
	case liveQueue <- m:
	default:
		// hàng đợi đầy (mất mạng lâu) → cất hộp thư chờ, không bỏ tin
		logf("[watch] Hàng đợi Telegram đầy → cất hộp thư chờ")
		if m.To == nil {
			m.To = loadCfg().targetsFor(m.Kind)
		}
		m.At = time.Now().UnixMilli()
		outboxAdd(m)
	}
}

// ---------------------------------------------------------------- tiến trình nền

func watchLockPath() string { return filepath.Join(exeDir, "watch.lock") }

type watchLock struct {
	PID   int    `json:"pid"`
	Since string `json:"since"`
	Start int64  `json:"start,omitempty"` // giờ tạo tiến trình (chống PID bị cấp lại)
}

func readWatchLock() (watchLock, bool) {
	var l watchLock
	b, err := os.ReadFile(watchLockPath())
	if err != nil || json.Unmarshal(b, &l) != nil || l.PID <= 0 {
		return watchLock{}, false
	}
	return l, true
}

func acquireWatchLock() (func(), error) {
	if running, pid, since := watchRunning(); running {
		return nil, fmt.Errorf("đã có tiến trình theo dõi (PID %d, từ %s)", pid, since)
	}
	me := watchLock{PID: os.Getpid(), Since: time.Now().Format("02/01 15:04:05")}
	if st, ok := procStartTime(me.PID); ok {
		me.Start = st
	}
	b, _ := json.Marshal(me)
	if err := os.WriteFile(watchLockPath(), b, 0600); err != nil {
		logf("[watch] Không tạo được watch.lock (%v) — chạy không khoá", err)
		return func() {}, nil
	}
	return func() {
		// chỉ xoá nếu lock vẫn là của mình
		if l, ok := readWatchLock(); ok && l.PID == me.PID {
			_ = os.Remove(watchLockPath())
		}
	}, nil
}

// lockAlive: PID trong lock còn sống VÀ đúng là tiến trình đã ghi lock.
// Windows hay cấp lại PID cho chương trình khác; chỉ dựa vào PID thì menu
// báo nhầm ĐANG CHẠY và lệnh dừng có thể giết nhầm chương trình đó.
func lockAlive(l watchLock) bool {
	if !pidAlive(l.PID) {
		return false
	}
	if l.Start == 0 {
		return true // lock bản cũ (≤2.3.0) chưa có giờ tạo
	}
	cur, ok := procStartTime(l.PID)
	if !ok {
		return true // không đọc được (quyền) → tin PID
	}
	return cur == l.Start
}

func watchRunning() (bool, int, string) {
	l, ok := readWatchLock()
	if !ok || l.PID == os.Getpid() {
		return false, 0, ""
	}
	if !lockAlive(l) {
		return false, 0, ""
	}
	return true, l.PID, l.Since
}

func stopWatch(pid int) {
	if pid <= 0 {
		return
	}
	// kiểm lại ngay trước khi giết: đúng tiến trình theo dõi mới giết
	if l, ok := readWatchLock(); !ok || l.PID != pid || !lockAlive(l) {
		logf("[stop] PID %d không còn là tiến trình theo dõi — không giết", pid)
		_ = os.Remove(watchLockPath())
		return
	}
	if p, err := os.FindProcess(pid); err == nil {
		_ = p.Kill()
	}
	time.Sleep(800 * time.Millisecond)
	if !pidAlive(pid) {
		_ = os.Remove(watchLockPath())
	}
}

// startHiddenWatch: chạy --watch ẩn, tách khỏi cửa sổ hiện tại.
func startHiddenWatch() error {
	clearStopIntent() // bật bằng tay → tự bật lại hoạt động trở lại
	exe := exePath()
	if runtime.GOOS != "windows" {
		cmd := exec.Command(exe, "--watch")
		detach(cmd)
		return cmd.Start()
	}
	content := "CreateObject(\"Wscript.Shell\").Run \"\"\"" + exe + "\"\" --watch\", 0, False\r\n"
	if err := os.WriteFile(watchVbsPath(), []byte(content), 0644); err != nil {
		return err
	}
	return exec.Command("wscript.exe", watchVbsPath()).Start()
}

func watchVbsPath() string { return filepath.Join(exeDir, "run-watch.vbs") }

func menuLive() {
	cfg := loadCfg()
	if running, pid, since := watchRunning(); running {
		fmt.Printf("🟢 Đang theo dõi — PID %d (từ %s).\n", pid, since)
		if t := lastScanTime(); !t.IsZero() {
			fmt.Printf("   Lần quét cuối: %s\n", t.Format("02/01 15:04:05"))
		}
		fmt.Println("   Đóng cửa sổ này KHÔNG dừng app.")
		if cfg.Paused && askYes("⏸ Đang tạm dừng báo (lệnh /tat). Báo lại ngay? (Y/n)", "Y") {
			cfg.Paused = false
			_ = saveCfg(cfg)
			fmt.Println("▶️ Đã bật lại báo.")
		}
		if askYes("Dừng theo dõi? (sẽ báo vào nhóm)", "N") {
			cmdStop()
		}
		waitEnter()
		return
	}

	fmt.Println("🔴 Chưa có tiến trình theo dõi nào đang chạy.")
	min := ask("Quét mỗi bao nhiêu phút? (1–60)", "5")
	n, err := strconv.Atoi(strings.TrimSpace(min))
	if err != nil || n < 1 || n > 60 {
		n = 5
	}
	cfg.LiveMin = intPtr(n)
	if err := saveCfg(cfg); err != nil {
		fmt.Println("❌ Lỗi lưu:", err)
		waitEnter()
		return
	}
	fmt.Printf("✅ Quét mỗi %d phút.\n", n)
	if !inWatchWindow(time.Now(), cfg) {
		fmt.Printf("⚠️ %s NGOÀI khung %s–%s → chờ tới %s mới quét (đổi ở mục 8).\n",
			time.Now().Format("15:04"), cfg.watchFrom(), cfg.watchTo(), cfg.watchFrom())
	}
	if askYes("Chạy nền ngay (ẩn — đóng cửa sổ vẫn chạy)? (Y/n)", "Y") {
		if err := startHiddenWatch(); err != nil {
			fmt.Println("❌ Không chạy nền được:", err)
			waitEnter()
			return
		}
		time.Sleep(2 * time.Second)
		if ok, pid, _ := watchRunning(); ok {
			fmt.Printf("▶️ Đang chạy nền — PID %d. Đóng cửa sổ này vẫn chạy.\n", pid)
			fmt.Println("   Dừng: mục 5, hoặc Ctrl+Alt+S (tạo ở mục 11).")
		} else {
			fmt.Println("⚠️ Chưa thấy tiến trình nền — chạy --doctor để xem.")
		}
		waitEnter()
		return
	}
	if askYes("Chạy trong cửa sổ này để xem log? (đóng cửa sổ là dừng) (y/N)", "N") {
		watch()
		return
	}
	waitEnter()
}

// cmdStop: dừng tiến trình nền và báo vào nhóm.
func cmdStop() bool {
	cfg := loadCfg()
	running, pid, since := watchRunning()
	if !running {
		fmt.Println("Không có tiến trình nào đang chạy.")
		return false
	}
	if !requirePIN("dừng theo dõi") {
		waitEnter()
		return false
	}
	fmt.Printf("Dừng PID %d (từ %s)...\n", pid, since)
	setStopIntent() // trước khi tắt, để lớp tự bật lại không bật lên
	stopWatch(pid)
	if l, ok := readWatchLock(); ok && l.PID == pid && lockAlive(l) {
		clearStopIntent()
		fmt.Println("❌ Không dừng được — mở Task Manager kết thúc ghn-tele.")
		return false
	}
	_ = os.Remove(watchLockPath())
	msg := "⏹ <b>ĐÃ DỪNG THEO DÕI</b>\n🏭 Kho: <code>" + esc(cfg.LocationID) + "</code>\n" +
		"Dừng lúc " + time.Now().Format("02/01 15:04") + " (đã nhập đúng PIN).\nBật lại: mở app → mục 5."
	if err := sendKind(cfg, "caidat", msg); err != nil {
		fmt.Println("⚠️ Không gửi được thông báo Telegram:", err)
	} else {
		fmt.Println("✅ Đã báo vào nhóm Telegram.")
	}
	logf("[stop] Dừng theo dõi PID %d", pid)
	return true
}

// makeStopShortcut: shortcut Desktop, phím tắt Ctrl+Alt+S.
func makeStopShortcut() {
	if runtime.GOOS != "windows" {
		fmt.Println("Chỉ tạo phím tắt được trên Windows.")
		waitEnter()
		return
	}
	vbs := filepath.Join(exeDir, "stop-watch.vbs")
	content := "CreateObject(\"Wscript.Shell\").Run \"\"\"" + exePath() + "\"\" --stop\", 1, False\r\n" // 1 = hiện cửa sổ để nhập PIN
	if err := os.WriteFile(vbs, []byte(content), 0644); err != nil {
		fmt.Println("❌ Không tạo được stop-watch.vbs:", err)
		waitEnter()
		return
	}
	lnk := filepath.Join(os.Getenv("USERPROFILE"), "Desktop", "Dung GHN Tele.lnk")
	ps := fmt.Sprintf(`$s=(New-Object -ComObject WScript.Shell).CreateShortcut('%s');`+
		`$s.TargetPath='wscript.exe';$s.Arguments='"%s"';$s.Hotkey='CTRL+ALT+S';$s.Save()`, lnk, vbs)
	if out, err := exec.Command("powershell", "-NoProfile", "-Command", ps).CombinedOutput(); err != nil {
		fmt.Println("❌ Không tạo được shortcut:", err, string(out))
		waitEnter()
		return
	}
	fmt.Println("✅ Đã tạo shortcut ngoài Desktop: Dung GHN Tele")
	fmt.Println("   Ctrl+Alt+S ở bất kỳ đâu = mở cửa sổ hỏi PIN để dừng (có báo vào nhóm).")
	waitEnter()
}

// ---------------------------------------------------------------- tự chạy khi đăng nhập

func installWatchTask() {
	if runtime.GOOS != "windows" {
		fmt.Println("(không phải Windows) cài tự chạy chỉ dùng được trên Windows")
		waitEnter()
		return
	}
	cfg := loadCfg()
	cfg.AutoStart = boolPtr(true)
	_ = saveCfg(cfg)
	mode := "đăng nhập Windows (ẩn, đọc được Chrome để tự lấy SESSION)"
	out, err := createTasks(exePath(), cfg.autoSessionOn())
	if err != nil && cfg.autoSessionOn() {
		mode = "khởi động máy (SYSTEM, sẽ KHÔNG tự lấy được SESSION)"
		out, err = createTasks(exePath(), false)
	}
	if err != nil {
		fmt.Printf("❌ Lỗi tạo lịch: %v\n%s\n", err, out)
		fmt.Println("Gợi ý: đặt exe vào C:\\GHN-Tele\\ rồi thử lại.")
		waitEnter()
		return
	}
	fmt.Println("✅ Đã cài tự chạy khi " + mode + ".")
	fmt.Println("✅ Tự bật lại: cứ 5 phút kiểm tra, bị tắt ngang thì bật lại và báo vào nhóm.")

	running, _, _ := watchRunning()
	if !running && askYes("Chạy nền NGAY bây giờ? (Y/n)", "Y") {
		if err := startHiddenWatch(); err != nil {
			fmt.Println("❌ Không chạy nền được:", err)
		} else {
			time.Sleep(2 * time.Second)
			if ok, pid, _ := watchRunning(); ok {
				fmt.Printf("✅ Đang chạy nền (PID %d).\n", pid)
			} else {
				fmt.Println("⚠️ Chưa thấy tiến trình — chạy --doctor để xem.")
			}
		}
	}
	waitEnter()
}

// menuAutoStart: mục 6 — cài/cập nhật hoặc gỡ tự chạy (đã qua PIN).
func menuAutoStart() {
	switch ask("1 = cài / cập nhật tự chạy + tự bật lại • 2 = gỡ tự chạy", "1") {
	case "2":
		removeWatchTask()
	default:
		installWatchTask()
	}
}

func removeWatchTask() {
	deleteTasks()
	cfg := loadCfg()
	cfg.AutoStart = boolPtr(false)
	_ = saveCfg(cfg)
	fmt.Println("Đã gỡ tự chạy + tự bật lại. App đang chạy (nếu có) vẫn chạy tới khi dừng.")
	waitEnter()
}
