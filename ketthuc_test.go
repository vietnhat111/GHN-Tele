package main

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestSplitEnded(t *testing.T) {
	now := time.Now()
	iso := func(d time.Duration) flexTime { return flexTime(now.Add(d).Format(time.RFC3339)) }
	for name, c := range map[string]struct {
		end   flexTime
		visit time.Duration
		want  bool
	}{
		"vừa kết thúc":           {iso(-10 * time.Minute), 0, true},
		"lượt hôm qua":           {iso(-20 * time.Hour), 0, false},
		"trước lần ghé gần nhất": {iso(-3 * time.Hour), -time.Hour, false},
		"sau lần ghé trước":      {iso(-time.Hour), -5 * time.Hour, true},
		"GHN không ghi giờ":      {"", 0, false},
	} {
		seen := newSeen()
		if c.visit != 0 {
			seen.Visit["A"] = now.Add(c.visit).UnixMilli()
		}
		d := scanDiff{Gone: []Transport{{PartnerTransportationCode: "A"}, {PartnerTransportationCode: "B"}}, Unsure: true}
		splitEnded(seen, &d, map[string]DepartedTrip{"A": {EndTime: c.end}}, now)
		if (len(d.Ended) == 1) != c.want || len(d.Gone)+len(d.Ended) != 2 || !d.Unsure {
			t.Errorf("%s: %+v", name, d)
		}
	}
	d := scanDiff{Gone: []Transport{{PartnerTransportationCode: "A"}}, Unsure: true}
	splitEnded(newSeen(), &d, map[string]DepartedTrip{"A": {EndTime: iso(0)}}, now)
	if d.Unsure || len(d.Gone) != 0 {
		t.Error("đã rõ hết thì không còn «chưa chắc»")
	}
}

// Xe biến mất: kết thúc rồi thì báo 🏁, không ghi «bị huỷ»; tab lỗi thì phải nói chưa chắc.
func TestVanishedTripEnded(t *testing.T) {
	defer botTestDir(t)()
	now := time.Now()
	eta := time.Date(now.Year(), now.Month(), now.Day(), 23, 0, 0, 0, time.Local)
	for _, broken := range []bool{false, true} {
		up, calls, query := []Transport{tripAt("XONG", eta), tripAt("HUY", eta)}, 0, ""
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case strings.HasSuffix(r.URL.Path, "/transportation-completed-list"):
				calls++
				query = r.Method + " " + r.URL.RawQuery
				if broken {
					w.WriteHeader(403)
					_, _ = w.Write([]byte(`{"status":"FORBIDDEN","message":"x"}`))
					return
				}
				_, _ = w.Write([]byte(`{"status":"OK","total":1,"data":[{"partnerTransportationCode":"XONG","departureTime":"2026-01-01T00:00:00Z","endTime":"` + now.UTC().Format(time.RFC3339) + `"}]}`))
			case strings.Contains(r.URL.Path, "transporting-list"):
				_, _ = w.Write([]byte(`{"status":"OK","total":0,"data":[]}`))
			case strings.Contains(r.URL.Path, "upcoming"):
				_ = json.NewEncoder(w).Encode(ArrivedResp{Status: "OK", Data: []ArrivedData{{List: up}}})
			default:
				_ = json.NewEncoder(w).Encode(ArrivedResp{Status: "OK", Data: []ArrivedData{{}}})
			}
		}))
		old := apiBase
		apiBase = srv.URL
		arrState, upState, depState = tabState{}, tabState{}, tabState{}
		exp := `{"expired":"` + now.Add(48*time.Hour).Format(time.RFC3339) + `"}`
		cfg := Config{Session: "h." + base64.RawURLEncoding.EncodeToString([]byte(exp)) + ".s", LocationID: "1", TelegramToken: "t", TelegramChat: "-1", AutoSession: boolPtr(false), Shifts: "off"}
		seen := newSeen()
		alertsClear()
		pollLive(&cfg, seen, true)
		up = nil
		pollLive(&cfg, seen, false)
		if calls != 0 {
			t.Error("chưa có xe biến mất thì không gọi thêm")
		}
		_, _, msgs, _ := pollLive(&cfg, seen, false)
		all := strings.Join(texts(msgs), "\n---\n")
		if calls != 1 || !strings.Contains(query, "GET ") || !strings.Contains(query, "locationId=1") || !strings.Contains(query, "transport%2Fcompleted") {
			t.Errorf("gọi sai: %d %s", calls, query)
		}
		if !broken && (len(msgs) != 2 || !strings.Contains(all, "GHN ĐÃ KẾT THÚC CHUYẾN") || strings.Contains(msgs[0].Text, "XONG") || !strings.Contains(msgs[0].Text, "HUY") || !msgs[1].Quiet) {
			t.Errorf("%d tin:\n%s", len(msgs), all)
		}
		if broken && (len(msgs) != 1 || !strings.Contains(all, "chưa chắc") || strings.Contains(all, "🏁")) {
			t.Errorf("tab lỗi: %s", all)
		}
		apiBase = old
		srv.Close()
	}
}
