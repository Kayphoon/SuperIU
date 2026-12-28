package main

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/Kayphoon/SuperIU/internal/rpc"
)

// hook forwards one Claude Code hook event. It never prints and never fails,
// because its output could change what the session does.
func hook(dir string, in io.Reader) {
	var event struct {
		Session string `json:"session_id"`
		Name    string `json:"hook_event_name"`
		Kind    string `json:"notification_type"`
	}
	if json.NewDecoder(io.LimitReader(in, 8<<20)).Decode(&event) != nil || event.Session == "" {
		return
	}
	// Other notifications, such as "waiting for your input", are not a question.
	if event.Name == "Notification" && event.Kind != "permission_prompt" && event.Kind != "elicitation_dialog" {
		return
	}
	var out rpc.Response
	_ = post(dir, rpc.Request{Op: "hook", Event: event.Name, Session: event.Session}, &out, 3*time.Second)
}

// post sends one request to the local superiud.
func post(dir string, q rpc.Request, out *rpc.Response, limit time.Duration) error {
	conn, err := dial(dir)
	if err != nil {
		return err
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(limit))
	body, err := json.Marshal(q)
	if err != nil {
		return err
	}
	return exchange(conn, body, func(r *http.Response) error {
		return json.NewDecoder(io.LimitReader(r.Body, 96<<20)).Decode(out)
	})
}

// hookCommand is resolved once at startup. After an upgrade replaces the
// binary, the same path runs the new one.
func hookCommand(dir string) (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
	return "SUPERIU_HOME=" + quote(dir) + " " + quote(exe) + " hook", nil
}
