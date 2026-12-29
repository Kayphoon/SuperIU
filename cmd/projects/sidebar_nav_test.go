package main

import (
	"fmt"
	"testing"
	"time"

	"github.com/Kayphoon/SuperIU/internal/harness"
	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
	"github.com/egoist/mygo/ui"
)

func TestSidebarFlatProjectsAndMarkPriority(t *testing.T) {
	now := time.Unix(1_000_000, 0).UnixMilli()
	s := newFakeServer(t, projects.State{Active: "p1", Projects: []projects.Project{
		{
			ID: "p1", Name: "项目甲", Root: "/p1", PrimaryID: "l1",
			ProjectThreads: []projects.Thread{{ID: "l1", Agent: "claude"}},
			Features: []projects.Feature{
				{ID: "f1a", Title: "甲-验收", Status: "review", UpdatedAt: now, Threads: []projects.Thread{{ID: "t1a", N: 1, Agent: "codex"}}},
				{ID: "f1b", Title: "甲-出错", Status: "doing", UpdatedAt: now, Threads: []projects.Thread{{ID: "t1b", N: 2, Agent: "codex"}}},
				{ID: "f1c", Title: "甲-需要", Status: "doing", UpdatedAt: now, Threads: []projects.Thread{{ID: "t1c", N: 3, Agent: "codex"}}},
			},
		},
		{
			ID: "p2", Name: "项目乙", Root: "/p2", PrimaryID: "l2",
			ProjectThreads: []projects.Thread{{ID: "l2", Agent: "claude"}},
			Features: []projects.Feature{
				{ID: "f2a", Title: "乙-验收", Status: "review", UpdatedAt: now, Threads: []projects.Thread{{ID: "t2a", N: 1, Agent: "codex"}}},
				{ID: "f2b", Title: "乙-出错", Status: "doing", UpdatedAt: now, Threads: []projects.Thread{{ID: "t2b", N: 2, Agent: "codex"}}},
			},
		},
		{
			ID: "p3", Name: "项目丙", Root: "/p3", PrimaryID: "l3",
			ProjectThreads: []projects.Thread{{ID: "l3", Agent: "claude"}},
			Features: []projects.Feature{
				{ID: "f3a", Title: "丙-验收", Status: "review", UpdatedAt: now, Threads: []projects.Thread{{ID: "t3a", N: 1, Agent: "codex"}}},
			},
		},
		{
			ID: "p4", Name: "项目丁", Root: "/p4", PrimaryID: "l4",
			ProjectThreads: []projects.Thread{{ID: "l4", Agent: "claude"}},
			Features: []projects.Feature{
				{ID: "f4a", Title: "丁-进行", Status: "doing", UpdatedAt: now, Threads: []projects.Thread{{ID: "t4a", N: 1, Agent: "codex"}}},
			},
		},
		{
			ID: "p5", Name: "项目戊", Root: "/p5", PrimaryID: "l5", Held: "loop",
			ProjectThreads: []projects.Thread{{ID: "l5", Agent: "claude"}},
		},
		{
			ID: "p6", Name: "项目己", Root: "/p6", PrimaryID: "l6",
			ProjectThreads: []projects.Thread{{ID: "l6", Agent: "claude"}},
		},
	}}, map[string]rpc.Live{
		"l1":  {Thread: "l1", State: "idle", Size: 1},
		"l2":  {Thread: "l2", State: "idle", Size: 1},
		"l3":  {Thread: "l3", State: "idle", Size: 1},
		"l4":  {Thread: "l4", State: "idle", Size: 1},
		"l5":  {Thread: "l5", State: "idle", Size: 1},
		"l6":  {Thread: "l6", State: "needs_you", Ask: &harness.Ask{ID: "a6", Question: "主对话提问"}},
		"t1a": {Thread: "t1a", State: "done"},
		"t1b": {Thread: "t1b", State: "error"},
		"t1c": {Thread: "t1c", State: "needs_you", Ask: &harness.Ask{ID: "a1", Question: "问一下"}},
		"t2a": {Thread: "t2a", State: "done"},
		"t2b": {Thread: "t2b", State: "error"},
		"t3a": {Thread: "t3a", State: "done"},
		"t4a": {Thread: "t4a", State: "working", Step: "跑测试"},
	})
	for _, id := range []string{"l1", "l2", "l3", "l4", "l5", "l6"} {
		s.messages[id] = []harness.Message{{ID: id + "m", Role: "assistant", Text: "就绪", At: 1}}
	}

	wantMarks := map[string]string{
		"p1": "needs",
		"p2": "error",
		"p3": "review",
		"p4": "",
		"p5": "needs",
		"p6": "needs",
	}
	for _, p := range s.state.Projects {
		if got := projectMark(p, s.live); got != wantMarks[p.ID] {
			t.Errorf("projectMark(%s) = %q, want %q", p.ID, got, wantMarks[p.ID])
		}
	}

	tt := openTestUI(t, s, 1360, 860)
	waitText(t, tt, "项目己")

	// Flat order in sidebar matches state.Projects order.
	names := []string{"项目甲", "项目乙", "项目丙", "项目丁", "项目戊", "项目己"}
	var prevY float32 = -1
	for _, name := range names {
		r, ok := tt.Find(name)
		if !ok {
			t.Fatalf("missing project %q in sidebar", name)
		}
		if r.Y <= prevY {
			t.Errorf("project %q (Y=%v) is not below previous (Y=%v)", name, r.Y, prevY)
		}
		prevY = r.Y
	}
}

func TestSidebarOverflowEightProjectsAndCurrentVisible(t *testing.T) {
	var projs []projects.Project
	live := map[string]rpc.Live{}
	for i := 1; i <= 10; i++ {
		id := fmt.Sprintf("p%02d", i)
		lid := fmt.Sprintf("l%02d", i)
		projs = append(projs, projects.Project{
			ID: id, Name: fmt.Sprintf("项目-%02d", i), Root: "/" + id, PrimaryID: lid,
			ProjectThreads: []projects.Thread{{ID: lid, Agent: "claude"}},
		})
		live[lid] = rpc.Live{Thread: lid, State: "idle", Size: 1}
	}
	s := newFakeServer(t, projects.State{Active: "p01", Projects: projs}, live)
	for i := 1; i <= 10; i++ {
		s.messages[fmt.Sprintf("l%02d", i)] = []harness.Message{{ID: "m", Role: "assistant", Text: "好", At: 1}}
	}

	tt := openTestUI(t, s, 1360, 860)
	waitText(t, tt, "项目-08")
	if tt.HasText("项目-09") || tt.HasText("项目-10") {
		t.Fatalf("projects beyond 8 should be collapsed initially: %q", tt.Texts())
	}
	waitText(t, tt, "显示全部")

	// Expand all -> 09 and 10 appear, button becomes 收起.
	mustClick(t, tt, "显示全部")
	waitText(t, tt, "项目-09")
	waitText(t, tt, "项目-10")
	waitText(t, tt, "收起")

	// Select 项目-10, then collapse -> 项目-10 stays visible because it is current.
	mustClick(t, tt, "项目-10")
	mustClick(t, tt, "收起")
	waitGone(t, tt, "项目-09")
	if !tt.HasText("项目-10") {
		t.Fatalf("current project 项目-10 should stay visible when collapsed: %q", tt.Texts())
	}
}

func TestSidebarArchivedRestore(t *testing.T) {
	s := multiWindowFixture(t)
	s.state.Projects = append(s.state.Projects,
		projects.Project{ID: "z1", Name: "归档甲", Root: "/z1", Archived: true},
		projects.Project{ID: "z2", Name: "归档乙", Root: "/z2", Archived: true},
	)
	tt := openTestUI(t, s, 1360, 860)
	waitText(t, tt, "已归档 2")
	if tt.HasText("归档甲") {
		t.Fatal("archived projects should not be listed before expanding")
	}
	mustClick(t, tt, "已归档 2")
	waitText(t, tt, "归档甲")
	waitText(t, tt, "归档乙")
	mustClick(t, tt, "归档甲")
	waitCond(t, tt, "archive restore RPC", func() bool { return len(s.callsOf("archive")) == 1 })
	if q := s.callsOf("archive")[0]; q.Project != "z1" || q.Archived {
		t.Errorf("unexpected archive RPC: %+v", q)
	}
	waitText(t, tt, "已归档 1")
}

func TestSwitchProjectResetsTaskPaneToList(t *testing.T) {
	now := time.Unix(1_000_000, 0).UnixMilli()
	s := multiWindowFixture(t)
	s.state.Projects = append(s.state.Projects, projects.Project{
		ID: "q", Name: "官网", Root: "/site", PrimaryID: "lead2",
		ProjectThreads: []projects.Thread{{ID: "lead2", Agent: "claude"}},
		Features: []projects.Feature{
			{ID: "g1", Title: "官网新任务", Status: "todo", UpdatedAt: now},
		},
	})
	s.live["lead2"] = rpc.Live{Thread: "lead2", State: "idle", Size: 1}
	s.messages["lead2"] = []harness.Message{{ID: "m2", Role: "assistant", Text: "官网主对话", At: 1}}

	tt := openTestUI(t, s, 1360, 860)
	waitText(t, tt, "登录限流")
	mustClick(t, tt, "登录限流")
	waitText(t, tt, "返回任务列表")

	// Switching project keeps task pane open, but resets to the new project's list.
	mustClick(t, tt, "官网")
	waitText(t, tt, "官网主对话")
	waitText(t, tt, "官网新任务")
	if tt.HasText("返回任务列表") {
		t.Fatal("switching project should reset task pane back to list")
	}

	// Closing task pane keeps it closed after switching project.
	mustClick(t, tt, "收起任务栏")
	waitGone(t, tt, "官网新任务")
	mustClick(t, tt, "商店")
	waitText(t, tt, "主对话已就绪")
	if tt.HasText("登录限流") {
		t.Fatal("closed task pane should remain closed after switching project")
	}
}

func TestTaskPaneDefaultAndPersistenceAcrossWidths(t *testing.T) {
	s := multiWindowFixture(t)
	// Wide (1360): open by default, stays closed once closed, Esc at list does not close.
	tt := openTestUI(t, s, 1360, 860)
	waitText(t, tt, "登录限流")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if !tt.HasText("登录限流") {
		t.Fatal("Esc at list on wide (>=1180) must not close task pane")
	}
	mustClick(t, tt, "收起任务栏")
	waitGone(t, tt, "登录限流")
	s.push(func() {
		s.live["t2"] = rpc.Live{Thread: "t2", State: "done", Reply: "更新一下"}
	})
	tt.Frame()
	if tt.HasText("登录限流") {
		t.Fatal("closed task pane reopened unexpectedly on live push")
	}
	mustClick(t, tt, "任务栏")
	waitText(t, tt, "登录限流")

	// Medium (1000): closed by default.
	tt2 := openTestUI(t, s, 1000, 860)
	waitText(t, tt2, "主对话已就绪")
	if tt2.HasText("登录限流") {
		t.Fatal("medium (1000) task pane should be closed by default")
	}
	mustClick(t, tt2, "任务栏")
	waitText(t, tt2, "登录限流")

	// Compact (760): closed by default.
	tt3 := openTestUI(t, s, 760, 860)
	waitText(t, tt3, "主对话已就绪")
	if tt3.HasText("登录限流") {
		t.Fatal("compact (760) task pane should be closed by default")
	}
}

func TestTaskPaneResizeMemory(t *testing.T) {
	s := multiWindowFixture(t)

	// 1) 1360 open task -> back to list -> resize to 1000 (chat not covered) -> resize to 1360 (list still open).
	tt := openTestUI(t, s, 1360, 860)
	waitText(t, tt, "登录限流")
	mustClick(t, tt, "登录限流")
	waitText(t, tt, "返回任务列表")
	mustClick(t, tt, "返回任务列表")
	waitText(t, tt, "登录限流")

	tt.Resize(1000, 860)
	tt.Advance(250 * time.Millisecond)
	if tt.HasText("收起任务栏") || tt.HasText("登录限流") {
		t.Fatalf("resizing from 1360 list to 1000 should not cover chat: %q", tt.Texts())
	}
	tt.Resize(1360, 860)
	waitText(t, tt, "登录限流")

	// 2) 1360 with an open task -> resize to 1000 -> task stays open over chat.
	mustClick(t, tt, "登录限流")
	waitText(t, tt, "登录每分钟最多 5 次。")
	tt.Resize(1000, 860)
	waitText(t, tt, "登录每分钟最多 5 次。")

	// 3) 1360 close task pane -> resize to 1000 -> resize to 1360 -> stays closed.
	tt2 := openTestUI(t, s, 1360, 860)
	waitText(t, tt2, "登录限流")
	mustClick(t, tt2, "收起任务栏")
	waitGone(t, tt2, "登录限流")
	tt2.Resize(1000, 860)
	tt2.Advance(250 * time.Millisecond)
	if tt2.HasText("收起任务栏") || tt2.HasText("登录限流") {
		t.Fatalf("closed task pane should stay closed at 1000: %q", tt2.Texts())
	}
	tt2.Resize(1360, 860)
	tt2.Advance(250 * time.Millisecond)
	if tt2.HasText("收起任务栏") || tt2.HasText("登录限流") {
		t.Fatalf("closed task pane should stay closed back at 1360: %q", tt2.Texts())
	}
}

func TestChatHeaderYellowDot(t *testing.T) {
	s := multiWindowFixture(t)
	tt := openTestUI(t, s, 1000, 860)
	waitText(t, tt, "主对话已就绪")
	waitText(t, tt, "有待处理任务")

	// Opening the task pane hides the yellow dot.
	mustClick(t, tt, "任务栏")
	waitText(t, tt, "登录限流")
	waitGone(t, tt, "有待处理任务")

	// Closing it brings the dot back while tasks still wait.
	mustClick(t, tt, "收起任务栏")
	waitText(t, tt, "有待处理任务")

	// Resolving all waiting tasks removes the dot.
	s.push(func() {
		s.state.Projects[0].Features[0].Status = "done"
		s.state.Projects[0].Features[1].Status = "done"
		s.live["t1"] = rpc.Live{Thread: "t1", State: "done"}
		s.version++
	})
	waitGone(t, tt, "有待处理任务")
}

func TestInboxTaskHasNoBackToList(t *testing.T) {
	s := inboxFixture(t)
	tt := openTestUI(t, s, 1360, 860)
	waitText(t, tt, "主对话已就绪")
	mustClick(t, tt, inboxTitle)
	waitText(t, tt, "4 件等你批阅")

	// No project task list on the right when in inbox.
	if tt.HasText("还没有任务") || tt.HasText("收起任务栏") {
		t.Fatal("inbox page should not show project task list")
	}
	mustClick(t, tt, "登录限流，商店")
	waitText(t, tt, "登录每分钟最多 5 次。")
	if tt.HasText("返回任务列表") {
		t.Fatal("task opened from inbox page should not show 返回任务列表")
	}
	mustClick(t, tt, "关闭任务")
	tt.Advance(250 * time.Millisecond)
	waitGone(t, tt, "登录每分钟最多 5 次。")
	if tt.HasText("收起任务栏") {
		t.Fatal("closing inbox task should collapse right pane, not show project task list")
	}
}

func TestSidebarNavScreenshots(t *testing.T) {
	bothModes(t, func(t *testing.T, mode string, opt ui.TesterOptions) {
		s := inboxFixture(t)
		tt := openTestUI(t, s, 1360, 860, opt)
		waitText(t, tt, "主对话已就绪")
		waitText(t, tt, "登录限流")
		saveShot(t, tt, "nav-"+mode+"-1360-list")

		mustClick(t, tt, "登录限流")
		waitText(t, tt, "登录每分钟最多 5 次。")
		saveShot(t, tt, "nav-"+mode+"-1360-task")

		mustClick(t, tt, inboxTitle)
		waitText(t, tt, "4 件等你批阅")
		saveShot(t, tt, "nav-"+mode+"-1360-inbox")

		tt.Resize(1000, 860)
		mustClick(t, tt, "商店")
		waitText(t, tt, "主对话已就绪")
		mustClick(t, tt, "任务栏")
		waitText(t, tt, "登录限流")
		saveShot(t, tt, "nav-"+mode+"-1000-overlay")

		tt.Resize(760, 860)
		mustClick(t, tt, "收起任务栏")
		tt.Advance(250 * time.Millisecond)
		mustClick(t, tt, "侧栏")
		waitText(t, tt, "dev · 已连接")
		saveShot(t, tt, "nav-"+mode+"-760-drawer")

		// Empty new project (no tasks).
		sEmpty := newFakeServer(t, projects.State{Active: "e", Projects: []projects.Project{
			{ID: "e", Name: "新项目", Root: "/work/new"},
		}}, nil)
		ttEmpty := openTestUI(t, sEmpty, 1360, 860, opt)
		waitText(t, ttEmpty, "还没有任务。跟主对话说目标，它来拆和派。")
		saveShot(t, ttEmpty, "nav-"+mode+"-1360-empty")

		// 10 projects + archived in sidebar.
		var projs []projects.Project
		live := map[string]rpc.Live{}
		for i := 1; i <= 10; i++ {
			id := fmt.Sprintf("p%02d", i)
			lid := fmt.Sprintf("l%02d", i)
			p := projects.Project{
				ID: id, Name: fmt.Sprintf("项目-%02d", i), Root: "/" + id, PrimaryID: lid,
				ProjectThreads: []projects.Thread{{ID: lid, Agent: "claude"}},
			}
			if i == 2 {
				p.Features = []projects.Feature{{ID: "fn", Title: "待定", Status: "doing", Threads: []projects.Thread{{ID: "tfn", N: 1, Agent: "codex"}}}}
				live["tfn"] = rpc.Live{Thread: "tfn", State: "needs_you", Ask: &harness.Ask{ID: "a", Question: "选哪个"}}
			}
			if i == 3 {
				p.Features = []projects.Feature{{ID: "fe", Title: "出错", Status: "doing", Threads: []projects.Thread{{ID: "tfe", N: 1, Agent: "codex"}}}}
				live["tfe"] = rpc.Live{Thread: "tfe", State: "error"}
			}
			if i == 4 {
				p.Features = []projects.Feature{{ID: "fr", Title: "验收", Status: "review", Threads: []projects.Thread{{ID: "tfr", N: 1, Agent: "codex"}}}}
				live["tfr"] = rpc.Live{Thread: "tfr", State: "done"}
			}
			projs = append(projs, p)
			live[lid] = rpc.Live{Thread: lid, State: "idle", Size: 1}
		}
		projs = append(projs, projects.Project{ID: "z1", Name: "已归档旧项目", Root: "/z1", Archived: true})
		sTen := newFakeServer(t, projects.State{Active: "p01", Projects: projs}, live)
		for i := 1; i <= 10; i++ {
			sTen.messages[fmt.Sprintf("l%02d", i)] = []harness.Message{{ID: "m", Role: "assistant", Text: "好", At: 1}}
		}
		ttTen := openTestUI(t, sTen, 1360, 860, opt)
		waitText(t, ttTen, "显示全部")
		mustClick(t, ttTen, "显示全部")
		waitText(t, ttTen, "项目-10")
		waitText(t, ttTen, "已归档 1")
		saveShot(t, ttTen, "nav-"+mode+"-1360-ten-projects")
	})
}
