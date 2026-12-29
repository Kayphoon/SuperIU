package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
	"github.com/Kayphoon/SuperIU/internal/selfupdate"
	"github.com/Kayphoon/SuperIU/internal/server"
)

func home() (string, error) {
	if dir := os.Getenv("SUPERIU_HOME"); dir != "" {
		return filepath.Abs(dir)
	}
	dir, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, ".local", "share", "superiu-next"), nil
}

func socket(dir string) *net.UnixAddr {
	return &net.UnixAddr{Name: filepath.Join(dir, "control.sock"), Net: "unix"}
}

func privateDir(dir string) error {
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid()) || info.Mode().Perm() != 0700 {
		return errors.New("SUPERIU_HOME must be a private 0700 directory owned by this user")
	}
	return nil
}

// serve runs the daemon until ctx ends, or an update asks for a restart. up is
// nil for a build that does not replace itself.
func serve(ctx context.Context, dir string, runner server.Runner, up ...*selfupdate.Updater) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	if err := privateDir(dir); err != nil {
		return err
	}
	// Lock the directory, not the replaceable socket. Keep it locked until
	// all handlers have finished, even after the listener stops accepting.
	lock, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return fmt.Errorf("lock superiud directory: %w", err)
	}
	store, err := projects.Open(filepath.Join(dir, "projects.json"))
	if err != nil {
		return err
	}
	if err := store.EnsureHome(); err != nil {
		return err
	}
	ln, err := listen(socket(dir))
	if err != nil {
		return err
	}
	defer ln.Close()
	app := server.New(store, runner)
	app.Dir = dir
	if app.Command, err = os.Executable(); err != nil {
		return err
	}
	ctx, restart := context.WithCancelCause(ctx)
	defer restart(nil)
	var updating *selfupdate.Updater
	if len(up) > 0 {
		updating = up[0]
	}
	if updating != nil {
		attach(ctx, updating, app, restart)
	}
	// The sweep ends before Shutdown, which would wait for open watches.
	sweep, stop := context.WithCancel(ctx)
	swept := make(chan struct{})
	go func() { app.Run(sweep); close(swept) }()
	defer func() { stop(); <-swept; app.Wait() }()
	srv := &http.Server{
		Handler:           app,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       time.Minute,
		IdleTimeout:       2 * time.Minute,
	}
	done := make(chan error, 1)
	go func() { done <- srv.Serve(ln) }()
	if updating != nil {
		go watchUpdates(ctx, dir, updating)
	}
	select {
	case <-ctx.Done():
		err := srv.Shutdown(context.Background())
		if errors.Is(context.Cause(ctx), errRestart) {
			return errors.Join(errRestart, err)
		}
		if updating != nil {
			err = errors.Join(err, updating.Stopped())
		}
		return err
	case err := <-done:
		stop()
		srv.Shutdown(context.Background())
		return err
	}
}

func listen(addr *net.UnixAddr) (*net.UnixListener, error) {
	info, err := os.Lstat(addr.Name)
	if err == nil {
		if info.Mode()&os.ModeSocket == 0 || info.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid()) {
			return nil, errors.New("refusing to replace control.sock")
		}
		conn, err := net.DialTimeout("unix", addr.Name, time.Second)
		if err == nil {
			conn.Close()
			return nil, errors.New("control socket already in use")
		}
		if !errors.Is(err, syscall.ECONNREFUSED) {
			return nil, err
		}
		if err := os.Remove(addr.Name); err != nil {
			return nil, err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	ln, err := net.ListenUnix("unix", addr)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(addr.Name, 0600); err != nil {
		ln.Close()
		return nil, err
	}
	return ln, nil
}

func dial(dir string) (*net.UnixConn, error) {
	if err := privateDir(dir); err != nil {
		return nil, err
	}
	return net.DialUnix("unix", nil, socket(dir))
}

func bridge(dir string, in io.Reader, out io.Writer) error {
	conn, err := dial(dir)
	if err != nil {
		return err
	}
	defer conn.Close()
	// Preserve the HTTP stream across requests. SSH EOF only closes the
	// request direction so an outstanding response can still drain.
	go func() {
		if _, err := io.Copy(conn, in); err != nil {
			conn.Close()
			return
		}
		conn.CloseWrite()
	}()
	_, err = io.Copy(out, conn)
	return err
}

func request(dir string, in io.Reader, out io.Writer) error {
	body, err := io.ReadAll(io.LimitReader(in, (8<<20)+1))
	if err != nil {
		return err
	}
	if len(body) > 8<<20 || !json.Valid(body) {
		return errors.New("expected one JSON request up to 8 MiB")
	}
	conn, err := dial(dir)
	if err != nil {
		return err
	}
	defer conn.Close()
	return exchange(conn, body, func(r *http.Response) error {
		_, err := io.Copy(out, r.Body)
		return err
	})
}

func exchange(conn io.ReadWriter, body []byte, read func(*http.Response) error) error {
	req, err := http.NewRequest(http.MethodPost, "http://localhost"+rpc.Endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Close = true
	if err := req.Write(conn); err != nil {
		return err
	}
	resp, err := http.ReadResponse(bufio.NewReader(conn), req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return errors.New(resp.Status)
	}
	return read(resp)
}
