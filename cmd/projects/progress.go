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

// dispatchFeatures resolves the features represented by one main-chat dispatch
// row. Non-empty batches fold only features sharing both Parent and Batch;
// legacy empty-batch rows always resolve to their single feature.
func dispatchFeatures(p projects.Project, item, parent, batch string) []projects.Feature {
	if batch == "" {
		if f, ok := taskOf(p, item); ok {
			return []projects.Feature{f}
		}
		return nil
	}
	var out []projects.Feature
	for _, f := range p.Features {
		if len(f.Threads) == 0 {
			continue
		}
		first := f.Threads[0]
		if first.Parent == parent && first.Batch == batch {
			out = append(out, f)
		}
	}
	slices.SortStableFunc(out, func(a, b projects.Feature) int {
		return cmp.Compare(a.Threads[0].CreatedAt, b.Threads[0].CreatedAt)
	})
	return out
}

// featureMainThread picks the thread that best represents a feature's current
// live state, matching taskPage and describe priority.
func featureMainThread(f projects.Feature, live map[string]rpc.Live) projects.Thread {
	for _, t := range f.Threads {
		if live[t.ID].State == "needs_you" {
			return t
		}
	}
	for _, t := range f.Threads {
		if threadUrgent(live[t.ID]) {
			return t
		}
	}
	return lastThread(f)
}

func todoCounts(todos []harness.Todo) (done, total int) {
	for _, td := range todos {
		if td.State == "done" {
			done++
		}
	}
	return done, len(todos)
}

func dispatchRowTitles(features []projects.Feature) string {
	switch len(features) {
	case 0:
		return ""
	case 1:
		return features[0].Title
	case 2:
		return features[0].Title + "、" + features[1].Title
	default:
		return features[0].Title
	}
}

func dispatchRowSummary(features []projects.Feature) (countText, titles string) {
	if len(features) == 0 {
		return "", ""
	}
	return fmt.Sprintf("%d 条线程", len(features)), dispatchRowTitles(features)
}

func batchHeaderMeta(features []projects.Feature, live map[string]rpc.Live) string {
	if len(features) == 0 {
		return ""
	}
	if len(features) == 1 {
		f := features[0]
		state, _ := describe(f, live)
		t := featureMainThread(f, live)
		done, total := todoCounts(live[t.ID].Todos)
		if total > 0 {
			return fmt.Sprintf("%s · %d/%d 步", state, done, total)
		}
		return state
	}
	counts := map[string]int{}
	for _, f := range features {
		counts[markOf(f, live)]++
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
	featureID  string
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
	return a.featureID == b.featureID &&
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

func buildCardThreadView(f projects.Feature, live map[string]rpc.Live) cardThreadView {
	t := featureMainThread(f, live)
	v := live[t.ID]
	state, detail := describe(f, live)
	done, total := todoCounts(v.Todos)
	return cardThreadView{
		featureID:  f.ID,
		title:      f.Title,
		agent:      t.Agent,
		model:      t.Model,
		effort:     t.Effort,
		mark:       markOf(f, live),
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
	resolve := func(st projects.State) []projects.Feature {
		p, ok := find(st, project)
		if !ok {
			return nil
		}
		return dispatchFeatures(p, r.item, r.thread, r.batch)
	}
	features := func() []projects.Feature { return resolve(a.state.Get()) }
	peekIDs := func() []string {
		fs := resolve(a.state.Peek())
		ids := make([]string, len(fs))
		for i, f := range fs {
			ids[i] = f.ID
		}
		return ids
	}

	ui.Show(func() bool { return len(features()) > 0 }, func() {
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
		btnsByID := map[string]ui.Element{}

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
		focusByOffset := func(curID string, delta int) bool {
			ids := peekIDs()
			if len(ids) == 0 {
				return false
			}
			idx := slices.Index(ids, curID)
			if idx < 0 {
				idx = 0
			} else {
				idx = (idx + delta + len(ids)) % len(ids)
			}
			if el, ok := btnsByID[ids[idx]]; ok {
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
			c, titles := dispatchRowSummary(features())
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
						ids := peekIDs()
						if len(ids) > 0 {
							if el, ok := btnsByID[ids[0]]; ok {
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
			fs := features()
			live := a.live.Get()
			out := make([]dotSpec, len(fs))
			for i, f := range fs {
				t := featureMainThread(f, live)
				out[i] = dotSpec{id: f.ID, mark: markOf(f, live), part: partOf(live[t.ID])}
			}
			return out
		}, slices.Equal)

		anchor.Children(func() {
			icon(icoDispatch, 14, colorFaint)
			ui.DynamicOn(func() headKey {
				c, titles := dispatchRowSummary(features())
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
							c, _ := dispatchRowSummary(features())
							return c
						}).Style(typeUIStrong, tabular, s.NoShrink(true), s.NoWrap(true))
						ui.Text(func() string {
							return batchHeaderMeta(features(), a.live.Get())
						}).Style(typeCaption, s.TextColor(colorSoft), tabular, flex, oneLine)
						press("关闭汇总卡片", closeCard, hoverWash, s.Width(24), s.Height(24), s.Justify(s.Center), s.NoShrink(true)).
							Tooltip("关闭").Children(func() {
							icon(icoClose, 13, colorFaint)
						})
					})
					hline()

					featureIDs := ui.NewMemoFunc(func() []string {
						fs := features()
						ids := make([]string, len(fs))
						for i, f := range fs {
							ids[i] = f.ID
						}
						return ids
					}, slices.Equal)

					ui.ScrollView().Style(s.Width(s.Fill), s.Dynamic(func() s.Attr { return s.MaxHeight(cardScrollMaxH.Get()) })).Children(func() {
						vbox(s.Width(s.Fill), s.Gap(sp2)).Children(func() {
							ui.For(featureIDs, func(id string) string { return id }, func(fid string) {
								entry := ui.NewMemoFunc(func() cardThreadView {
									p, _ := find(a.state.Get(), project)
									f, ok := taskOf(p, fid)
									if !ok {
										return cardThreadView{}
									}
									return buildCardThreadView(f, a.live.Get())
								}, cardThreadView.equal)

								btn := press("", func() {
									closeCard()
									w.openTask(fid)
								}, hoverWash, s.Width(s.Fill), s.Direction(s.Vertical), s.Align(s.Stretch), s.Padding(sp6, sp8), s.Gap(sp2)).
									Label(func() string { return entry.Get().title }).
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
											return focusByOffset(fid, 1)
										case ui.KeyUp:
											return focusByOffset(fid, -1)
										case ui.KeyEscape:
											closeCard()
											anchor.Focus()
											return true
										}
										return false
									})

								btnsByID[fid] = btn
								ui.OnCleanup(func() { delete(btnsByID, fid) })

								btn.Children(func() {
									ui.Dynamic(func() {
										e := entry.Get()
										if e.featureID == "" {
											return
										}
										hbox(s.Width(s.Fill), s.Gap(sp8)).Children(func() {
											mark(e.mark, markSize, e.part)
											ui.Text(e.title).Style(typeUIStrong, flex, oneLine).TooltipTruncated()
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
						if ids := peekIDs(); len(ids) > 0 {
							if el, ok := btnsByID[ids[0]]; ok {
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
	title      string
	step       string
	part       float32
	doneTodos  int
	totalTodos int
	createdAt  int64
}

// workingThreads returns all currently working worker subthreads in project p.
// The home assistant, archived features, non-working threads, and the main lead
// thread itself are excluded.
func workingThreads(p projects.Project, live map[string]rpc.Live) []workingItem {
	if p.ID == "" || p.Home {
		return nil
	}
	var out []workingItem
	for _, f := range p.Features {
		if f.Archived {
			continue
		}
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
				title:      f.Title,
				step:       v.Step,
				part:       partOf(v),
				doneTodos:  done,
				totalTodos: total,
				createdAt:  t.CreatedAt,
			})
			break
		}
	}
	slices.SortStableFunc(out, func(a, b workingItem) int {
		if c := cmp.Compare(a.createdAt, b.createdAt); c != 0 {
			return c
		}
		return cmp.Compare(a.n, b.n)
	})
	return out
}

func workingItemTip(it workingItem) string {
	var b strings.Builder
	b.WriteString(it.title)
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
				ids[i] = list[i].featureID
			}
			return ids
		}, slices.Equal)
		allIDs := ui.NewMemoFunc(func() []string {
			list := items.Get()
			ids := make([]string, len(list))
			for i, it := range list {
				ids[i] = it.featureID
			}
			return ids
		}, slices.Equal)
		lookup := func(fid string) workingItem {
			for _, it := range items.Get() {
				if it.featureID == fid {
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

				ui.For(inlineIDs, func(id string) string { return id }, func(fid string) {
					cur := ui.NewMemoFunc(func() workingItem { return lookup(fid) }, func(x, y workingItem) bool { return x == y })
					press("", func() { w.openTask(fid) },
						s.Background(colorWash), hoverWash, s.Radius(rad8), s.Height(24), s.Padding(0, sp8), s.Gap(sp6),
						s.Grow(1), s.Basis(0), s.MinWidth(0),
					).Label(func() string { return "活跃线程：" + cur.Get().title }).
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
								spans := []ui.Span{{Text: it.title, Style: s.Of(typeCaption, s.FontWeight(s.Medium), s.TextColor(colorInk))}}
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
							ids[i] = it.featureID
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
									ui.For(allIDs, func(id string) string { return id }, func(fid string) {
										cur := ui.NewMemoFunc(func() workingItem { return lookup(fid) }, func(x, y workingItem) bool { return x == y })
										btn := press("", func() {
											overflowOpen.Set(false)
											w.openTask(fid)
										}, hoverWash, s.Width(s.Fill), s.Direction(s.Vertical), s.Align(s.Stretch), s.Padding(sp6, sp8), s.Gap(sp2)).
											Label(func() string { return cur.Get().title }).
											OnKey(func(k ui.KeyEvent) bool {
												switch k.Key {
												case ui.KeyDown:
													return focusOverflowOffset(fid, 1)
												case ui.KeyUp:
													return focusOverflowOffset(fid, -1)
												case ui.KeyEscape:
													overflowOpen.Set(false)
													moreBtn.Focus()
													return true
												}
												return false
											})
										overflowBtns[fid] = btn
										ui.OnCleanup(func() { delete(overflowBtns, fid) })

										btn.Children(func() {
											ui.DynamicOn(cur.Get, func(it workingItem) {
												if it.featureID == "" {
													return
												}
												hbox(s.Width(s.Fill), s.Gap(sp8)).Children(func() {
													mark("doing", 13, it.part)
													ui.Text(it.title).Style(typeUIStrong, flex, oneLine).TooltipTruncated()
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
