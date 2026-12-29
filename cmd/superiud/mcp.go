package main

import (
	"bufio"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/Kayphoon/SuperIU/internal/rpc"
)

type jsonRPCReq struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type jsonRPCResp struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *jsonRPCError   `json:"error,omitempty"`
}

type jsonRPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type mcpTool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

func mcpToken() string {
	if t := os.Getenv("SUPERIU_ACP_TOKEN"); t != "" {
		return t
	}
	return os.Getenv("HC_TERMINAL_ID")
}

func mcpCmd(dir string, in io.Reader, out io.Writer) error {
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 0, 64*1024), 8<<20)
	enc := json.NewEncoder(out)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var req jsonRPCReq
		if err := json.Unmarshal([]byte(line), &req); err != nil {
			_ = enc.Encode(jsonRPCResp{
				JSONRPC: "2.0",
				ID:      json.RawMessage("null"),
				Error:   &jsonRPCError{Code: -32700, Message: "parse error"},
			})
			continue
		}
		isNotification := len(req.ID) == 0 || string(req.ID) == "null"
		if isNotification {
			continue
		}
		resp := handleMCPRequest(dir, req)
		resp.JSONRPC = "2.0"
		resp.ID = req.ID
		if err := enc.Encode(resp); err != nil {
			return err
		}
	}
	return scanner.Err()
}

func handleMCPRequest(dir string, req jsonRPCReq) jsonRPCResp {
	switch req.Method {
	case "initialize":
		proto := "2024-11-05"
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		if len(req.Params) > 0 && json.Unmarshal(req.Params, &p) == nil && p.ProtocolVersion != "" {
			proto = p.ProtocolVersion
		}
		return jsonRPCResp{
			Result: map[string]any{
				"protocolVersion": proto,
				"capabilities": map[string]any{
					"tools": map[string]any{},
				},
				"serverInfo": map[string]any{
					"name":    "superiu-memory",
					"version": "1.0.0",
				},
			},
		}
	case "ping":
		return jsonRPCResp{Result: map[string]any{}}
	case "tools/list":
		return handleMCPToolsList(dir)
	case "tools/call":
		return handleMCPToolsCall(dir, req.Params)
	default:
		return jsonRPCResp{Error: &jsonRPCError{Code: -32601, Message: "method not found: " + req.Method}}
	}
}

func handleMCPToolsList(dir string) jsonRPCResp {
	token := mcpToken()
	if token == "" {
		return jsonRPCResp{Error: &jsonRPCError{Code: -32000, Message: "missing HC_TERMINAL_ID or SUPERIU_ACP_TOKEN"}}
	}
	var res rpc.Response
	if err := post(dir, rpc.Request{Op: "mcpInfo", Terminal: token}, &res, 10*time.Second); err != nil {
		return jsonRPCResp{Error: &jsonRPCError{Code: -32000, Message: err.Error()}}
	}
	if res.Error != "" {
		return jsonRPCResp{Error: &jsonRPCError{Code: -32000, Message: res.Error}}
	}
	tools := []mcpTool{
		{
			Name:        "memory_read",
			Description: "Read project memory: user handwritten lines (read-only), agent-recorded notes (editable), and digested lines (editable).",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
		},
	}
	if res.CanWrite {
		tools = append(tools,
			mcpTool{
				Name:        "memory_add",
				Description: "Add a new line to project memory.",
				InputSchema: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"text": map[string]any{"type": "string", "description": "One-line memory note to add (up to 2000 bytes)."},
					},
					"required": []string{"text"},
				},
			},
			mcpTool{
				Name:        "memory_edit",
				Description: "Edit an existing agent-recorded or digested memory line. Handwritten user lines cannot be edited.",
				InputSchema: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"old": map[string]any{"type": "string", "description": "Existing memory line to replace."},
						"new": map[string]any{"type": "string", "description": "New memory line text."},
					},
					"required": []string{"old", "new"},
				},
			},
		)
	}
	return jsonRPCResp{Result: map[string]any{"tools": tools}}
}

func mcpToolResult(text string, isErr bool) jsonRPCResp {
	res := map[string]any{
		"content": []map[string]any{
			{"type": "text", "text": text},
		},
	}
	if isErr {
		res["isError"] = true
	}
	return jsonRPCResp{Result: res}
}

func handleMCPToolsCall(dir string, raw json.RawMessage) jsonRPCResp {
	var p struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return jsonRPCResp{Error: &jsonRPCError{Code: -32602, Message: "invalid params"}}
	}
	token := mcpToken()
	if token == "" {
		return mcpToolResult("missing HC_TERMINAL_ID or SUPERIU_ACP_TOKEN", true)
	}
	switch p.Name {
	case "memory_read":
		var res rpc.Response
		if err := post(dir, rpc.Request{Op: "mcpRead", Terminal: token}, &res, 10*time.Second); err != nil {
			return mcpToolResult(err.Error(), true)
		}
		if res.Error != "" {
			return mcpToolResult(res.Error, true)
		}
		return mcpToolResult(formatMCPMemory(res.Handwritten, res.MemoryNotes, res.DigestLines), false)
	case "memory_add":
		var args struct {
			Text string `json:"text"`
		}
		if err := json.Unmarshal(p.Arguments, &args); err != nil {
			return mcpToolResult("invalid arguments", true)
		}
		var res rpc.Response
		q := rpc.Request{Op: "mcpAdd", Terminal: token, RequestID: rand.Text(), Text: args.Text}
		if err := post(dir, q, &res, 10*time.Second); err != nil {
			return mcpToolResult(err.Error(), true)
		}
		if res.Error != "" {
			return mcpToolResult(res.Error, true)
		}
		return mcpToolResult("Added to memory.", false)
	case "memory_edit":
		var args struct {
			Old string `json:"old"`
			New string `json:"new"`
		}
		if err := json.Unmarshal(p.Arguments, &args); err != nil {
			return mcpToolResult("invalid arguments", true)
		}
		var res rpc.Response
		q := rpc.Request{Op: "mcpEdit", Terminal: token, RequestID: rand.Text(), Old: args.Old, Text: args.New}
		if err := post(dir, q, &res, 10*time.Second); err != nil {
			return mcpToolResult(err.Error(), true)
		}
		if res.Error != "" {
			return mcpToolResult(res.Error, true)
		}
		return mcpToolResult("Updated memory.", false)
	default:
		return mcpToolResult("unknown tool: "+p.Name, true)
	}
}

func formatMCPMemory(handwritten, notes, digest []string) string {
	var b strings.Builder
	writeSection := func(title string, lines []string) {
		fmt.Fprintf(&b, "## %s\n", title)
		if len(lines) == 0 {
			b.WriteString("(无)\n")
			return
		}
		for _, l := range lines {
			fmt.Fprintf(&b, "- %s\n", l)
		}
	}
	writeSection("用户手写（只读）", handwritten)
	b.WriteByte('\n')
	writeSection("agent 记的行（可改）", notes)
	b.WriteByte('\n')
	writeSection("整理出的行（可改）", digest)
	return strings.TrimRight(b.String(), "\n")
}
