package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Kayphoon/SuperIU/internal/harness"
	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
	"github.com/egoist/mygo/ui"
)

func TestTaskListScrollPreservedOnOpenAndBack(t *testing.T) {
	now := time.Unix(1_000_000, 0).UnixMilli()
	var features []projects.Feature
	live := map[string]rpc.Live{"lead": {Thread: "lead", State: "idle", Size: 1}}
	for i := range 30 {
		tid := fmt.Sprintf("t%02d", i)
		features = append(features, projects.Feature{
			ID: fmt.Sprintf("f%02d", i), Title: fmt.Sprintf("任务项-%02d", i), Status: "doing", UpdatedAt: now,
			Threads: []projects.Thread{{ID: tid, N: i + 1, Agent: "codex"}},
		})
		live[tid] = rpc.Live{Thread: tid, State: "working", Step: "写代码"}
	}
	s := newFakeServer(t, projects.State{Active: "p", Projects: []projects.Project{{
		ID: "p", Name: "商店", Root: "/work", PrimaryID: "lead",
		ProjectThreads: []projects.Thread{{ID: "lead", Agent: "claude"}},
		Leads:          []projects.Lead{{Thread: "lead"}},
		Features:       features,
	}}}, live)
	s.messages["lead"] = []harness.Message{{ID: "m1", Role: "assistant", Text: "主对话已就绪", At: 10}}

	tt := openTestUI(t, s, 1360, 860)
	waitText(t, tt, "任务项-29")

	// Scroll the task list down until a middle item (任务项-10) is well inside the viewport.
	listBox, ok := tt.Find("任务项-29")
	if !ok {
		t.Fatal("cannot find task list")
	}
	p := ui.Point{X: listBox.X + listBox.W/2, Y: listBox.Y + 80}
	tt.MoveTo(p)
	for range 40 {
		if r, ok := tt.Find("任务项-10"); ok && r.Y > 220 && r.Y < 560 {
			break
		}
		tt.Scroll(p, 0, 80)
	}
	before, ok := tt.Find("任务项-10")
	if !ok || before.Y <= 150 {
		t.Fatalf("failed to scroll to 任务项-10: %+v %v", before, ok)
	}

	// Open task page in place, then return with button.
	mustClick(t, tt, "任务项-10")
	waitText(t, tt, "返回任务列表")
	mustClick(t, tt, "返回任务列表")
	waitText(t, tt, "任务项-10")
	afterBtn, ok := tt.Find("任务项-10")
	if !ok || afterBtn.Y != before.Y {
		t.Errorf("after button back: 任务项-10 moved from Y=%v to Y=%v (ok=%v)", before.Y, afterBtn.Y, ok)
	}

	// Open again and return with Escape.
	mustClick(t, tt, "任务项-10")
	waitText(t, tt, "返回任务列表")
	tt.Key(0, ui.KeyEscape)
	waitText(t, tt, "任务项-10")
	afterEsc, ok := tt.Find("任务项-10")
	if !ok || afterEsc.Y != before.Y {
		t.Errorf("after Esc back: 任务项-10 moved from Y=%v to Y=%v (ok=%v)", before.Y, afterEsc.Y, ok)
	}
}

func TestTaskNeighboursPrevNext(t *testing.T) {
	now := time.Unix(1_000_000, 0).UnixMilli()
	// Groups order: 需要你 (fNeeds) -> 进行中 (fDoing) -> 待验收 (fReview) -> 已完成 (fDone).
	// 待开始 is empty and must not appear.
	s := newFakeServer(t, projects.State{Active: "p", Projects: []projects.Project{{
		ID: "p", Name: "商店", Root: "/work", PrimaryID: "lead",
		ProjectThreads: []projects.Thread{{ID: "lead", Agent: "claude"}},
		Leads:          []projects.Lead{{Thread: "lead"}},
		Features: []projects.Feature{
			{ID: "fDone", Title: "任务-已完成", Status: "done", UpdatedAt: now, Threads: []projects.Thread{{ID: "td", N: 1, Agent: "codex"}}},
			{ID: "fReview", Title: "任务-待验收", Status: "review", UpdatedAt: now, Threads: []projects.Thread{{ID: "tr", N: 2, Agent: "codex"}}},
			{ID: "fDoing", Title: "任务-进行中", Status: "doing", UpdatedAt: now, Threads: []projects.Thread{{ID: "tg", N: 3, Agent: "codex"}}},
			{ID: "fNeeds", Title: "任务-需要你", Status: "doing", UpdatedAt: now, Threads: []projects.Thread{{ID: "tn", N: 4, Agent: "codex"}}},
		},
	}}}, map[string]rpc.Live{
		"lead": {Thread: "lead", State: "idle", Size: 1},
		"tn":   {Thread: "tn", State: "needs_you", Ask: &harness.Ask{ID: "q", Question: "要继续吗？", Options: []harness.Option{{Label: "继续"}}}},
		"tg":   {Thread: "tg", State: "working", Step: "改代码"},
		"tr":   {Thread: "tr", State: "done", Reply: "完成了"},
		"td":   {Thread: "td", State: "done", Reply: "已上线"},
	})
	s.messages["lead"] = []harness.Message{{ID: "1", Role: "assistant", Text: "好", At: 1}}

	tt := openTestUI(t, s, 1360, 860)
	waitText(t, tt, "需要你  1")
	if tt.HasText("待开始") {
		t.Fatalf("empty group 待开始 should not be shown: %q", tt.Texts())
	}

	// Open first task (任务-需要你): 上一条 disabled, 下一条 goes to 任务-进行中.
	mustClick(t, tt, "任务-需要你")
	waitText(t, tt, "返回任务列表")
	if prev, ok := tt.AccessByRole(ui.RoleButton, "上一条"); !ok || !prev.Disabled {
		t.Errorf("at first task, 上一条 should be disabled: %+v", prev)
	}
	mustClick(t, tt, "下一条")
	waitText(t, tt, "任务-进行中")
	mustClick(t, tt, "下一条")
	waitText(t, tt, "任务-待验收")
	mustClick(t, tt, "下一条")
	waitText(t, tt, "任务-已完成")
	if next, ok := tt.AccessByRole(ui.RoleButton, "下一条"); !ok || !next.Disabled {
		t.Errorf("at last task, 下一条 should be disabled: %+v", next)
	}
	mustClick(t, tt, "上一条")
	waitText(t, tt, "任务-待验收")
}

func TestNarrowWindow(t *testing.T) {
	now := time.Unix(1_000_000, 0).UnixMilli()
	s := newFakeServer(t, projects.State{Active: "p", Projects: []projects.Project{{
		ID: "p", Name: "商店", Root: "/work", PrimaryID: "lead",
		ProjectThreads: []projects.Thread{{ID: "lead", Agent: "claude"}},
		Leads:          []projects.Lead{{Thread: "lead"}},
		Features: []projects.Feature{
			{ID: "f1", Title: "登录限流", Status: "doing", UpdatedAt: now, Threads: []projects.Thread{{ID: "t1", N: 1, Agent: "codex"}}},
		},
	}}}, map[string]rpc.Live{
		"lead": {Thread: "lead", State: "idle", Size: 1},
		"t1":   {Thread: "t1", State: "needs_you", Ask: &harness.Ask{ID: "a", Question: "保留旧接口？", Options: []harness.Option{{Label: "保留", Recommended: true}}}},
	})
	s.messages["lead"] = []harness.Message{{ID: "1", Role: "assistant", Text: "主对话内容", At: 10}}

	tt := openTestUI(t, s, 1000, 760)
	waitText(t, tt, "主对话内容")
	if _, ok := tt.Find("任务"); !ok {
		t.Fatal("in medium width (1000), topbar should show 任务 button")
	}
	if tt.HasText("登录限流") {
		t.Fatal("in medium width (1000), right column should not show beside main chat")
	}

	// Open tasks drawer (420px from right), then task page.
	mustClick(t, tt, "任务")
	waitText(t, tt, "登录限流")
	mustClick(t, tt, "登录限流")
	waitText(t, tt, "返回任务列表")
	titleBox, ok := tt.Find("登录限流")
	if !ok || titleBox.X < 1000-taskPaneDefaultW {
		t.Fatalf("medium drawer task title box = %+v, ok=%v", titleBox, ok)
	}

	// Esc goes back to task list, second Esc closes drawer.
	tt.Key(0, ui.KeyEscape)
	waitText(t, tt, "需要你  1")
	tt.Key(0, ui.KeyEscape)
	tt.Advance(250 * time.Millisecond)
	waitGone(t, tt, "需要你  1")
	waitText(t, tt, "主对话内容")

	// Compact (<820) opens tasks full-width, and sidebar from left.
	tt.Resize(760, 760)
	if _, ok := tt.Find("侧栏"); !ok {
		t.Fatal("in compact width (760), topbar should show 侧栏 button")
	}
	mustClick(t, tt, "任务")
	waitText(t, tt, "登录限流")
	mustClick(t, tt, "登录限流")
	waitText(t, tt, "返回任务列表")
	mustClick(t, tt, "返回任务列表")
	waitText(t, tt, "需要你  1")
}

func TestTaskPageNoDuplicateQuestionAndOutputPreview(t *testing.T) {
	now := time.Unix(1_000_000, 0).UnixMilli()
	s := newFakeServer(t, projects.State{Active: "p", Projects: []projects.Project{{
		ID: "p", Name: "商店", Root: "/work", PrimaryID: "lead",
		ProjectThreads: []projects.Thread{{ID: "lead", Agent: "claude"}},
		Leads:          []projects.Lead{{Thread: "lead"}},
		Features: []projects.Feature{
			{ID: "f1", Title: "登录限流", Status: "doing", UpdatedAt: now, Threads: []projects.Thread{{ID: "t1", N: 1, Agent: "codex", Model: "gpt-5"}}},
			{ID: "f2", Title: "首页改版", Status: "review", UpdatedAt: now, Threads: []projects.Thread{{ID: "t2", N: 2, Agent: "agy"}}},
		},
	}}}, map[string]rpc.Live{
		"lead": {Thread: "lead", State: "idle", Size: 1},
		"t1": {
			Thread: "t1", State: "needs_you",
			Todos: []harness.Todo{{Text: "读代码", State: "done"}, {Text: "改登录", State: "working"}},
			Ask:   &harness.Ask{ID: "a1", Question: "旧入口要保留吗？", Options: []harness.Option{{Label: "保留", Recommended: true}, {Label: "去掉"}}},
			Reply: "已分析完旧入口。",
		},
		"t2": {Thread: "t2", State: "done", Reply: "标题改大了。"},
	})
	s.messages["lead"] = []harness.Message{{ID: "1", Role: "assistant", Text: "已派工", At: 10}}
	s.tasks["f1"] = &rpc.Task{
		Summary: "登录每分钟最多 5 次。",
		Dirty:   true,
		Outputs: []rpc.Output{{Thread: "t1", Path: "src/login.go", Kind: "code", Status: "changed", Added: 12, Removed: 3, Preview: "+limit := 5"}},
	}
	s.tasks["f2"] = &rpc.Task{
		Summary: "首页标题加粗。",
		Outputs: []rpc.Output{{Thread: "t2", Path: "web/home.css", Kind: "code", Status: "changed", Added: 4, Removed: 1, Preview: "+font-size: 24px;"}},
	}
	s.outputs["src/login.go"] = rpc.Response{Kind: "diff", Text: "@@ -1,2 +1,3 @@\n+limit := 5\n return ok"}

	tt := openTestUI(t, s, 1360, 860)
	// List shows small preview for review task (首页改版).
	waitText(t, tt, "web/home.css")
	waitText(t, tt, "+font-size: 24px;")

	// Open f1 task page: question appears ONLY ONCE as visible text (in ask card), NOT duplicated in status line.
	mustClick(t, tt, "登录限流")
	waitText(t, tt, "旧入口要保留吗？")
	waitText(t, tt, "较早的几步")
	waitText(t, tt, "src/login.go")
	if tt.HasText("需要你 · 旧入口要保留吗？") {
		t.Errorf("status line duplicated question; texts=%q", tt.Texts())
	}
	shown := 0
	for _, a := range tt.AccessAll() {
		if a.Role == ui.RoleText && strings.Contains(a.Name, "旧入口要保留吗？") {
			shown++
		}
	}
	if shown != 1 {
		t.Errorf("question rendered as text %d times on task page, want 1; texts=%q", shown, tt.Texts())
	}
	if !tt.HasExactText("需要你") {
		t.Errorf("expected exact status text 需要你; texts=%q", tt.Texts())
	}

	// Click output card to view diff, then return to task page.
	mustClick(t, tt, "src/login.go")
	waitText(t, tt, "@@ -1,2 +1,3 @@")
	mustClick(t, tt, "返回")
	waitText(t, tt, "登录每分钟最多 5 次。")
}
