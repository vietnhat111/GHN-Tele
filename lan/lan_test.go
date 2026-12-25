package lan

import (
	"net"
	"strings"
	"testing"
)

func TestTargetsFind(t *testing.T) {
	ts := Targets([]net.IP{net.ParseIP("10.0.0.1"), net.ParseIP("10.0.0.9"), net.ParseIP("8.8.8.8")})
	if len(ts) != 254 {
		t.Fatal(len(ts))
	}
	got := Find(ts, func(h string) bool { return h == "10.0.0.7" || h == "10.0.0.3" })
	if strings.Join(got, ",") != "10.0.0.3,10.0.0.7" {
		t.Error(got)
	}
}
