package main

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"ghn-tele/drvpack"
	"ghn-tele/inproto"
)

const headMax = 4096

// receive: đọc câu trả lời RawWant, kiểm đủ và đúng, bung ra dir, tìm driver trong đó.
func receive(r io.Reader, dir, want string) (none drvpack.Found, err error) {
	b := bufio.NewReaderSize(r, headMax)
	line, err := b.ReadSlice('\n')
	var h inproto.DrvHead
	if err != nil || json.Unmarshal(line, &h) != nil {
		return none, errors.New("bot không trả lời")
	}
	if !h.OK {
		return none, errors.New(h.Msg)
	}
	if h.Size <= 0 || h.Size > drvpack.MaxZip {
		return none, errors.New("bộ driver có cỡ lạ")
	}
	file := filepath.Join(dir, "driver.zip")
	f, err := os.Create(file)
	if err != nil {
		return none, err
	}
	sum := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, sum), io.LimitReader(b, h.Size))
	if e := f.Close(); err == nil && e != nil {
		return none, e
	}
	if err != nil || n != h.Size {
		return none, errors.New("đứt giữa chừng, chạy lại tiện ích")
	}
	if hex.EncodeToString(sum.Sum(nil)) != h.Sum {
		return none, errors.New("dữ liệu bị sai, chạy lại tiện ích")
	}
	out := filepath.Join(dir, "driver")
	if err := drvpack.Unzip(file, out); err != nil {
		return none, err
	}
	_ = os.Remove(file)
	if found := drvpack.Find([]string{out}, want); found.Path != "" {
		return found, nil
	}
	return none, errors.New("bộ driver nhận được không có " + want)
}

const (
	logHead = 40 << 10 // phần đầu có các bước cài, phần cuối có lời của Windows
	logTail = 120 << 10
)

// trimLog: nhật ký dài quá thì bỏ khúc giữa.
func trimLog(s string) string {
	if len(s) <= logHead+logTail {
		return s
	}
	return strings.ToValidUTF8(s[:logHead]+"\n…\n"+s[len(s)-logTail:], "")
}

// sendReport: báo trước cho bot, bot sẵn sàng mới gửi nội dung. true = chủ app đã nhận.
func sendReport(c io.ReadWriter, r inproto.RawReport) bool {
	if _, err := io.WriteString(c, inproto.RawLog); err != nil {
		return false
	}
	d := json.NewDecoder(c)
	var a inproto.DrvHead
	if d.Decode(&a) != nil || !a.OK || json.NewEncoder(c).Encode(r) != nil {
		return false
	}
	a = inproto.DrvHead{}
	return d.Decode(&a) == nil && a.OK
}
