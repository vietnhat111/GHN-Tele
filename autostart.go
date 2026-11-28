package main

import (
	"fmt"
	"runtime"
	"time"
)

// ---------------------------------------------------------------- tự chạy khi đăng nhập

func installWatchTask() {
	if runtime.GOOS != "windows" {
		fmt.Println("(không phải Windows) cài tự chạy chỉ dùng được trên Windows")
		waitEnter()
		return
	}
	cfg := loadCfg()
	cfg.AutoStart = boolPtr(true)
	_ = saveCfg(cfg)
	mode := "đăng nhập Windows (ẩn, đọc được Chrome để tự lấy SESSION)"
	out, err := createTasks(exePath(), cfg.autoSessionOn())
	if err != nil && cfg.autoSessionOn() {
		mode = "khởi động máy (SYSTEM, sẽ KHÔNG tự lấy được SESSION)"
		out, err = createTasks(exePath(), false)
	}
	if err != nil {
		fmt.Printf("❌ Lỗi tạo lịch: %v\n%s\n", err, out)
		fmt.Println("Gợi ý: đặt exe vào C:\\GHN-Tele\\ rồi thử lại.")
		waitEnter()
		return
	}
	fmt.Println("✅ Đã cài tự chạy khi " + mode + ".")
	fmt.Println("✅ Tự bật lại: cứ 5 phút kiểm tra, bị tắt ngang thì bật lại và báo vào nhóm.")

	running, _, _ := watchRunning()
	if !running && askYes("Chạy nền NGAY bây giờ? (Y/n)", "Y") {
		if err := startHiddenWatch(); err != nil {
			fmt.Println("❌ Không chạy nền được:", err)
		} else {
			time.Sleep(2 * time.Second)
			if ok, pid, _ := watchRunning(); ok {
				fmt.Printf("✅ Đang chạy nền (PID %d).\n", pid)
			} else {
				fmt.Println("⚠️ Chưa thấy tiến trình — chạy --doctor để xem.")
			}
		}
	}
	waitEnter()
}

// menuAutoStart: mục 6 — cài/cập nhật hoặc gỡ tự chạy (đã qua PIN).
func menuAutoStart() {
	switch ask("1 = cài / cập nhật tự chạy + tự bật lại • 2 = gỡ tự chạy", "1") {
	case "2":
		removeWatchTask()
	default:
		installWatchTask()
	}
}

func removeWatchTask() {
	deleteTasks()
	cfg := loadCfg()
	cfg.AutoStart = boolPtr(false)
	_ = saveCfg(cfg)
	fmt.Println("Đã gỡ tự chạy + tự bật lại. App đang chạy (nếu có) vẫn chạy tới khi dừng.")
	waitEnter()
}
