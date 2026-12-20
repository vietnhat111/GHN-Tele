package main

import "testing"

func TestAccessDenied(t *testing.T) {
	if !accessDenied("ERROR: Access is denied.\r\n") || !accessDenied("LỖI: Truy cập bị từ chối.") || accessDenied("SUCCESS: created") {
		t.Error("nhận diện thiếu quyền admin")
	}
}
