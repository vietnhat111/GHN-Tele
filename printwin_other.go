//go:build !windows

package main

import (
	"errors"
	"time"
)

func openPrintWindow(link string, life time.Duration) error {
	return errors.New("chỉ in được trên máy kho chạy Windows")
}

func snapLabel(link string) ([]byte, error) {
	return nil, errors.New("chỉ chụp tem được trên máy kho chạy Windows")
}
