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
// Các bước, được thì dừng: đúng bản vừa thêm → cài thường → khởi động lại dịch vụ in (nhả tệp driver đang bị giữ) → thử các bản khác có
// trong kho của Windows → PrintUI. Hỏng hết thì ghi nhật ký ra logFile.
func scriptDriver(f drvpack.Found, logFile string) string {
	return "$inf = " + winkit.Quote(f.Path) + "; $drv = " + winkit.Quote(f.Driver) + "; $logFile = " + winkit.Quote(logFile) + driverSteps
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
if (-not (Have)) {
  Note "driver: $drv | inf: $inf"
  Note ((& pnputil.exe /add-driver $inf | Out-String).Trim())
  $base = Split-Path $inf -Leaf
  $sum = (Get-FileHash $inf).Hash
  $repo = Join-Path $env:SystemRoot 'System32\DriverStore\FileRepository'
  $all = @(Get-ChildItem $repo -Directory -Filter ($base + '_amd64_*') -ErrorAction SilentlyContinue | Sort-Object LastWriteTime -Descending | ForEach-Object { Join-Path $_.FullName $base })
  $same = @($all | Where-Object { (Get-FileHash $_ -ErrorAction SilentlyContinue).Hash -eq $sum })
  foreach ($p in $same) { Try-Add "dung ban $p" $p }
  Try-Add 'cai thuong' $null
  if (-not (Have)) {
    try {
      Stop-Service Spooler -Force
      Get-Process PrintIsolationHost, splwow64, printfilterpipelinesvc -ErrorAction SilentlyContinue | Stop-Process -Force -ErrorAction SilentlyContinue
      Start-Sleep 2
    } catch { Note "dung dich vu in: $($_.Exception.Message)" }
    try { Start-Service Spooler } catch { Note "bat dich vu in: $($_.Exception.Message)" }
    Start-Sleep 3
    foreach ($p in $same) { Try-Add "bat lai dich vu in, $p" $p }
    Try-Add 'bat lai dich vu in' $null
  }
  if (-not (Have)) {
    foreach ($p in $all) { if ($same -notcontains $p) { Try-Add "ban khac $p" $p } }
  }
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

// errHint: mã lỗi Windows → việc cần làm.
var errHint = []struct{ code, text string }{
	{"0x800704EC", "Windows đang bật «chế độ in được bảo vệ» nên chặn driver ngoài. Vào Cài đặt → Bluetooth và thiết bị → Máy in và máy quét, tắt chế độ đó rồi chạy lại."},
	{"0x80070020", "Tệp driver đang bị chương trình khác giữ. Tắt phần mềm diệt virus rồi chạy lại."},
	{"0x80070005", "Windows không cho ghi. Tắt phần mềm diệt virus rồi chạy lại."},
	{"0x80070002", "Bộ driver thiếu tệp. Tải lại bộ cài rồi chạy lại."},
	{"0x80070003", "Bộ driver thiếu tệp. Tải lại bộ cài rồi chạy lại."},
}

// explain: câu lỗi cho người dùng.
func explain(msg, logFile string) string {
	codes, ok := strings.CutPrefix(msg, drvErr)
	if !ok {
		return msg
	}
	out := "Windows không nhận driver. Mã lỗi: " + codes
	for _, h := range errHint {
		if strings.Contains(strings.ToUpper(codes), strings.ToUpper(h.code)) {
			out += "\n\n" + h.text
			break
		}
	}
	return out + "\n\nChi tiết đã ghi ở Desktop, tệp " + filepath.Base(logFile) + ". Gửi tệp đó để dò tiếp."
}
