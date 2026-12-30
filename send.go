package main

import "time"

// ---------------------------------------------------------------- gửi tin

// outMsg: một tin cần gửi. Quiet = tin phụ (🔄 🕐 📊 ▶️ ✅): vẫn hiện trong nhóm
// nhưng không rung/chuông, để điện thoại chỉ kêu khi xe đến / xe trễ / có lỗi.
type outMsg struct {
	Text    string
	Quiet   bool
	Kind    string       // loại tin (notify.go) — quyết định nơi nhận
	To      []chatTarget // nil = theo loại tin (tin gửi bù thì chỉ nơi còn thiếu)
	At      int64        // ms lúc tạo tin gốc (tin gửi bù)
	Car     string       `json:",omitempty"` // tin báo đúng 1 xe chưa tới: mã chuyến → gắn nút 📍 Xe ở đâu
	Ref     string       `json:",omitempty"` // mã chuyến của tin "xe đã đến kho" → nhớ để sửa khi bàn giao xong
	Short   string       `json:",omitempty"` // bản 1 dòng cho nhóm khi bật 🤫 hỏi mới trả lời
	Mood    string       `json:",omitempty"` // thả cảm xúc theo tình hình: den / tangmanh / tre / huy / ket
	Kien    int          `json:",omitempty"` // số kiện (chọn cảm xúc cho tin xe đến)
	Sticker bool         `json:",omitempty"` // CŨ: tin sticker xe tải (đã bỏ từ 2.55.8) — giữ trường để nhận ra và bỏ qua tin sót lại
	Done    []doneHit    `json:",omitempty"` // không gửi tin mới: sửa các tin xe đến kho thành ✅ đã bàn giao xong
}

func loud(t string) outMsg  { return outMsg{Text: t} }
func quiet(t string) outMsg { return outMsg{Text: t, Quiet: true} }

// sendBackoff: giờ thử lại ở nơi bị lỗi; hết danh sách thì giữ nhịp cuối tới khi gửi được hoặc quá outboxKeep.
var sendBackoff = []time.Duration{5 * time.Second, 15 * time.Second, 40 * time.Second, 2 * time.Minute}

// deliver: gửi ngay 1 tin, đợi tới khi xong ở mọi nơi hoặc hết các lần thử (dùng cho kiểm thử và gửi trực tiếp).
func deliver(c Config, m outMsg) {
	o := newOutbox()
	o.mem = true
	o.add(newOutboxItem(m))
	for tries := 0; ; {
		did, wait := o.step(c, time.Now())
		if did {
			continue
		}
		if tries++; wait >= outboxIdle || tries > len(sendBackoff) {
			break
		}
		time.Sleep(wait)
	}
	for _, it := range o.items { // chưa gửi được → hàng đợi trên đĩa lo tiếp
		outQ.add(it)
	}
}

// drainQueue: chờ gửi nốt các tin gửi được ngay (trước khi thoát để cập nhật). Tin còn lại nằm trên đĩa, bản mới gửi tiếp.
func drainQueue(max time.Duration) {
	for end := time.Now().Add(max); outQ.busy() && time.Now().Before(end); {
		time.Sleep(200 * time.Millisecond)
	}
}

// watchWake: đánh thức vòng theo dõi (vd. chủ app bấm "Cài ngay").
var watchWake = make(chan struct{}, 1)

func wakeWatch() {
	select {
	case watchWake <- struct{}{}:
	default:
	}
}

// noteMsg: tin mới tạo → nhật ký cho trợ lý AI biết hôm nay bot đã báo gì.
func noteMsg(m outMsg) {
	if k, ok := kindInfo(m.Kind); m.At == 0 && ok && !k.Tech {
		logBotEvent(loadCfg(), m)
	}
}

// enqueue: xếp tin vào hàng đợi trên đĩa; luồng gửi lo phần còn lại.
func enqueue(m outMsg) {
	noteMsg(m)
	outQ.add(newOutboxItem(m))
}

// commitMsgs: ghi trạng thái theo dõi VÀ các tin phát sinh trong cùng 1 lần ghi tệp, rồi mới chuyển sang hàng đợi.
// Tắt máy ở bất kỳ bước nào cũng không mất tin: chưa ghi → lần sau so lại vẫn thấy thay đổi; đã ghi → replayMsgs.
func commitMsgs(seen *SeenStore, msgs []outMsg) {
	for _, m := range msgs {
		noteMsg(m)
		seen.Out = append(seen.Out, newOutboxItem(m))
	}
	saveSeen(seen)
	replayMsgs(seen)
}

// replayMsgs: chuyển tin nằm trong trạng thái sang hàng đợi. Chạy lại không nhân đôi (trùng ID).
func replayMsgs(seen *SeenStore) {
	if len(seen.Out) == 0 {
		return
	}
	for _, it := range seen.Out {
		outQ.add(it)
	}
	if outQ.durable() { // đĩa lỗi thì giữ cả hai nơi
		seen.Out = nil
		saveSeen(seen)
	}
}
