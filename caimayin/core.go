package main

// Lõi thuần: chọn driver, dựng lệnh tạo máy in.

import (
	"strings"

	"ghn-tele/inproto"
	"ghn-tele/winkit"
)

const (
	version     = "1.1.0"
	printerName = "Tem GHN"
	portName    = "GHN_TEM_47881"
	defModel    = "LPQ80"
)

// escMode: driver «(ESC)» nói ngôn ngữ khác với driver tem thường → không lẫn hai loại.
func escMode(d string) bool { return strings.Contains(strings.ToUpper(d), "(ESC)") }

// model: mã máy trong tên driver, vd «HPRT LPQ80» → «LPQ80».
func model(driver string) string {
	d := strings.ToUpper(driver)
	if i := strings.IndexByte(d, '('); i > 0 {
		d = d[:i]
	}
	best := ""
	for _, w := range strings.Fields(d) {
		if strings.ContainsAny(w, "0123456789") {
			best = w
		}
	}
	return best
}

// pickDriver: driver trên máy này dùng được cho máy in đó. want = driver bên máy có máy in.
func pickDriver(have []string, want string) string {
	for _, d := range have {
		if strings.EqualFold(d, want) && want != "" {
			return d
		}
	}
	m := model(want)
	if m == "" {
		m = defModel
	}
	for _, d := range have {
		if model(d) == m && escMode(d) == escMode(want) {
			return d
		}
	}
	return ""
}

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
