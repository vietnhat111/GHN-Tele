package main

// Cho Windows cài thẳng driver, không qua bộ cài của hãng (bộ cài đó hay kẹt ở "Restart System").

import (
	"path/filepath"
	"strings"

	"ghn-tele/drvpack"
	"ghn-tele/winkit"
)

const logName = "loi-cai-may-in.txt" // nhật ký ở Desktop khi hỏng

// scriptDriver: (cần quyền quản trị) đưa driver vào Windows, không qua bộ cài của hãng.
// Các bước, được thì dừng: đúng bản vừa thêm → khởi động lại dịch vụ in (nhả tệp driver đang bị giữ) → dọn sạch bản cũ rồi
// cài lại từ đầu → PrintUI. Hỏng hết thì ghi nhật ký ra logFile. fresh = dọn sạch ngay từ đầu.
func scriptDriver(f drvpack.Found, logFile string, fresh bool) string {
	first := "$false"
	if fresh {
		first = "$true"
	}
	return "$inf = " + winkit.Quote(f.Path) + "; $drv = " + winkit.Quote(f.Driver) + "; $logFile = " + winkit.Quote(logFile) +
		"; $tem = " + winkit.Quote(printerName) + "; $fresh = " + first + driverSteps
}

const driverSteps = `
$log = New-Object System.Collections.ArrayList
$codes = New-Object System.Collections.ArrayList
$t0 = (Get-Date).AddMinutes(-2)
function Note($s) { [void]$log.Add((Get-Date -Format 'HH:mm:ss') + ' ' + $s) }
function Have { [bool](Get-PrinterDriver -Name $drv -ErrorAction SilentlyContinue) }
function Try-Add($step, $path) {
  if (Have) { return }
  try {
    if ($path) { Add-PrinterDriver -Name $drv -InfPath $path -ErrorAction Stop } else { Add-PrinterDriver -Name $drv -ErrorAction Stop }
    Note "$step => OK"
  } catch {
    $id = [string]$_.FullyQualifiedErrorId
    $code = if ($id -match '0x[0-9A-Fa-f]{8}') { $Matches[0] } else { '0x{0:X8}' -f $_.Exception.HResult }
    [void]$codes.Add($code)
    Note "$step => $code | $id | $($_.Exception.Message)"
  }
}
$base = Split-Path $inf -Leaf
$sum = (Get-FileHash $inf).Hash
$repo = Join-Path $env:SystemRoot 'System32\DriverStore\FileRepository'
$regDrv = 'HKLM:\SYSTEM\CurrentControlSet\Control\Print\Environments\Windows x64\Drivers\Version-3'
function Store { @(Get-ChildItem $repo -Directory -Filter ($base + '_amd64_*') -ErrorAction SilentlyContinue | ForEach-Object { Join-Path $_.FullName $base } | Where-Object { Test-Path $_ }) }
function Stop-Print {
  try {
    Stop-Service Spooler -Force
    Get-Process PrintIsolationHost, splwow64, printfilterpipelinesvc -ErrorAction SilentlyContinue | Stop-Process -Force -ErrorAction SilentlyContinue
    Start-Sleep 2
  } catch { Note "dung dich vu in: $($_.Exception.Message)" }
}
function Start-Print {
  try { Start-Service Spooler } catch { Note "bat dich vu in: $($_.Exception.Message)" }
  Start-Sleep 3
}
function Add-All($step) {
  if (Have) { return }
  Note ((& pnputil.exe /add-driver $inf | Out-String).Trim())
  foreach ($p in Store) { if ((Get-FileHash $p).Hash -eq $sum) { Try-Add "$step, dung ban $p" $p } }
  Try-Add $step $null
}
# Don sach: chi dung toi may in Tem GHN va dung driver nay. May in khac con dung chung thi khong don.
function Clean {
  Note 'don sach'
  Get-Printer -Name $tem -ErrorAction SilentlyContinue | Remove-Printer -ErrorAction SilentlyContinue
  $other = @(Get-Printer -ErrorAction SilentlyContinue | Where-Object { $_.DriverName -eq $drv })
  if ($other.Count -gt 0) { Note "khong don: may in $($other[0].Name) dang dung driver nay"; return }
  Stop-Print; Start-Print
  if (Have) { try { Remove-PrinterDriver -Name $drv } catch { Note "go driver: $($_.Exception.Message)" } }
  Stop-Print
  $keep = @{}; $shared = $false
  foreach ($k in @(Get-ChildItem $regDrv -ErrorAction SilentlyContinue)) {
    if ($k.PSChildName -eq $drv) { continue }
    foreach ($v in 'Driver', 'Data File', 'Configuration File', 'Help File', 'Dependent Files') { foreach ($n in @($k.GetValue($v))) { if ($n) { $keep[(Split-Path $n -Leaf)] = 1 } } }
    $i = [string]$k.GetValue('InfPath')
    if ($i -and (Split-Path $i -Leaf) -eq $base) { $shared = $true }
  }
  $old = Join-Path $env:ProgramData ('ghn-driver-cu\' + (Get-Date -Format 'yyyyMMdd-HHmmss'))
  $spool = Join-Path $env:SystemRoot 'System32\spool\drivers\x64\3'
  foreach ($n in @(Get-ChildItem (Split-Path $inf) -Recurse -File | ForEach-Object { $_.Name } | Select-Object -Unique)) {
    $p = Join-Path $spool $n
    if ($keep.ContainsKey($n) -or -not (Test-Path $p)) { continue }
    try { [void](New-Item $old -ItemType Directory -Force); Move-Item $p $old -Force } catch { Note "cat tep cu $n : $($_.Exception.Message)" }
  }
  $key = Join-Path $regDrv $drv
  if (Test-Path $key) { try { Remove-Item $key -Recurse -Force; Note 'xoa muc driver hong' } catch { Note "xoa muc driver: $($_.Exception.Message)" } }
  Start-Print
  if ($shared) { Note 'giu goi driver: con driver khac dung chung'; return }
  $sums = @(Store | ForEach-Object { (Get-FileHash $_).Hash })
  foreach ($o in @(Get-ChildItem (Join-Path $env:SystemRoot 'INF') -Filter 'oem*.inf' -File -ErrorAction SilentlyContinue)) {
    if ($sums -contains (Get-FileHash $o.FullName).Hash) { Note ((& pnputil.exe /delete-driver $o.Name | Out-String).Trim()) }
  }
}
Note "driver: $drv | inf: $inf"
if ($fresh) { Clean }
if (-not (Have)) {
  Add-All 'cai thuong'
  if (-not (Have)) { Stop-Print; Start-Print; Add-All 'bat lai dich vu in' }
  if (-not (Have) -and -not $fresh) { Clean; Add-All 'cai sach' }
  if (-not (Have)) {
    Start-Process rundll32.exe -Wait -ArgumentList ('printui.dll,PrintUIEntry /ia /q /m "' + $drv + '" /f "' + $inf + '"')
    Note "PrintUI => $(Have)"
  }
  if (-not (Have)) {
    try {
      $os = Get-CimInstance Win32_OperatingSystem
      Note "Windows: $($os.Caption) $($os.BuildNumber) $($os.OSArchitecture) | Spooler: $((Get-Service Spooler).Status)"
    } catch { }
    foreach ($k in 'HKLM:\SOFTWARE\Policies\Microsoft\Windows NT\Printers', 'HKLM:\SOFTWARE\Policies\Microsoft\Windows NT\Printers\WPP') {
      try { Note "$k => $((Get-ItemProperty $k -ErrorAction Stop | Out-String).Trim())" } catch { }
    }
    foreach ($n in 'Admin', 'Operational') {
      try {
        Get-WinEvent -FilterHashtable @{ LogName = "Microsoft-Windows-PrintService/$n"; StartTime = $t0 } -MaxEvents 15 -ErrorAction Stop |
          ForEach-Object { Note "su kien $n $($_.Id): $($_.Message)" }
      } catch { }
    }
    try {
      Note 'setupapi:'
      Get-Content (Join-Path $env:SystemRoot 'INF\setupapi.dev.log') -Tail 120 -ErrorAction Stop | ForEach-Object { [void]$log.Add($_) }
    } catch { }
    try { [IO.File]::WriteAllText($logFile, ($log -join [Environment]::NewLine)) } catch { }
    throw ('DRV ' + (($codes | Select-Object -Unique) -join ' '))
  }
}
`

// drvErr: đầu câu lỗi khi mọi cách đưa driver vào đều hỏng; theo sau là các mã lỗi.
const drvErr = "DRV "

// guarded: Windows bật «chế độ in được bảo vệ» nên chặn mọi driver ngoài. Đây là lớp bảo vệ của máy → chỉ người dùng tự tắt.
func guarded(msg string) bool {
	return strings.HasPrefix(msg, drvErr) && strings.Contains(strings.ToUpper(msg), "0X800704EC")
}

// explain: câu lỗi cho người dùng.
func explain(msg, logFile string, sent bool) string {
	codes, ok := strings.CutPrefix(msg, drvErr)
	if !ok {
		if sent {
			msg += "\n\nEm đã nhắn lỗi này vào chat riêng của chủ app."
		}
		return msg
	}
	where := "gửi tệp " + filepath.Base(logFile) + " ở Desktop để dò tiếp."
	if sent {
		where = "xem tệp lỗi bot vừa gửi vào chat riêng của chủ app."
	}
	return "Đã dọn sạch và cài lại từ đầu nhưng Windows vẫn không nhận driver.\nMã lỗi: " + codes +
		"\n\nKhởi động lại máy rồi chạy lại tiện ích một lần. Vẫn vậy thì " + where
}
