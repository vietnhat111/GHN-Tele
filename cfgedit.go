package main

// Lưu cài đặt THEO TỪNG MỤC: lệnh bot / nút /caidat giữ một bản cấu hình đọc từ đầu lệnh; nếu ghi nguyên
// bản đó xuống đĩa thì có thể đè mất thay đổi mà nơi khác (vòng quét lưu SESSION, lệnh khác) vừa ghi.
// saveCfgEdit chỉ đem những mục THỰC SỰ đổi (so với bản lúc đầu lệnh) áp lên cấu hình mới nhất trên đĩa.

import "reflect"

// cloneCfg: bản sao độc lập (map / con trỏ được chép riêng) — để sửa map tại chỗ vẫn so được với bản gốc.
func cloneCfg(c Config) Config {
	out := c
	src, dst := reflect.ValueOf(c), reflect.ValueOf(&out).Elem()
	for i := 0; i < src.NumField(); i++ {
		f := src.Field(i)
		switch f.Kind() {
		case reflect.Map:
			if f.IsNil() {
				continue
			}
			m := reflect.MakeMapWithSize(f.Type(), f.Len())
			for it := f.MapRange(); it.Next(); {
				m.SetMapIndex(it.Key(), it.Value())
			}
			dst.Field(i).Set(m)
		case reflect.Ptr:
			if f.IsNil() {
				continue
			}
			p := reflect.New(f.Type().Elem())
			p.Elem().Set(f.Elem())
			dst.Field(i).Set(p)
		case reflect.Slice:
			if f.IsNil() {
				continue
			}
			s := reflect.MakeSlice(f.Type(), f.Len(), f.Len())
			reflect.Copy(s, f)
			dst.Field(i).Set(s)
		}
	}
	return out
}

// mergeChanged: thuần — mục nào của changed khác base thì chép sang dst. Trả về số mục đã chép.
func mergeChanged(dst *Config, base, changed Config) int {
	b, c, d := reflect.ValueOf(base), reflect.ValueOf(changed), reflect.ValueOf(dst).Elem()
	n := 0
	for i := 0; i < c.NumField(); i++ {
		if !d.Field(i).CanSet() || reflect.DeepEqual(b.Field(i).Interface(), c.Field(i).Interface()) {
			continue
		}
		d.Field(i).Set(reflect.ValueOf(cloneCfg(changed)).Field(i))
		n++
	}
	return n
}

// saveCfgEdit: ghi các mục đã đổi (changed so với base) lên cấu hình mới nhất trên đĩa.
// Chưa có cấu hình trên đĩa (đang cài lần đầu) → ghi nguyên bản changed.
func saveCfgEdit(base, changed Config) error {
	return updateCfg(func(disk *Config) {
		if disk.TelegramToken == "" && disk.TelegramChat == "" && disk.Session == "" {
			*disk = changed
			return
		}
		mergeChanged(disk, base, changed)
	})
}
