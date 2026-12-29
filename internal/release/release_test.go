package release

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"strings"
	"testing"
)

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"0.3.0", "0.2.84", true},
		{"0.2.100", "0.2.99", true},
		{"1.0.0", "0.99.99", true},
		{"0.3.0", "0.3.0", false},
		{"0.2.84", "0.3.0", false},
		{"0.4.0-beta.1", "0.3.0", false},
		{"0.4.0", "", false},
		{"v0.4.0", "0.3.0", false},
		{"0.04.0", "0.3.0", false},
	} {
		if got := Newer(c.a, c.b); got != c.want {
			t.Errorf("Newer(%q, %q) = %v", c.a, c.b, got)
		}
	}
}

func TestManifestSignature(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	f := Sign(priv, "linux-amd64", "0.3.0", File{Name: "superiud-linux-amd64", Size: 7, SHA256: strings.Repeat("ab", 32)})
	m := Manifest{Version: "0.3.0", Files: map[string]File{"linux-amd64": f}}
	if _, err := m.File(pub, "linux-amd64"); err != nil {
		t.Fatal(err)
	}
	refused := func(why string, m Manifest, key ed25519.PublicKey, platform string) {
		t.Helper()
		if _, err := m.File(key, platform); err == nil {
			t.Error("accepted", why)
		}
	}
	change := func(edit func(*File)) Manifest {
		g := f
		edit(&g)
		return Manifest{Version: "0.3.0", Files: map[string]File{"linux-amd64": g}}
	}
	refused("another digest", change(func(f *File) { f.SHA256 = strings.Repeat("ac", 32) }), pub, "linux-amd64")
	refused("another size", change(func(f *File) { f.Size++ }), pub, "linux-amd64")
	refused("an older build under a new version", Manifest{Version: "0.4.0", Files: m.Files}, pub, "linux-amd64")
	refused("another platform's build", Manifest{Version: "0.3.0", Files: map[string]File{"linux-arm64": f}}, pub, "linux-arm64")
	refused("a missing platform", m, pub, "linux-arm64")
	other, _, _ := ed25519.GenerateKey(rand.Reader)
	refused("another key", m, other, "linux-amd64")
	refused("a path for a name", Manifest{Version: "0.3.0", Files: map[string]File{"linux-amd64": Sign(priv, "linux-amd64", "0.3.0", File{Name: "../x", Size: 7, SHA256: f.SHA256})}}, pub, "linux-amd64")

	if got, err := ParsePrivateKey(base64.StdEncoding.EncodeToString(priv) + "\n"); err != nil || !got.Equal(priv) {
		t.Error("private key did not parse", err)
	}
	if got, err := ParsePublicKey(base64.StdEncoding.EncodeToString(pub)); err != nil || !got.Equal(pub) {
		t.Error("public key did not parse", err)
	}
}
