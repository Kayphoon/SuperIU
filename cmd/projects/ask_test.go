package main

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/Kayphoon/SuperIU/internal/harness"
	"github.com/Kayphoon/SuperIU/internal/projects"
	"github.com/Kayphoon/SuperIU/internal/rpc"
	"github.com/egoist/mygo/ui"
)

func TestAskCardPreselectConfirmDoubleClickChanged(t *testing.T) {
	st, live := baseProject()
	live["lead"] = rpc.Live{
		Thread: "lead", State: "needs_you", Size: 1,
		Ask: &harness.Ask{
			ID: "q1", Question: "用哪种缓存？",
			Options: []harness.Option{
				{Label: "内存缓存", Detail: "最简单", Recommended: true},
				{Label: "Redis"},
				{Label: "Type something", Write: true},
			},
		},
	}
	s := newFakeServer(t, st, live)
	s.messages["lead"] = []harness.Message{{ID: "1", Role: "assistant", Text: "请选一下", At: 1}}

	var mu sync.Mutex
	block := make(chan struct{})
	answerErr := ""
	s.hook = func(q rpc.Request) (rpc.Response, error, bool) {
		if q.Op != "answer" {
			return rpc.Response{}, nil, false
		}
		mu.Lock()
		ch := block
		errText := answerErr
		mu.Unlock()
		if ch != nil {
			<-ch
		}
		if errText != "" {
			return rpc.Response{Error: errText}, nil, true
		}
		return rpc.Response{}, nil, true
	}

	tt := openTestUI(t, s, 1360, 860)
	waitText(t, tt, "用哪种缓存？")

	// Recommended option is preselected, left-aligned, and nothing sent before 确认.
	if !tt.Checked("内存缓存") {
		t.Error("recommended option should be preselected")
	}
	if len(s.callsOf("answer")) != 0 {
		t.Fatal("preselection must not send answer before 确认")
	}
	cardBox, okCard := tt.Find("要你定的事")
	optBox, okOpt := tt.Find("Redis")
	if !okCard || !okOpt {
		t.Fatalf("missing card (%v) or option (%v)", okCard, okOpt)
	}
	// Option label must be near the left edge of the ask card, not centered.
	if optBox.X-cardBox.X > 60 {
		t.Errorf("ask option appears centered: card=%+v, option=%+v", cardBox, optBox)
	}

	// Click 确认 twice while the first RPC is still in flight -> only ONE answer RPC sent.
	mustClick(t, tt, "就这样做")
	waitText(t, tt, "正在送出…")
	_ = tt.Click("正在送出…")
	waitCond(t, tt, "answer call recorded", func() bool { return len(s.callsOf("answer")) == 1 })
	if got := s.callsOf("answer"); len(got) != 1 || got[0].Item != "q1" || got[0].Choice != "0" {
		t.Fatalf("expected 1 answer call for q1 choice 0, got %+v", got)
	}
	close(block)
	waitText(t, tt, "已送出")
	_ = tt.Click("已送出")
	tt.Frame()
	if got := s.callsOf("answer"); len(got) != 1 {
		t.Fatalf("second click after answered sent duplicate: %+v", got)
	}

	// Approval question must NOT preselect even if Recommended is set.
	mu.Lock()
	block = nil
	answerErr = "question changed"
	mu.Unlock()
	s.push(func() {
		s.live["lead"] = rpc.Live{
			Thread: "lead", State: "needs_you", Size: 1,
			Ask: &harness.Ask{
				ID: "q2", Question: "允许执行 rm -rf？", Approval: true,
				Options: []harness.Option{{Label: "允许", Recommended: true}, {Label: "拒绝"}},
			},
		}
	})
	waitText(t, tt, "允许执行 rm -rf？")
	if tt.Checked("允许") || tt.Checked("拒绝") {
		t.Error("approval question must never preselect")
	}
	if btn, ok := tt.AccessByRole(ui.RoleButton, "就这样做"); !ok || !btn.Disabled {
		t.Errorf("确认 should be disabled until an approval option is picked: %+v", btn)
	}
	mustClick(t, tt, "拒绝")
	mustClick(t, tt, "就这样做")
	// Server reports question changed.
	waitText(t, tt, "问题已经变了，请看新的问题。")

	// Push new question q3 with write-in option: composer text submits as answer.
	mu.Lock()
	answerErr = ""
	mu.Unlock()
	s.push(func() {
		s.live["lead"] = rpc.Live{
			Thread: "lead", State: "needs_you", Size: 1,
			Ask: &harness.Ask{
				ID: "q3", Question: "选端口号？",
				Options: []harness.Option{{Label: "8080"}, {Label: "Other", Write: true}},
			},
		}
	})
	waitText(t, tt, "选端口号？")
	mustClick(t, tt, "消息草稿")
	tt.Type("9090")
	tt.Key(0, ui.KeyEnter)
	waitCond(t, tt, "write-in answer sent", func() bool { return len(s.callsOf("answer")) == 3 })
	last := s.callsOf("answer")[2]
	if last.Item != "q3" || last.Text != "9090" || last.Choice != "" {
		t.Errorf("write-in answer = %+v", last)
	}

	// Unrecognized wait (Ask == nil, Terminal == true) shows only 打开终端.
	s.screens["lead"] = "Select login method:"
	s.push(func() {
		s.live["lead"] = rpc.Live{Thread: "lead", State: "needs_you", Terminal: true, Size: 1}
	})
	waitText(t, tt, "它在终端里等你处理")
	if tt.HasText("就这样做") {
		t.Errorf("unrecognized wait should not show 确认: %q", tt.Texts())
	}
	mustClick(t, tt, "打开终端")
	waitText(t, tt, "Select login method:")
}

func TestEditConflictProjectAndTask(t *testing.T) {
	now := time.Unix(1_000_000, 0).UnixMilli()
	s := newFakeServer(t, projects.State{Active: "p", Projects: []projects.Project{{
		ID: "p", Name: "商店", Root: "/work", Instructions: "旧指令", Rev: 1, PrimaryID: "lead",
		ProjectThreads: []projects.Thread{{ID: "lead", Agent: "claude"}},
		Leads:          []projects.Lead{{Thread: "lead"}},
		Features:       []projects.Feature{{ID: "f1", Title: "登录限流", Notes: "旧说明", Status: "todo", Rev: 1}},
	}}}, map[string]rpc.Live{"lead": {Thread: "lead", State: "idle", Size: 1}})
	s.messages["lead"] = []harness.Message{{ID: "1", Role: "assistant", Text: "好", At: 1}}
	_ = now

	tt := openTestUI(t, s, 1360, 860)
	waitText(t, tt, "登录限流")

	// 1) Project settings conflict.
	mustClick(t, tt, "项目更多")
	if err := tt.ChooseMenuItem("项目设置"); err != nil {
		t.Fatalf("ChooseMenuItem(项目设置): %v", err)
	}
	waitText(t, tt, "保存设置")
	mustClick(t, tt, "项目指令")
	tt.Type("，新加一条")

	// Meanwhile someone else edits the project on dev (bumping Rev to 2).
	s.push(func() {
		s.state.Projects[0].Rev = 2
		s.state.Projects[0].Instructions = "别人改的指令"
		s.version++
	})
	mustClick(t, tt, "保存设置")
	waitText(t, tt, "这一项刚在别处改过，你的草稿还在")
	if !tt.HasText("旧指令，新加一条") {
		t.Fatalf("project draft lost on conflict: %q", tt.Texts())
	}
	// Saving again knowingly overwrites with updated Rev=2.
	mustClick(t, tt, "保存设置")
	waitText(t, tt, "终端") // Back in the chat.
	waitText(t, tt, "登录限流")
	updates := s.callsOf("update")
	if len(updates) != 2 || updates[0].Rev != 1 || updates[1].Rev != 2 {
		t.Fatalf("update calls = %+v", updates)
	}

	// 2) Task edit conflict.
	mustClick(t, tt, "登录限流")
	waitText(t, tt, "关闭任务")
	mustClick(t, tt, "更多")
	if err := tt.ChooseMenuItem("编辑标题和说明"); err != nil {
		t.Fatalf("ChooseMenuItem: %v", err)
	}
	waitText(t, tt, "保存任务")
	mustClick(t, tt, "任务说明")
	tt.Type("，我的补充")

	s.push(func() {
		s.state.Projects[0].Features[0].Rev = 2
		s.state.Projects[0].Features[0].Notes = "别人的说明"
		s.version++
	})
	mustClick(t, tt, "保存任务")
	waitText(t, tt, "这一项刚在别处改过，你的草稿还在")
	if !tt.HasText("旧说明，我的补充") {
		t.Fatalf("task draft lost on conflict: %q", tt.Texts())
	}
	mustClick(t, tt, "保存任务")
	waitText(t, tt, "关闭任务")
	fUpdates := s.callsOf("updateFeature")
	if len(fUpdates) != 2 || fUpdates[0].Rev != 1 || fUpdates[1].Rev != 2 {
		t.Fatalf("updateFeature calls = %+v", fUpdates)
	}
}

func TestNotificationsBackgroundOnlyNoDuplicates(t *testing.T) {
	st, live := baseProject()
	s := newFakeServer(t, st, live)
	s.messages["lead"] = []harness.Message{{ID: "1", Role: "assistant", Text: "好", At: 1}}

	tt := openTestUI(t, s, 1360, 860)
	waitText(t, tt, "登录限流")

	// Window is active: no notifications for needs_you, review, or loop hold.
	s.push(func() {
		s.live["t1"] = rpc.Live{Thread: "t1", State: "needs_you", Ask: &harness.Ask{ID: "q0", Question: "前台问题"}}
	})
	waitText(t, tt, "前台问题")
	if got := s.notifications(); len(got) != 0 {
		t.Fatalf("active window sent notifications: %+v", got)
	}

	// Switch to background.
	tt.SetWindowActive(false)
	// Same question q0 -> must NOT notify.
	s.push(func() {
		s.live["lead"] = rpc.Live{Thread: "lead", State: "working", Size: 1}
	})
	waitText(t, tt, "正在做")
	if got := s.notifications(); len(got) != 0 {
		t.Fatalf("unchanged question notified: %+v", got)
	}

	// New question q1 -> 1 notification.
	s.push(func() {
		s.live["t1"] = rpc.Live{Thread: "t1", State: "needs_you", Ask: &harness.Ask{ID: "q1", Question: "后台问题一"}}
	})
	waitCond(t, tt, "notif 1", func() bool { return len(s.notifications()) == 1 })
	// Duplicate push with same q1 -> no duplicate notification.
	s.push(func() {
		s.live["lead"] = rpc.Live{Thread: "lead", State: "idle", Size: 1}
	})
	waitText(t, tt, "后台问题一")
	if got := s.notifications(); len(got) != 1 {
		t.Fatalf("duplicate notification for same ask: %+v", got)
	}

	// Task moves to review -> 2nd notification.
	s.push(func() {
		s.state.Projects[0].Features[0].Status = "review"
		s.live["t1"] = rpc.Live{Thread: "t1", State: "done", Reply: "做好了"}
		s.version++
	})
	waitCond(t, tt, "notif 2 (review)", func() bool { return len(s.notifications()) == 2 })
	// Another push while still in review -> no duplicate.
	s.push(func() {
		s.live["lead"] = rpc.Live{Thread: "lead", State: "working", Size: 1}
	})
	waitText(t, tt, "正在做")
	if got := s.notifications(); len(got) != 2 {
		t.Fatalf("duplicate review notification: %+v", got)
	}

	// User hold ("user") -> NO notification; loop hold ("loop") -> 3rd notification.
	s.push(func() {
		s.state.Projects[0].Held = "user"
		s.version++
	})
	waitText(t, tt, "已全部停止")
	if got := s.notifications(); len(got) != 2 {
		t.Fatalf("user hold should not notify: %+v", got)
	}
	s.push(func() {
		s.state.Projects[0].Held = "loop"
		s.version++
	})
	waitCond(t, tt, "notif 3 (loop)", func() bool { return len(s.notifications()) == 3 })

	ns := s.notifications()
	if ns[0].id != "ask:t1" || ns[1].id != "review:f1" || ns[2].id != "held:p" {
		t.Errorf("notification IDs = [%s, %s, %s]", ns[0].id, ns[1].id, ns[2].id)
	}

	// Clicking a task notification reveals the task page.
	tt.SetWindowActive(true)
	ns[0].open()
	tt.Frame()
	waitText(t, tt, "关闭任务")
}

func TestResponsiveWidthsLightAndDark(t *testing.T) {
	now := time.Unix(1_000_000, 0).UnixMilli()
	st := projects.State{Active: "p", Projects: []projects.Project{{
		ID: "p", Name: "SuperIU 商店", Root: "/work/shop", PrimaryID: "lead",
		ProjectThreads: []projects.Thread{{ID: "lead", Agent: "claude", Model: "claude-opus-4", Led: true}},
		Leads:          []projects.Lead{{Thread: "lead", At: 1, Briefed: true}},
		Features: []projects.Feature{
			{ID: "f1", Title: "为移动端与桌面端登录接口补充按账号和 IP 维度的滑动窗口限流策略", Status: "doing", UpdatedAt: now - 5*60*1000, Threads: []projects.Thread{{ID: "t1", N: 1, Agent: "codex", Model: "gpt-6.3-astra", Parent: "lead", CreatedAt: now - 25*60*1000, Branch: "superiu/1", Dir: "/trees/1"}}},
			{ID: "f2", Title: "首页首屏标题与定价卡片间距重排并补齐深色模式对比度", Status: "review", UpdatedAt: now - 12*60*1000, Threads: []projects.Thread{{ID: "t2", N: 2, Agent: "agy", Parent: "lead", CreatedAt: now - 24*60*1000}}},
			{ID: "f3", Title: "登录流程时序图导出核对", Status: "review", UpdatedAt: now - 18*60*1000, Threads: []projects.Thread{{ID: "t3", N: 3, Agent: "pi", Parent: "lead", CreatedAt: now - 23*60*1000}}},
			{ID: "f4", Title: "清理旧配置与过期的环境变量开关", Status: "doing", UpdatedAt: now - 30*60*1000, Threads: []projects.Thread{{ID: "t4", N: 4, Agent: "pi", Parent: "lead", CreatedAt: now - 22*60*1000}}},
			{ID: "f5", Title: "补齐健康检查与优雅退出日志", Status: "done", UpdatedAt: now - 2*60*60*1000, Threads: []projects.Thread{{ID: "t5", N: 5, Agent: "codex", Parent: "lead", CreatedAt: now - 3*60*60*1000}}},
		},
	}}}
	live := map[string]rpc.Live{
		"lead": {Thread: "lead", State: "idle", Size: 9},
		"t1": {
			Thread: "t1", State: "needs_you",
			Todos: []harness.Todo{{Text: "读代码并梳理现有登录入口", State: "done"}, {Text: "实现滑动窗口限流并补测试", State: "working"}},
			Ask: &harness.Ask{
				ID: "a", Question: "旧版 /api/v1/login 入口要保留兼容还是直接下线？",
				Options: []harness.Option{{Label: "保留兼容", Detail: "旧版客户端继续走同一限流策略", Recommended: true}, {Label: "直接下线"}, {Label: "Type something", Write: true}},
			},
			Reply: "已检查现有登录接口，等待确认是否保留旧版入口。",
		},
		"t2": {Thread: "t2", State: "done", Reply: "标题与定价卡片已按令牌表对齐，浅深色模式均已核对。"},
		"t3": {Thread: "t3", State: "done", Reply: "已导出登录时序图并附在产出里。"},
		"t4": {Thread: "t4", State: "working", Step: "跑配置清理回归测试"},
		"t5": {Thread: "t5", State: "done", Reply: "健康检查与退出日志已合入。"},
	}

	widths := []float32{760, 1000, 1360, 1750}
	for _, dark := range []bool{false, true} {
		mode := "light"
		if dark {
			mode = "dark"
		}
		for _, w := range widths {
			t.Run(fmt.Sprintf("%d-%s", int(w), mode), func(t *testing.T) {
				s := newFakeServer(t, st, live)
				s.messages["lead"] = []harness.Message{
					{ID: "1", Role: "user", Text: "给登录接口加上按账号和 IP 的限流，再把首页标题和定价卡片的间距统一一下。", At: now - 40*60*1000},
					{ID: "2", Role: "tool", Kind: "read", Title: "读 auth/login.go", At: now - 39*60*1000},
					{ID: "3", Role: "tool", Kind: "run", Title: "运行 superiud lead start", At: now - 38*60*1000},
					{ID: "4", Role: "assistant", Text: "已拆分并派发线程。核心限流配置如下：\n\n```go\nlimiter := ratelimit.NewSlidingWindow(ratelimit.Config{Window: time.Minute, MaxPerAccount: 5, MaxPerIP: 20, KeyPrefix: \"superiu:auth:login\"})\n```\n\n| 模块 | 负责人 | 限流阈值 | 兼容旧入口 | 状态 |\n| --- | --- | --- | --- | --- |\n| 登录限流 | Codex | 5 次/分钟 | 待确认 | 需要你 |\n| 首页改版 | agy | — | 是 | 待验收 |\n| 旧配置清理 | Pi | — | 否 | 进行中 |", At: now - 37*60*1000},
					{ID: "5", Role: "user", Text: "收到，等限流那条确认完就把预览发我看。", At: now - 10*60*1000},
					{ID: "6", Role: "assistant", Text: "好的，首页改版和时序图已经进入「待验收」，右侧可以直接看预览。", At: now - 9*60*1000},
				}
				s.tasks["f1"] = &rpc.Task{
					Summary: "登录接口按账号每分钟最多 5 次、按 IP 每分钟最多 20 次。",
					Dirty:   true,
					Outputs: []rpc.Output{{Thread: "t1", Path: "src/auth/login_limit.go", Kind: "code", Status: "changed", Added: 48, Removed: 6, Preview: "+limit := ratelimit.New(5, time.Minute)\n+if !limit.Allow(key) { return ErrTooMany }"}},
				}
				s.tasks["f2"] = &rpc.Task{
					Summary: "首页标题与定价卡片按新令牌重排。",
					Outputs: []rpc.Output{{Thread: "t2", Path: "web/home.css", Kind: "code", Status: "changed", Added: 24, Removed: 11, Preview: ".hero-title {\n  font-size: 15px;\n  line-height: 20px;\n}"}},
				}
				s.tasks["f3"] = &rpc.Task{
					Summary: "导出登录与限流时序图。",
					Outputs: []rpc.Output{{Thread: "t3", Path: "docs/login-flow.png", Kind: "image", Status: "added"}},
				}

				tt := openTestUI(t, s, w, 900, ui.TesterOptions{Dark: dark})
				waitText(t, tt, "读了 1 个文件，跑了 1 条命令")

				// Verify header icon buttons sit cleanly inside window bounds without overlapping.
				leadThread, _ := st.Projects[0].Thread("lead")
				buttons := []string{"终端", "全部停止", engineText(leadThread), "发送"}
				if w < mediumAt {
					buttons = append([]string{"侧栏"}, buttons...)
				}
				var boxes []ui.Rect
				for _, label := range buttons {
					r, ok := tt.Find(label)
					if !ok {
						t.Fatalf("width %v %s: missing header button %q", w, mode, label)
					}
					if r.X < 0 || r.X+r.W > w+0.5 || r.W <= 0 {
						t.Errorf("width %v %s: button %q out of bounds: %+v", w, mode, label, r)
					}
					for i, prev := range boxes {
						if prev.X+prev.W > r.X+0.5 && r.X+r.W > prev.X+0.5 && prev.Y+prev.H > r.Y+0.5 && r.Y+r.H > prev.Y+0.5 {
							t.Errorf("width %v %s: buttons %q (%+v) and %q (%+v) overlap", w, mode, buttons[i], prev, label, r)
						}
					}
					boxes = append(boxes, r)
				}
				saveShot(t, tt, fmt.Sprintf("%d-%s-main", int(w), mode))

				if w < mediumAt {
					mustClick(t, tt, "侧栏")
					waitText(t, tt, "dev · 已连接")
					saveShot(t, tt, fmt.Sprintf("%d-%s-sidebar", int(w), mode))
					tt.Key(0, ui.KeyEscape)
					tt.Advance(250 * time.Millisecond)
					waitGone(t, tt, "dev · 已连接")
				}
				if w < wideAt {
					mustClick(t, tt, "任务栏")
					waitText(t, tt, "为移动端与桌面端登录接口补充")
				}
				mustClick(t, tt, "为移动端与桌面端登录接口补充按账号和 IP 维度的滑动窗口限流策略")
				waitText(t, tt, "旧版 /api/v1/login 入口要保留兼容还是直接下线？")
				waitText(t, tt, "src/auth/login_limit.go")
				saveShot(t, tt, fmt.Sprintf("%d-%s-task", int(w), mode))
			})
		}
	}

	// Two additional screenshots: visible 15-minute time labels and a 3-line composer draft.
	baseNow := time.Date(2026, 6, 15, 14, 0, 0, 0, time.Local)
	t.Run("1200-light-time-labels", func(t *testing.T) {
		stTime, liveTime := baseProject()
		stTime.Projects[0].Features[0].UpdatedAt = baseNow.Add(-5 * time.Minute).UnixMilli()
		s := newFakeServer(t, stTime, liveTime)
		t1 := baseNow.Add(-65 * time.Minute)
		t2 := baseNow.Add(-40 * time.Minute)
		t3 := baseNow.Add(-10 * time.Minute)
		s.messages["lead"] = []harness.Message{
			{ID: "1", Role: "user", Text: "先把登录接口的限流方案定一下。", At: t1.UnixMilli()},
			{ID: "2", Role: "assistant", Text: "好的，按账号每分钟 5 次、按 IP 每分钟 20 次来设计滑动窗口。", At: t1.Add(time.Minute).UnixMilli()},
			{ID: "3", Role: "user", Text: "半小时前那轮压测结果出来了吗？", At: t2.UnixMilli()},
			{ID: "4", Role: "assistant", Text: "出来了，峰值 QPS 下误拦截率为 0，可以进入联调阶段。", At: t2.Add(time.Minute).UnixMilli()},
			{ID: "5", Role: "user", Text: "太好了，把预览和改动摘要发我核对。", At: t3.UnixMilli()},
			{ID: "6", Role: "assistant", Text: "已整理好，右侧任务栏可以直接展开预览。", At: t3.Add(time.Minute).UnixMilli()},
		}
		tt := openTestUI(t, s, 1200, 860, ui.TesterOptions{Now: baseNow})
		waitText(t, tt, t2.Format("15:04"))
		waitText(t, tt, t3.Format("15:04"))
		saveShot(t, tt, "1200-light-time-labels")
	})

	t.Run("1200-light-composer-multiline", func(t *testing.T) {
		stMulti, liveMulti := baseProject()
		stMulti.Projects[0].Features[0].UpdatedAt = baseNow.Add(-5 * time.Minute).UnixMilli()
		s := newFakeServer(t, stMulti, liveMulti)
		s.messages["lead"] = []harness.Message{
			{ID: "1", Role: "user", Text: "准备发下一轮修改说明。", At: baseNow.Add(-5 * time.Minute).UnixMilli()},
			{ID: "2", Role: "assistant", Text: "好的，请把这一轮要改的几项一次发给我。", At: baseNow.Add(-4 * time.Minute).UnixMilli()},
		}
		tt := openTestUI(t, s, 1200, 860, ui.TesterOptions{Now: baseNow})
		waitText(t, tt, "好的，请把这一轮要改的几项一次发给我。")
		mustClick(t, tt, "消息草稿")
		tt.Type("第一行：把任务栏里分组标题和状态图形的左边对齐到 16。")
		tt.Key(ui.Shift, ui.KeyEnter)
		tt.Type("第二行：单行输入框高度收回到 40，占位文字竖直居中。")
		tt.Key(ui.Shift, ui.KeyEnter)
		tt.Type("第三行：确认气泡里超宽代码块能横向滚动并补测试。")
		pill, ok := tt.Find("消息输入区")
		if !ok || pill.H <= 70 {
			t.Fatalf("expected 3-line composer height > 70, got ok=%v box=%+v", ok, pill)
		}
		saveShot(t, tt, "1200-light-composer-multiline")
	})
}
