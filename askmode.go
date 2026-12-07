package main

// 🤫 Chế độ "Hỏi mới trả lời": bot vẫn quét và ghi nhận xe như thường nhưng KHÔNG tự đăng vào nhóm,
// trừ các loại được giữ (mặc định: ⏰ xe trễ, 🤯 tăng mạnh số kiện, 📊 tổng kết, 🟠 xe đến kho dạng 1 dòng không chuông).
// Chat riêng của chủ app vẫn nhận đầy đủ như cũ. Ai cần gì thì hỏi bot (xequery.go) hoặc gõ /xe.
// Bật / chọn loại giữ: /caidat → 📣 Tin vào nhóm.

import "strconv"

// askKinds: các loại tin công việc chịu ảnh hưởng của chế độ này → mặc định còn đăng nhóm hay không.
var askKinds = map[string]bool{
	"moi": false, "doikien": false, "tangmanh": true, "tre": true, "den": true, "xetai": false,
	"bangiao": false, "mat": false, "ca": false, "tongket": true, "batapp": false,
}

// askAllows: trong chế độ hỏi-mới-trả-lời, loại tin này có vào nhóm không. ok=false → loại không thuộc chế độ.
func (c Config) askAllows(key string) (allow, ok bool) {
	def, ok := askKinds[key]
	if !ok {
		return false, false
	}
	if v, set := c.AskKeep[key]; set {
		return v, true
	}
	return def, true
}

// arrivedShort: tin xe đến kho dạng 1 dòng cho nhóm.
func arrivedShort(it Transport) string {
	s := "🟠 Xe đến kho: <b>" + esc(it.PartnerTransportationCode) + "</b>"
	if !blank(it.RouteScheduleName) {
		s += " · " + esc(it.RouteScheduleName)
	}
	return s + " · " + pkgMini(it.WillDropOff, true) + " · " + fmtTimeShort(it.ArrivalTime)
}

func arrivedListShort(list []Transport) string {
	return "🟠 <b>" + strconv.Itoa(len(list)) + "</b> xe đến kho" + sumKien(list) + " — gõ /xe để xem từng xe"
}

func askLabel(c Config) string {
	if c.AskOnly {
		return "✅ đang bật"
	}
	return "⬜ tắt"
}
