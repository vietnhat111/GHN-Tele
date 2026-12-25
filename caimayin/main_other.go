//go:build !windows

package main

import "fmt"

func main() { fmt.Println("Chỉ chạy trên Windows. Bản", version) }
