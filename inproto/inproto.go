// Package inproto: giao thức giữa bot và trạm in trên mạng LAN.
//
// Hai bên cùng giữ mã ghép nối. Mỗi lệnh: bot xin số ngẫu nhiên dùng 1 lần (GET /tramin/so), rồi gửi lệnh
// mã hoá AES-GCM gắn với số đó. Máy lạ không đọc được tem, không ra lệnh in được, gửi lại gói cũ cũng vô ích.
package inproto

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	Port       = "47880"
	noncePath  = "/tramin/so"
	cmdPath    = "/tramin/lenh"
	appMark    = "tram-in"
	maxBody    = 16 << 20
	maxNonces  = 256
	nonceLife  = time.Minute
	keyRounds  = 200000 // làm chậm việc dò mã
	codeLen    = 12     // 12 ký tự × 5 bit = 60 bit
	codeGroup  = 4
	codeLetter = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789" // 32 ký tự, bỏ I O 0 1 dễ nhầm
)

// Lệnh.
const (
	OpHello  = "chao"
	OpPrint  = "in"
	OpTest   = "thu"
	OpNew    = "nangcap"   // gói bản mới của trạm in
	OpWait   = "doi"       // lấy tin báo; chưa có thì trạm giữ lại một lúc
	OpLock   = "khoa"      // đặt / bỏ PIN
	OpRoll   = "cuon"      // hỏi / khai cuộn giấy
	OpDriver = "driver"    // khám driver, máy in
	OpFile   = "goidriver" // xin bộ driver của máy in tem, từng khúc (Job/Part)
	OpMode   = "caidatin"  // cài đặt in (DEVMODE) và khổ giấy của máy in tem
	OpBoard  = "bang"      // bot gửi tình hình hàng đợi in cho cửa sổ trạm (Board)
	OpRaw    = "tho"       // dữ liệu driver từ máy kho, chuyển nguyên vẹn tới máy in (Gz + Job/Part/Last)
)

// Việc người đứng ở trạm in bấm, bot làm (Reply.Cmds của OpWait).
const (
	DoPause  = "dung"  // dừng cả máy sau tem đang in
	DoResume = "tiep"  // chạy tiếp từ chỗ dừng
	DoDrop   = "xoa"   // bỏ lượt ID
	DoAgain  = "inlai" // in lại tem mã ID
	DoFirst  = "truoc" // cho lượt ID in trước
	DoBack   = "lui"   // lúc đang dừng: in lại N tem cuối trước khi chạy tiếp. Lúc rảnh: ID = các mã đã hỏi lại, cách nhau bằng BackSep
)

const (
	BackMax = 5 // DoBack: nhiều nhất mấy tem
	BackSep = ","
)

// Cmd: 1 việc. Chỉ giao 1 lần, để lâu thì bỏ, không lưu ra đĩa: lệnh cũ không được tự chạy.
type Cmd struct {
	Do string `json:"do"`
	ID string `json:"id,omitempty"`
	N  int    `json:"n,omitempty"`
}

// BoardJob: 1 lượt in, không có thông tin khách.
type BoardJob struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Done  int    `json:"done,omitempty"`
	Total int    `json:"total,omitempty"` // 0 = không rõ mấy tem
	First bool   `json:"first,omitempty"` // được cho in trước
	Busy  bool   `json:"busy,omitempty"`  // lệnh máy kho đang chuyển sang trạm
}

// Left: số tem còn lại.
func (j BoardJob) Left() int { return max(j.Total-j.Done, 0) }

const BoardWaitMax = 20

// Board: tình hình hàng đợi in của bot.
type Board struct {
	Now    *BoardJob  `json:"now,omitempty"` // đang in, hay lượt đầu hàng lúc tạm dừng
	Wait   []BoardJob `json:"wait,omitempty"`
	More   int        `json:"more,omitempty"` // còn bấy nhiêu lượt không kể tên
	Paused bool       `json:"paused,omitempty"`
	By     string     `json:"by,omitempty"`   // ai bấm tạm dừng; rỗng = máy in có chuyện
	Back   int        `json:"back,omitempty"` // đang dừng hẳn: in lại được tối đa mấy tem cuối
	Last   []string   `json:"last,omitempty"` // máy đang rảnh: các mã vừa in, cũ trước, in lại được mấy tem cuối
	Eta    int        `json:"eta,omitempty"`  // lượt đang in còn mấy phút
	Say    string     `json:"say,omitempty"`  // câu báo ở cửa sổ trạm
	SayID  int64      `json:"sayId,omitempty"`
}

// Cuộn giấy (OpRoll): việc cần làm.
const (
	RollAsk  = ""    // chỉ hỏi
	RollNew  = "moi" // vừa lắp cuộn Size tem (0 = như cuộn trước)
	RollLeft = "con" // chỉnh lại: còn Size tem
	RollOff  = "tat"
	RollYes  = "co" // trả lời «Vừa lắp cuộn mới?»: đúng vậy
	RollKeep = "cu" // … không, vẫn cuộn cũ
	RollMax  = 20000
)

// RollInfo: cuộn giấy và số tem hôm nay.
type RollInfo struct {
	Size   int   `json:"size"` // 0 = chưa khai
	Left   int   `json:"left"`
	At     int64 `json:"at,omitempty"`    // giây Unix, lúc lắp
	Guess  int   `json:"guess,omitempty"` // số lệnh không rõ mấy tem, tính tạm 1
	Today  int   `json:"today,omitempty"`
	Blind  bool  `json:"blind,omitempty"`  // không đọc được hàng đợi in → không đếm được tem in thẳng
	Direct int   `json:"direct,omitempty"` // trong đó in thẳng từ máy có máy in
	Auto   bool  `json:"auto,omitempty"`   // khai theo mét: trạm tự học 1 cuộn ra mấy tem
	Est    bool  `json:"est,omitempty"`    // … mà chưa học được, Size còn là ước tính
}

// Area: khổ giấy driver đang dùng, đơn vị 0,1 mm.
type Area struct {
	W   int `json:"w"`
	H   int `json:"h"`
	InW int `json:"inW"` // phần in được
	InH int `json:"inH"`
	DPI int `json:"dpi"`
}

const (
	labelTenthMM = 800 // tem 80 mm
	labelSlack   = 20  // lệch dưới 2 mm coi như đúng
)

// Is80: vùng in được đúng cỡ tem. Khổ giấy của driver thường tính cả khe giữa hai tem nên hay dài hơn.
func (a Area) Is80() bool {
	near := func(n int) bool { return n >= labelTenthMM-labelSlack && n <= labelTenthMM+labelSlack }
	return near(a.InW) && near(a.InH)
}

// Fits: khổ a in tem 80 × 80 tốt ít nhất bằng khổ b.
func (a Area) Fits(b Area) bool {
	return a.Is80() && (!b.Is80() || min(a.InW, a.InH) >= min(b.InW, b.InH))
}

// DriverInfo: kết quả khám driver và máy in (OpDriver).
type DriverInfo struct {
	Name    string `json:"name"`
	Ver     string `json:"ver,omitempty"`
	Maker   string `json:"maker,omitempty"`
	Port    string `json:"port,omitempty"`
	Bidi    bool   `json:"bidi,omitempty"`   // Windows bật giao tiếp hai chiều
	Status  uint32 `json:"status,omitempty"` // PRINTER_STATUS_… lúc hỏi
	Form    string `json:"form,omitempty"`
	Set     Area   `json:"set"` // khổ đang đặt trong driver
	Got     Area   `json:"got"` // khổ trạm in dùng cho tem của bot
	Counted bool   `json:"counted,omitempty"`
	Pages   int    `json:"pages,omitempty"` // Windows đếm từ lúc dịch vụ in khởi động
	Jobs    int    `json:"jobs,omitempty"`
	Waiting int    `json:"waiting,omitempty"`
	Blind   bool   `json:"blind,omitempty"` // không đọc được hàng đợi
	USBErr  string `json:"usbErr,omitempty"`
	HasLPT  bool   `json:"hasLpt,omitempty"`
	LPT     int    `json:"lpt,omitempty"` // byte tình trạng chuẩn USB
	HasTSPL bool   `json:"hasTspl,omitempty"`
	TSPL    int    `json:"tspl,omitempty"`  // trả lời của lệnh hỏi tình trạng TSPL
	Miles   string `json:"miles,omitempty"` // quãng giấy máy in tự đếm
	Model   string `json:"model,omitempty"`
}

// Tune: chỉnh tem trên giấy. Giá trị 0 = như gốc.
type Tune struct {
	DX   int `json:"dx,omitempty"`   // sang phải, 0,1 mm
	DY   int `json:"dy,omitempty"`   // xuống dưới, 0,1 mm
	Ink  int `json:"ink,omitempty"`  // đậm (+) / nhạt (−), theo nấc
	Zoom int `json:"zoom,omitempty"` // cỡ, % (0 = 100)
	Rot  int `json:"rot,omitempty"`  // xoay theo chiều kim đồng hồ, số lần 90° (0…3)
}

// Giới hạn chỉnh.
const (
	TuneMove    = 100 // ±10 mm
	TuneInk     = 4
	TuneZoomMin = 70
)

// Clamp: đưa về trong giới hạn.
func (t Tune) Clamp() Tune {
	if t.Zoom == 0 {
		t.Zoom = 100
	}
	return Tune{min(max(t.DX, -TuneMove), TuneMove), min(max(t.DY, -TuneMove), TuneMove),
		min(max(t.Ink, -TuneInk), TuneInk), min(max(t.Zoom, TuneZoomMin), 100), (t.Rot%4 + 4) % 4}
}

// PIN khoá cài đặt trên trạm in: số chữ số.
const (
	PINMin = 4
	PINMax = 8
)

// ValidPIN: 4–8 chữ số.
func ValidPIN(s string) bool {
	if len(s) < PINMin || len(s) > PINMax {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// Loại tin (Notice.Kind); rỗng = có người đổi cài đặt, giấy sắp hết…
const (
	NoticeDone = "xong" // in xong cả danh sách
	NoticeRoll = "giay" // hết giấy rồi in lại được: hỏi có phải vừa lắp cuộn mới
	NoticeList = "ds"   // danh sách mã đọc từ điện thoại (Code cách nhau bằng dấu cách, Text = tên điện thoại)
	NoticeWant = "xin"  // trạm in 1.12.0–1.14.2 xin in lại tem Code; bot bỏ qua
)

// Notice: 1 tin trạm in báo bot. ID tăng dần.
type Notice struct {
	ID    int64  `json:"id"`
	At    int64  `json:"at"` // giây Unix
	Text  string `json:"text"`
	Kind  string `json:"kind,omitempty"`
	Code  string `json:"code,omitempty"`
	Miss  int    `json:"miss,omitempty"`  // NoticeList: số tem không đọc được mã
	Batch int64  `json:"batch,omitempty"` // NoticeList: các tin cùng số là cùng 1 lần gửi
	More  bool   `json:"more,omitempty"`  // NoticeList: điện thoại còn đang gửi
	Send  int    `json:"send,omitempty"`  // NoticeList, lúc chốt: tổng ms truyền dữ liệu
	Idle  int    `json:"idle,omitempty"`  // … tổng ms app ngừng giữa các tem
}

type Request struct {
	Tune
	Knob  bool   `json:"knob,omitempty"` // OpWait: Tune ở đây là cài đặt bot đang lưu, và bot hiểu DoTune
	Op    string `json:"op"`
	Label string `json:"label,omitempty"` // mã đơn, để đặt tên lệnh in
	PNG   []byte `json:"png,omitempty"`
	Ver   string `json:"ver,omitempty"` // OpNew: số bản, chữ ký, tệp nén
	Sig   []byte `json:"sig,omitempty"`
	Gz    []byte `json:"gz,omitempty"`
	Ack   int64  `json:"ack,omitempty"` // OpWait: đã nhận các tin tới số này
	PIN   string `json:"pin,omitempty"` // OpLock: rỗng = bỏ PIN
	Job   string `json:"job,omitempty"`
	Part  int    `json:"part,omitempty"`
	Last  bool   `json:"last,omitempty"`
	Roll  string `json:"roll,omitempty"` // OpRoll
	Board *Board `json:"board,omitempty"`
	Go    int64  `json:"go,omitempty"` // lần cuối có người bấm In tiếp ở bot; tăng dần
	Size  int    `json:"size,omitempty"`
	Est   bool   `json:"est,omitempty"` // OpRoll: Size tính từ số mét
}

type Reply struct {
	OK      bool        `json:"ok"`
	Held    bool        `json:"held,omitempty"`   // máy đang bị tạm dừng ở trạm
	Queued  bool        `json:"queued,omitempty"` // đã gửi vào hàng đợi, chưa rõ giấy ra chưa
	Msg     string      `json:"msg,omitempty"`
	PC      string      `json:"pc,omitempty"`
	Printer string      `json:"printer,omitempty"`
	Ver     string      `json:"ver,omitempty"`    // bản trạm in; trống = 1.0.0
	Locked  bool        `json:"locked,omitempty"` // có đặt PIN
	Driver  string      `json:"driver,omitempty"` // OpHello: driver của máy in tem
	Notices []Notice    `json:"notices,omitempty"`
	Cmds    []Cmd       `json:"cmds,omitempty"`  // OpWait
	Probe   *DriverInfo `json:"probe,omitempty"` // OpDriver
	Roll    *RollInfo   `json:"roll,omitempty"`  // OpRoll
	Mode    []byte      `json:"mode,omitempty"`  // OpMode, kèm Probe.Set
	Gz      []byte      `json:"gz,omitempty"`    // OpFile: 1 khúc; Total, Sum: cả tệp
	Total   int64       `json:"total,omitempty"`
	Sum     string      `json:"sum,omitempty"`   // sha256
	Phone   []string    `json:"phone,omitempty"` // OpHello: mấy việc gần nhất của phần nhận in từ điện thoại
}

var (
	ErrKey     = errors.New("mã ghép nối không khớp")
	ErrStation = errors.New("không phải trạm in")
	// ErrUnsure: đã gửi lệnh nhưng mất liên lạc trước khi có trả lời — có thể đã in.
	ErrUnsure = errors.New("mất liên lạc giữa chừng, có thể tem đã in")
)

// NewCode: mã ghép nối mới, dạng XXXX-XXXX-XXXX.
func NewCode() (string, error) {
	b := make([]byte, codeLen)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	for i := range b {
		b[i] = codeLetter[int(b[i])%len(codeLetter)]
	}
	return Pretty(string(b)), nil
}

// Pretty: thêm gạch cho dễ đọc.
func Pretty(code string) string {
	var parts []string
	for ; len(code) > codeGroup; code = code[codeGroup:] {
		parts = append(parts, code[:codeGroup])
	}
	return strings.Join(append(parts, code), "-")
}

// CleanCode: bỏ gạch, dấu cách, viết hoa; sai dạng → "".
func CleanCode(s string) string {
	s = strings.ToUpper(strings.NewReplacer("-", "", " ", "", "–", "", "—", "").Replace(s))
	if len(s) != codeLen {
		return ""
	}
	for _, r := range s {
		if !strings.ContainsRune(codeLetter, r) {
			return ""
		}
	}
	return s
}

// Key: khoá mã hoá suy từ mã ghép nối.
type Key struct{ gcm cipher.AEAD }

func NewKey(code string) Key {
	k := []byte(CleanCode(code))
	sum := sha256.Sum256([]byte("ghn-tele:tram-in:v1"))
	out := sum[:]
	for i := 0; i < keyRounds; i++ {
		m := hmac.New(sha256.New, k)
		m.Write(out)
		out = m.Sum(out[:0])
	}
	b, err := aes.NewCipher(out)
	if err != nil {
		panic(err) // độ dài khoá luôn đúng 32 byte
	}
	g, err := cipher.NewGCM(b)
	if err != nil {
		panic(err)
	}
	return Key{g}
}

func (k Key) seal(v interface{}, bind string) ([]byte, error) {
	plain, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	n := make([]byte, k.gcm.NonceSize())
	if _, err := rand.Read(n); err != nil {
		return nil, err
	}
	return k.gcm.Seal(n, n, plain, []byte(bind)), nil
}

func (k Key) open(data []byte, bind string, v interface{}) error {
	ns := k.gcm.NonceSize()
	if len(data) < ns {
		return ErrKey
	}
	plain, err := k.gcm.Open(nil, data[:ns], data[ns:], []byte(bind))
	if err != nil {
		return ErrKey
	}
	return json.Unmarshal(plain, v)
}

type nonceReply struct {
	App string `json:"app"`
	N   string `json:"n"`
}

// Server: phía trạm in. Handle chỉ được gọi khi đúng mã ghép nối.
type Server struct {
	Handle func(Request) Reply

	mu     sync.Mutex
	key    Key
	nonces map[string]time.Time
}

func (s *Server) SetKey(k Key) { s.mu.Lock(); s.key = k; s.mu.Unlock() }

func (s *Server) issue(now time.Time) (string, bool) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", false
	}
	n := hex.EncodeToString(b)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.nonces == nil {
		s.nonces = map[string]time.Time{}
	}
	for k, t := range s.nonces {
		if now.Sub(t) > nonceLife {
			delete(s.nonces, k)
		}
	}
	if len(s.nonces) >= maxNonces {
		return "", false
	}
	s.nonces[n] = now
	return n, true
}

// take: số chỉ dùng được 1 lần.
func (s *Server) take(n string, now time.Time) (Key, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.nonces[n]
	delete(s.nonces, n)
	return s.key, ok && now.Sub(t) <= nonceLife
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.Method == http.MethodGet && r.URL.Path == noncePath:
		n, ok := s.issue(time.Now())
		if !ok {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		_ = json.NewEncoder(w).Encode(nonceReply{appMark, n})
	case r.Method == http.MethodPost && r.URL.Path == cmdPath:
		n := r.Header.Get("X-So")
		key, ok := s.take(n, time.Now())
		if !ok {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
		var req Request
		if err != nil || key.gcm == nil || key.open(data, "hoi|"+n, &req) != nil {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		out, err := key.seal(s.Handle(req), "dap|"+n)
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		_, _ = w.Write(out)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

// client: không đi qua proxy hệ thống — trạm in luôn ở mạng LAN.
var client = &http.Client{Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true,
	DialContext: (&net.Dialer{Timeout: 2 * time.Second}).DialContext}}

const nonceTimeout = 4 * time.Second

func getNonce(addr string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), nonceTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", "http://"+addr+noncePath, nil)
	if err != nil {
		return "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var r nonceReply
	if json.NewDecoder(io.LimitReader(resp.Body, 1024)).Decode(&r) != nil || r.App != appMark || r.N == "" {
		return "", ErrStation
	}
	return r.N, nil
}

// Call: phía bot — gửi 1 lệnh tới addr (máy:cổng). Không tự gửi lại (tránh in 2 lần).
func Call(addr string, key Key, q Request, timeout time.Duration) (Reply, error) {
	var out Reply
	n, err := getNonce(addr)
	if err != nil {
		return out, err
	}
	body, err := key.seal(q, "hoi|"+n)
	if err != nil {
		return out, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "POST", "http://"+addr+cmdPath, bytes.NewReader(body))
	if err != nil {
		return out, err
	}
	req.Header.Set("X-So", n)
	resp, err := client.Do(req)
	if err != nil {
		return out, ErrUnsure
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusForbidden {
		return out, ErrKey
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil || resp.StatusCode != http.StatusOK {
		return out, ErrUnsure
	}
	return out, key.open(data, "dap|"+n, &out)
}
