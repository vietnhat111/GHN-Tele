package main

import (
	"strings"

	"ghn-tele/winkit"
)

// Các đoạn PowerShell. Tham số luôn đi qua winkit.Quote.

const psDrivers = `Get-PrinterDriver | ForEach-Object { $_.Name }`

const psNetworks = `Get-NetConnectionProfile | ForEach-Object { @($_.Name,[string]$_.NetworkCategory) -join [char]9 }`

// scriptShare: (cần quyền quản trị) chia sẻ máy in; mở tường lửa chia sẻ CHỈ cho mạng Private.
// private: đổi mạng đang nối từ Public sang Private.
func scriptShare(name, share string, private bool) string {
	var b strings.Builder
	if private {
		b.WriteString("Get-NetConnectionProfile | Where-Object { $_.NetworkCategory -eq 'Public' } | Set-NetConnectionProfile -NetworkCategory Private\n")
	}
	b.WriteString(`foreach ($s in 'LanmanServer','Spooler') { Set-Service $s -StartupType Automatic; Start-Service $s }
$all = @(Get-NetFirewallRule -Group '@FirewallAPI.dll,-28502')
$pri = @($all | Where-Object { [string]$_.Profile -eq 'Private' })
if ($pri.Count -eq 0) { $pri = @($all | Where-Object { [string]$_.Profile -match 'Private' }) }
if ($pri.Count -eq 0) { throw 'Khong thay luat tuong lua File and Printer Sharing' }
$pri | Enable-NetFirewallRule
`)
	b.WriteString("Set-Printer -Name " + winkit.Quote(name) + " -Shared $true -ShareName " + winkit.Quote(share) + "\n")
	return b.String()
}

func scriptUnshare(name string) string {
	return "Set-Printer -Name " + winkit.Quote(name) + " -Shared $false\n"
}

// scriptLocalPort: (cần quyền quản trị) máy in dùng driver có sẵn + cổng \\máy\tên.
func scriptLocalPort(name, driver, port string) string {
	return "$port = " + winkit.Quote(port) + `
if (-not (Get-PrinterPort -Name $port -ErrorAction SilentlyContinue)) { Add-PrinterPort -Name $port }
Add-Printer -Name ` + winkit.Quote(name) + " -DriverName " + winkit.Quote(driver) + " -PortName $port\n"
}

func hasPublic(out string) bool {
	for _, l := range winkit.Lines(out) {
		if strings.HasSuffix(l, "\tPublic") {
			return true
		}
	}
	return false
}
