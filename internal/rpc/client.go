package rpc

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// The desktop has no local fallback. Only SSH authenticates the endpoint. No
// credential, bound TCP port, project directory or command is supplied by UI data.
type Client struct {
	http   *http.Client
	cursor atomic.Value // the newest cursor seen, for Retry
}

func NewClient() *Client {
	return newClient(func() *exec.Cmd {
		return exec.Command("/usr/bin/ssh", "-T", "-o", "BatchMode=yes", "-o", "StrictHostKeyChecking=yes",
			"-o", "ClearAllForwardings=yes", "-o", "ForwardAgent=no", "-o", "ForwardX11=no",
			"-o", "ConnectTimeout=6", "-o", "ServerAliveInterval=10", "-o", "ServerAliveCountMax=2",
			"dev", `exec "$HOME/.local/bin/superiud" bridge`)
	})
}

func newClient(start func() *exec.Cmd) *Client {
	t := &http.Transport{MaxConnsPerHost: 4, MaxIdleConnsPerHost: 2, IdleConnTimeout: 90 * time.Second,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			return connect(start())
		},
	}
	return &Client{http: &http.Client{Transport: t, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

func (c *Client) Close() { c.http.CloseIdleConnections() }

type stream struct {
	net.Conn
	cmd  *exec.Cmd
	once sync.Once
}

func (s *stream) Close() error {
	var err error
	s.once.Do(func() {
		err = s.Conn.Close()
		_ = s.cmd.Process.Kill()
	})
	return err
}

// A socketpair lets the HTTP transport manage timeouts and reuse the SSH
// connection. Closing a stream only tears down this bridge, never the daemon.
func connect(cmd *exec.Cmd) (net.Conn, error) {
	syscall.ForkLock.RLock()
	pair, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
	if err == nil {
		syscall.CloseOnExec(pair[0])
		syscall.CloseOnExec(pair[1])
	}
	syscall.ForkLock.RUnlock()
	if err != nil {
		return nil, err
	}
	local := os.NewFile(uintptr(pair[0]), "superiu-client")
	peer := os.NewFile(uintptr(pair[1]), "superiu-ssh")
	defer local.Close()
	defer peer.Close()
	conn, err := net.FileConn(local)
	if err != nil {
		return nil, err
	}
	cmd.Stdin, cmd.Stdout = peer, peer
	if err := cmd.Start(); err != nil {
		conn.Close()
		return nil, err
	}
	go cmd.Wait()
	return &stream{Conn: conn, cmd: cmd}, nil
}

func (c *Client) Call(q Request) (Response, error) {
	timeout := 30 * time.Second
	switch q.Op {
	case "start", "switchLead", "revive":
		timeout = 100 * time.Second
	case "send":
		// hc waits up to 60 s for an unfinished draft in the terminal.
		timeout = 80 * time.Second
	case "answer", "hold":
		timeout = 60 * time.Second
	case "watch":
		timeout = 40 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	read := q.Reads()
	if !read && q.RequestID == "" {
		q.RequestID = rand.Text()
	}
	resp, err := c.send(ctx, q)
	if err != nil && ctx.Err() == nil {
		// A write carries its RequestID, so superiud answers with what it did
		// the first time, or carries it out if it never arrived.
		if !read {
			q.Retry = true
			q.Cursor, _ = c.cursor.Load().(string)
			select {
			case <-time.After(time.Second):
			case <-ctx.Done():
			}
		}
		resp, err = c.send(ctx, q)
	}
	if err == nil && resp.Error == "result unknown" {
		return Response{}, ErrUnknown
	}
	if err != nil {
		if !read {
			return Response{}, ErrUnknown
		}
		return Response{}, errors.New("无法读取 dev 的数据，请检查 SSH 连接和 SuperIU 服务后重试。")
	}
	if resp.Cursor != "" {
		c.cursor.Store(resp.Cursor)
	}
	return resp, nil
}

// ErrUnknown means that a write may or may not have been carried out.
var ErrUnknown = errors.New("连接断了，dev 没有确认结果。请先看看有没有做成，再决定要不要重试。")

func (c *Client) send(ctx context.Context, q Request) (Response, error) {
	body, err := json.Marshal(q)
	if err != nil {
		return Response{}, err
	}
	return c.call(ctx, body)
}

func (c *Client) call(ctx context.Context, body []byte) (Response, error) {
	// Do not provide GetBody or an idempotency key, so that only Call decides
	// about sending a request again.
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://superiu.internal"+Endpoint, io.NopCloser(bytes.NewReader(body)))
	if err != nil {
		return Response{}, err
	}
	req.ContentLength = int64(len(body))
	req.Header.Set("Content-Type", "application/json")
	r, err := c.http.Do(req)
	if err != nil {
		return Response{}, err
	}
	defer r.Body.Close()
	if r.StatusCode != http.StatusOK {
		return Response{}, errors.New("dev response rejected")
	}
	const max = 96 << 20
	b, err := io.ReadAll(io.LimitReader(r.Body, max+1))
	if err != nil || len(b) > max {
		return Response{}, errors.New("incomplete or oversized response")
	}
	var out *Response
	if err = json.Unmarshal(b, &out); err != nil || out == nil {
		return Response{}, errors.New("invalid server response")
	}
	return *out, nil
}
