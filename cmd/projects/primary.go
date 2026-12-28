package main

import (
	"fmt"

	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (w *workspace) primaryView(p projects.Project) {
	current, ok := p.Thread(p.PrimaryID)
	page := w.route.page
	hasThreads := len(p.ProjectThreads) > 0
	for _, f := range p.Features {
		if len(f.Threads) > 0 {
			hasThreads = true
			break
		}
	}
	ui.Row().Style(s.Gap(8)).Children(func() {
		title := "主对话"
		if page == newPrimary {
			title = "新建主对话"
		}
		ui.Text(p.Name+"  ·  "+title).Style(heading, flex, s.NoWrap(true))
		if page != primary {
			ui.Button("返回主对话").OnClick(func() { w.show(route{}) })
		}
		if page == primary && hasThreads {
			ui.Button("切换会话").OnClick(func() { w.show(route{page: choosePrimary}) })
		}
		if page != newPrimary && (ok || page == choosePrimary) {
			ui.Button("新建主对话").OnClick(func() { w.show(route{page: newPrimary}) })
		}
	})
	if page == choosePrimary {
		ui.ScrollView().Style(flex, panel).Children(func() {
			ui.Text("选择已有线程作为主对话。切换不会启动执行器或发送消息。").Style(muted)
			group := func(name string, threads []projects.Thread) {
				if len(threads) == 0 {
					return
				}
				ui.Text(name).Style(label)
				for _, t := range threads {
					nav(fmt.Sprintf("%s  ·  %.6s", agentNames[t.Agent], t.ID), t.ID == p.PrimaryID, func() { w.selectPrimary(p, t) })
					ui.Text(func() string { return stateText(w.status(t.ID)) }).Style(muted, s.Padding(0, 12))
				}
			}
			group("项目会话", p.ProjectThreads)
			for _, f := range p.Features {
				group(f.Title, f.Threads)
			}
		})
		return
	}
	if page == primary && ok {
		w.chat(p, nil, current)
		return
	}
	key := target{project: p.ID}
	ch := w.session(key)
	ui.Column().Style(flex, panel, s.Align(s.Center), s.Justify(s.Center)).Children(func() {
		ui.Text(func() string { return "用 " + agentNames[ch.agent.Get()] + " 开始对话" }).Style(label)
		ui.DynamicOn(ch.agent.Get, func(selected string) {
			ui.Row().Style(s.Gap(8), s.Wrap(true), s.Justify(s.Center)).Children(func() {
				for _, agent := range agents {
					b := ui.Button(agentNames[agent]).Disabled(w.locked).OnClick(func() { ch.agent.Set(agent) })
					if agent == selected {
						b.Style(s.Background(picked), s.BorderColor(s.Palette.Accent), s.FontWeight(s.Bold))
					}
				}
			})
		})
		ui.Text(p.Root).Selectable().Style(muted, s.NoWrap(true))
		ui.Button("仅启动").Disabled(w.locked).OnClick(func() { w.startPrimary(p, ch, false) })
	})
	ch.composer(p, nil, w.locked, func() { w.startPrimary(p, ch, true) }, false)
}

func (w *workspace) selectPrimary(p projects.Project, t projects.Thread) {
	w.change("设为主对话", rpc.Request{Op: "setPrimary", Project: p.ID, Thread: t.ID}, route{})
}

func (w *workspace) startPrimary(p projects.Project, ch *session, send bool) {
	q := rpc.Request{Op: "start", Project: p.ID, Agent: ch.agent.Peek()}
	if send {
		q.Text = ch.draft.Peek()
	}
	w.change("启动 "+agentNames[q.Agent], q, route{})
}

func (w *workspace) requirements(p projects.Project) {
	ui.Column().Style(s.Width(268), s.NoShrink(true), s.Padding(18), s.Gap(16), s.Background(s.Palette.Surface)).Children(func() {
		ui.Row().Children(func() {
			ui.Text(fmt.Sprintf("需求  ·  %d", len(p.Features))).Style(label, flex)
			ui.Button("新增需求").OnClick(func() { w.show(route{page: editFeature}) })
		})
		ui.ScrollView().Style(flex, s.Gap(8)).Children(func() {
			if len(p.Features) == 0 {
				ui.Text("暂无需求").Style(muted)
			}
			for _, f := range p.Features {
				nav(f.Title, false, func() { w.show(route{page: details, feature: f.ID}) })
			}
		})
	})
}
