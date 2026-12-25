//go:build !windows

package main

import "fmt"

func main() { fmt.Println("Trạm in chỉ chạy trên Windows. Bản", version, stampNow()) }
