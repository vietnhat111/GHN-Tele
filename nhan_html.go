package main

// Vẽ nhãn chữ to thành trang HTML đen trắng 640×640 (6 kiểu) rồi chụp bằng Chrome ẩn như ảnh tem.
// Phông Anton + Be Vietnam Pro (giấy phép OFL, nhúng sẵn) nên máy kho không cần cài phông.

import (
	"bytes"
	"embed"
	"encoding/base64"
	"errors"
	"fmt"
	"html"
	"image"
	"image/draw"
	"image/png"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

//go:embed nhanfont/*.woff2
var nhanFonts embed.FS

// nhanStyles: tên kiểu, đánh số từ 1.
var nhanStyles = []string{"Poster", "Nền đen", "Biển báo", "Con dấu", "Phiếu kho", "Vui vẻ"}

const (
	nhanSize  = 640 // cạnh nhãn trên trang (px)
	nhanWinW  = 700
	nhanWinH  = 900 // cao hơn nhãn: Chrome ẩn trừ mất phần thanh công cụ
	nhanScale = 2   // Chrome chụp phóng 2 lần
)

// Hình 100×100. currentColor = mực, var(--b) = nền.
var nhanIcons = map[string]string{
	"ly":    `<path d="M26 8h48l-5 34a20 20 0 0 1-15 15v22l18 8v5H28v-5l18-8V57a20 20 0 0 1-15-15z"/><path d="M56 8 46 24l11 8-8 14" fill="none" stroke="var(--b)" stroke-width="5"/>`,
	"chong": `<rect x="26" y="56" width="48" height="36" rx="3"/><rect x="33" y="28" width="34" height="24" rx="3" fill="none" stroke="currentColor" stroke-width="5"/><path d="M50 4v14m-8-7 8 8 8-8" fill="none" stroke="currentColor" stroke-width="5"/><path d="M14 14 86 86" stroke="var(--b)" stroke-width="14"/><path d="M14 14 86 86" stroke="currentColor" stroke-width="7"/>`,
	"kenh":  `<rect x="24" y="30" width="52" height="42" rx="3"/><path d="M44 30h12v16l-6-4-6 4z" fill="var(--b)"/><path d="M8 84h84M18 76 8 84l10 8M82 76l10 8-10 8M8 72V30M92 72V30" fill="none" stroke="currentColor" stroke-width="5"/>`,
	"cho":   `<path d="M24 6h52v9H24zM24 85h52v9H24z"/><path d="M30 17h40c0 18-10 24-15 33 5 9 15 15 15 33H30c0-18 10-24 15-33-5-9-15-15-15-33z" fill="none" stroke="currentColor" stroke-width="5"/><path d="M38 80c2-10 9-10 12-18 3 8 10 8 12 18zM40 32h20l-10 14z"/>`,
	"ke":    `<path d="M12 8h7v84h-7zM81 8h7v84h-7zM12 34h76v7H12zM12 68h76v7H12z"/><path d="M26 16h18v16H26zM50 22h22v10H50zM28 48h24v18H28zM58 52h14v14H58z"/>`,
	"xe":    `<path d="M4 26h52v42H4zM60 38h18l16 16v14H60z"/><path d="M66 44h9l9 10H66z" fill="var(--b)"/><circle cx="22" cy="72" r="11" stroke="var(--b)" stroke-width="4"/><circle cx="76" cy="72" r="11" stroke="var(--b)" stroke-width="4"/>`,
	"hoan":  `<rect x="34" y="44" width="50" height="42" rx="3"/><path d="M53 44h12v14l-6-4-6 4z" fill="var(--b)"/><path d="M84 30H26q-14 0-14 14v14M12 60" fill="none" stroke="currentColor" stroke-width="8"/><path d="M0 52h24L12 68zM70 14v32L92 30z"/>`,
	"gap":   `<path d="M60 4 20 56h24l-8 40 44-56H54z"/>`,
	"cam":   `<circle cx="50" cy="50" r="40" fill="none" stroke="currentColor" stroke-width="11"/><path d="M22 22 78 78" stroke="currentColor" stroke-width="11"/>`,
	"hop":   `<path d="M50 6 90 24v50L50 94 10 74V24z"/><path d="M12 25 50 43l38-18M50 43v50M31 15l38 18v14" fill="none" stroke="var(--b)" stroke-width="5"/>`,
}

func nhanIcon(key string, x, y, size int, ink, back string) string {
	return fmt.Sprintf(`<g transform="translate(%d %d) scale(%g)" style="color:%s;--b:%s" fill="%s">%s</g>`,
		x, y, float64(size)/100, ink, back, ink, nhanIcons[key])
}

// nhanText: chữ nhỏ 1 dòng; dài quá w thì tự thu lại (w = 0: không giới hạn).
func nhanText(x, y, size, w int, anchor, ink, s string) string {
	if s == "" {
		return ""
	}
	return fmt.Sprintf(`<text class="s" data-w="%d" x="%d" y="%d" font-size="%d" text-anchor="%s" fill="%s">%s</text>`,
		w, x, y, size, anchor, ink, html.EscapeString(s))
}

// nhanBig: chữ to, tự chọn cỡ và số dòng để đầy khung.
func nhanBig(x, y, w, h int, ink, s string) string {
	return fmt.Sprintf(`<g class="big" data-x="%d" data-y="%d" data-w="%d" data-h="%d" fill="%s">%s</g>`, x, y, w, h, ink, html.EscapeString(s))
}

func nhanCap(l nhanLabel) string {
	return strings.Trim(strings.Join(l.Cap[:], " · "), " ·")
}

func nhanBody(l nhanLabel, style int, now time.Time) string {
	const k, w = "#000", "#fff"
	stamp := now.Format("15:04 · 02/01")
	switch style {
	case 2:
		return `<rect x="24" y="24" width="592" height="592" rx="30"/>` + nhanIcon(l.Icon, 264, 40, 112, w, k) +
			nhanBig(52, 168, 536, 360, w, l.Big) + nhanText(320, 584, 38, 540, "middle", w, nhanCap(l))
	case 3:
		if l.Warn {
			return `<path d="M320 34 L560 440 Q572 462 546 462 H94 Q68 462 80 440 Z" fill="none" stroke="#000" stroke-width="22" stroke-linejoin="round"/>` +
				nhanIcon(l.Icon, 222, 205, 220, k, w) + nhanBig(30, 484, 580, 132, k, l.Big)
		}
		return `<rect x="122" y="36" width="396" height="396" rx="44" fill="none" stroke="#000" stroke-width="22"/>` +
			nhanIcon(l.Icon, 200, 114, 240, k, w) + nhanBig(30, 456, 580, 160, k, l.Big)
	case 4:
		return `<g transform="rotate(-9 320 320)"><circle cx="320" cy="320" r="282" fill="none" stroke="#000" stroke-width="12"/><circle cx="320" cy="320" r="208" fill="none" stroke="#000" stroke-width="5"/>` +
			`<defs><path id="u" d="M87 320a233 233 0 0 1 466 0"/><path id="d" d="M64 320a256 256 0 0 0 512 0"/></defs>` +
			`<text class="r s" data-w="440" font-size="35"><textPath href="#u" startOffset="50%">` + html.EscapeString(nhanCap(l)) + `</textPath></text>` +
			`<text class="r" font-size="35"><textPath href="#d" startOffset="50%">` + nhanKho + ` · HUẾ</textPath></text>` +
			`<rect x="20" y="222" width="600" height="196" rx="16" fill="#fff" stroke="#000" stroke-width="12"/>` + nhanBig(48, 242, 544, 156, k, l.Big) + `</g>`
	case 5:
		s := `<rect x="26" y="26" width="588" height="588" rx="14" fill="none" stroke="#000" stroke-width="6"/><path d="M26 112h588M26 398h588M26 548h588M196 26v86" stroke="#000" stroke-width="5"/>` +
			nhanBig(44, 42, 134, 54, k, "NHÃN") + nhanText(405, 82, 34, 380, "middle", k, nhanKho) + nhanBig(50, 128, 540, 254, k, l.Big) +
			nhanText(320, 594, 28, 540, "middle", k, "In "+now.Format("15:04 · 02/01/2006"))
		for i, t := range nhanTicks {
			x, y := 56+284*(i/2), 418+62*(i%2)
			s += fmt.Sprintf(`<rect x="%d" y="%d" width="38" height="38" rx="6" fill="none" stroke="#000" stroke-width="5"/>`, x, y) + nhanText(x+54, y+31, 30, 0, "start", k, t)
			for _, on := range l.Tick {
				if on == i {
					s += fmt.Sprintf(`<path d="M%d %dl9 10 16-22" fill="none" stroke="#000" stroke-width="7"/>`, x+7, y+19)
				}
			}
		}
		return s
	case 6:
		return nhanBox(l.Mood) + nhanBig(40, 352, 560, 196, k, l.Big) + nhanText(320, 602, 38, 580, "middle", k, l.Say)
	}
	top := `<path d="M30 236h580" stroke="#000" stroke-width="7"/>`
	iconY, bigY := 72, 256
	if l.Warn {
		top = `<defs><pattern id="h" width="44" height="44" patternUnits="userSpaceOnUse" patternTransform="rotate(35)"><rect width="23" height="44"/></pattern></defs><rect x="30" y="28" width="580" height="32" rx="6" fill="url(#h)"/>`
		iconY, bigY = 76, 220
	}
	capY := iconY + 50
	if l.Cap[1] == "" {
		capY += 26
	}
	return top + nhanIcon(l.Icon, 40, iconY, 124, k, w) + nhanText(190, capY, 40, 420, "start", k, l.Cap[0]) + nhanText(190, capY+48, 40, 420, "start", k, l.Cap[1]) +
		nhanBig(30, bigY, 580, 562-bigY, k, l.Big) + `<path d="M30 578h580" stroke="#000" stroke-width="4"/>` +
		nhanText(34, 612, 24, 0, "start", k, nhanKho) + nhanText(606, 612, 24, 0, "end", k, stamp)
}

// nhanBox: thùng hàng có mặt mũi.
func nhanBox(mood string) string {
	brow, mouth, eyes := `M236 190q18-16 34-6M404 190q-18-16-34-6`, `M294 270q26 26 52 0`,
		`<circle cx="262" cy="226" r="20"/><circle cx="378" cy="226" r="20"/><circle cx="269" cy="219" r="7" fill="#fff"/><circle cx="385" cy="219" r="7" fill="#fff"/>`
	switch mood {
	case "buon":
		mouth = `M296 292q24-22 48 0`
		eyes += `<path d="M238 258q-16 24 0 34q16-10 0-34M402 258q-16 24 0 34q16-10 0-34"/>`
	case "ngu":
		brow, mouth = `M242 226q20 18 40 0M358 226q20 18 40 0`, `M308 278h24`
		eyes = `<g font-size="44"><text x="470" y="150">z</text><text x="500" y="112" font-size="58">Z</text></g>`
	}
	return `<g transform="translate(0 -52)"><g fill="none" stroke="#000" stroke-width="9" stroke-linecap="round" stroke-linejoin="round"><path d="M190 128h260v212H190z"/>` +
		`<path d="M190 128l-52-46h108l74 46 74-46h108l-52 46"/><path d="M190 232c-40 0-60 18-62 52M450 232c40 0 60 18 62 52M258 340v34M382 340v34M240 376h28M372 376h28"/>` +
		`<path d="` + mouth + `"/><path d="` + brow + `" stroke-width="7"/></g>` + eyes + `</g>`
}

const nhanLatin, nhanViet = "U+0-FF,U+131,U+152-153,U+2000-206F,U+20AC,U+2122,U+2190-2193", "U+102-103,U+110-111,U+128-129,U+168-169,U+1A0-1A1,U+1AF-1B0,U+300-309,U+323,U+1EA0-1EF9,U+20AB"

var nhanCSS = sync.OnceValue(func() string {
	var b strings.Builder
	for _, f := range [][4]string{{"An", "400", "anton-latin", nhanLatin}, {"An", "400", "anton-vietnamese", nhanViet},
		{"Be", "700", "bevn-latin", nhanLatin}, {"Be", "700", "bevn-vietnamese", nhanViet}} {
		data, _ := nhanFonts.ReadFile("nhanfont/" + f[2] + ".woff2")
		fmt.Fprintf(&b, "@font-face{font-family:%s;font-weight:%s;src:url(data:font/woff2;base64,%s) format('woff2');unicode-range:%s}\n",
			f[0], f[1], base64.StdEncoding.EncodeToString(data), f[3])
	}
	return b.String()
})

// nhanFit: chữ to thử mọi cách ngắt 1–3 dòng, chọn cách cho cỡ lớn nhất (thêm dòng phải to hơn hẳn mới đáng); đo theo nét mực thật, kể cả dấu.
const nhanFit = `<script>(async()=>{const all='AĂÂBCDĐEÊGHIKLMNOÔƠPQRSTUƯVXYẾỀỆỄỞỠỢỦỨỰ0123456789';
await Promise.all([document.fonts.load('400 100px An',all),document.fonts.load('700 100px Be',all)]);
const c=document.createElement('canvas').getContext('2d');c.font='400 100px An, Be, sans-serif';const gap=14;
document.querySelectorAll('.big').forEach(g=>{const t=g.textContent.trim(),w=t.split(/\s+/),d=g.dataset,X=+d.x,Y=+d.y,W=+d.w,H=+d.h;
const opts=[[t]];for(let i=1;i<w.length;i++){const a=w.slice(0,i).join(' ');opts.push([a,w.slice(i).join(' ')]);
for(let j=i+1;j<w.length;j++)opts.push([a,w.slice(i,j).join(' '),w.slice(j).join(' ')])}
let best=null;for(const o of opts){const m=o.map(x=>c.measureText(x)),wid=Math.max(...m.map(x=>x.actualBoundingBoxLeft+x.actualBoundingBoxRight));
const h=m.reduce((q,x)=>q+x.actualBoundingBoxAscent+x.actualBoundingBoxDescent,0)+gap*(o.length-1),k=Math.min(W/wid,H/h);
const q=k*(1-.12*(o.length-1));if(!best||q>best.q)best={o,m,k,h,q}}
let y=Y+(H-best.h*best.k)/2;g.textContent='';best.o.forEach((x,i)=>{const m=best.m[i],e=document.createElementNS('http://www.w3.org/2000/svg','text');
y+=m.actualBoundingBoxAscent*best.k;e.textContent=x;e.setAttribute('font-size',100*best.k);e.setAttribute('y',y);
e.setAttribute('x',X+W/2-(m.actualBoundingBoxRight-m.actualBoundingBoxLeft)*best.k/2);g.append(e);y+=(m.actualBoundingBoxDescent+gap)*best.k})});
document.querySelectorAll('.s').forEach(e=>{const w=+e.dataset.w,l=e.getComputedTextLength();if(w&&l>w)e.setAttribute('font-size',e.getAttribute('font-size')*w/l)})})()</script>`

func nhanHTML(l nhanLabel, style int, now time.Time) string { return nhanPage(nhanBody(l, style, now)) }

// nhanPage: hình SVG 640×640 → trang HTML có phông.
func nhanPage(body string) string {
	return `<!doctype html><meta charset="utf-8"><style>` + nhanCSS() +
		`body{margin:0;background:#fff}svg{display:block;--b:#fff}text{font-family:Be,sans-serif;font-weight:700}.big text{font-family:An,Be,sans-serif;font-weight:400}.r{letter-spacing:2px;text-anchor:middle}</style>` +
		fmt.Sprintf(`<svg width="%d" height="%d" viewBox="0 0 %d %d">`, nhanSize, nhanSize, nhanSize, nhanSize) + body + `</svg>` + nhanFit
}

var nhanSnap = func(link string) ([]byte, error) { return snapPage(link, nhanWinW, nhanWinH) } // test thay được

// nhanRender: nhãn → ảnh PNG vuông. Gọi khi đang giữ intemMu (Chrome ẩn dùng chung 1 hồ sơ).
func nhanRender(l nhanLabel, style int, now time.Time) ([]byte, error) {
	return nhanShoot(nhanHTML(l, style, now))
}

func nhanShoot(doc string) ([]byte, error) {
	page := filepath.Join(os.TempDir(), fmt.Sprintf("ghn-nhan-%d.html", time.Now().UnixNano()))
	if err := os.WriteFile(page, []byte(doc), 0o600); err != nil {
		return nil, err
	}
	defer os.Remove(page)
	raw, err := nhanSnap(fileURL(page))
	if err != nil {
		return nil, err
	}
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, errors.New("ảnh nhãn hỏng")
	}
	side := nhanSize * nhanScale
	if b := img.Bounds(); b.Dx() < side || b.Dy() < side {
		return nil, fmt.Errorf("ảnh nhãn bị thiếu (%d×%d)", b.Dx(), b.Dy())
	}
	out := image.NewGray(image.Rect(0, 0, side, side))
	draw.Draw(out, out.Bounds(), img, img.Bounds().Min, draw.Src)
	var buf bytes.Buffer
	err = png.Encode(&buf, out)
	return buf.Bytes(), err
}

func fileURL(path string) string {
	p := filepath.ToSlash(path)
	if !strings.HasPrefix(p, "/") { // C:/…
		p = "/" + p
	}
	return (&url.URL{Scheme: "file", Path: p}).String()
}
