import * as React from 'react';
import { useEffect, useMemo, useState } from 'react';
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
import {
  NOTIFY_SETTINGS_EVENT,
  SETTINGS_STORAGE_KEY,
  readNotifyOnInbox,
  useInboxNotifier,
} from './index';

function delay(ms = 20): Promise<void> {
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

const SAMPLE_DIFF = `diff --git a/web/src/components/notify/useInboxNotifier.ts b/web/src/components/notify/useInboxNotifier.ts
index 1111111..2222222 100644
--- a/web/src/components/notify/useInboxNotifier.ts
+++ b/web/src/components/notify/useInboxNotifier.ts
@@ -1,3 +1,4 @@
 export function useInboxNotifier() {
+  // notify on new inbox items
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
      updatedAt: ago(8),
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
      updatedAt: ago(3),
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
    },
  ];

  private tasks: FeatureTask[] = [
    {
      id: 't-1',
      projectId: 'p-shop',
      title: '登录限流中间件',
      status: 'running',
      description: '为登录接口增加滑动窗口限流。',
      threadIds: ['w-102'],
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
  ];

  private inbox: InboxItem[] = [];
  private inboxSeq = 0;

  private contexts: Record<string, ContextData> = {
    'p-shop': {
      projectId: 'p-shop',
      instructions: '1. Go 代码统一走 gofmt\n2. 改动先跑单测再回报',
      notes: [
        { id: 'n-1', text: '登录限流采用滑动窗口，单账号每分钟 5 次', source: 'user', rev: 2, updatedAt: ago(60) },
      ],
      files: [{ path: 'AGENTS.md', pinned: true, addedBy: 'user', size: 2048 }],
    },
    'p-superiu': {
      projectId: 'p-superiu',
      instructions: '1. 组件兼容浅色与深色主题',
      notes: [],
      files: [],
    },
    'p-infra': {
      projectId: 'p-infra',
      instructions: '1. 生产变更必须先 dry-run',
      notes: [],
      files: [],
    },
  };

  private diffs: Record<string, GitStatus> = {
    'p-shop': {
      branch: 'feat/login-rate-limit',
      ahead: 2,
      behind: 1,
      files: [{ path: 'internal/server/server.go', status: 'M', additions: 24, deletions: 4, diff: SAMPLE_DIFF }],
    },
    'p-superiu': { branch: 'feat/webui-notify', ahead: 1, behind: 0, files: [] },
    'p-infra': { branch: 'main', ahead: 0, behind: 2, files: [] },
  };

  private messages: Record<string, ChatMessage[]> = {};
  private handlers = new Set<(ev: PushEvent) => void>();
  private nextTaskSeq = 3;
  private connection = { ok: true, label: 'dev · 已连接', serverName: 'superiu-preview' };

  simulateNewInbox(): InboxItem {
    this.inboxSeq += 1;
    const n = this.inboxSeq;
    const isShop = n % 2 === 1;
    const item: InboxItem = {
      id: `i-sim-${Date.now()}-${n}`,
      projectId: isShop ? 'p-shop' : 'p-superiu',
      threadId: isShop ? 'w-102' : 'w-201',
      threadTitle: isShop ? '共享记忆接口' : 'WebUI 左侧栏',
      kind: n % 3 === 0 ? 'approval' : 'question',
      title: `子线程需要你拍板 #${n}`,
      detail: '新的待拍板事项已到达，点击通知可跳转到对应线程。',
      options: ['立即处理', '稍后再说'],
      createdAt: new Date().toISOString(),
    };
    this.inbox = [...this.inbox, item];
    this.emit({ type: 'inbox', items: clone(this.inbox) });
    return clone(item);
  }

  clearInbox(): void {
    this.inbox = [];
    this.emit({ type: 'inbox', items: [] });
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
    await delay(20);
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
    await delay(20);
    const task = this.tasks.find((t) => t.id === params.taskId);
    if (!task) throw new Error('任务不存在');
    const threads = task.threadIds
      .map((id) => this.threads.find((t) => t.id === id))
      .filter((t): t is WorkerThread => Boolean(t));
    return clone({ task, threads, diff: this.diffs[task.projectId]?.files ?? [] });
  }

  async getContext(params: { projectId: string }): Promise<ContextData> {
    await delay(15);
    return clone(this.ensureContext(params.projectId));
  }

  async getProjectDiff(params: { projectId: string }): Promise<GitStatus> {
    await delay(15);
    return clone(this.diffs[params.projectId] ?? { branch: 'main', ahead: 0, behind: 0, files: [] });
  }

  async sendMessage(params: SendMessageParams): Promise<{ ok: boolean; message?: ChatMessage }> {
    await delay(15);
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
    await delay(10);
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
    await delay(15);
    const idx = this.inbox.findIndex((item) => item.id === params.inboxId);
    if (idx < 0) return { ok: false };
    if (params.optionIndex === undefined && !(params.text && params.text.trim())) return { ok: false };
    this.inbox.splice(idx, 1);
    this.emit({ type: 'inbox', items: clone(this.inbox) });
    return { ok: true };
  }

  async createTask(params: { projectId: string; title: string; description?: string }): Promise<FeatureTask> {
    await delay(20);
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
    await delay(15);
    const task = this.tasks.find((t) => t.id === params.taskId);
    if (!task) return { ok: false };
    task.status = params.status;
    task.updatedAt = ago(0);
    this.emit({ type: 'tasks' });
    return { ok: true };
  }

  async remember(params: { projectId: string; text: string }): Promise<{ ok: boolean; note?: MemoryNote }> {
    await delay(15);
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
    await delay(15);
    const ctx = this.ensureContext(params.projectId);
    const note = ctx.notes.find((n) => n.id === params.id);
    if (!note) return { ok: false, error: '记忆不存在' };
    if (note.rev !== params.rev) return { ok: false, error: `版本冲突：当前 rev ${note.rev}` };
    note.text = params.text.trim() || note.text;
    note.rev += 1;
    note.updatedAt = ago(0);
    this.emit({ type: 'context', projectId: params.projectId });
    return { ok: true, note: clone(note) };
  }

  async setPinnedFile(params: { projectId: string; path: string; pinned: boolean }): Promise<{ ok: boolean }> {
    await delay(10);
    const ctx = this.ensureContext(params.projectId);
    const file = ctx.files.find((f) => f.path === params.path);
    if (!file) return { ok: false };
    file.pinned = params.pinned;
    this.emit({ type: 'context', projectId: params.projectId });
    return { ok: true };
  }

  async addContextFile(params: { projectId: string; path: string }): Promise<{ ok: boolean }> {
    await delay(10);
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
    await delay(10);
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
    await delay(15);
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
    await delay(10);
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

interface NotifyLogEntry {
  title: string;
  body?: string;
  tag?: string;
  at: number;
  instance?: Notification;
}

declare global {
  interface Window {
    __siuNotifyLog?: NotifyLogEntry[];
  }
}

function installNotificationRecorder(): void {
  if (typeof window === 'undefined' || !('Notification' in window)) return;
  if (window.__siuNotifyLog) return;
  const log: NotifyLogEntry[] = [];
  window.__siuNotifyLog = log;
  const Native = window.Notification;
  const Wrapped = function (this: unknown, title: string, options?: NotificationOptions) {
    const entry: NotifyLogEntry = {
      title,
      body: options?.body,
      tag: options?.tag,
      at: Date.now(),
    };
    log.push(entry);
    let instance: Notification;
    try {
      instance = new Native(title, options);
    } catch {
      instance = { onclick: null, close() {} } as unknown as Notification;
    }
    entry.instance = instance;
    return instance;
  } as unknown as typeof Notification;
  try {
    Object.defineProperty(Wrapped, 'permission', {
      configurable: true,
      get: () => Native.permission,
    });
    Wrapped.requestPermission = Native.requestPermission.bind(Native);
    Object.defineProperty(window, 'Notification', {
      configurable: true,
      writable: true,
      value: Wrapped,
    });
  } catch {
    // If the browser refuses replacement, native Notification still works;
    // window.__siuNotifyLog just won't record entries.
  }
}

function readTheme(): 'light' | 'dark' {
  if (typeof window === 'undefined') return 'light';
  return new URLSearchParams(window.location.search).get('theme') === 'dark' ? 'dark' : 'light';
}

function permissionText(permission: NotificationPermission | 'unsupported'): string {
  switch (permission) {
    case 'granted':
      return '已授权';
    case 'denied':
      return '已拒绝';
    case 'default':
      return '未授权';
    default:
      return '不支持';
  }
}

function writeNotifySetting(next: boolean): void {
  try {
    const raw = window.localStorage.getItem(SETTINGS_STORAGE_KEY);
    let obj: Record<string, unknown> = {};
    if (raw) {
      try {
        const parsed: unknown = JSON.parse(raw);
        if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) {
          obj = parsed as Record<string, unknown>;
        }
      } catch {
        // ignore malformed existing settings
      }
    }
    obj.notifyOnInbox = next;
    window.localStorage.setItem(SETTINGS_STORAGE_KEY, JSON.stringify(obj));
    window.dispatchEvent(new CustomEvent(NOTIFY_SETTINGS_EVENT, { detail: { notifyOnInbox: next } }));
  } catch {
    // localStorage may be unavailable
  }
}

export function PreviewApp() {
  const bridge = useMemo(() => new MockBridge(), []);
  const [theme] = useState<'light' | 'dark'>(() => readTheme());
  const [settingsEnabled, setSettingsEnabled] = useState<boolean>(() => readNotifyOnInbox());
  const [lastOpened, setLastOpened] = useState('—');
  const [notifyLog, setNotifyLog] = useState<NotifyLogEntry[]>([]);
  const [docTitle, setDocTitle] = useState<string>(() =>
    typeof document !== 'undefined' ? document.title : 'SuperIU',
  );

  useEffect(() => {
    if (typeof document === 'undefined') return;
    document.documentElement.dataset.theme = theme;
    document.documentElement.style.setProperty('color-scheme', theme);
  }, [theme]);

  useEffect(() => {
    const sync = () => setSettingsEnabled(readNotifyOnInbox());
    window.addEventListener(NOTIFY_SETTINGS_EVENT, sync);
    window.addEventListener('storage', sync);
    return () => {
      window.removeEventListener(NOTIFY_SETTINGS_EVENT, sync);
      window.removeEventListener('storage', sync);
    };
  }, []);

  const notifier = useInboxNotifier({
    bridge,
    baseTitle: 'SuperIU',
    onOpenInbox: () => setLastOpened('Inbox 待拍板列表'),
    onOpenThread: (projectId, threadId) =>
      setLastOpened(`${projectId}${threadId ? ` / ${threadId}` : ''}`),
  });

  useEffect(() => {
    const sync = () => {
      setNotifyLog([...(window.__siuNotifyLog ?? [])]);
      if (typeof document !== 'undefined') setDocTitle(document.title);
    };
    sync();
    const timer = window.setInterval(sync, 400);
    return () => window.clearInterval(timer);
  }, []);

  const toggleSettings = () => {
    const next = !settingsEnabled;
    setSettingsEnabled(next);
    writeNotifySetting(next);
  };

  const log = window.__siuNotifyLog ?? notifyLog;

  return (
    <div className="siu-notify-preview">
      <header className="siu-notify-top">
        <div className="siu-notify-brand">
          <span className="siu-notify-brand-name">SuperIU</span>
          <span className="siu-notify-conn" title="已连接" />
          <span className="siu-notify-top-label">Inbox 通知预览</span>
        </div>
        <span className="siu-notify-top-meta">useInboxNotifier</span>
      </header>

      <main className="siu-notify-main">
        <section className="siu-notify-card">
          <div className="siu-notify-card-head">
            <div>
              <h1>Inbox 实时桌面通知</h1>
              <p>
                子线程遇到需要拍板的新问题时弹系统通知；窗口标题显示未读数量，点击通知跳转到对应线程。
              </p>
            </div>
            <span className="siu-notify-pill">localStorage · {SETTINGS_STORAGE_KEY}</span>
          </div>

          <div className="siu-notify-stats">
            <div className="siu-notify-stat" data-stat="inbox-count">
              <span className="siu-notify-stat-label">inboxCount</span>
              <span className="siu-notify-stat-value siu-notify-count">{notifier.inboxCount}</span>
            </div>
            <div className="siu-notify-stat" data-stat="permission" data-permission={notifier.permission}>
              <span className="siu-notify-stat-label">permission</span>
              <span className="siu-notify-stat-value">
                {permissionText(notifier.permission)}{' '}
                <code className="siu-notify-code">{notifier.permission}</code>
              </span>
            </div>
            <div className="siu-notify-stat" data-stat="title">
              <span className="siu-notify-stat-label">document.title</span>
              <span className="siu-notify-stat-value siu-notify-mono" title={docTitle}>
                {docTitle}
              </span>
            </div>
            <div className="siu-notify-stat" data-stat="last-opened">
              <span className="siu-notify-stat-label">点击通知后跳转</span>
              <span className="siu-notify-stat-value siu-notify-mono" title={lastOpened}>
                {lastOpened}
              </span>
            </div>
          </div>

          <div className="siu-notify-actions">
            <button
              type="button"
              className="siu-notify-btn siu-notify-btn-primary"
              onClick={() => bridge.simulateNewInbox()}
            >
              模拟收到新待拍板项（弹系统通知）
            </button>
            <button type="button" className="siu-notify-btn" onClick={() => bridge.clearInbox()}>
              清空 Inbox
            </button>
            <button type="button" className="siu-notify-btn" onClick={() => notifier.testNotify()}>
              测试通知
            </button>
          </div>

          <div className="siu-notify-setting">
            <div className="siu-notify-setting-text">
              <span className="siu-notify-setting-title">notifyOnInbox</span>
              <span className="siu-notify-setting-sub">
                同步 SettingsModal 开关：写入 {SETTINGS_STORAGE_KEY} 并广播 {NOTIFY_SETTINGS_EVENT}
              </span>
            </div>
            <label className="siu-notify-switch">
              <input
                type="checkbox"
                checked={settingsEnabled}
                onChange={toggleSettings}
                aria-label="notifyOnInbox 开关"
              />
              <span className="siu-notify-switch-track">
                <span className="siu-notify-switch-thumb" />
              </span>
              <span className="siu-notify-switch-state">{settingsEnabled ? '开启' : '关闭'}</span>
            </label>
          </div>

          <div className="siu-notify-log-section">
            <div className="siu-notify-log-head">
              <span className="siu-notify-log-title">通知记录</span>
              <span className="siu-notify-log-count">{log.length}</span>
              <span className="siu-notify-log-hint">window.__siuNotifyLog</span>
            </div>
            {log.length === 0 ? (
              <div className="siu-notify-log-empty">暂无通知记录，点击上方按钮触发。</div>
            ) : (
              <div className="siu-notify-log-list">
                {log.map((entry, index) => (
                  <div className="siu-notify-log-item" key={`${entry.at}-${index}`}>
                    <div className="siu-notify-log-item-top">
                      <span className="siu-notify-log-item-title">{entry.title}</span>
                      <span className="siu-notify-log-item-time">
                        {new Date(entry.at).toLocaleTimeString('zh-CN', { hour12: false })}
                      </span>
                    </div>
                    {entry.body && <div className="siu-notify-log-item-body">{entry.body}</div>}
                    {entry.tag && <div className="siu-notify-log-item-tag">tag: {entry.tag}</div>}
                  </div>
                ))}
              </div>
            )}
          </div>

          <p className="siu-notify-note">
            提示：浏览器通知需要先授权；首次挂载的旧 inbox 只更新标题角标、不弹通知，之后新出现的 item
            才会触发通知（单次最多 3 条，超过 3 条合并为一条）。点击通知会尝试 window.focus()
            并跳转到对应线程或 Inbox。
          </p>
        </section>
      </main>
    </div>
  );
}

export default PreviewApp;

installNotificationRecorder();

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
