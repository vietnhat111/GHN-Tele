package main

import "testing"

func TestHueClean(t *testing.T) {
	ask := "giờ Mi hiểu tiếng huệ chưa đó bot"
	for _, c := range []struct {
		ans, said, want string
		ok              bool
	}{
		// đúng câu trong nhóm 23/12
		{"Dạ, anh Nhật, em đã hiểu rồi nè 😁✨ mi đã “hiểu tiếng Huế” rồi, rứa!", ask, "Dạ, anh Nhật, em đã hiểu rồi nè 😁✨", true},
		{"Dạ em hiểu rồi, rứa!", ask, "Dạ em hiểu rồi!", true},
		{"Có chuyện chi rứa anh?", ask, "Có chuyện chi rứa anh?", true},
		{"Dạ đúng rứa!", ask, "Dạ đúng rứa!", true},
		{"mi hỏi chi rứa", ask, "mi hỏi chi rứa", false},
		{"Dạ chị Mi trực ca 3 ạ.", ask, "Dạ chị Mi trực ca 3 ạ.", true},
		{"Dạ em “hiểu” rồi anh.", ask, "Dạ em hiểu rồi anh.", true},
		{"Xe “QB_HU_01” vô kho rồi anh.", ask, "Xe “QB_HU_01” vô kho rồi anh.", true},
		{"Dạ “mi” nghĩa là mày đó anh.", "mi nghĩa là chi rứa", "Dạ “mi” nghĩa là mày đó anh.", true},
		{"Xe dự kiến 19:30, 1.200 kiện.\nXe QB_HU_01 tới rồi.", "xe tới mô rồi", "Xe dự kiến 19:30, 1.200 kiện.\nXe QB_HU_01 tới rồi.", true},
		{"Ăn bánh mì hí anh 😄", ask, "Ăn bánh mì hí anh 😄", true},
	} {
		if g, ok := hueClean(c.ans, c.said); g != c.want || ok != c.ok {
			t.Errorf("hueClean(%q) = %q %v, muốn %q %v", c.ans, g, ok, c.want, c.ok)
		}
	}
}
