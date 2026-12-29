package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"sync"

	"github.com/Kayphoon/SuperIU/internal/harness"
)

func guardedStart(dir, command string) func(harness.Spec) (string, error) {
	return func(spec harness.Spec) (string, error) {
		return harness.HCStartWithGuard(spec, func(agent string) ([]string, error) {
			return guardOptions(dir, command, agent)
		})
	}
}

// The shell command is fixed by hookCommand. Only stdin carries agent input.
const piGuard = `import { spawnSync } from "node:child_process";
export default function (pi) {
  pi.on("tool_call", (event) => {
    if (event.toolName !== "bash") return;
    const result = spawnSync("/bin/sh", ["-c", %s], {
      input: JSON.stringify(event.input), encoding: "utf8", timeout: 5000
    });
    if (result.status !== 0) return {block: true, reason: "无法运行主对话等待检查"};
    const reply = JSON.parse(result.stdout);
    if (reply.decision === "deny") return {block: true, reason: reply.reason, terminate: true};
  });
}
`

func guardOptions(dir, command, agent string) ([]string, error) {
	cmd := command + " guard " + agent
	switch agent {
	case "codex":
		// SessionFlags hooks are subject to Codex's normal hook trust checks.
		config := `hooks.PreToolUse=[{matcher="^Bash$",hooks=[{type="command",command=` + strconv.Quote(cmd) + `,timeout=5}]}]`
		return []string{"-c", config}, nil
	case "pi":
		quoted, _ := json.Marshal(cmd)
		path, err := guardFile(dir, "pi", "guard.ts", []byte(fmt.Sprintf(piGuard, quoted)))
		if err != nil {
			return nil, err
		}
		return []string{"--extension", path}, nil
	case "agy":
		// A shared server can ignore --add-dir. Expose only the hook workspace,
		// never the daemon directory. The host decides whether to trust it.
		quoted, _ := json.Marshal(cmd)
		config := fmt.Sprintf(`{"superiu-wait":{"enabled":true,"PreToolUse":[{"matcher":"^run_command$","hooks":[{"type":"command","command":%s,"timeout":5}]}]}}`, quoted)
		path, err := guardFile(dir, "agy", ".agents/hooks.json", []byte(config))
		if err != nil {
			return nil, err
		}
		return []string{"--no-server", "--add-dir", filepath.Dir(filepath.Dir(path))}, nil
	default:
		return nil, nil // Claude already has its own stricter guard.
	}
}

var guardFiles sync.Mutex

// Use stable paths across new and resumed sessions. Never overwrite an active
// extension, follow a symlink or edit hooks in the user's project or home.
func guardFile(dir, agent, name string, data []byte) (string, error) {
	guardFiles.Lock()
	defer guardFiles.Unlock()
	root := filepath.Join(dir, fmt.Sprintf("guard-%s-%x", agent, sha256.Sum256(data)))
	path := filepath.Join(root, name)
	for _, folder := range []string{root, filepath.Dir(path)} {
		if err := os.Mkdir(folder, 0700); err != nil && !os.IsExist(err) {
			return "", err
		}
		if err := privateDir(folder); err != nil {
			return "", err
		}
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if os.IsExist(err) {
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() || info.Size() != int64(len(data)) {
			return "", errors.New("主对话等待检查文件异常")
		}
		if prev, err := os.ReadFile(path); err != nil || !bytes.Equal(prev, data) {
			return "", errors.New("主对话等待检查文件已变化")
		}
		return path, nil
	}
	if err != nil {
		return "", err
	}
	_, err = f.Write(data)
	return path, errors.Join(err, f.Close())
}

// These engines keep their own shell policy. An empty object defers to it,
// including for dispatch. Only Claude's original guard grants explicit allows.
func waitGuard(agent string, in io.Reader, out io.Writer) error {
	var event struct {
		Command string `json:"command"`
		Input   struct {
			Command string `json:"command"`
		} `json:"tool_input"`
		Call struct {
			Args struct {
				Command string `json:"CommandLine"`
			} `json:"args"`
		} `json:"toolCall"`
	}
	err := json.NewDecoder(io.LimitReader(in, 8<<20)).Decode(&event)
	var command string
	switch agent {
	case "pi":
		command = event.Command
	case "codex":
		command = event.Input.Command
	case "agy":
		command = event.Call.Args.Command
	default:
		return errors.New("未知的主对话等待检查协议")
	}
	enc := json.NewEncoder(out)
	reason := leadWaitReason
	if err != nil || command == "" {
		reason = "主对话等待检查无法读取命令"
	} else if !blocksWait(command) {
		return enc.Encode(struct{}{})
	}
	if agent == "codex" {
		return enc.Encode(map[string]any{"hookSpecificOutput": map[string]string{
			"hookEventName": "PreToolUse", "permissionDecision": "deny", "permissionDecisionReason": reason,
		}})
	}
	return enc.Encode(map[string]string{"decision": "deny", "reason": reason})
}
