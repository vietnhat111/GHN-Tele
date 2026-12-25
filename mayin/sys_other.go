//go:build !windows

package main

import (
	"fmt"
	"os"
)

func newSystem() system {
	fmt.Println("Tiện ích này chỉ chạy trên Windows.")
	os.Exit(1)
	return nil
}
