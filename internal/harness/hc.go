package harness

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Handles expire with superiud. Never let a caller construct a write target.
var hcSecret = []byte(rand.Text())
var hcSessionPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,47}$`)
var hcAddress = regexp.MustCompile(`^t[0-9a-z]+$`)
var errHC = errors.New("hc terminal or foreground identity unavailable or changed, refusing access")

type hcClient struct{ binary, session string }

func localHC() (hcClient, error) {
	home, err := os.UserHomeDir()
	s := os.Getenv("SUPERIU_HC_SESSION")
	if s == "" {
		s = "superiu"
	}
	if err != nil || !filepath.IsAbs(home) || !hcSessionPattern.MatchString(s) || strings.EqualFold(s, "default") {
		return hcClient{}, errors.New("invalid HOME or SUPERIU_HC_SESSION")
	}
	return hcClient{filepath.Join(home, ".local/bin/hc"), s}, nil
}

// ErrNotSent means that hc refused before typing anything, so a retry is safe.
var ErrNotSent = errors.New("nothing was typed")

func (c hcClient) call(dst any, args ...string) error {
	return c.callFor(15*time.Second, dst, args...)
}

func (c hcClient) callFor(limit time.Duration, dst any, args ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	out, err := c.command(ctx, append([]string{"--json"}, args...)...).Output()
	if err != nil {
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		// hc's documented exit codes for a refusal: usage, not found, machine,
		// unavailable, parameters, target, config, blocked, status, finished.
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() >= 2 && exit.ExitCode() <= 11 {
			return fmt.Errorf("hc %s: %w: exit %d", args[0], ErrNotSent, exit.ExitCode())
		}
		return fmt.Errorf("hc %s: %w", args[0], err)
	}
	if json.Unmarshal(out, dst) != nil {
		return fmt.Errorf("hc %s: invalid JSON", args[0])
	}
	return nil
}

// request asks one method of hc's JSON-RPC API through hc connect.
func (c hcClient) request(dst any, method string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := c.command(ctx, "connect")
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	defer func() { in.Close(); cancel(); cmd.Wait() }()
	if _, err := fmt.Fprintf(in, `{"jsonrpc":"2.0","id":1,"method":%q,"params":{}}`+"\n", method); err != nil {
		return fmt.Errorf("hc %s: %w", method, err)
	}
	var reply struct {
		ID     int
		Result json.RawMessage
	}
	dec := json.NewDecoder(io.LimitReader(out, 64<<20))
	for reply.ID != 1 {
		if err := dec.Decode(&reply); err != nil {
			return fmt.Errorf("hc %s: %w", method, err)
		}
	}
	if reply.Result == nil || json.Unmarshal(reply.Result, dst) != nil {
		return fmt.Errorf("hc %s: invalid reply", method)
	}
	return nil
}

func (c hcClient) command(ctx context.Context, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, c.binary, args...)
	cmd.WaitDelay = time.Second
	cmd.Env = []string{"HC_SESSION=" + c.session}
	for _, v := range os.Environ() {
		if !strings.HasPrefix(v, "HC_") {
			cmd.Env = append(cmd.Env, v)
		}
	}
	return cmd
}

type hcHandle struct {
	Session, Root, Agent, Address, Name, Record string
	Argv                                        []string
	Core                                        string
	PID, CreatedMS                              int64
	Process                                     string
}

func hcMAC(data []byte) []byte {
	m := hmac.New(sha256.New, hcSecret)
	m.Write(data)
	return m.Sum(nil)
}

type hcTerminal struct {
	Address, Name, Cwd, State string
	Argv                      []string
	PID                       int64
	CreatedMS                 int64 `json:"created_ms"`
	Keep                      *bool
	Foreground                *struct {
		PID  int64
		Name string
		Argv []string
	}
	Status *struct{ State, Kind, Msg string }
	// Records can hold a startup dialog before the main status is reported.
	Records  map[string]struct{ State, Kind string }
	StatusMS int64 `json:"status_ms"`
}

// Linux /proc/<pid>/stat fields after comm (which can itself contain ')').
func hcStat(pid int64) ([]string, error) {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	stat := string(b)
	f := strings.Fields(stat[strings.LastIndexByte(stat, ')')+1:])
	if err != nil || pid <= 0 || len(f) < 26 || f[0] == "Z" || f[19] == "0" {
		return nil, errHC
	}
	return f, nil
}

func (c hcClient) generation() (string, error) {
	var status struct {
		Core struct{ ID string }
		PID  int64
	}
	if err := c.call(&status, "server", "status"); err != nil {
		return "", err
	}
	f, err := hcStat(status.PID)
	if err != nil || status.Core.ID == "" {
		return "", errHC
	}
	return fmt.Sprintf("%s/%d/%s", status.Core.ID, status.PID, f[19]), nil
}

// get.foreground is sampled asynchronously. Also check the actual foreground
// process group, executable and process lifetime immediately before delivery.
func (h hcHandle) process(t hcTerminal) (string, error) {
	p := t.Foreground
	if p == nil || p.PID != t.PID || p.Name == "" || len(p.Argv) == 0 {
		return "", errHC
	}
	pid := strconv.FormatInt(t.PID, 10)
	f, err := hcStat(t.PID)
	if err != nil || f[2] != pid || f[4] == "0" || f[5] != pid || f[25] == "0" {
		return "", errHC
	}
	exe, err := os.Readlink("/proc/" + pid + "/exe")
	program, pathErr := filepath.EvalSymlinks(h.Argv[0])
	if err != nil || pathErr != nil {
		return "", errHC
	}
	base := filepath.Base(exe)
	switch base {
	case "sh", "bash", "dash", "zsh", "fish", "ksh", "busybox":
		return "", errHC
	}
	if exe != program {
		// Script CLIs must still be running the exact script. Pi sets
		// process.title to pi, overwriting Node's original argv on Linux.
		if base != "node" && !strings.HasPrefix(base, "python3") {
			return "", errHC
		}
		b, err := os.ReadFile("/proc/" + pid + "/cmdline")
		args := strings.Split(strings.TrimRight(string(b), "\x00"), "\x00")
		piTitle := base == "node" && h.Agent == "pi" && len(args) == 1 && args[0] == "pi"
		if err != nil || !piTitle && !slices.Equal(args[1:], h.Argv) {
			return "", errHC
		}
	}
	// starttime distinguishes PID reuse, startstack changes on exec with ASLR.
	identity := []string{exe, f[19], f[25], p.Name, p.Argv[0]}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(strings.Join(identity, "\x00")))), nil
}

func (c hcClient) inspect(h *hcHandle, starting bool) error {
	var t hcTerminal
	if err := c.call(&t, "get", h.Address); err != nil {
		return err
	}
	return h.verify(t, starting)
}

func (h *hcHandle) verify(t hcTerminal, starting bool) error {
	if t.Address != h.Address || t.Name != h.Name || t.Cwd != h.Root || !slices.Equal(t.Argv, h.Argv) || t.State != "live" || t.Keep == nil || *t.Keep || t.PID <= 0 || t.CreatedMS <= 0 {
		return errHC
	}
	if starting {
		if h.PID == 0 {
			h.PID, h.CreatedMS = t.PID, t.CreatedMS
		}
		if t.Foreground == nil && h.PID == t.PID && h.CreatedMS == t.CreatedMS {
			return nil // pending first foreground sample
		}
	}
	identity, err := h.process(t)
	if err != nil || h.PID != t.PID || h.CreatedMS != t.CreatedMS || !starting && h.Process != identity {
		return errHC
	}
	h.Process = identity
	return nil
}

// Spec describes one session to start.
type Spec struct {
	Root, Agent string
}

var hookCommand string

func newUUID() string {
	var id [16]byte
	rand.Read(id[:])
	id[6], id[8] = id[6]&15|64, id[8]&63|128
	return fmt.Sprintf("%x-%x-%x-%x-%x", id[:4], id[4:6], id[6:8], id[8:10], id[10:])
}

// SetHookCommand sets the shell command that Claude's session hooks run.
func SetHookCommand(command string) { hookCommand = command }

// HCStart launches a local program directly, without a parent shell or keep recovery.
func HCStart(spec Spec) (string, error) {
	root, agent := spec.Root, spec.Agent
	if !supported(agent) || !filepath.IsAbs(root) {
		return "", errors.New("invalid agent or project path")
	}
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	if st, err := os.Stat(root); err != nil || !st.IsDir() {
		return "", errors.New("invalid project directory")
	}
	c, err := localHC()
	if err != nil {
		return "", err
	}
	path, err := exec.LookPath(agent)
	if err != nil || !filepath.IsAbs(path) {
		return "", fmt.Errorf("cannot resolve %s on PATH", agent)
	}
	h := hcHandle{Session: c.session, Root: root, Agent: agent, Name: "siu-" + strings.ToLower(rand.Text()[:26]), Argv: []string{path}}
	switch agent {
	case "codex":
		h.Argv = append(h.Argv, "--no-daemon")
	case "pi":
		// Older versions of Pi would refuse to start. They keep the terminal view.
		if hasFlag(path, "--session-id") {
			h.Record = newUUID()
			h.Argv = append(h.Argv, "--session-id", h.Record)
		}
	case "claude":
		h.Record = newUUID()
		// Newer models get no checklist tools unless one of them is named here.
		h.Argv = append(h.Argv, "--session-id", h.Record, "--allowedTools", "TaskCreate,TaskGet,TaskList,TaskUpdate")
		if hookCommand != "" {
			h.Argv = append(h.Argv, "--settings", HookSettings(hookCommand))
		}
	}
	var run struct{ Address, Name, Cwd, State string }
	args := []string{"run", "--bg", "--no-parent", "--no-notify", "--name", h.Name, "--cwd", root, "--"}
	if err := c.call(&run, append(args, h.Argv...)...); err != nil {
		return "", err
	}
	if !hcAddress.MatchString(run.Address) || run.Name != h.Name || run.Cwd != root || run.State != "live" {
		return "", errHC
	}
	h.Address = run.Address
	h.Core, err = c.generation()
	if err != nil {
		return "", err
	}
	deadline := time.Now().Add(6 * time.Second)
	for time.Now().Before(deadline) {
		if err := c.inspect(&h, true); err != nil {
			return "", err
		}
		if h.Process != "" {
			data, err := json.Marshal(h)
			return base64.RawURLEncoding.EncodeToString(append(hcMAC(data), data...)), err
		}
		time.Sleep(150 * time.Millisecond)
	}
	return "", errHC
}

func hcDecode(c hcClient, token string) (hcHandle, error) {
	var h hcHandle
	b, err := base64.RawURLEncoding.Strict().DecodeString(token)
	if err != nil || len(b) <= sha256.Size || !hmac.Equal(b[:sha256.Size], hcMAC(b[sha256.Size:])) || json.Unmarshal(b[sha256.Size:], &h) != nil || h.Session != c.session {
		return h, errHC
	}
	return h, nil
}

func hcCheck(token string) (hcClient, hcHandle, error) {
	c, err := localHC()
	if err != nil {
		return c, hcHandle{}, errHC
	}
	h, err := hcDecode(c, token)
	if err != nil {
		return c, h, err
	}
	core, err := c.generation()
	if err != nil || core != h.Core {
		return c, h, errHC
	}
	return c, h, c.inspect(&h, false)
}

func hcInput(token, action string, limit time.Duration, values ...string) error {
	c, h, err := hcCheck(token)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrNotSent, err)
	}
	var result struct{ Turn *uint64 }
	// hc addresses are permanent on this core. Live names can be reused.
	if err := c.callFor(limit, &result, append([]string{action, "--", h.Address}, values...)...); err != nil {
		return err
	}
	if result.Turn == nil {
		return errors.New("hc delivery unconfirmed")
	}
	return nil
}

// HCSend submits text once. hc holds it for up to 60 s while the terminal has
// an unfinished draft, so the limit is longer than that.
func HCSend(handle, text string) error {
	if strings.TrimSpace(text) == "" || strings.ContainsAny(text, "\x00\x1b") {
		return fmt.Errorf("%w: invalid prompt", ErrNotSent)
	}
	return hcInput(handle, "send", 75*time.Second, text)
}

func HCKey(handle, key string) error {
	switch key {
	case "escape":
		key = "esc"
	case "enter", "up", "down", "ctrl+c":
	default:
		return errors.New("unsupported key")
	}
	return hcInput(handle, "keys", 15*time.Second, key)
}

// Observation is what can be seen of one thread without changing it.
type Observation struct {
	// Ended: hc no longer has this terminal, or it belongs to another Core.
	Ended bool
	// Unclear: the terminal lives but its foreground program is not the agent.
	Unclear bool
	// Program is the agent's own report through hc, with its time in ms.
	Program, ProgramKind string
	ProgramAt            int64
	// Session is the provider's session ID when it is known for certain.
	Session string
	// Turn comes from the session record. Size is the record's length.
	Turn Turn
	Size int64
	// Todos is the agent's own checklist. Nothing is made up without one.
	Todos []Todo
}

// HCObserve looks at every handle with two hc calls in total. An error means
// that hc itself could not be asked, so nothing new is known about any of them.
func HCObserve(handles []string) ([]Observation, error) {
	c, err := localHC()
	if err != nil {
		return nil, err
	}
	core, err := c.generation()
	if err != nil {
		return nil, err
	}
	var list struct{ Terminals []hcTerminal }
	// hc ls prints a short form without the identity fields.
	if err := c.request(&list, "terminal.list"); err != nil {
		return nil, err
	}
	live := make(map[string]hcTerminal, len(list.Terminals))
	for _, t := range list.Terminals {
		live[t.Address] = t
	}
	out := make([]Observation, len(handles))
	for i, token := range handles {
		h, err := hcDecode(c, token)
		if err != nil {
			out[i].Ended = true
			continue
		}
		t, ok := live[h.Address]
		if !ok || h.Core != core || t.CreatedMS != h.CreatedMS || t.State != "live" {
			out[i].Ended = true
		} else {
			if h.verify(t, false) != nil {
				out[i].Unclear = true
			}
			if t.Status != nil {
				out[i].Program, out[i].ProgramKind, out[i].ProgramAt = t.Status.State, t.Status.Kind, t.StatusMS
			} else {
				for _, r := range t.Records {
					if r.State == "blocked" {
						out[i].Program, out[i].ProgramKind, out[i].ProgramAt = r.State, r.Kind, t.StatusMS
					}
				}
			}
		}
		out[i].Session = h.Record
		if s, err := h.record(); err == nil && !out[i].Ended {
			if turn, size, err := fileTurn(h.Agent, s.file); err == nil {
				out[i].Session, out[i].Turn, out[i].Size = s.id, turn, size
			}
			out[i].Todos = fileTodos(h.Agent, s.file)
		}
	}
	return out, nil
}

// HCSession is the provider session that a handle was started with, if known.
func HCSession(handle string) string {
	c, err := localHC()
	if err != nil {
		return ""
	}
	h, err := hcDecode(c, handle)
	if err != nil {
		return ""
	}
	return h.Record
}

func (h hcHandle) recordFile() (string, string, error) {
	home, err := os.UserHomeDir()
	if err != nil || h.Record == "" {
		return "", "", errRecord
	}
	return locate(home, handle{Root: h.Root, Agent: h.Agent}, reference{Kind: "id", Value: h.Record})
}

func HCScreen(handle string) (string, error) {
	c, h, err := hcCheck(handle)
	if err != nil {
		return "", err
	}
	var r struct{ Text *string }
	if err := c.call(&r, "read", "--lines", "200", h.Address); err != nil {
		return "", err
	}
	if r.Text == nil {
		return "", errHC
	}
	return *r.Text, nil
}

// HCMessages reads the conversation of one terminal, or only what follows the
// mark in after. It returns errRecord rather than guess which session is shown.
func HCMessages(root, agent, handle, after string) (Page, error) {
	_, h, err := hcCheck(handle)
	path, pathErr := filepath.EvalSymlinks(root)
	if err != nil || pathErr != nil || path != h.Root || agent != h.Agent {
		return Page{}, errRecord
	}
	s, err := h.record()
	if err != nil {
		return Page{}, errRecord
	}
	page, err := readPage(h.Agent, s, after)
	if err != nil {
		return Page{}, errRecord
	}
	if _, _, err := hcCheck(handle); err != nil {
		return Page{}, errRecord
	}
	return page, nil
}
