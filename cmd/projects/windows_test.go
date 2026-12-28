package main

import (
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Kayphoon/SuperIU/internal/harness"
	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
	"github.com/egoist/mygo/ui"
)

func multiWindowFixture(t *testing.T) *fakeServer {
	t.Helper()
	now := time.Unix(1_000_000, 0).UnixMilli()
	st := projects.State{Active: "p", Projects: []projects.Project{{
		ID: "p", Name: "商店", Root: "/work", PrimaryID: "lead",
		ProjectThreads: []projects.Thread{{ID: "lead", Agent: "claude"}},
		Leads:          []projects.Lead{{Thread: "lead", At: 1}},
		Features: []projects.Feature{
			{ID: "f1", Title: "登录限流", Notes: "限制每分钟登录次数", Status: "doing", UpdatedAt: now, Threads: []projects.Thread{{ID: "t1", N: 1, Agent: "codex", Model: "gpt-5"}}},
			{ID: "f2", Title: "首页改版", Notes: "放大首页标题", Status: "review", UpdatedAt: now, Threads: []projects.Thread{{ID: "t2", N: 2, Agent: "agy"}}},
		},
	}}}
	live := map[string]rpc.Live{
		"lead": {Thread: "lead", State: "idle", Size: 1},
		"t1": {
			Thread: "t1", State: "needs_you", Size: 1,
			Todos: []harness.Todo{{Text: "读代码", State: "done"}, {Text: "改登录", State: "working"}},
			Ask: &harness.Ask{
				ID: "a1", Question: "旧入口要保留吗？",
				Options: []harness.Option{{Label: "保留", Recommended: true}, {Label: "去掉"}},
			},
			Reply: "已检查现有登录接口。",
		},
		"t2": {Thread: "t2", State: "done", Reply: "标题改大了。", Size: 1},
	}
	s := newFakeServer(t, st, live)
	s.messages["lead"] = []harness.Message{{ID: "m0", Role: "assistant", Text: "主对话已就绪", At: 10}}
	s.messages["t1"] = []harness.Message{
		{ID: "tm1", Role: "user", Text: "请加上登录限流", At: 20},
		{ID: "tm2", Role: "tool", Kind: "read", Title: "读 login.go", At: 25},
		{ID: "tm3", Role: "assistant", Text: "正在确认旧入口。", At: 30},
	}
	s.messages["t2"] = []harness.Message{{ID: "t2m1", Role: "assistant", Text: "首页改完了。", At: 40}}
	s.tasks["f1"] = &rpc.Task{
		Summary: "登录每分钟最多 5 次。",
		Outputs: []rpc.Output{{Thread: "t1", Path: "src/login.go", Kind: "code", Status: "changed", Added: 12, Removed: 3, Preview: "+limit := 5"}},
	}
	s.outputs["src/login.go"] = rpc.Response{Kind: "diff", Text: "@@ -1,2 +1,3 @@\n+limit := 5\n return ok"}
	return s
}

// Opening a task window via the More menu or context menu shares live state
// with a single watch, deduplicates the same task window, and syncs title.
func TestMultiWindowLiveSyncSingleWatchAndDedupe(t *testing.T) {
	s := multiWindowFixture(t)
	ta, main := openTestApp(t, s)
	ta.waitText(main, "登录限流")

	// Open f1 in place in the main window first, then open it in a new window via "更多".
	mustClick(t, main.tt, "登录限流")
	ta.waitText(main, "旧入口要保留吗？")
	mustClick(t, main.tt, "更多")
	if err := main.tt.ChooseMenuItem("在新窗口中打开"); err != nil {
		t.Fatalf("ChooseMenuItem(在新窗口中打开): %v", err)
	}
	taskWin := ta.waitWindow(winTask, "p", "f1")
	ta.waitText(taskWin, "登录每分钟最多 5 次。")
	ta.waitText(taskWin, "旧入口要保留吗？")
	ta.waitText(taskWin, "src/login.go")
	if taskWin.title != "登录限流" {
		t.Fatalf("task window title = %q, want 登录限流", taskWin.title)
	}
	// Task window has no "返回任务列表" back-to-list button.
	if taskWin.tt.HasText("返回任务列表") {
		t.Fatalf("single task window should not show 返回任务列表: %q", taskWin.tt.Texts())
	}

	// Clicking "在新窗口中打开" again for the same task focuses existing window instead of opening a second.
	focusBefore := taskWin.focusCount
	mustClick(t, main.tt, "更多")
	if err := main.tt.ChooseMenuItem("在新窗口中打开"); err != nil {
		t.Fatalf("second ChooseMenuItem(在新窗口中打开): %v", err)
	}
	ta.frame()
	if ta.openCount() != 2 {
		t.Fatalf("expected 2 open windows (no duplicate), got %d", ta.openCount())
	}
	if taskWin.focusCount != focusBefore+1 {
		t.Fatalf("expected existing task window focusCount %d, got %d", focusBefore+1, taskWin.focusCount)
	}

	// Right-click in task list also opens (or focuses) that task's window.
	mustClick(t, main.tt, "返回任务列表")
	ta.waitText(main, "首页改版")
	if err := main.tt.RightClick("登录限流"); err != nil {
		t.Fatalf("RightClick(登录限流): %v", err)
	}
	if err := main.tt.ChooseMenuItem("在新窗口中打开"); err != nil {
		t.Fatalf("context menu ChooseMenuItem: %v", err)
	}
	ta.frame()
	if ta.openCount() != 2 || taskWin.focusCount != focusBefore+2 {
		t.Fatalf("right-click on already-open task should focus it: open=%d focus=%d", ta.openCount(), taskWin.focusCount)
	}

	// Push live & title update: BOTH windows update simultaneously with only ONE watch.
	s.push(func() {
		s.state.Projects[0].Features[0].Title = "登录限流 v2"
		s.live["t1"] = rpc.Live{Thread: "t1", State: "working", Step: "补单元测试", Reply: "新的阶段回报", Size: 1}
		s.version++
	})
	ta.waitText(main, "登录限流 v2")
	ta.waitText(taskWin, "登录限流 v2")
	ta.waitText(taskWin, "补单元测试")
	ta.waitText(taskWin, "新的阶段回报")
	if taskWin.title != "登录限流 v2" {
		t.Errorf("task window title did not update: %q", taskWin.title)
	}
	_, maxW, _ := s.watchStats()
	if maxW != 1 {
		t.Fatalf("max concurrent watches = %d, want 1", maxW)
	}

	// Esc inside task window goes up one level (from full conversation back to task page), never closes window.
	mustClick(t, taskWin.tt, "打开对话")
	ta.waitText(taskWin, "返回")
	taskWin.tt.Key(0, ui.KeyEscape)
	ta.waitText(taskWin, "登录每分钟最多 5 次。")
	taskWin.tt.Key(0, ui.KeyEscape)
	ta.frame()
	if taskWin.closed {
		t.Fatal("Esc at task root must not close the task window")
	}
	// Cmd+W closes only the current window.
	taskWin.tt.Key(ui.Cmd, ui.KeyW)
	ta.waitCond("task window closed by Cmd+W", func() bool { return taskWin.closed })
	if main.closed {
		t.Fatal("Cmd+W on task window must not close main window")
	}
}

// Answering an ask card in one window immediately blocks and collapses it in
// the other window, sending only one answer RPC.
func TestMultiWindowAskAnswerCollapsesBothAndSendsOnce(t *testing.T) {
	s := multiWindowFixture(t)
	var mu sync.Mutex
	block := make(chan struct{})
	s.hook = func(q rpc.Request) (rpc.Response, error, bool) {
		if q.Op != "answer" {
			return rpc.Response{}, nil, false
		}
		mu.Lock()
		ch := block
		mu.Unlock()
		if ch != nil {
			<-ch
		}
		// Simulate superiud moving thread out of needs_you once answered.
		s.push(func() {
			s.live["t1"] = rpc.Live{Thread: "t1", State: "working", Step: "按选择继续", Size: 1}
		})
		return rpc.Response{}, nil, true
	}

	ta, main := openTestApp(t, s)
	ta.waitText(main, "登录限流")
	mustClick(t, main.tt, "登录限流")
	ta.waitText(main, "旧入口要保留吗？")

	mustClick(t, main.tt, "更多")
	if err := main.tt.ChooseMenuItem("在新窗口中打开"); err != nil {
		t.Fatal(err)
	}
	taskWin := ta.waitWindow(winTask, "p", "f1")
	ta.waitText(taskWin, "旧入口要保留吗？")

	// Answer in the task window while RPC is in flight -> main window immediately shows 正在送出… and cannot double-send.
	mustClick(t, taskWin.tt, "确认")
	ta.waitText(taskWin, "正在送出…")
	ta.waitText(main, "正在送出…")
	_ = main.tt.Click("正在送出…")
	ta.frame()
	ta.waitCond("single answer RPC", func() bool { return len(s.callsOf("answer")) == 1 })

	// Release RPC -> server pushes working -> ask card collapses in BOTH windows.
	close(block)
	ta.waitGone(taskWin, "旧入口要保留吗？")
	ta.waitGone(main, "旧入口要保留吗？")
	if got := s.callsOf("answer"); len(got) != 1 {
		t.Fatalf("expected 1 answer RPC, got %+v", got)
	}
}

// Drafts and pending bubbles for the same thread are shared across windows,
// and sending from one clears the draft in both so it cannot send twice.
func TestMultiWindowSharedDraftAndBubbles(t *testing.T) {
	s := multiWindowFixture(t)
	s.live["t1"] = rpc.Live{Thread: "t1", State: "idle", Reply: "等你指示。", Size: 1}
	block := make(chan struct{})
	s.hook = func(q rpc.Request) (rpc.Response, error, bool) {
		if q.Op == "send" {
			<-block
			return rpc.Response{Delivery: "sent"}, nil, true
		}
		return rpc.Response{}, nil, false
	}

	ta, main := openTestApp(t, s)
	ta.waitText(main, "登录限流")
	mustClick(t, main.tt, "登录限流")
	ta.waitText(main, "等你指示。")

	mustClick(t, main.tt, "更多")
	if err := main.tt.ChooseMenuItem("在新窗口中打开"); err != nil {
		t.Fatal(err)
	}
	taskWin := ta.waitWindow(winTask, "p", "f1")
	ta.waitText(taskWin, "等你指示。")

	// Typing in task window immediately appears in main window's draft box.
	mustClick(t, taskWin.tt, "消息草稿")
	taskWin.tt.Type("共用草稿内容")
	ta.waitText(main, "共用草稿内容")

	// Sending from task window shows the sending bubble in BOTH windows and clears draft in both.
	taskWin.tt.Key(0, ui.KeyEnter)
	ta.waitText(taskWin, "发送中…")
	ta.waitText(main, "发送中…")

	// Draft is cleared in both windows and no 发送 button can send a second copy.
	if got := ta.app.talk("p", "t1").draft.Peek(); got != "" {
		t.Fatalf("shared draft not cleared after send: %q", got)
	}
	for _, a := range main.tt.AccessAll() {
		if a.Role == ui.RoleButton && a.Name == "发送" && !a.Disabled {
			t.Fatalf("main window 发送 should be disabled after draft sent in task window: %+v", a)
		}
	}
	ta.waitCond("single send RPC started", func() bool { return len(s.callsOf("send")) == 1 })

	close(block)
	s.push(func() {
		s.messages["t1"] = append(s.messages["t1"], harness.Message{ID: "tm4", Role: "user", Text: "共用草稿内容", At: 50})
		s.live["t1"] = rpc.Live{Thread: "t1", State: "working", Step: "处理新指令", Size: 2}
	})
	ta.waitGone(taskWin, "发送中…")
	ta.waitGone(main, "发送中…")
	if got := s.callsOf("send"); len(got) != 1 {
		t.Fatalf("expected 1 send RPC, got %+v", got)
	}
}

// Closing the main window leaves the task window alive: drafts stay, watch
// keeps delivering updates, and the user can still send replies.
func TestCloseMainWindowKeepsTaskWindowAliveAndUpdating(t *testing.T) {
	s := multiWindowFixture(t)
	s.live["t1"] = rpc.Live{Thread: "t1", State: "idle", Reply: "初始回复。", Size: 1}

	ta, main := openTestApp(t, s)
	ta.waitText(main, "登录限流")
	if err := main.tt.RightClick("登录限流"); err != nil {
		t.Fatal(err)
	}
	if err := main.tt.ChooseMenuItem("在新窗口中打开"); err != nil {
		t.Fatal(err)
	}
	taskWin := ta.waitWindow(winTask, "p", "f1")
	ta.waitText(taskWin, "初始回复。")

	// Type a draft before closing main window.
	mustClick(t, taskWin.tt, "消息草稿")
	taskWin.tt.Type("关主窗后的草稿")
	ta.frame()

	// Close the main window.
	main.closeNow()
	ta.frame()
	if !main.closed || taskWin.closed {
		t.Fatalf("main.closed=%v taskWin.closed=%v", main.closed, taskWin.closed)
	}
	// Closing must NOT stop any thread or drop the draft.
	if got := s.callsOf("stop"); len(got) != 0 {
		t.Fatalf("closing main window stopped threads: %+v", got)
	}
	if !taskWin.tt.HasExactText("关主窗后的草稿") {
		t.Fatalf("draft lost after closing main window: %q", taskWin.tt.Texts())
	}

	// Server pushes an update -> task window receives it through the single app-level watch.
	s.push(func() {
		s.live["t1"] = rpc.Live{Thread: "t1", State: "working", Step: "主窗关后仍在更新", Size: 1}
	})
	ta.waitText(taskWin, "主窗关后仍在更新")

	// Task window can still send the draft.
	mustClick(t, taskWin.tt, "发送")
	ta.waitCond("send after main closed", func() bool { return len(s.callsOf("send")) == 1 })
	if got := s.callsOf("send")[0].Text; got != "关主窗后的草稿" {
		t.Errorf("sent = %q, want 关主窗后的草稿", got)
	}
}

// Per-window state (scroll position, expanded rows, selected task) is
// independent between windows, including the standalone task list window.
func TestMultiWindowIndependentScrollExpandAndSelection(t *testing.T) {
	now := time.Unix(1_000_000, 0).UnixMilli()
	var features []projects.Feature
	live := map[string]rpc.Live{"lead": {Thread: "lead", State: "idle", Size: 1}}
	for i := range 30 {
		tid := fmt.Sprintf("t%02d", i)
		features = append(features, projects.Feature{
			ID: fmt.Sprintf("f%02d", i), Title: fmt.Sprintf("任务项-%02d", i), Status: "doing", UpdatedAt: now,
			Threads: []projects.Thread{{ID: tid, N: i + 1, Agent: "codex"}},
		})
		live[tid] = rpc.Live{Thread: tid, State: "idle", Size: 1}
	}
	s := newFakeServer(t, projects.State{Active: "p", Projects: []projects.Project{{
		ID: "p", Name: "商店", Root: "/work", PrimaryID: "lead",
		ProjectThreads: []projects.Thread{{ID: "lead", Agent: "claude"}},
		Leads:          []projects.Lead{{Thread: "lead"}},
		Features:       features,
	}}}, live)
	s.messages["lead"] = []harness.Message{{ID: "m1", Role: "assistant", Text: "主对话", At: 1}}
	s.messages["t29"] = []harness.Message{
		{ID: "a1", Role: "user", Text: "做一下", At: 10},
		{ID: "a2", Role: "tool", Kind: "read", Title: "读 secret.go", At: 20},
		{ID: "a3", Role: "assistant", Text: "看完了", At: 30},
	}

	ta, main := openTestApp(t, s)
	ta.waitText(main, "任务项-29")

	// Open standalone task list window via right pane "任务菜单" menu.
	mustClick(t, main.tt, "任务菜单")
	if err := main.tt.ChooseMenuItem("在新窗口中打开"); err != nil {
		t.Fatalf("任务菜单 ChooseMenuItem: %v", err)
	}
	listWin := ta.waitWindow(winTaskList, "p", "")
	ta.waitText(listWin, "任务项-29")

	// Scroll listWin down to 任务项-10; main window's task list must stay at top (任务项-29).
	box, ok := listWin.tt.Find("任务项-29")
	if !ok {
		t.Fatal("missing 任务项-29 in listWin")
	}
	p := ui.Point{X: box.X + box.W/2, Y: box.Y + 80}
	listWin.tt.MoveTo(p)
	for range 40 {
		if r, ok := listWin.tt.Find("任务项-10"); ok && r.Y > 200 && r.Y < 520 {
			break
		}
		listWin.tt.Scroll(p, 0, 80)
	}
	if !listWin.tt.HasText("任务项-10") {
		t.Fatalf("listWin did not scroll to 任务项-10: %q", listWin.tt.Texts())
	}
	if !main.tt.HasText("任务项-29") {
		t.Fatalf("scrolling listWin unexpectedly moved main window task list: %q", main.tt.Texts())
	}

	// Clicking a task in listWin expands it inside listWin without changing main window's pane.
	mustClick(t, listWin.tt, "任务项-10")
	ta.waitText(listWin, "返回任务列表")
	if main.tt.HasText("返回任务列表") {
		t.Fatal("opening task in listWin must not change main window selection")
	}
	// Back to list in listWin keeps listWin's scroll position.
	mustClick(t, listWin.tt, "返回任务列表")
	ta.waitText(listWin, "任务项-10")

	// Open 任务项-29's full conversation in both main window and a dedicated task window;
	// expanding a tool fold in one must NOT expand it in the other.
	mustClick(t, main.tt, "任务项-29")
	ta.waitText(main, "打开对话")
	mustClick(t, main.tt, "更多")
	if err := main.tt.ChooseMenuItem("在新窗口中打开"); err != nil {
		t.Fatal(err)
	}
	taskWin := ta.waitWindow(winTask, "p", "f29")
	ta.waitText(taskWin, "打开对话")

	mustClick(t, main.tt, "打开对话")
	mustClick(t, taskWin.tt, "打开对话")
	ta.waitText(main, "读了 1 个文件")
	ta.waitText(taskWin, "读了 1 个文件")

	mustClick(t, taskWin.tt, "读了 1 个文件")
	ta.waitText(taskWin, "读 secret.go")
	ta.frame()
	if main.tt.HasText("读 secret.go") {
		t.Fatal("expanding tool fold in taskWin must not expand it in main window")
	}
}

// Archiving a task or removing its project shows a clear notice in the task
// window instead of going blank or jumping to another task.
func TestTaskWindowArchivedAndProjectGoneNotices(t *testing.T) {
	s := multiWindowFixture(t)
	ta, main := openTestApp(t, s)
	ta.waitText(main, "登录限流")

	if err := main.tt.RightClick("登录限流"); err != nil {
		t.Fatal(err)
	}
	if err := main.tt.ChooseMenuItem("在新窗口中打开"); err != nil {
		t.Fatal(err)
	}
	taskWin := ta.waitWindow(winTask, "p", "f1")
	ta.waitText(taskWin, "登录每分钟最多 5 次。")

	// Archive f1 on dev -> task window shows archived notice, keeps title, does NOT jump to f2.
	s.push(func() {
		s.state.Projects[0].Features[0].Archived = true
		s.version++
	})
	ta.waitText(taskWin, "这条任务已归档")
	if !taskWin.tt.HasText("登录限流") {
		t.Errorf("archived task window lost task title: %q", taskWin.tt.Texts())
	}
	if taskWin.tt.HasText("首页改版") {
		t.Errorf("archived task window jumped to another task: %q", taskWin.tt.Texts())
	}

	// Remove the project on dev -> task window explains the project is gone, not blank.
	s.push(func() {
		s.state.Projects = nil
		s.version++
	})
	ta.waitText(taskWin, "这个项目已经不在了")
	if len(strings.Join(taskWin.tt.Texts(), "")) == 0 {
		t.Fatal("task window became blank after project removal")
	}
}

// Notifications are suppressed whenever ANY SuperIU window is active; clicking
// a notification focuses an existing task window or focuses/reopens main.
func TestMultiWindowNotificationsAndClickRouting(t *testing.T) {
	s := multiWindowFixture(t)
	s.live["t1"] = rpc.Live{Thread: "t1", State: "idle", Size: 1}
	s.live["t2"] = rpc.Live{Thread: "t2", State: "idle", Size: 1}

	ta, main := openTestApp(t, s)
	ta.waitText(main, "登录限流")

	if err := main.tt.RightClick("登录限流"); err != nil {
		t.Fatal(err)
	}
	if err := main.tt.ChooseMenuItem("在新窗口中打开"); err != nil {
		t.Fatal(err)
	}
	taskWin := ta.waitWindow(winTask, "p", "f1")
	ta.waitText(taskWin, "登录每分钟最多 5 次。")

	// Main is inactive, taskWin is active -> NO notification sent.
	ta.setActive(taskWin)
	s.push(func() {
		s.live["t2"] = rpc.Live{Thread: "t2", State: "needs_you", Ask: &harness.Ask{ID: "q1", Question: "任务窗在前台时的问题"}}
	})
	ta.waitText(main, "任务窗在前台时的问题")
	if got := s.notifications(); len(got) != 0 {
		t.Fatalf("notification sent while task window active: %+v", got)
	}

	// Main is active, taskWin is inactive -> NO notification sent.
	ta.setActive(main)
	s.push(func() {
		s.live["t2"] = rpc.Live{Thread: "t2", State: "needs_you", Ask: &harness.Ask{ID: "q2", Question: "主窗在前台时的问题"}}
	})
	ta.waitText(main, "主窗在前台时的问题")
	if got := s.notifications(); len(got) != 0 {
		t.Fatalf("notification sent while main window active: %+v", got)
	}

	// All windows inactive -> notifications ARE sent for both t1 and t2.
	ta.deactivateAll()
	s.push(func() {
		s.live["t1"] = rpc.Live{Thread: "t1", State: "needs_you", Ask: &harness.Ask{ID: "q3", Question: "t1 后台问题"}}
		s.live["t2"] = rpc.Live{Thread: "t2", State: "needs_you", Ask: &harness.Ask{ID: "q4", Question: "t2 后台问题"}}
	})
	ta.waitCond("two background notifications", func() bool { return len(s.notifications()) == 2 })

	var notifT1, notifT2 recordedNotif
	for _, n := range s.notifications() {
		switch n.id {
		case "ask:t1":
			notifT1 = n
		case "ask:t2":
			notifT2 = n
		}
	}
	if notifT1.open == nil || notifT2.open == nil {
		t.Fatalf("missing expected notifications: %+v", s.notifications())
	}

	// Clicking t1 notification focuses its already-open task window (does NOT expand in main).
	taskFocusBefore := taskWin.focusCount
	notifT1.open()
	ta.frame()
	if taskWin.focusCount != taskFocusBefore+1 {
		t.Fatalf("clicking t1 notification did not focus existing taskWin: focus=%d", taskWin.focusCount)
	}
	if main.tt.HasText("返回任务列表") {
		t.Fatal("clicking t1 notification should not switch main window when taskWin is open")
	}

	// Close main window, then click t2 notification -> reopens main window and expands f2!
	main.closeNow()
	ta.frame()
	notifT2.open()
	reopened := ta.waitWindow(winMain, "", "")
	ta.waitText(reopened, "t2 后台问题")
	ta.waitText(reopened, "返回任务列表")
}
