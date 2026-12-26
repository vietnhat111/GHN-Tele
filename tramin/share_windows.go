package main

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"

	"ghn-tele/drvpack"
	"ghn-tele/inproto"
	"ghn-tele/winkit"
)

// PackDriver: nén thư mục driver trong kho của Windows ra tệp tạm. Chỉ đọc, không cần quyền quản trị.
func (w win) PackDriver(printer string) (string, error) {
	name := w.Driver(printer)
	if name == "" {
		return "", errors.New("không rõ driver của máy in")
	}
	out, _ := winkit.RunPS("(Get-PrinterDriver -Name " + winkit.Quote(name) + " | Select-Object -First 1).InfPath")
	dir := ""
	for _, l := range winkit.Lines(out) {
		if dir = drvpack.StoreDir(l); dir != "" {
			break
		}
	}
	if dir == "" { // driver cũ không khai chỗ: tự tìm trong kho
		repo := filepath.Join(os.Getenv("SystemRoot"), "System32", "DriverStore", "FileRepository")
		dir = drvpack.StoreDir(drvpack.Find([]string{repo}, name).Path)
	}
	if dir == "" {
		return "", errors.New("không thấy bộ driver trong Windows")
	}
	f, err := os.CreateTemp("", "tram-in-driver-*.zip")
	if err != nil {
		return "", err
	}
	if err := errors.Join(drvpack.Zip(dir, f), f.Close()); err != nil {
		_ = os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

// Mode: cài đặt in đang dùng và khổ giấy tương ứng.
func (win) Mode(printer string) ([]byte, inproto.Area, error) {
	b, err := winkit.ReadMode(printer)
	if err != nil {
		return nil, inproto.Area{}, err
	}
	h, err := openPrinter(printer)
	if err != nil {
		return nil, inproto.Area{}, err
	}
	defer pClosePrinter.Call(h)
	var d inproto.DriverInfo
	if n, err := syscall.UTF16PtrFromString(printer); err == nil {
		readPaper(h, n, &d)
	}
	return b, d.Set, nil
}
