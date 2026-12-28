package main

// ⚡ Lấy tem nhanh (2.120.2): 1 Chrome ẩn mở sẵn, dàn trang tem GHN rồi vẽ ra ảnh ngay trong đó, không mở Chrome cho từng tem,
// không ghi tem ra đĩa. Để không quá tabIdle thì tự đóng cho nhẹ máy. Hỏng thì quay về cách mở từng lần (intem_trang.go).

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	tabIdle = 10 * time.Minute
	tabWait = 25 * time.Second // cả 1 tem
)

var tab struct { // 1 việc 1 lúc
	sync.Mutex
	c      *cdp
	draw   string // thẻ vẽ, đã nạp pdf.js
	idle   *time.Timer
	closed bool // bot đang dừng
}

func tabDir() string { return filepath.Join(exeDir, "inprofile-tem") }

// tabUp: có Chrome sẵn sàng (giữ tab).
func tabUp() error {
	if tab.closed {
		return errors.New("bot đang dừng")
	}
	if tab.idle != nil {
		tab.idle.Stop()
	}
	tab.idle = time.AfterFunc(tabIdle, func() { tabDrop(false) })
	if tab.c != nil {
		return nil
	}
	bin := browserPath()
	if bin == "" {
		return errors.New("máy kho không có Chrome hay Edge")
	}
	js, err := pdfjsCode()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(tabDir(), 0o700); err != nil {
		return err
	}
	c, err := cdpStart(bin, tabDir())
	if err != nil {
		return err
	}
	c.limit(tabWait)
	_, s, err := c.open()
	for _, code := range js {
		if err == nil {
			err = c.eval(s, code+"\n;0", nil)
		}
	}
	if err != nil {
		c.close()
		return err
	}
	tab.c, tab.draw = c, s
	return nil
}

func tabDropLocked() {
	if tab.c != nil {
		tab.c.close()
		tab.c = nil
	}
}

// tabDrop: đóng Chrome. last = bot dừng hẳn, đừng mở lại.
func tabDrop(last bool) {
	tab.Lock()
	defer tab.Unlock()
	tab.closed = tab.closed || last
	if tab.idle != nil {
		tab.idle.Stop()
	}
	tabDropLocked()
}

// tabLoop: dọn Chrome sót từ lần chạy trước, bot dừng thì đóng Chrome theo.
func tabLoop(stop <-chan struct{}) {
	tab.Lock()
	tab.closed = false
	if tab.c == nil {
		cdpKill(tabDir())
	}
	tab.Unlock()
	<-stop
	tabDrop(true)
}

// tabWarm: có người gửi mã thì mở Chrome sẵn, lúc bấm in khỏi đợi.
func tabWarm() {
	if browserPath() == "" || !tab.TryLock() { // đang bận tức là đã mở
		return
	}
	safeGo("mở sẵn Chrome lấy tem", func() {
		defer tab.Unlock()
		if err := tabUp(); err != nil {
			logf("[in] Mở sẵn Chrome: %v", err)
		}
	})
}

// tabQuiet: trang tem không được mở hộp thoại, nếu không Chrome đứng đợi người bấm.
const tabQuiet = `window.print=()=>{};window.alert=()=>{};window.confirm=()=>true;window.prompt=()=>null`

// tabReady: đợi chữ, hình, mã vạch vẽ xong: trang không đổi trong 2 nhịp liền.
const tabReady = `(async()=>{const nap=t=>new Promise(r=>setTimeout(r,t));if(document.fonts)await document.fonts.ready;
let last='',same=0;for(let i=0;i<120&&same<2;i++){const now=document.body.innerHTML.length+'|'+document.body.scrollHeight+'|'+[...document.images].filter(x=>x.complete).length;
const ok=[...document.images].every(x=>x.complete);same=ok&&now===last?same+1:0;last=now;if(same<2)await nap(40)}return true})()`

// tabDrawJS: vẽ mọi trang PDF ra PNG.
const tabDrawJS = `(async()=>{const b=Uint8Array.from(atob('%s'),c=>c.charCodeAt(0)),d=await pdfjsLib.getDocument({data:b,isEvalSupported:false}).promise,out=[];
let W=0,H=0;if(d.numPages>%d)throw new Error(d.numPages+' trang');
for(let i=1;i<=d.numPages;i++){const p=await d.getPage(i),o=p.getViewport({scale:1});if(i>1&&(o.width!==W||o.height!==H))throw new Error('các trang khác khổ');W=o.width;H=o.height;
if(Math.max(W,H)>%f)throw new Error('khổ quá lớn');const v=p.getViewport({scale:%f}),c=document.createElement('canvas');c.width=Math.round(v.width);c.height=Math.round(v.height);
await p.render({canvasContext:c.getContext('2d'),viewport:v,intent:'print'}).promise;out.push(c.toDataURL('image/png').split(',')[1])}
await d.destroy();return{w:W,h:H,p:out}})()`

// tabSheets: các trang tem GHN thành ảnh, kèm khổ giấy (mm).
func tabSheets(link string) (out []image.Image, w, h float64, err error) {
	tab.Lock()
	defer tab.Unlock()
	old, start := tab.c != nil, time.Now()
	if out, w, h, err = tabTry(link); err != nil && old && time.Since(start) < tabWait/2 { // Chrome mở từ lâu có thể đã chết: mở lại, thử thêm 1 lần
		tabDropLocked()
		out, w, h, err = tabTry(link)
	}
	if err != nil {
		tabDropLocked()
	}
	return out, w, h, err
}

func tabTry(link string) (out []image.Image, w, h float64, err error) {
	if err = tabUp(); err != nil {
		return
	}
	c := tab.c
	c.limit(tabWait)
	start := time.Now()
	target, s, err := c.open()
	if err != nil {
		return
	}
	pdf, err := tabPDF(c, s, link)
	if err != nil {
		return
	}
	c.shut(target, s)
	mid := time.Now()
	var r struct {
		W, H float64
		P    []string
	}
	if err = c.eval(tab.draw, fmt.Sprintf(tabDrawJS, pdf, trangMax, trangMaxMM*ptPerMM, trangCSS*2/ptPerMM), &r); err != nil {
		return
	}
	for _, p := range r.P {
		b, err := base64.StdEncoding.DecodeString(p)
		if err != nil {
			return nil, 0, 0, err
		}
		img, err := png.Decode(bytes.NewReader(b))
		if err != nil {
			return nil, 0, 0, err
		}
		out = append(out, toGray(img))
	}
	logf("[in] Lấy tem: mở trang %.1f giây, vẽ %.1f giây", mid.Sub(start).Seconds(), time.Since(mid).Seconds())
	return out, r.W / ptPerMM, r.H / ptPerMM, nil
}

// tabPDF: mở trang tem trong thẻ s, dàn trang như lúc in. Trả PDF dạng base64.
func tabPDF(c *cdp, s, link string) (string, error) {
	if _, err := c.call(s, "Page.enable", nil); err != nil {
		return "", err
	}
	if _, err := c.call(s, "Page.addScriptToEvaluateOnNewDocument", map[string]any{"source": tabQuiet}); err != nil {
		return "", err
	}
	delete(c.seen, s+"|Page.loadEventFired") // của thẻ trống
	b, err := c.call(s, "Page.navigate", map[string]any{"url": link})
	if err != nil {
		return "", err
	}
	var nav struct {
		Err string `json:"errorText"`
	}
	if _ = json.Unmarshal(b, &nav); nav.Err != "" {
		return "", errors.New("không mở được trang tem: " + nav.Err)
	}
	if err := c.wait(s, "Page.loadEventFired"); err != nil {
		return "", err
	}
	if err := c.eval(s, tabReady, nil); err != nil {
		return "", err
	}
	const inch = trangPaper / 25.4 // trang không ghi khổ thì dùng khổ giấy của máy in, như hộp thoại in
	b, err = c.call(s, "Page.printToPDF", map[string]any{"preferCSSPageSize": true, "printBackground": true, "paperWidth": inch, "paperHeight": inch,
		"marginTop": 0, "marginBottom": 0, "marginLeft": 0, "marginRight": 0})
	if err != nil {
		return "", err
	}
	var p struct {
		Data string `json:"data"`
	}
	if err := json.Unmarshal(b, &p); err != nil || p.Data == "" || strings.ContainsAny(p.Data, "'\\") {
		return "", errors.New("Chrome không trả trang in")
	}
	return p.Data, nil
}
