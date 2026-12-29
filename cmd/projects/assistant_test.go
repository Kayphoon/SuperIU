package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Kayphoon/SuperIU/internal/harness"
	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func assistantFixture(t *testing.T) *fakeServer {
	t.Helper()
	now := time.Unix(1_000_000, 0).UnixMilli()
	return newFakeServer(t, projects.State{
		Active: "p1",
		Projects: []projects.Project{
			{
				ID: "home", Name: "SuperIU 助手", Home: true,
				Instructions: "先看全局再转交。", Memory: "默认用中文汇报。",
			},
			{
				ID: "p1", Name: "项目甲", Root: "/p1", PrimaryID: "l1", Pinned: true,
				ProjectThreads: []projects.Thread{{ID: "l1", Agent: "claude"}},
				Features: []projects.Feature{
					{ID: "f1", Title: "登录限流", Status: "review", UpdatedAt: now, Threads: []projects.Thread{{ID: "t1", N: 1, Agent: "codex"}}},
				},
			},
			{
				ID: "p2", Name: "项目乙", Root: "/p2", PrimaryID: "l2",
				ProjectThreads: []projects.Thread{{ID: "l2", Agent: "codex"}},
			},
		},
	}, map[string]rpc.Live{
		"l1": {Thread: "l1", State: "idle", Size: 1},
		"l2": {Thread: "l2", State: "idle", Size: 1},
		"t1": {Thread: "t1", State: "done"},
	})
}

func TestAssistantDefaultAndEmptyProjects(t *testing.T) {
	// With assistant, default page is assistant even if Active is a regular project.
	s := assistantFixture(t)
	s.messages["l1"] = []harness.Message{{ID: "m1", Role: "assistant", Text: "项目甲已就绪", At: 1}}
	tt := openTestUI(t, s, 1360, 860)
	waitText(t, tt, "有什么要做的，直接说")

	// Without assistant, default page is Active project as before.
	sNoHome := newFakeServer(t, projects.State{
		Active: "p1",
		Projects: []projects.Project{
			{ID: "p1", Name: "项目甲", Root: "/p1", PrimaryID: "l1", ProjectThreads: []projects.Thread{{ID: "l1", Agent: "claude"}}},
		},
	}, map[string]rpc.Live{"l1": {Thread: "l1", State: "idle", Size: 1}})
	sNoHome.messages["l1"] = []harness.Message{{ID: "m1", Role: "assistant", Text: "项目甲已就绪", At: 1}}
	ttNoHome := openTestUI(t, sNoHome, 1360, 860)
	waitText(t, ttNoHome, "项目甲已就绪")
	if _, ok := ttNoHome.Find("SuperIU 助手"); ok {
		t.Fatal("assistant row should not appear without Home project")
	}

	// Only assistant, no regular projects: opens assistant page, not createProject.
	sOnlyHome := newFakeServer(t, projects.State{
		Projects: []projects.Project{{ID: "home", Name: "SuperIU 助手", Home: true}},
	}, nil)
	ttOnly := openTestUI(t, sOnlyHome, 1360, 860)
	waitText(t, ttOnly, "有什么要做的，直接说")
	if ttOnly.HasExactText("添加 dev 项目") {
		t.Fatal("should not jump directly to createProject when assistant exists")
	}
	mustClick(t, ttOnly, "新增项目")
	waitText(t, ttOnly, "添加 dev 项目")
}

func TestAssistantExcludedFromCountsAndNoTaskPane(t *testing.T) {
	var projs []projects.Project
	projs = append(projs, projects.Project{ID: "home", Name: "SuperIU 助手", Home: true})
	for i := 1; i <= 8; i++ {
		projs = append(projs, projects.Project{
			ID: fmt.Sprintf("p%d", i), Name: fmt.Sprintf("项目%d", i), Root: fmt.Sprintf("/p%d", i),
			PrimaryID: fmt.Sprintf("l%d", i), ProjectThreads: []projects.Thread{{ID: fmt.Sprintf("l%d", i), Agent: "claude"}},
		})
	}
	s := newFakeServer(t, projects.State{Active: "p1", Projects: projs}, nil)
	tt := openTestUI(t, s, 1360, 860)
	waitText(t, tt, "有什么要做的，直接说")
	if tt.HasExactText("显示全部") {
		t.Fatal("assistant must not be counted toward the 8-project limit")
	}
	if _, ok := tt.Find("任务栏"); ok {
		t.Fatal("assistant page must not show task pane toggle")
	}
	if tt.HasExactText("手动新建") {
		t.Fatal("assistant page must not show task pane")
	}

	// Switch to regular project: task pane is open by default.
	mustClick(t, tt, "项目1")
	waitText(t, tt, "手动新建")
	mustClick(t, tt, "收起任务栏")
	waitCond(t, tt, "task pane closed", func() bool { return !tt.HasExactText("手动新建") })

	// Switch to assistant and back: task pane remains closed.
	mustClick(t, tt, "SuperIU 助手")
	waitText(t, tt, "有什么要做的，直接说")
	mustClick(t, tt, "项目1")
	waitText(t, tt, "任务栏")
	if tt.HasExactText("手动新建") {
		t.Fatal("task pane state should be preserved when switching via assistant")
	}
}

func TestAssistantSettingsSave(t *testing.T) {
	s := assistantFixture(t)
	tt := openTestUI(t, s, 1360, 860)
	waitText(t, tt, "有什么要做的，直接说")
	mustClick(t, tt, "项目更多")
	if err := tt.ChooseMenuItem("助手设置"); err != nil {
		t.Fatal(err)
	}
	waitText(t, tt, "助手设置")
	if tt.HasExactText("项目名称") || tt.HasExactText("派工规则") || tt.HasExactText("归档项目") {
		t.Fatalf("unexpected project fields in assistant settings: %q", tt.Texts())
	}
	mustClick(t, tt, "指令")
	tt.Type("只问关键进展")
	mustClick(t, tt, "记忆")
	tt.Type("保留上下文")
	mustClick(t, tt, "保存设置")
	waitText(t, tt, "有什么要做的，直接说")
	calls := s.callsOf("update")
	if len(calls) != 1 || calls[0].Project != "home" || calls[0].Dispatch != "" {
		t.Fatalf("unexpected update call: %+v", calls)
	}
}

func TestAssistantExamplesFillNotSend(t *testing.T) {
	s := assistantFixture(t)
	tt := openTestUI(t, s, 1360, 860)
	waitText(t, tt, "1 件等你批阅")
	mustClick(t, tt, "各个项目现在进展怎么样")
	waitText(t, tt, "各个项目现在进展怎么样")
	if len(s.callsOf("start")) != 0 {
		t.Fatal("clicking example must not send")
	}
	// Clicking second example must not overwrite non-empty draft.
	mustClick(t, tt, "有什么在等我定")
	if !tt.HasExactText("各个项目现在进展怎么样") {
		t.Fatal("second example overwrote existing draft")
	}
	mustClick(t, tt, "1 件等你批阅")
	waitText(t, tt, "登录限流")
}

func TestAssistantRelayReportAndAsks(t *testing.T) {
	now := time.Unix(1_000_000, 0).UnixMilli()
	s := newFakeServer(t, projects.State{
		Active: "p1",
		Projects: []projects.Project{
			{
				ID: "home", Name: "SuperIU 助手", Home: true, PrimaryID: "h1",
				ProjectThreads: []projects.Thread{{ID: "h1", Agent: "claude"}},
				Reports: []projects.Report{{
					ID: "r1", At: now + 5000, Sent: true,
					Items: []projects.Result{
						{Project: "p1", Thread: "l1", Title: "项目甲", N: 0, Text: "已完成"},
						{Project: "p5", Thread: "l5", Title: "项目戊", N: 0, Text: "已归档"},
					},
				}},
			},
			{
				ID: "p1", Name: "项目甲", Root: "/p1", PrimaryID: "l1",
				ProjectThreads: []projects.Thread{{ID: "l1", Agent: "claude"}},
				Asks: []projects.Ask{
					{ID: "a1", At: now + 2000, Text: "检查限流阈值"},
					{ID: "a2", At: now + 2100, Text: "顺便看下日志"},
				},
			},
			{
				ID: "p2", Name: "项目乙", Root: "/p2", PrimaryID: "l2", Held: "user",
				ProjectThreads: []projects.Thread{{ID: "l2", Agent: "codex"}},
				Asks:           []projects.Ask{{ID: "a3", At: now + 2500, Text: "补齐单测"}},
			},
			{
				ID: "p3", Name: "项目丙", Root: "/p3", PrimaryID: "l3",
				ProjectThreads: []projects.Thread{{ID: "l3", Agent: "pi"}},
				Asks:           []projects.Ask{{ID: "a4", At: now + 3000, Text: "跑通构建"}},
			},
			{
				ID: "p4", Name: "项目丁", Root: "/p4", PrimaryID: "l4",
				ProjectThreads: []projects.Thread{{ID: "l4", Agent: "agy"}},
				Asks:           []projects.Ask{{ID: "a5", At: now + 3500, Text: "整理文档", Done: true}},
			},
			{
				ID: "p5", Name: "项目戊", Root: "/p5", PrimaryID: "l5", Archived: true,
				ProjectThreads: []projects.Thread{{ID: "l5", Agent: "claude"}},
				Asks:           []projects.Ask{{ID: "a6", At: now + 3800, Text: "旧任务"}},
			},
		},
	}, map[string]rpc.Live{
		"h1": {Thread: "h1", State: "idle", Size: 1},
		"l1": {Thread: "l1", State: "needs_you", Ask: &harness.Ask{ID: "q1", Question: "选阈值"}},
		"l2": {Thread: "l2", State: "idle", Size: 1},
		"l3": {Thread: "l3", State: "working", Step: "编译中"},
		"l4": {Thread: "l4", State: "idle", Size: 1},
	})
	s.messages["h1"] = []harness.Message{
		{ID: "m1", Role: "user", Text: "帮我问下各项目进度", At: now + 1000},
		{ID: "m2", Role: "user", Kind: "report", Text: "[SuperIU 回报 r1]\n项目甲已完成。", At: now + 5000},
	}
	s.messages["l1"] = []harness.Message{
		{ID: "lm1", Role: "user", Kind: "relay", Title: "SuperIU 助手", Text: "请检查限流阈值", At: now + 2000},
	}

	tt := openTestUI(t, s, 1360, 860)
	waitText(t, tt, "项目回报：项目甲、项目戊")
	if tt.HasText("#0") {
		t.Fatalf("project report must not contain #0: %q", tt.Texts())
	}
	for _, want := range []string{"需要你", "已暂停", "进行中", "已回报", "已归档"} {
		if !tt.HasExactText(want) {
			t.Fatalf("missing ask status %q in %q", want, tt.Texts())
		}
	}
	// Two asks for p1 must not be merged.
	if !tt.HasExactText("检查限流阈值") || !tt.HasExactText("顺便看下日志") {
		t.Fatalf("expected 2 separate ask rows for p1, got %q", tt.Texts())
	}
	// Archived ask row must not navigate on click.
	mustClick(t, tt, "转给 项目戊")
	if !tt.HasExactText("项目回报：项目甲、项目戊") {
		t.Fatal("clicking archived ask row must not navigate")
	}

	// Expand report and verify open buttons (archived p5 omitted).
	mustClick(t, tt, "项目回报：项目甲、项目戊")
	waitText(t, tt, "打开 项目甲")
	if tt.HasExactText("打开 项目戊") {
		t.Fatal("archived project must not have open button in report")
	}
	mustClick(t, tt, "打开 项目甲")
	waitText(t, tt, "SuperIU 助手转来")
	waitText(t, tt, "请检查限流阈值")
}

func TestSidebarPinOrderMenuAndOverflow(t *testing.T) {
	var projs []projects.Project
	projs = append(projs, projects.Project{ID: "home", Name: "SuperIU 助手", Home: true})
	for i := 1; i <= 11; i++ {
		pinned := i >= 3 // 9 pinned projects (p03..p11), 2 unpinned (p01, p02)
		projs = append(projs, projects.Project{
			ID: fmt.Sprintf("p%02d", i), Name: fmt.Sprintf("项目%02d", i), Root: fmt.Sprintf("/p%02d", i),
			Pinned: pinned, PrimaryID: fmt.Sprintf("l%02d", i),
			ProjectThreads: []projects.Thread{{ID: fmt.Sprintf("l%02d", i), Agent: "claude"}},
		})
	}
	s := newFakeServer(t, projects.State{Projects: projs}, nil)
	tt := openTestUI(t, s, 1360, 860)
	waitText(t, tt, "项目11")
	if !tt.HasExactText("显示全部") {
		t.Fatal("expected 显示全部 for unpinned overflow projects")
	}
	// All 9 pinned projects must be visible without clicking 显示全部.
	for i := 3; i <= 11; i++ {
		if _, ok := tt.Find(fmt.Sprintf("项目%02d", i)); !ok {
			t.Fatalf("pinned project%02d should never be collapsed", i)
		}
	}
	// Unpinned p01, p02 are collapsed until 显示全部.
	if _, ok := tt.Find("项目01"); ok {
		t.Fatal("unpinned project01 should be collapsed when >8 projects")
	}

	// Unpin p03 via context menu.
	tt.RightClick("项目03")
	if err := tt.ChooseMenuItem("取消置顶"); err != nil {
		t.Fatal(err)
	}
	waitCond(t, tt, "unpin call", func() bool { return len(s.callsOf("pin")) == 1 })
	if got := s.callsOf("pin")[0]; got.Project != "p03" || got.Pinned {
		t.Fatalf("unexpected pin request: %+v", got)
	}

	// Show all and pin p01 via context menu.
	mustClick(t, tt, "显示全部")
	waitText(t, tt, "项目01")
	tt.RightClick("项目01")
	if err := tt.ChooseMenuItem("置顶"); err != nil {
		t.Fatal(err)
	}
	waitCond(t, tt, "pin call", func() bool { return len(s.callsOf("pin")) == 2 })
	if got := s.callsOf("pin")[1]; got.Project != "p01" || !got.Pinned {
		t.Fatalf("unexpected pin request: %+v", got)
	}
}

func TestInboxAssistantNeedsYou(t *testing.T) {
	s := newFakeServer(t, projects.State{
		Projects: []projects.Project{
			{ID: "home", Name: "SuperIU 助手", Home: true, PrimaryID: "h1", ProjectThreads: []projects.Thread{{ID: "h1", Agent: "claude"}}},
		},
	}, map[string]rpc.Live{
		"h1": {Thread: "h1", State: "needs_you", Ask: &harness.Ask{ID: "q1", Question: "先做哪个项目？"}, Since: 1000},
	})
	tt := openTestUI(t, s, 1360, 860)
	waitText(t, tt, "先做哪个项目？")
	mustClick(t, tt, "任务")
	waitText(t, tt, "等你批阅")
	if tt.HasExactText("主对话") {
		t.Fatal("assistant in inbox must not show duplicate 主对话 title")
	}
	tt.RightClick("先做哪个项目？")
	if err := tt.ChooseMenuItem("打开 SuperIU 助手"); err != nil {
		t.Fatal(err)
	}
	waitText(t, tt, "就这样做")
}

func TestAgentPopoverFourPlacesAndBehavior(t *testing.T) {
	now := time.Unix(1_000_000, 0).UnixMilli()
	s := newFakeServer(t, projects.State{
		Active: "p1",
		Projects: []projects.Project{
			{ID: "home", Name: "SuperIU 助手", Home: true},
			{
				ID: "p1", Name: "项目甲", Root: "/p1", PrimaryID: "l1",
				ProjectThreads: []projects.Thread{
					{ID: "l0", Agent: "pi", Model: "p-model", Effort: "low"},
					{ID: "l1", Agent: "claude", Model: "opus", Effort: "high"},
				},
				Leads: []projects.Lead{
					{Thread: "l0", At: now - 60_000},
					{Thread: "l1", At: now - 10_000, Soft: true},
				},
				Features: []projects.Feature{
					{ID: "f_todo", Title: "待分配任务", Status: "todo", UpdatedAt: now},
				},
			},
			{ID: "p2", Name: "项目乙", Root: "/p2"},
		},
	}, map[string]rpc.Live{
		"l1": {Thread: "l1", State: "idle", Size: 1},
	})
	s.messages["l1"] = []harness.Message{{ID: "m1", Role: "assistant", Text: "你好", At: now}}
	s.messages["l0"] = []harness.Message{{ID: "m0", Role: "assistant", Text: "旧对话", At: now - 60_000}}

	// 1. Assistant firstWords: open popover, pick codex + model + effort, start sends them.
	tt := openTestUI(t, s, 1360, 860)
	waitText(t, tt, "有什么要做的，直接说")
	mustClick(t, tt, "Claude Code")
	waitText(t, tt, "模型")
	mustClick(t, tt, "Codex")
	mustClick(t, tt, "模型")
	tt.Type("gpt-5")
	// Esc closes popover without leaving page.
	tt.Key(0, ui.KeyEscape)
	waitGone(t, tt, "模型")
	if !tt.HasExactText("有什么要做的，直接说") {
		t.Fatal("Esc should close popover first")
	}
	mustClick(t, tt, "消息草稿")
	tt.Type("开始干活")
	mustClick(t, tt, "发送")
	waitCond(t, tt, "start call", func() bool { return len(s.callsOf("start")) == 1 })
	waitGone(t, tt, "正在启动…")
	if got := s.callsOf("start")[0]; got.Agent != "codex" || got.Model != "gpt-5" {
		t.Fatalf("start = %+v, want codex/gpt-5", got)
	}

	// 2. Regular project firstWords: open popover works.
	mustClick(t, tt, "项目乙")
	waitText(t, tt, "说目标，主对话来拆")
	mustClick(t, tt, "Claude Code")
	waitText(t, tt, "模型")
	tt.Key(0, ui.KeyEscape)
	waitGone(t, tt, "模型")

	// 3. Regular project with existing lead: unchanged hides 换过去; changed shows 换过去; busy disables; previous leads switch.
	mustClick(t, tt, "项目甲")
	waitText(t, tt, "你好")
	mustClick(t, tt, "Claude Code · opus · high")
	waitText(t, tt, "模型")
	if tt.HasExactText("换过去") {
		t.Fatal("换过去 must not appear when selection matches current lead")
	}
	if !tt.HasExactText("这个 agent 只靠说明约束。") {
		t.Fatal("expected soft constraint notice in popover")
	}
	if _, ok := tt.Find("接着上次的 Pi · p-model · low"); !ok {
		t.Fatal("expected previous lead with full engineText label")
	}
	mustClick(t, tt, "Codex")
	waitText(t, tt, "换过去")
	// Busy disables 换过去.
	s.push(func() { s.live["l1"] = rpc.Live{Thread: "l1", State: "working", Step: "跑测试"} })
	waitText(t, tt, "这一轮停下后才能换。")
	s.push(func() { s.live["l1"] = rpc.Live{Thread: "l1", State: "idle", Size: 1} })
	waitText(t, tt, "线程照常跑，回报送给新的主对话。")
	mustClick(t, tt, "换过去")
	waitCond(t, tt, "switchLead", func() bool { return len(s.callsOf("switchLead")) == 1 })
	waitGone(t, tt, "切换主对话…")
	waitGone(t, tt, "模型")
	if got := s.callsOf("switchLead")[0]; got.Agent != "codex" || got.Model != "opus" || got.Effort != "high" {
		t.Fatalf("switchLead = %+v", got)
	}

	// Switch to previous lead.
	mustClick(t, tt, "Claude Code · opus · high")
	waitText(t, tt, "接着以前的")
	mustClick(t, tt, "接着上次的 Pi · p-model · low")
	waitCond(t, tt, "switchLead thread", func() bool { return len(s.callsOf("switchLead")) == 2 })
	waitGone(t, tt, "切换主对话…")
	waitGone(t, tt, "模型")
	if got := s.callsOf("switchLead")[1]; got.Thread != "l0" {
		t.Fatalf("switchLead prev = %+v", got)
	}

	// 4. Task assign card: open popover works, Esc closes popover without closing task pane.
	mustClick(t, tt, "待分配任务")
	waitText(t, tt, "交给谁做")
	mustClick(t, tt, "Claude Code")
	waitText(t, tt, "模型")
	tt.Key(0, ui.KeyEscape)
	waitGone(t, tt, "模型")
	if !tt.HasExactText("交给谁做") {
		t.Fatal("Esc should close popover before task pane")
	}

	// 5. At 760 width, popover stays inside window bounds.
	tt.Resize(760, 860)
	mustClick(t, tt, "Claude Code · opus · high")
	waitText(t, tt, "模型")
	r, ok := tt.Find("模型")
	if !ok || r.X < 0 || r.X+r.W > 760 {
		t.Fatalf("popover out of 760 bounds: %+v", r)
	}
}

func TestQueuedRelayShowsHeader(t *testing.T) {
	now := time.Unix(1_000_000, 0).UnixMilli()
	s := newFakeServer(t, projects.State{
		Active: "p1",
		Projects: []projects.Project{
			{ID: "home", Name: "SuperIU 助手", Home: true},
			{
				ID: "p1", Name: "项目甲", Root: "/p1", PrimaryID: "l1",
				ProjectThreads: []projects.Thread{{ID: "l1", Agent: "claude"}},
				Asks:           []projects.Ask{{ID: "ask1", At: now, Text: "请跑测试"}},
			},
		},
	}, map[string]rpc.Live{
		"l1": {Thread: "l1", State: "working", Queue: []projects.Outgoing{{ID: "ask1", Text: "请跑一下全部单测", State: "queued"}}},
	})
	s.messages["l1"] = []harness.Message{{ID: "m1", Role: "assistant", Text: "在忙", At: now}}
	tt := openTestUI(t, s, 1360, 860)
	waitText(t, tt, "项目甲")
	mustClick(t, tt, "项目甲")
	waitText(t, tt, "SuperIU 助手转来")
	waitText(t, tt, "请跑一下全部单测")
}

func TestAssistantScreenshots(t *testing.T) {
	bothModes(t, func(t *testing.T, mode string, opt ui.TesterOptions) {
		now := time.Unix(1_000_000, 0).UnixMilli()
		s := newFakeServer(t, projects.State{
			Active: "p1",
			Projects: []projects.Project{
				{
					ID: "home", Name: "SuperIU 助手", Home: true,
					Instructions: "先看全局再转交。", Memory: "默认用中文汇报。",
				},
				{
					ID: "p1", Name: "前端改版", Root: "/web", PrimaryID: "l1", Pinned: true,
					ProjectThreads: []projects.Thread{
						{ID: "l0", Agent: "pi"},
						{ID: "l1", Agent: "claude", Model: "opus", Effort: "high"},
					},
					Leads: []projects.Lead{
						{Thread: "l0", At: now + 500},
						{Thread: "l1", At: now + 1500},
					},
					Features: []projects.Feature{
						{ID: "f1", Title: "导航栏样式", Status: "review", UpdatedAt: now, Threads: []projects.Thread{{ID: "t1", N: 1, Agent: "codex", Parent: "l1", CreatedAt: now + 1800}}},
						{ID: "f2", Title: "补齐单测", Status: "todo", UpdatedAt: now},
					},
				},
				{
					ID: "p2", Name: "接口网关", Root: "/api", PrimaryID: "l2", Pinned: true,
					ProjectThreads: []projects.Thread{{ID: "l2", Agent: "codex"}},
				},
				{
					ID: "p3", Name: "文档站点", Root: "/docs", PrimaryID: "l3",
					ProjectThreads: []projects.Thread{{ID: "l3", Agent: "pi"}},
				},
			},
		}, map[string]rpc.Live{
			"l1": {Thread: "l1", State: "idle", Size: 1},
			"l2": {Thread: "l2", State: "idle", Size: 1},
			"l3": {Thread: "l3", State: "idle", Size: 1},
			"t1": {Thread: "t1", State: "done"},
		})

		// 1. 助手首页
		tt := openTestUI(t, s, 1360, 860, opt)
		waitText(t, tt, "有什么要做的，直接说")
		saveShot(t, tt, "assistant-"+mode+"-1360-first")

		// 2. 首页菜单打开
		mustClick(t, tt, "Claude Code")
		waitText(t, tt, "模型")
		saveShot(t, tt, "assistant-"+mode+"-1360-first-menu")
		tt.Key(0, ui.KeyEscape)
		waitGone(t, tt, "模型")

		// 3. 有对话时菜单打开并选了别的 agent
		s.messages["h1"] = []harness.Message{
			{ID: "m1", Role: "user", Text: "帮我安排前端改版、接口网关和文档站点的任务", At: now + 1000},
			{ID: "m2", Role: "assistant", Text: "好的，我把三件事分别转给对应项目：", At: now + 1500},
			{ID: "m3", Role: "user", Kind: "report", Text: "[SuperIU 回报 r1]\n文档站点已完成构建。", At: now + 4000},
		}
		s.messages["l0"] = []harness.Message{
			{ID: "lm0", Role: "user", Text: "先看看导航栏", At: now + 600},
		}
		s.messages["l1"] = []harness.Message{
			{ID: "lm1", Role: "user", Kind: "relay", Title: "SuperIU 助手", Text: "请确认导航栏配色方案", At: now + 2000},
			{ID: "lm2", Role: "assistant", Text: "我有两个配色方案，等你确认。", At: now + 2500},
		}
		s.push(func() {
			s.version++
			s.state.Projects[0].PrimaryID = "h1"
			s.state.Projects[0].ProjectThreads = []projects.Thread{{ID: "h1", Agent: "claude"}}
			s.state.Projects[0].Reports = []projects.Report{{
				ID: "r1", At: now + 4000, Sent: true,
				Items: []projects.Result{{Project: "p3", Thread: "l3", Title: "文档站点", N: 0, Text: "已完成构建"}},
			}}
			s.state.Projects[1].Asks = []projects.Ask{{ID: "a1", At: now + 2000, Text: "确认导航栏配色方案"}}
			s.state.Projects[2].Asks = []projects.Ask{{ID: "a2", At: now + 2200, Text: "压测限流接口"}}
			s.state.Projects[3].Asks = []projects.Ask{{ID: "a3", At: now + 2400, Text: "发布新版文档", Done: true}}
			s.live["h1"] = rpc.Live{Thread: "h1", State: "idle", Size: 1}
			s.live["l1"] = rpc.Live{Thread: "l1", State: "needs_you", Ask: &harness.Ask{ID: "q1", Question: "用哪个方案？"}}
			s.live["l2"] = rpc.Live{Thread: "l2", State: "working", Step: "跑压测"}
		})
		waitText(t, tt, "项目回报：文档站点")
		mustClick(t, tt, "Claude Code")
		waitText(t, tt, "模型")
		mustClick(t, tt, "Codex")
		waitText(t, tt, "换过去")
		saveShot(t, tt, "assistant-"+mode+"-1360-chat-menu")

		// 4. 760 宽菜单打开
		tt.Resize(760, 860)
		saveShot(t, tt, "assistant-"+mode+"-760-menu")
		tt.Key(0, ui.KeyEscape)
		waitGone(t, tt, "模型")

		// 4b. 彩色模式：菜单打开 & 设置浮层打开
		tt.Resize(1360, 860)
		mustClick(t, tt, "设置")
		waitText(t, tt, "agent 图标")
		mustClick(t, tt, "彩色")
		saveShot(t, tt, "assistant-"+mode+"-1360-settings")
		tt.Key(0, ui.KeyEscape)
		waitGone(t, tt, "agent 图标")
		mustClick(t, tt, "Claude Code")
		waitText(t, tt, "模型")
		saveShot(t, tt, "assistant-"+mode+"-1360-chat-menu-color")
		tt.Key(0, ui.KeyEscape)
		waitGone(t, tt, "模型")

		// 5. 项目对话带派工行和“接手”分隔线
		tt.Resize(1360, 860)
		mustClick(t, tt, "前端改版")
		waitText(t, tt, "SuperIU 助手转来")
		waitText(t, tt, "接手")
		saveShot(t, tt, "assistant-"+mode+"-1360-project-dispatch")

		// 6. 任务页“交给谁做”
		mustClick(t, tt, "补齐单测")
		waitText(t, tt, "交给谁做")
		saveShot(t, tt, "assistant-"+mode+"-1360-assign")

		// 7. 四个 agent 图标放大核对图（96、32、16、14）
		it := openIconSheet(t, opt)
		waitText(t, it, "Claude Code")
		saveShot(t, it, "agent-icons-"+mode)
	})
}

func openIconSheet(t *testing.T, opt ui.TesterOptions) *ui.Tester {
	t.Helper()
	it := ui.NewTesterWith(func() {
		theme(ui.Current())
		vbox(s.Width(s.Fill), s.Height(s.Fill), s.Padding(sp24), s.Gap(sp16), s.Background(colorBg)).Children(func() {
			for _, ag := range agents {
				hbox(s.Gap(sp24), s.Align(s.Center)).Children(func() {
					ui.Text(agentNames[ag]).Style(typeUIStrong, s.Width(110))
					for _, sz := range []float32{96, 32, 16, 14} {
						agentIconMode(ag, sz, colorSoft, false)
					}
					for _, sz := range []float32{96, 32, 16, 14} {
						agentIconMode(ag, sz, colorSoft, true)
					}
				})
			}
		})
	}, 1100, 560, opt)
	t.Cleanup(it.Close)
	return it
}

func TestAgentIconsDistinctAndNotTerminal(t *testing.T) {
	seen := map[*ui.SVG]string{}
	for _, ag := range agents {
		svg := agentSVG(ag)
		if svg == icoTerminal {
			t.Fatalf("agent %q fell back to terminal icon", ag)
		}
		if ag == "agy-acp" {
			if svg != icoAgentAgy {
				t.Fatalf("agent %q svg = %v, want icoAgentAgy", ag, svg)
			}
			continue
		}
		if prev, dup := seen[svg]; dup {
			t.Fatalf("agent %q shares icon with %q", ag, prev)
		}
		seen[svg] = ag
	}
	// All four color icons are loaded and distinct.
	colorSVGs := map[*ui.SVG]string{
		icoAgentClaudeColor: "claude",
		icoAgentCodexColor:  "codex",
		icoAgentPiColor:     "pi",
	}
	if len(colorSVGs) != 3 {
		t.Fatal("duplicate color SVG")
	}
	if bmpAgentAgyColor == nil {
		t.Fatal("missing agy color bitmap")
	}
}

func TestAgentColorTogglePersistenceAndMultiWindow(t *testing.T) {
	cfgDir := t.TempDir()
	s := newFakeServer(t, projects.State{
		Active: "p1",
		Projects: []projects.Project{
			{ID: "home", Name: "SuperIU 助手", Home: true},
			{
				ID: "p1", Name: "项目甲", Root: "/p1", PrimaryID: "l1",
				ProjectThreads: []projects.Thread{{ID: "l1", Agent: "claude"}},
			},
		},
	}, map[string]rpc.Live{"l1": {Thread: "l1", State: "idle", Size: 1}})
	s.messages["l1"] = []harness.Message{{ID: "m1", Role: "assistant", Text: "就绪", At: 1}}

	// Default is mono.
	ta, tw := openTestApp(t, s)
	ta.app.configDir = cfgDir
	if ta.app.agentColor.Peek() {
		t.Fatal("default agentColor should be false (mono)")
	}
	waitText(t, tw.tt, "有什么要做的，直接说")
	listWin := ta.app.openTaskListWindow("p1")
	lw := ta.waitWindow(winTaskList, "p1", "")
	waitText(t, lw.tt, "项目甲")

	// Toggle to color via sidebar settings popover.
	mustClick(t, tw.tt, "设置")
	waitText(t, tw.tt, "agent 图标")
	mustClick(t, tw.tt, "彩色")
	waitCond(t, tw.tt, "agentColor true", func() bool { return ta.app.agentColor.Peek() })

	// Config file written with 0700 dir and 0600 file.
	cfgPath := filepath.Join(cfgDir, "SuperIU", "client.json")
	b, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("read client.json: %v", err)
	}
	if string(b) != `{"agentIcons":"color"}` {
		t.Fatalf("client.json = %q", string(b))
	}
	if info, err := os.Stat(cfgPath); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("client.json mode = %v, err = %v", info.Mode().Perm(), err)
	}

	// Second window shares the same app signal.
	if !listWin.app.agentColor.Peek() {
		t.Fatal("second window should observe color mode")
	}

	// Reopening app with same configDir loads color mode.
	a2 := newApp(appConfig{api: s, post: ta.post, after: ta.after, configDir: cfgDir})
	if !a2.agentColor.Peek() {
		t.Fatal("reopened app should load agentColor=true from client.json")
	}

	// Corrupt file falls back to mono without error.
	if err := os.WriteFile(cfgPath, []byte("{bad"), 0o600); err != nil {
		t.Fatal(err)
	}
	aCorrupt := newApp(appConfig{api: s, post: ta.post, after: ta.after, configDir: cfgDir})
	if aCorrupt.agentColor.Peek() {
		t.Fatal("corrupt client.json should fall back to mono")
	}

	// Write failure shows problem banner while still switching UI.
	prob := ui.NewSignal("")
	badDir := filepath.Join(cfgDir, "blocked")
	if err := os.WriteFile(badDir, []byte("file"), 0o600); err != nil {
		t.Fatal(err)
	}
	aBad := newApp(appConfig{api: s, post: ta.post, after: ta.after, configDir: badDir})
	aBad.setAgentColor(true, prob)
	if prob.Peek() != "设置没存上" {
		t.Fatalf("problem = %q, want 设置没存上", prob.Peek())
	}
	if !aBad.agentColor.Peek() {
		t.Fatal("UI should still reflect selected color mode on save failure")
	}
}

func TestAgentColorIconsHaveDistinctBrandColors(t *testing.T) {
	renderIcons := func(colorMode bool) (*ui.Tester, map[string]ui.Rect) {
		tt := ui.NewTesterWith(func() {
			theme(ui.Current())
			hbox(s.Width(s.Fill), s.Height(s.Fill), s.Padding(sp24), s.Gap(sp24), s.Align(s.Center), s.Background(colorBg)).Children(func() {
				for _, ag := range agents {
					hbox(s.Width(48), s.Height(48)).Label("icon:" + ag).Children(func() {
						agentIconMode(ag, 48, colorSoft, colorMode)
					})
				}
			})
		}, 400, 120, ui.TesterOptions{})
		t.Cleanup(tt.Close)
		tt.Advance(time.Second)
		rects := map[string]ui.Rect{}
		for _, ag := range agents {
			r, ok := tt.Find("icon:" + ag)
			if !ok {
				t.Fatalf("missing icon:%s", ag)
			}
			rects[ag] = r
		}
		return tt, rects
	}

	hasPixel := func(tt *ui.Tester, r ui.Rect, match func(r, g, b uint8) bool) bool {
		img := tt.Image()
		b := img.Bounds()
		x0, y0 := max(b.Min.X, int(r.X)), max(b.Min.Y, int(r.Y))
		x1, y1 := min(b.Max.X, int(r.X+r.W)), min(b.Max.Y, int(r.Y+r.H))
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				cr, cg, cb, _ := img.At(x, y).RGBA()
				if match(uint8(cr>>8), uint8(cg>>8), uint8(cb>>8)) {
					return true
				}
			}
		}
		return false
	}

	// Mono mode must not contain saturated brand colors.
	monoTT, monoRects := renderIcons(false)
	for _, ag := range agents {
		if hasPixel(monoTT, monoRects[ag], func(r, g, b uint8) bool {
			mx := max(r, max(g, b))
			mn := min(r, min(g, b))
			return mx-mn > 40
		}) {
			t.Fatalf("mono icon %s unexpectedly contains saturated color", ag)
		}
	}

	// Color mode must render each agent's actual brand colors.
	colorTT, colorRects := renderIcons(true)
	if !hasPixel(colorTT, colorRects["claude"], func(r, g, b uint8) bool { return r > 195 && g > 100 && g < 145 && b > 70 && b < 110 }) {
		t.Fatal("claude color icon missing #D97757")
	}
	if !hasPixel(colorTT, colorRects["codex"], func(r, g, b uint8) bool { return b > 180 && b > r+30 && b > g+30 }) {
		t.Fatal("codex color icon missing blue-violet")
	}
	for name, pred := range map[string]func(r, g, b uint8) bool{
		"pi-yellow": func(r, g, b uint8) bool { return r > 210 && g > 170 && b < 120 },
		"pi-coral":  func(r, g, b uint8) bool { return r > 210 && g > 120 && g < 170 && b > 110 && b < 165 },
		"pi-blue":   func(r, g, b uint8) bool { return b > 165 && r < 110 && g > 130 },
	} {
		if !hasPixel(colorTT, colorRects["pi"], pred) {
			t.Fatalf("pi color icon missing %s", name)
		}
	}
	if !hasPixel(colorTT, colorRects["agy"], func(r, g, b uint8) bool { return r > 190 && g < 100 && b < 100 }) {
		t.Fatal("agy color icon missing red")
	}
	if !hasPixel(colorTT, colorRects["agy"], func(r, g, b uint8) bool { return b > 180 && r < 110 }) {
		t.Fatal("agy color icon missing blue")
	}
}

func TestYellowMarkOnlyOnProjectAndTaskState(t *testing.T) {
	bothModes(t, func(t *testing.T, mode string, opt ui.TesterOptions) {
		now := time.Unix(1_000_000, 0).UnixMilli()
		s := newFakeServer(t, projects.State{
			Active: "p1",
			Projects: []projects.Project{
				{
					ID: "p1", Name: "项目甲", Root: "/p1", PrimaryID: "l1",
					ProjectThreads: []projects.Thread{{ID: "l1", Agent: "claude"}},
					Features: []projects.Feature{
						{ID: "f1", Title: "需要确认的任务", Status: "doing", UpdatedAt: now, Threads: []projects.Thread{{ID: "t1", N: 1, Agent: "codex"}}},
					},
				},
			},
		}, map[string]rpc.Live{
			"l1": {Thread: "l1", State: "idle", Size: 1},
			"t1": {
				Thread: "t1", State: "needs_you",
				Ask:   &harness.Ask{ID: "q1", Question: "选哪个方案？", Options: []harness.Option{{Label: "方案甲", Recommended: true}, {Label: "方案乙"}}},
				Todos: []harness.Todo{{Text: "等待确认的步骤", State: "working"}},
			},
		})
		s.messages["l1"] = []harness.Message{{ID: "m1", Role: "assistant", Text: "主对话已就绪", At: now}}
		tt := openTestUI(t, s, 1360, 860, opt)
		waitText(t, tt, "需要确认的任务")
		mustClick(t, tt, "需要确认的任务")
		waitText(t, tt, "等待确认的步骤")
		waitText(t, tt, "方案甲")

		// Check blocked send when ask card is open: hint text not displayed, Enter/click cannot send.
		if tt.HasExactText(askBlocked) {
			t.Fatalf("askBlocked text must not be displayed above composer: %q", tt.Texts())
		}
		// Switch back to main chat with needs_you to verify composer send is still blocked.
		s.push(func() {
			s.live["l1"] = rpc.Live{Thread: "l1", State: "needs_you", Ask: &harness.Ask{ID: "q2", Question: "主对话提问", Options: []harness.Option{{Label: "好"}}}}
		})
		waitText(t, tt, "主对话提问")
		if tt.HasExactText(askBlocked) {
			t.Fatal("askBlocked text must not be displayed above main composer")
		}
		mustClick(t, tt, "消息草稿")
		tt.Type("不能发出去")
		tt.Key(0, ui.KeyEnter)
		mustClick(t, tt, "发送")
		if len(s.callsOf("send")) != 0 {
			t.Fatalf("message must not send while ask is open: %+v", s.callsOf("send"))
		}
		// Clear main chat ask so we inspect the task page cleanly.
		s.push(func() { s.live["l1"] = rpc.Live{Thread: "l1", State: "idle", Size: 1} })
		waitGone(t, tt, "主对话提问")

		tt.Advance(time.Second)
		img := tt.Image()
		b := img.Bounds()
		hasYellow := func(r ui.Rect) bool {
			x0, y0 := max(b.Min.X, int(r.X)), max(b.Min.Y, int(r.Y))
			x1, y1 := min(b.Max.X, int(r.X+r.W)), min(b.Max.Y, int(r.Y+r.H))
			for y := y0; y < y1; y++ {
				for x := x0; x < x1; x++ {
					cr, cg, cb, _ := img.At(x, y).RGBA()
					r8, g8, b8 := uint8(cr>>8), uint8(cg>>8), uint8(cb>>8)
					if r8 > 200 && g8 > 195 && b8 < 140 {
						return true
					}
				}
			}
			return false
		}

		// Project row in sidebar MUST have yellow mark.
		projRect, ok := tt.Find("项目甲")
		if !ok || !hasYellow(projRect) {
			t.Fatalf("%s: expected yellow mark on project row %+v", mode, projRect)
		}
		// Sidebar "任务" row (badge) must NOT have yellow.
		inboxRect, ok := tt.Find("任务")
		if !ok || hasYellow(inboxRect) {
			t.Fatalf("%s: sidebar inbox badge must not be yellow: %+v", mode, inboxRect)
		}
		// Step row ("等待确认的步骤") must NOT have yellow.
		stepRect, ok := tt.Find("等待确认的步骤")
		if !ok || hasYellow(stepRect) {
			t.Fatalf("%s: step row must not be yellow: %+v", mode, stepRect)
		}
		// Ask card (choiceMark + labels) must NOT have yellow.
		askRect, ok := tt.Find("需要你回答")
		if !ok || hasYellow(askRect) {
			t.Fatalf("%s: ask card must not be yellow: %+v", mode, askRect)
		}
	})
}
