//go:build windows

package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

// openPrintWindow: mở link tem bằng Chrome (không có thì Edge) với hồ sơ RIÊNG của app (thư mục inprofile
// cạnh app — không đụng Chrome anh đang dùng) và cờ --kiosk-printing: trang tem tự gọi lệnh in thì in thẳng
// ra máy in mặc định, không hiện hộp thoại. Cửa sổ là của app, hiện bình thường, tự đóng sau `life`.
func openPrintWindow(link string, life time.Duration) error {
	bin := browserPath()
	if bin == "" {
		return errors.New("máy kho không có Chrome hay Edge")
	}
	cmd := exec.Command(bin,
		"--user-data-dir="+filepath.Join(exeDir, "inprofile"),
		"--kiosk-printing", "--no-first-run", "--no-default-browser-check", "--disable-extensions",
		"--window-size=420,560", "--app="+link)
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() {
		done := make(chan struct{})
		go func() { _ = cmd.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(life):
			_ = cmd.Process.Kill() // chỉ đóng cửa sổ in app vừa mở (hồ sơ riêng)
			<-done
		}
	}()
	return nil
}

func browserPath() string {
	var list []string
	for _, env := range []string{"ProgramFiles", "ProgramFiles(x86)", "LocalAppData"} {
		if d := os.Getenv(env); d != "" {
			list = append(list, filepath.Join(d, `Google\Chrome\Application\chrome.exe`))
		}
	}
	for _, env := range []string{"ProgramFiles(x86)", "ProgramFiles"} {
		if d := os.Getenv(env); d != "" {
			list = append(list, filepath.Join(d, `Microsoft\Edge\Application\msedge.exe`))
		}
	}
	for _, p := range list {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	return ""
}
