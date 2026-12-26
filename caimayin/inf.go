package main

// Tự tìm driver đã tải về máy (tệp .inf) khi bộ cài của hãng không chạy tới cùng. Chỉ đọc tệp; việc cài do Windows làm
// (pnputil kiểm tra chữ ký driver), ở phần cần quyền quản trị.

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf16"

	"ghn-tele/winkit"
)

const (
	infMax   = 32 << 20
	infDepth = 5
	logName  = "loi-cai-may-in.txt" // nhật ký ở Desktop khi hỏng
	infFiles = 20000                // Downloads bừa bộn thì cũng dừng
)

var infName = regexp.MustCompile(`"([^"\r\n]{2,80})"`)

// infText: tệp .inf có thể là UTF-16 hoặc chữ thường.
func infText(b []byte) string {
	if len(b) < 2 || !(b[0] == 0xFF && b[1] == 0xFE) {
		return strings.TrimPrefix(string(b), "\ufeff")
	}
	u := make([]uint16, 0, len(b)/2)
	for i := 2; i+1 < len(b); i += 2 {
		u = append(u, uint16(b[i])|uint16(b[i+1])<<8)
	}
	return string(utf16.Decode(u))
}

// infDriver: tên driver đúng loại máy in trong 1 tệp .inf; "" = không có.
func infDriver(text, want string) string {
	if !strings.Contains(strings.ToLower(text), "printer") {
		return ""
	}
	var names []string
	for _, m := range infName.FindAllStringSubmatch(text, -1) {
		if model(m[1]) != "" {
			names = append(names, m[1])
		}
	}
	return pickDriver(names, want)
}

type infFound struct {
	path, driver string
	at           time.Time
}

// findInf: tìm trong các thư mục, lấy bản mới nhất.
func findInf(roots []string, want string) (best infFound) {
	seen := 0
	for _, root := range roots {
		root = filepath.Clean(root)
		_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				if d != nil && d.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
			if seen++; seen > infFiles {
				return fs.SkipAll
			}
			if d.IsDir() {
				if rel, _ := filepath.Rel(root, p); strings.Count(rel, string(filepath.Separator)) >= infDepth {
					return fs.SkipDir
				}
				return nil
			}
			if !strings.EqualFold(filepath.Ext(p), ".inf") {
				return nil
			}
			i, err := d.Info()
			if err != nil || i.Size() > infMax || !i.ModTime().After(best.at) {
				return nil
			}
			b, err := os.ReadFile(p)
			if err != nil {
				return nil
			}
			if n := infDriver(infText(b), want); n != "" {
				best = infFound{p, n, i.ModTime()}
			}
			return nil
		})
		if best.path != "" {
			return best // thư mục của hãng đứng trước
		}
	}
	return best
}

// scriptDriver: (cần quyền quản trị) đưa driver vào Windows, không qua bộ cài của hãng.
// Các bước, được thì dừng: cài thường → khởi động lại dịch vụ in (nhả tệp driver đang bị giữ) → thử từng bản driver có
// trong kho của Windows → PrintUI. Hỏng hết thì ghi nhật ký ra logFile.
func scriptDriver(f infFound, logFile string) string {
	return "$inf = " + winkit.Quote(f.path) + "; $drv = " + winkit.Quote(f.driver) + "; $logFile = " + winkit.Quote(logFile) + driverSteps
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
  Try-Add 'cai thuong' $null
  if (-not (Have)) {
    try {
      Stop-Service Spooler -Force
      Get-Process PrintIsolationHost, splwow64, printfilterpipelinesvc -ErrorAction SilentlyContinue | Stop-Process -Force -ErrorAction SilentlyContinue
      Start-Sleep 2
    } catch { Note "dung dich vu in: $($_.Exception.Message)" }
    try { Start-Service Spooler } catch { Note "bat dich vu in: $($_.Exception.Message)" }
    Start-Sleep 3
    Try-Add 'sau khi bat lai dich vu in' $null
  }
  if (-not (Have)) {
    $base = Split-Path $inf -Leaf
    $repo = Join-Path $env:SystemRoot 'System32\DriverStore\FileRepository'
    foreach ($d in @(Get-ChildItem $repo -Directory -Filter ($base + '_amd64_*') -ErrorAction SilentlyContinue | Sort-Object LastWriteTime -Descending)) {
      Try-Add "ban $($d.Name)" (Join-Path $d.FullName $base)
    }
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
