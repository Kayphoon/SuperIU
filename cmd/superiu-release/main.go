// Command superiu-release signs and checks what the release workflow
// publishes. The private key comes from MYGO_UPDATER_PRIVATE_KEY, which also
// signs the Mac app, and never leaves the environment.
package main

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/Kayphoon/SuperIU/internal/release"
)

const keyEnv = "MYGO_UPDATER_PRIVATE_KEY"

var platforms = []string{"linux-amd64", "linux-arm64"}

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string, out io.Writer) error {
	if len(args) == 0 {
		return errors.New("usage: superiu-release public|manifest|verify")
	}
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	version := flags.String("version", "", "release version, X.Y.Z")
	dir := flags.String("dir", "dist", "directory of the built assets")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	key, err := release.ParsePrivateKey(os.Getenv(keyEnv))
	if err != nil {
		return fmt.Errorf("%s: %w", keyEnv, err)
	}
	public := key.Public().(ed25519.PublicKey)
	if args[0] == "public" {
		_, err := fmt.Fprintln(out, base64.StdEncoding.EncodeToString(public))
		return err
	}
	if !release.Valid(*version) {
		return fmt.Errorf("-version %q is not X.Y.Z", *version)
	}
	switch args[0] {
	case "manifest":
		return writeManifest(key, *version, *dir)
	case "verify":
		return verify(public, *version, *dir)
	}
	return fmt.Errorf("unknown command %q", args[0])
}

func digest(path string) (int64, []byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, nil, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	return n, h.Sum(nil), err
}

func writeManifest(key ed25519.PrivateKey, version, dir string) error {
	m := release.Manifest{Version: version, Files: map[string]release.File{}}
	for _, platform := range platforms {
		name := "superiud-" + platform
		size, sum, err := digest(filepath.Join(dir, name))
		if err != nil {
			return err
		}
		m.Files[platform] = release.Sign(key, platform, version, release.File{Name: name, Size: size, SHA256: hex.EncodeToString(sum)})
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, release.ManifestName), append(data, '\n'), 0o644)
}

// verify checks the assets as an installed superiud and Mac app will.
func verify(public ed25519.PublicKey, version, dir string) error {
	var m release.Manifest
	if err := readJSON(filepath.Join(dir, release.ManifestName), &m); err != nil {
		return err
	}
	if m.Version != version {
		return fmt.Errorf("the server manifest is of %q, not %q", m.Version, version)
	}
	for _, platform := range platforms {
		f, err := m.File(public, platform)
		if err != nil {
			return err
		}
		size, sum, err := digest(filepath.Join(dir, f.Name))
		if err != nil {
			return err
		}
		if size != f.Size || hex.EncodeToString(sum) != f.SHA256 {
			return fmt.Errorf("%s does not match the manifest", f.Name)
		}
	}
	// The fields that Mygo writes in update-darwin-arm64.json. Signature is of
	// the archive's digest alone.
	var app struct{ Version, URL, Signature, Signature2 string }
	if err := readJSON(filepath.Join(dir, "update-darwin-arm64.json"), &app); err != nil {
		return err
	}
	if app.Version != version || app.Signature2 == "" {
		return fmt.Errorf("the Mac manifest is of %q or lacks signature2", app.Version)
	}
	_, sum, err := digest(filepath.Join(dir, filepath.Base(app.URL)))
	if err != nil {
		return err
	}
	sig, err := base64.StdEncoding.DecodeString(app.Signature)
	if err != nil || !ed25519.Verify(public, sum, sig) {
		return errors.New("the Mac archive is not signed with this key")
	}
	return nil
}

func readJSON(path string, into any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, into)
}
