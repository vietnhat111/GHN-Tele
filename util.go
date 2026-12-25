package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"sync"
	"time"
)

// ------------------------------------------------------------------ log

var logMu sync.Mutex

func logf(format string, a ...interface{}) {
	msg := hideSecrets(fmt.Sprintf(format, a...))
	line := time.Now().Format("2006-01-02 15:04:05") + " " + msg
	fmt.Println(line)
	logMu.Lock()
	defer logMu.Unlock()
	f, err := os.OpenFile(logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.WriteString(line + "\n")
	if fi, e := f.Stat(); e == nil && fi.Size() > 1024*1024 {
		f.Close()
		_ = os.Rename(logPath, logPath+".old")
	}
}

// ------------------------------------------------------------------ http

func httpJSON(method, url string, headers map[string]string, body interface{}) (int, []byte, error) {
	return httpJSONTimeout(method, url, headers, body, httpTimeo)
}

func httpJSONTimeout(method, url string, headers map[string]string, body interface{}, timeout time.Duration) (int, []byte, error) {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return 0, nil, err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, url, rd)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0 Safari/537.36")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	cli := &http.Client{Timeout: timeout}
	resp, err := cli.Do(req)
	if err != nil {
		return 0, nil, hideErr(err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	return resp.StatusCode, data, err
}
