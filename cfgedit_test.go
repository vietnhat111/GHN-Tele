package main

import (
	"reflect"
	"testing"
)

func TestMergeChangedOnlyTouchesEdited(t *testing.T) {
	base := Config{Session: "cũ", LiveMin: intPtr(10), GroupMsg: map[string]bool{"tre": true}, LocationID: "1"}
	changed := cloneCfg(base)
	changed.LiveMin = intPtr(15)
	changed.GroupMsg["tre"] = false // sửa map tại chỗ
	disk := Config{Session: "MỚI do vòng quét lưu", LiveMin: intPtr(10), GroupMsg: map[string]bool{"tre": true}, LocationID: "1", NoAdapt: true}
	if n := mergeChanged(&disk, base, changed); n != 2 {
		t.Fatalf("phải chép đúng 2 mục, được %d", n)
	}
	if disk.Session != "MỚI do vòng quét lưu" || !disk.NoAdapt {
		t.Errorf("đè mất thay đổi của nơi khác: %+v", disk)
	}
	if *disk.LiveMin != 15 || disk.GroupMsg["tre"] {
		t.Errorf("chưa áp mục đã đổi: %+v", disk)
	}
	changed.GroupMsg["x"] = true
	if disk.GroupMsg["x"] {
		t.Error("map trên đĩa không được dùng chung với bản đang sửa")
	}
}

func TestCloneCfgIndependent(t *testing.T) {
	c := Config{LiveMin: intPtr(5), GroupMsg: map[string]bool{"a": true}}
	c.StationTune.DX = 3
	d := cloneCfg(c)
	d.StationTune.DX = 9
	*d.LiveMin = 9
	d.GroupMsg["a"] = false
	if c.StationTune.DX != 3 || *c.LiveMin != 5 || !c.GroupMsg["a"] {
		t.Fatal("bản sao phải độc lập với bản gốc")
	}
	if !reflect.DeepEqual(cloneCfg(c), c) {
		t.Fatal("bản sao phải bằng bản gốc")
	}
	// mọi kiểu trường của Config đều phải là kiểu cloneCfg biết chép (thêm kiểu mới → test này nhắc)
	rt := reflect.TypeOf(Config{})
	for i := 0; i < rt.NumField(); i++ {
		switch k := rt.Field(i).Type.Kind(); k {
		case reflect.String, reflect.Int, reflect.Int64, reflect.Bool, reflect.Float64, reflect.Map, reflect.Ptr, reflect.Slice:
		case reflect.Struct: // chỉ gồm số thì chép giá trị là đủ
			for ft, j := rt.Field(i).Type, 0; j < ft.NumField(); j++ {
				if ft.Field(j).Type.Kind() != reflect.Int {
					t.Errorf("trường %s.%s: cloneCfg chưa xử lý", rt.Field(i).Name, ft.Field(j).Name)
				}
			}
		default:
			t.Errorf("trường %s kiểu %v: cloneCfg chưa xử lý", rt.Field(i).Name, k)
		}
	}
}

func TestSaveCfgEditKeepsConcurrentChange(t *testing.T) {
	defer botTestDir(t)()
	_ = saveCfg(Config{Session: "s1", TelegramToken: "t", TelegramChat: "-1", LocationID: "1", LiveMin: intPtr(10)})
	handler := loadCfg() // lệnh bot đọc cấu hình
	base := cloneCfg(handler)
	_ = updateCfg(func(c *Config) { c.Session = "s2" }) // giữa chừng vòng quét lưu SESSION mới
	handler.LiveMin = intPtr(15)
	if err := saveCfgEdit(base, handler); err != nil {
		t.Fatal(err)
	}
	got := loadCfg()
	if got.Session != "s2" || got.liveMin() != 15 {
		t.Fatalf("phải giữ SESSION mới và nhịp quét mới: %q %d", got.Session, got.liveMin())
	}
}
