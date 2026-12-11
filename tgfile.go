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
	var err error
	for i := 1; i <= tgPackTries; i++ {
		var b []byte
		if b, err = tgDownloadT(token, fileID, limit, tgPackTimeout); err == nil {
			return b, nil
		}
		if strings.Contains(err.Error(), "quá lớn") || i == tgPackTries {
			break
		}
		if onRetry != nil {
			onRetry(i+1, err)
		}
		time.Sleep(wait)
	}
	return nil, err
}

// friendlyNetErr: lỗi mạng khó hiểu → câu dễ hiểu.
func friendlyNetErr(err error) string {
	s := err.Error()
	switch {
	case strings.Contains(s, "deadline exceeded") || strings.Contains(s, "Timeout"):
		return "mạng chậm, tải quá lâu"
	case strings.Contains(s, "connection reset") || strings.Contains(s, "EOF"):
		return "mạng bị ngắt giữa chừng"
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
