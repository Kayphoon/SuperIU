import * as React from 'react';
import { useEffect, useMemo, useState } from 'react';
import { createRoot } from 'react-dom/client';
import type {
  ApiBridge,
  BootstrapData,
  ChatMessage,
  ContextData,
  ContextFile,
  DiffFile,
  FeatureTask,
  GetMessagesParams,
  GetMessagesResult,
  GitStatus,
  InboxItem,
  MemoryNote,
  ModelOption,
  Project,
  PushEvent,
  SendMessageParams,
  StepItem,
  TaskStatus,
  WorkerDetail,
  WorkerThread,
} from '../../api/types';
import { AgentIcon, BoardView, Inbox, RightPanel, Sidebar } from './index';
import type { RightPanelTab } from './index';
import { formatRelative, statusLabel } from './AgentIcon';

function delay(ms = 40): Promise<void> {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

function clone<T>(value: T): T {
  return JSON.parse(JSON.stringify(value)) as T;
}

function ago(minutes: number): string {
  return new Date(Date.now() - minutes * 60_000).toISOString();
}

const MODELS: ModelOption[] = [
  { id: 'claude-sonnet-4', label: 'Claude Sonnet 4', group: 'Anthropic' },
  { id: 'claude-opus-4', label: 'Claude Opus 4', group: 'Anthropic' },
  { id: 'gpt-5-codex', label: 'GPT-5 Codex', group: 'OpenAI' },
  { id: 'gpt-5', label: 'GPT-5', group: 'OpenAI' },
  { id: 'agy-1.5', label: 'Agy 1.5', group: 'Antigravity' },
  { id: 'pi-2.0', label: 'Pi 2.0', group: 'Pi' },
  { id: 'pi-2.0-mini', label: 'Pi 2.0 mini', group: 'Pi' },
];

const PROJECT_COLORS = ['#c26d3d', '#4f8a5b', '#b8862f', '#5b8fa8', '#a05a2c'];

const SHOP_SERVER_DIFF = `diff --git a/internal/server/server.go b/internal/server/server.go
index 3f2a1bc..9d4e7aa 100644
--- a/internal/server/server.go
+++ b/internal/server/server.go
@@ -12,6 +12,7 @@ import (
 	"encoding/json"
 	"net/http"
+	"time"
 	"superiu/internal/ratelimit"
 )
@@ -38,12 +39,25 @@ type Server struct {
 	cfg     Config
 	store   *Store
+	limiter *ratelimit.SlidingWindow
 }
 
 func NewServer(cfg Config) *Server {
-	return &Server{cfg: cfg, store: NewStore(cfg)}
+	limiter := ratelimit.NewSlidingWindow(5, time.Minute)
+	return &Server{
+		cfg:     cfg,
+		store:   NewStore(cfg),
+		limiter: limiter,
+	}
 }
@@ -71,6 +85,12 @@ func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
 	if err := decodeLogin(r); err != nil {
 		writeError(w, http.StatusBadRequest, err)
 		return
 	}
+	key := clientKey(r)
+	if !s.limiter.Allow(key) {
+		writeError(w, http.StatusTooManyRequests, ErrRateLimited)
+		return
+	}
 	s.authenticate(w, r)
 }
`;

const SHOP_TOKENS_DIFF = `diff --git a/cmd/projects/tokens.go b/cmd/projects/tokens.go
index 5c1d9f0..a2b7c41 100644
--- a/cmd/projects/tokens.go
+++ b/cmd/projects/tokens.go
@@ -21,10 +21,15 @@ func issueToken(projectID, name string) (Token, error) {
 	if name == "" {
 		return Token{}, errors.New("name is required")
 	}
-	raw := uuid.NewString()
+	raw, err := randomToken(32)
+	if err != nil {
+		return Token{}, err
+	}
 	tok := Token{
 		ProjectID: projectID,
 		Name:      name,
 		Hash:      hashToken(raw),
+		Rev:       1,
+		CreatedAt: time.Now().UTC(),
 	}
 	return tok, nil
 }
@@ -48,7 +53,12 @@ func revokeToken(projectID, tokenID string) error {
 	if tokenID == "" {
 		return errors.New("token id is required")
 	}
-	_, err := db.Exec("DELETE FROM tokens WHERE id = ?", tokenID)
+	_, err := db.Exec(
+		"UPDATE tokens SET revoked_at = ? WHERE project_id = ? AND id = ?",
+		time.Now().UTC(), projectID, tokenID,
+	)
 	return err
 }
`;

const SHOP_CONTEXT_DIFF = `diff --git a/docs/architecture/context-panel.md b/docs/architecture/context-panel.md
new file mode 100644
index 0000000..7e4a2b1
--- /dev/null
+++ b/docs/architecture/context-panel.md
@@ -0,0 +1,24 @@
+# Context Panel
+
+Context 面板集中展示项目级上下文，供主对话与 worker 线程共享。
+
+## 项目指令
+
+- 新线程启动时自动带入，不需要每次重复说明。
+- 由项目维护者更新，写入后立即生效。
+
+## 置顶文件
+
+- 线程优先读取置顶文件，避免重复搜索。
+- 仅保存相对路径引用，移除不会删除磁盘文件。
+
+## 项目记忆
+
+- 线程间共享，agent 可通过 remember 工具写入。
+- 编辑记忆必须携带 rev，冲突时返回 error 由前端刷新后重试。
+
+## 事件
+
+- 后端通过 SSE context 事件推送变更，前端收到后自动刷新当前项目。
`;

export class MockBridge implements ApiBridge {
  private projects: Project[] = [
    {
      id: 'p-shop',
      name: '商店',
      path: '/home/xkf/work/shop',
      machine: 'dev (ubuntu2604-xkf)',
      color: '#c26d3d',
      leadAgent: 'claude',
      leadModel: 'claude-sonnet-4',
      leadStatus: 'working',
    },
    {
      id: 'p-superiu',
      name: 'SuperIU',
      path: '/home/xkf/work/superiu',
      machine: '本机',
      color: '#10b981',
      leadAgent: 'codex',
      leadModel: 'gpt-5-codex',
      leadStatus: 'needs_input',
    },
    {
      id: 'p-infra',
      name: '基础设施',
      path: '/srv/infra',
      machine: 'prod (node-02)',
      color: '#f59e0b',
      leadAgent: 'pi',
      leadModel: 'pi-2.0',
      leadStatus: 'idle',
    },
  ];

  private threads: WorkerThread[] = [
    {
      id: 'w-101',
      projectId: 'p-shop',
      taskId: 't-1',
      title: '登录限流中间件',
      agent: 'claude',
      model: 'claude-sonnet-4',
      status: 'working',
      gtd: 'in_progress',
      stepDone: 3,
      stepTotal: 5,
      branch: 'feat/login-rate-limit',
      worktree: '.worktrees/w-101',
      contextPercent: 42,
      costUsd: 0.38,
      updatedAt: ago(2),
      unread: true,
      summary: '实现滑动窗口限流并接入登录处理器。',
    },
    {
      id: 'w-102',
      projectId: 'p-shop',
      taskId: 't-2',
      title: '共享记忆接口',
      agent: 'codex',
      model: 'gpt-5-codex',
      status: 'needs_input',
      gtd: 'inbox',
      stepDone: 2,
      stepTotal: 4,
      branch: 'feat/shared-memory',
      worktree: '.worktrees/w-102',
      contextPercent: 58,
      costUsd: 0.52,
      updatedAt: ago(8),
      unread: true,
      summary: '等待确认记忆冲突合并策略。',
    },
    {
      id: 'w-103',
      projectId: 'p-shop',
      taskId: 't-5',
      title: '限流单测补全',
      agent: 'pi',
      model: 'pi-2.0',
      status: 'done',
      gtd: 'done',
      stepDone: 4,
      stepTotal: 4,
      branch: 'test/rate-limit',
      worktree: '.worktrees/w-103',
      contextPercent: 21,
      costUsd: 0.14,
      updatedAt: ago(20),
      summary: '补全滑动窗口边界用例，全部通过。',
    },
    {
      id: 'w-104',
      projectId: 'p-shop',
      taskId: 't-3',
      title: '设置页骨架',
      agent: 'agy',
      model: 'agy-1.5',
      status: 'working',
      gtd: 'in_progress',
      stepDone: 1,
      stepTotal: 3,
      branch: 'feat/settings-skeleton',
      worktree: '.worktrees/w-104',
      contextPercent: 17,
      costUsd: 0.09,
      updatedAt: ago(1),
      summary: '搭建设置页布局与主题切换入口。',
    },
    {
      id: 'w-105',
      projectId: 'p-shop',
      taskId: 't-4',
      title: '定价页文案校对',
      agent: 'claude',
      model: 'claude-sonnet-4',
      status: 'idle',
      gtd: 'inbox',
      stepDone: 0,
      stepTotal: 2,
      branch: 'docs/pricing-copy',
      updatedAt: ago(35),
      summary: '等待开始，校对中英文定价页文案。',
    },
    {
      id: 'w-201',
      projectId: 'p-superiu',
      title: 'WebUI 左侧栏',
      agent: 'claude',
      model: 'claude-sonnet-4',
      status: 'working',
      gtd: 'in_progress',
      stepDone: 4,
      stepTotal: 6,
      branch: 'feat/webui-panels',
      worktree: '.worktrees/webui-panels',
      contextPercent: 36,
      costUsd: 0.41,
      updatedAt: ago(3),
      unread: true,
      summary: '项目树、GTD 过滤与新建项目表单。',
    },
    {
      id: 'w-202',
      projectId: 'p-superiu',
      title: 'WebUI 右侧面板',
      agent: 'codex',
      model: 'gpt-5-codex',
      status: 'working',
      gtd: 'in_progress',
      stepDone: 2,
      stepTotal: 5,
      branch: 'feat/webui-panels',
      worktree: '.worktrees/webui-panels',
      contextPercent: 44,
      costUsd: 0.33,
      updatedAt: ago(5),
      summary: '任务、Context 与 Diff 三个 Tab。',
    },
    {
      id: 'w-203',
      projectId: 'p-superiu',
      title: 'SSE 推送重连',
      agent: 'pi',
      model: 'pi-2.0',
      status: 'idle',
      gtd: 'inbox',
      stepDone: 0,
      stepTotal: 3,
      branch: 'fix/sse-reconnect',
      updatedAt: ago(46),
      summary: '处理 EventSource 断线重连与状态补偿。',
    },
    {
      id: 'w-301',
      projectId: 'p-infra',
      title: '部署脚本整理',
      agent: 'agy',
      model: 'agy-1.5',
      status: 'done',
      gtd: 'done',
      stepDone: 5,
      stepTotal: 5,
      branch: 'chore/deploy-scripts',
      updatedAt: ago(90),
      summary: '拆分部署脚本并补充回滚步骤。',
    },
    {
      id: 'w-302',
      projectId: 'p-infra',
      title: 'CI 缓存优化',
      agent: 'codex',
      model: 'gpt-5-codex',
      status: 'error',
      gtd: 'in_progress',
      stepDone: 1,
      stepTotal: 4,
      branch: 'chore/ci-cache',
      updatedAt: ago(15),
      unread: true,
      lastNote: '远程 runner 缺少缓存目录写权限',
      summary: '缓存命中率偏低，正在排查 runner 权限。',
    },
  ];

  private tasks: FeatureTask[] = [
    {
      id: 't-1',
      projectId: 'p-shop',
      title: '登录限流中间件',
      status: 'running',
      description: '为登录接口增加滑动窗口限流，单账号每分钟 5 次；补齐中间件单测并更新架构文档。',
      threadIds: ['w-101'],
      stepDone: 3,
      stepTotal: 5,
      updatedAt: ago(2),
    },
    {
      id: 't-2',
      projectId: 'p-shop',
      title: '共享记忆接口',
      status: 'review',
      description: '实现项目级共享记忆的读取、写入和 rev 冲突检测，并接入 Context 面板。',
      threadIds: ['w-102'],
      stepDone: 2,
      stepTotal: 4,
      updatedAt: ago(8),
    },
    {
      id: 't-3',
      projectId: 'p-shop',
      title: '设置页骨架',
      status: 'running',
      description: '搭建设置页布局、导航分组与主题切换入口，保持与主界面一致的视觉密度。',
      threadIds: ['w-104'],
      stepDone: 1,
      stepTotal: 3,
      updatedAt: ago(1),
    },
    {
      id: 't-4',
      projectId: 'p-shop',
      title: '定价页文案校对',
      status: 'todo',
      description: '校对中英文定价页文案，统一套餐名称和计费周期描述。',
      threadIds: ['w-105'],
      stepDone: 0,
      stepTotal: 2,
      updatedAt: ago(35),
    },
    {
      id: 't-5',
      projectId: 'p-shop',
      title: '限流单测补全',
      status: 'done',
      description: '补全滑动窗口限流的边界用例，覆盖并发与窗口滚动场景。',
      threadIds: ['w-103'],
      stepDone: 4,
      stepTotal: 4,
      updatedAt: ago(20),
    },
  ];

  private inbox: InboxItem[] = [
    {
      id: 'i-1',
      projectId: 'p-shop',
      threadId: 'w-102',
      threadTitle: '共享记忆接口',
      kind: 'question',
      title: '共享记忆冲突时采用哪种合并策略？',
      detail: '子线程检测到同一条记忆被主对话和 worker 同时修改，需要你拍板冲突处理方式。当前 rev 3。',
      options: ['按更新时间覆盖（LWW）', '主对话优先，子线程只追加', '先写入草稿，等待人工确认'],
      createdAt: ago(6),
    },
    {
      id: 'i-2',
      projectId: 'p-superiu',
      threadId: 'w-201',
      threadTitle: 'WebUI 左侧栏',
      kind: 'approval',
      title: '允许在本次改动中扩展前端类型吗？',
      detail: '左侧栏需要展示项目机器标签与 GTD 状态，是否允许在 web/src/api/types.ts 中补充可选字段？',
      options: ['允许，仅新增可选字段', '不改 types.ts，使用本地类型'],
      createdAt: ago(12),
    },
    {
      id: 'i-3',
      projectId: 'p-infra',
      threadId: 'w-302',
      threadTitle: 'CI 缓存优化',
      kind: 'permission',
      title: '部署脚本请求 sudo 执行 systemctl',
      detail: '脚本需要重启 superiu 服务以应用新配置，是否允许本次执行？',
      options: ['允许执行', '仅生成脚本，不实际执行'],
      createdAt: ago(25),
    },
  ];

  private contexts: Record<string, ContextData> = {
    'p-shop': {
      projectId: 'p-shop',
      instructions:
        '1. Go 代码统一走 gofmt\n2. 改动先跑单测再回报\n3. 不直接修改生产配置，先提 PR',
      notes: [
        {
          id: 'n-1',
          text: '登录限流采用滑动窗口，单账号每分钟 5 次',
          source: 'user',
          rev: 2,
          updatedAt: ago(60),
        },
        {
          id: 'n-2',
          text: '首页标题在深色模式下使用 colorlink 变量，禁止硬编码颜色',
          source: '主对话',
          rev: 1,
          updatedAt: ago(180),
        },
        {
          id: 'n-3',
          text: '共享记忆写入必须携带 rev，冲突时返回 error 由前端刷新后重试',
          source: '子线程 · 共享记忆接口',
          rev: 3,
          updatedAt: ago(20),
        },
        {
          id: 'n-4',
          text: '发布前必须跑全量单测与 go vet',
          source: 'user',
          rev: 1,
          updatedAt: ago(1440),
        },
      ],
      files: [
        {
          path: 'AGENTS.md',
          pinned: true,
          addedBy: 'user',
          size: 2048,
          preview: '# 开发与发版规范\n- 特性开发在独立 worktree 分支进行\n- 发版只在 master 上操作',
        },
        {
          path: 'docs/architecture/context-panel.md',
          pinned: true,
          addedBy: '主对话',
          size: 5120,
          preview: '# Context Panel\n项目指令、置顶文件与共享记忆，供主对话和 worker 线程共享。',
        },
        {
          path: 'internal/server/server.go',
          pinned: false,
          addedBy: 'user',
          size: 18432,
        },
        {
          path: 'cmd/projects/tokens.go',
          pinned: false,
          addedBy: '子线程 · 共享记忆接口',
          size: 7168,
        },
      ],
    },
    'p-superiu': {
      projectId: 'p-superiu',
      instructions: '1. 前端只写 React + TypeScript + 纯 CSS\n2. 不修改 web/src/api/types.ts\n3. 组件必须兼容浅色与深色主题',
      notes: [
        {
          id: 'n-201',
          text: 'WebUI 审美对标 Alma 桌面端：紧凑、低饱和、细分隔线',
          source: '主对话',
          rev: 1,
          updatedAt: ago(45),
        },
        {
          id: 'n-202',
          text: '所有样式通过 var(--siu-*, fallback) 消费主题变量',
          source: 'user',
          rev: 2,
          updatedAt: ago(30),
        },
      ],
      files: [
        {
          path: 'web/src/api/types.ts',
          pinned: true,
          addedBy: 'user',
          size: 7314,
          preview: 'export interface ApiBridge {\n  getBootstrap(): Promise<BootstrapData>;',
        },
        {
          path: 'AGENTS.md',
          pinned: false,
          addedBy: 'user',
          size: 2048,
        },
      ],
    },
    'p-infra': {
      projectId: 'p-infra',
      instructions: '1. 生产变更必须先 dry-run\n2. 服务重启前确认无进行中的发布窗口',
      notes: [
        {
          id: 'n-301',
          text: '部署脚本统一放在 scripts/deploy 目录，回滚脚本与发布脚本同目录',
          source: '子线程 · 部署脚本整理',
          rev: 1,
          updatedAt: ago(120),
        },
      ],
      files: [
        {
          path: 'scripts/deploy/release.sh',
          pinned: true,
          addedBy: '主对话',
          size: 4096,
        },
      ],
    },
  };

  private diffs: Record<string, GitStatus> = {
    'p-shop': {
      branch: 'feat/login-rate-limit',
      ahead: 2,
      behind: 1,
      files: [
        {
          path: 'internal/server/server.go',
          status: 'M',
          additions: 24,
          deletions: 4,
          diff: SHOP_SERVER_DIFF,
        },
        {
          path: 'cmd/projects/tokens.go',
          status: 'M',
          additions: 12,
          deletions: 3,
          diff: SHOP_TOKENS_DIFF,
        },
        {
          path: 'docs/architecture/context-panel.md',
          status: 'A',
          additions: 24,
          deletions: 0,
          diff: SHOP_CONTEXT_DIFF,
        },
      ],
    },
    'p-superiu': {
      branch: 'feat/webui-panels',
      ahead: 3,
      behind: 0,
      files: [],
    },
    'p-infra': {
      branch: 'main',
      ahead: 0,
      behind: 2,
      files: [],
    },
  };

  private messages: Record<string, ChatMessage[]> = {};
  private handlers = new Set<(ev: PushEvent) => void>();
  private nextTaskSeq = 6;
  private connection = { ok: true, label: 'dev · 已连接', serverName: 'superiu-preview' };

  private emit(ev: PushEvent) {
    for (const handler of Array.from(this.handlers)) {
      try {
        handler(ev);
      } catch {
        // ignore subscriber errors in mock bridge
      }
    }
  }

  private ensureContext(projectId: string): ContextData {
    let ctx = this.contexts[projectId];
    if (!ctx) {
      ctx = { projectId, instructions: '', notes: [], files: [] };
      this.contexts[projectId] = ctx;
    }
    return ctx;
  }

  private messagesFor(projectId: string, threadId?: string): ChatMessage[] {
    const key = `${projectId}:${threadId ?? 'main'}`;
    const existing = this.messages[key];
    if (existing) return existing;
    const thread = threadId ? this.threads.find((t) => t.id === threadId) : undefined;
    const project = this.projects.find((p) => p.id === projectId);
    const seed: ChatMessage[] = [
      {
        id: `seed-${key}-1`,
        role: 'user',
        createdAt: ago(12),
        parts: [
          {
            type: 'text',
            text: thread ? `请推进「${thread.title}」，完成后回报结果。` : '先把当前需求拆一下，主对话来拆。',
          },
        ],
      },
      {
        id: `seed-${key}-2`,
        role: 'assistant',
        authorLabel: 'SuperIU',
        agent: thread?.agent ?? project?.leadAgent ?? 'claude',
        model: thread?.model ?? project?.leadModel,
        createdAt: ago(11),
        parts: [
          {
            type: 'text',
            text: thread
              ? `已收到，正在处理「${thread.title}」。`
              : '主对话已就绪，已派发当前进行中的任务。',
          },
        ],
      },
    ];
    this.messages[key] = seed;
    return seed;
  }

  peekProject(projectId: string): Project | undefined {
    return this.projects.find((p) => p.id === projectId);
  }

  peekThread(threadId?: string): WorkerThread | undefined {
    if (!threadId) return undefined;
    return this.threads.find((t) => t.id === threadId);
  }

  async getBootstrap(): Promise<BootstrapData> {
    await delay(15);
    return clone({
      projects: this.projects,
      activeProjectId: this.projects[0]?.id ?? 'p-shop',
      threads: this.threads,
      tasks: this.tasks,
      inbox: this.inbox,
      models: MODELS,
      connection: this.connection,
    });
  }

  async getMessages(params: GetMessagesParams): Promise<GetMessagesResult> {
    await delay(20);
    const messages = this.messagesFor(params.projectId, params.threadId);
    const limit = params.limit ?? 50;
    const project = this.projects.find((p) => p.id === params.projectId);
    const thread = params.threadId ? this.threads.find((t) => t.id === params.threadId) : undefined;
    return clone({
      messages: messages.slice(-limit),
      hasMore: messages.length > limit,
      title: thread?.title ?? `${project?.name ?? '项目'} · 主对话`,
    });
  }

  async getWorkerDetail(params: { threadId: string }): Promise<WorkerDetail> {
    await delay(30);
    const thread = this.threads.find((t) => t.id === params.threadId);
    if (!thread) throw new Error('线程不存在');
    const messages = this.messagesFor(thread.projectId, thread.id);
    const todos: StepItem[] =
      thread.steps ??
      Array.from({ length: thread.stepTotal ?? 0 }, (_, i) => ({
        text: `步骤 ${i + 1}`,
        done: i < (thread.stepDone ?? 0),
      }));
    return clone({
      thread,
      messages,
      git: this.diffs[thread.projectId],
      todos,
    });
  }

  async getTaskDetail(params: { taskId: string }): Promise<{ task: FeatureTask; threads: WorkerThread[]; diff: DiffFile[] }> {
    await delay(35);
    const task = this.tasks.find((t) => t.id === params.taskId);
    if (!task) throw new Error('任务不存在');
    const threads = task.threadIds
      .map((id) => this.threads.find((t) => t.id === id))
      .filter((t): t is WorkerThread => Boolean(t));
    return clone({
      task,
      threads,
      diff: this.diffs[task.projectId]?.files ?? [],
    });
  }

  async getContext(params: { projectId: string }): Promise<ContextData> {
    await delay(30);
    return clone(this.ensureContext(params.projectId));
  }

  async getProjectDiff(params: { projectId: string }): Promise<GitStatus> {
    await delay(35);
    return clone(this.diffs[params.projectId] ?? { branch: 'main', ahead: 0, behind: 0, files: [] });
  }

  async sendMessage(params: SendMessageParams): Promise<{ ok: boolean; message?: ChatMessage }> {
    await delay(30);
    const text = params.text.trim();
    if (!text) return { ok: false };
    const key = `${params.projectId}:${params.threadId ?? 'main'}`;
    const list = this.messagesFor(params.projectId, params.threadId);
    const message: ChatMessage = {
      id: `m-${Date.now()}`,
      role: 'user',
      createdAt: new Date().toISOString(),
      parts: [{ type: 'text', text }],
    };
    list.push(message);
    this.messages[key] = list;
    this.emit({ type: 'messages', projectId: params.projectId, threadId: params.threadId, messages: clone(list) });
    return { ok: true, message: clone(message) };
  }

  async interrupt(params: { threadId?: string; projectId: string }): Promise<{ ok: boolean }> {
    await delay(20);
    if (params.threadId) {
      const thread = this.threads.find((t) => t.id === params.threadId);
      if (thread && thread.status === 'working') {
        thread.status = 'idle';
        thread.updatedAt = ago(0);
        this.emit({ type: 'threads' });
      }
    }
    return { ok: true };
  }

  async answerInbox(params: { inboxId: string; optionIndex?: number; text?: string }): Promise<{ ok: boolean }> {
    await delay(40);
    const idx = this.inbox.findIndex((item) => item.id === params.inboxId);
    if (idx < 0) return { ok: false };
    const item = this.inbox[idx];
    if (params.optionIndex !== undefined) {
      if (item.options && (params.optionIndex < 0 || params.optionIndex >= item.options.length)) {
        return { ok: false };
      }
    }
    if (params.optionIndex === undefined && !(params.text && params.text.trim())) {
      return { ok: false };
    }
    this.inbox.splice(idx, 1);
    this.emit({ type: 'inbox', items: clone(this.inbox) });
    return { ok: true };
  }

  async createTask(params: { projectId: string; title: string; description?: string }): Promise<FeatureTask> {
    await delay(40);
    const title = params.title.trim();
    if (!title) throw new Error('需求标题不能为空');
    const task: FeatureTask = {
      id: `t-${this.nextTaskSeq++}`,
      projectId: params.projectId,
      title,
      status: 'todo',
      description: params.description?.trim() || undefined,
      threadIds: [],
      stepDone: 0,
      stepTotal: 3,
      updatedAt: ago(0),
    };
    this.tasks.push(task);
    this.emit({ type: 'tasks' });
    return clone(task);
  }

  async updateTaskStatus(params: { taskId: string; status: TaskStatus }): Promise<{ ok: boolean }> {
    await delay(35);
    const task = this.tasks.find((t) => t.id === params.taskId);
    if (!task) return { ok: false };
    task.status = params.status;
    task.updatedAt = ago(0);
    this.emit({ type: 'tasks' });
    return { ok: true };
  }

  async remember(params: { projectId: string; text: string }): Promise<{ ok: boolean; note?: MemoryNote }> {
    await delay(35);
    const text = params.text.trim();
    if (!text) return { ok: false };
    const ctx = this.ensureContext(params.projectId);
    const now = ago(0);
    const note: MemoryNote = {
      id: `n-${Date.now()}-${Math.floor(Math.random() * 1000)}`,
      text,
      source: 'user',
      rev: 1,
      createdAt: now,
      updatedAt: now,
    };
    ctx.notes.unshift(note);
    this.emit({ type: 'context', projectId: params.projectId });
    return { ok: true, note: clone(note) };
  }

  async editMemory(params: {
    projectId: string;
    id: string;
    text: string;
    rev: number;
  }): Promise<{ ok: boolean; note?: MemoryNote; error?: string }> {
    await delay(35);
    const ctx = this.ensureContext(params.projectId);
    const note = ctx.notes.find((n) => n.id === params.id);
    if (!note) return { ok: false, error: '记忆不存在，可能已被删除' };
    if (note.rev !== params.rev) {
      return {
        ok: false,
        error: `版本冲突：记忆已被更新（当前 rev ${note.rev}），已刷新，请重试`,
      };
    }
    const text = params.text.trim();
    if (!text) return { ok: false, error: '记忆内容不能为空' };
    note.text = text;
    note.rev += 1;
    note.updatedAt = ago(0);
    this.emit({ type: 'context', projectId: params.projectId });
    return { ok: true, note: clone(note) };
  }

  async setPinnedFile(params: { projectId: string; path: string; pinned: boolean }): Promise<{ ok: boolean }> {
    await delay(30);
    const ctx = this.ensureContext(params.projectId);
    const file = ctx.files.find((f) => f.path === params.path);
    if (!file) return { ok: false };
    file.pinned = params.pinned;
    this.emit({ type: 'context', projectId: params.projectId });
    return { ok: true };
  }

  async addContextFile(params: { projectId: string; path: string }): Promise<{ ok: boolean }> {
    await delay(35);
    const path = params.path.trim();
    if (!path) return { ok: false };
    const ctx = this.ensureContext(params.projectId);
    if (ctx.files.some((f) => f.path === path)) return { ok: true };
    const file: ContextFile = {
      path,
      pinned: false,
      addedBy: 'user',
      size: Math.max(512, path.length * 137),
    };
    ctx.files.push(file);
    this.emit({ type: 'context', projectId: params.projectId });
    return { ok: true };
  }

  async removeContextFile(params: { projectId: string; path: string }): Promise<{ ok: boolean }> {
    await delay(30);
    const ctx = this.ensureContext(params.projectId);
    ctx.files = ctx.files.filter((f) => f.path !== params.path);
    this.emit({ type: 'context', projectId: params.projectId });
    return { ok: true };
  }

  async createProject(params: {
    name: string;
    path: string;
    machine?: string;
    leadAgent?: string;
    leadModel?: string;
  }): Promise<Project> {
    await delay(50);
    const name = params.name.trim();
    const path = params.path.trim();
    if (!name || !path) throw new Error('项目名称和路径不能为空');
    const project: Project = {
      id: `p-${Date.now()}`,
      name,
      path,
      machine: params.machine?.trim() || '本机',
      color: PROJECT_COLORS[this.projects.length % PROJECT_COLORS.length],
      leadAgent: params.leadAgent || 'claude',
      leadModel: params.leadModel || 'claude-sonnet-4',
      leadStatus: 'idle',
    };
    this.projects.push(project);
    this.ensureContext(project.id);
    this.diffs[project.id] = { branch: 'main', ahead: 0, behind: 0, files: [] };
    this.emit({ type: 'snapshot' });
    return clone(project);
  }

  async setLead(params: { projectId: string; agent?: string; model?: string }): Promise<{ ok: boolean }> {
    await delay(25);
    const project = this.projects.find((p) => p.id === params.projectId);
    if (!project) return { ok: false };
    if (params.agent) project.leadAgent = params.agent;
    if (params.model) project.leadModel = params.model;
    this.emit({ type: 'snapshot' });
    return { ok: true };
  }

  async setRightPanel(params: { width?: number; open?: boolean }): Promise<{ ok: boolean }> {
    await delay(10);
    void params;
    return { ok: true };
  }

  onEvent(handler: (ev: PushEvent) => void): () => void {
    this.handlers.add(handler);
    return () => {
      this.handlers.delete(handler);
    };
  }
}

type PreviewView = 'chat' | 'inbox' | 'board';

interface PreviewParams {
  view: PreviewView;
  tab: RightPanelTab;
  theme: 'light' | 'dark';
}

function readParams(): PreviewParams {
  if (typeof window === 'undefined') {
    return { view: 'chat', tab: 'tasks', theme: 'light' };
  }
  const sp = new URLSearchParams(window.location.search);
  const viewRaw = sp.get('view');
  const tabRaw = sp.get('tab');
  const themeRaw = sp.get('theme');
  return {
    view: viewRaw === 'inbox' || viewRaw === 'board' ? viewRaw : 'chat',
    tab: tabRaw === 'context' || tabRaw === 'diff' ? tabRaw : 'tasks',
    theme: themeRaw === 'dark' ? 'dark' : 'light',
  };
}

function ChatPlaceholder({
  bridge,
  projectId,
  threadId,
  theme,
  onToggleTheme,
}: {
  bridge: MockBridge;
  projectId: string;
  threadId?: string;
  theme: 'light' | 'dark';
  onToggleTheme: () => void;
}) {
  const project = bridge.peekProject(projectId);
  const thread = bridge.peekThread(threadId);
  const agent = thread?.agent ?? project?.leadAgent ?? 'claude';
  const model = thread?.model ?? project?.leadModel ?? '—';
  const status = thread?.status ?? project?.leadStatus ?? 'idle';

  return (
    <div className="siu-chat-preview">
      <header className="siu-chat-preview-head">
        <div className="siu-chat-crumb">
          <span className="siu-chat-crumb-project">{project?.name ?? projectId}</span>
          <span className="siu-chat-crumb-sep">/</span>
          <span className="siu-chat-crumb-thread">{thread?.title ?? '主对话'}</span>
        </div>
        <div className="siu-chat-preview-actions">
          <span className="siu-preview-pill">预览 · 聊天区占位</span>
          <button type="button" className="siu-btn siu-btn-sm" onClick={onToggleTheme}>
            {theme === 'dark' ? '切换浅色' : '切换深色'}
          </button>
        </div>
      </header>
      <div className="siu-chat-preview-body">
        <div className="siu-chat-card">
          <div className="siu-chat-card-head">
            <AgentIcon agent={agent} size="md" />
            <div>
              <div className="siu-chat-card-title">{thread?.title ?? '主对话'}</div>
              <div className="siu-chat-card-sub">
                {project?.name ?? projectId} · {thread ? 'Worker 线程' : 'Lead 主对话'}
              </div>
            </div>
          </div>

          <div className="siu-chat-meta-grid">
            <div className="siu-chat-meta-item is-wide">
              <span className="siu-chat-meta-label">当前选中（project / thread）</span>
              <span className="siu-chat-meta-value is-mono">
                {projectId} / {threadId ?? 'main'}
              </span>
            </div>
            <div className="siu-chat-meta-item">
              <span className="siu-chat-meta-label">项目</span>
              <span className="siu-chat-meta-value">{project?.name ?? '未知项目'}</span>
            </div>
            <div className="siu-chat-meta-item">
              <span className="siu-chat-meta-label">机器</span>
              <span className="siu-chat-meta-value">{project?.machine ?? '本机'}</span>
            </div>
            <div className="siu-chat-meta-item">
              <span className="siu-chat-meta-label">Agent / 模型</span>
              <span className="siu-chat-meta-value is-mono">
                {agent} · {model}
              </span>
            </div>
            <div className="siu-chat-meta-item">
              <span className="siu-chat-meta-label">状态</span>
              <span className="siu-chat-meta-value">{statusLabel(status)}</span>
            </div>
            {thread && (
              <>
                <div className="siu-chat-meta-item">
                  <span className="siu-chat-meta-label">分支</span>
                  <span className="siu-chat-meta-value is-mono">{thread.branch ?? '—'}</span>
                </div>
                <div className="siu-chat-meta-item">
                  <span className="siu-chat-meta-label">进度</span>
                  <span className="siu-chat-meta-value">
                    {thread.stepDone ?? 0}/{thread.stepTotal ?? 0}
                  </span>
                </div>
              </>
            )}
            <div className="siu-chat-meta-item">
              <span className="siu-chat-meta-label">最近更新</span>
              <span className="siu-chat-meta-value">
                {formatRelative(thread?.updatedAt) || '—'}
              </span>
            </div>
            <div className="siu-chat-meta-item">
              <span className="siu-chat-meta-label">路径</span>
              <span className="siu-chat-meta-value is-mono" title={project?.path}>
                {project?.path ?? '—'}
              </span>
            </div>
          </div>

          <p className="siu-chat-placeholder-note">
            这是预览占位聊天区：本分支只实现左侧栏（项目树 + GTD 过滤）、右侧面板（任务 / Context /
            Diff）、需求看板与集中拍板 Inbox。真实聊天消息由 WebUI Chat 分支接入。
          </p>
        </div>
      </div>
    </div>
  );
}

export function PreviewApp() {
  const initial = useMemo(readParams, []);
  const bridge = useMemo(() => new MockBridge(), []);
  const [view, setView] = useState<PreviewView>(initial.view);
  const [tab, setTab] = useState<RightPanelTab>(initial.tab);
  const [theme, setTheme] = useState<'light' | 'dark'>(initial.theme);
  const [activeProjectId, setActiveProjectId] = useState('p-shop');
  const [activeThreadId, setActiveThreadId] = useState<string | undefined>(undefined);

  useEffect(() => {
    const root = document.documentElement;
    root.dataset.theme = theme;
    root.style.setProperty('color-scheme', theme);
  }, [theme]);

  useEffect(() => {
    const sp = new URLSearchParams(window.location.search);
    sp.set('view', view);
    sp.set('tab', tab);
    sp.set('theme', theme);
    window.history.replaceState(null, '', `${window.location.pathname}?${sp.toString()}`);
  }, [view, tab, theme]);

  const openThread = (projectId: string, threadId?: string) => {
    if (projectId) setActiveProjectId(projectId);
    else if (threadId) {
      const t = bridge.peekThread(threadId);
      if (t) setActiveProjectId(t.projectId);
    }
    setActiveThreadId(threadId);
    setView('chat');
  };

  return (
    <div className="siu-preview-root" data-theme={theme}>
      <Sidebar
        activeProjectId={activeProjectId}
        activeThreadId={activeThreadId}
        view={view}
        onSelectChat={(projectId, threadId) => openThread(projectId, threadId)}
        onSelectView={(next) => setView(next)}
        bridge={bridge}
      />
      <main className="siu-preview-main">
        {view === 'inbox' ? (
          <Inbox bridge={bridge} onOpenThread={(projectId, threadId) => openThread(projectId, threadId)} />
        ) : view === 'board' ? (
          <BoardView
            projectId={activeProjectId}
            bridge={bridge}
            onOpenThread={(threadId) => {
              const t = bridge.peekThread(threadId);
              openThread(t?.projectId ?? activeProjectId, threadId);
            }}
            onOpenTask={() => setTab('tasks')}
          />
        ) : (
          <ChatPlaceholder
            bridge={bridge}
            projectId={activeProjectId}
            threadId={activeThreadId}
            theme={theme}
            onToggleTheme={() => setTheme((t) => (t === 'dark' ? 'light' : 'dark'))}
          />
        )}
      </main>
      <aside className="siu-preview-right">
        <RightPanel
          projectId={activeProjectId}
          threadId={activeThreadId}
          tab={tab}
          onTabChange={(next) => setTab(next)}
          onOpenThread={(threadId) => {
            const t = bridge.peekThread(threadId);
            openThread(t?.projectId ?? activeProjectId, threadId);
          }}
          bridge={bridge}
        />
      </aside>
    </div>
  );
}

export default PreviewApp;

if (typeof document !== 'undefined') {
  const mount = () => {
    const el = document.getElementById('app') ?? document.getElementById('root');
    if (!el) return;
    createRoot(el).render(<PreviewApp />);
  };
  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', mount, { once: true });
  } else {
    mount();
  }
}
