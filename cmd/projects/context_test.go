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

func contextFixture(t *testing.T) *fakeServer {
	t.Helper()
	now := time.Unix(1_000_000, 0).UnixMilli()
	s := newFakeServer(t, projects.State{
		Active: "p1",
		Projects: []projects.Project{
			{
				ID: "p1", Name: "商店", Root: "/work/shop", PrimaryID: "lead1", Rev: 3,
				Instructions: "1. Go 代码统一走 gofmt\n2. 改动先跑单测再回报",
				Memory:       "- 登录限流采用滑动窗口，单账号每分钟 5 次\n- 首页标题在深色模式下使用 colorInk",
				Files: []projects.ContextFile{
					{Path: "AGENTS.md", Pinned: true},
					{Path: "docs/architecture/context-panel.md", Pinned: true},
					{Path: "internal/server/server.go", Pinned: false},
					{Path: "cmd/projects/tokens.go", Pinned: false},
				},
				ProjectThreads: []projects.Thread{{ID: "lead1", Agent: "claude"}},
				Leads:          []projects.Lead{{Thread: "lead1", At: 1}},
				Features: []projects.Feature{
					{ID: "f1", Title: "登录限流", Status: "doing", UpdatedAt: now, Threads: []projects.Thread{{ID: "t1", N: 1, Agent: "codex"}}},
				},
			},
		},
	}, map[string]rpc.Live{
		"lead1": {Thread: "lead1", State: "idle", Size: 1},
		"t1":    {Thread: "t1", State: "working", Step: "编写限流单测"},
	})
	s.messages["lead1"] = []harness.Message{
		{ID: "m1", Role: "user", Text: "先把登录限流加上，顺便更新共享记忆。", At: 10},
		{ID: "m2", Role: "assistant", Text: "主对话已就绪，已派发登录限流任务。", At: 20},
	}
	return s
}

func TestContextPanelDefaultEditAndSharedSettings(t *testing.T) {
	bothModes(t, func(t *testing.T, mode string, opt ui.TesterOptions) {
		s := contextFixture(t)
		tt := openTestUI(t, s, 1360, 860, opt)
		waitText(t, tt, "主对话已就绪，已派发登录限流任务。")
		waitText(t, tt, "登录限流")

		// Switch right pane to Context; main chat must stay beside it (non-obscuring).
		mustClick(t, tt, "Context")
		waitText(t, tt, "项目指令")
		waitText(t, tt, "共享记忆")
		waitText(t, tt, "置顶文件")
		waitText(t, tt, "项目文件")
		waitText(t, tt, "AGENTS.md")
		waitText(t, tt, "docs/architecture/context-panel.md")
		waitText(t, tt, "internal/server/server.go")

		chatBox, okChat := tt.Find("主对话已就绪，已派发登录限流任务。")
		ctxBox, okCtx := tt.Find("置顶文件")
		if !okChat || !okCtx || chatBox.X+chatBox.W > ctxBox.X {
			t.Fatalf("Context panel obscured main chat: chat=%+v (ok=%v) ctx=%+v (ok=%v)", chatBox, okChat, ctxBox, okCtx)
		}
		saveShot(t, tt, "context-"+mode+"-default")

		// Edit Instructions and Memory -> dirty state appears -> Save sends updateContext.
		mustClick(t, tt, "项目指令")
		tt.Type("\n3. 提交前核对截图")
		mustClick(t, tt, "共享记忆")
		tt.Type("\n- 新增 Context 右侧切页")
		waitText(t, tt, "有未保存改动")
		if mode == "light" {
			saveShot(t, tt, "context-light-editing")
		}

		mustClick(t, tt, "保存")
		waitCond(t, tt, "updateContext RPC", func() bool { return len(s.callsOf("updateContext")) == 1 })
		waitText(t, tt, "已保存")

		q := s.callsOf("updateContext")[0]
		if q.Project != "p1" || q.Rev != 3 {
			t.Fatalf("unexpected updateContext meta: %+v", q)
		}
		if !strings.Contains(q.Instructions, "提交前核对截图") || !strings.Contains(q.Memory, "新增 Context 右侧切页") {
			t.Fatalf("unexpected updateContext payload: %+v", q)
		}

		// Open Project Settings -> shares the exact saved instructions & memory.
		mustClick(t, tt, "项目更多")
		if err := tt.ChooseMenuItem("项目设置"); err != nil {
			t.Fatal(err)
		}
		waitText(t, tt, "保存设置")
		if !tt.HasText("提交前核对截图") || !tt.HasText("新增 Context 右侧切页") {
			t.Fatalf("Project Settings did not reflect saved Context: %q", tt.Texts())
		}

		// Edit memory in Project Settings and save -> Context panel reflects updated state.
		mustClick(t, tt, "项目记忆")
		tt.Type("\n- 来自项目设置的补充")
		mustClick(t, tt, "保存设置")
		waitCond(t, tt, "update RPC", func() bool { return len(s.callsOf("update")) == 1 })
		waitText(t, tt, "来自项目设置的补充")
	})
}

func TestContextPanelFileOpsRevStabilityAndErrors(t *testing.T) {
	s := contextFixture(t)
	tt := openTestUI(t, s, 1360, 860)
	waitText(t, tt, "登录限流")

	mustClick(t, tt, "Context")
	waitText(t, tt, "internal/server/server.go")

	// Start an unsaved draft first to prove file operations do NOT bump Rev or disrupt text draft.
	mustClick(t, tt, "共享记忆")
	tt.Type("\n- 未保存草稿行")
	waitText(t, tt, "有未保存改动")

	// Add a new unpinned file via the inline form.
	mustClick(t, tt, "添加文件")
	waitText(t, tt, "确认添加")
	mustClick(t, tt, "文件路径")
	tt.Type("docs/runbook.md")
	mustClick(t, tt, "确认添加")
	waitCond(t, tt, "addFile RPC", func() bool { return len(s.callsOf("addFile")) == 1 })
	waitText(t, tt, "docs/runbook.md")
	if q := s.callsOf("addFile")[0]; q.Project != "p1" || q.Path != "docs/runbook.md" || q.Pinned {
		t.Fatalf("unexpected addFile request: %+v", q)
	}

	// Verify before-pin screenshot (docs/runbook.md is in 项目文件, below 置顶文件).
	// Move cursor away from file rows before capturing clean before/after pin shots.
	tt.MoveTo(ui.Point{X: 10, Y: 10})
	saveShot(t, tt, "context-light-before-pin")
	pinnedHead, okPH := tt.Find("置顶文件")
	projHead, okPF := tt.Find("项目文件")
	runbookBefore, okRB := tt.Find("docs/runbook.md")
	if !okPH || !okPF || !okRB || runbookBefore.Y <= projHead.Y {
		t.Fatalf("expected docs/runbook.md under 项目文件: pinned=%+v proj=%+v row=%+v", pinnedHead, projHead, runbookBefore)
	}

	// Pin docs/runbook.md -> moves above 项目文件 into 置顶文件; Rev stays 3; draft stays intact without conflict!
	mustClick(t, tt, "置顶 docs/runbook.md")
	waitCond(t, tt, "pinFile true RPC", func() bool { return len(s.callsOf("pinFile")) == 1 })
	if q := s.callsOf("pinFile")[0]; q.Project != "p1" || q.Path != "docs/runbook.md" || !q.Pinned {
		t.Fatalf("unexpected pinFile request: %+v", q)
	}
	waitCond(t, tt, "runbook moved to pinned section", func() bool {
		ph, ok1 := tt.Find("项目文件")
		rb, ok2 := tt.Find("docs/runbook.md")
		return ok1 && ok2 && rb.Y < ph.Y
	})
	tt.MoveTo(ui.Point{X: 10, Y: 10})
	saveShot(t, tt, "context-light-after-pin")

	if tt.HasText("别处更新") || tt.HasText("别处改过") {
		t.Fatalf("file pin operation must not trigger Rev conflict: %q", tt.Texts())
	}
	if !tt.HasText("未保存草稿行") {
		t.Fatalf("file pin operation lost unsaved draft: %q", tt.Texts())
	}

	// Unpin docs/runbook.md -> returns below 项目文件.
	mustClick(t, tt, "取消置顶 docs/runbook.md")
	waitCond(t, tt, "pinFile false RPC", func() bool { return len(s.callsOf("pinFile")) == 2 })
	if q := s.callsOf("pinFile")[1]; q.Pinned {
		t.Fatalf("expected unpin Pinned=false: %+v", q)
	}
	waitCond(t, tt, "runbook returned to project files", func() bool {
		ph, ok1 := tt.Find("项目文件")
		rb, ok2 := tt.Find("docs/runbook.md")
		return ok1 && ok2 && rb.Y > ph.Y
	})

	// Remove reference -> row disappears, Rev unchanged.
	mustClick(t, tt, "移除 docs/runbook.md")
	waitCond(t, tt, "removeFile RPC", func() bool { return len(s.callsOf("removeFile")) == 1 })
	waitGone(t, tt, "docs/runbook.md")

	// Add with 同时置顶 and Enter submit.
	mustClick(t, tt, "添加文件")
	mustClick(t, tt, "同时置顶")
	mustClick(t, tt, "文件路径")
	tt.Type("README.md")
	tt.Key(0, ui.KeyEnter)
	waitCond(t, tt, "addFile pinned RPC", func() bool { return len(s.callsOf("addFile")) == 2 })
	if q := s.callsOf("addFile")[1]; q.Path != "README.md" || !q.Pinned {
		t.Fatalf("expected pinned addFile via Enter: %+v", q)
	}
	waitGone(t, tt, "确认添加")
	waitText(t, tt, "取消置顶 README.md")

	// Error feedback: adding invalid parent path shows inline error and preserves input.
	mustClick(t, tt, "添加文件")
	mustClick(t, tt, "文件路径")
	tt.Type("../secret.txt")
	mustClick(t, tt, "确认添加")
	waitText(t, tt, "文件路径不能含有上级目录")
	if !tt.HasText("../secret.txt") {
		t.Fatalf("failed addFile should keep input text for correction: %q", tt.Texts())
	}
	saveShot(t, tt, "context-light-add-error")
	mustClick(t, tt, "关闭上下文提示")
	waitGone(t, tt, "文件路径不能含有上级目录")
	mustClick(t, tt, "取消添加")

	// Unsaved draft from before all file ops still saves cleanly at original Rev=3!
	mustClick(t, tt, "保存")
	waitCond(t, tt, "updateContext after file ops", func() bool { return len(s.callsOf("updateContext")) == 1 })
	if q := s.callsOf("updateContext")[0]; q.Rev != 3 {
		t.Fatalf("expected Rev=3 unchanged by file ops, got %+v", q)
	}
	waitText(t, tt, "已保存")
}

func TestContextPanelConflictPreservesDraft(t *testing.T) {
	s := contextFixture(t)
	tt := openTestUI(t, s, 1360, 860)
	waitText(t, tt, "登录限流")

	mustClick(t, tt, "Context")
	waitText(t, tt, "共享记忆")

	// Case 1: Stale Rev on RPC (server changed without prior watch push).
	mustClick(t, tt, "共享记忆")
	tt.Type("\n- 我的本地草稿 A")
	waitText(t, tt, "有未保存改动")

	s.mu.Lock()
	s.state.Projects[0].Memory += "\n- 远端 agent 写入的记忆"
	s.state.Projects[0].Rev++
	s.version++
	s.mu.Unlock()

	mustClick(t, tt, "保存")
	waitCond(t, tt, "first updateContext conflict", func() bool { return len(s.callsOf("updateContext")) == 1 })
	waitText(t, tt, "你的草稿已保留")
	if !tt.HasText("我的本地草稿 A") {
		t.Fatalf("conflict lost local draft: %q", tt.Texts())
	}
	saveShot(t, tt, "context-light-conflict")

	// Overwrite save knowingly uses the latest server Rev (4) and succeeds.
	mustClick(t, tt, "覆盖保存")
	waitCond(t, tt, "second updateContext overwrite", func() bool { return len(s.callsOf("updateContext")) == 2 })
	if q := s.callsOf("updateContext")[1]; q.Rev != 4 || !strings.Contains(q.Memory, "我的本地草稿 A") {
		t.Fatalf("overwrite save did not use latest Rev=4 or draft: %+v", q)
	}
	waitGone(t, tt, "你的草稿已保留")
	waitText(t, tt, "已保存")

	// Case 2: Live push via watch while user has unsaved draft -> conflict notice + reload latest.
	mustClick(t, tt, "共享记忆")
	tt.Type("\n- 待放弃的本地草稿 B")
	waitText(t, tt, "有未保存改动")

	s.push(func() {
		s.state.Projects[0].Memory = "- 最新共享记忆（来自 agent remember）"
		s.state.Projects[0].Rev++
		s.version++
	})
	waitText(t, tt, "你的草稿已保留")
	if !tt.HasText("待放弃的本地草稿 B") {
		t.Fatalf("watch push overwrote dirty draft: %q", tt.Texts())
	}

	mustClick(t, tt, "载入最新")
	waitGone(t, tt, "你的草稿已保留")
	waitText(t, tt, "最新共享记忆（来自 agent remember）")
	if tt.HasText("待放弃的本地草稿 B") {
		t.Fatalf("reload latest did not replace draft: %q", tt.Texts())
	}
}

func TestContextPanelProjectIsolationAndNoHomePollution(t *testing.T) {
	now := time.Unix(1_000_000, 0).UnixMilli()
	s := newFakeServer(t, projects.State{
		Active: "p1",
		Projects: []projects.Project{
			{
				ID: "home", Name: "SuperIU 助手", Home: true,
				Instructions: "全局助手指令", Memory: "全局助手记忆",
			},
			{
				ID: "p1", Name: "项目甲", Root: "/work/a", PrimaryID: "l1", Rev: 1,
				Instructions: "甲的指令", Memory: "甲的记忆",
				Files:          []projects.ContextFile{{Path: "alpha/spec.md", Pinned: true}},
				ProjectThreads: []projects.Thread{{ID: "l1", Agent: "claude"}},
				Features:       []projects.Feature{{ID: "fa", Title: "甲任务", Status: "doing", UpdatedAt: now}},
			},
			{
				ID: "p2", Name: "项目乙", Root: "/work/b", PrimaryID: "l2", Rev: 2,
				Instructions: "乙的指令", Memory: "乙的记忆",
				Files:          []projects.ContextFile{{Path: "beta/readme.md", Pinned: false}},
				ProjectThreads: []projects.Thread{{ID: "l2", Agent: "codex"}},
				Features:       []projects.Feature{{ID: "fb", Title: "乙任务", Status: "todo", UpdatedAt: now}},
			},
		},
	}, map[string]rpc.Live{
		"l1": {Thread: "l1", State: "idle", Size: 1},
		"l2": {Thread: "l2", State: "idle", Size: 1},
	})
	s.messages["l1"] = []harness.Message{{ID: "m1", Role: "assistant", Text: "甲已就绪", At: 1}}
	s.messages["l2"] = []harness.Message{{ID: "m2", Role: "assistant", Text: "乙已就绪", At: 1}}

	tt := openTestUI(t, s, 1360, 860)
	// Starts on Home: must NOT show Context tab or right pane.
	waitText(t, tt, "有什么要做的，直接说")
	if _, ok := tt.Find("Context"); ok {
		t.Fatal("Home page must not show Context tab")
	}
	if tt.HasText("置顶文件") || tt.HasText("项目文件") {
		t.Fatalf("Home page polluted by Context panel: %q", tt.Texts())
	}

	// Open Project A -> Context -> type unsaved draft & trigger error.
	mustClick(t, tt, "项目甲")
	waitText(t, tt, "甲已就绪")
	mustClick(t, tt, "Context")
	waitText(t, tt, "alpha/spec.md")
	mustClick(t, tt, "项目指令")
	tt.Type(" + 甲草稿")
	mustClick(t, tt, "添加文件")
	mustClick(t, tt, "文件路径")
	tt.Type("../bad-a")
	mustClick(t, tt, "确认添加")
	waitText(t, tt, "文件路径不能含有上级目录")

	// Switch to Project B -> zero bleed from Project A!
	mustClick(t, tt, "项目乙")
	waitText(t, tt, "乙已就绪")
	waitText(t, tt, "乙的指令")
	waitText(t, tt, "乙的记忆")
	waitText(t, tt, "beta/readme.md")
	for _, leaked := range []string{"甲草稿", "alpha/spec.md", "../bad-a", "文件路径不能含有上级目录"} {
		if tt.HasText(leaked) {
			t.Fatalf("Project A state leaked into Project B (%q): %q", leaked, tt.Texts())
		}
	}

	// Switch back to Home -> Context panel hidden again.
	mustClick(t, tt, "SuperIU 助手")
	waitText(t, tt, "有什么要做的，直接说")
	if _, ok := tt.Find("Context"); ok {
		t.Fatal("Home page showed Context tab after returning from project")
	}

	// Switch back to Project A -> Project A's unsaved draft is still intact.
	mustClick(t, tt, "项目甲")
	waitText(t, tt, "甲草稿")
}

func TestContextPanelEmptyLongPathsScrollingAndSmallWindow(t *testing.T) {
	// 1) Empty state.
	sEmpty := newFakeServer(t, projects.State{
		Active: "p0",
		Projects: []projects.Project{{
			ID: "p0", Name: "新项目", Root: "/work/empty", PrimaryID: "l0",
			ProjectThreads: []projects.Thread{{ID: "l0", Agent: "claude"}},
		}},
	}, map[string]rpc.Live{"l0": {Thread: "l0", State: "idle", Size: 1}})
	sEmpty.messages["l0"] = []harness.Message{{ID: "m0", Role: "assistant", Text: "新项目主对话已就绪", At: 1}}

	ttEmpty := openTestUI(t, sEmpty, 1360, 860)
	waitText(t, ttEmpty, "新项目主对话已就绪")
	mustClick(t, ttEmpty, "Context")
	waitText(t, ttEmpty, "还没有置顶文件")
	waitText(t, ttEmpty, "还没有引用文件")
	saveShot(t, ttEmpty, "context-light-empty")

	// 2) Long paths, long multiline content, many files -> scroll & small windows.
	longPinned := "packages/desktop/src/components/workspace/context/very-long-architecture-specification-document-v2.md"
	longUnpinned := "services/authentication/internal/middleware/ratelimit/sliding_window_distributed_limiter_config_v2.go"
	files := []projects.ContextFile{
		{Path: longPinned, Pinned: true},
		{Path: "docs/design/superiu-context-shared-memory-protocol-and-conflict-resolution.md", Pinned: true},
		{Path: longUnpinned, Pinned: false},
	}
	for i := 1; i <= 12; i++ {
		files = append(files, projects.ContextFile{
			Path: fmt.Sprintf("internal/modules/batch_%02d/handler_service_implementation.go", i),
		})
	}
	longInstructions := strings.Join([]string{
		"1. 所有改动限制在独立 worktree，不直接写主干分支。",
		"2. 界面严格遵循平面低饱和风格，不引入多余阴影和彩色装饰。",
		"3. 修改共享上下文前先核对项目 Rev，遇到冲突必须保留用户草稿。",
		"4. 任何文件引用操作只维护相对路径，绝不删除磁盘文件。",
		"5. 完成后补齐 Mygo harness 交互测试并查验真实截图。",
	}, "\n")
	longMemory := strings.Join([]string{
		"- 2026-12-28：服务端上下文接口已锁定 updateContext/addFile/pinFile/removeFile",
		"- 2026-12-28：文件操作不改变项目 Rev，文字编辑和 agent 记忆工具才递增 Rev",
		"- 2026-12-29：右侧栏采用任务与 Context 平级切页，不遮挡主对话",
		"- 2026-12-29：Home 助手页不挂载项目右侧栏，避免污染全局入口",
		"- 2026-12-29：超长路径在窄窗口下必须单行省略且不挤压置顶与移除按钮",
	}, "\n")

	bothModes(t, func(t *testing.T, mode string, opt ui.TesterOptions) {
		sLong := newFakeServer(t, projects.State{
			Active: "pl",
			Projects: []projects.Project{{
				ID: "pl", Name: "大型工程", Root: "/work/large", PrimaryID: "ll", Rev: 7,
				Instructions:   longInstructions,
				Memory:         longMemory,
				Files:          files,
				ProjectThreads: []projects.Thread{{ID: "ll", Agent: "claude"}},
			}},
		}, map[string]rpc.Live{"ll": {Thread: "ll", State: "idle", Size: 1}})
		sLong.messages["ll"] = []harness.Message{{ID: "ml", Role: "assistant", Text: "大型工程主对话已就绪", At: 1}}

		tt := openTestUI(t, sLong, 1360, 860, opt)
		waitText(t, tt, "大型工程主对话已就绪")
		mustClick(t, tt, "Context")
		waitText(t, tt, longPinned)

		// Action buttons on long-path rows must stay inside window and keep full size.
		for _, label := range []string{"取消置顶 " + longPinned, "移除 " + longPinned} {
			r, ok := tt.Find(label)
			if !ok {
				t.Fatalf("missing action button %q", label)
			}
			if r.W < iconBtnSize-1 || r.X+r.W > 1360.5 {
				t.Errorf("button %q squeezed or clipped: %+v", label, r)
			}
		}
		saveShot(t, tt, "context-"+mode+"-long")

		// Scroll down to verify bottom-most file row comes into viewport.
		ctxBox, ok := tt.Find("置顶文件")
		if !ok {
			t.Fatal("missing 置顶文件")
		}
		lastPath := "internal/modules/batch_12/handler_service_implementation.go"
		p := ui.Point{X: ctxBox.X + 100, Y: ctxBox.Y + 80}
		tt.MoveTo(p)
		for range 30 {
			if r, ok := tt.Find(lastPath); ok && r.Y > 0 && r.Y+r.H <= 860 {
				break
			}
			tt.Scroll(p, 0, 120)
		}
		lastBox, ok := tt.Find(lastPath)
		if !ok || lastBox.Y+lastBox.H > 860.5 {
			t.Fatalf("failed to scroll bottom file into view: box=%+v ok=%v", lastBox, ok)
		}

		if mode == "light" {
			// Scroll back near top so medium/compact shots show the full header + editors + files flow,
			// while keeping scroll-preserved state verified above.
			for range 30 {
				tt.Scroll(p, 0, -120)
			}
			// Medium overlay window (1000x760).
			tt.Resize(1000, 760)
			tt.Frame()
			// On resize from Wide to Medium without an open task, right pane collapses -> open it via 任务栏.
			mustClick(t, tt, "任务栏")
			waitText(t, tt, "置顶文件")
			saveShot(t, tt, "context-medium-1000x760")

			// Compact small window (760x600).
			tt.Resize(760, 600)
			tt.Frame()
			waitText(t, tt, "置顶文件")
			for _, label := range []string{"取消置顶 " + longPinned, "移除 " + longPinned} {
				r, ok := tt.Find(label)
				if !ok {
					t.Fatalf("compact missing button %q", label)
				}
				if r.W < iconBtnSize-1 || r.X+r.W > 760.5 {
					t.Errorf("compact button %q squeezed or clipped: %+v", label, r)
				}
			}
			saveShot(t, tt, "context-compact-760x600")
		}
	})
}
