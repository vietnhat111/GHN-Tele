package main

// Gửi bộ driver của máy in tem cho máy kho (1.13.0). Bot đúng mã ghép nối mới xin được. Chỉ gói đúng thư mục driver.

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"sync"
	"time"

	"ghn-tele/drvpack"
	"ghn-tele/inproto"
)

const shareKeep = 5 * time.Minute // bot ngừng lấy lâu vậy thì xoá tệp tạm

type share struct {
	mu    sync.Mutex
	job   string
	file  string
	size  int64
	sum   string
	timer *time.Timer
}

// drop: bỏ tệp tạm (đang giữ mu).
func (h *share) drop() {
	if h.timer != nil {
		h.timer.Stop()
	}
	if h.file != "" {
		_ = os.Remove(h.file)
	}
	h.job, h.file, h.timer = "", "", nil
}

// open: nhận tệp vừa gói (đang giữ mu).
func (h *share) open(job, file string) error {
	h.drop()
	h.file = file
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	sum := sha256.New()
	if h.size, err = io.Copy(sum, f); err != nil {
		return err
	}
	if h.size == 0 || h.size > drvpack.MaxZip {
		return errors.New("bộ driver lớn quá")
	}
	h.job, h.sum = job, hex.EncodeToString(sum.Sum(nil))
	h.timer = time.AfterFunc(shareKeep, func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		if h.job == job {
			h.drop()
		}
	})
	return nil
}

func (h *share) chunk(part int) ([]byte, error) {
	at := int64(part) * inproto.RawChunk
	if part < 0 || at >= h.size {
		return nil, errors.New("sai khúc")
	}
	f, err := os.Open(h.file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b := make([]byte, min(inproto.RawChunk, h.size-at))
	_, err = f.ReadAt(b, at)
	return b, err
}

func (s *station) sendDriver(r *inproto.Reply, q inproto.Request) {
	if r.Printer == "" {
		r.Msg = msgNoPrinter
		return
	}
	h := &s.share
	h.mu.Lock()
	defer h.mu.Unlock()
	if q.Part == 0 {
		file, err := s.m.PackDriver(r.Printer)
		if err == nil {
			err = h.open(q.Job, file)
		}
		if err != nil {
			h.drop()
			r.Msg = "không gói được driver: " + err.Error()
			s.log(kWarn, "Chưa gửi được driver cho máy kho", err.Error())
			return
		}
	}
	if q.Job == "" || q.Job != h.job {
		r.Msg = "phiên chép driver đã hết hạn, chạy lại"
		return
	}
	b, err := h.chunk(q.Part)
	if err != nil {
		h.drop()
		r.Msg = "không đọc được bộ driver: " + err.Error()
		return
	}
	r.OK, r.Gz, r.Total, r.Sum = true, b, h.size, h.sum
	if int64(q.Part+1)*inproto.RawChunk >= h.size {
		h.drop()
		s.log(kGood, "Đã gửi driver cho máy kho", s.m.Driver(r.Printer))
	}
}
