package selfupdate

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/Kayphoon/SuperIU/internal/release"
)

// A shell script stands in for superiud: it answers "version" like one.
func program(version string) []byte { return []byte("#!/bin/sh\necho " + version + "\n") }

type rig struct {
	*Updater
	t         *testing.T
	mu        sync.Mutex
	manifest  []byte
	binary    []byte
	downloads int
	busy      bool
	held      int // Quiesce answers yes and not yet released
	restarts  int
}

func newRig(t *testing.T) (*rig, ed25519.PrivateKey) {
	t.Helper()
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	r := &rig{t: t}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		r.mu.Lock()
		defer r.mu.Unlock()
		switch {
		case strings.HasSuffix(q.URL.Path, "/latest/download/"+release.ManifestName):
			if r.manifest == nil {
				http.NotFound(w, q)
				return
			}
			w.Write(r.manifest)
		case strings.HasSuffix(q.URL.Path, "/download/v0.3.0/superiud-linux-amd64"):
			r.downloads++
			w.Write(r.binary)
		default:
			http.NotFound(w, q)
		}
	}))
	t.Cleanup(server.Close)
	dir := t.TempDir()
	exe := filepath.Join(t.TempDir(), "superiud")
	if err := os.WriteFile(exe, program("0.2.0"), 0o700); err != nil {
		t.Fatal(err)
	}
	r.Updater = &Updater{
		Releases: server.URL, Exe: exe, Dir: dir, Version: "0.2.0", Key: public,
		Platform: "linux-amd64", StateVersion: 4,
		Quiesce: func() (func(), bool) {
			if r.busy {
				return nil, false
			}
			r.held++
			return func() { r.held-- }, true
		},
		Restart: func() { r.restarts++ },
	}
	return r, private
}

func (r *rig) publish(key ed25519.PrivateKey, version string, binary []byte) {
	sum := sha256.Sum256(binary)
	m := release.Manifest{Version: version, Files: map[string]release.File{
		"linux-amd64": release.Sign(key, "linux-amd64", version, release.File{Name: "superiud-linux-amd64", Size: int64(len(binary)), SHA256: hex.EncodeToString(sum[:])}),
	}}
	data, err := json.Marshal(m)
	if err != nil {
		r.t.Fatal(err)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.manifest, r.binary = data, binary
}

func (r *rig) check(asked bool) (Outcome, error) {
	return r.Check(context.Background(), asked)
}

func (r *rig) holds(path, version string) {
	r.t.Helper()
	data, err := os.ReadFile(path)
	if err != nil || string(data) != string(program(version)) {
		r.t.Fatalf("%s should hold %s: %q %v", path, version, data, err)
	}
}

func TestInstallWaitsUntilQuiet(t *testing.T) {
	r, key := newRig(t)
	r.publish(key, "0.3.0", program("0.3.0"))
	r.busy = true
	out, err := r.check(false)
	if err != nil || !out.Waiting || r.restarts != 0 {
		t.Fatal(out, err)
	}
	r.holds(r.Exe, "0.2.0")
	r.busy = false
	out, err = r.check(false)
	if err != nil || !out.Restarting || r.restarts != 1 || r.held != 1 {
		t.Fatal(out, err, r.restarts, r.held)
	}
	r.holds(r.Exe, "0.3.0")
	r.holds(r.previous(), "0.2.0")
	if r.downloads != 1 {
		t.Fatal("downloaded again while waiting", r.downloads)
	}
}

func TestNothingNewer(t *testing.T) {
	r, key := newRig(t)
	// The newest release is one without a server, such as the older line's.
	if out, err := r.check(false); err != nil || out.Restarting {
		t.Fatal(out, err)
	}
	for _, version := range []string{"0.2.0", "0.1.9"} {
		r.publish(key, version, program(version))
		if out, err := r.check(false); err != nil || out.Restarting || r.downloads != 0 {
			t.Fatal(version, out, err)
		}
	}
}

func TestRefusedDownloads(t *testing.T) {
	_, other, _ := ed25519.GenerateKey(rand.Reader)
	for name, publish := range map[string]func(*rig, ed25519.PrivateKey){
		"another key": func(r *rig, _ ed25519.PrivateKey) { r.publish(other, "0.3.0", program("0.3.0")) },
		"changed bytes": func(r *rig, key ed25519.PrivateKey) {
			r.publish(key, "0.3.0", program("0.3.0"))
			r.binary = program("0.3.1")
		},
		"says another version": func(r *rig, key ed25519.PrivateKey) { r.publish(key, "0.3.0", program("0.2.9")) },
		"does not run":         func(r *rig, key ed25519.PrivateKey) { r.publish(key, "0.3.0", []byte("not a program")) },
	} {
		t.Run(name, func(t *testing.T) {
			r, key := newRig(t)
			publish(r, key)
			if out, err := r.check(false); err == nil || out.Restarting || r.held != 0 {
				t.Fatal(out, err)
			}
			r.holds(r.Exe, "0.2.0")
			// The same release is left alone for a day, unless the user asks.
			tried := r.downloads
			if _, err := r.check(false); err != nil || r.downloads != tried {
				t.Fatal("tried again at once", err)
			}
			if _, err := r.check(true); err == nil {
				t.Fatal("an asked check did not try again")
			}
		})
	}
}

// next is the updater of the version that the last one installed.
func (r *rig) next() *Updater {
	return &Updater{Releases: r.Releases, Exe: r.Exe, Dir: r.Dir, Version: "0.3.0", Key: r.Key, Platform: r.Platform, StateVersion: 4}
}

func installed(t *testing.T) *rig {
	t.Helper()
	r, key := newRig(t)
	r.publish(key, "0.3.0", program("0.3.0"))
	if out, err := r.check(false); err != nil || !out.Restarting {
		t.Fatal(out, err)
	}
	return r
}

func boot(t *testing.T, u *Updater, stored int, want bool) {
	t.Helper()
	if back, err := u.Boot(stored); err != nil || back != want {
		t.Fatal(back, err)
	}
}

func TestProvenVersionStays(t *testing.T) {
	r := installed(t)
	up := r.next()
	boot(t, up, 4, false)
	if err := up.Proven(); err != nil {
		t.Fatal(err)
	}
	boot(t, up, 4, false)
	r.holds(r.Exe, "0.3.0")
}

func TestStopDuringTrialIsNotAFailure(t *testing.T) {
	r := installed(t)
	up := r.next()
	boot(t, up, 4, false)
	if err := up.Stopped(); err != nil {
		t.Fatal(err)
	}
	boot(t, up, 4, false)
	r.holds(r.Exe, "0.3.0")
}

func TestFailedVersionGoesBack(t *testing.T) {
	r := installed(t)
	up := r.next()
	boot(t, up, 4, false)
	boot(t, up, 4, true)
	r.holds(r.Exe, "0.2.0")
	// The old version runs again, in a process of its own.
	old := r.next()
	old.Version, old.Quiesce, old.Restart = "0.2.0", r.Quiesce, r.Restart
	r.restarts = 0
	if out, err := old.Check(context.Background(), true); err != nil || out.Restarting || r.restarts != 0 {
		t.Fatal("installed the version that did not stay up", out, err)
	}
}

func TestNewStateFormatDoesNotGoBack(t *testing.T) {
	r := installed(t)
	up := r.next()
	boot(t, up, 4, false)
	boot(t, up, 5, false)
	r.holds(r.Exe, "0.3.0")
}

func TestPlainHTTPIsRefused(t *testing.T) {
	r, _ := newRig(t)
	r.Releases = "http://example.invalid/releases"
	if _, err := r.check(true); err == nil || !strings.Contains(err.Error(), "HTTPS") {
		t.Fatal(err)
	}
}
