// Package harness controls named Herdr agents in a dedicated local session.
package harness

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"
)

const binary = "/opt/homebrew/bin/herdr"
const session = "superiu-projects"

var errPane = errors.New("Herdr agent identity or foreground process changed, refusing access")
var startup sync.Mutex
var native = client{run: execute, launch: launchServer}

type client struct {
	run    func(...string) ([]byte, error)
	launch func() error
}

func commandArgs(args ...string) []string { return append([]string{"--session", session}, args...) }

func execute(args ...string) ([]byte, error) {
	timeout := 5 * time.Second
	if args[0] == "agent" && args[1] == "start" {
		timeout = 40 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, commandArgs(args...)...)
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		// Never echo command arguments or transcripts in errors.
		var resp struct{ Error struct{ Code string } }
		if json.Unmarshal(out, &resp) == nil && resp.Error.Code != "" {
			err = errors.New(resp.Error.Code)
		}
		return nil, fmt.Errorf("herdr %s %s: %w", args[0], args[1], err)
	}
	return out, nil
}

func launchServer() error {
	// No request context or inherited pipes. nil stdio maps to /dev/null.
	cmd := exec.Command(binary, commandArgs("server")...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}

func (c client) running() (bool, error) {
	out, err := c.run("status", "server", "--json")
	if err != nil {
		return false, err
	}
	var s struct {
		Status  string
		Running *bool
	}
	if json.Unmarshal(out, &s) != nil || s.Running == nil || !((*s.Running && s.Status == "running") || (!*s.Running && s.Status == "not_running")) {
		return false, errors.New("invalid Herdr server status")
	}
	return *s.Running, nil
}

func (c client) ensure() error {
	startup.Lock()
	defer startup.Unlock()
	if ok, err := c.running(); ok || err != nil {
		return err
	}
	if err := c.launch(); err != nil {
		return err
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if ok, _ := c.running(); ok {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return errors.New("server did not become ready")
}

type location struct {
	Pane      string `json:"pane_id"`
	Terminal  string `json:"terminal_id"`
	Workspace string `json:"workspace_id"`
	Tab       string `json:"tab_id"`
}
type reference struct{ Source, Agent, Kind, Value string }
type info struct {
	location
	Name, Agent string
	Status      string     `json:"agent_status"`
	Pending     bool       `json:"launch_pending"`
	Session     *reference `json:"agent_session"`
}
type handle struct {
	location
	Root, Agent, Name string
	Shell, Group      int
	Initial           *reference
}
type process struct {
	Pane       string `json:"pane_id"`
	Shell      int    `json:"shell_pid"`
	Group      int    `json:"foreground_process_group_id"`
	Foreground []struct {
		PID         int
		Name, Argv0 string
		Argv        []string
	} `json:"foreground_processes"`
}
type result struct {
	Root      info `json:"root_pane"`
	Workspace struct {
		ID    string `json:"workspace_id"`
		Label string
	}
	Tab struct {
		ID string `json:"tab_id"`
	}
	Agent   info
	Process process `json:"process_info"`
}

func (c client) query(args ...string) (result, error) {
	out, err := c.run(args...)
	if err != nil {
		return result{}, err
	}
	var r struct {
		Result *result
		Error  json.RawMessage
	}
	if json.Unmarshal(out, &r) != nil || r.Result == nil || len(r.Error) > 0 {
		return result{}, errors.New("invalid Herdr response")
	}
	return *r.Result, nil
}

func supported(agent string) bool {
	return agent == "claude" || agent == "codex" || agent == "agy" || agent == "pi"
}

var namePattern = regexp.MustCompile(`^siu-[a-z2-7]{26}$`)

func (h handle) matches(a info) bool {
	return h.location == a.location && h.Name == a.Name && h.Agent == a.Agent && !a.Pending
}
func (c client) foreground(h handle) (process, error) {
	r, err := c.query("pane", "process-info", "--pane", h.Pane)
	if err != nil {
		return process{}, err
	}
	p := r.Process
	if p.Pane != h.Pane || p.Shell <= 0 || p.Group <= 0 || p.Group == p.Shell {
		return process{}, errPane
	}
	for _, f := range p.Foreground {
		if f.PID != p.Group {
			continue
		}
		if f.Name == h.Agent || filepath.Base(f.Argv0) == h.Agent {
			return p, nil
		}
		if f.Name == "node" && len(f.Argv) > 1 && (filepath.Base(f.Argv[1]) == h.Agent || filepath.Base(f.Argv[1]) == h.Agent+".js" || (h.Agent == "pi" && strings.HasSuffix(f.Argv[1], "/pi-coding-agent/dist/cli.js"))) {
			return p, nil
		}
	}
	return process{}, errPane
}

// Start creates a fresh unfocused workspace. Never type a launch command into a shell.
func Start(root, agent string) (string, error) { return native.start(root, agent) }
func (c client) start(root, agent string) (string, error) {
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
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	if err = c.ensure(); err != nil {
		return "", fmt.Errorf("check %s --session %s server: %w", binary, session, err)
	}
	name := "siu-" + strings.ToLower(rand.Text()[:26])
	path := filepath.Join(home, ".local/bin") + ":/opt/homebrew/bin:/usr/bin:/bin:/usr/sbin:/sbin"
	r, err := c.query("workspace", "create", "--no-focus", "--cwd", root, "--label", name, "--env", "PATH="+path)
	if err != nil {
		return "", err
	}
	h := handle{location: r.Root.location, Root: root, Name: name, Agent: agent}
	if r.Workspace.Label != name || r.Workspace.ID != h.Workspace || r.Tab.ID != h.Tab || h.Workspace == "" || h.Tab == "" || h.Pane == "" || h.Terminal == "" || r.Root.Agent != "" {
		return "", errPane
	}
	r, err = c.query("agent", "start", name, "--kind", agent, "--pane", h.Pane)
	if err != nil {
		// A trust dialog makes agent start return agent_not_ready. Recover only
		// the freshly named blocked agent so the user can inspect and answer it.
		blocked, lookupErr := c.query("agent", "get", name)
		if lookupErr != nil || blocked.Agent.Status != "blocked" {
			return "", err
		}
		r = blocked
	}
	if !h.matches(r.Agent) {
		return "", errPane
	}
	p, err := c.foreground(h)
	if err != nil {
		return "", err
	}
	h.Shell, h.Group, h.Initial = p.Shell, p.Group, r.Agent.Session
	data, err := json.Marshal(h)
	return base64.RawURLEncoding.EncodeToString(data), err
}

func (c client) check(token string) (handle, *reference, error) {
	var h handle
	data, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || json.Unmarshal(data, &h) != nil || !supported(h.Agent) || !namePattern.MatchString(h.Name) || h.Terminal == "" || h.Pane == "" || h.Tab == "" || h.Workspace == "" || !filepath.IsAbs(h.Root) || h.Shell <= 0 || h.Group <= 0 {
		return handle{}, nil, errPane
	}
	r, err := c.query("agent", "get", h.Name)
	if err != nil {
		return handle{}, nil, err
	}
	if !h.matches(r.Agent) {
		return handle{}, nil, errPane
	}
	p, err := c.foreground(h)
	if err != nil {
		return handle{}, nil, err
	}
	if p.Shell != h.Shell || p.Group != h.Group {
		return handle{}, nil, errPane
	}
	return h, r.Agent.Session, nil
}

func Screen(pane string) (string, error) {
	h, _, err := native.check(pane)
	if err != nil {
		return "", err
	}
	out, err := native.run("agent", "read", h.Name, "--source", "recent", "--lines", "200")
	return string(out), err
}

// Send submits a prompt including Enter. Never retry a possibly accepted prompt.
func Send(pane, text string) error {
	if strings.TrimSpace(text) == "" || strings.ContainsAny(text, "\x00\x1b") {
		return errors.New("invalid prompt")
	}
	return native.input(pane, "prompt", text)
}
func Key(pane, key string) error {
	switch key {
	case "escape":
		key = "esc"
	case "enter", "up", "down", "ctrl+c":
	default:
		return errors.New("unsupported key")
	}
	return native.input(pane, "send-keys", key)
}
func (c client) input(token, action, value string) error {
	h, ref, err := c.check(token)
	if err != nil {
		return err
	}
	if (ref != nil && ref.Agent != h.Agent) || (h.Initial != nil && (ref == nil || *ref != *h.Initial)) {
		return errPane
	}
	_, err = c.query("agent", action, h.Name, value)
	return err
}
