package main

import (
	"strings"
	"testing"
	"time"

	"ghn-tele/inproto"
)

// Máy in chưa báo xong thì vẫn in tiếp cả danh sách, chỉ báo số tem cần nhìn lại giấy. Máy in báo lỗi thì mới dừng.
func TestListKeepsGoingWhenPrinterSilent(t *testing.T) {
	for name, trouble := range map[string]bool{"im lặng": false, "hết giấy": true} {
		t.Run(name, func(t *testing.T) {
			r := newListRig(t)
			old := stationCall
			stationCall = func(a string, k inproto.Key, q inproto.Request, w time.Duration) (inproto.Reply, error) {
				p, err := old(a, k, q, w)
				if q.Op == inproto.OpPrint && trouble && q.Label == "GRLT0003" {
					return inproto.Reply{Msg: "máy in hết giấy"}, nil
				}
				p.Queued = q.Op == inproto.OpPrint
				return p, err
			}
			res := listRun(r.cfg, "Nam", codesN(6), func(int, string) {}, func(int) string { return "" })
			if trouble {
				if !res.Halt || len(res.Rest) != 3 || !strings.Contains(res.Why, "hết giấy") {
					t.Errorf("%+v", res)
				}
			} else if res.Halt || res.Queued != 6 || !strings.Contains(listDoneText(res, "Nam"), "6 tem máy in chưa báo xong") {
				t.Errorf("%+v", res)
			}
		})
	}
}
