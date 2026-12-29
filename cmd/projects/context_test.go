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
			// Medium window (1000x760): Context stays open side-by-side and yields sidebar.
			tt.Resize(1000, 760)
			tt.Frame()
			waitText(t, tt, "置顶文件")
			saveShot(t, tt, "context-medium-1000x760")

			// Compact small window (760x600): Context stays open side-by-side with main chat.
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
func rectsOverlap(a, b ui.Rect) bool {
	return a.X < b.X+b.W-0.5 && b.X < a.X+a.W-0.5 && a.Y < b.Y+b.H-0.5 && b.Y < a.Y+a.H-0.5
}

func TestContextPanelNeverObscuresChatOrLeaksClicks(t *testing.T) {
	sizes := []struct {
		name string
		w, h float32
	}{
		{"1360x860", 1360, 860},
		{"1180x860", 1180, 860},
		{"1179x860", 1179, 860},
		{"1000x760", 1000, 760},
		{"820x700", 820, 700},
		{"760x600", 760, 600},
		{"740x550", 740, 550},
	}

	for _, sz := range sizes {
		t.Run(sz.name, func(t *testing.T) {
			s := contextFixture(t)
			tt := openTestUI(t, s, sz.w, sz.h)
			waitText(t, tt, "主对话已就绪，已派发登录限流任务。")

			// Type a chat draft before opening Context.
			mustClick(t, tt, "消息草稿")
			tt.Type("聊天未发送草稿")
			waitText(t, tt, "聊天未发送草稿")

			// Open Context panel.
			if _, ok := tt.Find("Context"); !ok {
				mustClick(t, tt, "任务栏")
				waitText(t, tt, "Context")
			}
			mustClick(t, tt, "Context")
			waitText(t, tt, "项目指令")
			waitText(t, tt, "置顶文件")

			// Geometric assertions: main chat message, composer, and Context panel must all
			// remain inside the window and must NEVER overlap each other.
			chatMsg, okMsg := tt.Find("主对话已就绪，已派发登录限流任务。")
			composer, okComp := tt.Find("消息输入区")
			ctxInstr, okInstr := tt.Find("项目指令")
			ctxPinned, okPin := tt.Find("置顶文件")
			ctxClose, okClose := tt.Find("收起任务栏")
			if !okMsg || !okComp || !okInstr || !okPin || !okClose {
				t.Fatalf("missing elements at %s: msg=%v comp=%v instr=%v pin=%v close=%v texts=%q",
					sz.name, okMsg, okComp, okInstr, okPin, okClose, tt.Texts())
			}
			for name, r := range map[string]ui.Rect{
				"chatMsg": chatMsg, "composer": composer, "ctxInstr": ctxInstr, "ctxPinned": ctxPinned, "ctxClose": ctxClose,
			} {
				if r.W <= 0 || r.H <= 0 || r.X < -0.5 || r.Y < -0.5 || r.X+r.W > sz.w+0.5 || r.Y+r.H > sz.h+0.5 {
					t.Errorf("%s out of bounds at %s: %+v", name, sz.name, r)
				}
			}
			// Derive Context panel bounding box from its visible controls.
			ctxBox := ui.Rect{
				X: ctxInstr.X,
				Y: ctxClose.Y,
				W: (ctxClose.X + ctxClose.W) - ctxInstr.X,
				H: (ctxPinned.Y + ctxPinned.H) - ctxClose.Y,
			}
			if rectsOverlap(chatMsg, ctxBox) {
				t.Fatalf("Context obscured chat message at %s: chat=%+v ctx=%+v", sz.name, chatMsg, ctxBox)
			}
			if rectsOverlap(composer, ctxBox) {
				t.Fatalf("Context obscured chat composer at %s: composer=%+v ctx=%+v", sz.name, composer, ctxBox)
			}
			if composer.W < 240 {
				t.Errorf("composer too narrow at %s: %+v", sz.name, composer)
			}

			// Clicking actual content inside Context (non-input area) and typing + Enter must NOT
			// touch the chat draft or trigger chat send.
			tt.ClickAt(ui.Point{X: ctxPinned.X + ctxPinned.W/2, Y: ctxPinned.Y + ctxPinned.H/2})
			tt.Type("不应发给聊天")
			tt.Key(0, ui.KeyEnter)
			tt.Frame()
			if len(s.callsOf("send")) != 0 {
				t.Fatalf("clicking Context content triggered chat send at %s: %+v", sz.name, s.callsOf("send"))
			}
			if !tt.HasExactText("聊天未发送草稿") {
				t.Fatalf("chat draft changed after clicking Context at %s: %q", sz.name, tt.Texts())
			}
			// Typing inside Context's own TextArea edits Context only, never chat draft.
			mustClick(t, tt, "项目指令")
			tt.Type("·指令")
			tt.Frame()
			if len(s.callsOf("send")) != 0 {
				t.Fatalf("typing in Context triggered chat send at %s: %+v", sz.name, s.callsOf("send"))
			}
			if !tt.HasExactText("聊天未发送草稿") {
				t.Fatalf("typing in Context altered chat draft at %s: %q", sz.name, tt.Texts())
			}
			// Clicking back to chat composer still works normally.
			mustClick(t, tt, "消息草稿")
			tt.Type("!")
			waitText(t, tt, "聊天未发送草稿!")
			// Clicking non-input Context area blurs chat composer again so Enter does not send.
			tt.ClickAt(ui.Point{X: ctxPinned.X + ctxPinned.W/2, Y: ctxPinned.Y + ctxPinned.H/2})
			tt.Key(0, ui.KeyEnter)
			tt.Frame()
			if len(s.callsOf("send")) != 0 {
				t.Fatalf("Enter after blurring to Context triggered send at %s", sz.name)
			}

			// Below 1180, sidebar yields space and remains accessible via 侧栏 button.
			if sz.w < wideAt {
				if _, ok := tt.Find("侧栏"); !ok {
					t.Fatalf("expected 侧栏 toggle button when sidebar yields at %s", sz.name)
				}
				mustClick(t, tt, "侧栏")
				waitText(t, tt, "dev · 已连接")
				tt.Key(0, ui.KeyEscape)
				tt.Advance(250 * time.Millisecond)
				waitGone(t, tt, "dev · 已连接")
			}

			// Switching back to Tasks tab preserves original task overlay layout below 1180.
			mustClick(t, tt, "任务页")
			waitText(t, tt, "登录限流")
			if sz.w == 760 {
				// On compact (760), task list takes the window (original overlay behavior).
				taskRow, ok := tt.Find("登录限流")
				if !ok || taskRow.X > 60 {
					t.Fatalf("compact task tab should preserve full-width overlay: %+v ok=%v", taskRow, ok)
				}
			}
		})
	}

	// Explicit regression for the reported 760x600 (82, 516) click-through scenario:
	// with side-by-side Split, Context sits on the right half so (82, 516) is visibly in the
	// chat column (not under Context), and clicking any point inside Context never leaks to chat.
	t.Run("760x600-no-click-through-and-resize", func(t *testing.T) {
		s := contextFixture(t)
		tt := openTestUI(t, s, 760, 600)
		waitText(t, tt, "主对话已就绪，已派发登录限流任务。")
		mustClick(t, tt, "消息草稿")
		tt.Type("保留这条草稿")
		mustClick(t, tt, "任务栏")
		waitText(t, tt, "Context")
		mustClick(t, tt, "Context")
		waitText(t, tt, "项目指令")

		composer, okComp := tt.Find("消息输入区")
		ctxPinned, okPin := tt.Find("置顶文件")
		if !okComp || !okPin {
			t.Fatalf("missing composer=%v ctxPinned=%v", okComp, okPin)
		}
		if composer.X+composer.W > ctxPinned.X {
			t.Fatalf("composer overlapped Context at 760x600: composer=%+v ctxPinned=%+v", composer, ctxPinned)
		}
		// Explicitly re-focus chat composer while Context is already open side-by-side,
		// then click non-input areas inside Context and type + Enter -> 0 sends, draft intact.
		for range 3 {
			mustClick(t, tt, "消息草稿")
			tt.ClickAt(ui.Point{X: ctxPinned.X + 8, Y: ctxPinned.Y + ctxPinned.H/2})
			tt.Type("穿透测试")
			tt.Key(0, ui.KeyEnter)
			tt.Frame()
		}
		if len(s.callsOf("send")) != 0 {
			t.Fatalf("Context clicks leaked to chat send: %+v", s.callsOf("send"))
		}
		if !tt.HasExactText("保留这条草稿") {
			t.Fatalf("chat draft corrupted: %q", tt.Texts())
		}

		// Verify (82, 516) now lands inside the visible chat column (not under Context),
		// and clicking inside the Context panel region never hits the composer.
		ctxPanel, okPanel := tt.Find("Context 面板")
		if !okPanel {
			t.Fatalf("missing Context 面板 region")
		}
		if rectsOverlap(composer, ctxPanel) {
			t.Fatalf("composer overlaps Context 面板 at 760x600: composer=%+v panel=%+v", composer, ctxPanel)
		}
		if 82 >= ctxPanel.X && 82 <= ctxPanel.X+ctxPanel.W && 516 >= ctxPanel.Y && 516 <= ctxPanel.Y+ctxPanel.H {
			t.Fatalf("point (82, 516) unexpectedly inside Context panel at 760x600: panel=%+v", ctxPanel)
		}
		saveShot(t, tt, "context-small-760x600-split")

		// Resize through 760 -> 820 -> 1000 -> 1179 -> 1180 -> 1360 -> 760:
		// Context stays open, chat draft survives, and no overlap occurs at any step.
		for _, rw := range []float32{820, 1000, 1179, 1180, 1360, 760} {
			tt.Resize(rw, 600)
			tt.Frame()
			waitText(t, tt, "置顶文件")
			comp, ok1 := tt.Find("消息输入区")
			pnl, ok2 := tt.Find("Context 面板")
			if !ok1 || !ok2 || rectsOverlap(comp, pnl) {
				t.Fatalf("overlap or missing after resize to %v: comp=%+v(%v) pnl=%+v(%v)", rw, comp, ok1, pnl, ok2)
			}
			if !tt.HasExactText("保留这条草稿") {
				t.Fatalf("chat draft lost after resize to %v", rw)
			}
			if rw == 820 || rw == 1179 {
				saveShot(t, tt, fmt.Sprintf("context-split-%dx600", int(rw)))
			}
		}
	})
}

func TestContextPanelMemoryNotesAttributionAndUndo(t *testing.T) {
	now := time.Unix(1_000_000, 0).UnixMilli()
	mem := "- 统一使用中文错误文案\n- 导出超时 30 秒\n- 登录限流采用滑动窗口，每分钟 5 次"
	editOld := "导出超时 10 秒"
	editNew := "导出超时 30 秒"
	editOffset := strings.Index(mem, editNew)

	// No main chat started yet (PrimaryID == ""), but workers already wrote and edited shared memory.
	s := newFakeServer(t, projects.State{
		Active: "p1",
		Projects: []projects.Project{{
			ID: "p1", Name: "商店", Root: "/work/shop", Rev: 5,
			Instructions: "改动前先看记忆记录",
			Memory:       mem,
			Notes: []projects.Note{
				{ID: "n-lead", Text: "统一使用中文错误文案", At: now - 30*60*1000},
				{ID: "n-edit", Thread: "t2", Old: editOld, Text: editNew, Offset: editOffset, At: now - 10*60*1000},
				{ID: "n-worker", Thread: "t1", Text: "登录限流采用滑动窗口，每分钟 5 次", At: now - 2*60*1000},
			},
			Features: []projects.Feature{
				{ID: "f1", Title: "登录限流", Status: "doing", UpdatedAt: now, Threads: []projects.Thread{{ID: "t1", N: 1, Agent: "codex"}}},
				{ID: "f2", Title: "导出报表", Status: "review", UpdatedAt: now, Threads: []projects.Thread{{ID: "t2", N: 2, Agent: "pi"}}},
			},
		}},
	}, map[string]rpc.Live{
		"t1": {Thread: "t1", State: "working", Step: "补单测"},
		"t2": {Thread: "t2", State: "done", Reply: "已调大超时"},
	})

	tt := openTestUI(t, s, 1360, 860, ui.TesterOptions{Now: time.Unix(1_000_000, 0)})
	// Main chat has NOT started yet (firstWords screen).
	waitText(t, tt, "说目标，主对话来拆")
	mustClick(t, tt, "Context")
	waitText(t, tt, "记忆记录")

	// Source attribution and append/edit distinction must be visible.
	waitText(t, tt, "任务「登录限流」· #1")
	waitText(t, tt, "任务「导出报表」· #2")
	waitText(t, tt, "主对话")
	waitText(t, tt, "追加")
	waitText(t, tt, "更正")
	waitText(t, tt, editOld)
	waitText(t, tt, editNew)
	saveShot(t, tt, "context-light-notes-no-lead")

	// Write an unsaved local draft, then independently undo worker t2's edit note ->
	// uses Op: forget AND preserves the unsaved draft!
	mustClick(t, tt, "共享记忆")
	tt.Type("\n- 本地未保存草稿")
	waitText(t, tt, "有未保存改动")

	mustClick(t, tt, "撤回 n-edit")
	waitCond(t, tt, "forget n-edit RPC", func() bool { return len(s.callsOf("forget")) == 1 })
	if q := s.callsOf("forget")[0]; q.Project != "p1" || q.Item != "n-edit" {
		t.Fatalf("unexpected forget request: %+v", q)
	}
	waitGone(t, tt, "撤回 n-edit")
	// Unsaved draft MUST survive forget, with explicit conflict/keep-draft banner.
	if !tt.HasText("本地未保存草稿") {
		t.Fatalf("forget lost unsaved draft: %q", tt.Texts())
	}
	waitText(t, tt, "载入最新")
	tt.MoveTo(ui.Point{X: 10, Y: 10})
	saveShot(t, tt, "context-light-notes-undo-draft")

	// Reload latest -> sees reverted memory ("导出超时 10 秒"), worker t1's note still present.
	mustClick(t, tt, "载入最新")
	waitText(t, tt, "导出超时 10 秒")
	if tt.HasText("本地未保存草稿") {
		t.Fatalf("reload latest did not discard draft: %q", tt.Texts())
	}

	// Now with clean state, undo worker t1's append note -> cleanly updates editor without conflict.
	mustClick(t, tt, "撤回 n-worker")
	waitCond(t, tt, "forget n-worker RPC", func() bool { return len(s.callsOf("forget")) == 2 })
	if q := s.callsOf("forget")[1]; q.Project != "p1" || q.Item != "n-worker" {
		t.Fatalf("unexpected second forget request: %+v", q)
	}
	waitGone(t, tt, "撤回 n-worker")
	waitGone(t, tt, "登录限流采用滑动窗口，每分钟 5 次")
	if tt.HasText("载入最新") {
		t.Fatalf("clean forget should not raise conflict banner: %q", tt.Texts())
	}
	// Narrow window (760x600) with long task title & long memory edit/append content:
	// attribution truncates cleanly without squeezing or clipping the 撤回 button.
	longTaskTitle := "跨端多租户认证登录接口滑动窗口限流与全链路审计日志治理专项"
	longOld := "默认超时时间固定为 10 秒且不允许按租户单独覆盖，超时后直接中断导出任务"
	longNew := "默认超时时间调整为 30 秒，允许按租户在配置中心覆盖，超时前保留断点续传状态"
	longMem := "- " + longNew
	sNarrow := newFakeServer(t, projects.State{
		Active: "pn",
		Projects: []projects.Project{{
			ID: "pn", Name: "大型工程", Root: "/work/narrow", Rev: 2,
			Instructions: "窄屏核验长来源与长记忆记录",
			Memory:       longMem,
			Notes: []projects.Note{
				{ID: "n-long", Thread: "tl", Old: longOld, Text: longNew, Offset: strings.Index(longMem, longNew), At: now - 5*60*1000},
			},
			Features: []projects.Feature{
				{ID: "fl", Title: longTaskTitle, Status: "doing", UpdatedAt: now, Threads: []projects.Thread{{ID: "tl", N: 12, Agent: "codex"}}},
			},
		}},
	}, map[string]rpc.Live{"tl": {Thread: "tl", State: "working", Step: "跑单测"}})

	ttNarrow := openTestUI(t, sNarrow, 760, 600, ui.TesterOptions{Now: time.Unix(1_000_000, 0)})
	waitText(t, ttNarrow, "说目标，主对话来拆")
	mustClick(t, ttNarrow, "任务栏")
	waitText(t, ttNarrow, "Context")
	mustClick(t, ttNarrow, "Context")
	waitText(t, ttNarrow, "记忆记录")
	waitText(t, ttNarrow, "任务「"+longTaskTitle+"」· #12")
	undoBtn, okUndo := ttNarrow.Find("撤回 n-long")
	if !okUndo || undoBtn.W < 32 || undoBtn.X+undoBtn.W > 760.5 {
		t.Fatalf("narrow window undo button squeezed or clipped: box=%+v ok=%v", undoBtn, okUndo)
	}
	compNarrow, okCN := ttNarrow.Find("消息输入区")
	pnlNarrow, okPN := ttNarrow.Find("Context 面板")
	if !okCN || !okPN || rectsOverlap(compNarrow, pnlNarrow) {
		t.Fatalf("narrow window notes overlapped composer: comp=%+v(%v) pnl=%+v(%v)", compNarrow, okCN, pnlNarrow, okPN)
	}
	ttNarrow.MoveTo(ui.Point{X: 10, Y: 10})
	saveShot(t, ttNarrow, "context-light-notes-760x600")
}
