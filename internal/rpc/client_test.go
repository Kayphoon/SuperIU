package rpc

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"sync/atomic"
	"testing"
)

// Use a real child on the same transport as ssh, without network access.
func TestBridgeProcess(t *testing.T) {
	mode := os.Getenv("SIU_BRIDGE_TEST_MODE")
	if mode == "" {
		return
	}
	in := bufio.NewReader(os.Stdin)
	for i := 1; ; i++ {
		req, err := http.ReadRequest(in)
		if err == io.EOF {
			os.Exit(0)
		}
		if err != nil || req.URL.Path != Endpoint || req.Method != http.MethodPost || req.Header.Get("Content-Type") != "application/json" {
			os.Exit(2)
		}
		var q Request
		if json.NewDecoder(req.Body).Decode(&q) != nil {
			os.Exit(3)
		}
		req.Body.Close()
		if mode == "drop" {
			os.Exit(4)
		}
		body, _ := json.Marshal(Response{Text: q.Text, Revision: fmt.Sprint(i), Error: q.Name, ID: q.RequestID, Kind: fmt.Sprint(q.Retry), Cursor: q.Cursor})
		fmt.Fprintf(os.Stdout, "HTTP/1.1 200 OK\r\nContent-Length: %d\r\n\r\n%s", len(body), body)
	}
}

func fixture(t *testing.T, failFirst bool) (*Client, *atomic.Int32) {
	t.Helper()
	var attempts atomic.Int32
	c := newClient(func() *exec.Cmd {
		mode := "ok"
		if attempts.Add(1) == 1 && failFirst {
			mode = "drop"
		}
		cmd := exec.Command(os.Args[0], "-test.run=^TestBridgeProcess$")
		cmd.Env = append(os.Environ(), "SIU_BRIDGE_TEST_MODE="+mode)
		return cmd
	})
	t.Cleanup(c.Close)
	return c, &attempts
}

func TestFramingAndReuse(t *testing.T) {
	c, attempts := fixture(t, false)
	for i := 1; i <= 3; i++ {
		q := Request{Op: "send", Text: "逐字传输\n引号 ' / $(uname) \"", Name: "业务冲突"}
		r, err := c.Call(q)
		if err != nil || r.Revision != fmt.Sprint(i) || r.Text != q.Text || r.Error != q.Name || attempts.Load() != 1 {
			t.Fatalf("unexpected response %+v, %v", r, err)
		}
	}
}

func TestInterruptedOperation(t *testing.T) {
	for _, op := range []string{"snapshot", "start", "send", "key", "updateFeature"} {
		t.Run(op, func(t *testing.T) {
			c, attempts := fixture(t, true)
			out, err := c.Call(Request{Op: op})
			if err != nil || attempts.Load() != 2 {
				t.Fatal("did not recover", err)
			}
			// A write is only sent again in a way that superiud recognises.
			if write := op != "snapshot"; (out.Kind == "true") != write || (out.ID != "") != write {
				t.Fatalf("%+v", out)
			}
			if _, err := c.Call(Request{Op: op, Name: "result unknown"}); err != ErrUnknown {
				t.Fatal("an unknown result was taken for an answer", err)
			}
		})
	}
}
