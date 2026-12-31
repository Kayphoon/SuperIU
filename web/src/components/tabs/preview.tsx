import * as React from 'react';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { createRoot } from 'react-dom/client';
import type {
  ApiBridge,
  BootstrapData,
  ChatMessage,
  ContextData,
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
import { ThreadTabs, tabKeyOf, useOpenTabs } from './index';
import type { OpenTab } from './index';

function delay(ms = 25): Promise<void> {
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
  { id: 'gpt-5-codex', label: 'GPT-5 Codex', group: 'OpenAI' },
  { id: 'agy-1.5', label: 'Agy 1.5', group: 'Antigravity' },
  { id: 'pi-2.0', label: 'Pi 2.0', group: 'Pi' },
];

const SAMPLE_DIFF = `diff --git a/web/src/components/tabs/ThreadTabs.tsx b/web/src/components/tabs/ThreadTabs.tsx
index 1a2b3c4..5d6e7f8 100644
--- a/web/src/components/tabs/ThreadTabs.tsx
+++ b/web/src/components/tabs/ThreadTabs.tsx
@@ -1,4 +1,5 @@
 import * as React from 'react';
+import { useOpenTabs } from './useOpenTabs';
 
 export function ThreadTabs() {
-  return null;
+  return <div className="siu-thread-tabs" />;
 }
`;

export class MockBridge implements ApiBridge {
  private projects: Project[] = [
    {
      id: 'p-shop',
      name: '商店',
      path: '/home/xkf/work/shop',
      machine: 'dev (ubuntu2604-xkf)',
      color: '#8b7cf6',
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
      leadStatus: 'working',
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
      summary: '等待确认记忆冲突合并策略。',
    },
    {
      id: 'w-103',
      projectId: 'p-shop',
      taskId: 't-1',
      title: '限流单测补全',
      agent: 'pi',
      model: 'pi-2.0',
      status: 'done',
      gtd: 'done',
      stepDone: 4,
      stepTotal: 4,
      branch: 'test/rate-limit',
      updatedAt: ago(20),
      summary: '补全滑动窗口边界用例，全部通过。',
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
      summary: '项目树、GTD 过滤与新建项目表单。',
    },
    {
      id: 'w-202',
      projectId: 'p-superiu',
      title: 'WebUI 右侧面板',
      agent: 'codex',
      model: 'gpt-5-codex',
      status: 'idle',
      gtd: 'inbox',
      stepDone: 2,
      stepTotal: 5,
      branch: 'feat/webui-panels',
      updatedAt: ago(6),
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
      updatedAt: ago(40),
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
      summary: '缓存命中率偏低，正在排查 runner 权限。',
    },
  ];

  private tasks: FeatureTask[] = [
    {
      id: 't-1',
      projectId: 'p-shop',
      title: '登录限流中间件',
      status: 'running',
      description: '为登录接口增加滑动窗口限流。',
      threadIds: ['w-101', 'w-103'],
      stepDone: 3,
      stepTotal: 5,
      updatedAt: ago(2),
    },
    {
      id: 't-2',
      projectId: 'p-shop',
      title: '共享记忆接口',
      status: 'review',
      description: '实现项目级共享记忆的读写与 rev 冲突检测。',
      threadIds: ['w-102'],
      stepDone: 2,
      stepTotal: 4,
      updatedAt: ago(8),
    },
    {
      id: 't-3',
      projectId: 'p-superiu',
      title: 'WebUI 标签页栏',
      status: 'running',
      description: 'Alma 风格顶部多会话标签页栏。',
      threadIds: ['w-201'],
      stepDone: 4,
      stepTotal: 6,
      updatedAt: ago(3),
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
      detail: '子线程检测到同一条记忆被同时修改，需要拍板冲突处理方式。',
      options: ['按更新时间覆盖（LWW）', '主对话优先，子线程只追加'],
      createdAt: ago(6),
    },
    {
      id: 'i-2',
      projectId: 'p-infra',
      threadId: 'w-302',
      threadTitle: 'CI 缓存优化',
      kind: 'permission',
      title: '部署脚本请求 sudo 执行 systemctl',
      detail: '脚本需要重启 superiu 服务以应用新配置。',
      options: ['允许执行', '仅生成脚本'],
      createdAt: ago(25),
    },
  ];

  private contexts: Record<string, ContextData> = {
    'p-shop': {
      projectId: 'p-shop',
      instructions: '1. Go 代码统一走 gofmt\n2. 改动先跑单测再回报',
      notes: [
        { id: 'n-1', text: '登录限流采用滑动窗口，单账号每分钟 5 次', source: 'user', rev: 2, updatedAt: ago(60) },
        { id: 'n-2', text: '首页标题在深色模式下使用 colorlink 变量', source: '主对话', rev: 1, updatedAt: ago(180) },
      ],
      files: [
        { path: 'AGENTS.md', pinned: true, addedBy: 'user', size: 2048 },
        { path: 'internal/server/server.go', pinned: false, addedBy: 'user', size: 18432 },
      ],
    },
    'p-superiu': {
      projectId: 'p-superiu',
      instructions: '1. 组件兼容浅色与深色主题\n2. 不修改 web/src/api/types.ts',
      notes: [{ id: 'n-201', text: 'WebUI 审美对标 Alma 桌面端', source: '主对话', rev: 1, updatedAt: ago(45) }],
      files: [{ path: 'web/src/api/types.ts', pinned: true, addedBy: 'user', size: 7314 }],
    },
    'p-infra': {
      projectId: 'p-infra',
      instructions: '1. 生产变更必须先 dry-run',
      notes: [{ id: 'n-301', text: '部署脚本统一放在 scripts/deploy 目录', source: '子线程', rev: 1, updatedAt: ago(120) }],
      files: [],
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
          diff: SAMPLE_DIFF,
        },
      ],
    },
    'p-superiu': { branch: 'feat/webui-tabs', ahead: 1, behind: 0, files: [] },
    'p-infra': { branch: 'main', ahead: 0, behind: 2, files: [] },
  };

  private messages: Record<string, ChatMessage[]> = {};
  private handlers = new Set<(ev: PushEvent) => void>();
  private nextTaskSeq = 4;
  private connection = { ok: true, label: 'dev · 已连接', serverName: 'superiu-preview' };

  peekThreads(): WorkerThread[] {
    return this.threads;
  }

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
        parts: [{ type: 'text', text: thread ? `请推进「${thread.title}」。` : '先拆一下当前需求。' }],
      },
      {
        id: `seed-${key}-2`,
        role: 'assistant',
        authorLabel: 'SuperIU',
        agent: thread?.agent ?? project?.leadAgent ?? 'claude',
        model: thread?.model ?? project?.leadModel,
        createdAt: ago(11),
        parts: [{ type: 'text', text: thread ? `已收到，正在处理「${thread.title}」。` : '主对话已就绪。' }],
      },
    ];
    this.messages[key] = seed;
    return seed;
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
    await delay(25);
    const thread = this.threads.find((t) => t.id === params.threadId);
    if (!thread) throw new Error('线程不存在');
    const todos: StepItem[] = Array.from({ length: thread.stepTotal ?? 0 }, (_, i) => ({
      text: `步骤 ${i + 1}`,
      done: i < (thread.stepDone ?? 0),
    }));
    return clone({
      thread,
      messages: this.messagesFor(thread.projectId, thread.id),
      git: this.diffs[thread.projectId],
      todos,
    });
  }

  async getTaskDetail(params: {
    taskId: string;
  }): Promise<{ task: FeatureTask; threads: WorkerThread[]; diff: DiffFile[] }> {
    await delay(25);
    const task = this.tasks.find((t) => t.id === params.taskId);
    if (!task) throw new Error('任务不存在');
    const threads = task.threadIds
      .map((id) => this.threads.find((t) => t.id === id))
      .filter((t): t is WorkerThread => Boolean(t));
    return clone({ task, threads, diff: this.diffs[task.projectId]?.files ?? [] });
  }

  async getContext(params: { projectId: string }): Promise<ContextData> {
    await delay(20);
    return clone(this.ensureContext(params.projectId));
  }

  async getProjectDiff(params: { projectId: string }): Promise<GitStatus> {
    await delay(20);
    return clone(this.diffs[params.projectId] ?? { branch: 'main', ahead: 0, behind: 0, files: [] });
  }

  async sendMessage(params: SendMessageParams): Promise<{ ok: boolean; message?: ChatMessage }> {
    await delay(20);
    const text = params.text.trim();
    if (!text) return { ok: false };
    const list = this.messagesFor(params.projectId, params.threadId);
    const message: ChatMessage = {
      id: `m-${Date.now()}`,
      role: 'user',
      createdAt: ago(0),
      parts: [{ type: 'text', text }],
    };
    list.push(message);
    this.messages[`${params.projectId}:${params.threadId ?? 'main'}`] = list;
    this.emit({ type: 'messages', projectId: params.projectId, threadId: params.threadId, messages: clone(list) });
    return { ok: true, message: clone(message) };
  }

  async interrupt(params: { threadId?: string; projectId: string }): Promise<{ ok: boolean }> {
    await delay(15);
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
    await delay(20);
    const idx = this.inbox.findIndex((item) => item.id === params.inboxId);
    if (idx < 0) return { ok: false };
    if (params.optionIndex === undefined && !(params.text && params.text.trim())) return { ok: false };
    this.inbox.splice(idx, 1);
    this.emit({ type: 'inbox', items: clone(this.inbox) });
    return { ok: true };
  }

  async createTask(params: { projectId: string; title: string; description?: string }): Promise<FeatureTask> {
    await delay(25);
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
      stepTotal: 2,
      updatedAt: ago(0),
    };
    this.tasks.push(task);
    this.emit({ type: 'tasks' });
    return clone(task);
  }

  async updateTaskStatus(params: { taskId: string; status: TaskStatus }): Promise<{ ok: boolean }> {
    await delay(20);
    const task = this.tasks.find((t) => t.id === params.taskId);
    if (!task) return { ok: false };
    task.status = params.status;
    task.updatedAt = ago(0);
    this.emit({ type: 'tasks' });
    return { ok: true };
  }

  async remember(params: { projectId: string; text: string }): Promise<{ ok: boolean; note?: MemoryNote }> {
    await delay(20);
    const text = params.text.trim();
    if (!text) return { ok: false };
    const ctx = this.ensureContext(params.projectId);
    const note: MemoryNote = {
      id: `n-${Date.now()}`,
      text,
      source: 'user',
      rev: 1,
      createdAt: ago(0),
      updatedAt: ago(0),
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
    await delay(20);
    const ctx = this.ensureContext(params.projectId);
    const note = ctx.notes.find((n) => n.id === params.id);
    if (!note) return { ok: false, error: '记忆不存在' };
    if (note.rev !== params.rev) {
      return { ok: false, error: `版本冲突：当前 rev ${note.rev}` };
    }
    note.text = params.text.trim() || note.text;
    note.rev += 1;
    note.updatedAt = ago(0);
    this.emit({ type: 'context', projectId: params.projectId });
    return { ok: true, note: clone(note) };
  }

  async setPinnedFile(params: { projectId: string; path: string; pinned: boolean }): Promise<{ ok: boolean }> {
    await delay(15);
    const ctx = this.ensureContext(params.projectId);
    const file = ctx.files.find((f) => f.path === params.path);
    if (!file) return { ok: false };
    file.pinned = params.pinned;
    this.emit({ type: 'context', projectId: params.projectId });
    return { ok: true };
  }

  async addContextFile(params: { projectId: string; path: string }): Promise<{ ok: boolean }> {
    await delay(15);
    const path = params.path.trim();
    if (!path) return { ok: false };
    const ctx = this.ensureContext(params.projectId);
    if (!ctx.files.some((f) => f.path === path)) {
      ctx.files.push({ path, pinned: false, addedBy: 'user', size: 1024 });
    }
    this.emit({ type: 'context', projectId: params.projectId });
    return { ok: true };
  }

  async removeContextFile(params: { projectId: string; path: string }): Promise<{ ok: boolean }> {
    await delay(15);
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
    await delay(20);
    const name = params.name.trim();
    const path = params.path.trim();
    if (!name || !path) throw new Error('项目名称和路径不能为空');
    const project: Project = {
      id: `p-${Date.now()}`,
      name,
      path,
      machine: params.machine?.trim() || '本机',
      color: '#8b7cf6',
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
    await delay(15);
    const project = this.projects.find((p) => p.id === params.projectId);
    if (!project) return { ok: false };
    if (params.agent) project.leadAgent = params.agent;
    if (params.model) project.leadModel = params.model;
    this.emit({ type: 'snapshot' });
    return { ok: true };
  }

  async setRightPanel(params: { width?: number; open?: boolean }): Promise<{ ok: boolean }> {
    await delay(5);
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

interface SeedTabSpec {
  projectId: string;
  threadId?: string;
  title: string;
  agent?: string;
}

const SEED_TAB_SPECS: SeedTabSpec[] = [
  { projectId: 'p-shop', title: '商店 · 主对话', agent: 'claude' },
  { projectId: 'p-shop', threadId: 'w-101', title: '登录限流中间件', agent: 'claude' },
  { projectId: 'p-shop', threadId: 'w-102', title: '共享记忆接口', agent: 'codex' },
  { projectId: 'p-superiu', title: 'SuperIU · 主对话', agent: 'codex' },
  { projectId: 'p-superiu', threadId: 'w-201', title: 'WebUI 左侧栏', agent: 'claude' },
  { projectId: 'p-superiu', threadId: 'w-202', title: 'WebUI 右侧面板', agent: 'codex' },
  { projectId: 'p-infra', title: '基础设施 · 主对话', agent: 'pi' },
  { projectId: 'p-infra', threadId: 'w-301', title: '部署脚本整理', agent: 'agy' },
];

const EXTRA_TAB_SPECS: SeedTabSpec[] = [
  { projectId: 'p-superiu', threadId: 'w-203', title: 'SSE 推送重连', agent: 'pi' },
  { projectId: 'p-infra', threadId: 'w-302', title: 'CI 缓存优化', agent: 'codex' },
  { projectId: 'p-shop', threadId: 'w-103', title: '限流单测补全', agent: 'pi' },
];

function toOpenTab(spec: SeedTabSpec): OpenTab {
  return {
    key: tabKeyOf(spec.projectId, spec.threadId),
    projectId: spec.projectId,
    threadId: spec.threadId,
    title: spec.title,
    agent: spec.agent,
  };
}

function readInitialTheme(): 'light' | 'dark' {
  if (typeof window === 'undefined') return 'light';
  return new URLSearchParams(window.location.search).get('theme') === 'dark' ? 'dark' : 'light';
}

function statusText(status?: string): string {
  switch (status) {
    case 'working':
      return '运行中';
    case 'needs_input':
      return '待输入';
    case 'done':
      return '已完成';
    case 'error':
      return '出错';
    case 'idle':
      return '空闲';
    default:
      return status || '—';
  }
}

export function PreviewApp() {
  const bridge = useMemo(() => new MockBridge(), []);
  const [theme, setTheme] = useState<'light' | 'dark'>(() => readInitialTheme());
  const [boot, setBoot] = useState<BootstrapData | null>(null);
  const { tabs, activeId, openTab, closeTab, setActive, closeOthers, closeAll } = useOpenTabs();
  const seededRef = useRef(false);
  const scratchRef = useRef(0);

  useEffect(() => {
    const root = document.documentElement;
    root.dataset.theme = theme;
    root.style.setProperty('color-scheme', theme);
    const sp = new URLSearchParams(window.location.search);
    sp.set('theme', theme);
    window.history.replaceState(null, '', `${window.location.pathname}?${sp.toString()}`);
  }, [theme]);

  useEffect(() => {
    let alive = true;
    const load = () => {
      void bridge
        .getBootstrap()
        .then((data) => {
          if (alive) setBoot(data);
        })
        .catch(() => {});
    };
    load();
    const off = bridge.onEvent((ev) => {
      if (ev.type === 'snapshot' || ev.type === 'threads') load();
    });
    return () => {
      alive = false;
      off();
    };
  }, [bridge]);

  const openSeedTabs = useCallback(() => {
    for (const spec of SEED_TAB_SPECS) openTab(toOpenTab(spec));
    setActive(tabKeyOf(SEED_TAB_SPECS[0].projectId));
  }, [openTab, setActive]);

  useEffect(() => {
    if (seededRef.current) return;
    seededRef.current = true;
    if (tabs.length === 0) openSeedTabs();
  }, [tabs.length, openSeedTabs]);

  const handleNewTab = () => {
    const existing = new Set(tabs.map((t) => t.key));
    const next = EXTRA_TAB_SPECS.map(toOpenTab).find((t) => !existing.has(t.key));
    if (next) {
      openTab(next);
      return;
    }
    scratchRef.current += 1;
    const n = scratchRef.current;
    const threadId = `scratch-${Date.now()}-${n}`;
    openTab({
      key: tabKeyOf('p-shop', threadId),
      projectId: 'p-shop',
      threadId,
      title: `新会话 ${n}`,
      agent: 'claude',
    });
  };

  const activeTab = tabs.find((t) => t.key === activeId) ?? tabs[0];
  const activeWorkers = boot?.threads ?? bridge.peekThreads();
  const project = boot?.projects.find((p) => p.id === activeTab?.projectId);
  const thread = activeTab?.threadId
    ? activeWorkers.find((t) => t.id === activeTab.threadId && t.projectId === activeTab.projectId) ??
      activeWorkers.find((t) => t.id === activeTab.threadId)
    : undefined;
  const projectName = project?.name ?? activeTab?.projectId ?? '';
  const agent = activeTab?.agent ?? thread?.agent ?? project?.leadAgent ?? 'claude';
  const status = thread?.status ?? project?.leadStatus ?? 'idle';

  return (
    <div className="siu-tabs-preview-root" data-theme={theme}>
      <ThreadTabs
        tabs={tabs}
        activeKey={activeId}
        activeWorkers={activeWorkers}
        onSelect={(tab) => setActive(tab.key)}
        onClose={closeTab}
        onCloseOthers={closeOthers}
        onNewTab={handleNewTab}
      />

      <main className="siu-tabs-preview-content">
        <header className="siu-tabs-preview-head">
          <div className="siu-tabs-preview-crumb">
            <span className="siu-tabs-preview-project">{projectName || 'SuperIU'}</span>
            <span className="siu-tabs-preview-sep">/</span>
            <span className="siu-tabs-preview-thread">{activeTab?.title ?? '暂无打开的会话'}</span>
            <span className="siu-tabs-preview-pill">{tabs.length} 个标签页</span>
          </div>
          <div className="siu-tabs-preview-actions">
            <button
              type="button"
              className="siu-tabs-preview-btn"
              onClick={() => setTheme((t) => (t === 'dark' ? 'light' : 'dark'))}
            >
              {theme === 'dark' ? '切换浅色' : '切换深色'}
            </button>
            <button
              type="button"
              className="siu-tabs-preview-btn"
              disabled={!activeTab || tabs.length <= 1}
              onClick={() => activeTab && closeOthers(activeTab.key)}
            >
              关闭其他
            </button>
            <button
              type="button"
              className="siu-tabs-preview-btn"
              disabled={tabs.length === 0}
              onClick={closeAll}
            >
              关闭全部
            </button>
          </div>
        </header>

        <div className="siu-tabs-preview-body">
          {activeTab ? (
            <div className="siu-tabs-preview-card">
              <div className="siu-tabs-preview-card-head">
                <span className="siu-tabs-preview-avatar">{(agent || '?').slice(0, 1).toUpperCase()}</span>
                <div>
                  <div className="siu-tabs-preview-title">{activeTab.title}</div>
                  <div className="siu-tabs-preview-sub">
                    {projectName} · {activeTab.threadId ? 'Worker 线程' : 'Lead 主对话'}
                  </div>
                </div>
              </div>

              <div className="siu-tabs-preview-grid">
                <div className="siu-tabs-preview-item is-wide">
                  <span className="siu-tabs-preview-label">当前激活 Tab（key）</span>
                  <span className="siu-tabs-preview-value is-mono">{activeTab.key}</span>
                </div>
                <div className="siu-tabs-preview-item">
                  <span className="siu-tabs-preview-label">项目</span>
                  <span className="siu-tabs-preview-value">{projectName}</span>
                </div>
                <div className="siu-tabs-preview-item">
                  <span className="siu-tabs-preview-label">线程</span>
                  <span className="siu-tabs-preview-value is-mono">{activeTab.threadId ?? 'main'}</span>
                </div>
                <div className="siu-tabs-preview-item">
                  <span className="siu-tabs-preview-label">Agent</span>
                  <span className="siu-tabs-preview-value">{agent}</span>
                </div>
                <div className="siu-tabs-preview-item">
                  <span className="siu-tabs-preview-label">状态</span>
                  <span className="siu-tabs-preview-value">{statusText(status)}</span>
                </div>
                {thread && (
                  <>
                    <div className="siu-tabs-preview-item">
                      <span className="siu-tabs-preview-label">分支</span>
                      <span className="siu-tabs-preview-value is-mono">{thread.branch ?? '—'}</span>
                    </div>
                    <div className="siu-tabs-preview-item">
                      <span className="siu-tabs-preview-label">进度</span>
                      <span className="siu-tabs-preview-value">
                        {thread.stepDone ?? 0}/{thread.stepTotal ?? 0}
                      </span>
                    </div>
                  </>
                )}
                <div className="siu-tabs-preview-item is-wide">
                  <span className="siu-tabs-preview-label">持久化</span>
                  <span className="siu-tabs-preview-value is-mono">sessionStorage · superiu.openTabs</span>
                </div>
              </div>

              <p className="siu-tabs-preview-note">
                预览交互：点击 Tab 切换高亮，点击 × 或鼠标中键关闭，右键 Tab 可关闭其他；打开状态写入
                sessionStorage 并在刷新后恢复。横向溢出时两端出现滚动箭头，激活 Tab 会自动滚入可见区域。
              </p>
            </div>
          ) : (
            <div className="siu-tabs-preview-card">
              <div className="siu-tabs-preview-empty">
                <span className="siu-tabs-preview-empty-title">没有打开的标签页</span>
                <span>点击上方 + 新建会话，或恢复示例标签页。</span>
                <button type="button" className="siu-tabs-preview-btn" onClick={openSeedTabs}>
                  恢复示例标签页
                </button>
              </div>
            </div>
          )}
        </div>
      </main>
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
