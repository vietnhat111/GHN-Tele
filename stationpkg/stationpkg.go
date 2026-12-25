// Package stationpkg: gói bản mới của trạm in — nằm sẵn trong bot, có chữ ký của khoá phát hành.
// Trạm in tự kiểm chữ ký: lộ mã ghép nối cũng không ai đẩy được chương trình lạ sang máy đó.
package stationpkg

import (
	"bytes"
	"compress/gzip"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// PubKey: khoá công khai phát hành (dùng chung với bản cập nhật của bot).
const PubKey = "1kJod0de0yJ3CiQ/3oesPFQgwmAKxApSgJ9sNNVOUlM="

const maxExe = 32 << 20

// Pack: 1 bản trạm in đã nén + chữ ký.
type Pack struct {
	Version string `json:"version"`
	Sig     []byte `json:"sig"`
	Gz      []byte `json:"-"`
}

// payload: khác tiền tố với bản cập nhật của bot → không lấy gói này giả làm gói kia được.
func payload(ver string, exe []byte) []byte {
	sum := sha256.Sum256(exe)
	return []byte("ghn-tele:tram-in:ban-moi:v1\n" + ver + "\n" + hex.EncodeToString(sum[:]))
}

// Make: nén và ký (máy phát hành).
func Make(priv ed25519.PrivateKey, ver string, exe []byte) (Pack, error) {
	if _, err := parse(ver); err != nil {
		return Pack{}, err
	}
	var buf bytes.Buffer
	w, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if err != nil {
		return Pack{}, err
	}
	if _, err := w.Write(exe); err != nil {
		return Pack{}, err
	}
	if err := w.Close(); err != nil {
		return Pack{}, err
	}
	return Pack{ver, ed25519.Sign(priv, payload(ver, exe)), buf.Bytes()}, nil
}

// Open: giải nén, kiểm chữ ký → tệp chạy.
func Open(p Pack, pubB64 string) ([]byte, error) {
	pub, err := base64.StdEncoding.DecodeString(pubB64)
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return nil, errors.New("khoá phát hành hỏng")
	}
	r, err := gzip.NewReader(bytes.NewReader(p.Gz))
	if err != nil {
		return nil, errors.New("gói bản mới hỏng")
	}
	exe, err := io.ReadAll(io.LimitReader(r, maxExe+1))
	if err != nil || len(exe) > maxExe {
		return nil, errors.New("gói bản mới hỏng")
	}
	if !ed25519.Verify(pub, payload(p.Version, exe), p.Sig) {
		return nil, errors.New("chữ ký bản mới không đúng, không cài")
	}
	return exe, nil
}

func parse(v string) (out [3]int, err error) {
	f := strings.Split(v, ".")
	if len(f) != 3 {
		return out, fmt.Errorf("số bản lạ: %q", v)
	}
	for i := range f {
		if out[i], err = strconv.Atoi(f[i]); err != nil || out[i] < 0 {
			return out, fmt.Errorf("số bản lạ: %q", v)
		}
	}
	return out, nil
}

// Newer: a mới hơn b? Số lạ → false.
func Newer(a, b string) bool {
	x, e1 := parse(a)
	y, e2 := parse(b)
	if e1 != nil || e2 != nil {
		return false
	}
	for i := range x {
		if x[i] != y[i] {
			return x[i] > y[i]
		}
	}
	return false
}
