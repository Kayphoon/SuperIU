package webui

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/egoist/mygo"
)

// ServerHandle is a running loopback HTTP/SSE bridge.
type ServerHandle struct {
	Listener net.Listener
	Server   *http.Server
	URL      string
}

// Serve starts the loopback HTTP bridge on listenAddr (for example
// "127.0.0.1:0" or "127.0.0.1:4189") and returns its actual URL. It is used
// both by --serve (headless browser/screenshot mode) and by the Mygo window.
func Serve(bridge Bridge, listenAddr string) (*ServerHandle, error) {
	return ServeWithAllowedOrigin(bridge, listenAddr, "")
}

// ServeWithAllowedOrigin is Serve with one optional explicit cross-origin
// frontend URL (--allow-origin).
func ServeWithAllowedOrigin(bridge Bridge, listenAddr, allowedOrigin string) (*ServerHandle, error) {
	if bridge == nil {
		return nil, errors.New("webui: nil bridge")
	}
	if strings.TrimSpace(listenAddr) == "" {
		listenAddr = "127.0.0.1:0"
	}
	ln, err := net.Listen("tcp", listenAddr)
	if err != nil {
		return nil, err
	}
	srv := &http.Server{
		Handler:           NewHTTPServerWithAllowedOrigin(bridge, allowedOrigin),
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		_ = srv.Serve(ln)
	}()
	return &ServerHandle{Listener: ln, Server: srv, URL: "http://" + displayAddr(ln.Addr()) + "/"}, nil
}

func displayAddr(addr net.Addr) string {
	host, port, err := net.SplitHostPort(addr.String())
	if err != nil {
		return addr.String()
	}
	if host == "" || host == "::" || host == "0.0.0.0" || host == "[::]" {
		host = "127.0.0.1"
	}
	return net.JoinHostPort(host, port)
}

func (h *ServerHandle) Close() error {
	if h == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	err := h.Server.Shutdown(ctx)
	_ = h.Listener.Close()
	return err
}

// WindowConfig configures the desktop window mode.
type WindowConfig struct {
	Title  string
	Width  int
	Height int
	// URL optionally points the window at an external dev server instead of
	// the embedded dist/ page. The loopback API server still starts.
	URL           string
	Bridge        Bridge
	ListenAddr    string
	AllowedOrigin string
}

// RunWindow starts the loopback HTTP server, opens one Mygo WebView window
// and blocks until the window is closed. The page served from dist/ gets
// /bridge.js injected by HTTPServer; for an external --url the API base is
// passed as ?api=<loopback> and bridge.js is also injected after load.
func RunWindow(cfg WindowConfig) error {
	if cfg.Bridge == nil {
		return errors.New("webui: nil bridge")
	}
	if cfg.Title == "" {
		cfg.Title = "SuperIU"
	}
	if cfg.Width <= 0 {
		cfg.Width = 1440
	}
	if cfg.Height <= 0 {
		cfg.Height = 900
	}
	handle, err := ServeWithAllowedOrigin(cfg.Bridge, cfg.ListenAddr, cfg.AllowedOrigin)
	if err != nil {
		return err
	}
	defer handle.Close()

	base := strings.TrimSuffix(handle.URL, "/")
	pageURL := base + "/"
	external := strings.TrimSpace(cfg.URL) != ""
	if external {
		pageURL = withAPIParam(cfg.URL, base)
	}

	mygo.App.SetName(cfg.Title)
	mygo.App.WhenReady(func() {
		win := mygo.NewWindow(mygo.WindowOptions{
			Title:     cfg.Title,
			Width:     cfg.Width,
			Height:    cfg.Height,
			MinWidth:  960,
			MinHeight: 640,
			URL:       pageURL,
		})
		if external {
			win.Page().OnDidFinishLoad(func() {
				script := fmt.Sprintf(
					`(function(){window.__SUPERIU_API_BASE__=%q;if(!window.superiu){var s=document.createElement('script');s.src=%q+'/bridge.js';document.head.appendChild(s);}})();`,
					base, base,
				)
				ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
				defer cancel()
				_, _ = win.Page().EvalContext(ctx, script)
			})
		}
		// Mygo quits the application automatically when the last window
		// closes; RunWindow's deferred handle.Close then stops the HTTP server.
		win.OnClosed(func() {})
	})
	return mygo.App.Run()
}

// withAPIParam adds ?api=<base> to an external dev URL so the fallback client
// in web/src/main.tsx knows where the loopback bridge is. Existing query
// parameters and fragments are preserved.
func withAPIParam(raw, base string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	q := u.Query()
	if q.Get("api") == "" && q.Get("superiuApi") == "" {
		q.Set("api", base)
	}
	u.RawQuery = q.Encode()
	return u.String()
}
