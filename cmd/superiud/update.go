package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"runtime"
	"time"

	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/release"
	"github.com/Kayphoon/SuperIU/internal/rpc"
	"github.com/Kayphoon/SuperIU/internal/selfupdate"
	"github.com/Kayphoon/SuperIU/internal/server"
)

// errRestart ends the daemon for the new binary to start. The unit restarts
// on failure, so the exit status must not be 0.
var errRestart = errors.New("restarting for an update")

const restartStatus = 75

// How long a new version has to stay up and answer before it is kept.
const trial = 30 * time.Second

func version() string {
	if release.Version == "" {
		return "dev"
	}
	return release.Version
}

// updater is nil unless this is a release build that systemd can restart.
func updater(dir string) (*selfupdate.Updater, error) {
	if !release.Valid(release.Version) || release.PublicKey == "" || os.Getenv("INVOCATION_ID") == "" {
		return nil, nil
	}
	key, err := release.ParsePublicKey(release.PublicKey)
	if err != nil {
		return nil, err
	}
	// Read now: after a replacement the running file has no name.
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	return &selfupdate.Updater{
		Releases: release.Repository + "/releases", Exe: exe, Dir: dir,
		Version: release.Version, Key: key, Platform: runtime.GOOS + "-" + runtime.GOARCH,
		StateVersion: projects.StateVersion,
	}, nil
}

func attach(daemon context.Context, up *selfupdate.Updater, app *server.Server, restart context.CancelCauseFunc) {
	up.Quiesce = app.Quiesce
	up.Restart = func() { restart(errRestart) }
	// A check goes on when its client hangs up, but not past the daemon.
	app.Update = func() (string, error) {
		out, err := up.Check(daemon, true)
		return out.Message, err
	}
}

// watchUpdates keeps the version that just started once it has answered, and
// then looks for releases unless SUPERIU_AUTO_UPDATE is 0.
func watchUpdates(ctx context.Context, dir string, up *selfupdate.Updater) {
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-time.After(trial):
			}
			var res rpc.Response
			if err := post(dir, rpc.Request{Op: "snapshot"}, &res, 10*time.Second); err != nil {
				log.Print("update: ", err)
				continue
			}
			if err := up.Proven(); err != nil {
				log.Print("update: ", err)
			}
			return
		}
	}()
	if os.Getenv("SUPERIU_AUTO_UPDATE") != "0" {
		up.Run(ctx)
	}
}

// update asks the running daemon to check for a release now.
func update(dir string, out io.Writer) error {
	var res rpc.Response
	// The check downloads the new version before it answers.
	if err := post(dir, rpc.Request{Op: "selfUpdate"}, &res, 11*time.Minute); err != nil {
		return err
	}
	if res.Error != "" {
		return errors.New(res.Error)
	}
	_, err := fmt.Fprintln(out, res.Text)
	return err
}
