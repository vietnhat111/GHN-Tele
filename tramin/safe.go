package main

import "fmt"

// safely: chạy f, lỗi lạ thì ghi vào «Gần đây» thay vì làm tắt cả trạm in.
func safely(s *station, what string, f func()) {
	defer func() {
		if r := recover(); r != nil {
			s.log(kBad, what+" gặp lỗi lạ", fmt.Sprint(r))
		}
	}()
	f()
}
