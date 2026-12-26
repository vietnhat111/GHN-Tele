package drvpack

import (
	"archive/zip"
	"compress/flate"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

const (
	MaxZip   = 256 << 20
	maxBytes = 800 << 20 // sau khi giải nén
	maxFiles = 5000
	store    = `\driverstore\filerepository\`
)

var errBig = errors.New("bộ driver lớn quá")

// StoreDir: thư mục của gói driver trong kho của Windows. Đường dẫn ở chỗ khác → "" (không gói thư mục lạ gửi đi).
func StoreDir(inf string) string {
	inf = strings.TrimSpace(inf)
	low := strings.ToLower(inf)
	i := strings.Index(low, store)
	if i < 0 || strings.Contains(low, "..") || !strings.HasSuffix(low, ".inf") {
		return ""
	}
	rest := inf[i+len(store):]
	if strings.Count(rest, `\`) != 1 || strings.HasPrefix(rest, `\`) {
		return ""
	}
	return inf[:strings.LastIndexByte(inf, '\\')]
}

// Zip: nén cả thư mục vào w.
func Zip(dir string, w io.Writer) error {
	z := zip.NewWriter(w)
	z.RegisterCompressor(zip.Deflate, func(o io.Writer) (io.WriteCloser, error) { return flate.NewWriter(o, flate.BestSpeed) })
	files, total := 0, int64(0)
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		defer f.Close()
		o, err := z.Create(filepath.ToSlash(rel))
		if err != nil {
			return err
		}
		n, err := io.Copy(o, f)
		if files++; files > maxFiles {
			return errBig
		}
		if total += n; total > maxBytes {
			return errBig
		}
		return err
	})
	if err != nil {
		return err
	}
	if files == 0 {
		return errors.New("thư mục driver trống")
	}
	return z.Close()
}

// Unzip: bung tệp nén vào dir. Tên tệp chỉ được nằm trong dir.
func Unzip(file, dir string) error {
	z, err := zip.OpenReader(file)
	if err != nil {
		return errors.New("bộ driver tải về bị hỏng")
	}
	defer z.Close()
	if len(z.File) > maxFiles {
		return errBig
	}
	left := int64(maxBytes)
	for _, f := range z.File {
		if strings.HasSuffix(f.Name, "/") {
			continue
		}
		if !filepath.IsLocal(filepath.FromSlash(f.Name)) || strings.ContainsAny(f.Name, `\:`) {
			return errors.New("bộ driver có tên tệp lạ")
		}
		n, err := extract(f, filepath.Join(dir, filepath.FromSlash(f.Name)), left)
		if err != nil {
			return err
		}
		if left -= n; left < 0 {
			return errBig
		}
	}
	return nil
}

func extract(f *zip.File, to string, left int64) (int64, error) {
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return 0, err
	}
	r, err := f.Open()
	if err != nil {
		return 0, err
	}
	defer r.Close()
	o, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(o, io.LimitReader(r, left+1))
	return n, errors.Join(err, o.Close())
}
