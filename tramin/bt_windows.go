package main

// Bluetooth của Windows: mở kênh nối tiếp (SPP) cho điện thoại gọi vào và phát tên máy cho điện thoại tìm. Việc ghép đôi do
// Windows hỏi và giữ, trạm in không tự nhận thiết bị nào.

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

const (
	afBTH, sockStream, protoRFCOMM = 32, 1, 3
	solRFCOMM                      = 3
	soBthAuth                      = 0x80000001 // chỉ nhận máy đã ghép đôi
	soBthMtu                       = 0x80000007
	soBthMtuMax                    = 0x80000008
	solSocket, soRcvBuf            = 0xffff, 0x1002
	btMtu                          = 32 << 10 // xin gói to nhất, Windows tự hạ về mức điện thoại chịu được
	btRcvBuf                       = 1 << 20  // nhận dồn: điện thoại khỏi phải dừng chờ
	nsBTH                          = 16
	svcRegister, svcDelete         = 0, 2
	btAddrLen                      = 30 // SOCKADDR_BTH, xếp khít từng byte
	btBacklog                      = 4
	btAnyPort                      = 0xffffffff
	btFirstPort                    = 1 // app không tìm thấy dịch vụ thì hay gọi thẳng kênh 1
	invalidSock                    = ^uintptr(0)
	btNameMax                      = 40
)

// 00001101-0000-1000-8000-00805F9B34FB: cổng nối tiếp, kiểu app in tem hay gọi.
var sppUUID = syscall.GUID{Data1: 0x1101, Data3: 0x1000, Data4: [8]byte{0x80, 0, 0, 0x80, 0x5f, 0x9b, 0x34, 0xfb}}

var (
	ws2         = syscall.NewLazyDLL("ws2_32.dll")
	pStartup    = ws2.NewProc("WSAStartup")
	pSocket     = ws2.NewProc("socket")
	pBind       = ws2.NewProc("bind")
	pListen     = ws2.NewProc("listen")
	pAccept     = ws2.NewProc("accept")
	pRecv       = ws2.NewProc("recv")
	pSend       = ws2.NewProc("send")
	pCloseSock  = ws2.NewProc("closesocket")
	pSockName   = ws2.NewProc("getsockname")
	pSetSockOpt = ws2.NewProc("setsockopt")
	pSetService = ws2.NewProc("WSASetServiceW")

	pRegEnumVal = syscall.NewLazyDLL("advapi32.dll").NewProc("RegEnumValueW")

	bth         = syscall.NewLazyDLL("bthprops.cpl")
	pFindRadio  = bth.NewProc("BluetoothFindFirstRadio")
	pFindClose  = bth.NewProc("BluetoothFindRadioClose")
	pRadioInfo  = bth.NewProc("BluetoothGetRadioInfo")
	pDeviceInfo = bth.NewProc("BluetoothGetDeviceInfo")
	pIncoming   = bth.NewProc("BluetoothEnableIncomingConnections")
	pDiscover   = bth.NewProc("BluetoothEnableDiscovery")
)

type btRadioInfo struct {
	Size       uint32
	Addr       uint64
	Name       [248]uint16
	Class      uint32
	Subversion uint16
	Maker      uint16
}

type btDeviceInfo struct {
	Size                         uint32
	Addr                         uint64
	Class                        uint32
	Connected, Remembered, Authd int32
	Seen, Used                   syscall.Systemtime
	Name                         [248]uint16
}

type sockAddress struct {
	Addr *byte
	Len  int32
}

type csAddr struct {
	Local, Remote  sockAddress
	Type, Protocol int32
}

type wsaQuerySet struct {
	Size        uint32
	Name        *uint16
	Class       *syscall.GUID
	Version     uintptr
	Comment     *uint16
	NameSpace   uint32
	Provider    uintptr
	Context     *uint16
	Protocols   uint32
	ProtocolPtr uintptr
	Query       *uint16
	Addrs       uint32
	AddrPtr     *csAddr
	Output      uint32
	Blob        uintptr
}

var errNoBT = errors.New("máy này không có Bluetooth hoặc Bluetooth đang tắt")

// withRadio: mượn đầu Bluetooth đầu tiên của máy.
func withRadio(f func(h uintptr) error) error {
	if pFindRadio.Find() != nil {
		return errNoBT
	}
	size := uint32(4)
	var h uintptr
	find, _, _ := pFindRadio.Call(uintptr(unsafe.Pointer(&size)), uintptr(unsafe.Pointer(&h)))
	if find == 0 {
		return errNoBT
	}
	pFindClose.Call(find)
	defer syscall.CloseHandle(syscall.Handle(h))
	return f(h)
}

func radioName() (name string, err error) {
	err = withRadio(func(h uintptr) error {
		i := btRadioInfo{}
		i.Size = uint32(unsafe.Sizeof(i))
		if r, _, _ := pRadioInfo.Call(h, uintptr(unsafe.Pointer(&i))); r != 0 {
			return fmt.Errorf("không đọc được tên Bluetooth (mã %d)", r)
		}
		name = syscall.UTF16ToString(i.Name[:])
		return nil
	})
	return name, err
}

// peerName: tên điện thoại; không đọc được thì vài số cuối của địa chỉ.
func peerName(addr uint64) string {
	name := ""
	_ = withRadio(func(h uintptr) error {
		i := btDeviceInfo{Addr: addr}
		i.Size = uint32(unsafe.Sizeof(i))
		if r, _, _ := pDeviceInfo.Call(h, uintptr(unsafe.Pointer(&i))); r == 0 {
			name = strings.TrimSpace(syscall.UTF16ToString(i.Name[:]))
		}
		return nil
	})
	if name == "" {
		return fmt.Sprintf("…%02X:%02X", byte(addr>>8), byte(addr))
	}
	if r := []rune(name); len(r) > btNameMax {
		name = string(r[:btNameMax]) + "…"
	}
	return name
}

type btConn struct {
	s    uintptr
	once sync.Once
}

func (c *btConn) Read(b []byte) (int, error) {
	if len(b) == 0 {
		return 0, nil
	}
	n, _, err := pRecv.Call(c.s, uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)), 0)
	switch k := int32(n); {
	case k == 0:
		return 0, io.EOF
	case k < 0:
		return 0, err
	default:
		return int(k), nil
	}
}

func (c *btConn) Write(b []byte) (int, error) {
	for sent := 0; sent < len(b); {
		n, _, err := pSend.Call(c.s, uintptr(unsafe.Pointer(&b[sent])), uintptr(len(b)-sent), 0)
		if int32(n) <= 0 {
			return sent, err
		}
		sent += int(int32(n))
	}
	return len(b), nil
}

func (c *btConn) Close() error { c.once.Do(func() { pCloseSock.Call(c.s) }); return nil }

type btListener struct {
	btConn
	addr [btAddrLen]byte
}

func (l *btListener) service(op uintptr) error {
	cs := csAddr{Local: sockAddress{&l.addr[0], btAddrLen}, Type: sockStream, Protocol: protoRFCOMM}
	q := wsaQuerySet{Name: wide("Tram in GHN"), Class: &sppUUID, Comment: wide("In tem"), NameSpace: nsBTH, Addrs: 1, AddrPtr: &cs}
	q.Size = uint32(unsafe.Sizeof(q))
	if r, _, err := pSetService.Call(uintptr(unsafe.Pointer(&q)), op, 0); int32(r) != 0 {
		return err
	}
	return nil
}

func (l *btListener) Close() {
	_ = l.service(svcDelete)
	_ = l.btConn.Close()
}

// Info: kênh đang nhận, và các cổng COM Bluetooth sẵn có của Windows (app có thể nối nhầm vào đó).
func (l *btListener) Info() string {
	t := fmt.Sprintf("kênh %d", binary.LittleEndian.Uint32(l.addr[26:]))
	if c := btComPorts(); len(c) > 0 {
		t += ", Windows còn có " + strings.Join(c, " ")
	}
	return t
}

// btComPorts: các cổng COM Bluetooth của Windows.
func btComPorts() (out []string) {
	var k syscall.Handle
	if syscall.RegOpenKeyEx(syscall.HKEY_LOCAL_MACHINE, wide(`HARDWARE\DEVICEMAP\SERIALCOMM`), 0, syscall.KEY_READ, &k) != nil {
		return nil
	}
	defer syscall.RegCloseKey(k)
	for i := uintptr(0); i < 64; i++ {
		var name, val [128]uint16
		n, size, kind := uint32(len(name)), uint32(len(val)*2), uint32(0)
		if r, _, _ := pRegEnumVal.Call(uintptr(k), i, uintptr(unsafe.Pointer(&name[0])), uintptr(unsafe.Pointer(&n)), 0,
			uintptr(unsafe.Pointer(&kind)), uintptr(unsafe.Pointer(&val[0])), uintptr(unsafe.Pointer(&size))); r != 0 {
			break
		}
		if strings.Contains(strings.ToLower(syscall.UTF16ToString(name[:])), "bthmodem") {
			out = append(out, syscall.UTF16ToString(val[:]))
		}
	}
	return out
}

func (l *btListener) Accept() (io.ReadWriteCloser, string, error) {
	var from [btAddrLen]byte
	n := int32(btAddrLen)
	s, _, err := pAccept.Call(l.s, uintptr(unsafe.Pointer(&from[0])), uintptr(unsafe.Pointer(&n)))
	if s == invalidSock {
		return nil, "", err
	}
	return &btConn{s: s}, peerName(binary.LittleEndian.Uint64(from[2:])), nil
}

var wsaOnce sync.Once

// btOpen: mở kênh nhận. Điện thoại chưa ghép đôi thì Windows không cho nối.
func btOpen() (phoneLink, error) {
	wsaOnce.Do(func() {
		var data [512]byte
		pStartup.Call(0x0202, uintptr(unsafe.Pointer(&data[0])))
	})
	if _, err := radioName(); err != nil {
		return nil, err
	}
	s, _, err := pSocket.Call(afBTH, sockStream, protoRFCOMM)
	if s == invalidSock {
		return nil, fmt.Errorf("không mở được Bluetooth: %w", err)
	}
	l := &btListener{btConn: btConn{s: s}}
	fail := func(step string, err error) (phoneLink, error) {
		_ = l.btConn.Close()
		return nil, fmt.Errorf("Bluetooth chưa nhận được (%s: %w)", step, err)
	}
	on := uint32(1)
	if r, _, err := pSetSockOpt.Call(s, solRFCOMM, soBthAuth, uintptr(unsafe.Pointer(&on)), 4); int32(r) != 0 {
		return fail("khoá ghép đôi", err)
	}
	for _, o := range [][3]uintptr{{solRFCOMM, soBthMtuMax, btMtu}, {solRFCOMM, soBthMtu, btMtu}, {solSocket, soRcvBuf, btRcvBuf}} { // không được cũng vẫn chạy
		v := uint32(o[2])
		pSetSockOpt.Call(s, o[0], o[1], uintptr(unsafe.Pointer(&v)), 4)
	}
	binary.LittleEndian.PutUint16(l.addr[0:], afBTH)
	for _, port := range []uint32{btFirstPort, btAnyPort} {
		binary.LittleEndian.PutUint32(l.addr[26:], port)
		r, _, e := pBind.Call(s, uintptr(unsafe.Pointer(&l.addr[0])), btAddrLen)
		if int32(r) == 0 {
			break
		}
		if port == btAnyPort {
			return fail("bind", e)
		}
	}
	n := int32(btAddrLen)
	if r, _, err := pSockName.Call(s, uintptr(unsafe.Pointer(&l.addr[0])), uintptr(unsafe.Pointer(&n))); int32(r) != 0 {
		return fail("kênh", err)
	}
	if r, _, err := pListen.Call(s, btBacklog); int32(r) != 0 {
		return fail("listen", err)
	}
	if err := l.service(svcRegister); err != nil {
		return fail("đăng ký", err)
	}
	return l, nil
}

// beamer: phát tên máy cho điện thoại tìm, hết giờ tự thôi.
type beamer struct {
	mu    sync.Mutex
	name  string
	until time.Time
	timer *time.Timer
}

func (b *beamer) beaming() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	if time.Now().Before(b.until) {
		return b.name
	}
	return ""
}

func discoverable(on bool) bool {
	if pDiscover.Find() != nil {
		return false
	}
	v := uintptr(0)
	if on {
		v = 1
		pIncoming.Call(0, 1)
	}
	r, _, _ := pDiscover.Call(0, v)
	return r != 0
}

// beam: phát beamFor. Windows chỉ hỏi ghép đôi rõ ràng khi trang Bluetooth đang mở, nên mở luôn trang đó.
func (b *beamer) beam(s *station) {
	name, err := radioName()
	if err != nil {
		s.log(kBad, "Chưa phát được Bluetooth", upperFirst(err.Error()))
		return
	}
	discoverable(true)
	b.mu.Lock()
	b.name, b.until = name, time.Now().Add(beamFor)
	if b.timer != nil {
		b.timer.Stop()
	}
	b.timer = time.AfterFunc(beamFor, b.stop)
	b.mu.Unlock()
	s.log(kInfo, "Đang phát Bluetooth 3 phút", "Trên điện thoại, tìm tên "+name)
	if err := exec.Command("explorer.exe", "ms-settings:bluetooth").Start(); err != nil {
		s.log(kWarn, "Chưa mở được trang Bluetooth của Windows", "Mở Cài đặt → Bluetooth giúp em")
	}
}

func (b *beamer) stop() {
	b.mu.Lock()
	was := !b.until.IsZero()
	b.until = time.Time{}
	b.mu.Unlock()
	if was {
		discoverable(false)
	}
	if u := theUI; u != nil {
		pPostMessage.Call(u.wnd, wmRefresh, 0, 0)
	}
}
