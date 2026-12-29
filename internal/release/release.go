// Package release describes what a tagged release of superiud publishes, so
// that the workflow which signs it and the daemon which installs it cannot
// disagree.
package release

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// The release build sets both with -ldflags -X. A build without them is a
// development build and never replaces itself.
var (
	Version   string
	PublicKey string
)

const (
	// ManifestName is the asset that lists the servers of one release.
	ManifestName = "superiud-update.json"
	// Repository publishes the releases.
	Repository = "https://github.com/kayphoon/superiu"
	// MaxServer bounds a download before its size is believed.
	MaxServer = 256 << 20
)

// Manifest is the signed list of the servers of one release.
type Manifest struct {
	Version string          `json:"version"`
	Files   map[string]File `json:"files"` // by platform, such as linux-amd64
}

// File is one server binary. Signature covers the platform, version, size and
// digest together, so that no other build can be passed off as this one.
type File struct {
	Name      string `json:"name"`
	Size      int64  `json:"size"`
	SHA256    string `json:"sha256"`
	Signature string `json:"signature"`
}

func statement(platform, version string, f File) []byte {
	return fmt.Appendf(nil, "superiud\n%s\n%s\n%d\n%s\n", platform, version, f.Size, f.SHA256)
}

// Sign fills in the signature of f.
func Sign(key ed25519.PrivateKey, platform, version string, f File) File {
	f.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(key, statement(platform, version, f)))
	return f
}

// File returns the server of a platform after checking all that the manifest
// says about it. The download must then match its size and digest.
func (m Manifest) File(key ed25519.PublicKey, platform string) (File, error) {
	f, ok := m.Files[platform]
	if !ok {
		return File{}, fmt.Errorf("release %s has no server for %s", m.Version, platform)
	}
	sig, err := base64.StdEncoding.DecodeString(f.Signature)
	if err != nil || !ed25519.Verify(key, statement(platform, m.Version, f), sig) {
		return File{}, errors.New("the release is not signed with this build's key")
	}
	digest, err := hex.DecodeString(f.SHA256)
	if err != nil || len(digest) != 32 || f.Size <= 0 || f.Size > MaxServer || !plainName(f.Name) {
		return File{}, errors.New("the release manifest is not usable")
	}
	return f, nil
}

func plainName(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.ContainsAny(name, "/\\?#%")
}

// ParsePublicKey reads the form that PublicKey has.
func ParsePublicKey(s string) (ed25519.PublicKey, error) {
	b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(s))
	if err != nil || len(b) != ed25519.PublicKeySize {
		return nil, errors.New("invalid release public key")
	}
	return b, nil
}

// ParsePrivateKey reads the key file that `mygo keygen` writes, which also
// signs the Mac app.
func ParsePrivateKey(s string) (ed25519.PrivateKey, error) {
	b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(s))
	if err != nil || len(b) != ed25519.PrivateKeySize {
		return nil, errors.New("invalid release private key")
	}
	return b, nil
}

// Newer reports whether release version a comes after b. Only plain X.Y.Z
// counts, so a prerelease or a development build is never installed or
// replaced.
func Newer(a, b string) bool {
	x, ok := numbers(a)
	y, ok2 := numbers(b)
	if !ok || !ok2 {
		return false
	}
	for i := range x {
		if x[i] != y[i] {
			return x[i] > y[i]
		}
	}
	return false
}

// Valid reports whether v can name a release.
func Valid(v string) bool {
	_, ok := numbers(v)
	return ok
}

func numbers(v string) (out [3]uint64, ok bool) {
	parts := strings.Split(v, ".")
	if len(parts) != 3 {
		return out, false
	}
	for i, p := range parts {
		n, err := strconv.ParseUint(p, 10, 32)
		if err != nil || len(p) > 1 && p[0] == '0' {
			return out, false
		}
		out[i] = n
	}
	return out, true
}
