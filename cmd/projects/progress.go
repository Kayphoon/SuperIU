package main

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/Kayphoon/SuperIU/internal/harness"
	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// dispatchEntry pairs one dispatched thread with its owning feature.
type dispatchEntry struct {
	feature projects.Feature
	thread  projects.Thread
	multi   bool // true when the owning feature has more than one thread
}

func (e dispatchEntry) key() string {
	if e.thread.ID != "" {
		return e.thread.ID
	}
	return "feature:" + e.feature.ID
}

// dispatchThreads resolves every individual thread represented by one main-chat
// dispatch row. Non-empty batches fold only threads sharing both Parent and
// Batch; legacy empty-batch rows resolve to their single thread (or feature
// fallback for hand-crafted rows without thread IDs).
func dispatchThreads(p projects.Project, r row) []dispatchEntry {
	if r.batch == "" {
		if len(r.items) > 0 {
			tid := r.items[0]
			for _, f := range p.Features {
				for _, t := range f.Threads {
					if t.ID == tid {
						return []dispatchEntry{{feature: f, thread: t, multi: len(f.Threads) > 1}}
					}
				}
			}
			return nil
		}
		if f, ok := taskOf(p, r.item); ok {
			var t projects.Thread
			if len(f.Threads) > 0 {
				t = f.Threads[0]
			}
			return []dispatchEntry{{feature: f, thread: t, multi: len(f.Threads) > 1}}
		}
		return nil
	}
	var out []dispatchEntry
	for _, f := range p.Features {
		multi := len(f.Threads) > 1
		for _, t := range f.Threads {
			if t.ID != "" && t.Parent == r.thread && t.Batch == r.batch {
				out = append(out, dispatchEntry{feature: f, thread: t, multi: multi})
			}
		}
	}
	slices.SortStableFunc(out, func(a, b dispatchEntry) int {
		if c := cmp.Compare(a.thread.CreatedAt, b.thread.CreatedAt); c != 0 {
			return c
		}
		if c := cmp.Compare(a.thread.N, b.thread.N); c != 0 {
			return c
		}
		return cmp.Compare(a.thread.ID, b.thread.ID)
	})
	return out
}

// threadCardMark picks the drawn state of one specific thread without mixing
// live state from sibling threads on the same feature.
func threadCardMark(f projects.Feature, t projects.Thread, v rpc.Live) string {
	if f.Archived {
		return "archived"
	}
	if t.ID == "" {
		return markOf(f, nil)
	}
	switch {
	case v.State == "needs_you" || slices.ContainsFunc(v.Queue, func(m projects.Outgoing) bool { return m.State == "uncertain" }):
		return "needs"
	case v.State == "error":
		return "error"
	case v.State == "working" || v.State == "starting":
		return "doing"
	case v.State == "ended":
		return "stopped"
	case v.State == "done":
		if f.Status == "done" {
			return "done"
		}
		return "review"
	case f.Status == "done" || f.Status == "review" || f.Status == "todo":
		return f.Status
	}
	return "todo"
}

// threadCardDescribe returns the status label and progress line for one
// specific thread.
func threadCardDescribe(f projects.Feature, t projects.Thread, v rpc.Live) (state, detail string) {
	if t.ID == "" {
		return stageTitle(f.Status), firstLine(f.Notes)
	}
	switch {
	case slices.ContainsFunc(v.Queue, func(m projects.Outgoing) bool { return m.State == "uncertain" }):
		return "需要你", "有一条消息没能确认送达"
	case v.State == "needs_you" && v.Ask != nil && v.Ask.Question != "":
		return "需要你", v.Ask.Question
	case v.State == "needs_you":
		return "需要你", "请打开终端"
	case v.State == "working":
		return "正在做", v.Step
	case v.State == "starting" || v.State == "error" || v.State == "unknown" || v.State == "ended":
		return stateNames[v.State], firstLine(v.Reply)
	case v.State == "done":
		switch f.Status {
		case "done":
			return "已完成", firstLine(v.Reply)
		case "review":
			return "待验收", firstLine(v.Reply)
		default:
			return stateNames["done"], firstLine(v.Reply)
		}
	}
	return stageTitle(f.Status), firstLine(v.Reply)
}

func threadButtonLabel(title string, n int, agent string, multi bool) string {
	if !multi {
		return title
	}
	if n > 0 {
		return fmt.Sprintf("%s #%d", title, n)
	}
	if agent != "" {
		if name := agentNames[agent]; name != "" {
			return title + " · " + name
		}
		return title + " · " + agent
	}
	return title
}

func todoCounts(todos []harness.Todo) (done, total int) {
	for _, td := range todos {
		if td.State == "done" {
			done++
		}
	}
	return done, len(todos)
}

func dispatchRowTitles(entries []dispatchEntry) string {
	switch len(entries) {
	case 0:
		return ""
	case 1:
		return entries[0].feature.Title
	case 2:
		if entries[0].feature.ID == entries[1].feature.ID {
			return entries[0].feature.Title
		}
		return entries[0].feature.Title + "、" + entries[1].feature.Title
	default:
		return entries[0].feature.Title
	}
}

func dispatchRowSummary(entries []dispatchEntry) (countText, titles string) {
	if len(entries) == 0 {
		return "", ""
	}
	return fmt.Sprintf("%d 条线程", len(entries)), dispatchRowTitles(entries)
}

func batchHeaderMeta(entries []dispatchEntry, live map[string]rpc.Live) string {
	if len(entries) == 0 {
		return ""
	}
	if len(entries) == 1 {
		e := entries[0]
		v := live[e.thread.ID]
		state, _ := threadCardDescribe(e.feature, e.thread, v)
		done, total := todoCounts(v.Todos)
		if total > 0 {
			return fmt.Sprintf("%s · %d/%d 步", state, done, total)
		}
		return state
	}
	counts := map[string]int{}
	for _, e := range entries {
		counts[threadCardMark(e.feature, e.thread, live[e.thread.ID])]++
	}
	order := []struct{ key, label string }{
		{"needs", "需要你"},
		{"error", "出错"},
		{"doing", "进行中"},
		{"review", "待验收"},
		{"done", "已完成"},
		{"stopped", "已退出"},
		{"todo", "待开始"},
		{"archived", "已归档"},
	}
	var parts []string
	for _, o := range order {
		if n := counts[o.key]; n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", n, o.label))
		}
	}
	return strings.Join(parts, " · ")
}

type dotSpec struct {
	id   string
	mark string
	part float32
}

type cardThreadView struct {
	key        string
	featureID  string
	threadID   string
	n          int
	multi      bool
	title      string
	agent      string
	model      string
	effort     string
	mark       string
	part       float32
	state      string
	detail     string
	doneTodos  int
	totalTodos int
	todos      []harness.Todo
}

func (a cardThreadView) equal(b cardThreadView) bool {
	return a.key == b.key &&
		a.featureID == b.featureID &&
		a.threadID == b.threadID &&
		a.n == b.n &&
		a.multi == b.multi &&
		a.title == b.title &&
		a.agent == b.agent &&
		a.model == b.model &&
		a.effort == b.effort &&
		a.mark == b.mark &&
		a.part == b.part &&
		a.state == b.state &&
		a.detail == b.detail &&
		a.doneTodos == b.doneTodos &&
		a.totalTodos == b.totalTodos &&
		slices.Equal(a.todos, b.todos)
}

func buildCardThreadView(e dispatchEntry, live map[string]rpc.Live) cardThreadView {
	v := live[e.thread.ID]
	state, detail := threadCardDescribe(e.feature, e.thread, v)
	done, total := todoCounts(v.Todos)
	return cardThreadView{
		key:        e.key(),
		featureID:  e.feature.ID,
		threadID:   e.thread.ID,
		n:          e.thread.N,
		multi:      e.multi,
		title:      e.feature.Title,
		agent:      e.thread.Agent,
		model:      e.thread.Model,
		effort:     e.thread.Effort,
		mark:       threadCardMark(e.feature, e.thread, v),
		part:       partOf(v),
		state:      state,
		detail:     detail,
		doneTodos:  done,
		totalTodos: total,
		todos:      slices.Clone(v.Todos),
	}
}

// dispatchLine shows one dispatched thread or a folded batch in the main chat.
// Hovering, clicking, or using the keyboard opens its live summary card.
func (w *window) dispatchLine(project string, r row) {
	a := w.app
	resolve := func(st projects.State) []dispatchEntry {
		p, ok := find(st, project)
		if !ok {
			return nil
		}
		return dispatchThreads(p, r)
	}
	entries := func() []dispatchEntry { return resolve(a.state.Get()) }
	peekKeys := func() []string {
		list := resolve(a.state.Peek())
		keys := make([]string, len(list))
		for i, e := range list {
			keys[i] = e.key()
		}
		return keys
	}

	ui.Show(func() bool { return len(entries()) > 0 }, func() {
		open := ui.NewSignal(false)
		pinned := ui.NewSignal(false)

		var (
			hoverAnchor    bool
			hoverPanel     bool
			focusPanel     bool
			wantFocusFirst bool
			cancelClose    func()
		)
		alive := true
		btnsByKey := map[string]ui.Element{}

		stopClose := func() {
			if cancelClose != nil {
				cancelClose()
				cancelClose = nil
			}
		}
		scheduleClose := func() {
			stopClose()
			cancelClose = w.ctx.After(hoverCloseDelay, func() {
				cancelClose = nil
				if alive && !pinned.Peek() && !hoverAnchor && !hoverPanel && !focusPanel {
					open.Set(false)
				}
			})
		}
		closeCard := func() {
			stopClose()
			hoverPanel = false
			focusPanel = false
			wantFocusFirst = false
			pinned.Set(false)
			open.Set(false)
		}
		focusByOffset := func(curKey string, delta int) bool {
			keys := peekKeys()
			if len(keys) == 0 {
				return false
			}
			idx := slices.Index(keys, curKey)
			if idx < 0 {
				idx = 0
			} else {
				idx = (idx + delta + len(keys)) % len(keys)
			}
			if el, ok := btnsByKey[keys[idx]]; ok {
				el.Focus()
				return true
			}
			return false
		}

		ui.OnCleanup(func() {
			alive = false
			stopClose()
		})
		ui.Watch(open.Get, func(isOpen, _ bool) {
			if !isOpen {
				stopClose()
				hoverPanel = false
				focusPanel = false
				wantFocusFirst = false
				if pinned.Peek() {
					pinned.Set(false)
				}
			}
		})

		type headKey struct{ count, titles string }
		rowLabel := func() string {
			c, titles := dispatchRowSummary(entries())
			if c == "" {
				return ""
			}
			if titles == "" {
				return c
			}
			return c + " · " + titles
		}

		cardSide := ui.NewSignal(ui.SideBottom)
		cardScrollMaxH := ui.NewSignal(summaryCardMaxH)

		var anchor ui.Element
		updatePlacement := func() {
			ab := anchor.Bounds()
			winH := float32(mainWinH)
			if w.ctx != nil {
				if sz := w.ctx.Size().Peek(); sz.Height > 0 {
					winH = sz.Height
				}
			}
			footerY := winH - 160
			if w.chatFooter != (ui.Element{}) {
				if fy := w.chatFooter.Bounds().Y; fy > topBarH {
					footerY = fy
				}
			}
			const cardChrome float32 = 54
			roomBelow := footerY - (ab.Y + ab.H + sp4) - sp8
			roomAbove := ab.Y - sp4 - (topBarH + sp8)
			side := ui.SideBottom
			avail := roomBelow
			if roomBelow < 200 && roomAbove > roomBelow {
				side = ui.SideTop
				avail = roomAbove
			}
			maxH := min(summaryCardMaxH, max(float32(120), avail-cardChrome))
			cardSide.Set(side)
			cardScrollMaxH.Set(maxH)
		}

		if w.ctx != nil {
			ui.Watch(w.ctx.Size().Get, func(_, _ ui.Size) {
				if open.Peek() {
					updatePlacement()
				}
			})
		}

		anchor = press("", func() {
			stopClose()
			if pinned.Peek() {
				pinned.Set(false)
				open.Set(false)
				return
			}
			updatePlacement()
			pinned.Set(true)
			open.Set(true)
		}, picked(pinned.Get), s.Grow(1), s.Height(30), s.Margin(0, -sp8), s.Padding(0, sp8), s.Gap(sp8)).
			Label(rowLabel).
			Tooltip(rowLabel).
			OnHover(func(in bool) {
				hoverAnchor = in
				if in {
					stopClose()
					if !open.Peek() {
						updatePlacement()
						open.Set(true)
					}
					return
				}
				if !pinned.Peek() && !hoverPanel && !focusPanel {
					scheduleClose()
				}
			}).
			OnKey(func(k ui.KeyEvent) bool {
				switch k.Key {
				case ui.KeyDown:
					stopClose()
					if open.Peek() {
						keys := peekKeys()
						if len(keys) > 0 {
							if el, ok := btnsByKey[keys[0]]; ok {
								el.Focus()
								return true
							}
						}
					}
					wantFocusFirst = true
					updatePlacement()
					pinned.Set(true)
					open.Set(true)
					return true
				case ui.KeyEscape:
					if open.Peek() {
						closeCard()
						return true
					}
				}
				return false
			})

		dots := ui.NewMemoFunc(func() []dotSpec {
			list := entries()
			live := a.live.Get()
			out := make([]dotSpec, len(list))
			for i, e := range list {
				v := live[e.thread.ID]
				out[i] = dotSpec{id: e.key(), mark: threadCardMark(e.feature, e.thread, v), part: partOf(v)}
			}
			return out
		}, slices.Equal)

		anchor.Children(func() {
			icon(icoDispatch, 14, colorFaint)
			ui.DynamicOn(func() headKey {
				c, titles := dispatchRowSummary(entries())
				return headKey{c, titles}
			}, func(h headKey) {
				spans := []ui.Span{{Text: h.count, Style: s.Of(typeUIStrong, tabular)}}
				if h.titles != "" {
					spans = append(spans, ui.Span{Text: " · " + h.titles, Style: s.Of(typeUI, s.TextColor(colorSoft))})
				}
				ui.Spans(spans).Style(flex, oneLine)
			})
			ui.DynamicOn(func() int { return len(dots.Get()) }, func(n int) {
				if n == 0 {
					return
				}
				limit := n
				extra := 0
				if n > 6 {
					limit = 5
					extra = n - 5
				}
				hbox(s.Gap(sp4), s.NoShrink(true)).Children(func() {
					for i := range limit {
						idx := i
						ui.DynamicOn(func() dotSpec {
							ds := dots.Get()
							if idx >= len(ds) {
								return dotSpec{}
							}
							return ds[idx]
						}, func(d dotSpec) {
							if d.id != "" {
								mark(d.mark, 12, d.part)
							}
						})
					}
					if extra > 0 {
						ui.Text(fmt.Sprintf("+%d", extra)).Style(typeMicro, tabular, s.NoShrink(true))
					}
				})
			})
			turn(open.Get, 12)
		})

		ui.DynamicOn(cardSide.Get, func(side ui.Side) {
			ui.Popover(anchor, open, func(panel ui.Element) {
				panel.Style(
					sheet, s.Radius(rad12), s.Padding(sp6), s.Shadow(s.BoxShadow{}),
					s.Dynamic(func() s.Attr {
						cw := summaryCardW
						if w.ctx != nil {
							if maxW := w.ctx.Size().Get().Width - sp24; maxW > 0 && maxW < cw {
								cw = maxW
							}
						}
						return s.Width(cw)
					}),
				).OnHover(func(in bool) {
					hoverPanel = in
					if in {
						stopClose()
						return
					}
					if !pinned.Peek() && !hoverAnchor && !focusPanel {
						scheduleClose()
					}
				}).Role(ui.RoleGroup).Label("线程汇总卡片")

				vbox(s.Width(s.Fill), s.Gap(sp6)).Children(func() {
					hbox(s.Width(s.Fill), s.Padding(sp2, sp4, sp2, sp8), s.Gap(sp8)).Children(func() {
						ui.Text(func() string {
							c, _ := dispatchRowSummary(entries())
							return c
						}).Style(typeUIStrong, tabular, s.NoShrink(true), s.NoWrap(true))
						ui.Text(func() string {
							return batchHeaderMeta(entries(), a.live.Get())
						}).Style(typeCaption, s.TextColor(colorSoft), tabular, flex, oneLine)
						press("关闭汇总卡片", closeCard, hoverWash, s.Width(24), s.Height(24), s.Justify(s.Center), s.NoShrink(true)).
							Tooltip("关闭").Children(func() {
							icon(icoClose, 13, colorFaint)
						})
					})
					hline()

					entryKeys := ui.NewMemoFunc(func() []string {
						list := entries()
						keys := make([]string, len(list))
						for i, e := range list {
							keys[i] = e.key()
						}
						return keys
					}, slices.Equal)

					ui.ScrollView().Style(s.Width(s.Fill), s.Dynamic(func() s.Attr { return s.MaxHeight(cardScrollMaxH.Get()) })).Children(func() {
						vbox(s.Width(s.Fill), s.Gap(sp2)).Children(func() {
							ui.For(entryKeys, func(id string) string { return id }, func(ekey string) {
								entry := ui.NewMemoFunc(func() cardThreadView {
									for _, e := range entries() {
										if e.key() == ekey {
											return buildCardThreadView(e, a.live.Get())
										}
									}
									return cardThreadView{}
								}, cardThreadView.equal)

								btn := press("", func() {
									cur := entry.Peek()
									closeCard()
									if cur.featureID != "" {
										w.openTaskThread(cur.featureID, cur.threadID)
									}
								}, hoverWash, s.Width(s.Fill), s.Direction(s.Vertical), s.Align(s.Stretch), s.Padding(sp6, sp8), s.Gap(sp2)).
									Label(func() string {
										e := entry.Get()
										return threadButtonLabel(e.title, e.n, e.agent, e.multi)
									}).
									OnFocus(func(in bool) {
										focusPanel = in
										if in {
											stopClose()
										} else if !pinned.Peek() && !hoverAnchor && !hoverPanel {
											scheduleClose()
										}
									}).
									OnKey(func(k ui.KeyEvent) bool {
										switch k.Key {
										case ui.KeyDown:
											return focusByOffset(ekey, 1)
										case ui.KeyUp:
											return focusByOffset(ekey, -1)
										case ui.KeyEscape:
											closeCard()
											anchor.Focus()
											return true
										}
										return false
									})

								btnsByKey[ekey] = btn
								ui.OnCleanup(func() { delete(btnsByKey, ekey) })

								btn.Children(func() {
									ui.Dynamic(func() {
										e := entry.Get()
										if e.featureID == "" {
											return
										}
										hbox(s.Width(s.Fill), s.Gap(sp8)).Children(func() {
											mark(e.mark, markSize, e.part)
											ui.Text(e.title).Style(typeUIStrong, flex, oneLine).TooltipTruncated()
											if e.multi && e.n > 0 {
												ui.Text(fmt.Sprintf("#%d", e.n)).Style(typeMicro, tabular, s.TextColor(colorFaint), s.NoShrink(true), s.NoWrap(true))
											}
											if e.agent != "" {
												w.threadIcon(projects.Thread{Agent: e.agent, Model: e.model, Effort: e.effort}, 13, colorSoft)
											}
											if e.totalTodos > 0 {
												ui.Text(fmt.Sprintf("%d/%d 步", e.doneTodos, e.totalTodos)).Style(typeMicro, tabular, s.TextColor(colorSoft), s.NoShrink(true), s.NoWrap(true))
											}
											icon(icoChevronRight, 12, colorFaint)
										})
										if e.state != "" || e.detail != "" {
											var spans []ui.Span
											if e.state != "" {
												spans = append(spans, ui.Span{Text: e.state, Style: s.TextColor(stateInk(e.mark))})
											}
											if e.detail != "" {
												if len(spans) > 0 {
													spans = append(spans, ui.Span{Text: " · ", Style: s.TextColor(colorFaint)})
												}
												spans = append(spans, ui.Span{Text: e.detail, Style: s.TextColor(colorSoft)})
											}
											vbox(s.Width(s.Fill), s.Padding(0, 0, 0, markSize+sp8)).Children(func() {
												ui.Spans(spans).Style(typeCaption, s.MaxLines(2), s.Ellipsis("…"), s.MinWidth(0))
											})
										}
										if len(e.todos) > 0 {
											vbox(s.Width(s.Fill), s.Padding(sp2, 0, 0, markSize+sp8), s.Gap(sp2)).Children(func() {
												for _, td := range e.todos {
													tdMark, ink, weight := "todo", colorFaint, s.Regular
													switch td.State {
													case "done":
														tdMark, ink = "done", colorSoft
													case "working":
														tdMark, ink, weight = "doing", colorInk, s.Medium
														if e.mark == "needs" || e.mark == "error" || e.mark == "stopped" {
															tdMark = e.mark
														}
													}
													hbox(s.Width(s.Fill), s.Gap(sp6), s.Align(s.Start)).Children(func() {
														hbox(s.Height(18)).Children(func() { mark(tdMark, 11, .35) })
														ui.Text(td.Text).Style(tx(12, 18, weight, ink), flex, s.MaxLines(2), s.Ellipsis("…"))
													})
												}
											})
										}
									})
								})
							})
						})
					})
				})

				if wantFocusFirst {
					w.ctx.Post(func() {
						if !alive || !wantFocusFirst || !open.Peek() {
							return
						}
						wantFocusFirst = false
						if keys := peekKeys(); len(keys) > 0 {
							if el, ok := btnsByKey[keys[0]]; ok {
								el.Focus()
							}
						}
					})
				}
			}, ui.Placement{Side: side, Align: s.Start, Offset: sp4, EdgeMargin: sp8})
		})
	})
}

type workingItem struct {
	featureID  string
	threadID   string
	n          int
	multi      bool
	title      string
	agent      string
	model      string
	effort     string
	step       string
	part       float32
	doneTodos  int
	totalTodos int
	createdAt  int64
}

// workingThreads returns every currently working worker subthread in project p,
// including multiple concurrent working threads on the same feature. The home
// assistant, archived features, non-working threads, and the main lead thread
// itself are excluded.
func workingThreads(p projects.Project, live map[string]rpc.Live) []workingItem {
	if p.ID == "" || p.Home {
		return nil
	}
	var out []workingItem
	for _, f := range p.Features {
		if f.Archived {
			continue
		}
		multi := len(f.Threads) > 1
		for _, t := range f.Threads {
			if t.ID == "" || t.ID == p.PrimaryID {
				continue
			}
			v := live[t.ID]
			if v.State != "working" {
				continue
			}
			done, total := todoCounts(v.Todos)
			out = append(out, workingItem{
				featureID:  f.ID,
				threadID:   t.ID,
				n:          t.N,
				multi:      multi,
				title:      f.Title,
				agent:      t.Agent,
				model:      t.Model,
				effort:     t.Effort,
				step:       v.Step,
				part:       partOf(v),
				doneTodos:  done,
				totalTodos: total,
				createdAt:  t.CreatedAt,
			})
		}
	}
	slices.SortStableFunc(out, func(a, b workingItem) int {
		if c := cmp.Compare(a.createdAt, b.createdAt); c != 0 {
			return c
		}
		if c := cmp.Compare(a.n, b.n); c != 0 {
			return c
		}
		return cmp.Compare(a.threadID, b.threadID)
	})
	return out
}

func workingItemTip(it workingItem) string {
	var b strings.Builder
	b.WriteString(threadButtonLabel(it.title, it.n, it.agent, it.multi))
	if it.multi && it.agent != "" {
		if name := agentNames[it.agent]; name != "" {
			b.WriteString(" (")
			b.WriteString(name)
			b.WriteString(")")
		}
	}
	if it.step != "" {
		b.WriteString(" · ")
		b.WriteString(it.step)
	}
	if it.totalTodos > 0 {
		fmt.Fprintf(&b, " (%d/%d 步)", it.doneTodos, it.totalTodos)
	}
	return b.String()
}

// workingStrip sits directly above the main chat composer while the current
// project has at least one working subthread.
func (w *window) workingStrip(project string) {
	a := w.app
	items := ui.NewMemoFunc(func() []workingItem {
		p, ok := find(a.state.Get(), project)
		if !ok || p.Home {
			return nil
		}
		return workingThreads(p, a.live.Get())
	}, slices.Equal)

	ui.Show(func() bool { return len(items.Get()) > 0 }, func() {
		overflowOpen := ui.NewSignal(false)
		maxInline := func() int {
			if w.widthClass() == widthCompact {
				return 1
			}
			return 2
		}
		inlineIDs := ui.NewMemoFunc(func() []string {
			list := items.Get()
			limit := min(len(list), maxInline())
			ids := make([]string, limit)
			for i := range limit {
				ids[i] = list[i].threadID
			}
			return ids
		}, slices.Equal)
		allIDs := ui.NewMemoFunc(func() []string {
			list := items.Get()
			ids := make([]string, len(list))
			for i, it := range list {
				ids[i] = it.threadID
			}
			return ids
		}, slices.Equal)
		lookup := func(tid string) workingItem {
			for _, it := range items.Get() {
				if it.threadID == tid {
					return it
				}
			}
			return workingItem{}
		}
		avgPart := func() float32 {
			list := items.Get()
			if len(list) == 0 {
				return .25
			}
			var sum float32
			for _, it := range list {
				sum += it.part
			}
			return sum / float32(len(list))
		}

		hbox(s.Width(s.Fill), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
			hbox(s.Width(s.Fill), s.MaxWidth(chatMaxW), s.Padding(sp6, sp36, 0, sp36), s.Gap(sp6)).
				Role(ui.RoleGroup).Label("活跃线程").Children(func() {
				ui.DynamicOn(avgPart, func(part float32) {
					mark("doing", 12, part)
				})
				ui.Text(func() string {
					n := len(items.Get())
					if n <= 1 {
						return "运行中"
					}
					return fmt.Sprintf("%d 条运行中", n)
				}).Style(typeCaption, s.TextColor(colorSoft), tabular, s.NoShrink(true), s.NoWrap(true))

				ui.For(inlineIDs, func(id string) string { return id }, func(tid string) {
					cur := ui.NewMemoFunc(func() workingItem { return lookup(tid) }, func(x, y workingItem) bool { return x == y })
					press("", func() {
						if it := cur.Peek(); it.featureID != "" {
							w.openTaskThread(it.featureID, it.threadID)
						}
					},
						s.Background(colorWash), hoverWash, s.Radius(rad8), s.Height(24), s.Padding(0, sp8), s.Gap(sp6),
						s.Grow(1), s.Basis(0), s.MinWidth(0),
					).Label(func() string {
						it := cur.Get()
						return "活跃线程：" + threadButtonLabel(it.title, it.n, it.agent, it.multi)
					}).
						Tooltip(func() string { return workingItemTip(cur.Get()) }).
						Children(func() {
							type chipView struct {
								it     workingItem
								single bool
							}
							ui.DynamicOn(func() chipView {
								return chipView{it: cur.Get(), single: len(inlineIDs.Get()) == 1}
							}, func(cv chipView) {
								it := cv.it
								if it.featureID == "" {
									return
								}
								if it.multi && it.agent != "" {
									w.agentIcon(it.agent, 12, colorSoft)
								}
								titleText := it.title
								if it.multi && it.n > 0 {
									titleText = fmt.Sprintf("%s #%d", it.title, it.n)
								}
								spans := []ui.Span{{Text: titleText, Style: s.Of(typeCaption, s.FontWeight(s.Medium), s.TextColor(colorInk))}}
								switch {
								case it.step != "":
									spans = append(spans, ui.Span{Text: " · " + it.step, Style: s.Of(typeCaption, s.TextColor(colorSoft))})
								case it.totalTodos > 0:
									spans = append(spans, ui.Span{Text: fmt.Sprintf(" · %d/%d 步", it.doneTodos, it.totalTodos), Style: s.Of(typeCaption, tabular, s.TextColor(colorSoft))})
								default:
									spans = append(spans, ui.Span{Text: " · 正在做", Style: s.Of(typeCaption, s.TextColor(colorSoft))})
								}
								ui.Spans(spans).Style(flex, oneLine)
								if it.step != "" && it.totalTodos > 0 && cv.single {
									ui.Text(fmt.Sprintf("%d/%d 步", it.doneTodos, it.totalTodos)).Style(typeMicro, tabular, s.TextColor(colorFaint), s.NoShrink(true), s.NoWrap(true))
								}
							})
						})
				})

				ui.Show(func() bool { return len(items.Get()) > maxInline() }, func() {
					overflowBtns := map[string]ui.Element{}
					peekAllIDs := func() []string {
						p, ok := find(a.state.Peek(), project)
						if !ok || p.Home {
							return nil
						}
						list := workingThreads(p, a.live.Peek())
						ids := make([]string, len(list))
						for i, it := range list {
							ids[i] = it.threadID
						}
						return ids
					}
					focusOverflowOffset := func(curID string, delta int) bool {
						ids := peekAllIDs()
						if len(ids) == 0 {
							return false
						}
						idx := slices.Index(ids, curID)
						if idx < 0 {
							idx = 0
						} else {
							idx = (idx + delta + len(ids)) % len(ids)
						}
						if el, ok := overflowBtns[ids[idx]]; ok {
							el.Focus()
							return true
						}
						return false
					}

					moreLabel := func() string {
						extra := len(items.Get()) - maxInline()
						if extra < 0 {
							extra = 0
						}
						return fmt.Sprintf("还有 %d 条运行中线程", extra)
					}
					moreBtn := press("", func() { overflowOpen.Set(!overflowOpen.Peek()) },
						s.Background(colorWash), hoverWash, s.Radius(rad8), s.Height(24), s.Padding(0, sp8), s.Gap(sp4), s.NoShrink(true),
					).Label(moreLabel).Tooltip("查看全部运行中线程").OnKey(func(k ui.KeyEvent) bool {
						switch k.Key {
						case ui.KeyDown, ui.KeyUp:
							overflowOpen.Set(true)
							return true
						case ui.KeyEscape:
							if overflowOpen.Peek() {
								overflowOpen.Set(false)
								return true
							}
						}
						return false
					}).Children(func() {
						ui.Text(func() string {
							extra := len(items.Get()) - maxInline()
							if extra < 0 {
								extra = 0
							}
							return fmt.Sprintf("+%d", extra)
						}).Style(typeCaption, s.FontWeight(s.Medium), s.TextColor(colorSoft), tabular, s.NoWrap(true))
						icon(icoChevronDown, 11, colorFaint)
					})

					ui.Popover(moreBtn, overflowOpen, func(panel ui.Element) {
						panel.Style(
							sheet, s.Radius(rad12), s.Padding(sp6), s.Shadow(s.BoxShadow{}),
							s.Dynamic(func() s.Attr {
								pw := runningPopW
								if w.ctx != nil {
									if maxW := w.ctx.Size().Get().Width - sp24; maxW > 0 && maxW < pw {
										pw = maxW
									}
								}
								return s.Width(pw)
							}),
						).Role(ui.RoleGroup).Label("全部运行中线程")

						vbox(s.Width(s.Fill), s.Gap(sp4)).Children(func() {
							hbox(s.Width(s.Fill), s.Padding(sp2, sp4, sp2, sp8), s.Gap(sp8)).Children(func() {
								ui.Text(func() string {
									return fmt.Sprintf("%d 条运行中线程", len(items.Get()))
								}).Style(typeUIStrong, tabular, flex, oneLine)
								press("关闭运行中列表", func() { overflowOpen.Set(false) }, hoverWash, s.Width(24), s.Height(24), s.Justify(s.Center), s.NoShrink(true)).
									Tooltip("关闭").Children(func() {
									icon(icoClose, 13, colorFaint)
								})
							})
							hline()
							ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(runningPopMaxH)).Children(func() {
								vbox(s.Width(s.Fill), s.Gap(sp2)).Children(func() {
									ui.For(allIDs, func(id string) string { return id }, func(tid string) {
										cur := ui.NewMemoFunc(func() workingItem { return lookup(tid) }, func(x, y workingItem) bool { return x == y })
										btn := press("", func() {
											it := cur.Peek()
											overflowOpen.Set(false)
											if it.featureID != "" {
												w.openTaskThread(it.featureID, it.threadID)
											}
										}, hoverWash, s.Width(s.Fill), s.Direction(s.Vertical), s.Align(s.Stretch), s.Padding(sp6, sp8), s.Gap(sp2)).
											Label(func() string {
												it := cur.Get()
												return threadButtonLabel(it.title, it.n, it.agent, it.multi)
											}).
											OnKey(func(k ui.KeyEvent) bool {
												switch k.Key {
												case ui.KeyDown:
													return focusOverflowOffset(tid, 1)
												case ui.KeyUp:
													return focusOverflowOffset(tid, -1)
												case ui.KeyEscape:
													overflowOpen.Set(false)
													moreBtn.Focus()
													return true
												}
												return false
											})
										overflowBtns[tid] = btn
										ui.OnCleanup(func() { delete(overflowBtns, tid) })

										btn.Children(func() {
											ui.DynamicOn(cur.Get, func(it workingItem) {
												if it.featureID == "" {
													return
												}
												hbox(s.Width(s.Fill), s.Gap(sp8)).Children(func() {
													mark("doing", 13, it.part)
													ui.Text(it.title).Style(typeUIStrong, flex, oneLine).TooltipTruncated()
													if it.multi && it.n > 0 {
														ui.Text(fmt.Sprintf("#%d", it.n)).Style(typeMicro, tabular, s.TextColor(colorFaint), s.NoShrink(true), s.NoWrap(true))
													}
													if it.agent != "" {
														w.threadIcon(projects.Thread{Agent: it.agent, Model: it.model, Effort: it.effort}, 13, colorSoft)
													}
													if it.totalTodos > 0 {
														ui.Text(fmt.Sprintf("%d/%d 步", it.doneTodos, it.totalTodos)).Style(typeMicro, tabular, s.TextColor(colorSoft), s.NoShrink(true), s.NoWrap(true))
													}
													icon(icoChevronRight, 12, colorFaint)
												})
												if it.step != "" {
													vbox(s.Width(s.Fill), s.Padding(0, 0, 0, 13+sp8)).Children(func() {
														ui.Text(it.step).Style(typeCaption, s.TextColor(colorSoft), oneLine).TooltipTruncated()
													})
												}
											})
										})
									})
								})
							})
						})

						w.ctx.Post(func() {
							if !overflowOpen.Peek() {
								return
							}
							if ids := peekAllIDs(); len(ids) > 0 {
								if el, ok := overflowBtns[ids[0]]; ok {
									el.Focus()
								}
							}
						})
					}, ui.Placement{Side: ui.SideTop, Align: s.End, Offset: sp4, EdgeMargin: sp8})
				})
			})
		})
	})
}
