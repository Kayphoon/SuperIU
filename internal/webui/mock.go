package webui

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Kayphoon/SuperIU/internal/harness"
)

// Mock streaming cadence: 8 chunks * 250ms = 2s, within the 1.5-3s demo
// target. Tests may shorten these to keep the suite fast.
var (
	mockStreamChunks   = 8
	mockStreamInterval = 250 * time.Millisecond
)

type mockQueueReceipt struct {
	ID, State string
	At        int64
}

// MockBridge is an in-memory, fully interactive backend used for demos,
// headless screenshots and when superiud is unreachable. Every mutating call
// really changes the in-memory state and publishes the matching PushEvent.
type MockBridge struct {
	mu              sync.Mutex
	hub             *EventHub
	connectionLabel string

	projects        []Project
	activeProjectID string
	threads         []WorkerThread
	tasks           []FeatureTask
	inbox           []InboxItem
	messages        map[string][]ChatMessage
	contexts        map[string]*ContextData
	diffs           map[string]GitStatus
	models          []ModelOption
	terminalInputs  map[string][]string
	files           map[string]string
	streamCancels   map[string]chan struct{}
	queues          map[string][]QueueItem
	queuePaused     map[string]bool
	queueReceipts   map[string]map[string]mockQueueReceipt
	receiptOverflow map[string]bool
	receiptFloor    map[string]int64
	mergeTrain      *mockMergeTrainState

	nextMsgID     int
	nextQueueID   int
	nextNoteID    int
	nextTaskID    int
	nextProjectID int
	nextInboxID   int

	rightPanelWidth int
	rightPanelOpen  bool
}

func NewMockBridge() *MockBridge {
	return NewMockBridgeWithLabel("Mock 数据（演示模式）")
}

// NewMockBridgeWithLabel lets main show why the app fell back to mock data,
// for example "Mock 演示模式（无法连接 superiud：...）".
func NewMockBridgeWithLabel(label string) *MockBridge {
	if label == "" {
		label = "Mock 数据（演示模式）"
	}
	m := &MockBridge{
		hub:             NewEventHub(),
		connectionLabel: label,
		messages:        map[string][]ChatMessage{},
		contexts:        map[string]*ContextData{},
		diffs:           map[string]GitStatus{},
		models:          defaultModels(),
		terminalInputs:  map[string][]string{},
		files:           map[string]string{},
		streamCancels:   map[string]chan struct{}{},
		queues:          map[string][]QueueItem{},
		queuePaused:     map[string]bool{},
		queueReceipts:   map[string]map[string]mockQueueReceipt{},
		receiptOverflow: map[string]bool{},
		receiptFloor:    map[string]int64{},
		nextProjectID:   3,
		nextQueueID:     1,
		nextTaskID:      6,
		nextInboxID:     3,
		nextNoteID:      100,
		nextMsgID:       1000,
		rightPanelWidth: 380,
		rightPanelOpen:  true,
	}
	m.seed()
	m.mergeTrain = newMockMergeTrainState()
	return m
}

func defaultModels() []ModelOption {
	return []ModelOption{
		{ID: "claude-opus-4-6", Label: "Claude Opus 4.6", Group: "Claude Code"},
		{ID: "claude-sonnet-4-5", Label: "Claude Sonnet 4.5", Group: "Claude Code"},
		{ID: "claude-haiku-4-5", Label: "Claude Haiku 4.5", Group: "Claude Code"},
		{ID: "gpt-5.3-codex", Label: "GPT-5.3 Codex", Group: "Codex"},
		{ID: "gpt-5.3", Label: "GPT-5.3", Group: "Codex"},
		{ID: "gemini-3-pro", Label: "Gemini 3 Pro", Group: "Antigravity"},
		{ID: "gemini-3-flash", Label: "Gemini 3 Flash", Group: "Antigravity"},
		{ID: "pi-4", Label: "Pi 4", Group: "Pi"},
		{ID: "pi-4-mini", Label: "Pi 4 Mini", Group: "Pi"},
	}
}

func mockTS(base time.Time, minutes int) string {
	return base.Add(time.Duration(minutes) * time.Minute).UTC().Format(time.RFC3339)
}

func textPart(text string) ContentPart {
	return ContentPart{Type: "text", Text: text}
}

func thinkingPart(text string, durationMs int64) ContentPart {
	return ContentPart{Type: "thinking", Text: text, DurationMs: durationMs}
}

func toolPart(t ToolPart) ContentPart {
	return ContentPart{Type: "tool", Tool: &t}
}

func progressPart(batchID, summary string, done, total int, items []ProgressCardItem) ContentPart {
	return ContentPart{
		Type:       "progress_card",
		BatchID:    batchID,
		Summary:    summary,
		DoneCount:  done,
		TotalCount: total,
		Items:      items,
	}
}

func reportPart(threadID, threadTitle, taskID, summary, status string) ContentPart {
	return ContentPart{
		Type:        "report",
		ThreadID:    threadID,
		ThreadTitle: threadTitle,
		TaskID:      taskID,
		Summary:     summary,
		Status:      status,
	}
}

func (m *MockBridge) seed() {
	base := time.Now().UTC().Add(-2 * time.Hour)
	now := time.Now().UTC().Format(time.RFC3339)

	m.projects = []Project{
		{
			ID: "p1", Name: "SuperIU", Path: "/home/dev/superiu", Machine: "dev", Remote: true,
			Color: "#c26d3d", LeadAgent: "claude", LeadModel: "claude-opus-4-6", LeadStatus: "idle",
		},
		{
			ID: "p2", Name: "Magpie", Path: "/home/dev/magpie", Machine: "dev", Remote: true,
			Color: "#b8862f", LeadAgent: "codex", LeadModel: "gpt-5.3-codex", LeadStatus: "idle",
		},
		{
			ID: "p3", Name: "SMA", Path: "/Users/xkf/SMA", Machine: "本机", Remote: false,
			Color: "#4f8a5b", LeadAgent: "pi", LeadModel: "pi-4", LeadStatus: "needs_input",
		},
	}
	m.activeProjectID = "p1"

	m.threads = []WorkerThread{
		{
			ID: "t1", ProjectID: "p1", TaskID: "task1", Batch: "b1",
			Title: "TUI 转 Chat", Agent: "claude", Model: "claude-opus-4-6",
			Status: "working", Gtd: "in_progress",
			Summary: "把 TUI 会话流改造成 Chat 时间线，保留工具卡、进度卡与回报卡。",
			Steps: []StepItem{
				{Text: "实现 Chat 消息流与 messageMerge 合并", Done: true},
				{Text: "接入 Composer 与流式发送/中断", Done: true},
				{Text: "联调 transcript 事件与滚动钉底", Done: false},
				{Text: "跑通发送/中断 e2e 并合入 master", Done: false},
			},
			StepDone: 2, StepTotal: 4,
			LastNote: "正在联调 sendMessage 流式增量",
			Worktree: "/home/dev/.superiu/worktrees/superiu-tui-chat",
			Branch:   "feat/tui-chat", ContextPercent: 42, CostUsd: 1.23,
			UpdatedAt: mockTS(base, 18), Unread: false,
		},
		{
			ID: "t2", ProjectID: "p1", TaskID: "task1", Batch: "b1",
			Title: "侧栏与看板", Agent: "codex", Model: "gpt-5.3-codex",
			Status: "done", Gtd: "done",
			Summary: "左侧项目/线程树与四列需求看板联动，选中态用底色块而非边框。",
			Steps: []StepItem{
				{Text: "项目分组与线程树渲染", Done: true},
				{Text: "看板四列与任务进度条", Done: true},
				{Text: "侧栏与看板联动并合入 master", Done: true},
			},
			StepDone: 3, StepTotal: 3,
			LastNote: "侧栏与看板已合入 master，等待验收。",
			Worktree: "/home/dev/.superiu/worktrees/superiu-sidebar-board",
			Branch:   "feat/sidebar-board", ContextPercent: 71, CostUsd: 0.84,
			UpdatedAt: mockTS(base, 34), Unread: true,
		},
		{
			ID: "t3", ProjectID: "p1", TaskID: "task2", Batch: "b1",
			Title: "RPC 桥接", Agent: "agy", Model: "gemini-3-pro",
			Status: "working", Gtd: "in_progress",
			Summary: "把 types.ts 的 20 个方法映射到真实 superiud RPC。",
			Steps: []StepItem{
				{Text: "梳理 rpc.Request 的 Op 与字段", Done: true},
				{Text: "实现 snapshot/threads/tasks 映射", Done: true},
				{Text: "接入 send/stop/answer 写操作", Done: false},
				{Text: "接入上下文与文件 pin/unpin", Done: false},
				{Text: "加 2.5s 轮询与事件广播", Done: false},
			},
			StepDone: 2, StepTotal: 5,
			LastNote: "正在映射 send/answer 的线程解析逻辑。",
			Worktree: "/home/dev/.superiu/worktrees/superiu-rpc-bridge",
			Branch:   "feat/rpc-bridge", ContextPercent: 55, CostUsd: 2.1,
			UpdatedAt: mockTS(base, 47),
		},
		{
			ID: "t4", ProjectID: "p1", TaskID: "task3", Batch: "b1",
			Title: "Mock 数据与交互", Agent: "pi", Model: "pi-4",
			Status: "done", Gtd: "done",
			Summary: "补齐 3 项目、22 条主对话、8 线程、6 任务与 3 条收件箱。",
			Steps: []StepItem{
				{Text: "构造主对话 20+ 条消息与全部 Part 类型", Done: true},
				{Text: "构造线程/任务/收件箱/上下文/GitStatus", Done: true},
				{Text: "实现内存修改与事件广播", Done: true},
				{Text: "补充 HTTP 与 SSE 测试", Done: true},
			},
			StepDone: 4, StepTotal: 4,
			LastNote: "Mock 数据已覆盖所有 types.ts 结构。",
			Worktree: "/home/dev/.superiu/worktrees/superiu-mock-data",
			Branch:   "feat/mock-data", ContextPercent: 38, CostUsd: 0.52,
			UpdatedAt: mockTS(base, 61),
		},
		{
			ID: "t5", ProjectID: "p1", TaskID: "task4",
			Title: "SSE 事件中心", Agent: "claude", Model: "claude-sonnet-4-5",
			Status: "needs_input", Gtd: "inbox",
			Summary: "EventSource 订阅与断线重连策略待确认。",
			Steps: []StepItem{
				{Text: "实现 EventHub 广播与退订", Done: true},
				{Text: "接入 /api/events SSE 响应", Done: true},
				{Text: "确认断线重连退避策略", Done: false},
			},
			StepDone: 2, StepTotal: 3,
			LastNote: "需要确认 SSE 断线重连策略。",
			Worktree: "/home/dev/.superiu/worktrees/superiu-sse-hub",
			Branch:   "feat/sse-hub", ContextPercent: 29, CostUsd: 0.41,
			UpdatedAt: mockTS(base, 72),
		},
		{
			ID: "t6", ProjectID: "p2", TaskID: "task5",
			Title: "Magpie 检索索引", Agent: "codex", Model: "gpt-5.3-codex",
			Status: "working", Gtd: "in_progress",
			Summary: "重建本地文档索引并验证召回率。",
			Steps: []StepItem{
				{Text: "扫描文档目录", Done: true},
				{Text: "生成嵌入向量", Done: false},
				{Text: "对比召回率基线", Done: false},
			},
			StepDone: 1, StepTotal: 3,
			LastNote: "正在生成嵌入向量（约 42%）。",
			Worktree: "/home/dev/.superiu/worktrees/magpie-index",
			Branch:   "feat/index-rebuild", ContextPercent: 48, CostUsd: 0.67,
			UpdatedAt: mockTS(base, 80),
		},
		{
			ID: "t7", ProjectID: "p2", TaskID: "task5",
			Title: "Magpie UI 主题", Agent: "claude", Model: "claude-opus-4-6",
			Status: "idle", Gtd: "in_progress",
			Summary: "暗色主题变量已整理，等待下一轮指令。",
			Steps: []StepItem{
				{Text: "整理颜色 token", Done: true},
				{Text: "替换硬编码颜色", Done: false},
			},
			StepDone: 1, StepTotal: 2,
			LastNote: "已暂停，等待继续。",
			Worktree: "/home/dev/.superiu/worktrees/magpie-theme",
			Branch:   "feat/dark-theme", ContextPercent: 18, CostUsd: 0.22,
			UpdatedAt: mockTS(base, 91),
		},
		{
			ID: "t8", ProjectID: "p3", TaskID: "task6",
			Title: "SMA 发布检查", Agent: "pi", Model: "pi-4",
			Status: "done", Gtd: "done",
			Summary: "发布清单逐项核对完成，产物校验通过。",
			Steps: []StepItem{
				{Text: "核对版本号与 CHANGELOG", Done: true},
				{Text: "校验安装包签名", Done: true},
				{Text: "确认回滚脚本可用", Done: true},
			},
			StepDone: 3, StepTotal: 3,
			LastNote: "发布检查全部通过。",
			Worktree: "/Users/xkf/.superiu/worktrees/sma-release",
			Branch:   "chore/release-check", ContextPercent: 22, CostUsd: 0.31,
			UpdatedAt: mockTS(base, 103),
		},
	}

	m.tasks = []FeatureTask{
		{
			ID: "task1", ProjectID: "p1", Title: "ADE 工作台：TUI 转 Chat 与侧栏看板",
			Status: "running", Description: "把 TUI 会话流改造成 Chat，并并行完成侧栏与看板，测完直接合 master。",
			ThreadIDs: []string{"t1", "t2"}, StepDone: 5, StepTotal: 7,
			UpdatedAt: mockTS(base, 34),
		},
		{
			ID: "task2", ProjectID: "p1", Title: "真实 superiud RPC 桥",
			Status: "todo", Description: "把全部 ApiBridge 方法映射到 superiud RPC，并对缺失能力做本地兜底。",
			ThreadIDs: []string{"t3"}, StepDone: 2, StepTotal: 5,
			UpdatedAt: mockTS(base, 47),
		},
		{
			ID: "task3", ProjectID: "p1", Title: "Mock 数据与交互",
			Status: "done", Description: "覆盖 types.ts 全部结构的丰富演示数据。",
			ThreadIDs: []string{"t4"}, StepDone: 4, StepTotal: 4,
			UpdatedAt: mockTS(base, 61),
		},
		{
			ID: "task4", ProjectID: "p1", Title: "SSE 推送与事件中心",
			Status: "review", Description: "推送 snapshot/messages/threads/tasks/inbox/context 事件。",
			ThreadIDs: []string{"t5"}, StepDone: 2, StepTotal: 3,
			UpdatedAt: mockTS(base, 72),
		},
		{
			ID: "task5", ProjectID: "p2", Title: "Magpie 索引与主题",
			Status: "running", Description: "检索索引重建与暗色主题整理。",
			ThreadIDs: []string{"t6", "t7"}, StepDone: 2, StepTotal: 5,
			UpdatedAt: mockTS(base, 91),
		},
		{
			ID: "task6", ProjectID: "p3", Title: "SMA 发布检查",
			Status: "done", Description: "发布前清单核对与产物校验。",
			ThreadIDs: []string{"t8"}, StepDone: 3, StepTotal: 3,
			UpdatedAt: mockTS(base, 103),
		},
	}

	m.inbox = []InboxItem{
		{
			ID: "inbox-1", ProjectID: "p1", ThreadID: "t5", ThreadTitle: "SSE 事件中心",
			Kind: "question", Title: "SSE 断线重连要怎么做？",
			Detail:    "EventSource 断开后，前端需要确定重连退避策略。",
			Options:   []string{"指数退避自动重连（推荐）", "固定 2 秒重连", "不自动重连"},
			CreatedAt: mockTS(base, 70),
		},
		{
			ID: "inbox-2", ProjectID: "p1", ThreadID: "t3", ThreadTitle: "RPC 桥接",
			Kind: "approval", Title: "允许 RPCBridge 读取 git 状态？",
			Detail:    "getProjectDiff 会在本地对项目根目录运行 git status / git diff。",
			Options:   []string{"允许", "仅使用 Mock 数据"},
			CreatedAt: mockTS(base, 45),
		},
		{
			ID: "inbox-3", ProjectID: "p2", ThreadID: "t6", ThreadTitle: "Magpie 检索索引",
			Kind: "review", Title: "Magpie 检索索引方案待验收",
			Detail:    "索引重建已完成第一版，请确认是否继续做召回率对比。",
			Options:   []string{"通过", "退回修改"},
			CreatedAt: mockTS(base, 79),
		},
	}

	m.seedMainMessages(base)
	m.seedWorkerMessages(base)

	// Context data for the three projects. SuperIU has the richest context.
	m.contexts["p1"] = &ContextData{
		ProjectID: "p1",
		Instructions: "# SuperIU 项目指令\n\n" +
			"- 功能开发在独立 worktree/分支进行，测完合入 `master`。\n" +
			"- 特性分支严禁私自 bump 版本或打 tag。\n" +
			"- 发版只在 `master` 上操作，版本号唯一位置 `packages/desktop/package.json`。\n" +
			"- `CHANGELOG.md` 必须中英双语。\n",
		Notes: []MemoryNote{
			{ID: "n1", Text: "WebUI 桥接方法名严格对齐 web/src/api/types.ts 的 ApiBridge，不要改 types.ts。", Source: "user", Pinned: true, Rev: 3, CreatedAt: mockTS(base, 5), UpdatedAt: mockTS(base, 10)},
			{ID: "n2", Text: "前端静态资源编译到 internal/webui/dist/ 并 go:embed all:dist。", Source: "Claude Code", Pinned: false, Rev: 2, CreatedAt: mockTS(base, 12), UpdatedAt: mockTS(base, 20)},
			{ID: "n3", Text: "HTTP 路由为 POST /api/<camelCaseMethod>，SSE 在 GET /api/events。", Source: "Codex", Pinned: true, Rev: 1, CreatedAt: mockTS(base, 25), UpdatedAt: mockTS(base, 25)},
			{ID: "n4", Text: "无头截图可用 --serve 127.0.0.1:4189 启动纯 HTTP 服务。", Source: "SuperIU", Pinned: false, Rev: 1, CreatedAt: mockTS(base, 40), UpdatedAt: mockTS(base, 40)},
		},
		Files: []ContextFile{
			{Path: "web/src/api/types.ts", Pinned: true, AddedBy: "user", Size: 6280, Preview: "// Shared frontend-backend contract for SuperIU WebUI (Alma-style UI on Mygo WebUI).\nexport interface ApiBridge {\n  getBootstrap(): Promise<BootstrapData>;\n  ...\n}"},
			{Path: "internal/webui/bridge.go", Pinned: true, AddedBy: "Claude Code", Size: 12480, Preview: "type Bridge interface {\n  GetBootstrap(ctx context.Context) (BootstrapData, error)\n  ...\n}"},
			{Path: "AGENTS.md", Pinned: false, AddedBy: "user", Size: 981, Preview: "# 开发与发版规范\n\n- 特性开发：在独立 worktree/分支开发，测完合入 master。\n- 发版只在 Master：用户明确要求发版时，在最新 master 上操作。"},
		},
	}
	m.contexts["p2"] = &ContextData{
		ProjectID:    "p2",
		Instructions: "Magpie 是本地知识检索与整理项目。\n保持索引可增量重建。",
		Notes: []MemoryNote{
			{ID: "n21", Text: "索引文件位于 .magpie/index，不要提交二进制索引。", Source: "user", Rev: 1, CreatedAt: mockTS(base, 30), UpdatedAt: mockTS(base, 30)},
			{ID: "n22", Text: "主题 token 统一放在 web/src/theme.css。", Source: "Claude Code", Rev: 1, CreatedAt: mockTS(base, 50), UpdatedAt: mockTS(base, 50)},
		},
		Files: []ContextFile{
			{Path: "README.md", Pinned: true, AddedBy: "user", Size: 2140, Preview: "# Magpie\n\n本地检索与知识整理。"},
		},
	}
	m.contexts["p3"] = &ContextData{
		ProjectID:    "p3",
		Instructions: "SMA 发布流程按清单执行，任何一步失败都先回滚。",
		Notes: []MemoryNote{
			{ID: "n31", Text: "发布前必须确认 CHANGELOG 中英双语完整。", Source: "user", Pinned: true, Rev: 1, CreatedAt: mockTS(base, 60), UpdatedAt: mockTS(base, 60)},
		},
		Files: []ContextFile{
			{Path: "packaging/Info.plist", Pinned: false, AddedBy: "user", Size: 1520, Preview: "<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<plist version=\"1.0\">..."},
		},
	}

	m.diffs["p1"] = GitStatus{
		Branch: "feat/webui-shell", Ahead: 2, Behind: 1,
		Files: []DiffFile{
			{
				Path: "internal/webui/bridge.go", Status: "A", Additions: 86, Deletions: 0,
				Diff: "--- /dev/null\n+++ b/internal/webui/bridge.go\n@@ -0,0 +1,86 @@\n+package webui\n+\n+type Bridge interface {\n+\tGetBootstrap(ctx context.Context) (BootstrapData, error)\n+\t...\n+}\n",
			},
			{
				Path: "internal/webui/mock.go", Status: "M", Additions: 24, Deletions: 3,
				Diff: "--- a/internal/webui/mock.go\n+++ b/internal/webui/mock.go\n@@ -120,7 +120,28 @@ func (m *MockBridge) seed() {\n \tm.threads = []WorkerThread{\n-\t\t{ID: \"t1\", Title: \"WebUI\"},\n+\t\t{ID: \"t1\", ProjectID: \"p1\", TaskID: \"task1\", Batch: \"b1\",\n+\t\t\tTitle: \"TUI 转 Chat\", Agent: \"claude\"},\n \t}\n }\n",
			},
			{
				Path: "web/src/App.tsx", Status: "M", Additions: 24, Deletions: 18,
				Diff: "--- a/web/src/App.tsx\n+++ b/web/src/App.tsx\n@@ -1,6 +1,8 @@\n export function App() {\n-  const [view, setView] = useState<MainView>('chat');\n+  const [view, setView] = useState<MainView>('chat');\n+  // topbar is now icon-only; the thread title lives in ThreadTabs\n   return <div className=\"siu-app siu-app--int2\">...</div>;\n }\n",
			},
		},
	}
	m.diffs["p2"] = GitStatus{
		Branch: "feat/index-rebuild", Ahead: 0, Behind: 0,
		Files: []DiffFile{
			{
				Path: "src/index/rebuild.ts", Status: "M", Additions: 18, Deletions: 4,
				Diff: "--- a/src/index/rebuild.ts\n+++ b/src/index/rebuild.ts\n@@ -1,4 +1,18 @@\n-export async function rebuild() { return []; }\n+export async function rebuild() {\n+  const files = await scanDocs();\n+  return buildIndex(files);\n+}\n",
			},
		},
	}
	m.diffs["p3"] = GitStatus{Branch: "chore/release-check", Files: []DiffFile{}}

	_ = now
}

func (m *MockBridge) seedMainMessages(base time.Time) {
	items1 := []ProgressCardItem{
		{ThreadID: "t1", Title: "TUI 转 Chat", Agent: "claude", Status: "working", StepDone: 2, StepTotal: 4, CurrentLine: "正在联调 sendMessage 流式增量"},
		{ThreadID: "t2", Title: "侧栏与看板", Agent: "codex", Status: "done", StepDone: 3, StepTotal: 3, CurrentLine: "已合入 master，等待验收"},
		{ThreadID: "t3", Title: "RPC 桥接", Agent: "agy", Status: "working", StepDone: 2, StepTotal: 5, CurrentLine: "映射 send/answer 写操作"},
		{ThreadID: "t4", Title: "Mock 数据与交互", Agent: "pi", Status: "done", StepDone: 4, StepTotal: 4, CurrentLine: "Mock 数据已覆盖全部结构"},
	}
	items2 := []ProgressCardItem{
		{ThreadID: "t5", Title: "SSE 事件中心", Agent: "claude", Status: "needs_input", StepDone: 2, StepTotal: 3, CurrentLine: "等待确认断线重连策略"},
		{ThreadID: "t3", Title: "RPC 桥接", Agent: "agy", Status: "working", StepDone: 2, StepTotal: 5, CurrentLine: "继续映射写操作"},
	}

	msgs := []ChatMessage{
		{
			ID: "m1", Role: "user", AuthorLabel: "你", CreatedAt: mockTS(base, 0),
			Parts: []ContentPart{textPart("把 TUI 转 Chat 做了，顺便并行搞侧栏和看板，做好直接合 master。")},
		},
		{
			ID: "m2", Role: "assistant", AuthorLabel: "SuperIU", Agent: "claude", Model: "claude-opus-4-6",
			CreatedAt: mockTS(base, 1), CostUsd: 0.02,
			Usage: &MessageUsage{Input: 1840, Output: 620, CacheRead: 1200, CacheWrite: 300},
			Parts: []ContentPart{
				thinkingPart("拆三路并行：TUI 转 Chat 是主线，侧栏/看板和 RPC 桥接各自开 worktree，避免互相踩文件。", 3200),
				textPart("# 拆成三路并行\n\n- **TUI 转 Chat**（claude）：把会话流改造成 Chat 时间线，保留工具卡、进度卡和回报卡。\n- **侧栏与看板**（codex）：项目分组、线程树、四列看板联动。\n- **RPC 桥接**（agy）：继续把 `ApiBridge` 剩余方法映射到 superiud。\n\n| 线程 | 负责人 | 分支 | 目标 |\n| --- | --- | --- | --- |\n| TUI 转 Chat | claude | `feat/tui-chat` | Chat 消息流与流式发送 |\n| 侧栏与看板 | codex | `feat/sidebar-board` | 侧栏 + 看板 |\n| RPC 桥接 | agy | `feat/rpc-bridge` | 20 个 ApiBridge 方法 |\n\n三路各自开 worktree，测完直接合 `master`。\n\n```bash\ngit worktree add /tmp/wt-tui-chat -b feat/tui-chat origin/master\ngit worktree add /tmp/wt-sidebar-board -b feat/sidebar-board origin/master\n```"),
			},
		},
		{
			ID: "m3", Role: "assistant", AuthorLabel: "SuperIU", Agent: "claude", Model: "claude-opus-4-6",
			CreatedAt: mockTS(base, 2),
			Parts: []ContentPart{
				toolPart(ToolPart{
					ID: "tool-1", Name: "Bash", Summary: "go test -count=1 ./internal/webui",
					ArgsPreview: `{"command":"go test -count=1 ./internal/webui"}`,
					Input:       map[string]any{"command": "go test -count=1 ./internal/webui"},
					Result:      "ok  github.com/Kayphoon/SuperIU/internal/webui  0.842s",
					Status:      "done", DurationMs: 1240,
				}),
			},
		},
		{
			ID: "m4", Role: "assistant", AuthorLabel: "SuperIU", Agent: "claude", Model: "claude-opus-4-6",
			CreatedAt: mockTS(base, 3),
			Parts: []ContentPart{
				toolPart(ToolPart{
					ID: "tool-2", Name: "Read", Summary: "web/src/components/chat/ChatView.tsx",
					ArgsPreview: `{"file_path":"web/src/components/chat/ChatView.tsx"}`,
					Input:       map[string]any{"file_path": "web/src/components/chat/ChatView.tsx"},
					Result:      "export function ChatView({ projectId, threadId, ... }: ChatViewProps) { ... }",
					Status:      "done", DurationMs: 86, FilePath: "web/src/components/chat/ChatView.tsx",
				}),
			},
		},
		{
			ID: "m5", Role: "assistant", AuthorLabel: "SuperIU", Agent: "claude", Model: "claude-opus-4-6",
			CreatedAt: mockTS(base, 4),
			Parts: []ContentPart{
				toolPart(ToolPart{
					ID: "tool-3", Name: "Edit", Summary: "精简 web/src/App.tsx 顶栏与右侧动作",
					ArgsPreview: `{"file_path":"web/src/App.tsx"}`,
					Input:       map[string]any{"file_path": "web/src/App.tsx"},
					Result:      "Updated App.tsx",
					Status:      "done", DurationMs: 142, FilePath: "web/src/App.tsx",
					Additions: 24, Deletions: 18,
				}),
			},
		},
		{
			ID: "m6", Role: "assistant", AuthorLabel: "SuperIU", Agent: "claude", Model: "claude-opus-4-6",
			CreatedAt: mockTS(base, 5),
			Parts:     []ContentPart{progressPart("b1", "4 threads", 2, 4, items1)},
		},
		{
			ID: "m7", Role: "assistant", AuthorLabel: "SuperIU", Agent: "claude", Model: "claude-opus-4-6",
			CreatedAt: mockTS(base, 6),
			Parts: []ContentPart{
				toolPart(ToolPart{
					ID: "tool-4", Name: "Bash", Summary: "go vet ./internal/webui ./cmd/webui",
					ArgsPreview: `{"command":"go vet ./internal/webui ./cmd/webui"}`,
					Input:       map[string]any{"command": "go vet ./internal/webui ./cmd/webui"},
					Status:      "running",
				}),
			},
		},
		{
			ID: "m8", Role: "assistant", AuthorLabel: "SuperIU", Agent: "claude", Model: "claude-opus-4-6",
			CreatedAt: mockTS(base, 7),
			Parts: []ContentPart{
				reportPart("t2", "侧栏与看板", "task1", "侧栏与看板已完成：项目分组、线程树、四列看板联动，已合入 master。", "done"),
			},
		},
		{
			ID: "m9", Role: "user", AuthorLabel: "你", CreatedAt: mockTS(base, 8),
			Parts: []ContentPart{textPart("侧栏选中态别用边框，改成淡底色块；右侧任务卡也去掉外框，进度条细一点。")},
		},
		{
			ID: "m10", Role: "assistant", AuthorLabel: "SuperIU", Agent: "claude", Model: "claude-opus-4-6",
			CreatedAt: mockTS(base, 9),
			Parts:     []ContentPart{textPart("## 视觉统一\n\n| 区域 | 旧样式 | 新样式 |\n| --- | --- | --- |\n| 左栏 | 1px 边框 + 方框搜索 | 底色块分层，搜索无边框 |\n| 标签栏 | 方盒 + 紫色下划线 | 无边框淡底色激活态 |\n| 右侧任务卡 | 灰描边 + 黑粗进度条 | 无边框卡片 + 状态色细条 |\n| 消息正文 | 行内代码描边、表格竖线 | 通透底色块、仅横线 |\n\nWebUI 亮/暗两套都跟着 token 走，截图验收在 18889 上做。")},
		},
		{
			ID: "m11", Role: "assistant", AuthorLabel: "SuperIU", Agent: "claude", Model: "claude-opus-4-6",
			CreatedAt: mockTS(base, 10),
			Parts:     []ContentPart{thinkingPart("检查 shell-override.css 的覆盖顺序，确认 main.tsx 最后引入它，避免被组件 CSS 反向覆盖。", 1800)},
		},
		{
			ID: "m12", Role: "assistant", AuthorLabel: "SuperIU", Agent: "claude", Model: "claude-opus-4-6",
			CreatedAt: mockTS(base, 11),
			Parts: []ContentPart{
				toolPart(ToolPart{
					ID: "tool-5", Name: "Bash", Summary: "cd web && npx tsc --noEmit",
					ArgsPreview: `{"command":"cd web && npx tsc --noEmit"}`,
					Input:       map[string]any{"command": "cd web && npx tsc --noEmit"},
					Result:      "src/App.tsx(253,18): error TS2339: Property 'hideHeader' does not exist on type 'IntrinsicAttributes & ChatViewProps'.",
					Status:      "error", DurationMs: 5120,
				}),
			},
		},
		{
			ID: "m13", Role: "assistant", AuthorLabel: "SuperIU", Agent: "claude", Model: "claude-opus-4-6",
			CreatedAt: mockTS(base, 12),
			Parts:     []ContentPart{textPart("类型报错是因为给 `ChatView` 传了未声明的 `hideHeader`，改为在 `shell-override.css` 里隐藏内嵌头部即可：\n\n1. `cd web && npx tsc --noEmit` 通过。\n2. `node web/build.mjs` 生成 `internal/webui/dist/`。\n3. `--mock --serve 127.0.0.1:4189` 起服务，Playwright 截图核对亮/暗主题。")},
		},
		{
			ID: "m14", Role: "user", AuthorLabel: "你", CreatedAt: mockTS(base, 13),
			Parts: []ContentPart{textPart("检查一下 SSE 推送：remember 之后应该能收到 context 事件。")},
		},
		{
			ID: "m15", Role: "assistant", AuthorLabel: "SuperIU", Agent: "claude", Model: "claude-opus-4-6",
			CreatedAt: mockTS(base, 14),
			Parts: []ContentPart{
				toolPart(ToolPart{
					ID: "tool-6", Name: "Edit", Summary: "更新 internal/webui/mock.go 事件广播",
					ArgsPreview: `{"file_path":"internal/webui/mock.go"}`,
					Input:       map[string]any{"file_path": "internal/webui/mock.go"},
					Result:      "Updated mock.go",
					Status:      "done", DurationMs: 118, FilePath: "internal/webui/mock.go",
					Additions: 12, Deletions: 2,
				}),
			},
		},
		{
			ID: "m16", Role: "assistant", AuthorLabel: "SuperIU", Agent: "claude", Model: "claude-opus-4-6",
			CreatedAt: mockTS(base, 15),
			Parts:     []ContentPart{textPart("SSE 处理器如下：\n\n```go\nfunc (s *HTTPServer) handleEvents(w http.ResponseWriter, r *http.Request) {\n\tflusher := w.(http.Flusher)\n\tw.Header().Set(\"Content-Type\", \"text/event-stream\")\n\tw.WriteHeader(http.StatusOK)\n\tfmt.Fprint(w, \"retry: 2000\\n\\n\")\n\tflusher.Flush()\n\t// ...\n}\n```\n\n`remember` 修改内存后会 `Publish(PushEvent{Type: \"context\", ProjectID: ...})`。")},
		},
		{
			ID: "m17", Role: "assistant", AuthorLabel: "SuperIU", Agent: "claude", Model: "claude-opus-4-6",
			CreatedAt: mockTS(base, 16),
			Parts:     []ContentPart{progressPart("b2", "2 threads", 1, 2, items2)},
		},
		{
			ID: "m18", Role: "assistant", AuthorLabel: "SuperIU", Agent: "claude", Model: "claude-opus-4-6",
			CreatedAt: mockTS(base, 17),
			Parts: []ContentPart{
				reportPart("t5", "SSE 事件中心", "task4", "需要确认：SSE 断线后使用指数退避、固定 2 秒还是不自动重连？", "needs_you"),
			},
		},
		{
			ID: "m19", Role: "user", AuthorLabel: "你", CreatedAt: mockTS(base, 18),
			Parts: []ContentPart{textPart("先按指数退避做，默认 2 秒重试、上限 30 秒。")},
		},
		{
			ID: "m20", Role: "assistant", AuthorLabel: "SuperIU", Agent: "claude", Model: "claude-opus-4-6",
			CreatedAt: mockTS(base, 19),
			Parts:     []ContentPart{textPart("## 已记录\n\n### 断线重连\n- 初始重试间隔 **2 秒**。\n- 每次失败翻倍，上限 **30 秒**。\n- 收到消息后重置间隔。\n\n### 待办\n- [x] 在 `web/src/main.tsx` 共享单一 EventSource，避免连接池耗尽。\n- [ ] 把重连状态暴露到顶部连接指示灯。")},
		},
		{
			ID: "m21", Role: "assistant", AuthorLabel: "SuperIU", Agent: "claude", Model: "claude-opus-4-6",
			CreatedAt: mockTS(base, 20),
			Parts: []ContentPart{
				toolPart(ToolPart{
					ID: "tool-7", Name: "Read", Summary: "web/src/styles/shell-override.css",
					ArgsPreview: `{"file_path":"web/src/styles/shell-override.css"}`,
					Input:       map[string]any{"file_path": "web/src/styles/shell-override.css"},
					Result:      ":root { --siu-surface-sidebar: #f5f5f7; --siu-surface-main: #ffffff; }",
					Status:      "done", DurationMs: 64, FilePath: "web/src/styles/shell-override.css",
				}),
			},
		},
		{
			ID: "m22", Role: "assistant", AuthorLabel: "SuperIU", Agent: "claude", Model: "claude-opus-4-6",
			CreatedAt: mockTS(base, 21),
			Parts:     []ContentPart{textPart("三路并行已收口，汇总如下：\n\n| 检查项 | 结果 |\n| --- | --- |\n| `npx tsc --noEmit` | 通过 |\n| `node web/build.mjs` | 通过 |\n| `go build ./cmd/... ./internal/...` | 通过 |\n| `go test -count=1 ./internal/webui` | 通过 |\n| 亮/暗主题截图 | 已核对 |\n\n- **TUI 转 Chat**：会话流、Composer、流式发送已联调。\n- **侧栏与看板**：无边框标签 + 底色块分层已合入 `master`。\n- **待你拍板**：SSE 断线重连策略（已按指数退避记录）。")},
		},
	}
	m.messages["p1"] = msgs
}

func (m *MockBridge) seedWorkerMessages(base time.Time) {
	for i, t := range m.threads {
		key := t.ProjectID + "/" + t.ID
		agentModel := t.Model
		if agentModel == "" {
			agentModel = "default"
		}
		m.messages[key] = []ChatMessage{
			{
				ID: fmt.Sprintf("%s-u", t.ID), Role: "user", AuthorLabel: "你", CreatedAt: mockTS(base, 100+i),
				Parts: []ContentPart{textPart(fmt.Sprintf("请处理任务：%s", t.Title))},
			},
			{
				ID: fmt.Sprintf("%s-a", t.ID), Role: "assistant", AuthorLabel: t.Agent, Agent: t.Agent, Model: agentModel,
				CreatedAt: mockTS(base, 101+i), CostUsd: 0.05,
				Parts: []ContentPart{
					thinkingPart(fmt.Sprintf("分析任务「%s」的步骤与验证方式。", t.Title), 900),
					textPart(fmt.Sprintf("### %s\n\n%s\n\n- 状态：`%s`\n- 分支：`%s`\n- 进度：%d/%d", t.Title, t.Summary, t.Status, t.Branch, t.StepDone, t.StepTotal)),
				},
			},
		}
	}
}

// overlayProgressCardsLocked refreshes progress_card rows from the current
// in-memory thread state so SSE threads updates are reflected immediately.
func (m *MockBridge) overlayProgressCardsLocked(msgs []ChatMessage) {
	if len(msgs) == 0 {
		return
	}
	byID := make(map[string]*WorkerThread, len(m.threads))
	for i := range m.threads {
		byID[m.threads[i].ID] = &m.threads[i]
	}
	for mi := range msgs {
		for pi := range msgs[mi].Parts {
			part := &msgs[mi].Parts[pi]
			if part.Type != "progress_card" {
				continue
			}
			done := 0
			for ii := range part.Items {
				item := &part.Items[ii]
				t := byID[item.ThreadID]
				if t == nil {
					if item.Status == "done" {
						done++
					}
					continue
				}
				item.Title = t.Title
				item.Agent = t.Agent
				item.Status = t.Status
				item.StepDone = t.StepDone
				item.StepTotal = t.StepTotal
				if t.LastNote != "" {
					item.CurrentLine = t.LastNote
				}
				if item.Status == "done" {
					done++
				}
			}
			part.DoneCount = done
			part.TotalCount = len(part.Items)
		}
	}
}

func (m *MockBridge) OnEvent(handler func(PushEvent)) (func(), error) {
	return subscribeHelper(m.hub, handler)
}

func (m *MockBridge) GetBootstrap(ctx context.Context) (BootstrapData, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	projects := cloneProjects(m.projects)
	for i := range projects {
		projects[i].Queue = cloneQueueItems(m.queues[projects[i].ID])
		projects[i].QueuePaused = m.queuePaused[projects[i].ID]
		projects[i].NativeSteer = harness.NativeSteer(strings.ToLower(projects[i].LeadAgent))
	}
	threads := cloneThreads(m.threads)
	for i := range threads {
		key := threads[i].ProjectID + "/" + threads[i].ID
		threads[i].Queue = cloneQueueItems(m.queues[key])
		threads[i].QueuePaused = m.queuePaused[key]
		threads[i].NativeSteer = harness.NativeSteer(strings.ToLower(threads[i].Agent))
	}
	return BootstrapData{
		Projects:        projects,
		ActiveProjectID: m.activeProjectID,
		Threads:         threads,
		Tasks:           cloneTasks(m.tasks),
		Inbox:           cloneInbox(m.inbox),
		Models:          append([]ModelOption(nil), m.models...),
		Connection: Connection{
			Ok:         true,
			Label:      m.connectionLabel,
			ServerName: "mock",
		},
	}, nil
}

func (m *MockBridge) GetMessages(ctx context.Context, p GetMessagesParams) (GetMessagesResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := p.ProjectID
	title := ""
	if p.ThreadID != "" {
		key = p.ProjectID + "/" + p.ThreadID
		for _, t := range m.threads {
			if t.ID == p.ThreadID {
				title = t.Title
				break
			}
		}
	} else {
		for _, pr := range m.projects {
			if pr.ID == p.ProjectID {
				title = pr.Name + " · 主对话"
				break
			}
		}
	}
	msgs := cloneMessages(m.messages[key])
	m.overlayProgressCardsLocked(msgs)
	hasMore := false
	if p.Before != "" {
		if idx := indexMessageID(msgs, p.Before); idx >= 0 {
			msgs = msgs[:idx]
		} else if n, err := strconv.Atoi(p.Before); err == nil && n >= 0 && n <= len(msgs) {
			msgs = msgs[:n]
		}
	}
	if p.Limit > 0 && len(msgs) > p.Limit {
		msgs = msgs[len(msgs)-p.Limit:]
		hasMore = true
	}
	if msgs == nil {
		msgs = []ChatMessage{}
	}
	return GetMessagesResult{Messages: msgs, HasMore: hasMore, Title: title}, nil
}

func (m *MockBridge) GetWorkerDetail(ctx context.Context, p WorkerDetailParams) (WorkerDetail, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, t := range m.threads {
		if t.ID == p.ThreadID {
			thread := cloneThread(t)
			msgs := cloneMessages(m.messages[t.ProjectID+"/"+t.ID])
			if msgs == nil {
				msgs = []ChatMessage{}
			}
			var git *GitStatus
			if gs, ok := m.diffs[t.ProjectID]; ok {
				g := cloneGitStatus(gs)
				git = &g
			}
			todos := cloneSteps(t.Steps)
			return WorkerDetail{Thread: thread, Messages: msgs, Git: git, Todos: todos}, nil
		}
	}
	return WorkerDetail{}, fmt.Errorf("unknown thread: %s", p.ThreadID)
}

func (m *MockBridge) GetTaskDetail(ctx context.Context, p TaskDetailParams) (TaskDetailResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, task := range m.tasks {
		if task.ID == p.TaskID {
			out := TaskDetailResult{
				Task:    cloneTask(task),
				Threads: []WorkerThread{},
				Diff:    []DiffFile{},
			}
			want := map[string]bool{}
			for _, id := range task.ThreadIDs {
				want[id] = true
			}
			for _, t := range m.threads {
				if want[t.ID] || t.TaskID == task.ID {
					out.Threads = append(out.Threads, cloneThread(t))
				}
			}
			if gs, ok := m.diffs[task.ProjectID]; ok {
				out.Diff = cloneDiffFiles(gs.Files)
			}
			return out, nil
		}
	}
	return TaskDetailResult{}, fmt.Errorf("unknown task: %s", p.TaskID)
}

func (m *MockBridge) GetContext(ctx context.Context, p ProjectParams) (ContextData, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	cd, ok := m.contexts[p.ProjectID]
	if !ok || cd == nil {
		return ContextData{ProjectID: p.ProjectID, Notes: []MemoryNote{}, Files: []ContextFile{}}, nil
	}
	return cloneContext(*cd), nil
}

func (m *MockBridge) GetProjectDiff(ctx context.Context, p ProjectParams) (GitStatus, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	gs, ok := m.diffs[p.ProjectID]
	if !ok {
		return GitStatus{Files: []DiffFile{}}, nil
	}
	return cloneGitStatus(gs), nil
}

func (m *MockBridge) SendMessage(ctx context.Context, p SendMessageParams) (SendMessageResult, error) {
	m.mu.Lock()
	key := p.ProjectID
	if p.ThreadID != "" {
		key = p.ProjectID + "/" + p.ThreadID
	}
	// A new message to the same conversation cancels any in-flight mock reply
	// first so only one assistant message streams at a time.
	prior := m.stopStreamLocked(key)
	turn := m.prepareTurnLocked(key, p.ProjectID, p.ThreadID, p.Text, p.Agent, p.Model, prior)
	m.mu.Unlock()
	m.publishTurn(turn)
	go m.streamReply(turn.key, turn.projectID, turn.threadID, turn.replyID, turn.chunks, turn.cancel)
	// SendMessageResult.Message is the user's just-sent message per the
	// ApiBridge contract; the assistant reply is delivered via the messages
	// event and the in-memory transcript.
	return SendMessageResult{Ok: true, Message: turn.userCopy}, nil
}

type mockTurn struct {
	key, projectID, threadID string
	userCopy                 *ChatMessage
	initial                  []ChatMessage
	replyID                  string
	chunks                   []string
	cancel                   chan struct{}
}

// prepareTurnLocked appends one user message and its streaming assistant
// placeholder. Caller must hold m.mu and must not already have a live stream
// for key.
func (m *MockBridge) prepareTurnLocked(key, projectID, threadID, text, agentOverride, modelOverride string, prior []ChatMessage) *mockTurn {
	now := time.Now().UTC()
	m.nextMsgID++
	userMsg := ChatMessage{
		ID: fmt.Sprintf("msg-%d-u", m.nextMsgID), Role: "user", AuthorLabel: "你",
		CreatedAt: now.Format(time.RFC3339),
		Parts:     []ContentPart{textPart(text)},
	}
	m.nextMsgID++
	agent := "claude"
	model := modelOverride
	author := "SuperIU"
	projectName := ""
	for i := range m.projects {
		if m.projects[i].ID == projectID {
			projectName = m.projects[i].Name
			if m.projects[i].LeadAgent != "" {
				agent = m.projects[i].LeadAgent
			}
			if model == "" {
				model = m.projects[i].LeadModel
			}
			if threadID == "" {
				m.projects[i].LeadStatus = "working"
			}
			break
		}
	}
	if threadID != "" {
		for i := range m.threads {
			if m.threads[i].ID == threadID {
				agent = m.threads[i].Agent
				author = m.threads[i].Agent
				if model == "" {
					model = m.threads[i].Model
				}
				m.threads[i].UpdatedAt = now.Format(time.RFC3339)
				m.threads[i].LastNote = text
				m.threads[i].Status = "working"
				m.threads[i].Gtd = "in_progress"
				break
			}
		}
	}
	// Explicit request agent/model override the project/thread defaults so the
	// WebUI can switch engines per message. An explicit agent without a model
	// means "use that agent's default model".
	if a := strings.TrimSpace(agentOverride); a != "" {
		agent = a
		if strings.TrimSpace(modelOverride) == "" {
			model = ""
		}
	}
	if mv := strings.TrimSpace(modelOverride); mv != "" {
		model = mv
	}
	if model == "" && agent != "pi" {
		model = "claude-opus-4-6"
	}
	replyText := fmt.Sprintf("已收到你的消息（%s）。\n\n> %s\n\n当前为 Mock 模式，已把消息追加到内存会话；接入真实 superiud 后会由对应 Agent 处理。", projectName, text)
	if agentOverride != "" || modelOverride != "" {
		replyText = fmt.Sprintf("已收到你的消息（%s，Agent: %s，Model: %s）。\n\n> %s\n\n当前为 Mock 模式，已把消息追加到内存会话；接入真实 superiud 后会由对应 Agent 处理。", projectName, agent, modelLabelOrDefault(model), text)
	}
	if threadID != "" {
		replyText = fmt.Sprintf("已收到线程 `%s` 的新消息。\n\n> %s\n\nMock 模式已记录并更新线程状态。", threadID, text)
	}
	m.nextMsgID++
	reply := ChatMessage{
		ID: fmt.Sprintf("msg-%d-a", m.nextMsgID), Role: "assistant", AuthorLabel: author,
		Agent: agent, Model: model, CreatedAt: now.Add(time.Second).Format(time.RFC3339),
		CostUsd: 0.001, Usage: &MessageUsage{Input: 120, Output: 64},
		Streaming: true,
		Parts:     []ContentPart{textPart("")},
	}
	m.messages[key] = append(m.messages[key], userMsg, reply)
	cancel := make(chan struct{})
	m.streamCancels[key] = cancel
	m.setWorkingLocked(projectID, threadID, true)
	userCopy := cloneMessage(userMsg)
	initial := cloneMessages(append(append([]ChatMessage(nil), prior...), userMsg, reply))
	return &mockTurn{
		key: key, projectID: projectID, threadID: threadID,
		userCopy: &userCopy, initial: initial, replyID: reply.ID,
		chunks: splitRunes(replyText, mockStreamChunks), cancel: cancel,
	}
}

func (m *MockBridge) publishTurn(turn *mockTurn) {
	if turn == nil {
		return
	}
	m.hub.Publish(PushEvent{
		Type: "messages", ProjectID: turn.projectID, ThreadID: turn.threadID,
		Messages: turn.initial, Streaming: true,
	})
	m.hub.Publish(PushEvent{Type: "threads"})
	m.hub.Publish(PushEvent{Type: "snapshot"})
}

func cloneQueueItems(in []QueueItem) []QueueItem {
	if len(in) == 0 {
		return nil
	}
	out := make([]QueueItem, len(in))
	copy(out, in)
	return out
}

func splitQueueKey(key string) (projectID, threadID string) {
	if i := strings.Index(key, "/"); i >= 0 {
		return key[:i], key[i+1:]
	}
	return key, ""
}

func (m *MockBridge) mockThreadStatusLocked(projectID, threadID string) (string, bool) {
	if threadID == "" {
		for i := range m.projects {
			if m.projects[i].ID == projectID {
				status := m.projects[i].LeadStatus
				if status == "" {
					status = "idle"
				}
				return status, true
			}
		}
		return "", false
	}
	for i := range m.threads {
		if m.threads[i].ID == threadID && m.threads[i].ProjectID == projectID {
			return m.threads[i].Status, true
		}
	}
	return "", false
}

func wqMockTimestamp(id string) (int64, bool) {
	if !strings.HasPrefix(id, "wq-") {
		return 0, false
	}
	rest := id[3:]
	i := strings.IndexByte(rest, '-')
	if i <= 0 {
		return 0, false
	}
	ms, err := strconv.ParseInt(rest[:i], 36, 64)
	return ms, err == nil && ms > 0
}

func (m *MockBridge) addQueueReceiptLocked(key, id, state string) {
	if id == "" {
		return
	}
	if m.queueReceipts[key] == nil {
		m.queueReceipts[key] = map[string]mockQueueReceipt{}
	}
	now := time.Now().UnixMilli()
	m.queueReceipts[key][id] = mockQueueReceipt{ID: id, State: state, At: now}
	if len(m.queueReceipts[key]) <= 256 {
		return
	}
	var oldest string
	var oldestAt int64
	for rid, r := range m.queueReceipts[key] {
		if oldest == "" || r.At < oldestAt {
			oldest, oldestAt = rid, r.At
		}
	}
	if at, ok := m.queueReceipts[key][oldest]; ok && at.At > m.receiptFloor[key] {
		m.receiptFloor[key] = at.At
	} else if m.receiptFloor[key] == 0 {
		m.receiptFloor[key] = oldestAt
	}
	delete(m.queueReceipts[key], oldest)
	m.receiptOverflow[key] = true
}

func (m *MockBridge) findQueueOwnerLocked(id string) (key string, idx int, receipt *mockQueueReceipt) {
	idx = -1
	for qk, items := range m.queues {
		for i := range items {
			if items[i].ID == id {
				return qk, i, nil
			}
		}
	}
	for qk, receipts := range m.queueReceipts {
		if r, ok := receipts[id]; ok {
			cp := r
			return qk, -1, &cp
		}
	}
	return "", -1, nil
}

func (m *MockBridge) mockTargetAgentLocked(projectID, threadID string) string {
	if threadID != "" {
		for i := range m.threads {
			if m.threads[i].ID == threadID && m.threads[i].ProjectID == projectID {
				return m.threads[i].Agent
			}
		}
	}
	for i := range m.projects {
		if m.projects[i].ID == projectID {
			return strings.ToLower(m.projects[i].LeadAgent)
		}
	}
	return ""
}

// deliverNextQueuedLocked starts the head of a non-paused queue if the
// simulated CLI is idle. Caller must hold m.mu.
func (m *MockBridge) deliverNextQueuedLocked(key string) *mockTurn {
	if m.queuePaused[key] {
		return nil
	}
	if _, active := m.streamCancels[key]; active {
		return nil
	}
	items := m.queues[key]
	if len(items) == 0 {
		return nil
	}
	item := items[0]
	if item.State != "queued" {
		return nil
	}
	projectID, threadID := splitQueueKey(key)
	if status, ok := m.mockThreadStatusLocked(projectID, threadID); ok && (status == "working" || status == "needs_input") {
		return nil
	}
	if len(items) == 1 {
		delete(m.queues, key)
	} else {
		m.queues[key] = items[1:]
	}
	m.addQueueReceiptLocked(key, item.ID, "delivered")
	return m.prepareTurnLocked(key, projectID, threadID, item.Text, "", "", nil)
}

func (m *MockBridge) EnqueueMessage(ctx context.Context, p QueueMessageParams) (QueueOpResult, error) {
	text := strings.TrimSpace(p.Text)
	if text == "" {
		return QueueOpResult{}, fmt.Errorf("消息内容为空")
	}
	m.mu.Lock()
	key := p.ProjectID
	if p.ThreadID != "" {
		key = p.ProjectID + "/" + p.ThreadID
	}
	status, ok := m.mockThreadStatusLocked(p.ProjectID, p.ThreadID)
	if !ok {
		m.mu.Unlock()
		return QueueOpResult{}, fmt.Errorf("unknown thread in project: %s", p.ThreadID)
	}
	if status == "needs_input" {
		m.mu.Unlock()
		return QueueOpResult{}, fmt.Errorf("thread waits for a choice")
	}
	id := strings.TrimSpace(p.ItemID)
	if id == "" {
		m.nextQueueID++
		id = fmt.Sprintf("mq-%d", m.nextQueueID)
	}
	ownerKey, idx, receipt := m.findQueueOwnerLocked(id)
	if ownerKey != "" && ownerKey != key {
		m.mu.Unlock()
		return QueueOpResult{}, fmt.Errorf("消息属于其他项目或线程")
	}
	if receipt != nil {
		m.mu.Unlock()
		return QueueOpResult{Ok: true, ID: id, Delivery: receipt.State, At: receipt.At}, nil
	}
	if idx >= 0 {
		item := m.queues[key][idx]
		delivery := item.State
		if delivery == "queued" {
			delivery = "waiting"
		}
		m.mu.Unlock()
		return QueueOpResult{Ok: true, ID: id, Delivery: delivery}, nil
	}
	m.queues[key] = append(m.queues[key], QueueItem{ID: id, Text: text, State: "queued"})
	if len(m.queues[key]) == 1 {
		m.queuePaused[key] = false
	}
	turn := m.deliverNextQueuedLocked(key)
	m.mu.Unlock()
	m.hub.Publish(PushEvent{Type: "threads"})
	m.hub.Publish(PushEvent{Type: "snapshot"})
	if turn != nil {
		m.publishTurn(turn)
		go m.streamReply(turn.key, turn.projectID, turn.threadID, turn.replyID, turn.chunks, turn.cancel)
	}
	return QueueOpResult{Ok: true, ID: id, Delivery: "waiting"}, nil
}

func (m *MockBridge) SteerMessage(ctx context.Context, p QueueMessageParams) (QueueOpResult, error) {
	text := strings.TrimSpace(p.Text)
	if text == "" {
		return QueueOpResult{}, fmt.Errorf("消息内容为空")
	}
	m.mu.Lock()
	key := p.ProjectID
	if p.ThreadID != "" {
		key = p.ProjectID + "/" + p.ThreadID
	}
	status, ok := m.mockThreadStatusLocked(p.ProjectID, p.ThreadID)
	if !ok {
		m.mu.Unlock()
		return QueueOpResult{}, fmt.Errorf("unknown thread in project: %s", p.ThreadID)
	}
	if status == "needs_input" {
		m.mu.Unlock()
		return QueueOpResult{}, fmt.Errorf("thread waits for a choice")
	}
	if m.queuePaused[key] {
		m.mu.Unlock()
		return QueueOpResult{}, fmt.Errorf("待发队列已暂停，请先继续发送")
	}
	id := strings.TrimSpace(p.ItemID)
	if id == "" {
		m.nextQueueID++
		id = fmt.Sprintf("mq-%d", m.nextQueueID)
	}
	ownerKey, idx, receipt := m.findQueueOwnerLocked(id)
	if ownerKey != "" && ownerKey != key {
		m.mu.Unlock()
		return QueueOpResult{}, fmt.Errorf("消息属于其他项目或线程")
	}
	if receipt != nil {
		m.mu.Unlock()
		return QueueOpResult{Ok: true, ID: id, Delivery: receipt.State, At: receipt.At}, nil
	}
	if idx >= 0 {
		m.mu.Unlock()
		return QueueOpResult{Ok: true, ID: id, Delivery: "waiting"}, nil
	}
	native := harness.NativeSteer(strings.ToLower(m.mockTargetAgentLocked(p.ProjectID, p.ThreadID)))
	if status == "working" && !native && !p.ConfirmInterrupt {
		m.mu.Unlock()
		return QueueOpResult{}, fmt.Errorf("当前引擎需要确认中断后才能插话")
	}
	var stopped []PushEvent
	if status == "working" {
		if native {
			// Lossless native steering: keep the current stream running; the
			// interjection joins this thread ahead of older pending items.
			m.queues[key] = append([]QueueItem{{ID: id, Text: text, State: "queued"}}, m.queues[key]...)
			m.mu.Unlock()
			m.hub.Publish(PushEvent{Type: "snapshot"})
			m.hub.Publish(PushEvent{Type: "threads"})
			return QueueOpResult{Ok: true, ID: id, Delivery: "waiting"}, nil
		}
		updates := m.stopStreamLocked(key)
		m.setWorkingLocked(p.ProjectID, p.ThreadID, false)
		if len(updates) > 0 {
			stopped = append(stopped, PushEvent{
				Type: "messages", ProjectID: p.ProjectID, ThreadID: p.ThreadID, Messages: updates,
			})
		}
	}
	m.queues[key] = append([]QueueItem{{ID: id, Text: text, State: "queued"}}, m.queues[key]...)
	turn := m.deliverNextQueuedLocked(key)
	m.mu.Unlock()
	for _, ev := range stopped {
		m.hub.Publish(ev)
	}
	m.hub.Publish(PushEvent{Type: "threads"})
	m.hub.Publish(PushEvent{Type: "snapshot"})
	if turn != nil {
		m.publishTurn(turn)
		go m.streamReply(turn.key, turn.projectID, turn.threadID, turn.replyID, turn.chunks, turn.cancel)
	}
	return QueueOpResult{Ok: true, ID: id, Delivery: "waiting"}, nil
}

func (m *MockBridge) EditQueuedMessage(ctx context.Context, p QueueEditParams) (QueueOpResult, error) {
	text := strings.TrimSpace(p.Text)
	if text == "" {
		return QueueOpResult{}, fmt.Errorf("消息内容为空")
	}
	m.mu.Lock()
	key := p.ProjectID
	if p.ThreadID != "" {
		key = p.ProjectID + "/" + p.ThreadID
	}
	ownerKey, idx, receipt := m.findQueueOwnerLocked(p.ItemID)
	if ownerKey == "" {
		m.mu.Unlock()
		return QueueOpResult{}, fmt.Errorf("待发消息不存在")
	}
	if ownerKey != key {
		m.mu.Unlock()
		return QueueOpResult{}, fmt.Errorf("消息属于其他项目或线程")
	}
	if receipt != nil {
		m.mu.Unlock()
		return QueueOpResult{}, fmt.Errorf("消息已%s，无法修改", map[bool]string{true: "送达", false: "撤回"}[receipt.State == "delivered"])
	}
	if m.queues[key][idx].State == "sending" {
		m.mu.Unlock()
		return QueueOpResult{}, fmt.Errorf("消息正在投递中")
	}
	m.queues[key][idx].Text = text
	m.mu.Unlock()
	m.hub.Publish(PushEvent{Type: "snapshot"})
	m.hub.Publish(PushEvent{Type: "threads"})
	return QueueOpResult{Ok: true, ID: p.ItemID, Delivery: "edited"}, nil
}

func (m *MockBridge) DiscardQueuedMessage(ctx context.Context, p QueueItemParams) (QueueOpResult, error) {
	m.mu.Lock()
	key := p.ProjectID
	if p.ThreadID != "" {
		key = p.ProjectID + "/" + p.ThreadID
	}
	ownerKey, idx, receipt := m.findQueueOwnerLocked(p.ItemID)
	if ownerKey == "" {
		m.mu.Unlock()
		return QueueOpResult{}, fmt.Errorf("待发消息不存在")
	}
	if ownerKey != key {
		m.mu.Unlock()
		return QueueOpResult{}, fmt.Errorf("消息属于其他项目或线程")
	}
	if receipt != nil {
		m.mu.Unlock()
		return QueueOpResult{Ok: true, ID: p.ItemID, Delivery: receipt.State, At: receipt.At}, nil
	}
	if m.queues[key][idx].State == "sending" {
		m.mu.Unlock()
		return QueueOpResult{}, fmt.Errorf("消息正在投递中")
	}
	items := m.queues[key]
	m.queues[key] = append(items[:idx:idx], items[idx+1:]...)
	if len(m.queues[key]) == 0 {
		delete(m.queues, key)
		m.queuePaused[key] = false
	}
	m.addQueueReceiptLocked(key, p.ItemID, "discarded")
	at := m.queueReceipts[key][p.ItemID].At
	m.mu.Unlock()
	m.hub.Publish(PushEvent{Type: "snapshot"})
	m.hub.Publish(PushEvent{Type: "threads"})
	return QueueOpResult{Ok: true, ID: p.ItemID, Delivery: "discarded", At: at}, nil
}

func (m *MockBridge) ResendQueuedMessage(ctx context.Context, p QueueEditParams) (QueueOpResult, error) {
	m.mu.Lock()
	key := p.ProjectID
	if p.ThreadID != "" {
		key = p.ProjectID + "/" + p.ThreadID
	}
	ownerKey, idx, receipt := m.findQueueOwnerLocked(p.ItemID)
	if ownerKey == "" {
		m.mu.Unlock()
		return QueueOpResult{}, fmt.Errorf("待发消息不存在")
	}
	if ownerKey != key {
		m.mu.Unlock()
		return QueueOpResult{}, fmt.Errorf("消息属于其他项目或线程")
	}
	if receipt != nil {
		m.mu.Unlock()
		return QueueOpResult{Ok: true, ID: p.ItemID, Delivery: receipt.State, At: receipt.At}, nil
	}
	if m.queuePaused[key] {
		m.mu.Unlock()
		return QueueOpResult{}, fmt.Errorf("待发队列已暂停，请先继续发送")
	}
	item := &m.queues[key][idx]
	if item.State == "sending" {
		m.mu.Unlock()
		return QueueOpResult{}, fmt.Errorf("消息正在投递中")
	}
	if strings.TrimSpace(p.Text) != "" {
		item.Text = strings.TrimSpace(p.Text)
	}
	if item.State != "queued" {
		item.State = "queued"
	}
	turn := m.deliverNextQueuedLocked(key)
	m.mu.Unlock()
	m.hub.Publish(PushEvent{Type: "snapshot"})
	m.hub.Publish(PushEvent{Type: "threads"})
	if turn != nil {
		m.publishTurn(turn)
		go m.streamReply(turn.key, turn.projectID, turn.threadID, turn.replyID, turn.chunks, turn.cancel)
	}
	return QueueOpResult{Ok: true, ID: p.ItemID, Delivery: "waiting"}, nil
}

func (m *MockBridge) VerifyQueuedMessage(ctx context.Context, p QueueItemParams) (QueueOpResult, error) {
	id := strings.TrimSpace(p.ItemID)
	if id == "" {
		return QueueOpResult{}, fmt.Errorf("缺少待发消息 ID")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	key := p.ProjectID
	if p.ThreadID != "" {
		key = p.ProjectID + "/" + p.ThreadID
	}
	if _, ok := m.mockThreadStatusLocked(p.ProjectID, p.ThreadID); !ok {
		return QueueOpResult{}, fmt.Errorf("unknown thread in project: %s", p.ThreadID)
	}
	ownerKey, idx, receipt := m.findQueueOwnerLocked(id)
	if ownerKey == "" {
		delivery := "never"
		// Scope incompleteness to this thread and watermark; other threads'
		// overflow never pollutes this thread's unseen ID.
		if m.receiptOverflow[key] {
			delivery = "absent"
			if floor := m.receiptFloor[key]; floor > 0 {
				if ts, ok := wqMockTimestamp(id); ok && ts-5*60*1000 > floor {
					delivery = "never"
				}
			}
		}
		return QueueOpResult{Ok: true, ID: id, Delivery: delivery}, nil
	}
	if ownerKey != key {
		return QueueOpResult{}, fmt.Errorf("消息属于其他项目或线程")
	}
	if receipt != nil {
		return QueueOpResult{Ok: true, ID: id, Delivery: receipt.State, At: receipt.At}, nil
	}
	item := m.queues[key][idx]
	delivery := item.State
	if delivery == "queued" {
		delivery = "waiting"
	}
	return QueueOpResult{Ok: true, ID: id, Delivery: delivery, Text: item.Text}, nil
}

func (m *MockBridge) ResumeQueue(ctx context.Context, p QueueItemParams) (QueueOpResult, error) {
	m.mu.Lock()
	key := p.ProjectID
	if p.ThreadID != "" {
		key = p.ProjectID + "/" + p.ThreadID
	}
	m.queuePaused[key] = false
	turn := m.deliverNextQueuedLocked(key)
	m.mu.Unlock()
	m.hub.Publish(PushEvent{Type: "snapshot"})
	m.hub.Publish(PushEvent{Type: "threads"})
	if turn != nil {
		m.publishTurn(turn)
		go m.streamReply(turn.key, turn.projectID, turn.threadID, turn.replyID, turn.chunks, turn.cancel)
	}
	return QueueOpResult{Ok: true, Delivery: "resumed"}, nil
}

func modelLabelOrDefault(model string) string {
	if strings.TrimSpace(model) == "" {
		return "默认模型"
	}
	return model
}

func splitRunes(text string, n int) []string {
	if n <= 0 {
		return []string{text}
	}
	runes := []rune(text)
	if len(runes) <= n {
		out := make([]string, 0, len(runes))
		for _, r := range runes {
			out = append(out, string(r))
		}
		if len(out) == 0 {
			out = append(out, "")
		}
		return out
	}
	base, rem := len(runes)/n, len(runes)%n
	out := make([]string, 0, n)
	at := 0
	for i := 0; i < n; i++ {
		size := base
		if i < rem {
			size++
		}
		out = append(out, string(runes[at:at+size]))
		at += size
	}
	return out
}

func (m *MockBridge) streamReply(key, projectID, threadID, msgID string, chunks []string, cancel <-chan struct{}) {
	interval := mockStreamInterval
	if interval <= 0 {
		interval = 250 * time.Millisecond
	}
	partial := ""
	for i, chunk := range chunks {
		timer := time.NewTimer(interval)
		select {
		case <-cancel:
			timer.Stop()
			return
		case <-timer.C:
		}
		partial += chunk
		final := i == len(chunks)-1
		m.mu.Lock()
		cur, ok := m.streamCancels[key]
		if !ok || cur != cancel {
			m.mu.Unlock()
			return
		}
		msgs := m.messages[key]
		idx := indexMessageID(msgs, msgID)
		if idx < 0 {
			m.mu.Unlock()
			return
		}
		msgs[idx].Parts = []ContentPart{textPart(partial)}
		msgs[idx].Streaming = !final
		update := cloneMessage(msgs[idx])
		var next *mockTurn
		if final {
			delete(m.streamCancels, key)
			m.setWorkingLocked(projectID, threadID, false)
			next = m.deliverNextQueuedLocked(key)
		}
		m.mu.Unlock()
		m.hub.Publish(PushEvent{
			Type: "messages", ProjectID: projectID, ThreadID: threadID,
			Messages: []ChatMessage{update}, Streaming: !final,
		})
		if final {
			m.hub.Publish(PushEvent{Type: "threads"})
			m.hub.Publish(PushEvent{Type: "snapshot"})
			if next != nil {
				m.publishTurn(next)
				go m.streamReply(next.key, next.projectID, next.threadID, next.replyID, next.chunks, next.cancel)
			}
			return
		}
	}
}

// setWorkingLocked updates the simulated project/thread status for a
// conversation. Caller must hold m.mu.
func (m *MockBridge) setWorkingLocked(projectID, threadID string, working bool) {
	if threadID == "" {
		for i := range m.projects {
			if m.projects[i].ID == projectID {
				if working {
					m.projects[i].LeadStatus = "working"
				} else {
					m.projects[i].LeadStatus = "idle"
				}
				return
			}
		}
		return
	}
	for i := range m.threads {
		if m.threads[i].ID == threadID && m.threads[i].ProjectID == projectID {
			if working {
				m.threads[i].Status = "working"
			} else {
				m.threads[i].Status = "idle"
			}
			m.threads[i].Gtd = "in_progress"
			return
		}
	}
}

// stopStreamLocked cancels one active mock stream and marks its partial
// assistant message complete. Caller must hold m.mu.
func (m *MockBridge) stopStreamLocked(key string) []ChatMessage {
	cancel, ok := m.streamCancels[key]
	if !ok {
		return nil
	}
	delete(m.streamCancels, key)
	close(cancel)
	var updated []ChatMessage
	for i := range m.messages[key] {
		if m.messages[key][i].Streaming {
			m.messages[key][i].Streaming = false
			updated = append(updated, cloneMessage(m.messages[key][i]))
		}
	}
	return updated
}

func (m *MockBridge) Interrupt(ctx context.Context, p InterruptParams) (OKResult, error) {
	m.mu.Lock()
	now := time.Now().UTC().Format(time.RFC3339)
	found := false
	var stopped []PushEvent
	keys := make([]string, 0, len(m.streamCancels))
	for key := range m.streamCancels {
		if key == p.ProjectID || strings.HasPrefix(key, p.ProjectID+"/") {
			if p.ThreadID != "" && key != p.ProjectID+"/"+p.ThreadID {
				continue
			}
			keys = append(keys, key)
		}
	}
	for _, key := range keys {
		updates := m.stopStreamLocked(key)
		found = true
		pid, tid := p.ProjectID, ""
		if i := strings.Index(key, "/"); i >= 0 {
			pid, tid = key[:i], key[i+1:]
		}
		m.setWorkingLocked(pid, tid, false)
		if len(updates) == 0 {
			continue
		}
		stopped = append(stopped, PushEvent{
			Type: "messages", ProjectID: pid, ThreadID: tid, Messages: updates,
		})
	}
	if p.ThreadID == "" {
		for i := range m.projects {
			if m.projects[i].ID == p.ProjectID {
				m.projects[i].LeadStatus = "idle"
				break
			}
		}
	}
	for i := range m.threads {
		t := &m.threads[i]
		if t.ProjectID != p.ProjectID {
			continue
		}
		if p.ThreadID != "" && t.ID != p.ThreadID {
			continue
		}
		if p.ThreadID == "" && t.Status != "working" && t.Status != "needs_input" {
			continue
		}
		found = true
		t.Status = "idle"
		t.LastNote = "已中断"
		t.UpdatedAt = now
	}
	// Stop must never silently deliver the next queued message.
	for key, items := range m.queues {
		if len(items) == 0 {
			continue
		}
		if key == p.ProjectID || strings.HasPrefix(key, p.ProjectID+"/") {
			if p.ThreadID != "" && key != p.ProjectID+"/"+p.ThreadID {
				continue
			}
			m.queuePaused[key] = true
			found = true
		}
	}
	m.mu.Unlock()
	for _, ev := range stopped {
		m.hub.Publish(ev)
	}
	if found {
		m.hub.Publish(PushEvent{Type: "threads"})
		m.hub.Publish(PushEvent{Type: "snapshot"})
	}
	return OKResult{Ok: found}, nil
}

func (m *MockBridge) AnswerInbox(ctx context.Context, p AnswerInboxParams) (OKResult, error) {
	m.mu.Lock()
	idx := -1
	for i, it := range m.inbox {
		if it.ID == p.InboxID {
			idx = i
			break
		}
	}
	if idx < 0 {
		m.mu.Unlock()
		return OKResult{Ok: false}, nil
	}
	item := m.inbox[idx]
	m.inbox = append(m.inbox[:idx], m.inbox[idx+1:]...)
	now := time.Now().UTC().Format(time.RFC3339)
	for i := range m.threads {
		if m.threads[i].ID == item.ThreadID && m.threads[i].Status == "needs_input" {
			m.threads[i].Status = "working"
			m.threads[i].LastNote = "已收到用户答复，继续执行"
			m.threads[i].UpdatedAt = now
			break
		}
	}
	items := cloneInbox(m.inbox)
	m.mu.Unlock()
	m.hub.Publish(PushEvent{Type: "inbox", Items: items})
	m.hub.Publish(PushEvent{Type: "threads"})
	m.hub.Publish(PushEvent{Type: "snapshot"})
	return OKResult{Ok: true}, nil
}

func (m *MockBridge) CreateTask(ctx context.Context, p CreateTaskParams) (FeatureTask, error) {
	m.mu.Lock()
	m.nextTaskID++
	task := FeatureTask{
		ID:          fmt.Sprintf("task%d", m.nextTaskID),
		ProjectID:   p.ProjectID,
		Title:       p.Title,
		Status:      "todo",
		Description: p.Description,
		ThreadIDs:   []string{},
		UpdatedAt:   time.Now().UTC().Format(time.RFC3339),
	}
	m.tasks = append(m.tasks, task)
	taskCopy := cloneTask(task)
	m.mu.Unlock()
	m.hub.Publish(PushEvent{Type: "tasks"})
	return taskCopy, nil
}

func (m *MockBridge) UpdateTaskStatus(ctx context.Context, p UpdateTaskStatusParams) (OKResult, error) {
	switch p.Status {
	case "todo", "running", "review", "done":
	default:
		return OKResult{Ok: false}, nil
	}
	m.mu.Lock()
	found := false
	for i := range m.tasks {
		if m.tasks[i].ID == p.TaskID {
			m.tasks[i].Status = p.Status
			m.tasks[i].UpdatedAt = time.Now().UTC().Format(time.RFC3339)
			found = true
			break
		}
	}
	m.mu.Unlock()
	if found {
		m.hub.Publish(PushEvent{Type: "tasks"})
	}
	return OKResult{Ok: found}, nil
}

func (m *MockBridge) Remember(ctx context.Context, p RememberParams) (RememberResult, error) {
	m.mu.Lock()
	cd := m.contextForLocked(p.ProjectID)
	m.nextNoteID++
	now := time.Now().UTC().Format(time.RFC3339)
	rev := 1
	for _, n := range cd.Notes {
		if n.Rev >= rev {
			rev = n.Rev + 1
		}
	}
	note := MemoryNote{
		ID: fmt.Sprintf("note-%d", m.nextNoteID), Text: p.Text, Source: "user",
		Rev: rev, CreatedAt: now, UpdatedAt: now,
	}
	cd.Notes = append(cd.Notes, note)
	noteCopy := note
	m.mu.Unlock()
	m.hub.Publish(PushEvent{Type: "context", ProjectID: p.ProjectID})
	return RememberResult{Ok: true, Note: &noteCopy}, nil
}

func (m *MockBridge) EditMemory(ctx context.Context, p EditMemoryParams) (EditMemoryResult, error) {
	m.mu.Lock()
	cd := m.contextForLocked(p.ProjectID)
	idx := -1
	for i := range cd.Notes {
		if cd.Notes[i].ID == p.ID {
			idx = i
			break
		}
	}
	if idx < 0 {
		m.mu.Unlock()
		return EditMemoryResult{Ok: false, Error: "unknown note"}, nil
	}
	if cd.Notes[idx].Rev != p.Rev {
		m.mu.Unlock()
		return EditMemoryResult{Ok: false, Error: "revision conflict"}, nil
	}
	cd.Notes[idx].Text = p.Text
	cd.Notes[idx].Rev++
	cd.Notes[idx].UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	note := cd.Notes[idx]
	m.mu.Unlock()
	m.hub.Publish(PushEvent{Type: "context", ProjectID: p.ProjectID})
	return EditMemoryResult{Ok: true, Note: &note}, nil
}

func (m *MockBridge) SetPinnedFile(ctx context.Context, p SetPinnedFileParams) (OKResult, error) {
	m.mu.Lock()
	cd := m.contextForLocked(p.ProjectID)
	found := false
	for i := range cd.Files {
		if cd.Files[i].Path == p.Path {
			cd.Files[i].Pinned = p.Pinned
			found = true
			break
		}
	}
	m.mu.Unlock()
	if found {
		m.hub.Publish(PushEvent{Type: "context", ProjectID: p.ProjectID})
	}
	return OKResult{Ok: found}, nil
}

func (m *MockBridge) AddContextFile(ctx context.Context, p AddContextFileParams) (OKResult, error) {
	m.mu.Lock()
	cd := m.contextForLocked(p.ProjectID)
	for _, f := range cd.Files {
		if f.Path == p.Path {
			m.mu.Unlock()
			return OKResult{Ok: false}, nil
		}
	}
	cd.Files = append(cd.Files, ContextFile{Path: p.Path, Pinned: false, AddedBy: "user"})
	m.mu.Unlock()
	m.hub.Publish(PushEvent{Type: "context", ProjectID: p.ProjectID})
	return OKResult{Ok: true}, nil
}

func (m *MockBridge) RemoveContextFile(ctx context.Context, p RemoveContextFileParams) (OKResult, error) {
	m.mu.Lock()
	cd := m.contextForLocked(p.ProjectID)
	found := false
	for i := range cd.Files {
		if cd.Files[i].Path == p.Path {
			cd.Files = append(cd.Files[:i], cd.Files[i+1:]...)
			found = true
			break
		}
	}
	m.mu.Unlock()
	if found {
		m.hub.Publish(PushEvent{Type: "context", ProjectID: p.ProjectID})
	}
	return OKResult{Ok: found}, nil
}

func (m *MockBridge) CreateProject(ctx context.Context, p CreateProjectParams) (Project, error) {
	m.mu.Lock()
	m.nextProjectID++
	machine := p.Machine
	if machine == "" {
		machine = "本机"
	}
	leadAgent := p.LeadAgent
	if leadAgent == "" {
		leadAgent = "claude"
	}
	leadModel := p.LeadModel
	if leadModel == "" {
		leadModel = "claude-opus-4-6"
	}
	colors := []string{"#c26d3d", "#4f8a5b", "#b8862f", "#5b8fa8", "#a05a2c", "#6f8f7a"}
	project := Project{
		ID: fmt.Sprintf("p%d", m.nextProjectID), Name: p.Name, Path: p.Path,
		Machine: machine, Remote: machine != "本机", Color: colors[(m.nextProjectID-1)%len(colors)],
		LeadAgent: leadAgent, LeadModel: leadModel, LeadStatus: "idle",
	}
	m.projects = append(m.projects, project)
	m.contexts[project.ID] = &ContextData{ProjectID: project.ID, Notes: []MemoryNote{}, Files: []ContextFile{}}
	m.diffs[project.ID] = GitStatus{Files: []DiffFile{}}
	projectCopy := project
	m.mu.Unlock()
	m.hub.Publish(PushEvent{Type: "snapshot"})
	return projectCopy, nil
}

func (m *MockBridge) SetLead(ctx context.Context, p SetLeadParams) (OKResult, error) {
	m.mu.Lock()
	found := false
	for i := range m.projects {
		if m.projects[i].ID == p.ProjectID {
			if p.Agent != "" {
				m.projects[i].LeadAgent = p.Agent
			}
			if p.Model != "" {
				m.projects[i].LeadModel = p.Model
			}
			found = true
			break
		}
	}
	m.mu.Unlock()
	if found {
		m.hub.Publish(PushEvent{Type: "snapshot"})
	}
	return OKResult{Ok: found}, nil
}

func (m *MockBridge) SetRightPanel(ctx context.Context, p SetRightPanelParams) (OKResult, error) {
	m.mu.Lock()
	if p.Width != nil {
		m.rightPanelWidth = *p.Width
	}
	if p.Open != nil {
		m.rightPanelOpen = *p.Open
	}
	m.mu.Unlock()
	return OKResult{Ok: true}, nil
}

func (m *MockBridge) contextForLocked(projectID string) *ContextData {
	cd := m.contexts[projectID]
	if cd == nil {
		cd = &ContextData{ProjectID: projectID, Notes: []MemoryNote{}, Files: []ContextFile{}}
		m.contexts[projectID] = cd
	}
	return cd
}

func indexMessageID(msgs []ChatMessage, id string) int {
	for i := range msgs {
		if msgs[i].ID == id {
			return i
		}
	}
	return -1
}

// --- cloning helpers (all slices are copied so JSON encoding never races
// with concurrent mutations) ---

func cloneProjects(in []Project) []Project {
	return append([]Project(nil), in...)
}

func cloneSteps(in []StepItem) []StepItem {
	if in == nil {
		return nil
	}
	return append([]StepItem(nil), in...)
}

func cloneThread(t WorkerThread) WorkerThread {
	t.Steps = cloneSteps(t.Steps)
	return t
}

func cloneThreads(in []WorkerThread) []WorkerThread {
	if in == nil {
		return []WorkerThread{}
	}
	out := make([]WorkerThread, len(in))
	for i, t := range in {
		out[i] = cloneThread(t)
	}
	return out
}

func cloneTask(t FeatureTask) FeatureTask {
	t.ThreadIDs = append([]string(nil), t.ThreadIDs...)
	if t.ThreadIDs == nil {
		t.ThreadIDs = []string{}
	}
	return t
}

func cloneTasks(in []FeatureTask) []FeatureTask {
	if in == nil {
		return []FeatureTask{}
	}
	out := make([]FeatureTask, len(in))
	for i, t := range in {
		out[i] = cloneTask(t)
	}
	return out
}

func cloneInbox(in []InboxItem) []InboxItem {
	if in == nil {
		return []InboxItem{}
	}
	out := make([]InboxItem, len(in))
	for i, it := range in {
		it.Options = append([]string(nil), it.Options...)
		out[i] = it
	}
	return out
}

func clonePart(p ContentPart) ContentPart {
	if p.Tool != nil {
		t := *p.Tool
		p.Tool = &t
	}
	if p.Items != nil {
		p.Items = append([]ProgressCardItem(nil), p.Items...)
	}
	return p
}

func cloneMessage(m ChatMessage) ChatMessage {
	if m.Parts != nil {
		parts := make([]ContentPart, len(m.Parts))
		for i, p := range m.Parts {
			parts[i] = clonePart(p)
		}
		m.Parts = parts
	}
	if m.Usage != nil {
		u := *m.Usage
		m.Usage = &u
	}
	return m
}

func cloneMessages(in []ChatMessage) []ChatMessage {
	if in == nil {
		return nil
	}
	out := make([]ChatMessage, len(in))
	for i, m := range in {
		out[i] = cloneMessage(m)
	}
	return out
}

func cloneContext(in ContextData) ContextData {
	in.Notes = append([]MemoryNote(nil), in.Notes...)
	if in.Notes == nil {
		in.Notes = []MemoryNote{}
	}
	in.Files = append([]ContextFile(nil), in.Files...)
	if in.Files == nil {
		in.Files = []ContextFile{}
	}
	return in
}

func cloneDiffFiles(in []DiffFile) []DiffFile {
	if in == nil {
		return []DiffFile{}
	}
	return append([]DiffFile(nil), in...)
}

func cloneGitStatus(in GitStatus) GitStatus {
	in.Files = cloneDiffFiles(in.Files)
	return in
}

var _ Bridge = (*MockBridge)(nil)
