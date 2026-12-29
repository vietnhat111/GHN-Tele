package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// Các lỗi trong nhật ký ngày 29/12/2026.

func TestDepartedEmptyIsNotError(t *testing.T) {
	body := `{"status":"NOT_FOUND","message":"Not found."}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(404)
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()
	old := apiBase
	apiBase = srv.URL
	defer func() { apiBase = old }()
	if _, _, err := fetchDeparted(Config{}); !errors.Is(err, errDepartedNone) {
		t.Error(err)
	}
	body = `{"status":"ERROR","message":"x"}`
	if _, _, err := fetchDeparted(Config{}); err == nil || errors.Is(err, errDepartedNone) {
		t.Error("lỗi thật vẫn là lỗi:", err)
	}

	now := time.Now()
	it := Transport{PartnerTransportationCode: "A", ExpectedArrivalTime: now.Add(time.Hour).Format(time.RFC3339)}
	for look, want := range map[departedLook][2]bool{departedFull: {true, false}, departedNone: {true, true}, departedFail: {false, false}} {
		seen, d := newSeen(), scanDiff{}
		seen.Missing["A"] = vanishAfter
		checkGone(seen, &d, []Transport{it}, nil, look, now)
		if (len(d.Gone) == 1) != want[0] || d.Unsure != want[1] {
			t.Errorf("%d: %+v", look, d)
		}
	}
}

func TestOldReleaseFormatIgnored(t *testing.T) {
	body := `{"release":"eyJ2ZXJzaW9uIjoiMi4xOS4yIn0=","signature":"abc="}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(body)) }))
	defer srv.Close()
	old := updateBaseURL
	updateBaseURL = srv.URL
	defer func() { updateBaseURL = old }()
	if _, err := fetchManifest(Config{}); !errors.Is(err, errNoRelease) {
		t.Error("khuôn cũ:", err)
	}
	body = `{"version":"99.0.0","url":"https://x/y.exe","size":5,"sha256":"00","sig":"abc="}`
	if _, err := fetchManifest(Config{}); err == nil || errors.Is(err, errNoRelease) {
		t.Error("bản mới hơn mà chữ ký sai vẫn phải báo lỗi:", err)
	}
	body = `{"version":"99.0.0"}`
	if _, err := fetchManifest(Config{}); err == nil || errors.Is(err, errNoRelease) {
		t.Error("bản mới hơn mà thiếu chữ ký cũng phải báo lỗi:", err)
	}
}

func TestGuardWithoutAdmin(t *testing.T) {
	denied := errors.New("exit status 1")
	for name, c := range map[string]struct {
		xml     string
		err     error
		created bool
	}{
		"đã có, chạy tốt":  {`<Task><Settings><Enabled>true</Enabled></Settings><Arguments>--ensure</Arguments></Task>`, nil, false},
		"đã có, đang tắt":  {`<Enabled>false</Enabled><Arguments>--ensure</Arguments>`, nil, true},
		"không được xem":   {"ERROR: Access is denied.", denied, true},
		"tác vụ việc khác": {`<Arguments>x</Arguments>`, nil, true},
	} {
		made := ""
		how, _, err := guardWithoutAdmin(func(a ...string) (string, error) {
			if a[0] == "/Query" {
				return c.xml, c.err
			}
			made = strings.Join(a, " ")
			return "", nil
		})
		if err != nil || how == "" || (made != "") != c.created || c.created && !strings.Contains(made, taskGuardUser) {
			t.Errorf("%s: %q %q %v", name, how, made, err)
		}
	}
	if _, out, err := guardWithoutAdmin(func(...string) (string, error) { return "ERROR: Access is denied.", denied }); err == nil || !accessDenied(out) {
		t.Error("vẫn bị cấm thì phải báo lỗi")
	}
}

// Token GHN đã từ chối thì không gọi lại; đăng nhập lại có token mới thì thử ngay.
func TestTrackDeadTokens(t *testing.T) {
	defer botTestDir(t)()
	oldC, oldB := trackCall, trackBrowserTokens
	defer func() { trackCall, trackBrowserTokens = oldC, oldB; trackAutoLast.Store(0); trackDead.reset() }()
	const dead, fresh = "00000000-0000-4000-8000-00000000dead", "00000000-0000-4000-8000-0000000fresh"
	var used []string
	trackCall = func(tok, code string) (trackResult, error) {
		used = append(used, tok)
		if tok == fresh {
			return trackResult{Emp: 3000001}, nil
		}
		return trackResult{}, errTrackAuth
	}
	list := []string{dead}
	trackBrowserTokens = func(Config) []string { return list }
	for i := 0; i < 3; i++ {
		trackAutoLast.Store(0)
		if _, err := trackFetch(Config{}, "X"); !errors.Is(err, errTrackRejected) {
			t.Error(err)
		}
	}
	if len(used) != 1 {
		t.Errorf("token chết chỉ gọi 1 lần: %v", used)
	}
	trackAutoLast.Store(0)
	list = []string{dead, fresh}
	if r, err := trackFetch(Config{}, "X"); err != nil || r.Emp != 3000001 || len(used) != 2 {
		t.Errorf("token mới phải được thử: %v %v", used, err)
	}
}
