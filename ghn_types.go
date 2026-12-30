package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Kiểu dữ liệu GHN (chuyến xe, số kiện) và các lần gọi GHN phụ: chuyến đã rời, thông tin xe.

type WillDropOff struct {
	NumOfPkg        int `json:"numOfPkg"`
	NumOfPkgFwd     int `json:"numOfPkgFwd"`
	NumOfPkgBulky   int `json:"numOfPkgBulky"`
	NumOfPkgFragile int `json:"numOfPkgFragile"`
}

type Transport struct {
	PartnerTransportationCode string      `json:"partnerTransportationCode"`
	RouteScheduleName         string      `json:"routeScheduleName"`
	TypeOps                   string      `json:"typeOps"`
	VehiclePlate              string      `json:"vehiclePlate"`
	Capacity                  interface{} `json:"capacity"`
	DriverName                string      `json:"driverName"`
	DriverPhone               string      `json:"driverPhone"`
	ArrivalTime               string      `json:"arrivalTime"`
	ExpectedArrivalTime       string      `json:"expectedArrivalTime"`
	ExpectedDepartureTime     string      `json:"expectedDepartureTime"`
	StopSessionStatus         string      `json:"stopSessionStatus"`
	WillDropOff               WillDropOff `json:"willDropOff"`
	NumberOfRemainingStops    int         `json:"numberOfRemainingStops"`
	IncludeSortGroupCodes     []string    `json:"includeSortGroupCodes"` // "Thuộc các nhóm"
	ExcludeSortGroupCodes     []string    `json:"excludeSortGroupCodes"` // "Ngoại trừ các nhóm"
}

// DepartedTrip: một dòng ở tab "Đã rời kho" (transportation-transporting-list) hoặc "Đã kết thúc" (transportation-completed-list).
type DepartedTrip struct {
	PartnerTransportationCode string   `json:"partnerTransportationCode"`
	Code                      string   `json:"code"`
	ArrivalTime               flexTime `json:"arrivalTime"`
	DepartureTime             flexTime `json:"departureTime"`
	PartnerVehicleNumber      string   `json:"partnerVehicleNumber"`
	PartnerStaffName          string   `json:"partnerStaffName"`
	EndTime                   flexTime `json:"endTime"` // chỉ tab Đã kết thúc
}

// flexTime: GHN có thể trả giờ dạng chuỗi ISO, số mili-giây hoặc null → luôn về chuỗi ISO.
type flexTime string

func (f *flexTime) UnmarshalJSON(b []byte) error {
	var s string
	if json.Unmarshal(b, &s) == nil {
		*f = flexTime(s)
		return nil
	}
	var n float64
	if json.Unmarshal(b, &n) == nil && n > 0 {
		*f = flexTime(time.UnixMilli(int64(n)).Format(time.RFC3339))
		return nil
	}
	*f = ""
	return nil
}

// fetchDeparted: tab "Đã rời kho". Trang web gọi GET kèm locationId/locationType/source
// trên query string (newRequestInside tự gắn). Chỉ gọi khi có chuyến biến mất.
// miss = số dòng GHN còn giữ mà chưa thấy; 0 = đã xem hết, không thấy nghĩa là thật sự không có.
func fetchDeparted(c Config) (out map[string]DepartedTrip, miss int, err error) {
	return fetchTripTab(c, tabDeparted)
}

// fetchEnded: tab "Đã kết thúc". Chỉ gọi khi chuyến biến mất mà tab Đã rời kho cũng không có (2.137.0).
func fetchEnded(c Config) (map[string]DepartedTrip, error) {
	out, _, err := fetchTripTab(c, tabEnded)
	if errors.Is(err, errDepartedNone) {
		return out, nil
	}
	return out, err
}

// tripTab: 1 tab chuyến lấy bằng GET, cùng khuôn trả lời.
type tripTab struct{ name, api, page string }

var (
	tabDeparted = tripTab{"Đã rời kho", "transportation-transporting-list", "transporting"}
	tabEnded    = tripTab{"Đã kết thúc", "transportation-completed-list", "completed"}
)

func fetchTripTab(c Config, tab tripTab) (out map[string]DepartedTrip, miss int, err error) {
	out = map[string]DepartedTrip{}
	const limit, maxRows = 50, 200
	for offset := 0; offset < maxRows; offset += limit {
		q := url.Values{}
		q.Set("getTotal", "true")
		q.Set("offset", strconv.Itoa(offset))
		q.Set("limit", strconv.Itoa(limit))
		q.Set("locationId", c.LocationID)
		q.Set("locationType", "GHN_HUB")
		q.Set("source", "INSIDE_WEB_APP/ktc-van-tai/transport/"+tab.page)
		code, data, err := httpJSON("GET", apiBase+"/tms/v1/"+tab.api+"?"+q.Encode(), map[string]string{
			"Authorization": "Bearer " + c.Session,
			"Origin":        "https://nhanh.ghn.vn",
			"Referer":       "https://nhanh.ghn.vn/ktc-van-tai/transport/" + tab.page,
		}, nil)
		if err != nil {
			return out, 0, err
		}
		var r struct {
			Status  string         `json:"status"`
			Message string         `json:"message"`
			Total   int            `json:"total"`
			Data    []DepartedTrip `json:"data"`
		}
		if err := json.Unmarshal(data, &r); err != nil {
			return out, 0, fmt.Errorf("%s: phản hồi lạ (http %d)", tab.name, code)
		}
		if r.Status == "NOT_FOUND" { // GHN trả vậy khi không còn dòng nào
			if offset > 0 {
				return out, 0, nil
			}
			return out, 0, errDepartedNone
		}
		if r.Status != "OK" {
			return out, 0, fmt.Errorf("%s: %s %s (http %d)", tab.name, r.Status, r.Message, code)
		}
		for _, t := range r.Data {
			if t.PartnerTransportationCode == "" {
				continue
			}
			// cùng mã có thể có nhiều lượt (đi / về) → giữ lượt rời kho muộn nhất
			if old, ok := out[t.PartnerTransportationCode]; ok && !laterDeparture(t, old) {
				continue
			}
			out[t.PartnerTransportationCode] = t
		}
		if got := offset + len(r.Data); r.Total > 0 && got >= r.Total || len(r.Data) < limit {
			return out, max(r.Total-got, 0), nil
		}
	}
	if covers(out, time.Now().Add(-departedBack)) {
		return out, 0, nil
	}
	return out, 1, nil
}

// errDepartedNone: GHN nói mục «Đã rời kho» không có gì. Không phải lỗi, nhưng cũng chưa đủ để quả quyết xe bị huỷ.
var errDepartedNone = errors.New("GHN báo mục này không có xe nào")

// departedBack: danh sách đã lùi tới ngần này giờ trước thì đủ cho các xe đang theo dõi, khỏi lấy hết.
const departedBack = 12 * time.Hour

func covers(m map[string]DepartedTrip, from time.Time) bool {
	for _, t := range m {
		if at, ok := parseISO(string(t.lastTime())); ok && at.Before(from) {
			return true
		}
	}
	return false
}

// lastTime: mốc muộn nhất GHN ghi cho lượt này.
func (t DepartedTrip) lastTime() flexTime {
	if t.EndTime != "" {
		return t.EndTime
	}
	return t.DepartureTime
}

func laterDeparture(a, b DepartedTrip) bool {
	ta, okA := parseISO(string(a.lastTime()))
	tb, okB := parseISO(string(b.lastTime()))
	if !okA || !okB {
		return okA
	}
	return ta.After(tb)
}

// fetchVehicleMap: vị trí xe hiện tại (API nút bản đồ ở tab Sắp đến) → link Google Maps.
// Lỗi / không có toạ độ → "".
func fetchVehicleMap(c Config, plate string) string {
	if blank(plate) {
		return ""
	}
	code, data, err := httpJSON("POST", apiBase+"/tms/v1/transportation/get-vehicle-location", map[string]string{
		"Authorization": "Bearer " + c.Session,
		"Origin":        "https://nhanh.ghn.vn",
		"Referer":       "https://nhanh.ghn.vn/ktc-van-tai/transport/initialization",
	}, map[string]string{"vehiclePlate": strings.TrimSpace(plate)})
	if err != nil || code != 200 {
		return ""
	}
	var r struct {
		Status string `json:"status"`
		Data   []struct {
			Latitude  float64 `json:"latitude"`
			Longitude float64 `json:"longitude"`
		} `json:"data"`
	}
	if json.Unmarshal(data, &r) != nil || r.Status != "OK" || len(r.Data) == 0 {
		return ""
	}
	la, lo := r.Data[0].Latitude, r.Data[0].Longitude
	if la == 0 && lo == 0 {
		return ""
	}
	return fmt.Sprintf("https://maps.google.com/?q=%.6f,%.6f", la, lo)
}

type ArrivedData struct {
	TotalWillDropOff WillDropOff `json:"totalWillDropOff"`
	List             []Transport `json:"list"`
}

type ArrivedResp struct {
	Status  string        `json:"status"`
	Message string        `json:"message"`
	Total   int           `json:"total"`
	Data    []ArrivedData `json:"data"`
	More    bool          `json:"-"` // chạm trần maxFetch, còn dòng chưa lấy
}

func (r *ArrivedResp) list() []Transport {
	if r == nil || len(r.Data) == 0 {
		return nil
	}
	return r.Data[0].List
}
