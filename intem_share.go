package main

// 🔄 Chép driver từ trạm in sang máy kho (2.99.0): tiện ích cài máy in xin qua cổng 47881 (chỉ nghe ở máy này), bot lấy
// từng khúc từ trạm in qua đường mã hoá rồi đưa thẳng cho tiện ích, không giữ lại.

import (
	"encoding/json"
	"errors"
	"io"
	"net"
	"strconv"
	"time"

	"ghn-tele/drvpack"
	"ghn-tele/inproto"
)

const (
	fileMinVer   = "1.13.0"
	modeMinVer   = "1.14.0"
	filePackWait = 3 * time.Minute // khúc đầu: trạm in phải nén cả bộ
	fileGiveWait = time.Minute     // tiện ích nhận 1 khúc
)

func rawGiveDriver(cfg Config, c net.Conn) {
	said, err := driverCopy(cfg, func(b []byte) error {
		_ = c.SetWriteDeadline(time.Now().Add(fileGiveWait))
		_, err := c.Write(b)
		return err
	})
	if err == nil {
		logf("[in] Đã chép driver từ trạm in cho tiện ích cài máy in")
		return
	}
	logf("[in] Chép driver từ trạm in: %v", err)
	if !said {
		_ = json.NewEncoder(c).Encode(inproto.DrvHead{Msg: err.Error()})
	}
}

// driverCopy: lấy hết bộ driver, đưa lần lượt cho give. said = đã đưa dòng đầu, lỗi sau đó chỉ còn cách đóng kết nối.
func driverCopy(cfg Config, give func([]byte) error) (said bool, err error) {
	if cfg.StationKey == "" {
		return false, errors.New("bot chưa ghép nối với trạm in")
	}
	addr, key, _, err := stationOpen(cfg)
	if err != nil {
		return false, err
	}
	job := strconv.FormatInt(time.Now().UnixNano(), 36)
	for part, got, size := 0, int64(0), int64(1); got < size; part++ {
		r, err := stationCall(addr, key, inproto.Request{Op: inproto.OpFile, Job: job, Part: part}, filePackWait)
		switch {
		case err != nil:
			return said, errors.New("mất liên lạc với trạm in")
		case !r.OK:
			return said, errors.New(r.Msg)
		case len(r.Gz) == 0 || r.Total <= 0 || r.Total > drvpack.MaxZip || got+int64(len(r.Gz)) > r.Total || part > 0 && r.Total != size:
			return said, errors.New("trạm in gửi dữ liệu lạ")
		}
		if size = r.Total; part == 0 {
			head, err := json.Marshal(inproto.DrvHead{OK: true, Size: size, Sum: r.Sum})
			if err != nil {
				return false, err
			}
			if said = true; give(append(head, '\n')) != nil {
				return true, io.ErrClosedPipe
			}
		}
		if give(r.Gz) != nil {
			return true, io.ErrClosedPipe
		}
		got += int64(len(r.Gz))
	}
	return said, nil
}
