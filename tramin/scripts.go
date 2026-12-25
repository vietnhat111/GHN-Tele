package main

import (
	"ghn-tele/inproto"
	"ghn-tele/winkit"
)

const ruleName = "TramInGHN"

// scriptOpen: cho máy cùng mạng LAN gọi vào đúng chương trình này, đúng 1 cổng. Không đổi Public/Private,
// không mở chia sẻ tệp. Gỡ luật chặn cũ của chính chương trình này (Windows tạo khi lỡ bấm Cancel).
func scriptOpen(exe string) string {
	return "$exe = " + winkit.Quote(exe) + `
Remove-NetFirewallRule -Name '` + ruleName + `' -ErrorAction SilentlyContinue
Get-NetFirewallApplicationFilter -Program $exe -ErrorAction SilentlyContinue | Get-NetFirewallRule | Where-Object { [string]$_.Action -eq 'Block' } | Remove-NetFirewallRule
New-NetFirewallRule -Name '` + ruleName + `' -DisplayName 'Tram in GHN' -Direction Inbound -Action Allow -Protocol TCP -LocalPort ` + inproto.Port + ` -Program $exe -RemoteAddress LocalSubnet -Profile Any | Out-Null
`
}

const scriptClose = `Remove-NetFirewallRule -Name '` + ruleName + `' -ErrorAction SilentlyContinue` + "\n"

// startLine: mở chương trình trong cửa sổ riêng, kèm cờ nếu có.
func startLine(exe string, small bool, flags string) string {
	opt := ""
	if small {
		opt = "/min "
	}
	return withFlags(`cmd.exe /d /c start "Tram in GHN" `+opt+`"`+exe+`"`, flags)
}

// classicLine: mở trong cửa sổ dòng lệnh kiểu cũ (conhost).
func classicLine(exe, flags string) string { return withFlags(`conhost.exe "`+exe+`"`, flags) }

func withFlags(line, flags string) string {
	if flags == "" {
		return line
	}
	return line + " " + flags
}
