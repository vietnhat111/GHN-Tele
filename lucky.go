package main

// 🎲 "Cho con số đẹp", "hôm nay số gì" (trước giờ quay) → bot đưa vài con số may mắn cho vui,
// không đi tra kết quả xổ số rồi trả lời "không tìm thấy".

import (
	"fmt"
	"hash/fnv"
	"math/rand"
	"regexp"
	"strings"
	"time"
)

var luckyWords = []string{"con số", "số đẹp", "số đề", "cho số", "xin số", "số may mắn", "đánh con gì", "đánh số gì",
	"nuôi con gì", "nuôi số", "lô gì", "đề gì", "số gì", "con gì đẹp", "số nào đẹp", "phán số"}

// resultWords: hỏi KẾT QUẢ đã quay (khi đó mới tra web).
var resultWords = []string{"nay số gì", "nay về", "kết quả", "về con gì", "về số gì", "về mấy", "giải đặc biệt", "đặc biệt", "quay ra", "ra con gì", "ra số gì", "hôm qua"}

// Giờ quay (giờ Việt Nam): miền Nam 16:15, miền Trung 17:15, miền Bắc 18:15 — xong khoảng 30 phút sau.
const xoSoDrawTimes = "Giờ quay xổ số: miền Nam 16:15, miền Trung 17:15, miền Bắc 18:15 (có đủ kết quả khoảng 30 phút sau)."

// luckyAskRe: "cho anh số coi", "xin em con số", "số coi", "số đi bot", "phán số" (đã bỏ dấu).
var (
	luckyAskRe  = regexp.MustCompile(`(^| )(cho|xin|phan|dua|kiem|tim)( [a-z]+){0,2} (con )?so( |$)`)
	luckyBareRe = regexp.MustCompile(`(^| )so (coi|di|nao dep|dep|nao|gi|chi|hom nay|nay|toi nay|chieu nay|de)( |$)`)
	// "số" nhưng là chuyện xe / giấy tờ — không phải xin số may mắn
	luckyNotWords = []string{"so dien thoai", "sdt", "so dt", "so kien", "so xe", "bien so", "so bao", "so tai xe",
		"so chuyen", "so luong", "so ke", "so tien", "so tai khoan", "so don", "so phieu", "so ca", "so nguoi", "so tuyen"}
)

// luckyAsk: câu dạng xin số mà không có từ khoá cố định.
func luckyAsk(q string) bool {
	f := " " + strings.NewReplacer("?", " ", "!", " ", ",", " ", ".", " ").Replace(foldVi(q)) + " "
	f = strings.Join(strings.Fields(f), " ")
	if hasAnyFold(" "+f+" ", luckyNotWords...) {
		return false
	}
	return luckyAskRe.MatchString(f) || luckyBareRe.MatchString(f)
}

func wantsLucky(q string, now time.Time) bool {
	f := foldVi(q)
	hit := luckyAsk(q)
	for _, w := range luckyWords {
		if strings.Contains(f, foldVi(w)) {
			hit = true
			break
		}
	}
	lotto := hasAny(q, []string{"về con gì", "về số gì", "ra con gì", "ra số gì"})
	if !hit && !lotto {
		return false
	}
	if hasAny(q, resultWords) {
		// "hôm nay về con gì" sau giờ quay → hỏi kết quả, để tra web
		h := now.Hour()*60 + now.Minute()
		return h < 17*60+45
	}
	return true
}

// lottoResultQ: hỏi kết quả xổ số sau giờ quay → câu tìm kiếm ("" nếu không phải).
func lottoResultQ(q string, now time.Time) string {
	f := foldVi(q)
	hit := hasAny(q, []string{"về con gì", "về số gì", "ra con gì", "ra số gì", "xổ số", "xsmt", "xsmb"})
	for _, w := range luckyWords {
		hit = hit || strings.Contains(f, foldVi(w))
	}
	if !hit || !hasAny(q, resultWords) || wantsLucky(q, now) {
		return ""
	}
	if hasAny(q, []string{"xổ số", "xsmt", "xsmb"}) {
		return q
	}
	return q + " kết quả xổ số"
}

// luckyBlock: khối số may mắn cho AI ("" nếu câu không xin số).
func luckyBlock(q, asker string, now time.Time) string {
	if !wantsLucky(q, now) {
		return ""
	}
	h := fnv.New64a()
	h.Write([]byte(asker + "|" + q))
	r := rand.New(rand.NewSource(now.UnixNano() ^ int64(h.Sum64())))
	seen := map[int]bool{}
	var nums []string
	for len(nums) < 3 {
		n := r.Intn(100)
		if !seen[n] {
			seen[n] = true
			nums = append(nums, fmt.Sprintf("%02d", n))
		}
	}
	return "[SỐ MAY MẮN — người hỏi đang xin con số cho vui]\nSố bốc ngẫu nhiên cho " + friendlyName(asker) + ": " + strings.Join(nums, " · ") +
		"\n" + xoSoDrawTimes + " Bây giờ là " + now.Format("15:04") + ".\n" +
		"Cách trả lời: ĐƯA LUÔN mấy con số trên (đúng các số này, không đổi), kèm 1 câu \"lý do\" hài hước bịa vui " +
		"(theo giờ, theo tên người hỏi, theo xe trong kho…), rồi thêm ngắn gọn \"số cho vui thôi nha\". " +
		"Không từ chối, không giảng giải về cờ bạc. Nếu người hỏi rõ ràng muốn KẾT QUẢ quay hôm nay mà chưa tới giờ quay thì nói giờ quay ở trên."
}
