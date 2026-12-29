package main

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/Kayphoon/SuperIU/internal/harness"
	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
	"github.com/egoist/mygo/ui"
)

func TestThreeTierBreakpoints(t *testing.T) {
	s := multiWindowFixture(t)
	const inPage = "登录每分钟最多 5 次。"

	// Wide (>=1180): the sidebar lists the tasks, and an open one stands
	// beside the chat, which stays usable.
	tt := openTestUI(t, s, 1200, 860)
	waitText(t, tt, "主对话已就绪")
	waitText(t, tt, "登录限流")
	if _, ok := tt.Find("侧栏"); ok {
		t.Fatal("wide (1200) should not show the 侧栏 button")
	}
	mustClick(t, tt, "登录限流")
	waitText(t, tt, inPage)
	page, _ := tt.Find(inPage)
	chat, ok := tt.Find("主对话已就绪")
	if !ok || chat.X+chat.W > page.X {
		t.Fatalf("wide task page should stand beside the chat: chat=%+v page=%+v", chat, page)
	}

	// Medium (820..1179): it lies over the chat, at the window's end.
	tt.Resize(1000, 860)
	waitText(t, tt, inPage)
	page, ok = tt.Find(inPage)
	if !ok || page.X < 1000-taskPaneW {
		t.Fatalf("medium task page should lie at the right: box=%+v ok=%v", page, ok)
	}
	tt.ClickAt(ui.Point{X: 400, Y: 300})
	tt.Advance(250 * time.Millisecond)
	waitGone(t, tt, inPage)
	mustClick(t, tt, "任务栏")
	waitText(t, tt, "登录限流")
	tt.ClickAt(ui.Point{X: 400, Y: 300})
	tt.Advance(250 * time.Millisecond)
	waitGone(t, tt, "登录限流")

	// Compact (<820): the sidebar is a drawer, and the task pane takes the window.
	tt.Resize(760, 860)
	if tt.HasText("dev · 已连接") {
		t.Fatal("compact (760) should not keep the sidebar docked")
	}
	mustClick(t, tt, "侧栏")
	waitText(t, tt, "dev · 已连接")
	tt.ClickAt(ui.Point{X: 500, Y: 300})
	tt.Advance(250 * time.Millisecond)
	waitGone(t, tt, "dev · 已连接")
	mustClick(t, tt, "任务栏")
	waitText(t, tt, "登录限流")
	mustClick(t, tt, "登录限流")
	waitText(t, tt, inPage)
	page, ok = tt.Find(inPage)
	if !ok || page.X > 60 {
		t.Fatalf("compact task page should fill the window: box=%+v ok=%v", page, ok)
	}
}

// The window's own buttons lie over whatever pane starts at its left edge.
func TestKeepsClearOfWindowButtons(t *testing.T) {
	s := multiWindowFixture(t)
	tt := openTestUI(t, s, 1200, 860)
	tt.SetTitleBar(ui.TitleBar{Height: topBarH, Left: 72, Bottom: 34, ControlsLeft: 20})
	waitText(t, tt, "主对话已就绪")
	if r, ok := tt.Find("搜索"); !ok || r.X < 92 {
		t.Errorf("task pane tools under the window buttons: %+v", r)
	}
	tt.Resize(760, 860)
	if r, ok := tt.Find("侧栏"); !ok || r.X < 72 {
		t.Errorf("compact 侧栏 under the window buttons: %+v", r)
	}
	mustClick(t, tt, "任务栏")
	waitText(t, tt, "登录限流")
	if r, ok := tt.Find("搜索"); !ok || r.X < 92 {
		t.Errorf("compact task list tools under the window buttons: %+v", r)
	}
	mustClick(t, tt, "登录限流")
	waitText(t, tt, "登录每分钟最多 5 次。")
	if r, ok := tt.Find("返回任务列表"); !ok || r.X < 92 {
		t.Errorf("task page tools under the window buttons: %+v", r)
	}
}

func TestDrawerOpenClosePreservesChatScrollDraftFocus(t *testing.T) {
	st, live := baseProject()
	s := newFakeServer(t, st, live)
	var msgs []harness.Message
	for i := range 60 {
		msgs = append(msgs, harness.Message{ID: fmt.Sprintf("m%d", i), Role: "assistant", Text: fmt.Sprintf("对话条目-%02d", i), At: int64(i + 1)})
	}
	s.messages["lead"] = msgs

	tt := openTestUI(t, s, 1000, 860)
	waitText(t, tt, "对话条目-59")

	// Scroll chat up away from end.
	box, ok := tt.Find("对话条目-59")
	if !ok {
		t.Fatal("missing latest message")
	}
	p := ui.Point{X: box.X + box.W/2, Y: box.Y - 120}
	tt.MoveTo(p)
	for range 30 {
		if tt.HasText("对话条目-30") {
			break
		}
		tt.Scroll(p, 0, -100)
	}
	waitText(t, tt, "回到最新")
	anchorBefore, ok := tt.Find("对话条目-30")
	if !ok {
		t.Fatal("对话条目-30 not visible after scroll")
	}

	// Focus composer and write a draft.
	mustClick(t, tt, "消息草稿")
	tt.Type("抽屉开关不丢草稿")
	if !tt.Focused("消息草稿") {
		t.Fatal("composer not focused before opening drawer")
	}

	// Open the task pane and a task over the chat, then close by clicking beside it.
	mustClick(t, tt, "任务栏")
	waitText(t, tt, "登录限流")
	mustClick(t, tt, "登录限流")
	waitText(t, tt, "关闭任务")
	tt.ClickAt(ui.Point{X: 400, Y: 300})
	tt.Advance(250 * time.Millisecond)
	waitGone(t, tt, "关闭任务")

	if !tt.HasExactText("抽屉开关不丢草稿") {
		t.Fatalf("draft lost after drawer open/close: %q", tt.Texts())
	}
	anchorAfter, ok := tt.Find("对话条目-30")
	if !ok || anchorAfter.Y != anchorBefore.Y {
		t.Errorf("scroll jumped after drawer open/close: Y=%v -> Y=%v (ok=%v)", anchorBefore.Y, anchorAfter.Y, ok)
	}
}

func TestResizeAcrossBreakpointsPreservesChatState(t *testing.T) {
	st, live := baseProject()
	s := newFakeServer(t, st, live)
	var msgs []harness.Message
	for i := range 60 {
		msgs = append(msgs, harness.Message{ID: fmt.Sprintf("m%d", i), Role: "assistant", Text: fmt.Sprintf("缩放条目-%02d", i), At: int64(i + 1)})
	}
	s.messages["lead"] = msgs

	tt := openTestUI(t, s, 1200, 860)
	waitText(t, tt, "缩放条目-59")

	// Scroll up away from the end and type a draft.
	box, ok := tt.Find("缩放条目-59")
	if !ok {
		t.Fatal("missing latest message")
	}
	p := ui.Point{X: box.X + box.W/2, Y: box.Y - 120}
	tt.MoveTo(p)
	for range 30 {
		if tt.HasText("缩放条目-30") {
			break
		}
		tt.Scroll(p, 0, -100)
	}
	waitText(t, tt, "回到最新")

	mustClick(t, tt, "消息草稿")
	tt.Type("跨断点保留草稿")

	// Resize 1200 -> 1000 -> 760 -> 1200.
	for _, w := range []float32{1000, 760, 1200} {
		tt.Resize(w, 860)
		if !tt.HasExactText("跨断点保留草稿") {
			t.Fatalf("draft lost at width %v: %q", w, tt.Texts())
		}
		if !tt.HasText("回到最新") {
			t.Fatalf("scroll reset to bottom at width %v", w)
		}
		if !tt.HasText("缩放条目-30") {
			t.Fatalf("scroll position lost 缩放条目-30 at width %v", w)
		}
	}
}

func TestEscapeOrderAcrossDrawersAndLevels(t *testing.T) {
	s := multiWindowFixture(t)
	tt := openTestUI(t, s, 1000, 860)
	waitText(t, tt, "主对话已就绪")

	// Open task pane -> f1 -> its diff -> Esc unwinds one level at a time.
	mustClick(t, tt, "任务栏")
	waitText(t, tt, "登录限流")
	mustClick(t, tt, "登录限流")
	waitText(t, tt, "src/login.go")
	mustClick(t, tt, "src/login.go")
	waitText(t, tt, "@@ -1,2 +1,3 @@")
	tt.Key(0, ui.KeyEscape)
	waitText(t, tt, "登录每分钟最多 5 次。")
	tt.Key(0, ui.KeyEscape)
	waitGone(t, tt, "登录每分钟最多 5 次。")
	waitText(t, tt, "登录限流")
	tt.Key(0, ui.KeyEscape)
	tt.Advance(250 * time.Millisecond)
	waitGone(t, tt, "登录限流")
	waitText(t, tt, "主对话已就绪")

	// Compact (<820): Esc closes sidebar drawer.
	tt.Resize(760, 860)
	mustClick(t, tt, "侧栏")
	waitText(t, tt, "dev · 已连接")
	tt.Key(0, ui.KeyEscape)
	tt.Advance(250 * time.Millisecond)
	waitGone(t, tt, "dev · 已连接")
}

func TestTaskGroupsCollapseAndSearchExpand(t *testing.T) {
	now := time.Unix(1_000_000, 0).UnixMilli()
	s := newFakeServer(t, projects.State{Active: "p", Projects: []projects.Project{{
		ID: "p", Name: "商店", Root: "/work", PrimaryID: "lead",
		ProjectThreads: []projects.Thread{{ID: "lead", Agent: "claude"}},
		Leads:          []projects.Lead{{Thread: "lead"}},
		Features: []projects.Feature{
			{ID: "f1", Title: "进行中任务甲", Status: "doing", UpdatedAt: now, Threads: []projects.Thread{{ID: "t1", N: 1, Agent: "codex"}}},
			{ID: "f2", Title: "已完成任务乙", Status: "done", UpdatedAt: now, Threads: []projects.Thread{{ID: "t2", N: 2, Agent: "codex"}}},
		},
	}}}, map[string]rpc.Live{
		"lead": {Thread: "lead", State: "idle", Size: 1},
		"t1":   {Thread: "t1", State: "working", Step: "写代码"},
		"t2":   {Thread: "t2", State: "done", Reply: "已上线"},
	})
	s.messages["lead"] = []harness.Message{{ID: "1", Role: "assistant", Text: "好", At: 1}}

	tt := openTestUI(t, s, 1360, 860)
	waitText(t, tt, "进行中任务甲")
	waitText(t, tt, "已完成")

	// Done group is collapsed by default.
	if tt.HasText("已完成任务乙") {
		t.Fatal("done group should be collapsed by default")
	}

	// Clicking done group expands it, clicking again collapses it.
	mustClick(t, tt, "已完成")
	waitText(t, tt, "已完成任务乙")
	mustClick(t, tt, "已完成")
	waitGone(t, tt, "已完成任务乙")

	// Collapse doing group as well (the composer running strip still shows it,
	// so check the exact task-list row text).
	mustClick(t, tt, "进行中")
	waitCond(t, tt, "gone task row 进行中任务甲", func() bool { return !tt.HasExactText("进行中任务甲") })

	// Searching expands all matching collapsed groups.
	mustClick(t, tt, "搜索")
	waitText(t, tt, "搜索任务")
	tt.Type("任务")
	waitCond(t, tt, "task row 进行中任务甲", func() bool { return tt.HasExactText("进行中任务甲") })
	waitText(t, tt, "已完成任务乙")

	// Closing search restores per-window collapsed state.
	mustClick(t, tt, "搜索")
	waitGone(t, tt, "已完成任务乙")
	waitCond(t, tt, "gone task row 进行中任务甲", func() bool { return !tt.HasExactText("进行中任务甲") })
}

func TestLongTaskTitleNeverSqueezesTime(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	longTitle := "为移动端与桌面端多租户认证登录接口补充按账号和来源地址维度的滑动窗口限流与审计日志"
	s := newFakeServer(t, projects.State{Active: "p", Projects: []projects.Project{{
		ID: "p", Name: "商店", Root: "/work", PrimaryID: "lead",
		ProjectThreads: []projects.Thread{{ID: "lead", Agent: "claude"}},
		Leads:          []projects.Lead{{Thread: "lead"}},
		Features: []projects.Feature{
			{ID: "f0", Title: "短标题", Status: "doing", UpdatedAt: now.Add(-5 * time.Minute).UnixMilli(), Threads: []projects.Thread{{ID: "t0", N: 1, Agent: "codex"}}},
			{ID: "f1", Title: longTitle, Status: "doing", UpdatedAt: now.Add(-8 * time.Minute).UnixMilli(), Threads: []projects.Thread{{ID: "t1", N: 2, Agent: "codex"}}},
		},
	}}}, map[string]rpc.Live{
		"lead": {Thread: "lead", State: "idle", Size: 1},
		"t0":   {Thread: "t0", State: "working", Step: "写代码"},
		"t1":   {Thread: "t1", State: "working", Step: "写测试"},
	})
	s.messages["lead"] = []harness.Message{{ID: "1", Role: "assistant", Text: "好", At: 1}}

	tt := openTestUI(t, s, 1200, 860, ui.TesterOptions{Now: now})
	waitText(t, tt, "5 分钟前")
	waitText(t, tt, "8 分钟前")

	shortRow, okSR := tt.Find("短标题")
	longRow, okLR := tt.Find(longTitle)
	shortTime, okST := tt.Find("5 分钟前")
	longTime, okLT := tt.Find("8 分钟前")
	if !okSR || !okLR || !okST || !okLT {
		t.Fatalf("missing boxes: shortRow=%v longRow=%v shortTime=%v longTime=%v", okSR, okLR, okST, okLT)
	}
	// Long title must clamp to one line (same row height as short title).
	if longRow.H != shortRow.H {
		t.Errorf("long title wrapped row height: long=%v short=%v", longRow.H, shortRow.H)
	}
	// Time label must keep full width, same right alignment, and stay inside window bounds.
	if longTime.W < shortTime.W-2 || longTime.H != shortTime.H {
		t.Errorf("time label squeezed: long=%+v short=%+v", longTime, shortTime)
	}
	if longTime.X+longTime.W > 1200.5 {
		t.Errorf("time label pushed out of window: %+v", longTime)
	}
	if diff := (longTime.X + longTime.W) - (shortTime.X + shortTime.W); diff < -1 || diff > 1 {
		t.Errorf("time right edge shifted by %v: long=%+v short=%+v", diff, longTime, shortTime)
	}
}

func TestComposerSendStopToggle(t *testing.T) {
	st, live := baseProject()
	live["lead"] = rpc.Live{Thread: "lead", State: "working", Step: "正在拆分任务", Size: 1}
	s := newFakeServer(t, st, live)
	s.messages["lead"] = []harness.Message{{ID: "1", Role: "assistant", Text: "正在处理", At: 10}}

	tt := openTestUI(t, s, 1200, 860)
	waitText(t, tt, "正在处理")

	// Thread is working + empty draft -> Stop button shows, Send button does not.
	if _, ok := tt.Find("停止"); !ok {
		t.Fatalf("expected 停止 button while working with empty draft: %q", tt.Texts())
	}
	if _, ok := tt.Find("发送"); ok {
		t.Fatal("发送 button should be replaced by 停止 while working with empty draft")
	}

	// Typing draft while still working flips button back to 发送.
	mustClick(t, tt, "消息草稿")
	tt.Type("补充一句")
	waitCond(t, tt, "发送 button shown", func() bool { _, ok := tt.Find("发送"); return ok })
	if _, ok := tt.Find("停止"); ok {
		t.Fatal("停止 button should switch to 发送 when draft is non-empty")
	}

	// Sending clears draft -> flips back to 停止 while still working.
	mustClick(t, tt, "发送")
	waitCond(t, tt, "send RPC", func() bool { return len(s.callsOf("send")) == 1 })
	waitCond(t, tt, "back to 停止", func() bool { _, ok := tt.Find("停止"); return ok })

	// Clicking 停止 sends Op: stop.
	mustClick(t, tt, "停止")
	waitCond(t, tt, "stop RPC", func() bool { return len(s.callsOf("stop")) == 1 })

	// Once idle with empty draft -> disabled 发送 button returns.
	s.push(func() {
		s.live["lead"] = rpc.Live{Thread: "lead", State: "idle", Size: 1}
	})
	waitCond(t, tt, "idle 发送 button", func() bool {
		btn, ok := tt.AccessByRole(ui.RoleButton, "发送")
		return ok && btn.Disabled
	})
}

func TestTaskListWindowScreenshots(t *testing.T) {
	for _, dark := range []bool{false, true} {
		mode := "light"
		if dark {
			mode = "dark"
		}
		t.Run("460-"+mode, func(t *testing.T) {
			s := multiWindowFixture(t)
			s.state.Projects[0].Features = append(s.state.Projects[0].Features,
				projects.Feature{ID: "f3", Title: "登录流程时序图导出核对", Status: "review", UpdatedAt: time.Unix(1_000_000, 0).UnixMilli(), Threads: []projects.Thread{{ID: "t3", N: 3, Agent: "pi"}}},
				projects.Feature{ID: "f4", Title: "补齐健康检查日志", Status: "done", UpdatedAt: time.Unix(1_000_000, 0).UnixMilli()},
			)
			s.live["t3"] = rpc.Live{Thread: "t3", State: "done", Reply: "时序图已导出。"}
			s.tasks["f2"] = &rpc.Task{
				Summary: "首页标题改版完成。",
				Outputs: []rpc.Output{{Thread: "t2", Path: "web/home.css", Kind: "code", Status: "changed", Added: 14, Removed: 4, Preview: ".hero-title {\n  font-size: 15px;\n}"}},
			}
			s.tasks["f3"] = &rpc.Task{
				Summary: "时序图已生成。",
				Outputs: []rpc.Output{{Thread: "t3", Path: "docs/login-flow.png", Kind: "image", Status: "added"}},
			}

			ta, main := openTestApp(t, s, ui.TesterOptions{Dark: dark})
			ta.waitText(main, "登录限流")
			mustClick(t, main.tt, "项目更多")
			if err := main.tt.ChooseMenuItem("在新窗口中打开任务列表"); err != nil {
				t.Fatal(err)
			}
			listWin := ta.waitWindow(winTaskList, "p", "")
			ta.waitText(listWin, "时序图已导出。")
			saveShot(t, listWin.tt, fmt.Sprintf("460-%s-list-window", mode))
			_ = strings.TrimSpace(listWin.title)
		})
	}
}

func TestTaskListAlignment(t *testing.T) {
	s := multiWindowFixture(t)
	tt := openTestUI(t, s, 1360, 860)
	waitText(t, tt, "登录限流")
	head, ok1 := tt.Find("待验收")
	first, ok2 := tt.Find("登录限流")
	second, ok3 := tt.Find("首页改版")
	if !ok1 || !ok2 || !ok3 {
		t.Fatalf("missing boxes: %v %v %v", ok1, ok2, ok3)
	}
	// The group titles and the tasks share their edges.
	for name, r := range map[string]ui.Rect{"登录限流": first, "首页改版": second} {
		if math.Abs(float64(r.X-head.X)) > .5 || math.Abs(float64(r.W-head.W)) > .5 {
			t.Errorf("%s box = %+v, want the edges of %+v", name, r, head)
		}
	}
	// When wide=true, both rows show their second line and share the same height.
	if first.H <= btnH || first.H != second.H {
		t.Errorf("rows height = (%v, %v), want > %v and equal", first.H, second.H, btnH)
	}
}

func TestComposersGrow(t *testing.T) {
	s := multiWindowFixture(t)
	tt := openTestUI(t, s, 1360, 860)
	waitText(t, tt, "主对话已就绪")

	// The page of a task has one line, with its button in the middle of it.
	mustClick(t, tt, "登录限流")
	waitText(t, tt, "登录每分钟最多 5 次。")
	line, ok := tt.Find("回复输入区")
	if !ok || line.H > 32 {
		t.Errorf("reply line = %+v, want one line", line)
	}
	tt.Key(0, ui.KeyEscape)
	waitGone(t, tt, "登录每分钟最多 5 次。")

	before, _ := tt.Find("消息输入区")
	mustClick(t, tt, "消息草稿")
	tt.Type("第一行内容")
	tt.Key(ui.Shift, ui.KeyEnter)
	tt.Type("第二行内容")
	tt.Key(ui.Shift, ui.KeyEnter)
	tt.Type("第三行内容")
	after, ok := tt.Find("消息输入区")
	if !ok || math.Abs(float64(after.H-before.H-48)) > 1 {
		t.Errorf("composer grew from %v to %v on three lines, want two lines more", before.H, after.H)
	}
}

func TestCodeBlockHorizontalScroll(t *testing.T) {
	wideCode := `limiter := ratelimit.NewSlidingWindow(ratelimit.Config{Window: time.Minute, MaxPerAccount: 5, MaxPerIP: 20, KeyPrefix: "superiu:auth:login:sliding:window:v2", BurstFactor: 2})`
	st, live := baseProject()
	s := newFakeServer(t, st, live)
	s.messages["lead"] = []harness.Message{
		{ID: "1", Role: "assistant", Text: "配置示例如下：\n\n```go\n" + wideCode + "\n```", At: 100},
	}

	tt := openTestUI(t, s, 1200, 860)
	waitText(t, tt, "配置示例如下：")

	codeBox, okBox := tt.Find("Code, go")
	codeSpan, okSpan := tt.Find(wideCode)
	if !okBox || !okSpan {
		t.Fatalf("missing code block elements: box=%v span=%v texts=%q", okBox, okSpan, tt.Texts())
	}
	if codeBox.W > chatMaxW {
		t.Errorf("code block stretched past the chat column: W=%v max=%v", codeBox.W, chatMaxW)
	}
	if codeSpan.W <= codeBox.W+100 {
		t.Fatalf("expected wide code line to overflow code box: spanW=%v boxW=%v", codeSpan.W, codeBox.W)
	}

	// Horizontal scroll right inside the code block moves the code text left.
	p := ui.Point{X: codeBox.X + codeBox.W/2, Y: codeSpan.Y + codeSpan.H/2}
	beforeX := codeSpan.X
	tt.Scroll(p, 200, 0)
	after, ok := tt.Find(wideCode)
	if !ok {
		t.Fatal("code line disappeared after horizontal scroll")
	}
	if after.X >= beforeX-50 {
		t.Errorf("code block did not scroll horizontally: beforeX=%v afterX=%v (codeBox=%+v)", beforeX, after.X, codeBox)
	}
	// Scroll back left restores original X.
	tt.Scroll(p, -200, 0)
	back, ok := tt.Find(wideCode)
	if !ok || math.Abs(float64(back.X-beforeX)) > 1 {
		t.Errorf("code block did not scroll back: beforeX=%v backX=%v (ok=%v)", beforeX, back.X, ok)
	}

	// A narrower chat column still constrains and scrolls it.
	tt.Resize(840, 860)
	narrowBox, okNB := tt.Find("Code, go")
	narrowSpan, okNS := tt.Find(wideCode)
	if !okNB || !okNS {
		t.Fatalf("missing code block at 840: box=%v span=%v", okNB, okNS)
	}
	if narrowBox.W > 500 {
		t.Errorf("code block at 840 overflowed chat column: W=%v", narrowBox.W)
	}
	np := ui.Point{X: narrowBox.X + narrowBox.W/2, Y: narrowSpan.Y + narrowSpan.H/2}
	nBefore := narrowSpan.X
	tt.Scroll(np, 200, 0)
	nAfter, _ := tt.Find(wideCode)
	if nAfter.X >= nBefore-50 {
		t.Errorf("code block at 840 did not scroll horizontally: beforeX=%v afterX=%v", nBefore, nAfter.X)
	}
}
