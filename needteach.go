package main

// 🎓 Dạy bot ngay từ tin gợi ý: dưới danh sách "em chưa hiểu mấy cụm này" mỗi cụm có 1 nút;
// bấm → bot hỏi "cụm này là xe tuyến nào?" kèm nút các tuyến đang chạy hôm nay → bấm tuyến là học xong (như /day).
// Lõi thuần: routeChoices (gom tuyến để chọn), needCallback (xử lý nút).

import (
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	needPrefix    = "nd:"          // tiền tố dữ liệu nút
	needPickTTL   = 48 * time.Hour // nút dạy còn bấm được trong bấy lâu
	needPickMax   = 60             // số nút đang chờ tối đa
	needRouteMax  = 12             // số lựa chọn tuyến tối đa
	needBtnPerRow = 3
	needBtnRunes  = 24 // chữ trên nút dài tối đa
)

type needPick struct {
	Phrase string
	Routes []string // lựa chọn đã đưa ra (bấm theo số thứ tự)
	At     time.Time
}

var (
	needPickMu  sync.Mutex
	needPickSeq int
	needPicks   = map[string]needPick{}
)

func needPickPut(phrase string, now time.Time) string {
	needPickMu.Lock()
	defer needPickMu.Unlock()
	for k, p := range needPicks {
		if now.Sub(p.At) > needPickTTL || len(needPicks) >= needPickMax {
			delete(needPicks, k)
		}
	}
	needPickSeq++
	id := strconv.Itoa(needPickSeq)
	needPicks[id] = needPick{Phrase: phrase, At: now}
	return id
}

func needPickGet(id string, now time.Time) (needPick, bool) {
	needPickMu.Lock()
	defer needPickMu.Unlock()
	p, ok := needPicks[id]
	return p, ok && now.Sub(p.At) <= needPickTTL
}

func needPickSetRoutes(id string, routes []string) {
	needPickMu.Lock()
	defer needPickMu.Unlock()
	if p, ok := needPicks[id]; ok {
		p.Routes = routes
		needPicks[id] = p
	}
}

func needPickDrop(id string) {
	needPickMu.Lock()
	defer needPickMu.Unlock()
	delete(needPicks, id)
}

// routeChoices: các tuyến thấy hôm nay để chọn — mã ngắn đầu tuyến (QB, MT…) nếu nó chỉ ra đúng 1 nhóm tuyến riêng,
// rồi tên tuyến đầy đủ. Sắp theo chữ cái, tối đa needRouteMax.
func routeChoices(s snapshot) []string {
	full := map[string]bool{}
	head := map[string]int{}
	for _, l := range [][]Transport{s.Arr, s.Up, s.Gone} {
		for _, it := range l {
			r := strings.ToUpper(strings.TrimSpace(it.RouteScheduleName))
			if r == "" || full[r] {
				continue
			}
			full[r] = true
			head[strings.Split(r, "_")[0]]++
		}
	}
	var heads, fulls []string
	for h, n := range head {
		if len(h) >= 2 && n < len(full) && !full[h] { // mã đầu mà tuyến nào cũng có thì không phân biệt được gì
			heads = append(heads, h)
		}
	}
	for r := range full {
		fulls = append(fulls, r)
	}
	sort.Strings(heads)
	sort.Strings(fulls)
	out := append(heads, fulls...)
	if len(out) > needRouteMax {
		out = out[:needRouteMax]
	}
	return out
}

// needButtons: mỗi cụm chờ dạy 1 nút "🎓 Dạy «cụm»".
func needButtons(n []needItem, now time.Time) map[string]interface{} {
	var rows [][]btn
	for _, x := range n {
		rows = append(rows, []btn{{"🎓 Dạy «" + clip(x.Phrase, needBtnRunes) + "»", needPrefix + "p:" + needPickPut(x.Phrase, now)}})
	}
	return kb(rows...)
}

// needCallback: bấm nút dạy. Trả về: chữ báo nhanh, tin MỚI cần gửi (kèm nút) hoặc chữ thay cho tin đang bấm.
func needCallback(data string, owner bool, s snapshot, now time.Time) (toast, send string, markup map[string]interface{}, edit string) {
	if !owner {
		return "🔒 Chỉ chủ app dạy được bot.", "", nil, ""
	}
	parts := strings.Split(strings.TrimPrefix(data, needPrefix), ":")
	if len(parts) < 2 {
		return "", "", nil, ""
	}
	p, ok := needPickGet(parts[1], now)
	manual := "Anh gõ tay giúp em: <code>/day cụm từ = mã tuyến</code> (xem cụm chờ dạy: /canday)"
	if !ok {
		return "Nút hết hạn rồi anh.", "", nil, "⌛ Nút đã hết hạn. " + manual
	}
	switch parts[0] {
	case "p": // chọn cụm → hỏi tuyến
		routes := routeChoices(s)
		if len(routes) == 0 {
			return "Chưa thấy tuyến nào hôm nay.", "🎓 «" + esc(p.Phrase) + "»: hiện em chưa thấy tuyến nào để chọn. Anh gõ <code>/day " + esc(p.Phrase) + " = mã tuyến</code> nha.", nil, ""
		}
		needPickSetRoutes(parts[1], routes)
		var rows [][]btn
		var row []btn
		for i, r := range routes {
			row = append(row, btn{clip(r, needBtnRunes), needPrefix + "r:" + parts[1] + ":" + strconv.Itoa(i)})
			if len(row) == needBtnPerRow {
				rows, row = append(rows, row), nil
			}
		}
		if len(row) > 0 {
			rows = append(rows, row)
		}
		rows = append(rows, []btn{{"🚫 Không phải tên xe — bỏ qua", needPrefix + "x:" + parts[1]}})
		return "", "🎓 Anh em gọi «<b>" + esc(p.Phrase) + "</b>» là xe tuyến nào ạ?\n<i>Không có trong các nút thì gõ: /day " + esc(p.Phrase) + " = mã tuyến</i>", kb(rows...), ""
	case "r": // chọn tuyến → học
		if len(parts) != 3 {
			return "", "", nil, ""
		}
		i, err := strconv.Atoi(parts[2])
		if err != nil || i < 0 || i >= len(p.Routes) {
			return "Nút lỗi rồi anh.", "", nil, ""
		}
		needPickDrop(parts[1])
		r := dictCommand("day", []string{"xe " + p.Phrase + " = xe " + p.Routes[i]}, true)
		return "Đã học", "", nil, r + "\n<i>Giờ hỏi «xe " + esc(p.Phrase) + " mấy kiện» là em hiểu. Xem từ điển: /tudien</i>"
	case "x": // không phải tên xe
		needPickDrop(parts[1])
		needLearned(p.Phrase)
		return "Đã bỏ qua", "", nil, "🚫 Đã bỏ qua «" + esc(p.Phrase) + "»."
	}
	return "", "", nil, ""
}

// sendNeedDigest: cuối ngày gửi chủ app các cụm mới bot chưa hiểu, kèm nút dạy.
func sendNeedDigest(cfg Config, now time.Time) {
	text, fresh := needDigest()
	t, ok := cfg.techTarget()
	if text == "" || !ok {
		return
	}
	p := tgSendParams(t.chat, t.thread, text, true)
	p["reply_markup"] = needButtons(fresh, now)
	if err := tgCall(cfg.TelegramToken, "sendMessage", p); err != nil {
		logf("[tudien] Gửi danh sách cụm cần dạy lỗi: %v", err)
	}
}
