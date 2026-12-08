package main

// 🗣 Tiếng miền Trung (Huế): "ngày ni số chi", "ca 2 răng rồi", "xe tới mô rồi" → đổi sang từ phổ thông trước khi bot hiểu câu.
// Chỉ đổi theo CỤM (có từ đi kèm), không đổi từ đứng một mình — "chi tiền", "đau răng", "mô hình" giữ nguyên.
// Lõi thuần: dialectVi.

import (
	"regexp"
	"strings"
)

// dialectPairs: cụm miền Trung → phổ thông (viết thường, có dấu). Cụm dài đặt trước.
var dialectPairs = [][2]string{
	// chi = gì
	{"số chi", "số gì"}, {"con chi", "con gì"}, {"cái chi", "cái gì"}, {"làm chi", "làm gì"}, {"chi rứa", "gì vậy"},
	{"chi rồi", "gì rồi"}, {"chi đó", "gì đó"}, {"chuyện chi", "chuyện gì"}, {"việc chi", "việc gì"}, {"hàng chi", "hàng gì"},
	{"xe chi", "xe gì"}, {"đánh chi", "đánh gì"}, {"nuôi chi", "nuôi gì"}, {"ăn chi", "ăn gì"}, {"nói chi", "nói gì"},
	// ni = này
	{"ngày ni", "ngày này"}, {"hôm ni", "hôm nay"}, {"bữa ni", "hôm nay"}, {"bựa ni", "hôm nay"}, {"tối ni", "tối nay"},
	{"sáng ni", "sáng nay"}, {"chiều ni", "chiều nay"}, {"trưa ni", "trưa nay"}, {"đêm ni", "đêm nay"}, {"ca ni", "ca này"},
	{"xe ni", "xe này"}, {"tuần ni", "tuần này"}, {"tháng ni", "tháng này"}, {"năm ni", "năm nay"}, {"chỗ ni", "chỗ này"},
	{"lúc ni", "lúc này"}, {"giờ ni", "giờ này"}, {"cái ni", "cái này"}, {"con ni", "con này"}, {"rứa ni", "vậy này"},
	// răng = sao
	{"răng rồi", "sao rồi"}, {"ra răng", "ra sao"}, {"làm răng", "làm sao"}, {"răng rứa", "sao vậy"}, {"răng không", "sao không"},
	{"răng ko", "sao ko"}, {"thế răng", "thế nào"}, {"răng hè", "sao hả"}, {"răng hả", "sao hả"},
	// mô = đâu
	{"tới mô", "tới đâu"}, {"đến mô", "đến đâu"}, {"ở mô", "ở đâu"}, {"đi mô", "đi đâu"}, {"chỗ mô", "chỗ nào"},
	{"xe mô", "xe nào"}, {"ca mô", "ca nào"}, {"mô rồi", "đâu rồi"}, {"khi mô", "khi nào"}, {"lúc mô", "lúc nào"}, {"bữa mô", "hôm nào"},
	{"hôm mô", "hôm nào"}, {"ngày mô", "ngày nào"}, {"nhóm mô", "nhóm nào"}, {"ai mô", "ai đâu"}, {"tề", "kia"},
	// khác
	{"rứa", "vậy"}, {"chừ", "giờ"}, {"mần", "làm"},
}

var dialectRes []*regexp.Regexp

func init() {
	const edge = `[\s,.!?;:()"'«»…-]`
	for _, p := range dialectPairs {
		dialectRes = append(dialectRes, regexp.MustCompile(`(?i)(^|`+edge+`)`+regexp.QuoteMeta(p[0])+`(`+edge+`|$)`))
	}
}

// dialectVi: đổi các cụm miền Trung sang phổ thông; phần còn lại (mã xe, tên…) giữ nguyên chữ hoa / thường.
func dialectVi(q string) string {
	if strings.TrimSpace(q) == "" {
		return q
	}
	for i, re := range dialectRes {
		to := dialectPairs[i][1]
		for k := 0; k < 2; k++ { // 2 lượt: cụm liền nhau ("ngày ni số chi") dùng chung khoảng trắng
			q = re.ReplaceAllString(q, "${1}"+to+"${2}")
		}
	}
	return q
}
