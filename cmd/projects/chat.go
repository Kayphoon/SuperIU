package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var agentNames = map[string]string{"claude": "Claude Code", "agy": "agy", "codex": "Codex", "pi": "Pi"}

// Include the complete identity even if two projects happen to reuse an ID.
type target struct {
	project, thread string
}

type session struct {
	w                 *workspace
	agent             *ui.Signal[string]
	draft, problem    *ui.Signal[string]
	terminal, sending *ui.Signal[bool]
	refresh           *ui.Signal[int]
}

func (w *workspace) start(p projects.Project, f projects.Feature, agent string) {
	w.change("启动 "+agentNames[agent], rpc.Request{Op: "start", Project: p.ID, Feature: f.ID, Agent: agent}, route{page: conversation, feature: f.ID})
}

func contextText(p projects.Project, f *projects.Feature) string {
	var parts []string
	add := func(title, body string) {
		if strings.TrimSpace(body) != "" {
			parts = append(parts, title+"\n"+body)
		}
	}
	if f != nil {
		add("需求标题", f.Title)
		add("需求说明", f.Notes)
	}
	add("项目指令", p.Instructions)
	add("项目记忆", p.Memory)
	return strings.Join(parts, "\n\n")
}

func (w *workspace) session(key target) *session {
	if ch := w.sessions[key]; ch != nil {
		return ch
	}
	ch := &session{w: w, agent: ui.NewSignal(agents[0]), draft: ui.NewSignal(""), problem: ui.NewSignal(""), terminal: ui.NewSignal(false), sending: ui.NewSignal(false), refresh: ui.NewSignal(0)}
	w.sessions[key] = ch
	return ch
}

func (w *workspace) chat(p projects.Project, f *projects.Feature, t projects.Thread) {
	key := target{p.ID, t.ID}
	ch := w.session(key)
	if f != nil {
		ui.Row().Style(s.Gap(8)).Children(func() {
			ui.Button("看板").OnClick(func() { w.show(route{page: board, feature: f.ID}) })
			ui.Text(f.Title).Style(label, flex, s.NoWrap(true))
			ui.Button("设为主对话").Disabled(w.locked).OnClick(func() { w.selectPrimary(p, t) })
			ui.Button("需求与线程").OnClick(func() { w.show(route{page: details, feature: f.ID}) })
		})
	}
	ui.Row().Style(s.Gap(8)).Children(func() {
		ui.Text(fmt.Sprintf("%s  ·  %.6s", agentNames[t.Agent], t.ID)).Style(label)
		ui.Text(func() string { return stateText(w.status(t.ID)) }).Style(muted, flex, s.NoWrap(true))
		ui.Button("对话").Disabled(func() bool { return !ch.terminal.Get() }).OnClick(func() { ch.terminal.Set(false) })
		ui.Button("终端").Disabled(ch.terminal).OnClick(func() { ch.terminal.Set(true) })
		ui.Button("刷新").OnClick(ch.reload)
	})
	ui.DynamicOn(ch.terminal.Get, func(terminal bool) {
		ch.output(w.ctx, key, t.Agent, terminal)
		if terminal {
			ui.Row().Style(s.Gap(6), s.Wrap(true)).Children(func() {
				for _, k := range []struct{ text, key string }{{"回车", "enter"}, {"退出键", "escape"}, {"↑", "up"}, {"↓", "down"}, {"中断 Ctrl+C", "ctrl+c"}} {
					ui.Button(k.text).Disabled(ch.sending).OnClick(func() { ch.write(key, k.key) })
				}
			})
		}
	})
	ui.Show(func() bool { return ch.problem.Get() != "" }, func() {
		ui.Text(ch.problem).Selectable().Style(s.TextColor(s.Palette.Danger))
	})
	send := func() { ch.write(key, "") }
	ch.composer(p, f, ch.sending.Get, send, true)
}

func (ch *session) composer(p projects.Project, f *projects.Feature, locked func() bool, send func(), running bool) {
	hint := "输入消息，检查后发送"
	if !running {
		hint = "点击「发送」启动并发送一次草稿"
	}
	input := ui.TextArea(ch.draft).Placeholder(hint).ReadOnly(locked)
	if running {
		input.OnSubmit(send)
	}
	input.Label("消息草稿").Style(s.Height(92))
	caption := "插入项目上下文"
	if f != nil {
		caption = "插入需求与项目上下文"
	}
	ui.Row().Style(s.Gap(8)).Children(func() {
		ui.Button(caption).Disabled(locked).OnClick(func() {
			text := contextText(p, f)
			if text == "" {
				return
			}
			if before := ch.draft.Peek(); before != "" {
				text = before + "\n\n" + text
			}
			ch.draft.Set(text)
		})
		ui.Spacer()
		ui.PrimaryButton("发送").Disabled(func() bool {
			return locked() || strings.TrimSpace(ch.draft.Get()) == ""
		}).OnClick(send)
	})
}

func (ch *session) reload() { ch.refresh.Set(ch.refresh.Peek() + 1) }

func (ch *session) write(k target, key string) {
	text := ch.draft.Peek()
	if ch.sending.Peek() || (key == "" && strings.TrimSpace(text) == "") {
		return
	}
	ch.problem.Set("")
	ch.sending.Set(true)
	q := rpc.Request{Op: "send", Project: k.project, Thread: k.thread, Text: text}
	if key != "" {
		q.Op, q.Key, q.Text = "key", key, ""
	}
	ch.w.call(q, func(_ rpc.Response, err error) {
		ch.sending.Set(false)
		if err != nil {
			ch.problem.Set("发送失败，请先检查终端，再决定是否重试。" + explain(err))
		} else if key == "" && ch.draft.Peek() == text {
			ch.draft.Set("")
		}
		ch.reload()
	})
}

type outputRow struct {
	index      int
	role, text string
}

func outputRows(res rpc.Response, terminal bool) []outputRow {
	var rows []outputRow
	appendText := func(role, text string) {
		text = strings.ToValidUTF8(text, "�")
		// Bound each layout even for a single enormous tool response.
		for len(text) > 0 {
			n := min(len(text), 4096)
			if n < len(text) {
				if i := strings.LastIndexByte(text[:n], '\n'); i >= 0 {
					n = i + 1
				} else {
					for n > 0 && text[n]&0xc0 == 0x80 {
						n--
					}
				}
			}
			rows = append(rows, outputRow{len(rows), role, text[:n]})
			role, text = "", text[n:]
		}
	}
	if terminal {
		appendText("", res.Text)
	} else {
		for _, m := range res.Messages {
			appendText(m.Role, m.Text)
		}
	}
	return rows
}

// A mounted output owns one read at a time. Disposing a tab retires both its
// timer and any in-flight result, even if that same thread is opened again.
func (ch *session) output(c *ui.Context, k target, agent string, terminal bool) {
	rows := ui.NewSignalFunc[[]outputRow](nil, nil)
	status := ui.NewSignal("正在读取…")
	alive, reading, queued := true, false, false
	var cancel func()
	var refresh func()
	refresh = func() {
		if reading {
			queued = true
			return
		}
		if cancel != nil {
			cancel()
		}
		reading = true
		q := rpc.Request{Op: "messages", Project: k.project, Thread: k.thread}
		if terminal {
			q.Op = "screen"
		}
		show := func(res rpc.Response, err error) {
			if !alive {
				return
			}
			reading = false
			if err != nil {
				status.Set("读取失败。" + explain(err))
				if !ch.w.stale && res.Error == "" {
					cancel = c.After(8*time.Second, refresh)
				}
			} else {
				result := outputRows(res, q.Op == "screen")
				rows.Set(result)
				status.Set("")
				if !terminal && q.Op == "screen" {
					status.Set("暂时无法确认对话记录，正在显示 dev 终端。切到「终端」可使用按键。")
				} else if len(result) == 0 {
					if terminal {
						status.Set("终端暂无输出。")
					} else {
						status.Set("暂无对话记录。可先发消息，或切到终端查看登录和确认提示。")
					}
				}
				cancel = c.After(3*time.Second, refresh)
			}
			if queued {
				queued = false
				refresh()
			}
		}
		ch.w.call(q, func(res rpc.Response, err error) {
			if alive && q.Op == "messages" && strings.HasPrefix(res.Error, "no unambiguous current session record") {
				q.Op = "screen"
				ch.w.call(q, show)
				return
			}
			show(res, err)
		})
	}
	ui.OnCleanup(func() {
		alive = false
		if cancel != nil {
			cancel()
		}
	})
	ui.Effect(func() {
		ch.refresh.Get()
		refresh()
	})
	ui.Column().Style(flex, panel, s.Gap(6)).Children(func() {
		ui.Show(func() bool { return status.Get() != "" }, func() {
			ui.ScrollView().Style(s.MaxHeight(82)).Children(func() { ui.Text(status).Selectable().Style(muted) })
		})
		list := ui.List(rows, func(row outputRow) int { return row.index }, func(row outputRow, _ ui.ListRow) {
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(6)).Children(func() {
				if row.role != "" {
					name := map[string]string{"user": "你", "assistant": agentNames[agent], "tool": "工具", "thinking": "思考"}[row.role]
					ui.Text(name).Style(label, s.TextColor(s.Palette.Accent), s.Padding(8, 0))
				}
				ui.Text(row.text).Selectable()
			})
		}).FollowEnd()
		list.Style(flex)
		ui.Show(func() bool { return !list.AtEnd() }, func() { ui.Button("回到最新").OnClick(list.ScrollToEnd) })
	})
}
