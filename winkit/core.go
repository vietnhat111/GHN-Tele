// Package winkit: phần gọi Windows dùng chung cho bot, tiện ích máy in và trạm in.
package winkit

import (
	"encoding/base64"
	"encoding/binary"
	"strings"
	"unicode/utf16"
)

// Printer: 1 máy in trên máy đang chạy.
type Printer struct {
	Name    string
	Driver  string
	Port    string
	Share   string
	Shared  bool
	Default bool
	Offline bool
}

// Virtual: máy in ảo (PDF, OneNote, Fax…) — không phải máy in giấy.
func (p Printer) Virtual() bool {
	s := strings.ToLower(p.Name + "|" + p.Driver + "|" + p.Port)
	for _, w := range []string{"pdf", "onenote", "xps", "fax", "portprompt:", "anydesk", "teamviewer"} {
		if strings.Contains(s, w) {
			return true
		}
	}
	return false
}

// Real: bỏ máy in ảo.
func Real(ps []Printer) []Printer {
	var out []Printer
	for _, p := range ps {
		if !p.Virtual() {
			out = append(out, p)
		}
	}
	return out
}

// Quote: chuỗi PowerShell trong nháy đơn; PowerShell coi cả nháy cong là nháy đơn nên phải nhân đôi hết.
func Quote(s string) string {
	var b strings.Builder
	b.WriteByte('\'')
	for _, r := range s {
		switch r {
		case '\'', '‘', '’', '‚', '‛':
			b.WriteRune(r)
		case '\r', '\n', 0:
			continue
		}
		b.WriteRune(r)
	}
	b.WriteByte('\'')
	return b.String()
}

// Encode: mã hoá cho powershell -EncodedCommand (UTF-16LE + base64).
func Encode(script string) string {
	u := utf16.Encode([]rune(script))
	buf := make([]byte, len(u)*2)
	for i, c := range u {
		binary.LittleEndian.PutUint16(buf[i*2:], c)
	}
	return base64.StdEncoding.EncodeToString(buf)
}

// WrapAdmin: chạy đoạn cần quyền quản trị, ghi «OK» hoặc lỗi ra tệp để cửa sổ thường đọc lại.
func WrapAdmin(script, outFile string) string {
	return "$ErrorActionPreference='Stop'\ntry {\n" + script + "\n$r='OK' } catch { $r=[string]$_.Exception.Message }\n" +
		"[IO.File]::WriteAllText(" + Quote(outFile) + ",$r)\n"
}

// ScriptPrinters: danh sách máy in, ngăn bằng tab.
const ScriptPrinters = `Get-CimInstance Win32_Printer | ForEach-Object {
 @($_.Name,$_.DriverName,$_.PortName,$_.ShareName,[int][bool]$_.Shared,[int][bool]$_.Default,[int][bool]$_.WorkOffline) -join [char]9 }`

// ParsePrinters: đọc kết quả ScriptPrinters.
func ParsePrinters(out string) []Printer {
	var ps []Printer
	for _, l := range Lines(out) {
		f := strings.Split(l, "\t")
		if len(f) != 7 || f[0] == "" {
			continue
		}
		ps = append(ps, Printer{Name: f[0], Driver: f[1], Port: f[2], Share: f[3],
			Shared: f[4] == "1", Default: f[5] == "1", Offline: f[6] == "1"})
	}
	return ps
}

// Lines: các dòng không trống.
func Lines(s string) []string {
	var out []string
	for _, l := range strings.Split(strings.TrimPrefix(s, "\ufeff"), "\n") {
		if l = strings.TrimRight(l, "\r"); strings.TrimSpace(l) != "" {
			out = append(out, l)
		}
	}
	return out
}
