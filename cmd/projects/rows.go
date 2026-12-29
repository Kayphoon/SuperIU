package main

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Kayphoon/SuperIU/internal/harness"
	"github.com/Kayphoon/SuperIU/internal/projects"
)

type reportTarget struct {
	id, name string
}

// row is one entry of a conversation. Kind is user, relay, assistant, notice,
// tools, report, homeReport, brief, divider, time, task, ask, note, pending,
// waiting or earlier.
type row struct {
	key, kind, title, text, old, head string
	at                                int64
	thread                            string
	item                              string   // the queued message, task, project, note or bubble
	batch                             string   // non-empty when task rows share a parent turn batch
	items                             []string // feature IDs in a dispatched task/batch row
	calls                             []harness.Message
	targets                           []reportTarget
}

func (a row) equal(b row) bool {
	return a.key == b.key && a.kind == b.kind && a.title == b.title && a.text == b.text && a.old == b.old && a.head == b.head && a.at == b.at && a.thread == b.thread && a.item == b.item && a.batch == b.batch && slices.Equal(a.items, b.items) && slices.Equal(a.calls, b.calls) && slices.Equal(a.targets, b.targets)
}

// bubble is a message that was sent and the record does not show yet.
type bubble struct {
	id, text string
	state    string // sending, sent, queued, waiting, uncertain, failed
	why      string
	// had counts the same text in the record before it was sent.
	had int
	at  int64
}

func sameText(a, b string) bool {
	return strings.Join(strings.Fields(a), " ") == strings.Join(strings.Fields(b), " ")
}

func countText(messages []harness.Message, text string) int {
	n := 0
	for _, m := range messages {
		if m.Role == "user" && m.Kind == "" && sameText(m.Text, text) {
			n++
		}
	}
	return n
}

// settle drops bubbles that the record shows by now. Two bubbles with the same
// text wait for two messages.
func settle(bubbles []bubble, messages []harness.Message) []bubble {
	var kept []bubble
	need := map[string]int{}
	for _, b := range bubbles {
		if b.state == "failed" {
			kept = append(kept, b)
			continue
		}
		key := strings.Join(strings.Fields(b.text), " ")
		want := max(b.had+1, need[key]+1)
		need[key] = want
		if countText(messages, b.text) >= want {
			continue
		}
		kept = append(kept, b)
	}
	return kept
}

var foldNames = []struct{ kind, text string }{
	{"read", "读了 %d 个文件"}, {"search", "搜了 %d 次"}, {"edit", "改了 %d 处"}, {"run", "跑了 %d 条命令"},
	{"web", "看了 %d 个网页"}, {"agent", "派了 %d 个子代理"}, {"todo", "更新了 %d 次步骤"}, {"ask", "提了 %d 个问题"}, {"other", "用了 %d 次其他工具"},
}

// foldTitle says what a run of tool calls did, such as "读了 4 个文件，跑了 2 条命令".
func foldTitle(calls []harness.Message) string {
	count, failed, thought := map[string]int{}, 0, false
	for _, m := range calls {
		switch {
		case m.Role == "thinking":
			thought = true
		case m.Kind == "result":
			if m.Failed {
				failed++
			}
		case m.Kind == "":
			count["other"]++
		default:
			count[m.Kind]++
		}
	}
	var parts []string
	for _, f := range foldNames {
		if n := count[f.kind]; n > 0 {
			parts = append(parts, fmt.Sprintf(f.text, n))
		}
	}
	if failed > 0 {
		parts = append(parts, fmt.Sprintf("%d 次没成功", failed))
	}
	if len(parts) == 0 {
		if thought {
			return "想了想"
		}
		return "工具输出"
	}
	return strings.Join(parts, "，")
}

// messageRows folds each run of tool calls and thoughts into one row. marks
// are cards that belong between messages by their time.
func messageRows(thread string, messages []harness.Message, marks []row) []row {
	var rows []row
	var run []harness.Message
	flush := func() {
		if len(run) > 0 {
			rows = append(rows, row{key: "run:" + run[0].ID, kind: "tools", title: foldTitle(run), at: run[0].At, thread: thread, calls: run})
			run = nil
		}
	}
	for _, m := range messages {
		for len(marks) > 0 && m.At > marks[0].at {
			flush()
			rows, marks = append(rows, marks[0]), marks[1:]
		}
		if m.Role == "tool" || m.Role == "thinking" {
			run = append(run, m)
			continue
		}
		flush()
		r := row{key: m.ID, kind: m.Role, text: m.Text, title: m.Title, at: m.At, thread: thread}
		if m.Kind == "report" || m.Kind == "brief" || m.Kind == "relay" {
			r.kind = m.Kind
		}
		rows = append(rows, r)
	}
	flush()
	return append(rows, marks...)
}

// between keeps the messages of one stretch of the main chat. A message
// without a time belongs where the one before it does; a record with no
// times at all belongs to its last stretch so switching leads never hides it.
func between(messages []harness.Message, from, to int64) []harness.Message {
	if !slices.ContainsFunc(messages, func(m harness.Message) bool { return m.At != 0 }) {
		if to == 0 {
			return messages
		}
		return nil
	}
	var out []harness.Message
	var at int64
	for _, m := range messages {
		if m.At != 0 {
			at = m.At
		}
		if at >= from && (to == 0 || at < to) {
			out = append(out, m)
		}
	}
	return out
}

// marks are the cards of a project's main chat: tasks that it dispatched and
// lines that it remembered.
func marks(st projects.State, p projects.Project, from, to int64) []row {
	var out []row
	in := func(at int64) bool { return at >= from && (to == 0 || at < to) }
	if p.Home {
		for _, proj := range regularProjects(st) {
			for _, ask := range proj.Asks {
				if in(ask.At) {
					out = append(out, row{
						key:   "ask:" + proj.ID + ":" + ask.ID,
						kind:  "ask",
						item:  proj.ID,
						title: ask.ID,
						text:  ask.Text,
						at:    ask.At,
					})
				}
			}
		}
	}
	type batchKey struct{ parent, batch string }
	type batchEntry struct {
		thread projects.Thread
	}
	type batchGroup struct {
		key      batchKey
		entries  []batchEntry
		latestAt int64
	}
	var batches []*batchGroup
	batchIdx := map[batchKey]int{}
	for _, f := range p.Features {
		emptySeen := 0
		for _, t := range f.Threads {
			if t.ID == "" || t.Parent == "" || !in(t.CreatedAt) {
				continue
			}
			if t.Batch == "" {
				key := "task:" + f.ID
				if emptySeen > 0 {
					key = "task:" + f.ID + ":" + t.ID
				}
				emptySeen++
				out = append(out, row{
					key:    key,
					kind:   "task",
					item:   f.ID,
					thread: t.Parent,
					items:  []string{t.ID},
					at:     t.CreatedAt,
				})
				continue
			}
			bk := batchKey{parent: t.Parent, batch: t.Batch}
			idx, ok := batchIdx[bk]
			if !ok {
				idx = len(batches)
				batchIdx[bk] = idx
				batches = append(batches, &batchGroup{key: bk, latestAt: t.CreatedAt})
			}
			g := batches[idx]
			g.entries = append(g.entries, batchEntry{thread: t})
			if t.CreatedAt > g.latestAt {
				g.latestAt = t.CreatedAt
			}
		}
	}
	for _, g := range batches {
		slices.SortStableFunc(g.entries, func(a, b batchEntry) int {
			if c := cmp.Compare(a.thread.CreatedAt, b.thread.CreatedAt); c != 0 {
				return c
			}
			if c := cmp.Compare(a.thread.N, b.thread.N); c != 0 {
				return c
			}
			return cmp.Compare(a.thread.ID, b.thread.ID)
		})
		ids := make([]string, len(g.entries))
		for i, e := range g.entries {
			ids[i] = e.thread.ID
		}
		out = append(out, row{
			key:    "batch:" + g.key.parent + ":" + g.key.batch,
			kind:   "task",
			thread: g.key.parent,
			batch:  g.key.batch,
			items:  ids,
			at:     g.latestAt,
		})
	}
	for _, n := range p.Notes {
		if in(n.At) {
			out = append(out, row{key: "note:" + n.ID, kind: "note", item: n.ID, text: n.Text, old: n.Old, at: n.At})
		}
	}
	for _, td := range p.Tidies {
		if in(td.At) {
			out = append(out, row{
				key:  "tidy:" + td.ID,
				kind: "tidy",
				item: td.ID,
				text: fmt.Sprintf("整理了项目记忆：加 %d 行，去 %d 行", len(td.Added), len(td.Removed)),
				at:   td.At,
			})
		}
	}
	slices.SortStableFunc(out, func(a, b row) int { return cmp.Compare(a.at, b.at) })
	return out
}

// waitingRows shows what is on its way: this window's bubbles, and messages
// that superiud keeps until the CLI can take them.
func waitingRows(p projects.Project, thread string, bubbles []bubble, queue []projects.Outgoing) []row {
	var out []row
	for _, m := range queue {
		r := row{key: "queue:" + m.ID, kind: "waiting", item: m.ID, text: m.Text, title: m.State, thread: thread}
		if slices.ContainsFunc(p.Reports, func(r projects.Report) bool { return r.ID == m.ID }) {
			r.text = "线程回报"
			if p.Home {
				r.text = "项目回报"
			}
		}
		if slices.ContainsFunc(p.Asks, func(a projects.Ask) bool { return a.ID == m.ID }) {
			r.head = "SuperIU 助手转来"
		}
		out = append(out, r)
	}
	for _, b := range bubbles {
		if b.state == "waiting" && slices.ContainsFunc(queue, func(m projects.Outgoing) bool { return sameText(m.Text, b.text) }) {
			continue
		}
		out = append(out, row{key: "bubble:" + b.id, kind: "pending", item: b.id, text: b.text, title: b.state, thread: thread})
	}
	return out
}

const reportHead = "[SuperIU 回报 "

func homeReport(r *row, p projects.Project) {
	r.kind = "homeReport"
	if rest, ok := strings.CutPrefix(r.text, reportHead); ok {
		id, _, _ := strings.Cut(rest, "]")
		for _, rep := range p.Reports {
			if rep.ID == id {
				var names []string
				for _, it := range rep.Items {
					if it.Title != "" {
						names = append(names, it.Title)
					}
					if it.Project != "" {
						r.targets = append(r.targets, reportTarget{id: it.Project, name: it.Title})
					}
				}
				if len(names) > 0 {
					r.title = strings.Join(names, "、")
				}
				return
			}
		}
	}
	if r.title != "" {
		parts := strings.Split(r.title, "、")
		for i, part := range parts {
			parts[i] = strings.TrimPrefix(part, "#0 ")
		}
		r.title = strings.Join(parts, "、")
	}
}

// lead conversations read as one. Earlier stretches show once they are loaded.
func mainRows(st projects.State, p projects.Project, messages func(thread string) ([]harness.Message, bool)) []row {
	var rows []row
	leads := p.Leads
	if len(leads) == 0 && p.PrimaryID != "" {
		leads = []projects.Lead{{Thread: p.PrimaryID}}
	}
	first := len(leads) - 1
	for ; first > 0; first-- {
		if _, ok := messages(leads[first-1].Thread); !ok {
			break
		}
	}
	if first > 0 {
		old, _ := p.Thread(leads[first-1].Thread)
		rows = append(rows, row{key: "earlier", kind: "earlier", item: old.ID, title: "看之前的对话"})
	}
	for i := max(first, 0); i < len(leads); i++ {
		l := leads[i]
		var from, to, msgTo int64
		if slices.ContainsFunc(leads[:i], func(o projects.Lead) bool { return o.Thread == l.Thread }) {
			from = l.At
		}
		if i+1 < len(leads) {
			to = leads[i+1].At
			if slices.ContainsFunc(leads[i+1:], func(o projects.Lead) bool { return o.Thread == l.Thread }) {
				msgTo = to
			}
		}
		if i > 0 {
			t, _ := p.Thread(l.Thread)
			rows = append(rows, row{key: fmt.Sprintf("lead:%d", l.At), kind: "divider", title: "接手", item: t.Agent, text: engineText(t), at: l.At})
		}
		start := l.At
		if i == 0 {
			start = 0
		}
		m, _ := messages(l.Thread)
		part := messageRows(l.Thread, between(m, from, msgTo), marks(st, p, start, to))
		if p.Home {
			for j := range part {
				if part[j].kind == "report" {
					homeReport(&part[j], p)
				}
			}
		}
		if from != 0 {
			// The same record can hold two stretches.
			for j := range part {
				part[j].key = fmt.Sprintf("%d:%s", l.At, part[j].key)
			}
		}
		rows = append(rows, part...)
	}
	return rows
}

// withTimeLabels inserts a centered time label whenever two adjacent timed
// rows are separated by at least 15 minutes. Records with no timestamps get none.
func withTimeLabels(rows []row) []row {
	return withTimeLabelsIn(rows, time.Local)
}

func withTimeLabelsIn(rows []row, loc *time.Location) []row {
	gapMs := timeGap.Milliseconds()
	var out []row
	var lastAt int64
	for _, r := range rows {
		if r.at != 0 {
			if lastAt != 0 && r.at-lastAt >= gapMs {
				out = append(out, row{
					key:  fmt.Sprintf("time:%d:%s", r.at, r.key),
					kind: "time",
					text: formatTimeLabel(lastAt, r.at, loc),
					at:   r.at,
				})
			}
			lastAt = r.at
		}
		out = append(out, r)
	}
	return out
}

func formatTimeLabel(prevMs, curMs int64, loc *time.Location) string {
	prev := time.UnixMilli(prevMs).In(loc)
	cur := time.UnixMilli(curMs).In(loc)
	if prev.Year() == cur.Year() && prev.YearDay() == cur.YearDay() {
		return cur.Format("15:04")
	}
	return cur.Format("01-02 15:04")
}

func engineText(t projects.Thread) string {
	text := agentNames[t.Agent]
	for _, s := range []string{t.Model, t.Effort} {
		if s != "" {
			text += " · " + s
		}
	}
	return text
}
