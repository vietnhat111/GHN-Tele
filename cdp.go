package main

// 🌐 Điều khiển Chrome chạy ẩn qua cổng gỡ lỗi của chính nó (DevTools), chỉ trong máy này: mở 1 lần, dùng cho nhiều tem.
// Gọi lần lượt từng lệnh, không có luồng riêng: gửi 1 lệnh rồi đọc tới khi thấy câu trả lời.

import (
	"bufio"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const (
	cdpPortFile = "DevToolsActivePort" // Chrome ghi cổng và đường dẫn vào tệp này trong hồ sơ
	cdpOpen     = 15 * time.Second     // chờ Chrome mở
	cdpMsgMax   = 256 << 20
)

type cdp struct {
	cmd  *exec.Cmd
	conn net.Conn
	r    *bufio.Reader
	id   int
	seen map[string]bool // phiên|sự kiện đã tới
}

// cdpAddr: cổng và đường dẫn trong tệp Chrome ghi ra.
func cdpAddr(dir string) (addr, path string, ok bool) {
	b, err := os.ReadFile(filepath.Join(dir, cdpPortFile))
	if err != nil {
		return "", "", false
	}
	port, path, ok := strings.Cut(strings.TrimSpace(string(b)), "\n")
	return "127.0.0.1:" + strings.TrimSpace(port), strings.TrimSpace(path), ok && strings.HasPrefix(strings.TrimSpace(path), "/")
}

// cdpDial: nối WebSocket tới Chrome đang chạy.
func cdpDial(addr, path string, wait time.Duration) (*cdp, error) {
	conn, err := net.DialTimeout("tcp", addr, wait)
	if err != nil {
		return nil, err
	}
	_ = conn.SetDeadline(time.Now().Add(wait))
	key := make([]byte, 16)
	_, _ = rand.Read(key)
	c := &cdp{conn: conn, r: bufio.NewReaderSize(conn, 64<<10), seen: map[string]bool{}}
	_, err = fmt.Fprintf(conn, "GET %s HTTP/1.1\r\nHost: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Version: 13\r\nSec-WebSocket-Key: %s\r\n\r\n",
		path, addr, base64.StdEncoding.EncodeToString(key))
	if err == nil {
		var resp *http.Response
		if resp, err = http.ReadResponse(c.r, nil); err == nil && resp.StatusCode != http.StatusSwitchingProtocols {
			err = fmt.Errorf("Chrome trả %s", resp.Status)
		}
	}
	if err != nil {
		conn.Close()
		return nil, err
	}
	return c, nil
}

// cdpStart: mở Chrome ẩn với hồ sơ dir rồi nối vào.
func cdpStart(bin, dir string) (*cdp, error) {
	cdpKill(dir)
	args := append([]string{"--headless=new", "--disable-gpu", "--user-data-dir=" + dir, "--no-first-run", "--no-default-browser-check",
		"--disable-extensions", "--remote-debugging-address=127.0.0.1", "--remote-debugging-port=0"}, append(snapExtra, "about:blank")...)
	cmd := exec.Command(bin, args...)
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	last := errors.New("Chrome không mở cổng")
	for end := time.Now().Add(cdpOpen); time.Now().Before(end); time.Sleep(30 * time.Millisecond) {
		addr, path, ok := cdpAddr(dir)
		if !ok {
			continue
		}
		c, err := cdpDial(addr, path, 5*time.Second)
		if err == nil {
			c.cmd = cmd
			return c, nil
		}
		last = err
	}
	_ = cmd.Process.Kill()
	_ = cmd.Wait()
	return nil, last
}

// cdpKill: đóng Chrome còn sót từ lần chạy trước (bot bị tắt ngang), nếu có.
func cdpKill(dir string) {
	if addr, path, ok := cdpAddr(dir); ok {
		if c, err := cdpDial(addr, path, time.Second); err == nil {
			c.close()
		}
	}
	_ = os.Remove(filepath.Join(dir, cdpPortFile))
}

// close: đóng hẳn Chrome.
func (c *cdp) close() {
	c.limit(2 * time.Second)
	_, _ = c.call("", "Browser.close", nil)
	c.conn.Close()
	if c.cmd == nil {
		return
	}
	done := make(chan struct{})
	go func() { _ = c.cmd.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		_ = c.cmd.Process.Kill()
		<-done
	}
}

func (c *cdp) limit(d time.Duration) { _ = c.conn.SetDeadline(time.Now().Add(d)) }

// call: gửi 1 lệnh, đợi trả lời. session rỗng = cả trình duyệt.
func (c *cdp) call(session, method string, params any) (json.RawMessage, error) {
	c.id++
	m := map[string]any{"id": c.id, "method": method}
	if session != "" {
		m["sessionId"] = session
	}
	if params != nil {
		m["params"] = params
	}
	b, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	if err := c.send(1, b); err != nil {
		return nil, err
	}
	for {
		r, err := c.next()
		if err != nil {
			return nil, fmt.Errorf("%s: %w", method, err)
		}
		if r.ID != c.id {
			continue
		}
		if r.Error.Message != "" {
			return nil, fmt.Errorf("%s: %s", method, r.Error.Message)
		}
		return r.Result, nil
	}
}

type cdpMsg struct {
	ID      int             `json:"id"`
	Method  string          `json:"method"`
	Session string          `json:"sessionId"`
	Result  json.RawMessage `json:"result"`
	Error   struct {
		Message string `json:"message"`
	} `json:"error"`
}

func (c *cdp) next() (m cdpMsg, err error) {
	b, err := c.recv()
	if err != nil {
		return m, err
	}
	if err = json.Unmarshal(b, &m); err == nil && m.Method != "" {
		c.seen[m.Session+"|"+m.Method] = true
	}
	return m, err
}

// wait: đợi sự kiện, có thể đã tới từ trước.
func (c *cdp) wait(session, method string) error {
	for !c.seen[session+"|"+method] {
		if _, err := c.next(); err != nil {
			return fmt.Errorf("đợi %s: %w", method, err)
		}
	}
	return nil
}

// eval: chạy đoạn mã, đợi xong, lấy giá trị vào out.
func (c *cdp) eval(session, code string, out any) error {
	b, err := c.call(session, "Runtime.evaluate", map[string]any{"expression": code, "awaitPromise": true, "returnByValue": true})
	if err != nil {
		return err
	}
	var r struct {
		Result struct {
			Value json.RawMessage `json:"value"`
		} `json:"result"`
		Bad *struct {
			Text string `json:"text"`
			Ex   struct {
				Desc string `json:"description"`
			} `json:"exception"`
		} `json:"exceptionDetails"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return err
	}
	if r.Bad != nil {
		return fmt.Errorf("trang báo lỗi: %s", truncate(r.Bad.Text+" "+r.Bad.Ex.Desc, 200))
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(r.Result.Value, out)
}

// open: mở thẻ trống mới.
func (c *cdp) open() (target, session string, err error) {
	var t struct {
		ID string `json:"targetId"`
	}
	b, err := c.call("", "Target.createTarget", map[string]any{"url": "about:blank"})
	if err == nil {
		err = json.Unmarshal(b, &t)
	}
	if err != nil {
		return "", "", err
	}
	var s struct {
		ID string `json:"sessionId"`
	}
	if b, err = c.call("", "Target.attachToTarget", map[string]any{"targetId": t.ID, "flatten": true}); err == nil {
		err = json.Unmarshal(b, &s)
	}
	return t.ID, s.ID, err
}

func (c *cdp) shut(target, session string) {
	_, _ = c.call("", "Target.closeTarget", map[string]any{"targetId": target})
	for k := range c.seen {
		if strings.HasPrefix(k, session+"|") {
			delete(c.seen, k)
		}
	}
}

// ---- khung WebSocket (RFC 6455)

func (c *cdp) send(op byte, b []byte) error {
	head := []byte{0x80 | op}
	switch n := len(b); {
	case n < 126:
		head = append(head, 0x80|byte(n))
	case n < 1<<16:
		head = binary.BigEndian.AppendUint16(append(head, 0x80|126), uint16(n))
	default:
		head = binary.BigEndian.AppendUint64(append(head, 0x80|127), uint64(n))
	}
	var mask [4]byte
	_, _ = rand.Read(mask[:])
	out := append(append(make([]byte, 0, len(head)+4+len(b)), head...), mask[:]...)
	for i, x := range b {
		out = append(out, x^mask[i&3])
	}
	_, err := c.conn.Write(out)
	return err
}

func (c *cdp) recv() (msg []byte, err error) {
	for {
		var h [2]byte
		if _, err := io.ReadFull(c.r, h[:]); err != nil {
			return nil, err
		}
		n := uint64(h[1] & 0x7f)
		switch n {
		case 126:
			var x [2]byte
			_, err = io.ReadFull(c.r, x[:])
			n = uint64(binary.BigEndian.Uint16(x[:]))
		case 127:
			var x [8]byte
			_, err = io.ReadFull(c.r, x[:])
			n = binary.BigEndian.Uint64(x[:])
		}
		if err != nil {
			return nil, err
		}
		if n+uint64(len(msg)) > cdpMsgMax || h[1]&0x80 != 0 {
			return nil, errors.New("khung dữ liệu lạ từ Chrome")
		}
		b := make([]byte, n)
		if _, err := io.ReadFull(c.r, b); err != nil {
			return nil, err
		}
		switch h[0] & 0xf {
		case 8:
			return nil, errors.New("Chrome đã đóng")
		case 9:
			if err := c.send(10, b); err != nil {
				return nil, err
			}
			continue
		case 10:
			continue
		}
		msg = append(msg, b...)
		if h[0]&0x80 != 0 {
			return msg, nil
		}
	}
}
