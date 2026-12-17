package main

// /nhatky — chủ app xem nhật ký của máy kho ngay trong chat riêng (khỏi phải mở máy kho).
//   /nhatky            40 dòng mới nhất
//   /nhatky loi        chỉ các dòng lỗi / cảnh báo
//   /nhatky <chữ>      các dòng có chữ đó (vd. mã chuyến, "telegram")
// Mọi dòng được che bí mật (token bot, SESSION, key AI, mật khẩu…) TRƯỚC khi gửi. Đọc tệp ở luồng nền.

import (
	"os"
	"reflect"
	"regexp"
	"strconv"
	"strings"
)

const (
	nhatkyLines    = 40         // số dòng gửi tối đa
	nhatkyReadMax  = 512 * 1024 // chỉ đọc phần cuối tệp
	nhatkyMaxChars = 3500       // vừa 1 tin Telegram (giới hạn 4096) kể cả phần đầu
	nhatkyLineMax  = 300        // 1 dòng quá dài thì cắt
	nhatkyMask     = "•••"
)

var (
	// dòng lỗi / cảnh báo
	reNhatkyErr = regexp.MustCompile(`(?i)lỗi|error|fail|không được|không gửi|chưa gửi|bỏ |❌|⚠️|panic|timeout|deadline|http [45]\d\d`)
	// mẫu bí mật thường gặp (phòng khi bí mật không nằm trong cấu hình)
	reNhatkySecret = []*regexp.Regexp{
		regexp.MustCompile(`bot\d{6,}:[A-Za-z0-9_-]{20,}`),                               // token bot Telegram trong địa chỉ
		regexp.MustCompile(`(?i)bearer\s+[A-Za-z0-9._-]{12,}`),                           // Authorization
		regexp.MustCompile(`eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}`), // JWT (SESSION GHN)
		regexp.MustCompile(`AIza[0-9A-Za-z_-]{20,}`),                                     // key Gemini
		regexp.MustCompile(`gsk_[0-9A-Za-z]{20,}`),                                       // key Groq
		regexp.MustCompile(`sk-[0-9A-Za-z_-]{20,}`),                                      // key Claude / OpenAI
		regexp.MustCompile(`tvly-[0-9A-Za-z_-]{16,}`),                                    // key Tavily
		regexp.MustCompile(`(?i)([?&](key|token|api_key|access_token)=)[^&\s"]+`),
	}
	reNhatkySecretName = regexp.MustCompile(`(?i)token|session|key|secret|hash|pass|pin|salt`)
)

// cfgSecrets: các giá trị bí mật trong cấu hình (cả bản đã mở khoá) để che khỏi nhật ký.
func cfgSecrets(c Config) []string {
	var out []string
	v, t := reflect.ValueOf(c), reflect.TypeOf(c)
	for i := 0; i < t.NumField(); i++ {
		f := v.Field(i)
		if f.Kind() != reflect.String || !reNhatkySecretName.MatchString(t.Field(i).Name) {
			continue
		}
		s := strings.TrimSpace(f.String())
		if len(s) < 8 {
			continue
		}
		out = append(out, s)
		if p, err := openSecret(s); err == nil && len(p) >= 8 && p != s {
			out = append(out, p)
		}
	}
	return out
}

// redactLine: thuần — che bí mật trong 1 dòng nhật ký.
func redactLine(line string, secrets []string) string {
	for _, s := range secrets {
		if s != "" {
			line = strings.ReplaceAll(line, s, nhatkyMask)
		}
	}
	for _, re := range reNhatkySecret {
		line = re.ReplaceAllStringFunc(line, func(m string) string {
			if sm := re.FindStringSubmatch(m); len(sm) > 1 && sm[1] != "" {
				return sm[1] + nhatkyMask // "?key=" giữ tên tham số, che giá trị
			}
			return nhatkyMask
		})
	}
	return line
}

// nhatkyPick: thuần — lấy các dòng khớp bộ lọc (mới nhất ở cuối), tối đa n dòng.
// filter: "" = mọi dòng · "loi" = dòng lỗi · khác = dòng chứa chữ đó (không phân biệt hoa thường, dấu).
func nhatkyPick(text, filter string, n int) (lines []string, matched int) {
	all := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	f := strings.ToLower(strings.TrimSpace(filter))
	ff := foldVi(f)
	for _, l := range all {
		if strings.TrimSpace(l) == "" {
			continue
		}
		ok := true
		switch {
		case f == "":
		case f == "loi" || f == "lỗi":
			ok = reNhatkyErr.MatchString(l)
		default:
			ll := strings.ToLower(l)
			ok = strings.Contains(ll, f) || strings.Contains(foldVi(ll), ff)
		}
		if ok {
			lines = append(lines, l)
		}
	}
	matched = len(lines)
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return lines, matched
}

// readLogTail: phần cuối tệp nhật ký (kèm tệp .old nếu tệp hiện tại còn ngắn).
func readLogTail(path string) string {
	read := func(p string) string {
		f, err := os.Open(p)
		if err != nil {
			return ""
		}
		defer f.Close()
		st, err := f.Stat()
		if err != nil {
			return ""
		}
		off := st.Size() - nhatkyReadMax
		if off < 0 {
			off = 0
		}
		b := make([]byte, st.Size()-off)
		if _, err := f.ReadAt(b, off); err != nil && len(b) == 0 {
			return ""
		}
		s := string(b)
		if off > 0 { // bỏ dòng đầu bị cắt dở
			if i := strings.IndexByte(s, '\n'); i >= 0 {
				s = s[i+1:]
			}
		}
		return s
	}
	cur := read(path)
	if len(cur) < nhatkyReadMax/2 {
		cur = read(path+".old") + cur
	}
	return cur
}

// nhatkyMsg: thuần — dựng tin trả lời từ nội dung nhật ký.
func nhatkyMsg(text, filter string, secrets []string) string {
	lines, matched := nhatkyPick(text, filter, nhatkyLines)
	head := "📜 <b>NHẬT KÝ MÁY KHO</b>"
	switch f := strings.TrimSpace(filter); {
	case f == "loi" || f == "lỗi":
		head += " · chỉ lỗi"
	case f != "":
		head += " · có «" + esc(f) + "»"
	}
	if len(lines) == 0 {
		return head + "\nKhông có dòng nào khớp."
	}
	for i, l := range lines {
		l = redactLine(l, secrets)
		if r := []rune(l); len(r) > nhatkyLineMax {
			l = string(r[:nhatkyLineMax]) + "…"
		}
		lines[i] = l
	}
	// cắt bớt dòng cũ cho vừa 1 tin
	body := strings.Join(lines, "\n")
	for len(lines) > 1 && len(esc(body)) > nhatkyMaxChars {
		lines = lines[1:]
		body = strings.Join(lines, "\n")
	}
	note := ""
	if matched > len(lines) {
		note = " (" + strconv.Itoa(len(lines)) + "/" + strconv.Itoa(matched) + " dòng mới nhất)"
	}
	return head + note + "\n<pre>" + esc(body) + "</pre>\n" +
		"<i>/nhatky loi · /nhatky &lt;mã chuyến&gt; · đã che token, SESSION, key</i>"
}

// nhatkyCommand: đọc tệp ở luồng nền rồi trả lời (chỉ chủ app, chat riêng — kiểm ở nơi gọi).
func nhatkyCommand(cfg Config, t chatTarget, args []string) {
	filter := strings.Join(args, " ")
	safeGo("nhật ký", func() {
		_ = sendTelegramAt(cfg, t, nhatkyMsg(readLogTail(logPath), filter, cfgSecrets(cfg)), true)
	})
}
