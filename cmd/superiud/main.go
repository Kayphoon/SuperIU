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
			Start: harness.HCStart, Send: harness.HCSend, Key: harness.HCKey,
			Screen: harness.HCScreen, Messages: harness.HCMessages,
			Observe: harness.HCObserve, Session: harness.HCSession,
		})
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
		}
	}
	return errors.New("usage: superiud [bridge|rpc|hook]")
}
