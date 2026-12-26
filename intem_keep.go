package main

// ✂️ In lại một đoạn của danh sách từ máy kho (2.98.0): /in doan 57 80. Dữ liệu tem có thông tin khách nên chỉ nằm
// trong bộ nhớ, tối đa 30 phút, tắt bot là hết.

import (
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"ghn-tele/inproto"
)

const (
	keepLists = 5
	keepBytes = 64 << 20
	keepGap   = 30 * time.Second // các lệnh 1 tem cách nhau ít hơn thế này là cùng danh sách
)

// keptList: 1 danh sách đã in. Phần mềm gửi cả danh sách trong 1 lệnh, hoặc mỗi tem 1 lệnh.
type keptList struct {
	jobs     []rawJob
	tem      int
	from, to time.Time
}

type keptStore struct {
	mu    sync.Mutex
	lists []keptList
}

var rawKept keptStore

// add: nhớ lệnh vừa in. Không đếm được tem thì không cắt được → không giữ.
func (k *keptStore) add(j rawJob, now time.Time) {
	if j.again || j.tem <= 0 {
		return
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	k.purge(now)
	n := len(k.lists)
	if n > 0 && j.tem == 1 && k.lists[n-1].single() && now.Sub(k.lists[n-1].to) < keepGap {
		l := &k.lists[n-1]
		l.jobs, l.tem, l.to = append(l.jobs, j), l.tem+1, now
	} else {
		k.lists = append(k.lists, keptList{jobs: []rawJob{j}, tem: j.tem, from: now, to: now})
	}
	for len(k.lists) > keepLists || len(k.lists) > 1 && k.size() > keepBytes {
		k.lists = append([]keptList(nil), k.lists[1:]...)
	}
	if k.size() > keepBytes {
		k.lists = nil
	}
	time.AfterFunc(rawKeep+time.Second, func() { k.mu.Lock(); k.purge(time.Now()); k.mu.Unlock() })
}

// single: danh sách kiểu mỗi tem 1 lệnh.
func (l keptList) single() bool { return l.tem == len(l.jobs) }

func (k *keptStore) size() (n int) {
	for _, l := range k.lists {
		for _, j := range l.jobs {
			n += len(j.gz)
		}
	}
	return n
}

func (k *keptStore) purge(now time.Time) {
	var keep []keptList
	for _, l := range k.lists {
		if now.Sub(l.to) < rawKeep {
			keep = append(keep, l)
		}
	}
	k.lists = keep
}

// find: danh sách mới nhất có đủ tem thứ to.
func (k *keptStore) find(to int, now time.Time) (keptList, bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.purge(now)
	for i := len(k.lists) - 1; i >= 0; i-- {
		if k.lists[i].tem >= to {
			return k.lists[i], true
		}
	}
	return keptList{}, false
}

func (k *keptStore) text(now time.Time) string {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.purge(now)
	if len(k.lists) == 0 {
		return ""
	}
	lines := []string{"✂️ Danh sách từ máy kho còn in lại được:"}
	for i := len(k.lists) - 1; i >= 0; i-- {
		l := k.lists[i]
		lines = append(lines, fmt.Sprintf("• %s: %d tem, giữ tới %s", l.from.Format("15:04"), l.tem, l.to.Add(rawKeep).Format("15:04")))
	}
	return strings.Join(lines, "\n")
}

// cut: các lệnh in ra đúng tem thứ from…to.
func (l keptList) cut(from, to int) (out []rawJob, err error) {
	seen := 0
	for _, j := range l.jobs {
		a, b := max(from-seen, 1), min(to-seen, j.tem)
		seen += j.tem
		if a > b {
			continue
		}
		n := rawJob{gz: j.gz, size: j.size, tem: j.tem, again: true}
		if a > 1 || b < j.tem {
			data, err := inproto.RawOpen(j.gz)
			if err != nil {
				return nil, err
			}
			part, count, err := inproto.CutLabels(data, a, b)
			if err != nil {
				return nil, err
			}
			var pack inproto.RawPack
			if _, err := pack.Write(part); err != nil {
				return nil, err
			}
			if n.gz, err = pack.Done(); err != nil {
				return nil, err
			}
			n.size, n.tem = len(part), count
		}
		out = append(out, n)
	}
	return out, nil
}

const keepUsage = "In lại tem thứ 57 tới 80: <code>/in doan 57 80</code> · chỉ tem thứ 57: <code>/in doan 57</code>. Đếm theo thứ tự ra giấy."

// keepRange: «57 80», «57-80», «57».
func keepRange(args []string) (from, to int, ok bool) {
	f := strings.FieldsFunc(strings.Join(args, " "), func(r rune) bool { return r == ' ' || r == '-' || r == '–' || r == ',' })
	if len(f) == 0 || len(f) > 2 {
		return 0, 0, false
	}
	from, err := strconv.Atoi(f[0])
	if err != nil {
		return 0, 0, false
	}
	if to = from; len(f) == 2 {
		if to, err = strconv.Atoi(f[1]); err != nil {
			return 0, 0, false
		}
	}
	return from, to, from >= 1 && to >= from
}

func keepCommand(args []string, now time.Time) string {
	list := rawKept.text(now)
	if len(args) == 0 {
		if list == "" {
			return "✂️ Chưa có danh sách nào từ máy kho trong 30 phút qua để in lại."
		}
		return list + "\n" + keepUsage
	}
	from, to, ok := keepRange(args)
	if !ok {
		return keepUsage
	}
	l, ok := rawKept.find(to, now)
	if !ok {
		if list == "" {
			return "✂️ Không còn danh sách nào trong bộ nhớ (em chỉ giữ 30 phút). Anh in lại từ phần mềm nha."
		}
		return "✂️ Không có danh sách nào đủ " + strconv.Itoa(to) + " tem.\n" + list
	}
	jobs, err := l.cut(from, to)
	if err != nil {
		return "⚠️ " + esc(upFirst(err.Error()))
	}
	n := 0
	for _, j := range jobs {
		j.at = now
		if !rawQ.push(j) {
			return fmt.Sprintf("⚠️ Hàng chờ in đầy, em mới xếp được %d tem.", n)
		}
		n += j.tem
	}
	what := fmt.Sprintf("tem thứ %d tới %d", from, to)
	if from == to {
		what = fmt.Sprintf("tem thứ %d", from)
	}
	return fmt.Sprintf("🖨 Em in lại %s của danh sách %s (%d tem).", what, l.from.Format("15:04"), n)
}
