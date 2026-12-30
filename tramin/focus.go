package main

// ⌨️ Trạm in không bao giờ giữ bàn phím (1.24.1). Súng quét mã là một bàn phím: cửa sổ nào đang được chọn thì mã vào đó.
// Trước đây mở cửa sổ, bật menu, trả lời hộp hỏi hay bấm ở thanh tác vụ đều chọn trạm in rồi để nguyên, nên mã quét rơi vào
// đây thay vì Chrome; ẩn cửa sổ đi thì Windows tự chọn lại Chrome nên mới hết. Giờ: hiện cửa sổ mà không chọn, và hễ bị chọn vì
// bất cứ lý do gì thì trả ngay cho phần mềm vừa dùng. Trạm in cũng không đọc phím nào. Phần gọi Windows: focus_windows.go.

const (
	exTopmost    = 0x8
	exToolWindow = 0x80
	exNoActivate = 0x08000000
)

// topWin: 1 cửa sổ trên màn hình.
type topWin struct {
	Wnd                               uintptr
	Visible, Enabled, Small, Offstage bool // Small = đang thu nhỏ; Offstage = Windows giấu (màn hình ảo khác, app ngủ)
	Mine                              bool
	Ex                                uint32
}

// nextApp: thuần — phần mềm vừa dùng trước trạm in = cửa sổ thường nằm cao nhất. l xếp từ trên xuống. 0 = không có.
func nextApp(l []topWin) uintptr {
	for _, w := range l {
		if w.Visible && w.Enabled && !w.Small && !w.Offstage && !w.Mine && w.Ex&(exTopmost|exToolWindow|exNoActivate) == 0 {
			return w.Wnd
		}
	}
	return 0
}

// shellBar: lớp cửa sổ của thanh tác vụ và khay cạnh đồng hồ: bấm biểu tượng trạm in thì bàn phím nằm ở đây.
func shellBar(class string) bool {
	switch class {
	case "Shell_TrayWnd", "Shell_SecondaryTrayWnd", "NotifyIconOverflowWindow", "TopLevelWindowForOverflowXamlIsland":
		return true
	}
	return false
}
