package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/Kayphoon/SuperIU/internal/harness"
	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/server"
)

func main() {
	if err := run(); err != nil {
		if errors.Is(err, errRestart) {
			os.Exit(restartStatus)
		}
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	dir, err := home()
	if err != nil {
		return err
	}
	if len(os.Args) == 1 {
		up, err := updater(dir)
		if err != nil {
			return err
		}
		if up != nil {
			// First of all: a new version that did not stay up is put back here.
			again, err := up.Boot(projects.VersionOf(filepath.Join(dir, "projects.json")))
			if err != nil {
				log.Print("update: ", err)
			}
			if again {
				return errRestart
			}
		}
		if key, ok := os.LookupEnv("SUPERIU_KEY_FILE"); ok {
			if err := harness.LoadHCKey(key); err != nil {
				return err
			}
		}
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		command, err := hookCommand(dir)
		if err != nil {
			return err
		}
		harness.SetHookCommand(command)
		harness.SetMCPCommand(exe, dir)
		acp := harness.NewACPManager(dir, exe)
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		return serve(ctx, dir, newRunner(acp), up)
	}
	if os.Args[1] == "lead" {
		return lead(dir, os.Args[2:], os.Stdin, os.Stdout)
	}
	if len(os.Args) == 2 {
		switch os.Args[1] {
		case "bridge":
			return bridge(dir, os.Stdin, os.Stdout)
		case "rpc":
			return request(dir, os.Stdin, os.Stdout)
		case "hook":
			hook(dir, os.Stdin)
			return nil
		case "guard":
			return guard(os.Stdin, os.Stdout)
		case "mcp":
			return mcpCmd(dir, os.Stdin, os.Stdout)
		case "version":
			fmt.Println(version())
			return nil
		case "update":
			return update(dir, os.Stdout)
		}
	}
	return errors.New("usage: superiud [bridge|rpc|hook|guard|lead|mcp|version|update]")
}

func newRunner(acp *harness.ACPManager) server.Runner {
	return server.Runner{
		Tidy: harness.Tidy,
		Start: func(spec harness.Spec) (string, error) {
			if spec.Agent == "agy-acp" {
				handle, _, err := acp.Start(spec)
				return handle, err
			}
			return harness.HCStart(spec)
		},
		Send: func(handle, text string) error {
			if strings.HasPrefix(handle, "acp:") {
				return acp.Send(handle, text)
			}
			return harness.HCSend(handle, text)
		},
		Write:  harness.HCWrite,
		Key:    harness.HCKey,
		Screen: harness.HCScreen,
		Messages: func(root, agent, handle, session, after string) (harness.Page, error) {
			if agent == "agy-acp" || strings.HasPrefix(handle, "acp:") {
				if handle != "" {
					return acp.Messages(handle, after)
				}
				return acp.Messages(session, after)
			}
			return harness.HCMessages(root, agent, handle, session, after)
		},
		Interrupt: func(handle string) error {
			if strings.HasPrefix(handle, "acp:") {
				return acp.Interrupt(handle)
			}
			return harness.HCInterrupt(handle)
		},
		End: func(handle string) error {
			if strings.HasPrefix(handle, "acp:") {
				return acp.End(handle)
			}
			return harness.HCEnd(handle)
		},
		Observe: func(handles []string) ([]harness.Observation, error) {
			var acpHandles, termHandles []string
			for _, h := range handles {
				if strings.HasPrefix(h, "acp:") {
					acpHandles = append(acpHandles, h)
				} else {
					termHandles = append(termHandles, h)
				}
			}
			var acpObs map[string]harness.Observation
			if len(acpHandles) > 0 {
				acpObs = acp.Observe(acpHandles)
			}
			var termObs []harness.Observation
			if len(termHandles) > 0 {
				var err error
				termObs, err = harness.HCObserve(termHandles)
				if err != nil {
					return nil, err
				}
			}
			out := make([]harness.Observation, len(handles))
			ti := 0
			for i, h := range handles {
				if strings.HasPrefix(h, "acp:") {
					out[i] = acpObs[h]
				} else {
					out[i] = termObs[ti]
					ti++
				}
			}
			return out, nil
		},
		Session:  harness.HCSession,
		Terminal: harness.HCTerminal,
		Answer: func(handle, item, choice, text string) error {
			if strings.HasPrefix(handle, "acp:") {
				return acp.Answer(handle, item, choice, text)
			}
			return errors.New("answer not supported for terminal")
		},
		Token: func(handle string) string {
			if strings.HasPrefix(handle, "acp:") {
				return acp.Token(handle)
			}
			return ""
		},
	}
}
