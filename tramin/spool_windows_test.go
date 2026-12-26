package main

import (
	"syscall"
	"testing"
	"unsafe"
)

// Dựng vùng nhớ y như Windows trả về: mảng JOB_INFO_2 rồi tới chữ và DEVMODE.
func TestParseJobs(t *testing.T) {
	if s := unsafe.Sizeof(jobInfo2{}); s != 160 || unsafe.Offsetof(jobInfo2{}.Status) != 104 || unsafe.Offsetof(jobInfo2{}.Pages) != 124 || unsafe.Offsetof(jobInfo2{}.Printed) != 152 {
		t.Fatal("sai khuôn JOB_INFO_2:", s)
	}
	buf := make([]uint64, 120)
	base := unsafe.Pointer(&buf[0])
	const nameAt, modeAt = 400, 600
	copy(unsafe.Slice((*uint16)(unsafe.Add(base, nameAt)), 40), syscall.StringToUTF16("Tem ĐƠN"))
	*(*uint32)(unsafe.Add(base, modeAt+offFields)) = fldCopies
	*(*int16)(unsafe.Add(base, modeAt+offCopies)) = 3
	jobs := unsafe.Slice((*jobInfo2)(base), 2)
	jobs[0] = jobInfo2{ID: 7, Doc: uintptr(base) + nameAt, DevMode: uintptr(base) + modeAt, Pages: 12, Printed: 4, Status: 0x10}
	jobs[1] = jobInfo2{ID: 8, Doc: 12345, DevMode: ^uintptr(0) - 8, Pages: 1} // con trỏ hỏng: không được đọc bậy
	l, ok := parseJobs(buf, 2)
	if !ok || len(l) != 2 || l[0] != (spoolJob{ID: 7, Doc: "Tem ĐƠN", Pages: 12, Printed: 4, Copies: 3, Status: 0x10}) || l[1] != (spoolJob{ID: 8, Pages: 1, Copies: 1}) {
		t.Errorf("%+v %v", l, ok)
	}
	if _, ok := parseJobs(buf, 50); ok {
		t.Error("số lệnh vượt vùng nhớ")
	}
	if l, ok := parseJobs(nil, 0); !ok || l != nil {
		t.Error("rỗng")
	}
}
