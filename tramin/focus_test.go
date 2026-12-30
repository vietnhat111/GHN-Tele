package main

import "testing"

func TestNextApp(t *testing.T) {
	app := func(id uintptr, f func(*topWin)) topWin {
		w := topWin{Wnd: id, Visible: true, Enabled: true}
		if f != nil {
			f(&w)
		}
		return w
	}
	l := []topWin{
		app(1, func(w *topWin) { w.Ex = exTopmost }),
		app(2, func(w *topWin) { w.Mine = true }),
		app(3, func(w *topWin) { w.Visible = false }),
		app(4, func(w *topWin) { w.Enabled = false }), // Chrome đang mở hộp thoại: hộp thoại mới là cửa sổ cần chọn
		app(5, func(w *topWin) { w.Small = true }),
		app(6, func(w *topWin) { w.Offstage = true }),
		app(7, func(w *topWin) { w.Ex = exToolWindow }),
		app(8, func(w *topWin) { w.Ex = exNoActivate }),
		app(9, nil), app(10, nil),
	}
	if got := nextApp(l); got != 9 {
		t.Error(got)
	}
	if nextApp(l[:8]) != 0 || nextApp(nil) != 0 {
		t.Error("không có phần mềm nào thì trả 0")
	}
	if !shellBar("Shell_TrayWnd") || shellBar("Chrome_WidgetWin_1") {
		t.Error("nhận sai thanh tác vụ")
	}
}
