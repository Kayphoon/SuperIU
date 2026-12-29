package main

import (
	"testing"
	"time"

	"github.com/Kayphoon/SuperIU/internal/harness"
	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
	"github.com/egoist/mygo/ui"
)

func progressFixture(t *testing.T) *fakeServer {
	t.Helper()
	now := time.Unix(1_000_000, 0).UnixMilli()
	st := projects.State{
		Active: "p",
		Projects: []projects.Project{
			{
				ID: "p", Name: "商店", Root: "/work/shop", PrimaryID: "lead",
				ProjectThreads: []projects.Thread{
					{ID: "lead0", Agent: "pi"},
					{ID: "lead", Agent: "claude", Model: "claude-opus-4"},
				},
				Leads: []projects.Lead{
					{Thread: "lead0", At: now - 40*60*1000},
					{Thread: "lead", At: now - 30*60*1000},
				},
				Features: []projects.Feature{
					// Legacy single thread (empty batch): must stay independent.
					{
						ID: "fLegacy", Title: "补齐退出日志", Status: "doing", UpdatedAt: now - 28*60*1000,
						Threads: []projects.Thread{{ID: "tLegacy", N: 1, Agent: "pi", Parent: "lead", Batch: "", CreatedAt: now - 28*60*1000}},
					},
					// Four threads in one batch under lead (same Parent + same non-empty Batch).
					{
						ID: "f1", Title: "登录限流", Status: "doing", UpdatedAt: now - 20*60*1000,
						Threads: []projects.Thread{{ID: "t1", N: 2, Agent: "codex", Model: "gpt-5", Parent: "lead", Batch: "b1", CreatedAt: now - 20*60*1000}},
					},
					{
						ID: "f2", Title: "为移动端与桌面端多租户认证接口补充滑动窗口限流和审计落盘", Status: "doing", UpdatedAt: now - 19*60*1000,
						Threads: []projects.Thread{{ID: "t2", N: 3, Agent: "claude", Parent: "lead", Batch: "b1", CreatedAt: now - 19*60*1000}},
					},
					{
						ID: "f3", Title: "首页改版", Status: "review", UpdatedAt: now - 18*60*1000,
						Threads: []projects.Thread{{ID: "t3", N: 4, Agent: "agy", Parent: "lead", Batch: "b1", CreatedAt: now - 18*60*1000}},
					},
					{
						ID: "f4", Title: "清理过期开关", Status: "doing", UpdatedAt: now - 17*60*1000,
						Threads: []projects.Thread{{ID: "t4", N: 5, Agent: "pi", Parent: "lead", Batch: "b1", CreatedAt: now - 17*60*1000}},
					},
					// Two threads in a second batch under lead.
					{
						ID: "f5", Title: "缓存预热", Status: "doing", UpdatedAt: now - 10*60*1000,
						Threads: []projects.Thread{{ID: "t5", N: 6, Agent: "codex", Parent: "lead", Batch: "b2", CreatedAt: now - 10*60*1000}},
					},
					{
						ID: "f6", Title: "指标上报", Status: "done", UpdatedAt: now - 9*60*1000,
						Threads: []projects.Thread{{ID: "t6", N: 7, Agent: "pi", Parent: "lead", Batch: "b2", CreatedAt: now - 9*60*1000}},
					},
					// Same Batch "b1" but different Parent "lead0": must NOT fold into lead's "b1".
					{
						ID: "fOtherParent", Title: "旧主对话同批次", Status: "done", UpdatedAt: now - 35*60*1000,
						Threads: []projects.Thread{{ID: "tOtherParent", N: 8, Agent: "pi", Parent: "lead0", Batch: "b1", CreatedAt: now - 35*60*1000}},
					},
				},
			},
			{
				ID: "p2", Name: "官网", Root: "/work/site", PrimaryID: "lead2",
				ProjectThreads: []projects.Thread{{ID: "lead2", Agent: "claude"}},
				Leads:          []projects.Lead{{Thread: "lead2", At: now - 10*60*1000}},
				Features: []projects.Feature{
					{
						ID: "fSite", Title: "官网首屏动画", Status: "doing", UpdatedAt: now - 5*60*1000,
						Threads: []projects.Thread{{ID: "tSite", N: 1, Agent: "agy", Parent: "lead2", Batch: "s1", CreatedAt: now - 5*60*1000}},
					},
				},
			},
		},
	}
	live := map[string]rpc.Live{
		"lead0": {Thread: "lead0", State: "idle", Size: 1},
		"lead":  {Thread: "lead", State: "idle", Size: 4},
		"lead2": {Thread: "lead2", State: "idle", Size: 1},
		"tLegacy": {
			Thread: "tLegacy", State: "working", Step: "核对进程退出信号",
			Todos: []harness.Todo{
				{Text: "盘点所有 goroutine 退出点", State: "done"},
				{Text: "补齐 SIGTERM 刷盘日志", State: "working"},
				{Text: "补充集成验证", State: "pending"},
			},
		},
		"t1": {
			Thread: "t1", State: "needs_you",
			Ask: &harness.Ask{
				ID:       "a1",
				Question: "旧登录入口要保留兼容吗？",
				Options:  []harness.Option{{Label: "保留", Recommended: true}, {Label: "移除"}},
			},
			Todos: []harness.Todo{
				{Text: "梳理现有登录路由", State: "done"},
				{Text: "确认兼容方案", State: "working"},
				{Text: "实现滑动窗口限流", State: "pending"},
			},
		},
		"t2": {
			Thread: "t2", State: "working", Step: "编写多租户限流中间件与单元测试",
			Todos: []harness.Todo{
				{Text: "提取租户键解析逻辑", State: "done"},
				{Text: "实现内存桶和审计钩子", State: "working"},
				{Text: "补充边界并发测试", State: "pending"},
			},
		},
		"t3": {
			Thread: "t3", State: "done", Reply: "首页标题层级与卡片间距已按新规范对齐。",
			Todos: []harness.Todo{
				{Text: "调整标题字号与行高", State: "done"},
				{Text: "校对深色对比度", State: "done"},
			},
		},
		"t4": {
			Thread: "t4", State: "working", Step: "删除废弃环境变量并回归构建",
			Todos: []harness.Todo{
				{Text: "扫描旧开关引用", State: "done"},
				{Text: "移除冗余分支", State: "working"},
			},
		},
		"t5": {
			Thread: "t5", State: "working", Step: "预加载高频商品索引",
			Todos: []harness.Todo{
				{Text: "统计热点商品", State: "done"},
				{Text: "写入启动预热任务", State: "working"},
			},
		},
		"t6":           {Thread: "t6", State: "done", Reply: "指标已接入。"},
		"tOtherParent": {Thread: "tOtherParent", State: "done", Reply: "旧轮次完成。"},
		"tSite":        {Thread: "tSite", State: "working", Step: "调整动效曲线"},
	}
	s := newFakeServer(t, st, live)
	s.messages["lead0"] = []harness.Message{{ID: "m0", Role: "assistant", Text: "旧主对话已处理。", At: now - 36*60*1000}}
	s.messages["lead"] = []harness.Message{
		{ID: "m1", Role: "user", Text: "先把退出日志补齐，再并行推进登录限流、多租户限流、首页改版和清理旧开关", At: now - 29*60*1000},
		{ID: "m2", Role: "assistant", Text: "先单独派了退出日志，接着把四项主线并行拆出，同时随时可以继续给我发新需求。", At: now - 21*60*1000},
		{ID: "m3", Role: "assistant", Text: "四条线程都已启动，不会阻塞主对话，你可以继续打字。", At: now - 16*60*1000},
		{ID: "m4", Role: "user", Text: "顺便把缓存预热和指标上报也派出去", At: now - 11*60*1000},
		{ID: "m5", Role: "assistant", Text: "已派出这批两条线程，正在后台运行。", At: now - 8*60*1000},
	}
	s.messages["lead2"] = []harness.Message{{ID: "s0", Role: "assistant", Text: "官网主对话在线。", At: now - 9*60*1000}}
	s.tasks["f1"] = &rpc.Task{Summary: "登录限流详细说明。"}
	s.tasks["f2"] = &rpc.Task{Summary: "多租户滑动窗口限流与审计说明。"}
	s.tasks["f3"] = &rpc.Task{Summary: "首页改版总结。"}
	s.tasks["f4"] = &rpc.Task{Summary: "清理过期开关总结。"}
	s.tasks["f5"] = &rpc.Task{Summary: "缓存预热总结。"}
	s.tasks["fLegacy"] = &rpc.Task{Summary: "退出日志总结。"}
	return s
}

func assertInBounds(t *testing.T, name string, box ui.Rect, w, h float32) {
	t.Helper()
	if box.W <= 0 || box.H <= 0 {
		t.Fatalf("%s has empty bounds: %+v", name, box)
	}
	if box.X < 0 || box.Y < 0 || box.X+box.W > w+1 || box.Y+box.H > h+1 {
		t.Fatalf("%s overflows viewport %.0fx%.0f: %+v", name, w, h, box)
	}
}

func assertNoFooterOverlap(t *testing.T, tt *ui.Tester, name string, box ui.Rect) {
	t.Helper()
	if stripBox, ok := tt.Find("活跃线程"); ok && box.Y+box.H > stripBox.Y+1 {
		t.Errorf("%s overlaps running strip: card=%+v strip=%+v", name, box, stripBox)
	}
	if compBox, ok := tt.Find("消息输入区"); ok && box.Y+box.H > compBox.Y+1 {
		t.Errorf("%s overlaps composer: card=%+v composer=%+v", name, box, compBox)
	}
	if box.Y < topBarH-1 {
		t.Errorf("%s overlaps top bar: card=%+v", name, box)
	}
}

func TestBatchFoldHoverClickPinAndJump(t *testing.T) {
	s := progressFixture(t)
	tt := openTestUI(t, s, 1360, 860)

	const (
		legacyRow = "1 条线程 · 补齐退出日志"
		batch4Row = "4 条线程 · 登录限流"
		batch2Row = "2 条线程 · 缓存预热、指标上报"
	)
	waitText(t, tt, legacyRow)
	waitText(t, tt, batch4Row)
	waitText(t, tt, batch2Row)
	saveShot(t, tt, "progress-wide-collapsed")

	// 1. Hover 4-thread row -> card opens -> move pointer into card -> stays open.
	if err := tt.Hover(batch4Row); err != nil {
		t.Fatalf("hover %q: %v", batch4Row, err)
	}
	waitText(t, tt, "线程汇总卡片")
	waitText(t, tt, "旧登录入口要保留兼容吗？")
	waitText(t, tt, "编写多租户限流中间件与单元测试")
	waitText(t, tt, "1/3 步")
	waitText(t, tt, "梳理现有登录路由")
	waitText(t, tt, "提取租户键解析逻辑")

	cardBox, ok := tt.Find("线程汇总卡片")
	if !ok {
		t.Fatal("missing 线程汇总卡片 bounds")
	}
	assertInBounds(t, "hover summary card", cardBox, 1360, 860)
	assertNoFooterOverlap(t, tt, "wide hover summary card", cardBox)
	saveShot(t, tt, "progress-wide-hover-multi")

	// Move pointer from anchor into card panel and wait longer than hoverCloseDelay: must stay open.
	tt.MoveTo(cardBox.Center())
	tt.Advance(300 * time.Millisecond)
	if !tt.HasText("线程汇总卡片") {
		t.Fatal("summary card closed when pointer moved into card")
	}

	// Move pointer completely outside anchor and card: closes after grace delay.
	tt.MoveTo(ui.Point{X: 10, Y: 10})
	tt.Advance(300 * time.Millisecond)
	waitGone(t, tt, "线程汇总卡片")

	// 2. Click single legacy row -> pins open even when pointer leaves -> close button closes it.
	mustClick(t, tt, legacyRow)
	waitText(t, tt, "线程汇总卡片")
	waitText(t, tt, "核对进程退出信号")
	waitText(t, tt, "补齐 SIGTERM 刷盘日志")
	tt.MoveTo(ui.Point{X: 10, Y: 10})
	tt.Advance(300 * time.Millisecond)
	if !tt.HasText("线程汇总卡片") {
		t.Fatal("pinned single-thread card should stay open after pointer leaves")
	}
	saveShot(t, tt, "progress-wide-pin-single")

	mustClick(t, tt, "关闭汇总卡片")
	waitGone(t, tt, "线程汇总卡片")

	// 3. Click 4-thread row to pin -> second click closes it -> pin again & click an item to jump straight to task.
	mustClick(t, tt, batch4Row)
	waitText(t, tt, "线程汇总卡片")
	tt.MoveTo(ui.Point{X: 10, Y: 10})
	tt.Advance(300 * time.Millisecond)
	if !tt.HasText("线程汇总卡片") {
		t.Fatal("pinned multi-thread card should stay open")
	}
	mustClick(t, tt, batch4Row)
	waitGone(t, tt, "线程汇总卡片")

	mustClick(t, tt, batch4Row)
	waitText(t, tt, "线程汇总卡片")
	mustClick(t, tt, "清理过期开关")
	waitGone(t, tt, "线程汇总卡片")
	waitText(t, tt, "清理过期开关总结。")
}

func TestBatchCardKeyboardNavigation(t *testing.T) {
	s := progressFixture(t)
	tt := openTestUI(t, s, 1360, 860)

	const batch2Row = "2 条线程 · 缓存预热、指标上报"
	waitText(t, tt, batch2Row)

	// Focus row -> ArrowDown opens card and focuses first item -> ArrowDown moves to second -> Escape closes card.
	if err := tt.Focus(batch2Row); err != nil {
		t.Fatalf("focus %q: %v", batch2Row, err)
	}
	tt.Key(0, ui.KeyDown)
	waitText(t, tt, "线程汇总卡片")
	waitCond(t, tt, "first card item focused", func() bool { return tt.Focused("缓存预热") })

	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if !tt.Focused("指标上报") {
		t.Fatalf("ArrowDown did not move focus to 指标上报")
	}
	tt.Key(0, ui.KeyUp)
	tt.Frame()
	if !tt.Focused("缓存预热") {
		t.Fatalf("ArrowUp did not move focus back to 缓存预热")
	}

	tt.Key(0, ui.KeyEscape)
	waitGone(t, tt, "线程汇总卡片")

	// Open with Enter, move into list with ArrowDown, press Enter to jump to task.
	if err := tt.Focus(batch2Row); err != nil {
		t.Fatalf("refocus %q: %v", batch2Row, err)
	}
	tt.Key(0, ui.KeyEnter)
	waitText(t, tt, "线程汇总卡片")
	tt.Key(0, ui.KeyDown)
	waitCond(t, tt, "first item focused after Enter", func() bool { return tt.Focused("缓存预热") })
	tt.Key(0, ui.KeyEnter)
	waitGone(t, tt, "线程汇总卡片")
	waitText(t, tt, "缓存预热总结。")
}

func TestWorkingStripEmptyReachabilityAndLiveUpdates(t *testing.T) {
	now := time.Unix(1_000_000, 0).UnixMilli()
	// Start with an empty project "p" whose lead itself is working, plus another project "p2" with a working subthread.
	st := projects.State{
		Active: "p",
		Projects: []projects.Project{
			{
				ID: "p", Name: "商店", Root: "/work/shop", PrimaryID: "lead",
				ProjectThreads: []projects.Thread{{ID: "lead", Agent: "claude"}},
				Leads:          []projects.Lead{{Thread: "lead", At: now}},
			},
			{
				ID: "p2", Name: "官网", Root: "/work/site", PrimaryID: "lead2",
				ProjectThreads: []projects.Thread{{ID: "lead2", Agent: "claude"}},
				Leads:          []projects.Lead{{Thread: "lead2", At: now}},
				Features: []projects.Feature{
					{ID: "fOther", Title: "官网重构", Status: "doing", Threads: []projects.Thread{{ID: "tOther", N: 1, Agent: "agy", Parent: "lead2", CreatedAt: now}}},
				},
			},
		},
	}
	live := map[string]rpc.Live{
		"lead":   {Thread: "lead", State: "working", Step: "拆解需求", Size: 1},
		"lead2":  {Thread: "lead2", State: "idle", Size: 1},
		"tOther": {Thread: "tOther", State: "working", Step: "改官网样式"},
	}
	s := newFakeServer(t, st, live)
	s.messages["lead"] = []harness.Message{{ID: "m0", Role: "assistant", Text: "当前没有子线程在运行。", At: now}}
	s.tasks["f1"] = &rpc.Task{Summary: "子线程一详情。"}
	s.tasks["f3"] = &rpc.Task{Summary: "子线程三详情。"}
	s.tasks["f4"] = &rpc.Task{Summary: "子线程四详情。"}

	tt := openTestUI(t, s, 1360, 860)
	waitText(t, tt, "当前没有子线程在运行。")

	// Empty state: lead is working and p2 has a working subthread, so p's running strip MUST NOT show.
	if _, ok := tt.Find("活跃线程"); ok {
		t.Fatalf("running strip should not show when current project has no working subthreads; texts=%q", tt.Texts())
	}
	saveShot(t, tt, "progress-wide-empty")

	// Push 1 working subthread into p -> strip appears; click jumps directly to task.
	s.push(func() {
		s.state.Projects[0].Features = append(s.state.Projects[0].Features, projects.Feature{
			ID: "f1", Title: "核心接口限流", Status: "doing", UpdatedAt: now + 1000,
			Threads: []projects.Thread{{ID: "t1", N: 1, Agent: "codex", Parent: "lead", Batch: "b1", CreatedAt: now + 1000}},
		})
		s.live["t1"] = rpc.Live{
			Thread: "t1", State: "working", Step: "读中间件源码",
			Todos: []harness.Todo{{Text: "读代码", State: "done"}, {Text: "写限流", State: "working"}, {Text: "跑单测", State: "pending"}},
		}
		s.version++
	})
	waitText(t, tt, "活跃线程：核心接口限流")
	stripBox, ok := tt.Find("活跃线程")
	if !ok {
		t.Fatal("missing 活跃线程 strip")
	}
	if stripBox.H > 38 {
		t.Errorf("running strip wrapped beyond one line: %+v", stripBox)
	}
	if compBox, ok := tt.Find("消息输入区"); ok && stripBox.Y+stripBox.H > compBox.Y+2 {
		t.Errorf("running strip overlaps composer: strip=%+v composer=%+v", stripBox, compBox)
	}
	mustClick(t, tt, "活跃线程：核心接口限流")
	waitText(t, tt, "子线程一详情。")
	mustClick(t, tt, "返回任务列表")

	// Push 3 more working subthreads into the same batch (4 total working) -> inline 2 + "+2" overflow.
	s.push(func() {
		s.state.Projects[0].Features = append(s.state.Projects[0].Features,
			projects.Feature{
				ID: "f2", Title: "超长标题验证为多租户开放平台网关补充滑动窗口限流与全链路审计日志", Status: "doing", UpdatedAt: now + 2000,
				Threads: []projects.Thread{{ID: "t2", N: 2, Agent: "claude", Parent: "lead", Batch: "b1", CreatedAt: now + 2000}},
			},
			projects.Feature{
				ID: "f3", Title: "重构订单导出队列", Status: "doing", UpdatedAt: now + 3000,
				Threads: []projects.Thread{{ID: "t3", N: 3, Agent: "pi", Parent: "lead", Batch: "b1", CreatedAt: now + 3000}},
			},
			projects.Feature{
				ID: "f4", Title: "补全灰度回滚脚本", Status: "doing", UpdatedAt: now + 4000,
				Threads: []projects.Thread{{ID: "t4", N: 4, Agent: "agy", Parent: "lead", Batch: "b1", CreatedAt: now + 4000}},
			},
		)
		s.live["t2"] = rpc.Live{Thread: "t2", State: "working", Step: "编写并发安全测试"}
		s.live["t3"] = rpc.Live{Thread: "t3", State: "working", Step: "拆分导出任务流"}
		s.live["t4"] = rpc.Live{Thread: "t4", State: "working", Step: "演练回滚命令"}
		s.version++
	})
	waitText(t, tt, "4 条运行中")
	waitText(t, tt, "还有 2 条运行中线程")
	stripBox, _ = tt.Find("活跃线程")
	if stripBox.H > 38 {
		t.Errorf("4-thread running strip wrapped beyond one line: %+v", stripBox)
	}

	// Open overflow popover, verify all 4 threads reachable, take screenshot, and jump to 4th thread.
	mustClick(t, tt, "还有 2 条运行中线程")
	waitText(t, tt, "全部运行中线程")
	waitText(t, tt, "演练回滚命令")
	popBox, ok := tt.Find("全部运行中线程")
	if !ok {
		t.Fatal("missing 全部运行中线程 popover")
	}
	assertInBounds(t, "running overflow popover", popBox, 1360, 860)
	saveShot(t, tt, "progress-wide-running-overflow")
	mustClick(t, tt, "补全灰度回滚脚本")
	waitGone(t, tt, "全部运行中线程")
	waitText(t, tt, "子线程四详情。")

	// Keep composer draft intact while live updates mutate both the open batch card and the running strip.
	mustClick(t, tt, "消息草稿")
	tt.Type("实时刷新不丢草稿")
	mustClick(t, tt, "4 条线程 · 核心接口限流")
	waitText(t, tt, "线程汇总卡片")

	s.push(func() {
		s.live["t1"] = rpc.Live{
			Thread: "t1", State: "working", Step: "跑全量回归测试",
			Todos: []harness.Todo{{Text: "读代码", State: "done"}, {Text: "写限流", State: "done"}, {Text: "跑单测", State: "working"}},
		}
		s.live["t3"] = rpc.Live{Thread: "t3", State: "done", Reply: "导出队列重构完成。"}
		s.state.Projects[0].Features[2].Status = "review"
		s.state.Projects[0].Features = append(s.state.Projects[0].Features, projects.Feature{
			ID: "f5", Title: "新增埋点校验", Status: "doing", UpdatedAt: now + 5000,
			Threads: []projects.Thread{{ID: "t5", N: 5, Agent: "codex", Parent: "lead", Batch: "b1", CreatedAt: now + 5000}},
		})
		s.live["t5"] = rpc.Live{Thread: "t5", State: "working", Step: "校验事件字段"}
		s.version++
	})

	// Card stayed open and reflects live updates in place.
	waitText(t, tt, "5 条线程")
	waitText(t, tt, "跑全量回归测试")
	waitText(t, tt, "2/3 步")
	waitText(t, tt, "新增埋点校验")
	if !tt.HasExactText("实时刷新不丢草稿") {
		t.Fatalf("composer draft lost during live batch/strip update: %q", tt.Texts())
	}
	saveShot(t, tt, "progress-wide-live-updated")
	mustClick(t, tt, "关闭汇总卡片")
	waitGone(t, tt, "线程汇总卡片")

	// Finish all working subthreads -> running strip disappears automatically.
	s.push(func() {
		for _, tid := range []string{"t1", "t2", "t4", "t5"} {
			s.live[tid] = rpc.Live{Thread: tid, State: "done", Reply: "完成"}
		}
	})
	waitCond(t, tt, "running strip gone when no working subthreads", func() bool {
		_, ok := tt.Find("活跃线程")
		return !ok
	})
}

func TestProgressResponsiveAndDarkMode(t *testing.T) {
	// Light mode across wide / medium / compact widths.
	s := progressFixture(t)
	tt := openTestUI(t, s, 1360, 860)
	const batch4Row = "4 条线程 · 登录限流"
	waitText(t, tt, batch4Row)
	waitText(t, tt, "4 条运行中")

	// Wide (1360): row single-line, strip single-line above composer.
	rowBox, ok := tt.Find(batch4Row)
	if !ok || rowBox.H > 34 {
		t.Fatalf("wide batch row bad bounds: %+v ok=%v", rowBox, ok)
	}

	// Medium (1000): pin summary card, verify in-bounds and no composer overlap.
	tt.Resize(1000, 860)
	tt.Frame()
	mustClick(t, tt, batch4Row)
	waitText(t, tt, "线程汇总卡片")
	cardMed, ok := tt.Find("线程汇总卡片")
	if !ok {
		t.Fatal("missing medium card")
	}
	assertInBounds(t, "medium summary card", cardMed, 1000, 860)
	assertNoFooterOverlap(t, tt, "medium summary card", cardMed)
	saveShot(t, tt, "progress-medium-card")
	mustClick(t, tt, "关闭汇总卡片")
	waitGone(t, tt, "线程汇总卡片")

	// Compact (760): running strip switches to 1 inline chip + "+3" overflow; card fits cleanly.
	tt.Resize(760, 860)
	tt.Frame()
	waitText(t, tt, "还有 3 条运行中线程")
	stripCompact, ok := tt.Find("活跃线程")
	if !ok || stripCompact.H > 38 {
		t.Fatalf("compact running strip bad bounds: %+v ok=%v", stripCompact, ok)
	}
	assertInBounds(t, "compact running strip", stripCompact, 760, 860)

	mustClick(t, tt, batch4Row)
	waitText(t, tt, "线程汇总卡片")
	cardCompact, ok := tt.Find("线程汇总卡片")
	if !ok {
		t.Fatal("missing compact card")
	}
	assertInBounds(t, "compact summary card", cardCompact, 760, 860)
	assertNoFooterOverlap(t, tt, "compact summary card", cardCompact)
	saveShot(t, tt, "progress-compact-card")
	mustClick(t, tt, "关闭汇总卡片")
	waitGone(t, tt, "线程汇总卡片")

	mustClick(t, tt, "还有 3 条运行中线程")
	waitText(t, tt, "全部运行中线程")
	popCompact, ok := tt.Find("全部运行中线程")
	if !ok {
		t.Fatal("missing compact running overflow popover")
	}
	assertInBounds(t, "compact running overflow popover", popCompact, 760, 860)
	saveShot(t, tt, "progress-compact-running-overflow")
	tt.Key(0, ui.KeyEscape)
	waitGone(t, tt, "全部运行中线程")

	// Dark mode wide screenshot with open summary card + running strip.
	sDark := progressFixture(t)
	ttDark := openTestUI(t, sDark, 1360, 860, ui.TesterOptions{Dark: true})
	waitText(t, ttDark, batch4Row)
	mustClick(t, ttDark, batch4Row)
	waitText(t, ttDark, "线程汇总卡片")
	if cardDark, ok := ttDark.Find("线程汇总卡片"); ok {
		assertInBounds(t, "dark summary card", cardDark, 1360, 860)
		assertNoFooterOverlap(t, ttDark, "dark summary card", cardDark)
	}
	saveShot(t, ttDark, "progress-wide-card-dark")
}

func TestSameFeatureMultiWorkingThreadsCrossBatchAndTargetSelection(t *testing.T) {
	now := time.Unix(1_000_000, 0).UnixMilli()
	st := projects.State{
		Active: "p",
		Projects: []projects.Project{{
			ID: "p", Name: "商店", Root: "/work/shop", PrimaryID: "lead",
			ProjectThreads: []projects.Thread{{ID: "lead", Agent: "claude"}},
			Leads:          []projects.Lead{{Thread: "lead", At: now - 30*60*1000}},
			Features: []projects.Feature{{
				ID: "fDual", Title: "支付网关限流", Status: "doing", UpdatedAt: now - 2*60*1000,
				Threads: []projects.Thread{
					// Legacy empty-batch thread on the same feature.
					{ID: "tOld", N: 1, Agent: "pi", Parent: "lead", Batch: "", CreatedAt: now - 25*60*1000},
					// Another batch with needs_you on the same feature: must NOT leak into bDual.
					{ID: "tNeed", N: 2, Agent: "agy", Parent: "lead", Batch: "bNeed", CreatedAt: now - 18*60*1000},
					// Same batch bDual with TWO concurrent working threads (Codex + Pi) on the SAME feature.
					{ID: "tCodex", N: 3, Agent: "codex", Model: "gpt-5", Parent: "lead", Batch: "bDual", CreatedAt: now - 10*60*1000},
					{ID: "tPi", N: 4, Agent: "pi", Parent: "lead", Batch: "bDual", CreatedAt: now - 9*60*1000},
				},
			}},
		}},
	}
	live := map[string]rpc.Live{
		"lead": {Thread: "lead", State: "idle", Size: 3},
		"tOld": {
			Thread: "tOld", State: "done", Reply: "旧版限流调研已完成。",
			Todos: []harness.Todo{{Text: "核对历史流量日志", State: "done"}},
		},
		"tNeed": {
			Thread: "tNeed", State: "needs_you",
			Ask: &harness.Ask{
				ID:       "qNeed",
				Question: "灰度开关是否默认开启？",
				Options:  []harness.Option{{Label: "默认关闭", Recommended: true}, {Label: "默认开启"}},
			},
			Todos: []harness.Todo{{Text: "等待确认灰度策略", State: "working"}},
		},
		"tCodex": {
			Thread: "tCodex", State: "working", Step: "实现令牌桶核心算法",
			Todos: []harness.Todo{
				{Text: "定义限流配置结构", State: "done"},
				{Text: "编写滑动令牌桶实现", State: "working"},
				{Text: "补充单测覆盖", State: "pending"},
			},
		},
		"tPi": {
			Thread: "tPi", State: "working", Step: "压测并发锁竞争",
			Todos: []harness.Todo{
				{Text: "搭建压测夹具", State: "done"},
				{Text: "采集高并发延迟分位", State: "done"},
				{Text: "分析锁争用火焰图", State: "working"},
				{Text: "输出优化建议", State: "pending"},
			},
		},
	}
	s := newFakeServer(t, st, live)
	s.messages["lead"] = []harness.Message{
		{ID: "m1", Role: "user", Text: "给支付网关限流拆出多条线程并行推进", At: now - 26*60*1000},
		{ID: "m2", Role: "assistant", Text: "先沿用旧调研，再确认灰度策略。", At: now - 20*60*1000},
		{ID: "m3", Role: "assistant", Text: "同一任务已同时派出 Codex 和 Pi 两条线程并行推进。", At: now - 8*60*1000},
	}
	s.tasks["fDual"] = &rpc.Task{Summary: "支付网关限流改造任务。"}

	tt := openTestUI(t, s, 1360, 860)
	const dualRow = "2 条线程 · 支付网关限流"
	waitText(t, tt, dualRow)
	// Running strip must count BOTH concurrent working threads on the same feature (2, not 1).
	waitText(t, tt, "2 条运行中")
	waitText(t, tt, "活跃线程：支付网关限流 #3")
	waitText(t, tt, "活跃线程：支付网关限流 #4")
	waitText(t, tt, "实现令牌桶核心算法")
	waitText(t, tt, "压测并发锁竞争")

	// Open bDual card: must show 2 independent threads with distinct steps/todos and NO needs_you leak from bNeed.
	mustClick(t, tt, dualRow)
	waitText(t, tt, "线程汇总卡片")
	waitText(t, tt, "2 进行中")
	waitText(t, tt, "1/3 步")
	waitText(t, tt, "2/4 步")
	waitText(t, tt, "编写滑动令牌桶实现")
	waitText(t, tt, "分析锁争用火焰图")
	if tt.HasText("灰度开关是否默认开启？") && countSubstring(tt.Texts(), "灰度开关是否默认开启？") > 1 {
		t.Fatalf("bNeed question leaked into bDual card: %q", tt.Texts())
	}
	cardBox, ok := tt.Find("线程汇总卡片")
	if !ok {
		t.Fatal("missing 线程汇总卡片")
	}
	assertInBounds(t, "same-feature dual card", cardBox, 1360, 860)
	assertNoFooterOverlap(t, tt, "same-feature dual card", cardBox)
	saveShot(t, tt, "progress-same-feature-dual-card")

	// Click Pi thread (#4) in the card: opens task page focused specifically on Pi (2/4 steps, not tNeed/Codex).
	mustClick(t, tt, "支付网关限流 #4")
	waitGone(t, tt, "线程汇总卡片")
	waitText(t, tt, "正在做 · 压测并发锁竞争")
	waitText(t, tt, "2 / 4")
	waitText(t, tt, "分析锁争用火焰图")

	// Click Codex thread (#3) directly from the composer running strip: switches task page focus to Codex (1/3 steps).
	mustClick(t, tt, "活跃线程：支付网关限流 #3")
	waitText(t, tt, "正在做 · 实现令牌桶核心算法")
	waitText(t, tt, "1 / 3")
	waitText(t, tt, "编写滑动令牌桶实现")

	// Verify legacy empty-batch row resolves ONLY to tOld (independent, not mixed with bDual/bNeed).
	// Click the first "1 条线程 · 支付网关限流" row (tOld, created earliest).
	oldRowBox, ok := tt.Find("1 条线程 · 支付网关限流")
	if !ok {
		t.Fatal("missing legacy 1 条线程 · 支付网关限流 row")
	}
	tt.ClickAt(oldRowBox.Center())
	waitText(t, tt, "线程汇总卡片")
	waitText(t, tt, "旧版限流调研已完成。")
	waitText(t, tt, "核对历史流量日志")
	if tt.HasText("1/3 步") || tt.HasText("2/4 步") {
		t.Fatalf("legacy empty-batch card leaked sibling batch steps: %q", tt.Texts())
	}
	mustClick(t, tt, "关闭汇总卡片")
	waitGone(t, tt, "线程汇总卡片")
}

func TestSameFeatureFiveWorkingThreadsOverflowAndKeyboard(t *testing.T) {
	now := time.Unix(1_000_000, 0).UnixMilli()
	// 4 features, where f1 has 2 concurrent working threads (Codex + Pi) -> 5 working threads total!
	st := projects.State{
		Active: "p",
		Projects: []projects.Project{{
			ID: "p", Name: "商店", Root: "/work/shop", PrimaryID: "lead",
			ProjectThreads: []projects.Thread{{ID: "lead", Agent: "claude"}},
			Leads:          []projects.Lead{{Thread: "lead", At: now - 20*60*1000}},
			Features: []projects.Feature{
				{
					ID: "f1", Title: "订单核心限流", Status: "doing", UpdatedAt: now - 5*60*1000,
					Threads: []projects.Thread{
						{ID: "t1c", N: 1, Agent: "codex", Parent: "lead", Batch: "b5", CreatedAt: now - 10*60*1000},
						{ID: "t1p", N: 2, Agent: "pi", Parent: "lead", Batch: "b5", CreatedAt: now - 9*60*1000},
					},
				},
				{
					ID: "f2", Title: "重构库存扣减", Status: "doing", UpdatedAt: now - 4*60*1000,
					Threads: []projects.Thread{{ID: "t2", N: 3, Agent: "claude", Parent: "lead", Batch: "b5", CreatedAt: now - 8*60*1000}},
				},
				{
					ID: "f3", Title: "补齐异步对账", Status: "doing", UpdatedAt: now - 3*60*1000,
					Threads: []projects.Thread{{ID: "t3", N: 4, Agent: "agy", Parent: "lead", Batch: "b5", CreatedAt: now - 7*60*1000}},
				},
				{
					ID: "f4", Title: "升级链路追踪", Status: "doing", UpdatedAt: now - 2*60*1000,
					Threads: []projects.Thread{{ID: "t4", N: 5, Agent: "pi", Parent: "lead", Batch: "b5", CreatedAt: now - 6*60*1000}},
				},
			},
		}},
	}
	live := map[string]rpc.Live{
		"lead": {Thread: "lead", State: "idle", Size: 1},
		"t1c":  {Thread: "t1c", State: "working", Step: "实现令牌桶中间件", Todos: []harness.Todo{{Text: "写限流", State: "working"}, {Text: "跑单测", State: "pending"}}},
		"t1p":  {Thread: "t1p", State: "working", Step: "跑并发压测基准", Todos: []harness.Todo{{Text: "建压测", State: "done"}, {Text: "跑基准", State: "working"}, {Text: "出报告", State: "pending"}}},
		"t2":   {Thread: "t2", State: "working", Step: "拆分乐观锁重试"},
		"t3":   {Thread: "t3", State: "working", Step: "校验对账分片"},
		"t4":   {Thread: "t4", State: "working", Step: "注入 TraceID 上下文"},
	}
	s := newFakeServer(t, st, live)
	s.messages["lead"] = []harness.Message{{ID: "m1", Role: "assistant", Text: "5 条并行线程已全部派出。", At: now - 5*60*1000}}
	s.tasks["f1"] = &rpc.Task{Summary: "订单核心限流详情。"}

	tt := openTestUI(t, s, 1360, 860)
	// Batch row and running strip must both report 5 threads, NOT 4.
	waitText(t, tt, "5 条线程 · 订单核心限流")
	waitText(t, tt, "5 条运行中")
	waitText(t, tt, "还有 3 条运行中线程")

	// Open overflow popover: must show "5 条运行中线程" with both t1c (#1) and t1p (#2) listed separately.
	mustClick(t, tt, "还有 3 条运行中线程")
	waitText(t, tt, "全部运行中线程")
	waitText(t, tt, "5 条运行中线程")
	waitText(t, tt, "实现令牌桶中间件")
	waitText(t, tt, "跑并发压测基准")
	waitText(t, tt, "注入 TraceID 上下文")
	popBox, ok := tt.Find("全部运行中线程")
	if !ok {
		t.Fatal("missing 全部运行中线程 popover")
	}
	assertInBounds(t, "5-thread overflow popover", popBox, 1360, 860)
	saveShot(t, tt, "progress-same-feature-overflow-5")

	// Keyboard ArrowDown moves from 订单核心限流 #1 to 订单核心限流 #2, then Enter jumps straight to Pi thread (#2).
	waitCond(t, tt, "first overflow item focused", func() bool { return tt.Focused("订单核心限流 #1") })
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if !tt.Focused("订单核心限流 #2") {
		t.Fatalf("ArrowDown did not move focus to 订单核心限流 #2")
	}
	tt.Key(0, ui.KeyEnter)
	waitGone(t, tt, "全部运行中线程")
	waitText(t, tt, "正在做 · 跑并发压测基准")
	waitText(t, tt, "1 / 3")
}

func TestFirstWordsWorkingStripAndHidingRules(t *testing.T) {
	now := time.Unix(1_000_000, 0).UnixMilli()
	// Project "p" has NO PrimaryID yet (stays on firstWords), but already has a manual task
	// with TWO concurrent working subthreads (Codex + Pi).
	// Project "pIdle" has NO PrimaryID and NO working subthreads.
	// Project "home" is the assistant (Home: true) with NO PrimaryID.
	st := projects.State{
		Active: "p",
		Projects: []projects.Project{
			{
				ID: "home", Name: "SuperIU 助手", Home: true,
			},
			{
				ID: "p", Name: "商店", Root: "/work/shop",
				Features: []projects.Feature{
					{
						ID: "fManual", Title: "手动启动支付重构", Status: "doing", UpdatedAt: now - 2*60*1000,
						Threads: []projects.Thread{
							{ID: "tmCodex", N: 1, Agent: "codex", CreatedAt: now - 5*60*1000},
							{ID: "tmPi", N: 2, Agent: "pi", CreatedAt: now - 4*60*1000},
						},
					},
				},
			},
			{
				ID: "pIdle", Name: "官网", Root: "/work/site",
				Features: []projects.Feature{
					{
						ID: "fDone", Title: "已完成任务", Status: "done", UpdatedAt: now - 10*60*1000,
						Threads: []projects.Thread{{ID: "tDone", N: 1, Agent: "pi", CreatedAt: now - 10*60*1000}},
					},
				},
			},
		},
	}
	live := map[string]rpc.Live{
		"tmCodex": {
			Thread: "tmCodex", State: "working", Step: "重构回调验签逻辑",
			Todos: []harness.Todo{{Text: "拆验签函数", State: "done"}, {Text: "补边界单测", State: "working"}},
		},
		"tmPi": {
			Thread: "tmPi", State: "working", Step: "核对商户证书轮换",
			Todos: []harness.Todo{{Text: "读证书加载路径", State: "working"}, {Text: "验证热更新", State: "pending"}, {Text: "写说明", State: "pending"}},
		},
		"tDone": {Thread: "tDone", State: "done", Reply: "做完了。"},
	}
	s := newFakeServer(t, st, live)
	s.tasks["fManual"] = &rpc.Task{Summary: "未开主对话前手动启动的支付重构任务。"}

	tt := openTestUI(t, s, 1360, 860)
	// First load selects Home assistant (Home: true, no PrimaryID): MUST NOT show working strip.
	waitText(t, tt, "有什么要做的，直接说")
	if _, ok := tt.Find("活跃线程"); ok {
		t.Fatalf("home firstWords must not show running strip; texts=%q", tt.Texts())
	}

	// Switch to pIdle (non-Home firstWords with no working subthreads, while p has 2): MUST NOT show.
	mustClick(t, tt, "官网")
	waitText(t, tt, "说目标，主对话来拆")
	if _, ok := tt.Find("活跃线程"); ok {
		t.Fatalf("pIdle firstWords must not show running strip from another project; texts=%q", tt.Texts())
	}

	// Switch to p (non-Home firstWords with 2 manual working subthreads): MUST show running strip above composer.
	mustClick(t, tt, "商店")
	waitText(t, tt, "说目标，主对话来拆")
	waitText(t, tt, "2 条运行中")
	waitText(t, tt, "活跃线程：手动启动支付重构 #1")
	waitText(t, tt, "活跃线程：手动启动支付重构 #2")
	stripBox, ok := tt.Find("活跃线程")
	if !ok || stripBox.H > 38 {
		t.Fatalf("firstWords running strip bad bounds: %+v ok=%v", stripBox, ok)
	}
	assertInBounds(t, "firstWords running strip", stripBox, 1360, 860)
	if compBox, ok := tt.Find("消息输入区"); ok && stripBox.Y+stripBox.H > compBox.Y+2 {
		t.Errorf("firstWords running strip overlaps composer: strip=%+v composer=%+v", stripBox, compBox)
	}
	saveShot(t, tt, "progress-firstwords-working")

	// Click Pi thread (#2) on firstWords running strip -> opens task page targeting Pi (#2).
	mustClick(t, tt, "活跃线程：手动启动支付重构 #2")
	waitText(t, tt, "正在做 · 核对商户证书轮换")
	waitText(t, tt, "0 / 3")

	// Click Codex thread (#1) -> switches task page to Codex (#1).
	mustClick(t, tt, "活跃线程：手动启动支付重构 #1")
	waitText(t, tt, "正在做 · 重构回调验签逻辑")
	waitText(t, tt, "1 / 2")

	// Finish both working threads -> firstWords running strip disappears cleanly.
	s.push(func() {
		s.live["tmCodex"] = rpc.Live{Thread: "tmCodex", State: "done", Reply: "完成"}
		s.live["tmPi"] = rpc.Live{Thread: "tmPi", State: "done", Reply: "完成"}
	})
	waitCond(t, tt, "firstWords running strip gone", func() bool {
		_, ok := tt.Find("活跃线程")
		return !ok
	})
}
