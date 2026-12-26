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
	RawAsk = "GHN-TELE?\n"
	// RawWant: xin bộ driver của trạm in. Trả 1 dòng JSON DrvHead rồi tới tệp zip.
	// Chỉ gửi khi RawInfo.Drv: bot cũ không hiểu, sẽ tưởng là dữ liệu in.
	RawWant = "GHN-TELE!DRIVER\n"
	// RawStat: tình trạng hàng in, trả RawState. Chỉ gửi khi RawInfo.Stat.
	RawStat = "GHN-TELE!TINHTRANG\n"
	// RawLog: tiện ích báo lỗi cài. Bot trả DrvHead OK thì gửi tiếp RawReport. Chỉ gửi khi RawInfo.Log.
	RawLog    = "GHN-TELE!NHATKY\n"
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
	Drv    bool   `json:"drv,omitempty"`    // xin được bộ driver (RawWant)
	DrvMsg string `json:"drvMsg,omitempty"` // vì sao chưa xin được
	Stat   bool   `json:"stat,omitempty"`   // hỏi được RawStat
	Log    bool   `json:"log,omitempty"`    // nhận RawLog
	Mode   []byte `json:"mode,omitempty"`   // cài đặt in của trạm in
	Paper  Area   `json:"paper"`            // khổ giấy của trạm in
}

// RawReport: lỗi cài máy in.
type RawReport struct {
	Ver    string `json:"ver"` // bản tiện ích
	Driver string `json:"driver,omitempty"`
	Err    string `json:"err"`
	Log    string `json:"log,omitempty"`
}

// RawState: hàng in của bot; các số chỉ tăng, tính từ lúc bot mở.
type RawState struct {
	Done    int    `json:"done"`   // đã chuyển ra máy in
	Unsure  int    `json:"unsure"` // mất liên lạc giữa chừng
	Tem     int    `json:"tem"`    // số tem của lệnh vừa xong; 0 = không đếm được
	Waiting int    `json:"waiting"`
	Why     string `json:"why,omitempty"` // vì sao đang phải đợi
}

// DrvHead: dòng đầu trả lời RawWant.
type DrvHead struct {
	OK   bool   `json:"ok"`
	Msg  string `json:"msg,omitempty"`
	Size int64  `json:"size,omitempty"`
	Sum  string `json:"sum,omitempty"` // sha256 của tệp zip
}

var ErrRawBig = errors.New("lệnh in lớn quá, chia danh sách ra in từng phần")

// RawPack: nén dần trong lúc nhận, để cả hàng dài lệnh in không ngốn bộ nhớ.
type RawPack struct {
	Size int // trước khi nén
	buf  bytes.Buffer
	w    *gzip.Writer
}

func (p *RawPack) Write(b []byte) (int, error) {
	if p.w == nil {
		p.w, _ = gzip.NewWriterLevel(&p.buf, gzip.BestSpeed) // mức hợp lệ thì không lỗi
	}
	if p.Size += len(b); p.Size > RawMax || p.buf.Len() > rawGzMax {
		return 0, ErrRawBig
	}
	return p.w.Write(b)
}

// Done: chốt, trả dữ liệu đã nén.
func (p *RawPack) Done() ([]byte, error) {
	if p.w == nil {
		return nil, errors.New("lệnh in rỗng")
	}
	if err := p.w.Close(); err != nil {
		return nil, err
	}
	if p.buf.Len() > rawGzMax {
		return nil, ErrRawBig
	}
	return bytes.Clone(p.buf.Bytes()), nil // bỏ phần đệm thừa
}

// RawParts: chia dữ liệu đã nén thành khúc.
func RawParts(gz []byte) (out [][]byte) {
	for len(gz) > 0 {
		n := min(len(gz), RawChunk)
		out, gz = append(out, gz[:n]), gz[n:]
	}
	return out
}

// RawSplit: nén rồi chia khúc.
func RawSplit(data []byte) ([][]byte, error) {
	var p RawPack
	if _, err := p.Write(data); err != nil {
		return nil, err
	}
	gz, err := p.Done()
	return RawParts(gz), err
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
