package inproto

// Lệnh in thô: dữ liệu driver trên máy kho làm ra, chuyển nguyên vẹn tới máy in. Danh sách dài thì nén rồi chia khúc.

import (
	"bytes"
	"compress/gzip"
	"errors"
	"io"
)

const (
	// RawPort: bot nghe ở 127.0.0.1 máy kho; máy in ảo «Tem GHN» gửi dữ liệu vào đây.
	RawPort = "47881"
	// RawAsk: thay cho dữ liệu in — hỏi bot tình trạng (tiện ích cài máy in dùng). Trả RawInfo dạng JSON.
	RawAsk    = "GHN-TELE?\n"
	RawChunk  = 4 << 20   // 1 khúc sau khi nén
	RawMax    = 256 << 20 // 1 lệnh in sau khi giải nén
	rawGzMax  = 64 << 20
	maxChunks = rawGzMax/RawChunk + 1
)

// RawInfo: bot trả lời tiện ích cài máy in.
type RawInfo struct {
	OK     bool   `json:"ok"`
	Msg    string `json:"msg,omitempty"`
	PC     string `json:"pc,omitempty"`
	Driver string `json:"driver,omitempty"` // driver đang dùng trên máy có máy in
}

var ErrRawBig = errors.New("lệnh in lớn quá, chia danh sách ra in từng phần")

// RawSplit: nén rồi chia khúc.
func RawSplit(data []byte) ([][]byte, error) {
	var buf bytes.Buffer
	w := gzip.NewWriter(&buf)
	if _, err := w.Write(data); err != nil {
		return nil, err
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	if buf.Len() > rawGzMax {
		return nil, ErrRawBig
	}
	var out [][]byte
	for b := buf.Bytes(); len(b) > 0; {
		n := min(len(b), RawChunk)
		out = append(out, b[:n])
		b = b[n:]
	}
	return out, nil
}

// RawJoin: phía trạm in — gom khúc của 1 lệnh in theo đúng thứ tự.
type RawJoin struct {
	job  string
	next int
	buf  bytes.Buffer
}

// Add: nhận khúc part của lệnh job. Khúc cuối → trả dữ liệu đủ.
func (j *RawJoin) Add(job string, part int, last bool, chunk []byte) (data []byte, done bool, err error) {
	if part == 0 {
		j.job, j.next = job, 0
		j.buf.Reset()
	}
	if job == "" || job != j.job || part != j.next || part >= maxChunks || len(chunk) > RawChunk {
		j.Drop()
		return nil, false, errors.New("lệnh in bị đứt quãng")
	}
	j.buf.Write(chunk)
	j.next++
	if !last {
		return nil, false, nil
	}
	defer j.Drop()
	r, err := gzip.NewReader(bytes.NewReader(j.buf.Bytes()))
	if err != nil {
		return nil, false, errors.New("dữ liệu in hỏng")
	}
	data, err = io.ReadAll(io.LimitReader(r, RawMax+1))
	if err != nil {
		return nil, false, errors.New("dữ liệu in hỏng")
	}
	if len(data) > RawMax {
		return nil, false, ErrRawBig
	}
	return data, true, nil
}

// Drop: bỏ lệnh đang gom dở (trong đó có thông tin khách, không giữ lâu).
func (j *RawJoin) Drop() { *j = RawJoin{} }
