package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

// ------------------------------------------------------------------ GHN API

func fetchTransports(c Config, kind string) (*ArrivedResp, error) {
	if c.LocationID == "" {
		return nil, errors.New("chưa có mã kho (locationId)")
	}
	path := "/tms/v1/transportation/get-arrived-transports"
	referer := "https://nhanh.ghn.vn/ktc-van-tai/transport/arrival"
	source := "INSIDE_WEB_APP/ktc-van-tai/transport/arrival"
	extra := map[string]interface{}{}
	if kind == "upcoming" {
		path = "/tms/v1/transportation/get-upcoming-transports"
		referer = "https://nhanh.ghn.vn/ktc-van-tai/transport/initialization"
		source = "INSIDE_WEB_APP/ktc-van-tai/transport/initialization"
		now := time.Now()
		start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
		end := time.Date(now.Year(), now.Month(), now.Day(), 23, 59, 59, 0, now.Location())
		extra["startTime"] = start.Format(time.RFC3339)
		extra["endTime"] = end.Format(time.RFC3339)
	}

	limit := c.Limit
	if limit <= 0 {
		limit = 50
	}
	var out *ArrivedResp
	offset := 0
	for {
		body := map[string]interface{}{
			"offset":                    offset,
			"limit":                     limit,
			"partnerTransportationCode": "",
			"vehiclePlate":              "",
			"locationId":                c.LocationID,
			"locationType":              "GHN_HUB",
			"source":                    source,
		}
		if kind == "arrived" {
			body["stopSessionStatus"] = ""
		}
		for k, v := range extra {
			body[k] = v
		}
		code, data, err := httpJSON("POST", apiBase+path, map[string]string{
			"Authorization": "Bearer " + c.Session,
			"Origin":        "https://nhanh.ghn.vn",
			"Referer":       referer,
		}, body)
		if err != nil {
			return nil, err
		}
		var resp ArrivedResp
		if err := json.Unmarshal(data, &resp); err != nil {
			return nil, fmt.Errorf("phản hồi không phải JSON (http %d): %s", code, truncate(string(data), 200))
		}
		if resp.Status != "OK" {
			return nil, fmt.Errorf("%s (http %d)", resp.Message, code)
		}
		if out == nil {
			out = &resp
		} else {
			out.Total = resp.Total
			if len(out.Data) == 0 && len(resp.Data) > 0 {
				out.Data = resp.Data
			} else if len(resp.Data) > 0 {
				out.Data[0].List = append(out.Data[0].List, resp.Data[0].List...)
				if out.Data[0].TotalWillDropOff == (WillDropOff{}) {
					out.Data[0].TotalWillDropOff = resp.Data[0].TotalWillDropOff
				}
			}
		}
		got := len(resp.list())
		if done := got < limit || (resp.Total > 0 && offset+got >= resp.Total); done || offset+got >= maxFetch {
			out.More = !done
			break
		}
		offset += limit
	}
	if out != nil && len(out.Data) > 0 {
		fillRoutes(out.Data[0].List)
	}
	return out, nil
}

// Tuyến của chuyến: GHN đôi khi trả tuyến trống ở danh sách "đã đến" dù danh sách "sắp đến" có
// → nhớ tuyến theo mã chuyến, điền lại khi thiếu.
var (
	routeMu   sync.Mutex
	routeMemo = map[string]string{}
)

func fillRoutes(list []Transport) {
	routeMu.Lock()
	defer routeMu.Unlock()
	if len(routeMemo) > 3000 {
		routeMemo = map[string]string{}
	}
	for i := range list {
		code := list[i].PartnerTransportationCode
		if code == "" {
			continue
		}
		if r := strings.TrimSpace(list[i].RouteScheduleName); r != "" && !blank(r) {
			routeMemo[code] = r
		} else if r, ok := routeMemo[code]; ok {
			list[i].RouteScheduleName = r
		}
	}
}

func fetchArrived(c Config) (*ArrivedResp, error) {
	return fetchTransports(c, "arrived")
}

func fetchUpcoming(c Config) (*ArrivedResp, error) {
	return fetchTransports(c, "upcoming")
}

func statusVi(s string) string {
	switch s {
	case "ARRIVED":
		return "Chưa bàn giao"
	case "TRANSFERRED":
		return "Đã bàn giao"
	case "TRANSFERRING":
		return "Đang bàn giao"
	}
	if s == "" {
		return "-"
	}
	return s
}

func typeOpsVi(s string) string {
	switch s {
	case "pickup":
		return "Lấy"
	case "delivery":
		return "Giao"
	case "delivery_and_pickup":
		return "Giao và Lấy"
	case "sorting":
		return "Phân loại"
	}
	if s == "" {
		return "-"
	}
	return s
}

func parseISO(iso string) (time.Time, bool) {
	iso = strings.TrimSpace(iso)
	if iso == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
		if t, err := time.Parse(layout, iso); err == nil {
			return t, true
		}
	}
	// không ghi múi giờ → giờ máy kho (GHN hiển thị giờ Việt Nam), không phải UTC
	for _, layout := range []string{"2006-01-02T15:04:05", "2006-01-02 15:04:05"} {
		if t, err := time.ParseInLocation(layout, iso, time.Local); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

func fmtTime(iso string) string {
	t, ok := parseISO(iso)
	if !ok {
		if strings.TrimSpace(iso) == "" {
			return "-"
		}
		return iso
	}
	return dayClock(t.Local(), time.Now())
}

// clockShort: hôm nay → "17:19" (bỏ chữ "hôm nay" cho gọn); ngày khác → như fmtTime ("20:05 hôm qua").
func clockShort(iso string) string { return clockShortAt(iso, time.Now()) }

// clockShortAt: như clockShort, tính "hôm nay / hôm qua" theo mốc now cho trước.
func clockShortAt(iso string, now time.Time) string {
	t, ok := parseISO(iso)
	if !ok {
		return fmtTime(iso)
	}
	return strings.TrimSuffix(dayClock(t.Local(), now), " hôm nay")
}

// dayClock: "17:19 hôm nay" · "20:05 hôm qua" · "06:25 ngày mai" · "17:19 ngày 25/11" — đọc nhanh hơn ngày/tháng/năm.
func dayClock(t, now time.Time) string {
	y1, m1, d1 := t.Date()
	day := time.Date(y1, m1, d1, 0, 0, 0, 0, time.Local)
	y2, m2, d2 := now.Date()
	today := time.Date(y2, m2, d2, 0, 0, 0, 0, time.Local)
	switch int(day.Sub(today).Hours() / 24) {
	case 0:
		return t.Format("15:04") + " hôm nay"
	case -1:
		return t.Format("15:04") + " hôm qua"
	case 1:
		return t.Format("15:04") + " ngày mai"
	}
	return t.Format("15:04") + " ngày " + t.Format("02/01")
}

func fmtTimeShort(iso string) string {
	t, ok := parseISO(iso)
	if !ok {
		if strings.TrimSpace(iso) == "" {
			return "-"
		}
		return iso
	}
	return t.Local().Format("15:04")
}

func lateText(item Transport) string {
	a, ok1 := parseISO(item.ArrivalTime)
	e, ok2 := parseISO(item.ExpectedArrivalTime)
	if !ok1 || !ok2 {
		return ""
	}
	diff := int(a.Sub(e).Minutes())
	if diff == 0 {
		return "Đến đúng giờ"
	}
	abs := diff
	if abs < 0 {
		abs = -abs
	}
	h := abs / 60
	m := abs % 60
	unit := fmt.Sprintf("%d phút", m)
	if h > 0 {
		if m > 0 {
			unit = fmt.Sprintf("%d giờ %d phút", h, m)
		} else {
			unit = fmt.Sprintf("%d giờ", h)
		}
	}
	if diff > 0 {
		return "Đến trễ " + unit
	}
	return "Đến sớm " + unit
}

func totalPkg(w WillDropOff) int {
	return w.NumOfPkg + w.NumOfPkgBulky + w.NumOfPkgFwd
}

func capStr(v interface{}) string {
	switch x := v.(type) {
	case nil:
		return ""
	case float64:
		if x == float64(int64(x)) {
			return fmt.Sprintf("%d", int64(x))
		}
		return fmt.Sprintf("%g", x)
	case string:
		return x
	default:
		b, _ := json.Marshal(v)
		return string(b)
	}
}
