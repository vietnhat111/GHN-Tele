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
	// 2.75.0: thêm cụm hay gặp trong nhóm
	{"mà răng", "mà sao"}, {"răng mà", "sao mà"}, {"răng lại", "sao lại"}, {"răng chưa", "sao chưa"}, {"răng nhiều", "sao nhiều"},
	{"răng ít", "sao ít"}, {"răng lâu", "sao lâu"}, {"răng xe", "sao xe"}, {"răng trễ", "sao trễ"}, {"có chi", "có gì"}, {"chi không", "gì không"},
	{"mô có", "đâu có"}, {"mô hết", "đâu hết"}, {"xe nớ", "xe đó"}, {"cái nớ", "cái đó"}, {"ca nớ", "ca đó"}, {"ngày nớ", "ngày đó"},
	{"hôm nớ", "hôm đó"}, {"bữa nớ", "hôm đó"}, {"chỗ nớ", "chỗ đó"}, {"bên nớ", "bên đó"}, {"bên ni", "bên này"}, {"bên tê", "bên kia"},
	{"bữa tê", "hôm kia"}, {"hôm tê", "hôm kia"}, {"xe tê", "xe kia"}, {"như ri", "như này"},
	{"vô chưa", "vào chưa"}, {"vô kho", "vào kho"}, {"vô rồi", "vào rồi"}, {"khôn biết", "không biết"}, {"khôn có", "không có"},
	{"nhiều hung", "nhiều lắm"}, {"đông hung", "đông lắm"}, {"trễ hung", "trễ lắm"},
	// khác
	{"rứa", "vậy"}, {"chừ", "giờ"}, {"mần", "làm"}, {"chộ", "thấy"},
}

// dialectKeep: từ phổ thông có chứa chi / mô / răng → không được đổi ("việc chi tiết" ≠ "việc gì tiết").
var dialectKeep = regexp.MustCompile(`(?i)(chi) (tiết|tiền|nhánh|phí|trả|tiêu|viện)|(mô) (hình|tả|tô|phỏng)`)

const dialectGlue = "\x00" // nối tạm 2 chữ của từ cần giữ (không trùng ký tự trong tin nhắn)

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
	q = dialectKeep.ReplaceAllString(q, "${1}${3}"+dialectGlue+"${2}${4}")
	for i, re := range dialectRes {
		to := dialectPairs[i][1]
		for k := 0; k < 2; k++ { // 2 lượt: cụm liền nhau ("ngày ni số chi") dùng chung khoảng trắng
			q = re.ReplaceAllString(q, "${1}"+to+"${2}")
		}
	}
	return strings.ReplaceAll(q, dialectGlue, " ")
}
