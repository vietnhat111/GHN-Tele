package main

// 📚 Sổ xe nhiều ngày (xelog.json, giữ 90 ngày): khi sang ngày mới, sổ xe của ngày cũ (xehomnay.json) được cất vào đây
// (bản gọn: mã, tuyến, tài xế, SĐT, biển số, giờ, số kiện) → trả lời được "hôm qua ai lái xe MT", "hôm kia xe QB mấy giờ tới".
// Lõi thuần: toRec/fromRec, pastXeNatural.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	xeLogKeep   = histKeepDays
	pastListMax = 8 // hỏi ngày cũ mà nhiều xe → kể tối đa bấy nhiêu
)

// xeRec: 1 xe trong sổ nhiều ngày (khoá ngắn cho nhẹ file).
type xeRec struct {
	Code   string      `json:"c"`
	Route  string      `json:"r,omitempty"`
	Driver string      `json:"d,omitempty"`
	Phone  string      `json:"p,omitempty"`
	Plate  string      `json:"b,omitempty"`
	Cap    interface{} `json:"t,omitempty"`
	ETA    string      `json:"e,omitempty"`
	Arr    string      `json:"a,omitempty"`
	Pkg    WillDropOff `json:"k"`
}

func toRec(it Transport) xeRec {
	return xeRec{Code: it.PartnerTransportationCode, Route: it.RouteScheduleName, Driver: it.DriverName, Phone: it.DriverPhone,
		Plate: it.VehiclePlate, Cap: it.Capacity, ETA: it.ExpectedArrivalTime, Arr: it.ArrivalTime, Pkg: it.WillDropOff}
}

func fromRec(r xeRec) Transport {
	return Transport{PartnerTransportationCode: r.Code, RouteScheduleName: r.Route, DriverName: r.Driver, DriverPhone: r.Phone,
		VehiclePlate: r.Plate, Capacity: r.Cap, ExpectedArrivalTime: r.ETA, ArrivalTime: r.Arr, WillDropOff: r.Pkg}
}

var xeLogMu sync.Mutex

func xeLogPath() string { return filepath.Join(exeDir, "xelog.json") }

func loadXeLogLocked() map[string][]xeRec {
	h := map[string][]xeRec{}
	if b, err := os.ReadFile(xeLogPath()); err == nil {
		_ = json.Unmarshal(b, &h)
	}
	return h
}

// archiveDay: cất sổ xe của 1 ngày đã qua.
func archiveDay(day string, xe map[string]Transport) {
	if day == "" || len(xe) == 0 {
		return
	}
	recs := make([]xeRec, 0, len(xe))
	for _, it := range xe {
		recs = append(recs, toRec(it))
	}
	sort.Slice(recs, func(i, j int) bool { return recs[i].ETA+recs[i].Code < recs[j].ETA+recs[j].Code })
	xeLogMu.Lock()
	defer xeLogMu.Unlock()
	h := loadXeLogLocked()
	h[day] = recs
	if len(h) > xeLogKeep {
		var keys []string
		for k := range h {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys[:len(keys)-xeLogKeep] {
			delete(h, k)
		}
	}
	if b, err := json.Marshal(h); err == nil {
		_ = writeFileAtomic(xeLogPath(), b)
	}
}

// pastXeList: các xe của 1 ngày đã qua (theo giờ dự kiến). Ngày đó chưa kịp cất (app chưa quét lần nào từ hôm đó) → đọc sổ trong ngày.
func pastXeList(day time.Time) []Transport {
	key := dayKey(day)
	xeLogMu.Lock()
	recs := loadXeLogLocked()[key]
	xeLogMu.Unlock()
	var out []Transport
	for _, r := range recs {
		out = append(out, fromRec(r))
	}
	if len(out) == 0 {
		dayLogMu.Lock()
		var f dayLogFile
		if b, err := os.ReadFile(dayLogPath()); err == nil && json.Unmarshal(b, &f) == nil && f.Day == key {
			for _, it := range f.Xe {
				out = append(out, it)
			}
		}
		dayLogMu.Unlock()
		sort.Slice(out, func(i, j int) bool {
			return out[i].ExpectedArrivalTime+out[i].PartnerTransportationCode < out[j].ExpectedArrivalTime+out[j].PartnerTransportationCode
		})
	}
	return out
}

// pastWhen: "vào kho lúc 19:42 (dự kiến 19:30)" / "dự kiến 19:30, em không ghi được giờ vào kho".
func pastWhen(it Transport, long bool) string {
	switch {
	case !blank(it.ArrivalTime) && long && !blank(it.ExpectedArrivalTime):
		return "vào kho lúc " + fmtTimeShort(it.ArrivalTime) + " (dự kiến " + fmtTimeShort(it.ExpectedArrivalTime) + ")"
	case !blank(it.ArrivalTime):
		return "vào kho lúc " + fmtTimeShort(it.ArrivalTime)
	case long:
		return "dự kiến " + fmtTimeShort(it.ExpectedArrivalTime) + ", em không ghi được giờ vào kho"
	}
	return "dự kiến " + fmtTimeShort(it.ExpectedArrivalTime)
}

// pastXeNatural: câu trả lời về xe của ngày đã qua. when = "hôm qua (06/12)".
func pastXeNatural(a xeAsk, sel xeSel, when string, phoneOK bool) string {
	list := sel.List
	group := ""
	if sel.Label != "" {
		group = " " + lowerFirst(esc(sel.Label))
	}
	if len(list) == 0 {
		return "Dạ, " + when + group + " em không ghi nhận xe nào khớp."
	}
	showPhone := (a.Driver || a.Phone) && phoneOK
	if len(list) == 1 && sel.Label == "" {
		it := list[0]
		l := []string{"Dạ, " + when + " xe " + xeName(it) + " " + pastWhen(it, true) + "."}
		if a.Pkg {
			if totalPkg(it.WillDropOff) == 0 {
				l = append(l, "Xe không có kiện nào.")
			} else {
				l = append(l, "Xe chở "+pkgVi(it.WillDropOff, true)+".")
			}
		}
		if a.Driver || a.Phone {
			l = append(l, upperFirst(driverVi(it, showPhone, a.Phone))+".")
		}
		if a.Plate {
			if blank(it.VehiclePlate) {
				l = append(l, "Xe không ghi biển số.")
			} else {
				l = append(l, "Biển số "+xePlateText(it)+".")
			}
		}
		return strings.Join(l, " ")
	}
	var b strings.Builder
	b.WriteString(fmt.Sprintf("Dạ, %s%s có <b>%d</b> xe", when, group, len(list)))
	if a.Pkg {
		w := sumPkg(list)
		b.WriteString(fmt.Sprintf(", tổng <b>%d</b> kiện", totalPkg(w)))
		if w.NumOfPkgBulky > 0 {
			b.WriteString(fmt.Sprintf(" (%d cồng kềnh)", w.NumOfPkgBulky))
		}
	}
	b.WriteString(":\n")
	for i, it := range list {
		if i >= pastListMax {
			b.WriteString(fmt.Sprintf("… còn %d xe nữa\n", len(list)-i))
			break
		}
		p := []string{pastWhen(it, a.Time)}
		if a.Pkg {
			p = append(p, pkgVi(it.WillDropOff, false))
		}
		if a.Driver || a.Phone {
			p = append(p, driverVi(it, showPhone, a.Phone))
		}
		if a.Plate {
			p = append(p, "biển số "+xePlateText(it))
		}
		b.WriteString("• " + xeName(it) + ": " + strings.Join(p, "; ") + "\n")
	}
	return strings.TrimRight(b.String(), "\n")
}
