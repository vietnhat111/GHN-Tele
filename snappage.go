package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"
)

var snapExtra []string // cờ thêm khi test trên máy phát triển

func snapLabel(link string) ([]byte, error) { return snapPage(link, snapW, snapH) }

var snapPageMu sync.Mutex // cùng 1 hồ sơ Chrome → mỗi lúc chụp 1 trang

// snapPage: chụp 1 trang bằng Chrome/Edge chạy ẩn (headless — chỉ chụp, KHÔNG in), hồ sơ riêng.
func snapPage(link string, w, h int) ([]byte, error) {
	bin := browserPath()
	if bin == "" {
		return nil, errors.New("máy kho không có Chrome hay Edge")
	}
	snapPageMu.Lock()
	defer snapPageMu.Unlock()
	out := filepath.Join(os.TempDir(), fmt.Sprintf("ghn-tem-%d.png", time.Now().UnixNano()))
	defer os.Remove(out)
	ctx, cancel := context.WithTimeout(context.Background(), snapTimeout)
	defer cancel()
	args := append([]string{"--headless=new", "--disable-gpu", "--hide-scrollbars",
		"--user-data-dir=" + filepath.Join(exeDir, "inprofile-snap"), "--no-first-run",
		fmt.Sprintf("--window-size=%d,%d", w, h), "--force-device-scale-factor=2",
		"--virtual-time-budget=5000", "--screenshot=" + out}, append(snapExtra, link)...)
	if err := exec.CommandContext(ctx, bin, args...).Run(); err != nil {
		return nil, fmt.Errorf("chụp ảnh lỗi: %v", err)
	}
	return os.ReadFile(out)
}
