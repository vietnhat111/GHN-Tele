// Máy in LAN — tiện ích dò, chia sẻ và chỉnh máy in Windows trong kho.
// Chỉ đổi cài đặt sau khi người dùng xác nhận; việc cần quyền quản trị thì Windows hỏi.
package main

import (
	"bufio"
	"os"
)

const version = "1.0.0"

func main() {
	(&app{in: bufio.NewReader(os.Stdin), out: os.Stdout, sys: newSystem()}).run()
}
