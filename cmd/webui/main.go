// Command webui runs the SuperIU Mygo WebUI desktop shell or a headless
// loopback HTTP/SSE bridge (--serve).
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Kayphoon/SuperIU/internal/webui"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	var (
		useMock     = flag.Bool("mock", false, "force the in-memory MockBridge")
		serveAddr   = flag.String("serve", "", "serve HTTP only on host:port (no desktop window)")
		addr        = flag.String("addr", "", "superiud RPC address (host:port, unix socket path, or http://...; empty uses the SSH dev bridge)")
		httpPort    = flag.Int("port", 0, "HTTP listen port for window mode (0 picks a free port)")
		external    = flag.String("url", "", "external frontend dev URL for the window (loopback API still starts)")
		allowOrigin = flag.String("allow-origin", "", "additional allowed CORS Origin URL (default: only loopback same-origin)")
		title       = flag.String("title", "SuperIU", "window title")
		width       = flag.Int("width", 1440, "window width")
		height      = flag.Int("height", 900, "window height")
	)
	flag.Parse()

	bridge, closeBridge := selectBridge(*useMock, *addr)
	defer closeBridge()

	if *serveAddr != "" {
		listen := normalizeServeAddr(*serveAddr, *httpPort)
		handle, err := webui.ServeWithAllowedOrigin(bridge, listen, *allowOrigin)
		if err != nil {
			return err
		}
		log.Printf("SuperIU WebUI bridge listening on %s", handle.URL)
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		<-ctx.Done()
		return handle.Close()
	}

	listen := "127.0.0.1:" + strconv.Itoa(*httpPort)
	return webui.RunWindow(webui.WindowConfig{
		Title:         *title,
		Width:         *width,
		Height:        *height,
		URL:           *external,
		Bridge:        bridge,
		ListenAddr:    listen,
		AllowedOrigin: *allowOrigin,
	})
}

func selectBridge(forceMock bool, addr string) (webui.Bridge, func()) {
	if forceMock {
		log.Printf("SuperIU WebUI: using MockBridge (--mock)")
		return webui.NewMockBridge(), func() {}
	}
	rb, err := webui.NewRPCBridge(addr)
	if err != nil {
		label := "Mock 演示模式（RPC 初始化失败：" + err.Error() + "）"
		log.Printf("SuperIU WebUI: %s", label)
		return webui.NewMockBridgeWithLabel(label), func() {}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	_, pingErr := rb.GetBootstrap(ctx)
	cancel()
	if pingErr != nil {
		rb.Close()
		label := "Mock 演示模式（无法连接 superiud：" + pingErr.Error() + "）"
		log.Printf("SuperIU WebUI: %s", label)
		return webui.NewMockBridgeWithLabel(label), func() {}
	}
	log.Printf("SuperIU WebUI: connected to superiud")
	return rb, rb.Close
}

// normalizeServeAddr handles both "--serve 127.0.0.1:4189" and
// "--serve 127.0.0.1 --port 4189", and lets --port fill a zero/missing port.
func normalizeServeAddr(serve string, port int) string {
	host, p, err := net.SplitHostPort(serve)
	if err != nil {
		host = strings.TrimSpace(serve)
		p = ""
	}
	if p == "" || p == "0" {
		if port > 0 {
			p = strconv.Itoa(port)
		} else if p == "" {
			p = "0"
		}
	}
	if host == "" {
		host = "127.0.0.1"
	}
	addr := net.JoinHostPort(host, p)
	if strings.Contains(addr, "[[") || strings.Contains(addr, "]]") {
		// Avoid malformed brackets if someone passed an already-bracketed IPv6.
		addr = fmt.Sprintf("%s:%s", host, p)
	}
	return addr
}
