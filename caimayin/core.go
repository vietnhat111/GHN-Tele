package main

// Lõi thuần: dựng lệnh tạo máy in.

import (
	"ghn-tele/inproto"
	"ghn-tele/winkit"
)

const (
	version     = "1.2.0"
	printerName = "Tem GHN"
	portName    = "GHN_TEM_47881"
)

// scriptInstall: (cần quyền quản trị) tạo máy in «Tem GHN» trỏ vào bot ở chính máy này.
func scriptInstall(driver string) string {
	return "$p = " + winkit.Quote(portName) + "; $n = " + winkit.Quote(printerName) + `
if (Get-Printer -Name $n -ErrorAction SilentlyContinue) { Remove-Printer -Name $n }
if (-not (Get-PrinterPort -Name $p -ErrorAction SilentlyContinue)) { Add-PrinterPort -Name $p -PrinterHostAddress '127.0.0.1' -PortNumber ` + inproto.RawPort + ` }
try { Get-CimInstance Win32_TCPIPPrinterPort | Where-Object { $_.Name -eq $p -and $_.SNMPEnabled } | Set-CimInstance -Property @{ SNMPEnabled = $false } } catch { }
Add-Printer -Name $n -DriverName ` + winkit.Quote(driver) + ` -PortName $p
`
}

const psDrivers = `Get-PrinterDriver | ForEach-Object { $_.Name }`
