package main

// Quét mã để in lại tem: súng quét gõ mã như bàn phím rồi bấm Enter. Trạm in không tự lấy tem (không có đăng nhập
// GHN) mà nhờ bot; tem đi thẳng ra máy in, màn hình không hiện thông tin khách.

import (
	"regexp"
	"strings"
	"sync"
	"time"

	"ghn-tele/inproto"
)

const (
	scanMax   = 40               // súng quét nhầm mã khác thường dài hơn thế này
	scanStale = 20 * time.Second // gõ dở bỏ đó: lần quét sau tính lại từ đầu
	wantGap   = 10 * time.Second // quét trùng tay
	wantAgain = 2 * time.Minute

	keyBack, keyReturn, keyEscape = 0x08, 0x0D, 0x1B
	keyMinus, keyNumMinus         = 0xBD, 0x6D
	keyNum0, keyNum9              = 0x60, 0x69
	keyPacket                     = 0xE7 // chữ do bộ gõ tiếng Việt chèn vào
)

var orderCode = regexp.MustCompile(`^[A-Z0-9]{6,16}$`)

// scanLine: dòng mã đang nhập.
type scanLine struct {
	Text string
	at   time.Time
	ime  bool // bộ gõ tiếng Việt đang chen vào → mã sẽ sai
}

// key: 1 phím. used = phím thuộc về ô này; submit = Enter khi đã có mã.
func (l *scanLine) key(vk uintptr, now time.Time) (used, submit bool) {
	if l.Text != "" && now.Sub(l.at) > scanStale {
		*l = scanLine{}
	}
	c := byte(0)
	switch {
	case vk >= '0' && vk <= '9', vk >= 'A' && vk <= 'Z':
		c = byte(vk)
	case vk >= keyNum0 && vk <= keyNum9:
		c = byte('0' + vk - keyNum0)
	case vk == keyMinus, vk == keyNumMinus:
		c = '-'
	case vk == keyPacket:
		l.ime, l.at = true, now
		return true, false
	case vk == keyReturn:
		return l.Text != "", l.Text != ""
	case vk == keyBack && l.Text != "":
		l.Text, l.at = l.Text[:len(l.Text)-1], now
		return true, false
	case vk == keyEscape && l.Text != "":
		*l = scanLine{}
		return true, false
	default:
		return false, false
	}
	if l.at = now; len(l.Text) < scanMax {
		l.Text += string(rune(c))
	}
	return true, false
}

// take: lấy mã ra và xoá ô. bad = câu hướng dẫn khi mã không dùng được.
func (l *scanLine) take() (code, bad string) {
	text, ime := l.Text, l.ime
	*l = scanLine{}
	if ime {
		return "", "Tắt Unikey (chuyển sang E) rồi quét lại"
	}
	if text == "" {
		return "", "Bấm vào cửa sổ này rồi quét mã trên tem"
	}
	code, _, _ = strings.Cut(text, "-")
	if !orderCode.MatchString(code) || !strings.ContainsAny(code, "ABCDEFGHIJKLMNOPQRSTUVWXYZ") {
		return "", "«" + text + "» không giống mã đơn GHN"
	}
	return code, ""
}

// wantGate: chặn quét trùng.
type wantGate struct {
	mu   sync.Mutex
	last map[string]time.Time
}

func (g *wantGate) pass(code string, now time.Time) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	for k, t := range g.last {
		if now.Sub(t) > wantAgain {
			delete(g.last, k)
		}
	}
	if t, ok := g.last[code]; ok && now.Sub(t) < wantGap {
		return false
	}
	if g.last == nil {
		g.last = map[string]time.Time{}
	}
	g.last[code] = now
	return true
}

// want: xin bot in lại tem.
func (s *station) want(code string, now time.Time) {
	if !s.wants.pass(code, now) {
		return
	}
	if !s.box.alive(now) {
		s.log(kBad, "Chưa in lại được "+code, "Bot trên máy kho đang tắt hoặc mất mạng")
		return
	}
	if err := s.box.put(inproto.Notice{Kind: inproto.NoticeWant, Code: code, Text: "xin in lại tem " + code}, now); err != nil {
		s.log(kBad, "Không lưu được tin báo", err.Error())
	}
	s.log(kInfo, "Đang lấy tem "+code, "Chờ vài giây")
}

// answer: bot trả lời vì sao chưa in được.
func (s *station) answer(q inproto.Request) {
	s.log(kBad, "Chưa in lại được "+plain(q.Label), upperFirst(plain(q.Text)))
}

const plainMax = 200

// plain: chữ hiện lên cửa sổ, bỏ ký tự điều khiển, cắt ngắn.
func plain(s string) string {
	r := []rune(strings.Map(func(r rune) rune {
		if r < ' ' {
			return ' '
		}
		return r
	}, s))
	return string(r[:min(len(r), plainMax)])
}
