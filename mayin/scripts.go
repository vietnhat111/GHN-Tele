package main

import "strings"

// Các đoạn PowerShell. Tham số luôn đi qua psQuote.

const psPrinters = `Get-CimInstance Win32_Printer | ForEach-Object {
 @($_.Name,$_.DriverName,$_.PortName,$_.ShareName,[int][bool]$_.Shared,[int][bool]$_.Default,[int][bool]$_.WorkOffline) -join [char]9 }`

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
	b.WriteString("Set-Printer -Name " + psQuote(name) + " -Shared $true -ShareName " + psQuote(share) + "\n")
	return b.String()
}

func scriptUnshare(name string) string {
	return "Set-Printer -Name " + psQuote(name) + " -Shared $false\n"
}

// scriptLocalPort: (cần quyền quản trị) máy in dùng driver có sẵn + cổng \\máy\tên.
func scriptLocalPort(name, driver, port string) string {
	return "$port = " + psQuote(port) + `
if (-not (Get-PrinterPort -Name $port -ErrorAction SilentlyContinue)) { Add-PrinterPort -Name $port }
Add-Printer -Name ` + psQuote(name) + " -DriverName " + psQuote(driver) + " -PortName $port\n"
}

// wrapAdmin: chạy đoạn cần quyền quản trị, ghi «OK» hoặc lỗi ra tệp để cửa sổ thường đọc lại.
func wrapAdmin(script, outFile string) string {
	return "$ErrorActionPreference='Stop'\ntry {\n" + script + "\n$r='OK' } catch { $r=[string]$_.Exception.Message }\n" +
		"[IO.File]::WriteAllText(" + psQuote(outFile) + ",$r)\n"
}

// parsePrinters / parsePairs: đọc kết quả ngăn bằng tab.
func parsePrinters(out string) []printer {
	var ps []printer
	for _, l := range lines(out) {
		f := strings.Split(l, "\t")
		if len(f) != 7 || f[0] == "" {
			continue
		}
		ps = append(ps, printer{Name: f[0], Driver: f[1], Port: f[2], Share: f[3],
			Shared: f[4] == "1", Default: f[5] == "1", Offline: f[6] == "1"})
	}
	return ps
}

func hasPublic(out string) bool {
	for _, l := range lines(out) {
		if strings.HasSuffix(l, "\tPublic") {
			return true
		}
	}
	return false
}

func lines(s string) []string {
	var out []string
	for _, l := range strings.Split(strings.TrimPrefix(s, "\ufeff"), "\n") {
		if l = strings.TrimRight(l, "\r"); strings.TrimSpace(l) != "" {
			out = append(out, l)
		}
	}
	return out
}
