package main

import (
	"strings"

	"ghn-tele/inproto"
)

// Cấu hình app (config.json) và các giá trị mặc định suy ra từ nó.

type Config struct {
	Session          string          `json:"session"`
	LocationID       string          `json:"locationId"`
	TelegramToken    string          `json:"telegramToken"`
	TelegramChat     string          `json:"telegramChat"`         // nhóm (số âm) hoặc @kenh
	TelegramThread   int             `json:"telegramThread"`       // topic của nhóm forum
	TelegramPersonal string          `json:"telegramPersonalChat"` // chat riêng của anh
	NotifyMode       string          `json:"notifyMode"`           // group | personal | both
	Limit            int             `json:"limit"`
	NotifyUpcoming   *bool           `json:"notifyUpcoming"`
	LiveMin          *int            `json:"liveMin"`
	WatchFrom        string          `json:"watchFrom"`
	SessionEnc       string          `json:"sessionEnc,omitempty"`       // SESSION đã mã hoá (chỉ trên đĩa, xem config_seal.go)
	TokenEnc         string          `json:"telegramTokenEnc,omitempty"` // token bot đã mã hoá
	WatchTo          string          `json:"watchTo"`
	WatchSet         bool            `json:"watchSet,omitempty"` // khung giờ do chủ app tự đặt (22:00 là giờ thật, không phải mặc định cũ)
	Shifts           string          `json:"shifts"`
	AutoSession      *bool           `json:"autoSession"`
	PinHash          string          `json:"pinHash,omitempty"`    // PIN dừng/sửa (trống = mặc định 1234)
	BackupSalt       string          `json:"backupSalt,omitempty"` // muối + khoá sao lưu (tạo từ PIN, khoá bằng DPAPI) để tự sao lưu không cần hỏi PIN
	BackupKey        string          `json:"backupKey,omitempty"`
	BackupPin        string          `json:"backupPin,omitempty"`     // PinHash lúc nhớ khoá sao lưu
	Paused           bool            `json:"paused,omitempty"`        // tạm dừng báo (lệnh /tat)
	HandoverMin      *int            `json:"handoverMin,omitempty"`   // báo xe kẹt bàn giao quá N phút (0 = tắt)
	Handover90       bool            `json:"handover90,omitempty"`    // đã chuyển 60 → 90 phút (1 lần, theo ý chủ app)
	UpdateRepo       string          `json:"updateRepo,omitempty"`    // GitHub owner/repo chứa bản phát hành
	AutoUpdate       *bool           `json:"autoUpdate,omitempty"`    // tự cài bản mới ngoài giờ (mặc định bật)
	UpdateApprove    *bool           `json:"updateApprove,omitempty"` // bản mới phải được chủ app duyệt (xem có gì mới) mới cài — mặc định bật
	ManagerName      string          `json:"managerName,omitempty"`   // tên hiển thị người quản lý (/quanly)
	ManagerUser      string          `json:"managerUser,omitempty"`   // @username Telegram của chủ app (tự lấy)
	GroupMsg         map[string]bool `json:"groupMsg,omitempty"`      // loại tin → có đăng vào nhóm không (thiếu = mặc định)
	TechChat         string          `json:"techChat,omitempty"`      // nơi nhận tin kỹ thuật (trống = chat riêng chủ app)
	TechThread       int             `json:"techThread,omitempty"`
	AIEnabled        bool            `json:"aiEnabled,omitempty"`   // trợ lý AI trả lời trong nhóm
	GeminiKey        string          `json:"geminiKey,omitempty"`   // đã mã hoá (DPAPI) — không phải key gốc
	ClaudeKey        string          `json:"claudeKey,omitempty"`   // đã mã hoá (DPAPI)
	GeminiModel      string          `json:"geminiModel,omitempty"` // tự dò khi nhập key
	ClaudeModel      string          `json:"claudeModel,omitempty"`
	GeminiDaily      int             `json:"geminiDaily,omitempty"` // giới hạn lượt/ngày (0 = mặc định)
	ClaudeDaily      int             `json:"claudeDaily,omitempty"`
	GroqKey          string          `json:"groqKey,omitempty"`      // AI dự phòng (mã hoá)
	TavilyKey        string          `json:"tavilyKey,omitempty"`    // key tra web Tavily (mã hoá)
	CkAPIID          string          `json:"ckApiId,omitempty"`      // 🎁 tự nhận quà: api_id Telegram của chủ app
	CkAPIHash        string          `json:"ckApiHash,omitempty"`    // api_hash (mã hoá)
	CkKey            string          `json:"ckKey,omitempty"`        // khoá mã hoá phiên đăng nhập (mã hoá)
	CkBot            string          `json:"ckBot,omitempty"`        // bot nhận quà
	CkText           string          `json:"ckText,omitempty"`       // lệnh gửi để bot hiện nút (mặc định /me)
	CkButton         string          `json:"ckButton,omitempty"`     // chữ trên nút cần bấm (mặc định "Quà mỗi ngày"; "-" = chỉ gửi lệnh, không bấm)
	CkAt             string          `json:"ckAt,omitempty"`         // giờ chạy mỗi ngày "12:05"
	CkOff            bool            `json:"ckOff,omitempty"`        // tạm tắt
	CkUser           string          `json:"ckUser,omitempty"`       // tên tài khoản đã đăng nhập
	AskOnly          bool            `json:"askOnly,omitempty"`      // 🤫 hỏi mới trả lời: không tự đăng tin xe vào nhóm
	NoLearn          bool            `json:"noLearn,omitempty"`      // tắt tự học cuối ngày (/tuhoc tat)
	XePlain          bool            `json:"xePlain,omitempty"`      // trả lời tình hình xe bằng câu tự ghép, không nhờ AI nói lại
	AskKeep          map[string]bool `json:"askKeep,omitempty"`      // loại tin vẫn đăng nhóm khi AskOnly
	AutoDelHours     int             `json:"autoDelHours,omitempty"` // tự dọn tin cũ sau N giờ (0 = tắt)
	NoReact          bool            `json:"noReact,omitempty"`
	NoChatReact      bool            `json:"noChatReact,omitempty"` // tắt thả cảm xúc vào tin của anh em (/camxuc tat)      // tắt thả cảm xúc theo tình hình xe
	ReactHot         int             `json:"reactHot,omitempty"`    // mốc "nhiều kiện" (🔥), mặc định 150
	NoAdapt          bool            `json:"noAdapt,omitempty"`
	RichTable        bool            `json:"richTable,omitempty"`       // /backlog gửi dạng bảng (rich message)
	PeekGroup        bool            `json:"peekGroup,omitempty"`       // 👀 Tem: ảnh hiện trong nhóm, chỉ người bấm thấy
	DonPhone         bool            `json:"donPhone,omitempty"`        // người gửi mã trong nhóm xem được số khách (/don sdt bat)
	DonGroup         bool            `json:"donGroup,omitempty"`        // anh em trong nhóm kho dùng /don tra đơn (/don nhom bat)
	PrintGroup       bool            `json:"printGroup,omitempty"`      // anh em trong nhóm kho in tem, không có ảnh (/in nhom bat)
	PhoneAuto        bool            `json:"phoneAuto,omitempty"`       // danh sách từ app GHN trên điện thoại: đủ mã là in luôn (/in dt bat)
	NoPhotoCode      bool            `json:"noPhotoCode,omitempty"`     // ảnh không kèm lời thì không đọc mã vạch (/in chup tat)
	NoSplitTag       bool            `json:"noSplitTag,omitempty"`      // không in tem ngăn đầu danh sách dài (/in ngan tat)
	PrintPaper       bool            `json:"printPaper,omitempty"`      // /in in giấy ra máy kho (/in may bat); mặc định chỉ gửi ảnh tem
	StationKey       string          `json:"stationKey,omitempty"`      // mã ghép nối trạm in (mã hoá) — có thì /in in giấy ở trạm in (/in tram)
	StationAuto      bool            `json:"stationAuto,omitempty"`     // /in ra giấy ở trạm in ngay, khỏi bấm nút (/in may bat)
	StationTune      inproto.Tune    `json:"stationTune"`               // chỉnh lề, độ đậm, cỡ tem (/in chinh)
	StationSeen      int64           `json:"stationSeen,omitempty"`     // số tin báo mới nhất đã nhận từ trạm in
	NhanStyle        int             `json:"nhanStyle,omitempty"`       // kiểu nhãn chữ to dùng lần gần nhất (1…6)
	NoStationWatch   bool            `json:"noStationWatch,omitempty"`  // tắt nhắc khi trạm in mất kết nối (/in nhac tat)
	StationAddr      string          `json:"stationAddr,omitempty"`     // máy:cổng của trạm in lần gần nhất; đổi IP thì bot tự dò lại
	NoAIStream       bool            `json:"noAIStream,omitempty"`      // tắt AI trả lời hiện dần từng chữ (/hiendan tat)
	NoShiftWeather   bool            `json:"noShiftWeather,omitempty"`  // tắt dòng thời tiết trong tin đầu ca (/thoitietca tat)     // tắt tự giãn nhịp quét theo thói quen xe đã học (/nhip tat)
	NoAISummary      bool            `json:"noAISummary,omitempty"`     // tắt lời bình AI trong tổng kết cuối ngày
	NoRemarkPreview  bool            `json:"noRemarkPreview,omitempty"` // không gửi chủ app duyệt lời bình trước tổng kết (/loibinh duyet tat)
	GroqModel        string          `json:"groqModel,omitempty"`
	GroqDaily        int             `json:"groqDaily,omitempty"`
	AITone           string          `json:"aiTone,omitempty"`       // giọng bot: nghiem / vui / cute
	AIToneLvl        int             `json:"aiToneLvl,omitempty"`    // mức 1–3
	WeatherPlace     string          `json:"weatherPlace,omitempty"` // nơi lấy thời tiết cho bot (mặc định Huế)
	WeatherLat       float64         `json:"weatherLat,omitempty"`
	WeatherLon       float64         `json:"weatherLon,omitempty"`
	HeartbeatURL     string          `json:"heartbeatUrl,omitempty"` // link healthchecks.io — báo khi máy kho tắt
	AutoStart        *bool           `json:"autoStart,omitempty"`    // false = đã gỡ tự chạy ở mục 6
	ChromeDir        string          `json:"chromeDir"`
	LateMin          *int            `json:"lateMin"` // báo xe trễ quá N phút (0 = tắt)
	FastMin          *int            `json:"fastMin"` // quét nhanh khi có xe sắp tới (0 = tắt)
}

// lateMin: quá giờ dự kiến bao nhiêu phút thì báo ⏰ (mặc định 30, 0 = tắt).
func (c Config) lateMin() int {
	if c.LateMin == nil {
		return 30
	}
	if *c.LateMin < 0 {
		return 0
	}
	return *c.LateMin
}

// defaultFastMin: nhịp quét nhanh mặc định. Trước 2.56.1 là 2 phút — nâng lên 5 để nhẹ tải cho máy chủ GHN.
const defaultFastMin = 5

// fastMin: chu kỳ quét khi có xe sắp tới trong 30 phút (mặc định 5, 0 = tắt).
// Không bao giờ chậm hơn liveMin.
func (c Config) fastMin() int {
	f := defaultFastMin
	if c.FastMin != nil {
		f = *c.FastMin
	}
	if f <= 0 || f >= c.liveMin() {
		return 0
	}
	return f
}

// shiftsOff: anh không muốn tin đầu ca.
func (c Config) shiftsOff() bool {
	switch strings.ToLower(strings.TrimSpace(c.Shifts)) {
	case "off", "tắt", "tat", "0", "-", "khong", "không":
		return true
	}
	return false
}

func (c Config) notifyMode() string {
	m := strings.ToLower(strings.TrimSpace(c.NotifyMode))
	if m != "group" && m != "personal" && m != "both" {
		if c.TelegramChat != "" && c.TelegramPersonal != "" {
			return "both"
		}
		if c.TelegramPersonal != "" && c.TelegramChat == "" {
			return "personal"
		}
		return "group"
	}
	return m
}

type chatTarget struct {
	chat   string
	thread int
	secret bool   // ảnh có thông tin khách: chặn chuyển tiếp và lưu
	only   string // tin riêng trong nhóm: chỉ người này (và bot) thấy
}

// targets: nơi nhận tin theo chế độ đã chọn (bỏ qua nơi chưa có ID).
func (c Config) targets() []chatTarget {
	var out []chatTarget
	mode := c.notifyMode()
	if (mode == "group" || mode == "both") && c.TelegramChat != "" {
		out = append(out, chatTarget{chat: c.TelegramChat, thread: c.TelegramThread})
	}
	if (mode == "personal" || mode == "both") && c.TelegramPersonal != "" {
		out = append(out, chatTarget{chat: c.TelegramPersonal, thread: 0})
	}
	if len(out) == 0 && c.TelegramChat != "" {
		out = append(out, chatTarget{chat: c.TelegramChat, thread: c.TelegramThread})
	}
	return out
}

func (c Config) groupLabel() string {
	switch c.notifyMode() {
	case "personal":
		return "chat riêng"
	case "both":
		return "nhóm + chat riêng"
	}
	return "nhóm"
}

func (c Config) shiftsRaw() string {
	if c.shiftsOff() {
		return "tắt"
	}
	t := strings.TrimSpace(c.Shifts)
	if t == "" {
		return "05:00-08:00,11:00-14:00,18:00-21:00"
	}
	return t
}

func (c Config) watchFrom() string {
	t := strings.TrimSpace(c.WatchFrom)
	if t == "" || (t == "06:00" && !c.WatchSet) { // 06:00 cũ là mặc định; chủ app tự đặt thì giữ đúng
		return "05:00"
	}
	return t
}

func (c Config) watchTo() string {
	t := strings.TrimSpace(c.WatchTo)
	if t == "" || (t == "22:00" && !c.WatchSet) {
		return "21:00"
	}
	return t
}

// arriveSoonMin: báo trước khi xe đến N phút. 0 = không báo trước.

// autoStartOn: tự chạy + tự bật lại (mặc định bật; mục 6 gỡ thì tắt).
func (c Config) autoStartOn() bool { return c.AutoStart == nil || *c.AutoStart }

func (c Config) autoSessionOn() bool {
	return c.AutoSession == nil || *c.AutoSession
}

func (c Config) liveMin() int {
	if c.LiveMin == nil {
		return 5
	}
	if *c.LiveMin < 0 {
		return 0
	}
	if *c.LiveMin > 60 {
		return 60
	}
	return *c.LiveMin
}

func (c Config) liveOn() bool {
	return c.liveMin() > 0
}

func (c Config) upcomingOn() bool {
	return c.NotifyUpcoming == nil || *c.NotifyUpcoming
}

func boolPtr(b bool) *bool { return &b }

func intPtr(i int) *int { return &i }
