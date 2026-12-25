package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Tải tệp từ Telegram (ảnh, gói cập nhật, bản sao lưu): có giới hạn dung lượng, thử lại khi mạng chập chờn.

func tgDownload(token, fileID string, limit int64) ([]byte, error) {
	return tgDownloadT(token, fileID, limit, tgDownloadTimeout)
}

const (
	tgDownloadTimeout = 60 * time.Second // ảnh, tệp nhỏ
	tgPackTimeout     = 4 * time.Minute  // gói cập nhật / sao lưu vài MB — mạng kho có lúc chậm
	tgPackTries       = 3                // tải hỏng thì thử lại bấy nhiêu lần
	tgPackRetryWait   = 5 * time.Second
)

// tgDownloadRetry: tải tệp lớn, lỗi thì thử lại (mạng chập chờn). onRetry báo người dùng trước mỗi lần thử lại.
func tgDownloadRetry(token, fileID string, limit int64, onRetry func(try int, err error)) ([]byte, error) {
	return tgDownloadRetryWait(token, fileID, limit, tgPackRetryWait, onRetry)
}

func tgDownloadRetryWait(token, fileID string, limit int64, wait time.Duration, onRetry func(try int, err error)) ([]byte, error) {
	path, err := tgFilePath(token, fileID)
	if err != nil {
		return nil, err
	}
	url := tgBase + "/file/bot" + token + "/" + path
	get := func(off int64) (int, io.ReadCloser, error) {
		req, err := http.NewRequest("GET", url, nil)
		if err != nil {
			return 0, nil, err
		}
		if off > 0 {
			req.Header.Set("Range", fmt.Sprintf("bytes=%d-", off))
		}
		resp, err := (&http.Client{Timeout: tgPackTimeout}).Do(req)
		if err != nil {
			err = hideErr(err)
			return 0, nil, err
		}
		return resp.StatusCode, resp.Body, nil
	}
	return resumeDownload(get, limit, tgPackTries, wait, onRetry)
}

// resumeDownload: tải có nối tiếp — đường truyền đứt giữa chừng thì lần sau xin phần CÒN LẠI (Range),
// không tải lại từ đầu. Lần nào tải thêm được dữ liệu thì không tính là một lần hỏng.
// get(off) trả mã HTTP và thân trả lời; 206 = phần còn lại từ off, 200 = cả tệp (máy chủ không hỗ trợ nối tiếp).
func resumeDownload(get func(off int64) (int, io.ReadCloser, error), limit int64, tries int, wait time.Duration, onRetry func(try int, err error)) ([]byte, error) {
	var buf []byte
	var err error
	fails := 0
	for round := 0; round < tries*4; round++ { // chặn trên phòng vòng lặp vô tận
		var code int
		var body io.ReadCloser
		code, body, err = get(int64(len(buf)))
		got := 0 // số byte tải thêm được ở lần này
		if err == nil {
			switch {
			case code == http.StatusPartialContent && len(buf) > 0:
			case code == http.StatusOK:
				buf = buf[:0] // máy chủ gửi lại từ đầu
			case code == http.StatusRequestedRangeNotSatisfiable && len(buf) > 0:
				body.Close()
				return buf, nil // đã đủ
			case code >= 500: // máy chủ trục trặc tạm thời → thử lại
				body.Close()
				err = fmt.Errorf("Telegram trả lỗi %d khi tải tệp", code)
			default:
				body.Close()
				return nil, fmt.Errorf("Telegram trả lỗi %d khi tải tệp", code)
			}
		}
		if err == nil {
			var chunk []byte
			chunk, err = io.ReadAll(io.LimitReader(body, limit+1-int64(len(buf))))
			body.Close()
			buf = append(buf, chunk...)
			got = len(chunk)
			if int64(len(buf)) > limit {
				return nil, errors.New("tệp quá lớn")
			}
			if err == nil {
				return buf, nil
			}
		}
		if got == 0 { // lần này không được thêm byte nào
			fails++
		}
		if fails >= tries {
			break
		}
		if onRetry != nil {
			onRetry(fails+1, err)
		}
		time.Sleep(wait)
	}
	return nil, err
}

// tgFilePath: hỏi Telegram đường dẫn tải của tệp.
func tgFilePath(token, fileID string) (string, error) {
	code, data, err := httpJSON("POST", tgBase+"/bot"+token+"/getFile", nil, map[string]string{"file_id": fileID})
	if err != nil {
		return "", err
	}
	var r struct {
		Ok     bool `json:"ok"`
		Result struct {
			FilePath string `json:"file_path"`
		} `json:"result"`
	}
	if json.Unmarshal(data, &r) != nil || code != 200 || !r.Ok || r.Result.FilePath == "" {
		return "", errors.New("không lấy được tệp từ Telegram")
	}
	return r.Result.FilePath, nil
}

// friendlyNetErr: lỗi mạng khó hiểu → câu dễ hiểu.
func friendlyNetErr(err error) string {
	s := err.Error()
	switch {
	case strings.Contains(s, "deadline exceeded") || strings.Contains(s, "Timeout"):
		return "mạng chậm, tải quá lâu"
	case strings.Contains(s, "connection reset") || strings.Contains(s, "EOF") || strings.Contains(s, "forcibly closed") ||
		strings.Contains(s, "wsarecv") || strings.Contains(s, "broken pipe") || strings.Contains(s, "connection aborted"):
		return "mạng ở kho bị ngắt giữa chừng"
	case strings.Contains(s, "connection refused") || strings.Contains(s, "network is unreachable"):
		return "máy kho đang mất mạng"
	case strings.Contains(s, "no such host") || strings.Contains(s, "dial tcp"):
		return "máy kho không kết nối được Telegram"
	}
	return clip(s, 150)
}

func tgDownloadT(token, fileID string, limit int64, timeout time.Duration) ([]byte, error) {
	code, data, err := httpJSON("POST", tgBase+"/bot"+token+"/getFile", nil, map[string]string{"file_id": fileID})
	if err != nil {
		return nil, err
	}
	var r struct {
		Ok     bool `json:"ok"`
		Result struct {
			FilePath string `json:"file_path"`
		} `json:"result"`
	}
	if json.Unmarshal(data, &r) != nil || code != 200 || !r.Ok || r.Result.FilePath == "" {
		return nil, errors.New("không tải được ảnh từ Telegram")
	}
	resp, err := (&http.Client{Timeout: timeout}).Get(tgBase + "/file/bot" + token + "/" + r.Result.FilePath)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("Telegram trả lỗi %d khi tải tệp", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err == nil && int64(len(b)) > limit {
		return nil, errors.New("tệp quá lớn")
	}
	return b, err
}
