package server

import (
	"strings"
	"testing"

	"github.com/Kayphoon/SuperIU/internal/harness"
	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
)

func assistantDesk(t *testing.T) (*desk, projects.Project) {
	t.Helper()
	s, f, p := liveServer(t)
	if err := s.store.EnsureHome(); err != nil {
		t.Fatal(err)
	}
	home, ok := s.store.Snapshot().Home()
	if !ok {
		t.Fatal("missing assistant")
	}
	s.startForTest(t, home.ID, "pi", "")
	return &desk{T: t, s: s, f: f, project: p}, s.project(home.ID)
}

func TestAssistantCommands(t *testing.T) {
	d, home := assistantDesk(t)
	s := d.s
	lead := func(event, item string) rpc.Response {
		return d.lead("pane-pi", rpc.Request{Event: event, Item: item, Limit: 1})
	}
	for _, q := range []rpc.Request{
		{Op: "start", Agent: "codex", Title: "任务"}, {Op: "start", Agent: "codex", Feature: "f"},
		{Op: "archive", Archived: true}, {Op: "pin", Pinned: true}, {Op: "addFeature", Title: "任务"},
		{Op: "setStatus", Feature: "f", Status: "done"},
	} {
		q.Project = home.ID
		if out := s.call(q); out.Error == "" {
			t.Fatal(q, out)
		}
	}
	for _, event := range []string{"start", "send"} {
		if out := lead(event, "1"); !strings.Contains(out.Error, "lead tell") {
			t.Fatal(out)
		}
	}
	if len(d.f.specs) != 1 || !d.f.specs[0].Lead || d.f.specs[0].Root != home.Root {
		t.Fatal(d.f.specs)
	}
	if out := d.lead("pane-pi", rpc.Request{Event: "remember", Text: "发版前先问"}); out.Error != "" || !strings.Contains(s.project(home.ID).Memory, "发版前先问") || d.state().Memory != "" {
		t.Fatal(out)
	}
	if out := lead("read", "P"); !strings.Contains(out.Error, "还没有主对话") {
		t.Fatal(out)
	}
	if out := lead("status", ""); !strings.Contains(out.Text, "没有未完成") {
		t.Fatal(out)
	}
	s.startForTest(t, d.project, "claude", "")
	d.show("pane-claude", idle)
	for _, q := range []rpc.Request{{Event: "projects"}, {Event: "tell", Item: "p", Text: "目标"}, {Event: "status", Item: "x"}} {
		if out := d.lead("pane-claude", q); !strings.Contains(out.Error, "只有 SuperIU 助手") {
			t.Fatal(q, out)
		}
	}
	d.call(rpc.Request{Op: "addFeature", Title: "普通"})
	d.call(rpc.Request{Op: "start", Title: "有选择", Agent: "codex"})
	d.show("pane-codex", harness.Observation{Program: "blocked"})
	done := d.call(rpc.Request{Op: "addFeature", Title: "已交付"}).ID
	d.call(rpc.Request{Op: "setStatus", Feature: done, Status: "done"})
	archived := d.call(rpc.Request{Op: "addFeature", Title: "旧任务"}).ID
	d.call(rpc.Request{Op: "archiveFeature", Feature: archived, Archived: true})
	other, err := s.store.Create("p#1", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s.startForTest(t, other, "agy", "")
	if out := s.call(rpc.Request{Op: "start", Project: other, Agent: "codex", Title: "另一件"}); out.Error != "" {
		t.Fatal(out.Error)
	}
	list := lead("projects", "").Text
	if strings.Count(list, "\n") != 1 || !strings.Contains(list, "p：Claude Code 空闲，待开始 1，进行中 1，待验收 0，已完成 1，等用户决定 1，未停止") || !strings.Contains(list, "p#1：") {
		t.Fatal(list)
	}
	status := lead("status", "").Text
	if !strings.HasPrefix(status, "## p\n#1 进行中：有选择") || !strings.Contains(status, "普通\n\n## p#1\n") || !strings.Contains(status, "另一件") || strings.Contains(status, "已交付") || strings.Contains(status, "旧任务") {
		t.Fatal(status)
	}
	if got := lead("status", "P").Text; !strings.Contains(got, "已交付") || got != d.lead("pane-claude", rpc.Request{Event: "status"}).Text {
		t.Fatal(got)
	}
	d.f.pages["pane-claude"] = []harness.Message{{Role: "user", Text: "用户的话"}, {Role: "assistant", Text: "甲"}}
	d.f.pages["pane-agy"] = []harness.Message{{Role: "assistant", Text: "乙"}}
	d.f.pages["pane-codex2"] = []harness.Message{{Role: "assistant", Text: "丙"}}
	for item, want := range map[string]string{"P": "甲", "P#1": "乙", "p#1#1": "丙"} {
		if out := lead("read", item); out.Text != "回复："+want {
			t.Fatal(item, out)
		}
	}
	if out := lead("read", "p#9"); !strings.Contains(out.Error, "编号") {
		t.Fatal(out)
	}
	for _, event := range []string{"read", "stop", "tell", "status"} {
		if out := lead(event, "不存在"); !strings.Contains(out.Error, "现有项目：p、p#1") {
			t.Fatal(out)
		}
	}
	d.show("pane-claude", working)
	if out := lead("stop", "P"); out.Error != "" || d.state().Held != "user" || strings.Join(d.f.keys, ",") != "interrupt pane-claude" || !strings.Contains(lead("projects", "").Text, "已停止") {
		t.Fatal(out, d.state(), d.f.keys)
	}
	if err := s.store.Archive(other, true); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(lead("projects", "").Text, "p#1") || strings.Contains(lead("status", "").Text, "另一件") {
		t.Fatal("archived project still listed")
	}
	if _, err := s.store.Create(home.Name, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if out := lead("status", home.Name); out.Text != "还没有任务。" {
		t.Fatal(out)
	}
}

func TestAssistantBrief(t *testing.T) {
	d, home := assistantDesk(t)
	d.project = home.ID
	d.call(rpc.Request{Op: "update", Name: "改名", Instructions: "总用中文", Memory: "喜欢简洁"})
	d.f.pages["pane-pi"] = []harness.Message{{Role: "assistant", Text: "上次进展"}}
	next := d.call(rpc.Request{Op: "switchLead", Agent: "claude"}).ID
	d.show("pane-claude", idle)
	d.call(rpc.Request{Op: "send", Thread: next, Text: "现在怎么样"})
	if p := d.state(); p.Name != home.Name || p.PrimaryID != next || !p.Lead().Briefed || !d.f.specs[1].Lead {
		t.Fatal(p)
	}
	brief := d.last()
	for _, want := range []string{"你是 SuperIU 助手", "不凭记忆", "不替用户", "新增项目", "上次进展", "总用中文", "喜欢简洁", "p：还没有主对话", "lead projects", "lead status", "lead tell", "lead read", "lead stop", "lead remember"} {
		if !strings.Contains(brief, want) || strings.Contains(brief, "lead start") {
			t.Fatal(want, brief)
		}
	}
}

func TestTell(t *testing.T) {
	for _, agent := range []string{"", "codex"} {
		t.Run("start-"+agent, func(t *testing.T) {
			d, _ := assistantDesk(t)
			q := rpc.Request{Event: "tell", Item: "P", Agent: agent, RequestID: "first", Text: "一件事\n说清楚"}
			want := "claude"
			if agent != "" {
				q.Model, q.Effort, want = "gpt-6.3-astra", "high", agent
			}
			for range 2 {
				if out := d.lead("pane-pi", q); out.Error != "" {
					t.Fatal(out)
				}
			}
			if len(d.f.specs) != 2 || len(d.f.sent) != 0 {
				t.Fatal(d.f.specs, d.f.sent)
			}
			if spec := d.f.specs[1]; !spec.Lead || spec.Agent != want || spec.Model != q.Model || spec.Effort != q.Effort {
				t.Fatal(spec)
			}
			p := d.state()
			main, ok := p.Thread(p.PrimaryID)
			if !ok || len(p.Asks) != 1 || p.Asks[0].ID != q.RequestID || p.Asks[0].At <= 0 || p.Asks[0].Text != q.Text || p.Asks[0].Done || len(main.Queue) != 1 || main.Queue[0].State != "queued" || main.Queue[0].ID != q.RequestID || !strings.HasPrefix(main.Queue[0].Text, relayText(p.Asks[0])+"\n\n"+briefHead) || !p.Lead().Briefed {
				t.Fatal(p, main)
			}
			d.show(main.Pane, idle)
			d.s = New(d.s.store, d.f.runner())
			q.Retry = true
			if out := d.lead("pane-pi", q); out.Error != "" || len(d.f.specs) != 2 || len(d.state().Asks) != 1 || len(d.s.thread(main.ID).Queue) != 0 || len(d.f.sent) != 1 || d.last() != main.Queue[0].Text {
				t.Fatal(out, d.state(), d.f.history())
			}
		})
	}
}

func TestTellRefusalsAndBusyLead(t *testing.T) {
	d, home := assistantDesk(t)
	change := func(held, next string) {
		t.Helper()
		if err := d.s.store.Change(d.project, func(p *projects.Project) error {
			p.Held, p.NextID, p.Loops = held, next, 6
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	refuse := func(q rpc.Request, why string) {
		t.Helper()
		q.Event, q.Item = "tell", "p"
		if out := d.lead("pane-pi", q); !strings.Contains(out.Error, why) || len(d.state().Asks) != 0 || len(d.f.sent) != 0 {
			t.Fatal(q, out, d.state())
		}
	}
	q := rpc.Request{Text: "再做一件"}
	for _, held := range []string{"user", "loop"} {
		change(held, "")
		refuse(q, "继续")
	}
	change("", "switch")
	refuse(q, "切换")
	change("", "")
	refuse(rpc.Request{Agent: "bad", Text: "目标"}, "--agent")
	refuse(rpc.Request{Text: " "}, "转交")
	d.f.refuse = true
	refuse(q, "启动")
	d.f.refuse = false
	if len(d.f.specs) != 1 || len(d.state().ProjectThreads) != 0 {
		t.Fatal(d.f.specs, d.state())
	}
	main := d.s.startForTest(t, d.project, "claude", "")
	for _, extra := range []rpc.Request{{Text: "目标", Agent: "claude"}, {Text: "目标", Model: "m"}, {Text: "目标", Effort: "high"}} {
		refuse(extra, "已有主对话")
	}
	d.show("pane-claude", harness.Observation{Program: "blocked"})
	refuse(q, "选择或登录")
	d.show("pane-claude", harness.Observation{Ended: true})
	refuse(q, "恢复")
	d.show("pane-claude", working)
	q.Event, q.Item = "tell", "p"
	if out := d.lead("pane-pi", q); out.Error != "" || len(d.state().Asks) != 1 || len(d.s.thread(main).Queue) != 1 || d.state().Loops != 6 || len(d.f.sent) != 0 {
		t.Fatal(out, d.state())
	}
	d.s.settle()
	if len(d.f.sent) != 0 || len(d.s.thread(main).Queue) != 1 || d.state().Asks[0].Done {
		t.Fatal("relay entered a busy terminal", d.f.history(), d.state())
	}
	previous := settleMS
	settleMS = 10
	t.Cleanup(func() { settleMS = previous })
	d.show("pane-claude", finished("上一轮"))
	if len(d.f.sent) != 1 || d.state().Loops != 6 || len(d.s.thread(main).Queue) != 0 {
		t.Fatal(d.f.history(), d.state())
	}
	if d.state().Asks[0].Done || len(d.s.project(home.ID).Reports) != 0 {
		t.Fatal("reported the previous reply", d.state())
	}
	d.show("pane-claude", working)
	d.show("pane-claude", finished("新一轮"))
	reports := d.s.project(home.ID).Reports
	if !d.state().Asks[0].Done || len(reports) != 1 || len(reports[0].Items) != 1 || reports[0].Items[0].Text != "新一轮" {
		t.Fatal(reports, d.state())
	}
}

func TestTellRetryAfterRename(t *testing.T) {
	d, _ := assistantDesk(t)
	q := rpc.Request{Event: "tell", Item: "p", RequestID: "before-rename", Text: "目标"}
	if out := d.lead("pane-pi", q); out.Error != "" {
		t.Fatal(out)
	}
	d.call(rpc.Request{Op: "update", Name: "新名字"})
	id, err := d.s.store.Create("p", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	d.s = New(d.s.store, d.f.runner())
	q.Retry = true
	if out := d.lead("pane-pi", q); out.Error != "" || !strings.Contains(out.Text, "新名字") || len(d.state().Asks) != 1 || len(d.s.project(id).Asks) != 0 || len(d.f.specs) != 2 {
		t.Fatal(out, d.s.store.Snapshot())
	}
}
