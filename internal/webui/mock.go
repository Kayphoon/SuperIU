package webui

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Mock streaming cadence: 8 chunks * 250ms = 2s, within the 1.5-3s demo
// target. Tests may shorten these to keep the suite fast.
var (
	mockStreamChunks   = 8
	mockStreamInterval = 250 * time.Millisecond
)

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

	featureProgress          []FeatureProgressItem
	featureProgressMasterSha string

	nextMsgID     int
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
		nextProjectID:   3,
		nextTaskID:      6,
		nextInboxID:     3,
		nextNoteID:      100,
		nextMsgID:       1000,
		rightPanelWidth: 380,
		rightPanelOpen:  true,
	}
	m.seed()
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
			Color: "#6366f1", LeadAgent: "claude", LeadModel: "claude-opus-4-6", LeadStatus: "idle",
		},
		{
			ID: "p2", Name: "Magpie", Path: "/home/dev/magpie", Machine: "dev", Remote: true,
			Color: "#f59e0b", LeadAgent: "codex", LeadModel: "gpt-5.3-codex", LeadStatus: "idle",
		},
		{
			ID: "p3", Name: "SMA", Path: "/Users/xkf/SMA", Machine: "本机", Remote: false,
			Color: "#10b981", LeadAgent: "pi", LeadModel: "pi-4", LeadStatus: "needs_input",
		},
	}
	m.activeProjectID = "p1"

	m.threads = []WorkerThread{
		{
			ID: "t1", ProjectID: "p1", TaskID: "task1", Batch: "b1",
			Title: "WebUI 骨架与数据桥", Agent: "claude", Model: "claude-opus-4-6",
			Status: "working", Gtd: "in_progress",
			Summary: "搭建 Mygo 窗口、embed 前端资源与 HTTP/SSE 桥。",
			Steps: []StepItem{
				{Text: "创建 internal/webui 包与 embed 占位", Done: true},
				{Text: "实现 HTTP 路由与 SSE 事件中心", Done: true},
				{Text: "补齐 MockBridge 数据与交互", Done: false},
				{Text: "跑 go vet / go test -race 验证", Done: false},
			},
			StepDone: 2, StepTotal: 4,
			LastNote: "正在跑 go vet ./internal/webui",
			Worktree: "/home/dev/.superiu/worktrees/superiu-webui-shell",
			Branch:   "feat/webui-shell", ContextPercent: 42, CostUsd: 1.23,
			UpdatedAt: mockTS(base, 18), Unread: false,
		},
		{
			ID: "t2", ProjectID: "p1", TaskID: "task1", Batch: "b1",
			Title: "Mygo 窗口集成", Agent: "codex", Model: "gpt-5.3-codex",
			Status: "done", Gtd: "done",
			Summary: "用 mygo.NewWindow 加载 loopback URL，窗口关闭后干净退出。",
			Steps: []StepItem{
				{Text: "确认 mygo v1.0.0-beta.17 WindowOptions 字段", Done: true},
				{Text: "实现 window.go 与 --serve 模式", Done: true},
				{Text: "验证无头浏览器可访问 HTTP 服务", Done: true},
			},
			StepDone: 3, StepTotal: 3,
			LastNote: "窗口骨架已完成，等待合并验收。",
			Worktree: "/home/dev/.superiu/worktrees/superiu-mygo-window",
			Branch:   "feat/mygo-window", ContextPercent: 71, CostUsd: 0.84,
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
			ID: "task1", ProjectID: "p1", Title: "Mygo WebUI 客户端骨架",
			Status: "running", Description: "Mygo 窗口 + go:embed 前端 + loopback HTTP/SSE 桥。",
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
				Diff: "--- a/internal/webui/mock.go\n+++ b/internal/webui/mock.go\n@@ -120,7 +120,28 @@ func (m *MockBridge) seed() {\n \tm.threads = []WorkerThread{\n-\t\t{ID: \"t1\", Title: \"WebUI\"},\n+\t\t{ID: \"t1\", ProjectID: \"p1\", TaskID: \"task1\", Batch: \"b1\",\n+\t\t\tTitle: \"WebUI 骨架与数据桥\", Agent: \"claude\"},\n \t}\n }\n",
			},
			{
				Path: "web/src/SkeletonApp.tsx", Status: "M", Additions: 12, Deletions: 8,
				Diff: "--- a/web/src/SkeletonApp.tsx\n+++ b/web/src/SkeletonApp.tsx\n@@ -1,10 +1,14 @@\n-export function SkeletonApp() {\n-  return <div>loading</div>;\n-}\n+export function SkeletonApp() {\n+  const [data, setData] = useState<BootstrapData | null>(null);\n+  useEffect(() => { window.superiu?.getBootstrap().then(setData); }, []);\n+  return <main>{data?.connection.label}</main>;\n+}\n",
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
		{ThreadID: "t1", Title: "WebUI 骨架与数据桥", Agent: "claude", Status: "working", StepDone: 2, StepTotal: 4, CurrentLine: "正在跑 go vet ./internal/webui"},
		{ThreadID: "t2", Title: "Mygo 窗口集成", Agent: "codex", Status: "done", StepDone: 3, StepTotal: 3, CurrentLine: "窗口骨架已完成"},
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
			Parts: []ContentPart{textPart("把 SuperIU 新版 Mygo WebUI 桌面客户端的可运行骨架搭起来：窗口、embed 前端、loopback HTTP/SSE 桥、Mock 数据和真实 superiud RPC 桥。")},
		},
		{
			ID: "m2", Role: "assistant", AuthorLabel: "SuperIU", Agent: "claude", Model: "claude-opus-4-6",
			CreatedAt: mockTS(base, 1), CostUsd: 0.02,
			Usage: &MessageUsage{Input: 1840, Output: 620, CacheRead: 1200, CacheWrite: 300},
			Parts: []ContentPart{
				thinkingPart("先确认 types.ts 的 ApiBridge 20 个方法和扁平 ContentPart 结构，再决定 Go 包划分。", 3200),
				textPart("# WebUI 骨架方案\n\n整体分为四层：\n\n- **前端**：`web/` 下的 React 骨架，由 esbuild 打包到 `internal/webui/dist/`。\n- **资源**：`//go:embed all:dist`，保证干净目录可直接 `go build`。\n- **桥接**：loopback HTTP 服务提供 `POST /api/<camelCaseMethod>` 与 `GET /api/events`。\n- **窗口**：Mygo `WindowOptions{URL: ...}` 加载本地页面，服务端自动注入 `/bridge.js`。\n\n```go\nsrv := webui.NewHTTPServer(bridge)\nhttp.ListenAndServe(\"127.0.0.1:0\", srv)\n```\n\n| 层 | 文件 | 说明 |\n| --- | --- | --- |\n| Bridge | `internal/webui/bridge.go` | 类型、路由、SSE |\n| Mock | `internal/webui/mock.go` | 丰富演示数据 |\n| RPC | `internal/webui/rpcbridge.go` | 真实 superiud 映射 |\n| Window | `internal/webui/window.go` | Mygo 窗口模式 |"),
			},
		},
		{
			ID: "m3", Role: "assistant", AuthorLabel: "SuperIU", Agent: "claude", Model: "claude-opus-4-6",
			CreatedAt: mockTS(base, 2),
			Parts: []ContentPart{
				toolPart(ToolPart{
					ID: "tool-1", Name: "Bash", Summary: "go test -race ./internal/webui",
					ArgsPreview: `{"command":"go test -race ./internal/webui"}`,
					Input:       map[string]any{"command": "go test -race ./internal/webui"},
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
					ID: "tool-2", Name: "Read", Summary: "web/src/api/types.ts",
					ArgsPreview: `{"file_path":"web/src/api/types.ts"}`,
					Input:       map[string]any{"file_path": "web/src/api/types.ts"},
					Result:      "export interface ApiBridge { getBootstrap... }",
					Status:      "done", DurationMs: 86, FilePath: "web/src/api/types.ts",
				}),
			},
		},
		{
			ID: "m5", Role: "assistant", AuthorLabel: "SuperIU", Agent: "claude", Model: "claude-opus-4-6",
			CreatedAt: mockTS(base, 4),
			Parts: []ContentPart{
				toolPart(ToolPart{
					ID: "tool-3", Name: "Edit", Summary: "更新 internal/webui/bridge.go",
					ArgsPreview: `{"file_path":"internal/webui/bridge.go"}`,
					Input:       map[string]any{"file_path": "internal/webui/bridge.go"},
					Result:      "Updated bridge.go",
					Status:      "done", DurationMs: 142, FilePath: "internal/webui/bridge.go",
					Additions: 86, Deletions: 4,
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
				reportPart("t2", "Mygo 窗口集成", "task1", "Mygo 窗口模式已完成：随机 loopback 端口、URL 加载、关闭后干净退出。", "done"),
			},
		},
		{
			ID: "m9", Role: "user", AuthorLabel: "你", CreatedAt: mockTS(base, 8),
			Parts: []ContentPart{textPart("顺便把 Mock 数据丰富一点，主对话要有 20 条以上，覆盖所有 ContentPart 类型。")},
		},
		{
			ID: "m10", Role: "assistant", AuthorLabel: "SuperIU", Agent: "claude", Model: "claude-opus-4-6",
			CreatedAt: mockTS(base, 9),
			Parts:     []ContentPart{textPart("## Mock 数据覆盖\n\n| 类型 | 数量 | 状态 |\n| --- | --- | --- |\n| 项目 | 3 | SuperIU / Magpie / SMA |\n| 线程 | 8 | claude / codex / agy / pi |\n| 任务 | 6 | todo / running / review / done |\n| 收件箱 | 3 | 带 options |\n| 主对话 | 22 | 含 thinking / tool / progress_card / report |\n\n所有写操作都会真实修改内存并广播事件。")},
		},
		{
			ID: "m11", Role: "assistant", AuthorLabel: "SuperIU", Agent: "claude", Model: "claude-opus-4-6",
			CreatedAt: mockTS(base, 10),
			Parts:     []ContentPart{thinkingPart("检查 progress_card 的 JSON 结构，确认 Go struct 序列化后是扁平的 batchId / items，而不是多包一层。", 1800)},
		},
		{
			ID: "m12", Role: "assistant", AuthorLabel: "SuperIU", Agent: "claude", Model: "claude-opus-4-6",
			CreatedAt: mockTS(base, 11),
			Parts: []ContentPart{
				toolPart(ToolPart{
					ID: "tool-5", Name: "Bash", Summary: "npm install --no-audit --no-fund",
					ArgsPreview: `{"command":"npm install --no-audit --no-fund"}`,
					Input:       map[string]any{"command": "npm install --no-audit --no-fund"},
					Result:      "npm ERR! code ENOTFOUND\nnpm ERR! network request failed",
					Status:      "error", DurationMs: 5120,
				}),
			},
		},
		{
			ID: "m13", Role: "assistant", AuthorLabel: "SuperIU", Agent: "claude", Model: "claude-opus-4-6",
			CreatedAt: mockTS(base, 12),
			Parts:     []ContentPart{textPart("安装依赖失败时不影响骨架验证：\n\n1. 先运行 `go test -race ./internal/webui`。\n2. 用 `--mock --serve 127.0.0.1:4189` 启动纯 HTTP 服务。\n3. 用 `curl` 验证 `/api/getBootstrap` 与 `/bridge.js`。\n4. 有网络时再执行 `node web/build.mjs` 生成完整前端资源。")},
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
			Parts:     []ContentPart{textPart("## 已记录\n\n### 断线重连\n- 初始重试间隔 **2 秒**。\n- 每次失败翻倍，上限 **30 秒**。\n- 收到消息后重置间隔。\n\n### 待办\n- [ ] 把退避参数写入 `SkeletonApp` 的事件日志。\n- [ ] 在 `window.superiu.onEvent` 中暴露连接状态。")},
		},
		{
			ID: "m21", Role: "assistant", AuthorLabel: "SuperIU", Agent: "claude", Model: "claude-opus-4-6",
			CreatedAt: mockTS(base, 20),
			Parts: []ContentPart{
				toolPart(ToolPart{
					ID: "tool-7", Name: "Read", Summary: "internal/webui/window.go",
					ArgsPreview: `{"file_path":"internal/webui/window.go"}`,
					Input:       map[string]any{"file_path": "internal/webui/window.go"},
					Result:      "mygo.NewWindow(mygo.WindowOptions{Title: ..., URL: ...})",
					Status:      "done", DurationMs: 64, FilePath: "internal/webui/window.go",
				}),
			},
		},
		{
			ID: "m22", Role: "assistant", AuthorLabel: "SuperIU", Agent: "claude", Model: "claude-opus-4-6",
			CreatedAt: mockTS(base, 21),
			Parts:     []ContentPart{textPart("骨架已就绪，汇总如下：\n\n| 检查项 | 结果 |\n| --- | --- |\n| `go build ./cmd/webui` | 通过 |\n| `go vet ./internal/webui ./cmd/webui` | 通过 |\n| `go test -race ./internal/webui` | 通过 |\n| `--mock --serve` HTTP 桥 | 可用 |\n| `/bridge.js` | 已注入 `window.superiu` |\n\n下一步等待集成真实前端页面。")},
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
	return BootstrapData{
		Projects:        cloneProjects(m.projects),
		ActiveProjectID: m.activeProjectID,
		Threads:         cloneThreads(m.threads),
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
	now := time.Now().UTC()
	// A new message to the same conversation cancels any in-flight mock reply
	// first so only one assistant message streams at a time.
	prior := m.stopStreamLocked(key)
	m.nextMsgID++
	userMsg := ChatMessage{
		ID: fmt.Sprintf("msg-%d-u", m.nextMsgID), Role: "user", AuthorLabel: "你",
		CreatedAt: now.Format(time.RFC3339),
		Parts:     []ContentPart{textPart(p.Text)},
	}
	m.nextMsgID++
	agent := "claude"
	model := p.Model
	author := "SuperIU"
	projectName := ""
	for i := range m.projects {
		if m.projects[i].ID == p.ProjectID {
			projectName = m.projects[i].Name
			if m.projects[i].LeadAgent != "" {
				agent = m.projects[i].LeadAgent
			}
			if model == "" {
				model = m.projects[i].LeadModel
			}
			if p.ThreadID == "" {
				m.projects[i].LeadStatus = "working"
			}
			break
		}
	}
	if p.ThreadID != "" {
		for i := range m.threads {
			if m.threads[i].ID == p.ThreadID {
				agent = m.threads[i].Agent
				author = m.threads[i].Agent
				if model == "" {
					model = m.threads[i].Model
				}
				m.threads[i].UpdatedAt = now.Format(time.RFC3339)
				m.threads[i].LastNote = p.Text
				m.threads[i].Status = "working"
				m.threads[i].Gtd = "in_progress"
				break
			}
		}
	}
	if model == "" {
		model = "claude-opus-4-6"
	}
	replyText := fmt.Sprintf("已收到你的消息（%s）。\n\n> %s\n\n当前为 Mock 模式，已把消息追加到内存会话；接入真实 superiud 后会由对应 Agent 处理。", projectName, p.Text)
	if p.ThreadID != "" {
		replyText = fmt.Sprintf("已收到线程 `%s` 的新消息。\n\n> %s\n\nMock 模式已记录并更新线程状态。", p.ThreadID, p.Text)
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
	m.setWorkingLocked(p.ProjectID, p.ThreadID, true)
	userCopy := cloneMessage(userMsg)
	initial := cloneMessages(append(append([]ChatMessage(nil), prior...), userMsg, reply))
	m.mu.Unlock()

	m.hub.Publish(PushEvent{
		Type: "messages", ProjectID: p.ProjectID, ThreadID: p.ThreadID,
		Messages: initial, Streaming: true,
	})
	m.hub.Publish(PushEvent{Type: "threads"})
	m.hub.Publish(PushEvent{Type: "snapshot"})
	go m.streamReply(key, p.ProjectID, p.ThreadID, reply.ID, splitRunes(replyText, mockStreamChunks), cancel)
	// SendMessageResult.Message is the user's just-sent message per the
	// ApiBridge contract; the assistant reply is delivered via the messages
	// event and the in-memory transcript.
	return SendMessageResult{Ok: true, Message: &userCopy}, nil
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
		if final {
			delete(m.streamCancels, key)
			m.setWorkingLocked(projectID, threadID, false)
		}
		m.mu.Unlock()
		m.hub.Publish(PushEvent{
			Type: "messages", ProjectID: projectID, ThreadID: threadID,
			Messages: []ChatMessage{update}, Streaming: !final,
		})
		if final {
			m.hub.Publish(PushEvent{Type: "threads"})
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
	m.mu.Unlock()
	for _, ev := range stopped {
		m.hub.Publish(ev)
	}
	if found {
		m.hub.Publish(PushEvent{Type: "threads"})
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
	colors := []string{"#6366f1", "#f59e0b", "#10b981", "#ef4444", "#8b5cf6", "#06b6d4"}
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
