// Package selfupdate replaces the running superiud with a newer signed release
// and goes back when the new one does not stay up.
package selfupdate

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Kayphoon/SuperIU/internal/release"
)

const (
	firstCheck = time.Minute
	checkEvery = time.Hour
	// A release that waits for the agents to finish is tried again this soon.
	waitRetry = time.Minute
	// A version that failed to download or check is left alone this long.
	backoff = 24 * time.Hour
)

// Updater installs releases over one superiud binary.
type Updater struct {
	Releases string // the releases page, release.Repository + "/releases"
	Exe      string // the binary systemd starts
	Dir      string // state directory
	Version  string
	Key      ed25519.PublicKey
	Platform string // such as linux-amd64
	// StateVersion is the format of projects.json that this build reads.
	StateVersion int
	// Quiesce holds new work off and reports whether nothing is running.
	// release lets work in again.
	Quiesce func() (release func(), ok bool)
	// Restart ends the process so that systemd starts Exe again.
	Restart func()
	Client  *http.Client

	checking sync.Mutex
	replaced bool       // under checking: the new binary is in place
	files    sync.Mutex // guards the state file
}

// state survives the restart between two versions.
type state struct {
	// Pending was installed and has not yet stayed up. Tries counts its starts.
	Pending string `json:",omitempty"`
	Tries   int    `json:",omitempty"`
	// Previous is in Exe + ".previous" and reads StateVersion.
	Previous     string `json:",omitempty"`
	StateVersion int    `json:",omitempty"`
	// Bad versions did not stay up and are not installed again.
	Bad      []string  `json:",omitempty"`
	Failed   string    `json:",omitempty"`
	FailedAt time.Time `json:",omitzero"`
}

func (u *Updater) statePath() string { return filepath.Join(u.Dir, "update.json") }

func (u *Updater) previous() string { return u.Exe + ".previous" }

func (u *Updater) read() (state, error) {
	var s state
	data, err := os.ReadFile(u.statePath())
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	return s, json.Unmarshal(data, &s)
}

func (u *Updater) change(edit func(*state)) error {
	u.files.Lock()
	defer u.files.Unlock()
	s, err := u.read()
	if err != nil {
		return err
	}
	edit(&s)
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return replace(u.statePath(), strings.NewReader(string(data)), 0o600)
}

// Boot runs before the daemon serves. A version that was started once after
// its installation and never proved itself is put back, and restart is true.
// stored is the format of projects.json on disk.
func (u *Updater) Boot(stored int) (restart bool, err error) {
	u.files.Lock()
	s, err := u.read()
	u.files.Unlock()
	if err != nil || s.Pending == "" {
		return false, err
	}
	if s.Pending != u.Version {
		// Someone else installed another binary since.
		return false, u.change(func(s *state) { s.Pending, s.Tries = "", 0 })
	}
	if s.Tries == 0 {
		return false, u.change(func(s *state) { s.Tries = 1 })
	}
	if stored > s.StateVersion {
		// The older build would drop what it does not know from projects.json.
		log.Printf("update: %s did not stay up, but it has upgraded projects.json and %s cannot read it; staying", s.Pending, s.Previous)
		return false, u.change(func(s *state) { s.Pending, s.Tries = "", 0 })
	}
	if err := os.Rename(u.previous(), u.Exe); err != nil {
		return false, errors.Join(err, u.change(func(s *state) { s.Pending, s.Tries = "", 0 }))
	}
	log.Printf("update: %s did not stay up, back to %s", s.Pending, s.Previous)
	return true, u.change(func(s *state) {
		s.Bad = append(s.Bad, s.Pending)
		s.Pending, s.Tries = "", 0
	})
}

// Proven ends the trial of a new version.
func (u *Updater) Proven() error {
	u.files.Lock()
	s, err := u.read()
	u.files.Unlock()
	if err != nil || s.Pending == "" {
		return err
	}
	log.Printf("update: now running %s", u.Version)
	return u.change(func(s *state) { s.Pending, s.Tries = "", 0 })
}

// Stopped is called when the daemon is asked to stop, which says nothing
// against a version that is still on trial.
func (u *Updater) Stopped() error {
	u.files.Lock()
	s, err := u.read()
	u.files.Unlock()
	if err != nil || s.Pending != u.Version {
		return err
	}
	return u.change(func(s *state) { s.Tries = 0 })
}

// Run looks for releases until ctx ends.
func (u *Updater) Run(ctx context.Context) {
	wait := firstCheck
	said := ""
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		out, err := u.Check(ctx, false)
		wait = checkEvery
		if out.Waiting {
			wait = waitRetry
		}
		line := out.Message
		if err != nil {
			line = err.Error()
		}
		if line != "" && line != said && ctx.Err() == nil {
			log.Print("update: ", line)
		}
		said = line
		if out.Restarting {
			return
		}
	}
}

// Outcome is what one check came to.
type Outcome struct {
	Message             string
	Waiting, Restarting bool
}

// Check installs the newest release when it is newer and nothing is running.
// asked is a check the user started, which also retries a failed version.
func (u *Updater) Check(ctx context.Context, asked bool) (Outcome, error) {
	u.checking.Lock()
	defer u.checking.Unlock()
	// A check that waited behind the one that installed has nothing left to do.
	if u.replaced {
		return Outcome{Message: "正在重启", Restarting: true}, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()

	var m release.Manifest
	if err := u.manifest(ctx, &m); err != nil {
		return Outcome{}, fmt.Errorf("检查更新失败: %w", err)
	}
	if !release.Newer(m.Version, u.Version) {
		return Outcome{Message: "已是最新版本 " + u.Version}, nil
	}
	u.files.Lock()
	s, err := u.read()
	u.files.Unlock()
	if err != nil {
		return Outcome{}, err
	}
	if slices.Contains(s.Bad, m.Version) {
		return Outcome{Message: m.Version + " 装上后起不来，不再安装"}, nil
	}
	if !asked && s.Failed == m.Version && time.Since(s.FailedAt) < backoff {
		return Outcome{}, nil
	}
	staged, err := u.stage(ctx, m)
	if err != nil {
		if ctx.Err() == nil {
			u.change(func(s *state) { s.Failed, s.FailedAt = m.Version, time.Now() })
		}
		return Outcome{}, fmt.Errorf("下载 %s 失败: %w", m.Version, err)
	}
	done, ok := u.Quiesce()
	if !ok {
		return Outcome{Message: m.Version + " 已下载，等 agent 都停下再换上", Waiting: true}, nil
	}
	if err := u.install(staged, m.Version); err != nil {
		done()
		return Outcome{}, fmt.Errorf("换上 %s 失败: %w", m.Version, err)
	}
	os.RemoveAll(filepath.Dir(staged))
	// Work stays held off until the process is gone.
	u.replaced = true
	u.Restart()
	return Outcome{Message: "正在换上 " + m.Version + " 并重启", Restarting: true}, nil
}

func (u *Updater) manifest(ctx context.Context, m *release.Manifest) error {
	body, err := u.get(ctx, u.Releases+"/latest/download/"+release.ManifestName)
	if errors.Is(err, errNotFound) {
		// The newest release has no server to offer, such as an older line's.
		m.Version = ""
		return nil
	}
	if err != nil {
		return err
	}
	defer body.Close()
	if err := json.NewDecoder(io.LimitReader(body, 1<<20)).Decode(m); err != nil {
		return err
	}
	if !release.Valid(m.Version) {
		return fmt.Errorf("the release names no version: %q", m.Version)
	}
	return nil
}

// stage leaves a checked binary in the state directory.
func (u *Updater) stage(ctx context.Context, m release.Manifest) (string, error) {
	file, err := m.File(u.Key, u.Platform)
	if err != nil {
		return "", err
	}
	dir := filepath.Join(u.Dir, "update")
	path := filepath.Join(dir, "superiud-"+m.Version)
	if matches(path, file) {
		return path, nil
	}
	if err := os.RemoveAll(dir); err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	body, err := u.get(ctx, u.Releases+"/download/v"+m.Version+"/"+file.Name)
	if err != nil {
		return "", err
	}
	defer body.Close()
	if err := replace(path, io.LimitReader(body, file.Size+1), 0o700); err != nil {
		return "", err
	}
	if !matches(path, file) {
		os.Remove(path)
		return "", errors.New("the download does not match the signed size and digest")
	}
	probe, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	said, err := exec.CommandContext(probe, path, "version").Output()
	if err != nil || strings.TrimSpace(string(said)) != m.Version {
		os.Remove(path)
		return "", fmt.Errorf("the new superiud does not run here: %q %v", strings.TrimSpace(string(said)), err)
	}
	return path, nil
}

func matches(path string, want release.File) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	return err == nil && n == want.Size && hex.EncodeToString(h.Sum(nil)) == want.SHA256
}

// install keeps the running binary as .previous and puts staged in its place.
// The trial is on disk before the new binary can be started.
func (u *Updater) install(staged, version string) error {
	if err := copyFile(u.previous(), u.Exe); err != nil {
		return err
	}
	if err := u.change(func(s *state) {
		s.Pending, s.Tries = version, 0
		s.Previous, s.StateVersion = u.Version, u.StateVersion
		s.Failed, s.FailedAt = "", time.Time{}
	}); err != nil {
		return err
	}
	if err := copyFile(u.Exe, staged); err != nil {
		return errors.Join(err, u.change(func(s *state) { s.Pending = "" }))
	}
	return nil
}

func copyFile(to, from string) error {
	f, err := os.Open(from)
	if err != nil {
		return err
	}
	defer f.Close()
	return replace(to, f, 0o700)
}

// replace writes beside path and renames, so path is never half a file. A
// running program keeps the file it was started from.
func replace(path string, data io.Reader, mode os.FileMode) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".superiud-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = io.Copy(f, data)
	err = errors.Join(err, f.Chmod(mode), f.Sync(), f.Close())
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

var errNotFound = errors.New("not found")

// Only HTTPS carries a release, but for tests on this machine.
func secure(u *url.URL) bool {
	if u.Scheme == "https" {
		return true
	}
	ip := net.ParseIP(u.Hostname())
	return u.Scheme == "http" && ip != nil && ip.IsLoopback()
}

func (u *Updater) get(ctx context.Context, address string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	if !secure(req.URL) {
		return nil, errors.New("releases are fetched over HTTPS only")
	}
	client := http.Client{}
	if u.Client != nil {
		client = *u.Client
	}
	client.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		if !secure(next.URL) || len(via) >= 10 {
			return errors.New("refusing the redirect")
		}
		return nil
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		if resp.StatusCode == http.StatusNotFound {
			return nil, errNotFound
		}
		return nil, errors.New(resp.Status)
	}
	return resp.Body, nil
}
