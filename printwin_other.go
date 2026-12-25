//go:build !windows

package main

import (
	"errors"
	"os"
	"time"
)

func openPrintWindow(link string, life time.Duration) error {
	return errors.New("chỉ in được trên máy kho chạy Windows")
}

// browserPath: máy phát triển chỉ dùng khi test đặt GHN_TEST_CHROME.
func browserPath() string { return os.Getenv("GHN_TEST_CHROME") }
