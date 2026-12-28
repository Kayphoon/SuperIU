package harness

import (
	"encoding/json"
	"strings"
)

type object map[string]any

func decode(data []byte) (object, error) {
	var o object
	err := json.Unmarshal(data, &o)
	return o, err
}
func (o object) str(keys ...string) string {
	for _, key := range keys {
		if s, _ := o[key].(string); s != "" {
			return s
		}
	}
	return ""
}
func (o object) obj(key string) object { v, _ := o[key].(map[string]any); return v }
func (o object) list(key string) []any { v, _ := o[key].([]any); return v }

func toolText(o object) string {
	values := []string{o.str("name", "toolName")}
	for _, key := range []string{"arguments", "input", "output", "result"} {
		if v := o[key]; v != nil {
			if s, ok := v.(string); ok {
				values = append(values, s)
			} else {
				b, _ := json.Marshal(v)
				values = append(values, string(b))
			}
		}
	}
	return strings.TrimSpace(strings.Join(values, " "))
}

// Decode documented content parts only. In particular, never display encrypted
// reasoning, images, signatures or arbitrary metadata as conversation text.
func render(msg object) []Message {
	var out []Message
	emit := func(role, text string) {
		if role != "" && strings.TrimSpace(text) != "" {
			out = append(out, Message{Role: role, Text: text})
		}
	}
	var visit func(object, string)
	visit = func(o object, role string) {
		switch o.str("role") {
		case "user", "assistant", "thinking", "tool":
			role = o.str("role")
		case "model":
			role = "assistant"
		case "toolResult", "tool_result", "function":
			role = "tool"
		case "":
		default:
			return
		}
		switch o.str("type") {
		case "USER_INPUT", "user_input", "user":
			role = "user"
		case "PLANNER_RESPONSE", "assistant", "model":
			role = "assistant"
		case "thinking", "reasoning", "summary_text", "reasoning_text":
			role = "thinking"
		case "tool_use", "toolCall", "function_call", "custom_tool_call", "function_call_output", "custom_tool_call_output", "tool_result", "tool", "TOOL_CALL", "TOOL_RESULT":
			role = "tool"
			emit(role, toolText(o))
		case "image", "image_url", "redacted_thinking":
			return
		}
		if o["thought"] == true {
			role = "thinking"
		}
		if s := o.str("thinking"); s != "" {
			emit("thinking", s)
		}
		emit(role, o.str("text", "content", "message", "response"))
		for _, key := range []string{"summary", "content", "parts", "toolCalls"} {
			for _, v := range o.list(key) {
				if child, ok := v.(map[string]any); ok {
					if key == "toolCalls" {
						emit("tool", toolText(child))
					} else {
						visit(child, role)
					}
				}
			}
		}
		for _, key := range []string{"functionCall", "functionResponse"} {
			if child := o.obj(key); child != nil {
				emit("tool", toolText(child))
			}
		}
	}
	visit(msg, "")
	return out
}
