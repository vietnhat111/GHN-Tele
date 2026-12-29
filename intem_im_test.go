package main

import (
	"strings"
	"testing"
	"time"

	"ghn-tele/inproto"
)

// Máy in không báo xong 2 tem liền: dừng danh sách, giữ phần còn lại. Lẻ tẻ 1 tem, hoặc đúng tem cuối, thì không dừng.
func TestListStopsWhenPrinterSilent(t *testing.T) {
	for name, c := range map[string]struct {
		silent string // mã không báo xong
		n      int
		rest   int
	}{
		"2 tem liền":    {"GRLT0001 GRLT0002", 6, 3},
		"cách quãng":    {"GRLT0001 GRLT0003", 6, 0},
		"2 tem cuối":    {"GRLT0002 GRLT0003", 4, 0},
		"không tem nào": {"", 4, 0},
	} {
		t.Run(name, func(t *testing.T) {
			r := newListRig(t)
			old := stationCall
			stationCall = func(a string, k inproto.Key, q inproto.Request, w time.Duration) (inproto.Reply, error) {
				p, err := old(a, k, q, w)
				p.Queued = q.Op == inproto.OpPrint && c.silent != "" && strings.Contains(c.silent, q.Label)
				return p, err
			}
			res := listRun(r.cfg, "Nam", codesN(c.n), func(int, string) {}, func(int) string { return "" })
			if len(res.Rest) != c.rest || res.Halt != (c.rest > 0) || res.Done+res.Queued != c.n-c.rest {
				t.Errorf("%+v", res)
			}
			if c.rest > 0 && (res.Rest[0] != "GRLT0003" || !strings.Contains(res.Why, "không báo xong")) {
				t.Errorf("%+v", res)
			}
		})
	}
}
