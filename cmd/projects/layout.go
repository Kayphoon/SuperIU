package main

import (
	"fmt"
	"strings"

	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var (
	flex    = s.Of(s.Grow(1), s.Basis(0), s.MinWidth(0), s.MinHeight(0))
	muted   = s.Of(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
	heading = s.Of(s.FontSize(21), s.FontWeight(s.Bold))
	label   = s.Of(s.FontSize(14), s.FontWeight(s.Bold))
	panel   = s.Of(s.Padding(18), s.Gap(14), s.Background(s.Palette.Surface), s.Radius(14))
	side    = s.LightDark(s.Hex("#eee9df"), s.Hex("#1e1c19"))
	picked  = s.LightDark(s.Hex("#ead9c5"), s.Hex("#523c2c"))
	stages  = []struct{ key, title string }{{"todo", "待开始"}, {"doing", "进行中"}, {"review", "待验收"}, {"done", "已完成"}}
	agents  = []string{"claude", "agy", "codex", "pi"}
)

func nav(text string, selected bool, action func()) {
	b := ui.Button(text).OnClick(action)
	b.Style(s.Justify(s.Start), s.Padding(10, 12), s.BorderWidth(0), s.MinWidth(0))
	if selected {
		b.Style(s.Background(picked), s.FontWeight(s.Bold))
	}
}

func (w *workspace) layout(narrow bool) {
	p := w.active()
	r := w.route
	var f projects.Feature
	for _, item := range p.Features {
		if item.ID == r.feature || (r.feature == "" && f.ID == "" && r.page == board) {
			f = item
		}
	}
	ui.Row().Style(flex, s.Align(s.Stretch)).Children(func() {
		w.sidebar()
		if !w.ready {
			return
		}
		if r.page == primary || r.page == choosePrimary || r.page == newPrimary {
			ui.Column().Style(flex, s.Padding(22), s.Gap(16)).Children(func() { w.primaryView(p) })
			if !narrow {
				w.requirements(p)
			}
			return
		}
		if r.page == createProject || r.page == settings || r.page == editFeature {
			w.editor(p, f)
			return
		}
		if !narrow || r.page != details {
			ui.Column().Style(flex, s.Padding(22), s.Gap(16)).Children(func() {
				if r.page == conversation {
					for _, t := range f.Threads {
						if t.ID == r.thread {
							w.chat(p, &f, t)
							return
						}
					}
					ui.Text("找不到此线程，请重新选择需求。")
					ui.Button("返回看板").OnClick(func() { w.show(route{page: board}) })
					return
				}
				w.board(p, f, narrow)
			})
		}
		if (!narrow || r.page == details) && f.ID != "" {
			width := s.Of(s.Width(314), s.NoShrink(true))
			if narrow {
				width = flex
			}
			ui.ScrollView().Style(width, s.Padding(20), s.Gap(16), s.Background(s.Palette.Surface)).Children(func() {
				if narrow {
					ui.Button("返回看板").OnClick(func() { w.show(route{page: board, feature: f.ID}) })
				}
				w.detail(p, f)
			})
		}
	})
}

func (w *workspace) sidebar() {
	ui.Column().Style(s.Width(206), s.NoShrink(true), s.Padding(22, 14), s.Gap(16), s.Background(side)).Children(func() {
		ui.Text(appName).Style(s.FontSize(17), s.FontWeight(s.Bold))
		ui.Text(w.connection).Style(label)
		ui.Button("刷新项目").Disabled(func() bool { return w.locked() || w.refreshing.Get() }).OnClick(w.open)
		ui.Show(w.refreshing.Get, func() { ui.Text("正在刷新项目…").Style(muted) })
		if !w.ready {
			return
		}
		ui.Button("＋ 新增项目").Disabled(w.locked).OnClick(func() { w.show(route{page: createProject}) })
		ui.ScrollView().Style(flex, s.Gap(8)).Children(func() {
			for _, archived := range []bool{false, true} {
				first := true
				for _, p := range w.state.Projects {
					if p.Archived != archived {
						continue
					}
					if first {
						title := "dev 项目"
						if archived {
							title = "已归档 · 点击恢复"
						}
						ui.Text(title).Style(muted, s.Padding(8, 4))
						first = false
					}
					nav(p.Name, p.ID == w.selected, func() {
						if !w.canLeave() {
							return
						}
						if archived {
							w.change("恢复项目", rpc.Request{Op: "archive", Project: p.ID}, route{})
						} else {
							w.selected = p.ID
							w.display(route{})
						}
					})
					if !archived && p.ID == w.selected {
						ui.Column().Style(s.Padding(0, 12), s.Gap(4)).Children(func() {
							nav("主对话", w.route.page == primary, func() { w.show(route{}) })
							nav("需求看板", w.route.page == board || w.route.page == details, func() { w.show(route{page: board}) })
						})
					}
				}
			}
		})
		if w.active().ID != "" {
			ui.Button("项目设置").Disabled(w.locked).OnClick(func() { w.show(route{page: settings}) })
		}
	})
}

func (w *workspace) board(p projects.Project, current projects.Feature, narrow bool) {
	ui.Row().Style(s.Gap(12)).Children(func() {
		ui.Text(p.Name).Style(heading, flex, s.NoWrap(true))
		ui.PrimaryButton("新增需求").OnClick(func() { w.show(route{page: editFeature}) })
	})
	ui.Text(p.Root).Selectable().Style(muted, s.NoWrap(true))
	ui.Divider()
	ui.ScrollView().Style(flex, s.Gap(12)).Children(func() {
		if len(p.Features) == 0 {
			ui.Column().Style(panel).Children(func() {
				ui.Text("项目看板").Style(heading)
				ui.Text("添加第一条需求，写下目标和验收条件，再选择执行器开启线程。").Style(muted)
			})
			return
		}
		for _, stage := range stages {
			var group []projects.Feature
			for _, f := range p.Features {
				if f.Status == stage.key {
					group = append(group, f)
				}
			}
			ui.Text(fmt.Sprintf("%s    %d", stage.title, len(group))).Style(label, s.Padding(6, 0), s.TextColor(s.Palette.TextMuted))
			for _, f := range group {
				bg := s.Palette.Surface
				if current.ID == f.ID && !narrow {
					bg = picked
				}
				ui.Button("").Label(f.Title).OnClick(func() {
					w.show(route{page: details, feature: f.ID})
				}).Style(s.Background(bg), s.Padding(16), s.Gap(10), s.Radius(12), s.BorderWidth(0)).Children(func() {
					ui.Column().Style(flex, s.Gap(6)).Children(func() {
						ui.Text(f.Title).Style(label, s.NoWrap(true))
						if line, _, _ := strings.Cut(f.Notes, "\n"); line != "" {
							ui.Text(line).Style(muted, s.NoWrap(true))
						}
						ui.Show(func() bool { return w.featureText(f) != "" }, func() {
							ui.Text(func() string { return w.featureText(f) }).Style(muted, s.TextColor(s.Palette.Accent), s.NoWrap(true))
						})
					})
					ui.Text(fmt.Sprintf("%d 个线程", len(f.Threads))).Style(muted)
				})
			}
		}
	})
}

func (w *workspace) detail(p projects.Project, f projects.Feature) {
	ui.Row().Children(func() {
		ui.Text("需求详情").Style(label, flex)
		ui.Button("编辑需求").OnClick(func() { w.show(route{page: editFeature, feature: f.ID}) })
	})
	ui.Text(f.Title).Selectable().Style(heading)
	if f.Notes != "" {
		ui.ScrollView().Style(s.MaxHeight(170)).Children(func() { ui.Text(f.Notes).Selectable() })
	}
	ui.Text("阶段").Style(muted)
	ui.Row().Style(s.Gap(4)).Children(func() {
		for _, stage := range stages {
			r := w.route
			r.feature = f.ID
			b := ui.Button(stage.title).Style(flex, s.Padding(9, 2), s.FontSize(13), s.BorderWidth(0)).Disabled(w.locked).OnClick(func() {
				w.change("更新阶段", rpc.Request{Op: "updateFeature", Project: p.ID, Feature: f.ID, Title: f.Title, Notes: f.Notes, Status: stage.key}, r)
			})
			if f.Status == stage.key {
				b.Style(s.Background(picked), s.FontWeight(s.Bold))
			}
		}
	})
	ui.Divider()
	ui.Text(fmt.Sprintf("执行线程    %d", len(f.Threads))).Style(label)
	if len(f.Threads) == 0 {
		ui.Text("新线程会在项目目录中启动。指令和记忆可手动插入草稿。").Style(muted)
	}
	ui.Column().Style(s.Gap(8)).Children(func() {
		for i := 0; i < len(agents); i += 2 {
			ui.Row().Style(s.Gap(8)).Children(func() {
				for _, agent := range agents[i:min(i+2, len(agents))] {
					ui.Button("＋ "+agentNames[agent]).Style(flex, s.Padding(9, 4)).Disabled(w.locked).OnClick(func() { w.start(p, f, agent) })
				}
			})
		}
	})
	for i, t := range f.Threads {
		nav(fmt.Sprintf("%02d   %s  ·  %.6s", i+1, agentNames[t.Agent], t.ID), w.route.thread == t.ID, func() {
			w.show(route{page: conversation, feature: f.ID, thread: t.ID})
		})
		ui.Text(func() string { return stateText(w.status(t.ID)) }).Style(muted, s.Padding(0, 12))
	}
}
