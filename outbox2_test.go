package main

import (
	"errors"
	"testing"
	"time"
)

func TestOutboxKeepsRefAndDedupes(t *testing.T) {
	defer botTestDir(t)()
	m := outMsg{Text: "🟠 XE ĐÃ ĐẾN KHO", Ref: "E1", Kind: "den", To: []chatTarget{{chat: "9"}}, At: time.Now().UnixMilli()}
	outboxAdd(m)
	outboxAdd(m) // lần thử thứ hai cũng thất bại
	got := outboxTake(time.Now())
	if len(got) != 1 {
		t.Fatalf("hộp thư chờ chỉ giữ 1 tin cho 1 chuyến, có %d", len(got))
	}
	if got[0].Ref != "E1" || got[0].Kind != "den" {
		t.Errorf("gửi bù phải giữ mã chuyến để chặn trùng: %+v", got[0])
	}
	other := m
	other.To = []chatTarget{{chat: "-100"}}
	outboxAdd(m)
	outboxAdd(other)
	if n := len(outboxTake(time.Now())); n != 2 {
		t.Errorf("khác nơi nhận thì giữ riêng, có %d", n)
	}
}

type fakeTimeout struct{}

func (fakeTimeout) Error() string { return "Client.Timeout exceeded while awaiting headers" }
func (fakeTimeout) Timeout() bool { return true }

func TestIsTimeoutErr(t *testing.T) {
	if !isTimeoutErr(fakeTimeout{}) || !isTimeoutErr(errors.New("context deadline exceeded")) || isTimeoutErr(errors.New("connection refused")) {
		t.Error("nhận diện lỗi quá hạn chờ sai")
	}
}
