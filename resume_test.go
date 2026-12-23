package main

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

type cutReader struct {
	data string
	cut  int
	pos  int
}

func (c *cutReader) Read(p []byte) (int, error) {
	if c.pos >= len(c.data) {
		return 0, io.EOF
	}
	if c.cut > 0 && c.pos >= c.cut {
		return 0, errors.New("wsarecv: An existing connection was forcibly closed by the remote host.")
	}
	end := len(c.data)
	if c.cut > 0 && end > c.cut {
		end = c.cut
	}
	n := copy(p, c.data[c.pos:end])
	c.pos += n
	return n, nil
}
func (c *cutReader) Close() error { return nil }

func TestResumeDownloadContinues(t *testing.T) {
	file := strings.Repeat("0123456789", 100)
	var offs []int64
	cuts := []int{300, 250, 0} // đứt 2 lần, lần 3 xong
	get := func(off int64) (int, io.ReadCloser, error) {
		offs = append(offs, off)
		i := len(offs) - 1
		code := http.StatusOK
		if off > 0 {
			code = http.StatusPartialContent
		}
		return code, &cutReader{data: file[off:], cut: cuts[i]}, nil
	}
	retries := 0
	b, err := resumeDownload(get, 1<<20, 3, 0, func(int, error) { retries++ })
	if err != nil || string(b) != file {
		t.Fatalf("phải ghép đủ tệp: err=%v len=%d", err, len(b))
	}
	if len(offs) != 3 || offs[1] != 300 || offs[2] != 550 {
		t.Errorf("phải xin phần còn lại từ chỗ đứt: %v", offs)
	}
	if retries != 2 {
		t.Errorf("báo thử lại 2 lần, được %d", retries)
	}
}

func TestResumeDownloadServerRestartsAndGivesUp(t *testing.T) {
	file := "abcdefghij"
	n := 0
	get := func(off int64) (int, io.ReadCloser, error) { // máy chủ không hỗ trợ nối tiếp: luôn 200, lần 2 thì đủ
		n++
		cut := 4
		if n == 2 {
			cut = 0
		}
		return http.StatusOK, &cutReader{data: file, cut: cut}, nil
	}
	if b, err := resumeDownload(get, 100, 3, 0, nil); err != nil || string(b) != file {
		t.Fatalf("200 thì tải lại từ đầu: %q %v", b, err)
	}
	dead := func(off int64) (int, io.ReadCloser, error) { return 0, nil, errors.New("dial tcp: connection refused") }
	calls := 0
	if _, err := resumeDownload(dead, 100, 3, 0, func(int, error) { calls++ }); err == nil || calls != 2 {
		t.Errorf("mất mạng hẳn: thử 3 lần rồi thôi (báo 2 lần thử lại), calls=%d err=%v", calls, err)
	}
	big := func(off int64) (int, io.ReadCloser, error) {
		return 200, io.NopCloser(strings.NewReader(strings.Repeat("x", 50))), nil
	}
	if _, err := resumeDownload(big, 10, 3, 0, nil); err == nil || !strings.Contains(err.Error(), "quá lớn") {
		t.Errorf("tệp quá lớn: %v", err)
	}
}

func TestFriendlyNetErrWindows(t *testing.T) {
	if g := friendlyNetErr(errors.New("read tcp 192.168.1.8:52327->149.154.166.110:443: wsarecv: An existing connection was forcibly closed by the remote host.")); g != "mạng ở kho bị ngắt giữa chừng" {
		t.Errorf("lỗi Windows: %q", g)
	}
}

func TestCleanRemark(t *testing.T) {
	r := cleanRemark(`Tuyến QB hôm nay “gánh” nặng nhất!! **Nghỉ** sớm cho khoẻ anh em nhé.`)
	if r != "Tuyến QB hôm nay gánh nặng nhất! Nghỉ sớm cho khoẻ anh em nhé." || !remarkOK(r) {
		t.Errorf("gỡ ngoặc kép thay vì loại câu: %q", r)
	}
	if !remarkOK("Ca 3 có 2 xe với 190 kiện, gần hết là cồng kềnh.") {
		t.Error("3 con số vẫn đạt")
	}
}
