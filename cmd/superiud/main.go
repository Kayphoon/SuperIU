package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/Kayphoon/SuperIU/internal/harness"
	"github.com/Kayphoon/SuperIU/internal/server"
)

func main() {
	if err := run(); err != nil {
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
		if key, ok := os.LookupEnv("SUPERIU_KEY_FILE"); ok {
			if err := harness.LoadHCKey(key); err != nil {
				return err
			}
		}
		command, err := hookCommand(dir)
		if err != nil {
			return err
		}
		harness.SetHookCommand(command)
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		return serve(ctx, dir, server.Runner{
			Start: guardedStart(dir, command), Send: harness.HCSend, Write: harness.HCWrite, Key: harness.HCKey,
			Screen: harness.HCScreen, Messages: harness.HCMessages,
			Interrupt: harness.HCInterrupt, End: harness.HCEnd,
			Observe: harness.HCObserve, Session: harness.HCSession, Terminal: harness.HCTerminal,
		})
	}
	if os.Args[1] == "note" {
		return note(dir, os.Args[2:], os.Stdout)
	}
	if os.Args[1] == "lead" {
		return lead(dir, os.Args[2:], os.Stdin, os.Stdout)
	}
	if len(os.Args) == 3 && os.Args[1] == "guard" {
		return waitGuard(os.Args[2], os.Stdin, os.Stdout)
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
		}
	}
	return errors.New("usage: superiud [bridge|rpc|hook|guard|lead|note]")
}
