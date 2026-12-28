package main

// 📄 Tem in theo đúng cách chia trang của GHN (2.120.0): Chrome chạy ẩn dàn trang tem như lúc bấm in trên web GHN, ra mấy
// trang thì in bấy nhiêu tờ. Bot không đếm kiện, không đoán chỗ cắt. Trang nào không giống 1 tờ tem (GHN không ngắt trang,
// nội dung tràn…) thì bỏ hết, quay về cách chụp rồi cắt ở intem_to.go.
// Lõi thuần: pdfPages, oneSheet.

import (
	"bytes"
	"compress/gzip"
	"context"
	"embed"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	ptPerMM    = 72 / 25.4
	trangCSS   = 8         // điểm CSS cho 1 mm: tờ 80 mm = 640, chụp gấp đôi = 1280
	trangMaxMM = 300       // trang to hơn A4 thì không phải trang tem
	trangMax   = 60        // nhiều trang hơn thì có gì đó sai
	trangShotH = 6400      // 1 lần chụp cao tới đây, nhiều trang thì chụp nhiều lần
	trangRoom  = 200       // Chrome có bản tính cả viền cửa sổ vào chiều cao
	trangMark  = 8         // vạch đen dưới cùng: có vạch là đã vẽ xong hết
	trangLow   = .6        // tờ tem thấp hơn bấy nhiêu lần bề ngang là mẩu tràn trang
	trangSame  = .85       // các tờ của 1 đơn rộng gần bằng nhau
	trangPaper = 80        // khổ giấy của máy in (mm)
	trangFails = 3         // hỏng liền mấy đơn thì nghỉ thử, khỏi làm chậm từng tem
	trangRest  = time.Hour // … trong bấy lâu
)

//go:embed pdfjs/pdf.min.js.bin pdfjs/pdf.worker.min.js.bin
var pdfjsFS embed.FS

var pdfjsCode = sync.OnceValues(func() (out []string, err error) {
	for _, f := range []string{"pdf.worker", "pdf"} { // có sẵn worker trong trang thì pdf.js chạy luôn, không cần tải tệp
		z, err := pdfjsFS.Open("pdfjs/" + f + ".min.js.bin")
		if err != nil {
			return nil, err
		}
		r, err := gzip.NewReader(z)
		if err != nil {
			return nil, err
		}
		b, err := io.ReadAll(r)
		if err != nil {
			return nil, err
		}
		out = append(out, string(b))
	}
	return out, nil
})

var (
	pdfPageRe = regexp.MustCompile(`/Type\s*/Page\b`)
	pdfBoxRe  = regexp.MustCompile(`/MediaBox\s*\[\s*0\s+0\s+([\d.]+)\s+([\d.]+)\s*\]`)
)

// pdfPages: thuần — số trang và khổ (mm) của tệp PDF do Chrome xuất.
func pdfPages(pdf []byte) (n int, w, h float64, err error) {
	n = len(pdfPageRe.FindAll(pdf, -1))
	box := pdfBoxRe.FindAllSubmatch(pdf, -1)
	if n == 0 || len(box) == 0 {
		return 0, 0, 0, errors.New("không đọc được số trang")
	}
	for _, m := range box {
		if string(m[1]) != string(box[0][1]) || string(m[2]) != string(box[0][2]) {
			return 0, 0, 0, errors.New("các trang khác khổ nhau")
		}
	}
	w, _ = strconv.ParseFloat(string(box[0][1]), 64)
	h, _ = strconv.ParseFloat(string(box[0][2]), 64)
	w, h = w/ptPerMM, h/ptPerMM
	if n > trangMax || w < 20 || h < 20 || w > trangMaxMM || h > trangMaxMM {
		return 0, 0, 0, fmt.Errorf("%d trang khổ %.0f × %.0f mm, không giống tem", n, w, h)
	}
	return n, w, h, nil
}

// paperSize: thuần — trang đúng khổ giấy: in nguyên trang, giữ lề GHN đã chừa. Cắt lề rồi phóng ra thì dòng đầu sát mép giấy, dễ mất.
func paperSize(w, h float64) bool {
	near := func(v float64) bool { return v > trangPaper-2 && v < trangPaper+2 }
	return near(w) && near(h)
}

// oneSheet: thuần — mỗi ảnh có đúng là 1 tờ tem không: gần vuông, rộng như nhau.
func oneSheet(l []image.Rectangle) error {
	wide := 0
	for _, r := range l {
		wide = max(wide, r.Dx())
	}
	for i, r := range l {
		if k := float64(r.Dy()) / float64(r.Dx()); k > sheetTall || k < trangLow || float64(r.Dx()) < trangSame*float64(wide) {
			return fmt.Errorf("trang %d/%d không giống 1 tờ tem (%d × %d)", i+1, len(l), r.Dx(), r.Dy())
		}
	}
	return nil
}

// pagePDF: cho Chrome dàn trang tem như lúc in, lấy tệp PDF. Tệp tạm xoá ngay.
var pagePDF = func(link string) ([]byte, error) { // test thay được
	bin := browserPath()
	if bin == "" {
		return nil, errors.New("máy kho không có Chrome hay Edge")
	}
	snapPageMu.Lock()
	defer snapPageMu.Unlock()
	out := filepath.Join(os.TempDir(), fmt.Sprintf("ghn-tem-%d.pdf", time.Now().UnixNano()))
	defer os.Remove(out)
	ctx, cancel := context.WithTimeout(context.Background(), snapTimeout)
	defer cancel()
	args := append([]string{"--headless=new", "--disable-gpu", "--user-data-dir=" + filepath.Join(exeDir, "inprofile-snap"), "--no-first-run",
		"--virtual-time-budget=5000", "--no-pdf-header-footer", "--print-to-pdf=" + out}, append(snapExtra, link)...)
	if err := exec.CommandContext(ctx, bin, args...).Run(); err != nil {
		return nil, fmt.Errorf("chia trang lỗi: %v", err)
	}
	return os.ReadFile(out)
}

// trangHTML: trang vẽ các trang PDF from…to (đếm từ 1) xếp dọc, mỗi trang đúng w×h điểm CSS, cuối cùng là vạch đen báo xong.
func trangHTML(pdf []byte, from, to, w, h int) (string, error) {
	js, err := pdfjsCode()
	if err != nil {
		return "", err
	}
	return `<!doctype html><meta charset="utf-8"><style>body{margin:0;background:#fff}canvas{display:block}</style><body><script>` + strings.Join(js, "</script><script>") + `</script>` +
		fmt.Sprintf(`<script>(async()=>{const b=Uint8Array.from(atob('%s'),c=>c.charCodeAt(0)),d=await pdfjsLib.getDocument({data:b,isEvalSupported:false}).promise,W=%d,H=%d;
for(let i=%d;i<=%d;i++){const p=await d.getPage(i),v=p.getViewport({scale:W*2/p.getViewport({scale:1}).width}),c=document.createElement('canvas');
c.width=W*2;c.height=H*2;c.style.width=W+'px';c.style.height=H+'px';document.body.append(c);
await p.render({canvasContext:c.getContext('2d'),viewport:v,intent:'print'}).promise}
const e=document.createElement('div');e.style.cssText='height:%dpx;background:#000';document.body.append(e)})()</script>`,
			base64.StdEncoding.EncodeToString(pdf), w, h, from, to, trangMark), nil
}

// trangDraw: vẽ mọi trang thành ảnh.
func trangDraw(pdf []byte, n int, wmm, hmm float64) (out []image.Image, err error) {
	w, h := int(wmm*trangCSS+.5), int(hmm*trangCSS+.5)
	per := max(trangShotH/h, 1)
	for from := 1; from <= n; from += per {
		to := min(from+per-1, n)
		l, err := trangShot(pdf, from, to, w, h)
		if err != nil {
			return nil, err
		}
		out = append(out, l...)
	}
	return out, nil
}

func trangShot(pdf []byte, from, to, w, h int) (out []image.Image, err error) {
	doc, err := trangHTML(pdf, from, to, w, h)
	if err != nil {
		return nil, err
	}
	page := filepath.Join(os.TempDir(), fmt.Sprintf("ghn-trang-%d.html", time.Now().UnixNano()))
	defer os.Remove(page)
	if err := os.WriteFile(page, []byte(doc), 0o600); err != nil {
		return nil, err
	}
	all := (to - from + 1) * h
	raw, err := snapPage(fileURL(page), w, all+trangMark+trangRoom)
	if err != nil {
		return nil, err
	}
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, errors.New("ảnh trang tem hỏng")
	}
	b := img.Bounds()
	if b.Dx() < 2*w || b.Dy() < 2*(all+trangMark) || grayAt(img, b.Min.X+w, b.Min.Y+2*all+trangMark) >= snapWhiteness {
		return nil, errors.New("chưa vẽ xong các trang tem")
	}
	for i := 0; i <= to-from; i++ {
		s := image.NewGray(image.Rect(0, 0, 2*w, 2*h))
		draw.Draw(s, s.Bounds(), img, image.Pt(b.Min.X, b.Min.Y+2*h*i), draw.Src)
		out = append(out, s)
	}
	return out, nil
}

// ghnSheets: các tờ tem đúng như GHN chia trang. Chrome mở sẵn trước, không được thì mở riêng cho tem này.
var ghnSheets = func(link string) ([]image.Image, error) { // test thay được
	l, w, h, err := tabSheets(link)
	if err != nil {
		logf("[in] Chrome mở sẵn không dùng được: %v", err)
		return slowSheets(link)
	}
	return pickSheets(l, w, h)
}

func slowSheets(link string) ([]image.Image, error) {
	pdf, err := pagePDF(link)
	if err != nil {
		return nil, err
	}
	n, w, h, err := pdfPages(pdf)
	if err != nil {
		return nil, err
	}
	l, err := trangDraw(pdf, n, w, h)
	if err != nil {
		return nil, err
	}
	return pickSheets(l, w, h)
}

// pickSheets: bỏ trang trắng, kiểm mỗi trang đúng là 1 tờ.
func pickSheets(l []image.Image, w, h float64) (out []image.Image, err error) {
	var box []image.Rectangle
	for _, p := range l {
		if in := inkBox(p); !in.Empty() { // trang trắng ở cuối: không có gì để in
			out, box = append(out, p), append(box, in)
		}
	}
	if len(out) == 0 {
		return nil, errBlankTem
	}
	if err := oneSheet(box); err != nil {
		return nil, err
	}
	if !paperSize(w, h) { // không phải khổ giấy của mình: lấy phần có chữ, phóng vừa giấy như trước
		for i := range out {
			out[i] = padWhite(out[i])
		}
	}
	logf("[in] GHN chia %d trang khổ %.0f × %.0f mm", len(out), w, h)
	return out, nil
}

var trangBad struct { // cách chia trang đang hỏng mấy lần liền
	sync.Mutex
	n     int
	until time.Time
}

// temSheets: mọi tờ của 1 tem. Ưu tiên cách chia trang của GHN, không được thì chụp rồi cắt.
func temSheets(link string, now time.Time) ([]image.Image, error) {
	trangBad.Lock()
	rest := now.Before(trangBad.until)
	trangBad.Unlock()
	if !rest {
		l, err := ghnSheets(link)
		trangBad.Lock()
		if err == nil {
			trangBad.n = 0
		} else if errors.Is(err, errBlankTem) { // GHN trả trang trắng: không phải lỗi của cách này
		} else if trangBad.n++; trangBad.n >= trangFails {
			trangBad.n, trangBad.until = 0, now.Add(trangRest)
		}
		trangBad.Unlock()
		if err == nil {
			return l, nil
		}
		logf("[in] Không chia trang theo GHN được, em tự cắt: %v", err)
	}
	img, err := temPage(link)
	if err != nil {
		return nil, err
	}
	l := sheetSplit(img)
	for i := range l {
		l[i] = padWhite(l[i])
	}
	logf("[in] Tự cắt được %d tờ", len(l))
	return l, nil
}
