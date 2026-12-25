package stationpkg

import (
	"crypto/ed25519"
	"encoding/base64"
	"testing"
)

func TestPack(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(nil)
	pk := base64.StdEncoding.EncodeToString(pub)
	p, err := Make(priv, "1.2.0", []byte("exe"))
	if err != nil {
		t.Fatal(err)
	}
	if exe, err := Open(p, pk); err != nil || string(exe) != "exe" {
		t.Fatal(string(exe), err)
	}
	q := p
	q.Version = "9.0.0" // đổi số bản
	if _, err := Open(q, pk); err == nil {
		t.Error("đổi số bản phải bị từ chối")
	}
	if _, err := Open(p, PubKey); err == nil {
		t.Error("khoá khác phải bị từ chối")
	}
	other, _ := Make(priv, "1.2.0", []byte("lạ"))
	p.Gz = other.Gz
	if _, err := Open(p, pk); err == nil {
		t.Error("đổi ruột phải bị từ chối")
	}
	if !Newer("1.10.0", "1.9.9") || Newer("1.0.0", "1.0.0") || Newer("x", "1.0.0") || Newer("1.1.0", "") {
		t.Error("Newer")
	}
}
