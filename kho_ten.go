package main

// 🏬 Tên kho (2.133.0, 2.134.0): /don chỉ nhận được mã kho. Tên lấy từ danh sách kho GHN (kho_ds.go); chủ app dạy hoặc sửa
// thì tên đó đứng trước: /kho 1119 = Liên Chiểu, Đà Nẵng (khoten.json).
// Lõi thuần: tenKhoLines.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
)

const (
	tenKhoNameMax   = 80
	tenKhoNamesMax  = 2000
	tenKhoNamesShow = 40
)

var (
	tenKhoMu     sync.Mutex
	tenKhoLoaded string // đã đọc tệp nào
	tenKhoNames  map[string]string
	tenKhoIDRe   = regexp.MustCompile(`^\d{3,10}$`)
)

func tenKhoPath() string { return filepath.Join(exeDir, "khoten.json") }

func tenKhoLoadLocked() {
	if tenKhoLoaded == tenKhoPath() {
		return
	}
	tenKhoLoaded, tenKhoNames = tenKhoPath(), map[string]string{}
	if b, err := os.ReadFile(tenKhoPath()); err == nil {
		_ = json.Unmarshal(b, &tenKhoNames)
	}
	if tenKhoNames == nil {
		tenKhoNames = map[string]string{}
	}
}

// tenKhoTaught: tên chủ app dạy.
func tenKhoTaught(id string) string {
	tenKhoMu.Lock()
	defer tenKhoMu.Unlock()
	tenKhoLoadLocked()
	return tenKhoNames[id]
}

func tenKhoName(id string) string {
	if n := tenKhoTaught(id); n != "" {
		return n
	}
	return dsKhoGet(id).Name
}

// tenKhoSet: nhớ tên chủ app dạy.
func tenKhoSet(m map[string]string) error {
	tenKhoMu.Lock()
	defer tenKhoMu.Unlock()
	tenKhoLoadLocked()
	changed := false
	for id, name := range m {
		if old, ok := tenKhoNames[id]; ok && old == name || len(tenKhoNames) >= tenKhoNamesMax && !ok {
			continue
		}
		tenKhoNames[id] = name
		changed = true
	}
	if !changed {
		return nil
	}
	b, err := json.Marshal(tenKhoNames)
	if err != nil {
		return err
	}
	return writeFileAtomic(tenKhoPath(), b)
}

// jsonID: chuỗi hoặc số nguyên JSON → chuỗi.
func jsonID(v interface{}) string {
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x)
	case json.Number:
		return x.String()
	}
	return ""
}

func jsonTree(data []byte) (v interface{}, ok bool) {
	d := json.NewDecoder(strings.NewReader(string(data)))
	d.UseNumber()
	return v, d.Decode(&v) == nil
}

// tenKhoLines: phần kho của /don, mỗi ý 1 dòng.
func tenKhoLines(d donInfo, mine string) (l []string) {
	has := func(id string) bool { return id != "" && id != "0" }
	if has(d.PickID) {
		l = append(l, "📤 Kho gửi: "+donHub(d.PickID, mine))
	}
	if has(d.DeliverID) {
		l = append(l, "📥 Kho giao: "+donHub(d.DeliverID, mine))
	}
	if !has(d.CurrentID) || donHandedOver(d.Status) {
		return l
	}
	at := donHub(d.CurrentID, mine)
	switch d.CurrentID {
	case d.DeliverID:
		at = "đã về kho giao"
	case d.PickID:
		at = "còn ở kho gửi"
	}
	return append(l, "📍 Đang ở: "+at)
}

// tenKhoCommand: /kho (xem) · /kho 1119, /kho Phú Xuân (tìm) · /kho 1119 = tên (dạy, sửa) · /kho 1119 xoa.
func tenKhoCommand(args []string, owner bool) string {
	const how = "<i>Dạy hoặc sửa: </i><code>/kho 1119 = Liên Chiểu, Đà Nẵng</code><i> · Xoá: </i><code>/kho 1119 xoa</code>"
	text := strings.Join(args, " ")
	if text == "" {
		tenKhoMu.Lock()
		tenKhoLoadLocked()
		ids := make([]string, 0, len(tenKhoNames))
		for id := range tenKhoNames {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		var b strings.Builder
		n, at := dsKhoStat()
		b.WriteString("🏬 <b>TÊN KHO</b>\n")
		if n > 0 {
			b.WriteString(fmt.Sprintf("Danh sách GHN: <b>%d</b> kho, lấy lúc %s\n", n, at.Format("15:04 02/01")))
		} else {
			b.WriteString("Chưa lấy được danh sách kho của GHN.\n")
		}
		if len(ids) > 0 {
			b.WriteString(fmt.Sprintf("\nAnh dạy riêng %d kho:\n", len(ids)))
		}
		for i, id := range ids {
			if i == tenKhoNamesShow {
				b.WriteString(fmt.Sprintf("… và %d kho nữa\n", len(ids)-i))
				break
			}
			b.WriteString("• " + id + " · " + esc(tenKhoNames[id]) + "\n")
		}
		tenKhoMu.Unlock()
		return b.String() + "\nTìm kho: <code>/kho Phú Xuân</code> hoặc <code>/kho 1119</code>\n" + how
	}
	isEdit := strings.Contains(text, "=") || len(args) == 2 && tenKhoIDRe.MatchString(args[0]) && foldVi(args[1]) == "xoa"
	if !isEdit {
		return tenKhoFind(text) + "\n" + how
	}
	if !owner {
		return "🔒 Chỉ chủ app sửa tên kho. Xem: /kho"
	}
	if len(args) == 2 && tenKhoIDRe.MatchString(args[0]) && foldVi(args[1]) == "xoa" {
		tenKhoMu.Lock()
		defer tenKhoMu.Unlock()
		tenKhoLoadLocked()
		if tenKhoNames[args[0]] == "" {
			return "🏬 Anh chưa dạy tên kho " + args[0] + "."
		}
		delete(tenKhoNames, args[0])
		b, _ := json.Marshal(tenKhoNames)
		if err := writeFileAtomic(tenKhoPath(), b); err != nil {
			return "⚠️ Chưa lưu được: " + esc(err.Error())
		}
		return "🗑 Đã xoá tên kho " + args[0] + "."
	}
	id, name, ok := strings.Cut(text, "=")
	if id, name = strings.TrimSpace(id), oneLine(name, tenKhoNameMax); !ok || !tenKhoIDRe.MatchString(id) || name == "" {
		return "🏬 " + how
	}
	if err := tenKhoSet(map[string]string{id: name}); err != nil {
		return "⚠️ Chưa lưu được: " + esc(err.Error())
	}
	return "🏬 Đã nhớ: " + id + " · <b>" + esc(name) + "</b>"
}
