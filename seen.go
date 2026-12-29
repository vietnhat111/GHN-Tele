package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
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

	Told     map[string]string   `json:"told,omitempty"`     // mã chuyến → số kiện đã BÁO gần nhất (mốc tính "tăng mạnh")
	Said     map[string]int64    `json:"said,omitempty"`     // mã chuyến → lúc đã báo 🟠 xe đến kho (chặn báo trùng)
	HeldNew  map[string]int64    `json:"heldNew,omitempty"`  // xe mới thuộc ca sau — chờ tin đầu ca nhắc
	HeldGone map[string]heldGone `json:"heldGone,omitempty"` // chuyến biến mất thuộc ca sau — chờ tin đầu ca nhắc

	Off offSaid `json:"off"` // đã báo ca 2 off hôm nay (shiftoff.go)

	Out []outboxItem `json:"out,omitempty"` // tin phát sinh cùng trạng thái này, chưa chắc đã vào hàng đợi (commitMsgs)

	JustDone []doneHit `json:"-"` // xe vừa bàn giao xong ở lần quét này (chỉ trong RAM)

	// số liệu cho 📊 tổng kết — cộng dồn trong khung giờ, xoá khi đã gửi
	Day DayStats `json:"day"`
}

type DayStats struct {
	Pending bool              `json:"pending"`          // đã quét trong khung, chưa gửi tổng kết
	From    int64             `json:"from"`             // lần quét đầu của phiên (ms)
	Arrived map[string]int    `json:"arrived"`          // mã chuyến vào kho → số kiện
	Late    int               `json:"late"`             // số chuyến đã báo trễ
	Done    map[string]int    `json:"done"`             // mã chuyến → phút bàn giao (-1 = không rõ)
	Stuck   int               `json:"stuck"`            // số xe đã báo kẹt bàn giao
	LastUp  int               `json:"lastUp"`           // số xe ở Sắp đến lần quét cuối
	LateNow int               `json:"lateNow"`          // trong đó đang trễ
	Bulky   map[string]int    `json:"bulky,omitempty"`  // mã chuyến → số kiện cồng kềnh
	Routes  map[string]string `json:"routes,omitempty"` // mã chuyến → tuyến
	At      map[string]int64  `json:"at,omitempty"`     // mã chuyến → lúc vào kho (ms) — chia theo ca trong tổng kết
	LateBy  map[string]int    `json:"lateBy,omitempty"` // tuyến → số lần báo trễ
}

// noteLate: ghi 1 xe bị báo trễ (theo tuyến) cho 📊 tổng kết ngày / tuần.
func (d *DayStats) noteLate(it Transport) {
	d.Late++
	if d.LateBy == nil {
		d.LateBy = map[string]int{}
	}
	d.LateBy[routeName(it)]++
}

// noteArrived: ghi xe vào kho cho 📊 tổng kết.
func (d *DayStats) noteArrived(it Transport) {
	if d.Arrived == nil {
		d.Arrived = map[string]int{}
	}
	if d.Bulky == nil {
		d.Bulky = map[string]int{}
	}
	code := it.PartnerTransportationCode
	d.Arrived[code] = totalPkg(it.WillDropOff)
	if d.At == nil {
		d.At = map[string]int64{}
	}
	if _, had := d.At[code]; !had {
		at := time.Now()
		if t, ok := parseISO(it.ArrivalTime); ok {
			at = t
		}
		d.At[code] = at.UnixMilli()
	}
	if b := it.WillDropOff.NumOfPkgBulky; b > 0 {
		d.Bulky[code] = b
	}
	if !blank(it.RouteScheduleName) {
		if d.Routes == nil {
			d.Routes = map[string]string{}
		}
		d.Routes[code] = it.RouteScheduleName
	}
}

func newSeen() *SeenStore {
	return &SeenStore{Arrived: map[string]int64{}, Sig: map[string]string{}, SigAt: map[string]int64{},
		Late: map[string]int64{}, Last: map[string]Transport{}, Missing: map[string]int{},
		InKho: map[string]inKho{}, Gone: map[string]int64{}, Visit: map[string]int64{}, Day: newDay()}
}

func newDay() DayStats {
	return DayStats{Arrived: map[string]int{}, Done: map[string]int{}, Bulky: map[string]int{}}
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
	if s.Told == nil {
		s.Told = map[string]string{}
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
