package inproto

import (
	"bytes"
	"math/rand"
	"testing"
)

func TestRawSplitJoin(t *testing.T) {
	data := make([]byte, 9<<20) // khó nén → nhiều khúc
	rand.New(rand.NewSource(1)).Read(data)
	parts, err := RawSplit(data)
	if err != nil || len(parts) != 3 {
		t.Fatal(len(parts), err)
	}
	var j RawJoin
	for i, p := range parts {
		got, done, err := j.Add("x", i, i == len(parts)-1, p)
		if err != nil || done != (i == 2) || done && !bytes.Equal(got, data) {
			t.Fatal(i, done, err)
		}
	}
	// mất khúc, lẫn lệnh
	if _, _, err := j.Add("x", 1, true, parts[1]); err == nil {
		t.Error("thiếu khúc đầu")
	}
	_, _, _ = j.Add("a", 0, false, parts[0])
	if _, _, err := j.Add("b", 1, true, parts[1]); err == nil {
		t.Error("lẫn lệnh khác")
	}
	// lệnh mới bắt đầu lại từ khúc 0
	one, _ := RawSplit([]byte("SIZE 80 mm"))
	_, _, _ = j.Add("a", 0, false, parts[0])
	if got, done, err := j.Add("c", 0, true, one[0]); !done || err != nil || string(got) != "SIZE 80 mm" {
		t.Error(string(got), done, err)
	}
}
