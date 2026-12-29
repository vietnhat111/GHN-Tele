package main

import (
	"strings"
	"testing"
	"time"
)

// Số tờ trong tin in xong: 1 tờ thì không ghi, 1 đơn nhiều tờ ghi cùng dòng, danh sách gom một dòng.
func TestDoneSheets(t *testing.T) {
	shot := func(code string, n int) temShot { return temShot{code: code, more: make([][]byte, n-1)} }
	text := func(one string, l ...temShot) string {
		r := listResult{One: one, Total: len(l), Done: len(l), Took: time.Minute}
		for _, s := range l {
			r.add(s)
		}
		return listDoneText(r, "Tí")
	}
	if got := text("GRLTST01", shot("GRLTST01", 1)); got != "✅ Đã in <b>GRLTST01</b> cho Tí" {
		t.Error(got)
	}
	if got := text("GRLTST01", shot("GRLTST01", 2)); got != "✅ Đã in <b>GRLTST01</b> cho Tí · <b>2 tờ</b>" {
		t.Error(got)
	}
	if got := text("", shot("GRLTST01", 1), shot("GRLTST02", 1)); strings.Contains(got, "tờ") {
		t.Error(got)
	}
	got := text("", shot("GRLTST01", 1), shot("GRLTST02", 2), shot("GRLTST03", 4))
	if !strings.HasSuffix(got, "\n📦 3 đơn ra <b>7 tờ</b>, nhiều tờ: <code>GRLTST02</code> (2), <code>GRLTST03</code> (4)") {
		t.Error(got)
	}
	var many []temShot
	for range listNameMax + 3 {
		many = append(many, shot("GRLTST04", 2))
	}
	if got := text("", many...); !strings.HasSuffix(got, "và 3 mã khác") {
		t.Error(got)
	}
}
