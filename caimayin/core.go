package main

// Lõi thuần: dựng lệnh tạo máy in.

import (
	"fmt"

	"ghn-tele/inproto"
	"ghn-tele/temcheck"
	"ghn-tele/winkit"
)

const (
	version     = "1.4.0"
	printerName = temcheck.PrinterName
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

// scriptForm: (cần quyền quản trị) khai khổ giấy cùng tên với bên trạm in, để cài đặt chép sang nhận ra. Không được cũng
// không sao: sau đó tiện ích đo lại khổ giấy. w, h: 0,1 mm.
func scriptForm(name string, w, h int) string {
	if name == "" || w <= 0 || h <= 0 {
		return ""
	}
	return fmt.Sprintf("$f = %s; $fw = %d; $fh = %d; $fp = %s", winkit.Quote(name), w*100, h*100, winkit.Quote(printerName)) + formSteps
}

const formSteps = `
try {
  Add-Type -TypeDefinition @'
using System;
using System.Runtime.InteropServices;
public static class TemForm {
  [StructLayout(LayoutKind.Sequential, CharSet = CharSet.Unicode)]
  struct Info { public uint Flags; [MarshalAs(UnmanagedType.LPWStr)] public string Name; public int W, H, L, T, R, B; }
  [StructLayout(LayoutKind.Sequential)]
  struct Need { public IntPtr Type, Mode; public uint Access; }
  [DllImport("winspool.drv", CharSet = CharSet.Unicode, SetLastError = true)]
  static extern bool OpenPrinterW(string name, out IntPtr h, ref Need need);
  [DllImport("winspool.drv", CharSet = CharSet.Unicode, SetLastError = true)]
  static extern bool AddFormW(IntPtr h, uint level, ref Info info);
  [DllImport("winspool.drv")]
  static extern bool ClosePrinter(IntPtr h);
  public static int Add(string printer, string name, int w, int h) {
    IntPtr p; Need need = new Need(); need.Access = 0xF000C;
    if (!OpenPrinterW(printer, out p, ref need)) return Marshal.GetLastWin32Error();
    Info i = new Info(); i.Name = name; i.W = w; i.H = h; i.R = w; i.B = h;
    int e = AddFormW(p, 1, ref i) ? 0 : Marshal.GetLastWin32Error();
    ClosePrinter(p); return e;
  }
}
'@
  [void][TemForm]::Add($fp, $f, $fw, $fh)
} catch { }
`
