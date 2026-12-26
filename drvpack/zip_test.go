package drvpack

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"
)

func TestStoreDir(t *testing.T) {
	const repo = `C:\WINDOWS\System32\DriverStore\FileRepository\`
	for in, want := range map[string]string{
		repo + `hprt.inf_amd64_0a\HPRT.inf`:   repo + `hprt.inf_amd64_0a`,
		repo + `hprt.inf_amd64_0a\x\HPRT.inf`: "",
		repo + `HPRT.inf`:                     "",
		repo + `..\..\config\a.inf`:           "",
		`C:\Users\kho\Desktop\a.inf`:          "",
		"":                                    "",
	} {
		if got := StoreDir(in); got != want {
			t.Errorf("%q → %q", in, got)
		}
	}
}

func TestZip(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	_ = os.MkdirAll(filepath.Join(src, "amd64"), 0o755)
	_ = os.WriteFile(filepath.Join(src, "HPRT.inf"), utf16le(sampleInf), 0o644)
	_ = os.WriteFile(filepath.Join(src, "amd64", "a.dll"), []byte("dll"), 0o644)
	file := filepath.Join(t.TempDir(), "a.zip")
	f, _ := os.Create(file)
	if err := Zip(src, f); err != nil {
		t.Fatal(err)
	}
	f.Close()
	if err := Unzip(file, dst); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dst, "amd64", "a.dll")); string(b) != "dll" {
		t.Error("mất tệp con")
	}
	if got := Find([]string{dst}, "HPRT LPQ80"); got.Driver != "HPRT LPQ80" {
		t.Error(got)
	}
	f, _ = os.Create(file)
	if Zip(t.TempDir(), f) == nil {
		t.Error("thư mục trống thì phải báo")
	}
	f.Close()
}

func TestUnzipBad(t *testing.T) {
	for _, name := range []string{"../a.txt", "/a.txt", `..\a.txt`, "C:/a.txt"} {
		file := filepath.Join(t.TempDir(), "a.zip")
		f, _ := os.Create(file)
		z := zip.NewWriter(f)
		w, _ := z.Create(name)
		_, _ = w.Write([]byte("x"))
		_ = z.Close()
		f.Close()
		if Unzip(file, t.TempDir()) == nil {
			t.Error("phải từ chối", name)
		}
	}
	if Unzip(filepath.Join(t.TempDir(), "khong"), t.TempDir()) == nil {
		t.Error("tệp không có")
	}
}
