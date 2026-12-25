package main

import (
	"bufio"
	"fmt"
	"io"
	"strings"

	"ghn-tele/winkit"
)

// system: mọi thứ chạm vào Windows / mạng — thay bằng bản giả khi test.
type system interface {
	HostName() string
	IPs() []string
	Printers() ([]winkit.Printer, error)
	Drivers() ([]string, error)
	PublicNetwork() bool
	Admin(script string) error // hiện hộp hỏi quyền của Windows
	Scan() []string
	Shares(host string) ([]string, uint32) // tên máy in chia sẻ; mã lỗi Windows (0 = được)
	Connect(path string) uint32
	SetDefault(name string) error
	Login(host string) // mở cửa sổ đăng nhập của Windows; tiện ích không đọc mật khẩu
	TestPage(name string) error
	Preferences(name string) error
}

type app struct {
	in  *bufio.Reader
	out io.Writer
	sys system
	eof bool
}

func (a *app) say(f string, v ...interface{}) { fmt.Fprintf(a.out, f+"\n", v...) }

func (a *app) ask(q string) string {
	fmt.Fprint(a.out, q+" ")
	s, err := a.in.ReadString('\n')
	if err != nil {
		a.eof = true
	}
	return strings.TrimSpace(s)
}

func (a *app) yes(q string) bool {
	s := strings.ToLower(a.ask(q + " (c = có, Enter = không):"))
	return s == "c" || s == "co" || s == "có"
}

func (a *app) run() {
	for !a.eof {
		a.say("\n=== MÁY IN LAN %s ===  máy này: %s  %s", version, a.sys.HostName(), strings.Join(a.sys.IPs(), ", "))
		a.say("1. Máy này CÓ máy in → chia sẻ cho máy khác")
		a.say("2. Máy KHO → dò và cài máy in ở máy khác")
		a.say("3. Chọn máy in mặc định, khổ giấy, in thử")
		a.say("4. Xem máy in và tình trạng mạng")
		a.say("5. Ngừng chia sẻ máy in")
		a.say("0. Thoát")
		switch a.ask("Chọn:") {
		case "1":
			a.share()
		case "2":
			a.find()
		case "3":
			a.tune()
		case "4":
			a.status()
		case "5":
			a.unshare()
		case "0":
			return
		}
	}
}

func (a *app) choose(ps []winkit.Printer) (winkit.Printer, bool) {
	for i, p := range ps {
		a.say("  %d. %s%s", i+1, p.Name, marks(p))
	}
	i, ok := pick(a.ask("Chọn số máy in (Enter = quay lại):"), len(ps))
	if !ok {
		return winkit.Printer{}, false
	}
	return ps[i], true
}

func marks(p winkit.Printer) string {
	var m []string
	if p.Default {
		m = append(m, "mặc định")
	}
	if p.Shared {
		m = append(m, "đang chia sẻ: "+p.Share)
	}
	if p.Offline {
		m = append(m, "đang ngoại tuyến")
	}
	if len(m) == 0 {
		return ""
	}
	return "  [" + strings.Join(m, " · ") + "]"
}

func (a *app) local() []winkit.Printer {
	ps, err := a.sys.Printers()
	if err != nil {
		a.say("Không đọc được danh sách máy in: %v", err)
		return nil
	}
	ps = winkit.Real(ps)
	if len(ps) == 0 {
		a.say("Máy này chưa có máy in thật nào.")
	}
	return ps
}

func (a *app) share() {
	var ps []winkit.Printer
	for _, p := range a.local() {
		if !strings.HasPrefix(p.Name, `\\`) && !strings.HasPrefix(p.Port, `\\`) { // chỉ máy in cắm ở máy này
			ps = append(ps, p)
		}
	}
	if len(ps) == 0 {
		a.say("Không có máy in cắm trực tiếp để chia sẻ. Cài driver và in thử ở máy này trước.")
		return
	}
	p, ok := a.choose(ps)
	if !ok {
		return
	}
	name := cleanShare(a.ask("Tên chia sẻ, không dấu (Enter = TEM):"))
	if name == "" {
		name = "TEM"
	}
	private := false
	if a.sys.PublicNetwork() {
		a.say("Mạng đang để Public nên máy khác không thấy máy này.")
		if !a.yes("Đây có phải mạng của kho, tin cậy được, để đổi sang Private?") {
			a.say("Dừng lại, chưa đổi gì.")
			return
		}
		private = true
	}
	a.say("Sẽ chia sẻ «%s» với tên %s và mở tường lửa chia sẻ cho mạng Private.", p.Name, name)
	if !a.yes("Làm luôn?") {
		return
	}
	if err := a.sys.Admin(scriptShare(p.Name, name, private)); err != nil {
		a.say("CHƯA ĐƯỢC: %v", err)
		return
	}
	a.say("XONG. Sang máy kho mở tiện ích này, chọn mục 2. Dò không ra thì gõ một trong các IP sau:")
	for _, ip := range a.sys.IPs() {
		a.say("   %s", unc(ip, name))
	}
}

func (a *app) unshare() {
	var ps []winkit.Printer
	for _, p := range a.local() {
		if p.Shared {
			ps = append(ps, p)
		}
	}
	if len(ps) == 0 {
		a.say("Không có máy in nào đang chia sẻ.")
		return
	}
	if p, ok := a.choose(ps); ok {
		if err := a.sys.Admin(scriptUnshare(p.Name)); err != nil {
			a.say("CHƯA ĐƯỢC: %v", err)
			return
		}
		a.say("Đã ngừng chia sẻ «%s».", p.Name)
	}
}

func (a *app) find() {
	a.say("Đang dò các máy cùng mạng, khoảng vài giây…")
	hosts := a.sys.Scan()
	type found struct{ host, share string }
	var list []found
	var locked []string
	for _, h := range hosts {
		shares, code := a.sys.Shares(h)
		for _, s := range shares {
			list = append(list, found{h, s})
		}
		if needLogin(code) {
			locked = append(locked, h)
		}
	}
	for i, f := range list {
		a.say("  %d. %s", i+1, unc(f.host, f.share))
	}
	if len(locked) > 0 {
		a.say("Máy cần đăng nhập mới xem được: %s", strings.Join(locked, ", "))
	}
	if len(list) == 0 {
		a.say("Chưa thấy máy in chia sẻ nào (%d máy đang mở chia sẻ).", len(hosts))
	}
	s := a.ask("Chọn số, hoặc gõ IP máy có máy in (Enter = quay lại):")
	if i, ok := pick(s, len(list)); ok && !strings.Contains(s, ".") {
		a.install(list[i].host, list[i].share)
		return
	}
	if s == "" {
		return
	}
	host := strings.Trim(s, `\ `)
	if !validHost(host) {
		a.say("IP hoặc tên máy không hợp lệ.")
		return
	}
	a.byHost(host)
}

func (a *app) byHost(host string) {
	shares, code := a.sys.Shares(host)
	if needLogin(code) {
		a.login(host)
		shares, code = a.sys.Shares(host)
	}
	if code != 0 {
		a.say("%s", explain(code))
		return
	}
	if len(shares) == 0 {
		a.say("Vào được máy %s nhưng nó chưa chia sẻ máy in nào. Chạy mục 1 trên máy đó.", host)
		return
	}
	for i, s := range shares {
		a.say("  %d. %s", i+1, unc(host, s))
	}
	if i, ok := pick(a.ask("Chọn số máy in:"), len(shares)); ok {
		a.install(host, shares[i])
	}
}

func (a *app) login(host string) {
	a.say("Windows sẽ mở cửa sổ đăng nhập. Nhập tài khoản và mật khẩu Windows của máy %s, tick Remember.", host)
	a.say("Tiện ích không đọc và không lưu mật khẩu.")
	a.sys.Login(host)
	a.ask("Đăng nhập xong thì bấm Enter:")
}

func (a *app) install(host, share string) {
	path := unc(host, share)
	a.say("Đang cài %s…", path)
	code := a.sys.Connect(path)
	if needLogin(code) {
		a.say("%s", explain(code))
		a.login(host)
		code = a.sys.Connect(path)
	}
	name := path
	if code != 0 {
		a.say("%s", explain(code))
		if !needLocalPort(code) {
			return
		}
		var ok bool
		if name, ok = a.installLocalPort(host, share); !ok {
			return
		}
	} else if n := a.nameOf(host, share); n != "" {
		name = n
	}
	a.say("ĐÃ CÀI «%s».", name)
	a.finish(name)
}

// nameOf: Windows có thể đặt tên máy in khác đường dẫn đã gõ → tìm tên thật.
func (a *app) nameOf(host, share string) string {
	ps, _ := a.sys.Printers()
	for _, p := range ps {
		if strings.EqualFold(p.Name, unc(host, share)) ||
			(strings.HasPrefix(strings.ToLower(p.Name), strings.ToLower(`\\`+host+`\`)) && strings.EqualFold(p.Share, share)) {
			return p.Name
		}
	}
	return ""
}

func (a *app) installLocalPort(host, share string) (string, bool) {
	if !a.yes("Thử cách «cổng nội bộ» với driver có sẵn trên máy này?") {
		return "", false
	}
	ds, err := a.sys.Drivers()
	if err != nil || len(ds) == 0 {
		a.say("Không đọc được danh sách driver. Cài driver của hãng máy in rồi thử lại.")
		return "", false
	}
	for i, d := range ds {
		a.say("  %d. %s", i+1, d)
	}
	i, ok := pick(a.ask("Chọn ĐÚNG driver của máy in (không có thì Enter, cài driver của hãng trước):"), len(ds))
	if !ok {
		return "", false
	}
	name := share + " (" + host + ")"
	if err := a.sys.Admin(scriptLocalPort(name, ds[i], unc(host, share))); err != nil {
		a.say("CHƯA ĐƯỢC: %v", err)
		return "", false
	}
	return name, true
}

func (a *app) tune() {
	if ps := a.local(); len(ps) > 0 {
		if p, ok := a.choose(ps); ok {
			a.finish(p.Name)
		}
	}
}

func (a *app) finish(name string) {
	if a.yes("Đặt làm máy in mặc định (bot in ra máy in này)?") {
		if err := a.sys.SetDefault(name); err != nil {
			a.say("Chưa đặt được: %v", err)
		} else {
			a.say("Đã đặt mặc định, Windows sẽ không tự đổi nữa.")
		}
	}
	if a.yes("Mở chỗ chỉnh khổ giấy (chọn 80×80 mm)?") {
		if err := a.sys.Preferences(name); err != nil {
			a.say("Không mở được: %v", err)
		}
	}
	if a.yes("In thử một trang?") {
		if err := a.sys.TestPage(name); err != nil {
			a.say("Không gửi được: %v", err)
		} else {
			a.say("Đã gửi trang thử. Nhìn máy in xem giấy có ra không.")
		}
	}
}

func (a *app) status() {
	for _, p := range a.local() {
		a.say("• %s%s\n    driver: %s · cổng: %s", p.Name, marks(p), p.Driver, p.Port)
	}
	if a.sys.PublicNetwork() {
		a.say("Mạng: Public → máy khác không thấy máy này.")
	} else {
		a.say("Mạng: không để Public, ổn.")
	}
}
