import React, { useCallback, useEffect, useMemo, useState } from 'react';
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
  TaskStatus,
  WorkerDetail,
  WorkerThread,
} from '../../api/types';
import { CommandPalette } from './CommandPalette';
import { ShortcutsModal } from './ShortcutsModal';
import { useGlobalShortcuts } from './useGlobalShortcuts';
import './CommandPalette.css';

const DIFF_FILES: DiffFile[] = [
  {
    path: 'web/src/components/command/CommandPalette.tsx',
    status: 'A',
    additions: 642,
    deletions: 0,
    diff: '@@ -0,0 +1,4 @@\n+export function CommandPalette() {\n+  // fuzzy search, grouped results, keyboard navigation\n+}',
  },
  {
    path: 'web/src/components/command/ShortcutsModal.tsx',
    status: 'A',
    additions: 214,
    deletions: 0,
    diff: '@@ -0,0 +1,3 @@\n+export function ShortcutsModal() {\n+  // shortcut reference modal\n+}',
  },
  {
    path: 'web/src/components/command/useGlobalShortcuts.ts',
    status: 'A',
    additions: 68,
    deletions: 0,
    diff: '@@ -0,0 +1,3 @@\n+export function useGlobalShortcuts() {\n+  // Cmd/Ctrl+K, J, B, ?, Esc\n+}',
  },
  {
    path: 'web/src/components/command/CommandPalette.css',
    status: 'A',
    additions: 615,
    deletions: 0,
    diff: '@@ -0,0 +1,3 @@\n+:root { --siu-bg: #ffffff; }\n+[data-theme="dark"] { --siu-bg: #17181c; }',
  },
];

class MockBridge implements ApiBridge {
  private seq = 100;

  private handlers = new Set<(event: PushEvent) => void>();

  private projects: Project[] = [
    {
      id: 'proj-superiu',
      name: 'SuperIU 核心',
      path: '/root/xkfnb/superiu',
      machine: '本机',
      color: '#3b6ef6',
      leadAgent: 'claude',
      leadModel: 'claude-opus-4-1',
      leadStatus: 'working',
    },
    {
      id: 'proj-webui',
      name: '前端工作台',
      path: '/root/xkfnb/superiu-webui',
      machine: 'dev (ubuntu2604-xkf)',
      color: '#7c5cf5',
      leadAgent: 'pi',
      leadModel: 'gpt-5',
      leadStatus: 'needs_input',
    },
    {
      id: 'proj-lab',
      name: '智能体实验室',
      path: '/root/xkfnb/agent-lab',
      machine: 'remote (mac-mini)',
      remote: true,
      color: '#1f9d61',
      leadAgent: 'codex',
      leadModel: 'o3',
      leadStatus: 'idle',
    },
  ];

  private threads: WorkerThread[] = [
    {
      id: 'th-01',
      projectId: 'proj-superiu',
      taskId: 'task-01',
      title: '命令面板交互设计',
      agent: 'claude',
      model: 'claude-opus-4-1',
      status: 'working',
      gtd: 'in_progress',
      summary: '设计 ⌘K 浮层的分组、键盘导航与焦点管理',
      stepDone: 4,
      stepTotal: 6,
      lastNote: '正在完善模糊匹配评分',
      branch: 'feat/webui-command',
      contextPercent: 42,
      costUsd: 1.28,
      updatedAt: '2025-01-15T09:42:00Z',
    },
    {
      id: 'th-02',
      projectId: 'proj-superiu',
      taskId: 'task-01',
      title: '主题变量与暗色适配',
      agent: 'pi',
      model: 'gpt-5',
      status: 'working',
      gtd: 'in_progress',
      summary: '补全 --siu-* 变量与双主题回退',
      stepDone: 3,
      stepTotal: 5,
      branch: 'feat/webui-command',
      contextPercent: 28,
      costUsd: 0.64,
      updatedAt: '2025-01-15T09:35:00Z',
    },
    {
      id: 'th-03',
      projectId: 'proj-superiu',
      taskId: 'task-02',
      title: '键盘导航与焦点陷阱',
      agent: 'codex',
      model: 'o3',
      status: 'needs_input',
      gtd: 'in_progress',
      summary: 'Tab 在输入框与列表间循环，Esc 关闭',
      stepDone: 2,
      stepTotal: 4,
      lastNote: '等待确认 Tab 焦点顺序',
      unread: true,
      branch: 'feat/webui-command',
      contextPercent: 51,
      costUsd: 0.92,
      updatedAt: '2025-01-15T09:20:00Z',
    },
    {
      id: 'th-04',
      projectId: 'proj-webui',
      taskId: 'task-03',
      title: '四列看板拖拽排序',
      agent: 'claude',
      model: 'claude-opus-4-1',
      status: 'done',
      gtd: 'done',
      summary: '看板列内排序与状态更新',
      stepDone: 5,
      stepTotal: 5,
      branch: 'feat/kanban',
      contextPercent: 18,
      costUsd: 2.1,
      updatedAt: '2025-01-15T08:58:00Z',
    },
    {
      id: 'th-05',
      projectId: 'proj-webui',
      taskId: 'task-03',
      title: '文件预览与上下文',
      agent: 'agy',
      model: 'gemini-2.5-pro',
      status: 'idle',
      gtd: 'inbox',
      summary: 'Context 面板文件列表与预览',
      stepDone: 1,
      stepTotal: 4,
      contextPercent: 12,
      costUsd: 0.35,
      updatedAt: '2025-01-15T08:40:00Z',
    },
    {
      id: 'th-06',
      projectId: 'proj-webui',
      taskId: 'task-03',
      title: '统一差异渲染',
      agent: 'pi',
      model: 'gpt-5',
      status: 'working',
      gtd: 'in_progress',
      summary: 'Diff 面板统一 diff 文本着色',
      stepDone: 2,
      stepTotal: 5,
      branch: 'feat/diff-panel',
      contextPercent: 33,
      costUsd: 0.77,
      updatedAt: '2025-01-15T09:10:00Z',
    },
    {
      id: 'th-07',
      projectId: 'proj-lab',
      taskId: 'task-04',
      title: '记忆笔记整理',
      agent: 'codex',
      model: 'o3',
      status: 'done',
      gtd: 'done',
      summary: '合并重复记忆并标记来源',
      stepDone: 3,
      stepTotal: 3,
      contextPercent: 22,
      costUsd: 1.05,
      updatedAt: '2025-01-14T17:30:00Z',
    },
    {
      id: 'th-08',
      projectId: 'proj-lab',
      taskId: 'task-04',
      title: '多 Agent 派工调度',
      agent: 'claude',
      model: 'claude-opus-4-1',
      status: 'working',
      gtd: 'in_progress',
      summary: '按批次分派线程并汇总进度',
      stepDone: 6,
      stepTotal: 9,
      branch: 'feat/dispatch-batch',
      contextPercent: 64,
      costUsd: 3.42,
      updatedAt: '2025-01-15T09:38:00Z',
    },
    {
      id: 'th-09',
      projectId: 'proj-lab',
      taskId: 'task-04',
      title: '快捷键帮助文案校对',
      agent: 'pi',
      model: 'gpt-5',
      status: 'needs_input',
      gtd: 'inbox',
      summary: '校对快捷键列表与中英文描述',
      stepDone: 1,
      stepTotal: 3,
      lastNote: '等待确认 ⌘J 文案',
      unread: true,
      contextPercent: 15,
      costUsd: 0.22,
      updatedAt: '2025-01-15T07:55:00Z',
    },
    {
      id: 'th-10',
      projectId: 'proj-webui',
      taskId: 'task-03',
      title: '侧栏折叠动效',
      agent: 'claude',
      model: 'claude-opus-4-1',
      status: 'error',
      gtd: 'in_progress',
      summary: '折叠过渡动画异常，等待修复',
      stepDone: 1,
      stepTotal: 4,
      lastNote: '动画在 Safari 下抖动',
      contextPercent: 26,
      costUsd: 0.58,
      updatedAt: '2025-01-15T08:12:00Z',
    },
  ];

  private tasks: FeatureTask[] = [
    {
      id: 'task-01',
      projectId: 'proj-superiu',
      title: '实现 ⌘K 全局命令面板',
      status: 'running',
      description: '分组结果、拼音模糊搜索与键盘导航',
      threadIds: ['th-01', 'th-02'],
      stepDone: 7,
      stepTotal: 11,
      updatedAt: '2025-01-15T09:42:00Z',
    },
    {
      id: 'task-02',
      projectId: 'proj-superiu',
      title: '快捷键帮助与全局快捷键',
      status: 'review',
      description: 'useGlobalShortcuts 与 ShortcutsModal',
      threadIds: ['th-03'],
      stepDone: 2,
      stepTotal: 4,
      updatedAt: '2025-01-15T09:20:00Z',
    },
    {
      id: 'task-03',
      projectId: 'proj-webui',
      title: 'WebUI 工作台核心视图',
      status: 'running',
      description: '看板、上下文、Diff 与侧栏',
      threadIds: ['th-04', 'th-05', 'th-06', 'th-10'],
      stepDone: 9,
      stepTotal: 18,
      updatedAt: '2025-01-15T09:10:00Z',
    },
    {
      id: 'task-04',
      projectId: 'proj-lab',
      title: '多 Agent 协作能力',
      status: 'todo',
      description: '派工批次与记忆整理',
      threadIds: ['th-07', 'th-08', 'th-09'],
      stepDone: 0,
      stepTotal: 6,
      updatedAt: '2025-01-15T09:38:00Z',
    },
  ];

  private inbox: InboxItem[] = [
    {
      id: 'inbox-01',
      projectId: 'proj-superiu',
      threadId: 'th-03',
      threadTitle: '键盘导航与焦点陷阱',
      kind: 'question',
      title: 'Tab 焦点顺序是否先列表后输入框？',
      detail: '当前实现为在输入框与列表间循环切换，需要确认默认焦点顺序。',
      options: ['输入框 → 列表', '列表 → 输入框'],
      createdAt: '2025-01-15T09:22:00Z',
    },
    {
      id: 'inbox-02',
      projectId: 'proj-webui',
      threadId: 'th-10',
      threadTitle: '侧栏折叠动效',
      kind: 'error',
      title: '侧栏折叠动画在 Safari 下抖动',
      detail: '可能是 backdrop-filter 与 transform 同时动画导致。',
      createdAt: '2025-01-15T08:15:00Z',
    },
    {
      id: 'inbox-03',
      projectId: 'proj-lab',
      threadId: 'th-09',
      threadTitle: '快捷键帮助文案校对',
      kind: 'review',
      title: '快捷键帮助文案待校对',
      detail: '请确认 ⌘J 与 Ctrl+J 的中文描述。',
      createdAt: '2025-01-15T07:58:00Z',
    },
  ];

  private models: ModelOption[] = [
    { id: 'claude-opus-4-1', label: 'Claude Opus 4.1', group: 'Anthropic' },
    { id: 'gpt-5', label: 'GPT-5', group: 'OpenAI' },
    { id: 'o3', label: 'o3', group: 'OpenAI' },
    { id: 'gemini-2.5-pro', label: 'Gemini 2.5 Pro', group: 'Google' },
  ];

  private contexts: Record<string, ContextData> = {
    'proj-superiu': {
      projectId: 'proj-superiu',
      instructions: '优先保证命令面板的键盘可达性与视觉一致性。',
      notes: [
        {
          id: 'note-01',
          text: '命令面板需要支持拼音首字母与全拼子序列匹配。',
          source: 'user',
          pinned: true,
          rev: 2,
          createdAt: '2025-01-14T10:00:00Z',
          updatedAt: '2025-01-15T09:00:00Z',
        },
        {
          id: 'note-02',
          text: '所有弹窗使用 var(--siu-*, fallback) 双重变量回退。',
          source: 'SuperIU',
          rev: 1,
          createdAt: '2025-01-14T11:30:00Z',
          updatedAt: '2025-01-14T11:30:00Z',
        },
      ],
      files: [
        {
          path: 'web/src/components/command/CommandPalette.tsx',
          pinned: true,
          addedBy: 'user',
          size: 19840,
          preview: 'export function CommandPalette(...)',
        },
        {
          path: 'web/src/api/types.ts',
          pinned: true,
          addedBy: 'user',
          size: 6240,
          preview: 'export interface ApiBridge { ... }',
        },
      ],
    },
    'proj-webui': {
      projectId: 'proj-webui',
      instructions: '遵循 Alma 风格的克制视觉与高密度信息布局。',
      notes: [
        {
          id: 'note-03',
          text: '看板列内拖拽排序后需要更新任务状态。',
          source: 'user',
          rev: 1,
          createdAt: '2025-01-14T15:00:00Z',
          updatedAt: '2025-01-14T15:00:00Z',
        },
      ],
      files: [
        {
          path: 'web/src/components/command/CommandPalette.css',
          pinned: false,
          addedBy: 'SuperIU',
          size: 15420,
        },
      ],
    },
    'proj-lab': {
      projectId: 'proj-lab',
      instructions: '实验性功能先在独立 worktree 验证后再合入 master。',
      notes: [
        {
          id: 'note-04',
          text: '派工批次需要汇总每个线程的进度与阻塞项。',
          source: 'user',
          pinned: true,
          rev: 1,
          createdAt: '2025-01-13T09:00:00Z',
          updatedAt: '2025-01-13T09:00:00Z',
        },
      ],
      files: [],
    },
  };

  async getBootstrap(): Promise<BootstrapData> {
    return {
      projects: this.projects.map((project) => ({ ...project })),
      activeProjectId: this.projects[0]?.id,
      threads: this.threads.map((thread) => ({ ...thread })),
      tasks: this.tasks.map((task) => ({ ...task, threadIds: [...task.threadIds] })),
      inbox: this.inbox.map((item) => ({ ...item })),
      models: this.models.map((model) => ({ ...model })),
      connection: { ok: true, label: 'Mock Bridge · 本地预览', serverName: 'preview' },
    };
  }

  async getMessages(params: GetMessagesParams): Promise<GetMessagesResult> {
    const thread = params.threadId ? this.threads.find((item) => item.id === params.threadId) : undefined;
    const project = this.projects.find((item) => item.id === params.projectId);
    const title = thread?.title ?? `${project?.name ?? params.projectId} · 主对话`;
    return { messages: [], hasMore: false, title };
  }

  async getWorkerDetail(params: { threadId: string }): Promise<WorkerDetail> {
    const thread = this.threads.find((item) => item.id === params.threadId);
    if (!thread) throw new Error(`Thread not found: ${params.threadId}`);
    const message: ChatMessage = {
      id: `msg-${thread.id}`,
      role: 'assistant',
      authorLabel: thread.agent,
      agent: thread.agent,
      model: thread.model,
      createdAt: thread.updatedAt,
      parts: [
        {
          type: 'text',
          text: thread.summary ?? `线程 ${thread.title} 暂无摘要。`,
        },
      ],
    };
    return {
      thread,
      messages: [message],
      git: this.buildGitStatus(),
      todos: thread.steps ?? [
        { text: '梳理需求与交互细节', done: true },
        { text: '实现核心逻辑并自测', done: false },
      ],
    };
  }

  async getTaskDetail(params: { taskId: string }): Promise<{ task: FeatureTask; threads: WorkerThread[]; diff: DiffFile[] }> {
    const task = this.tasks.find((item) => item.id === params.taskId);
    if (!task) throw new Error(`Task not found: ${params.taskId}`);
    return {
      task,
      threads: this.threads.filter((thread) => task.threadIds.includes(thread.id)),
      diff: DIFF_FILES.map((file) => ({ ...file })),
    };
  }

  async getContext(params: { projectId: string }): Promise<ContextData> {
    return this.ensureContext(params.projectId);
  }

  async getProjectDiff(_params: { projectId: string }): Promise<GitStatus> {
    return this.buildGitStatus();
  }

  async sendMessage(params: SendMessageParams): Promise<{ ok: boolean; message?: ChatMessage }> {
    const message: ChatMessage = {
      id: `msg-${++this.seq}`,
      role: 'user',
      authorLabel: '你',
      createdAt: new Date().toISOString(),
      parts: [{ type: 'text', text: params.text }],
    };
    return { ok: true, message };
  }

  async interrupt(_params: { threadId?: string; projectId: string }): Promise<{ ok: boolean }> {
    return { ok: true };
  }

  async answerInbox(_params: { inboxId: string; optionIndex?: number; text?: string }): Promise<{ ok: boolean }> {
    return { ok: true };
  }

  async createTask(params: { projectId: string; title: string; description?: string }): Promise<FeatureTask> {
    const task: FeatureTask = {
      id: `task-${++this.seq}`,
      projectId: params.projectId,
      title: params.title,
      status: 'todo',
      description: params.description,
      threadIds: [],
      stepDone: 0,
      stepTotal: 0,
      updatedAt: new Date().toISOString(),
    };
    this.tasks.push(task);
    this.emit({ type: 'snapshot' });
    this.emit({ type: 'tasks' });
    return task;
  }

  async updateTaskStatus(params: { taskId: string; status: TaskStatus }): Promise<{ ok: boolean }> {
    const task = this.tasks.find((item) => item.id === params.taskId);
    if (task) {
      task.status = params.status;
      task.updatedAt = new Date().toISOString();
      this.emit({ type: 'tasks' });
    }
    return { ok: true };
  }

  async remember(params: { projectId: string; text: string }): Promise<{ ok: boolean; note?: MemoryNote }> {
    const context = this.ensureContext(params.projectId);
    const now = new Date().toISOString();
    const note: MemoryNote = {
      id: `note-${++this.seq}`,
      text: params.text,
      source: 'preview',
      pinned: false,
      rev: 1,
      createdAt: now,
      updatedAt: now,
    };
    context.notes.push(note);
    this.emit({ type: 'context', projectId: params.projectId });
    return { ok: true, note };
  }

  async editMemory(params: { projectId: string; id: string; text: string; rev: number }): Promise<{ ok: boolean; note?: MemoryNote; error?: string }> {
    const context = this.ensureContext(params.projectId);
    const note = context.notes.find((item) => item.id === params.id);
    if (!note) return { ok: false, error: '笔记不存在' };
    note.text = params.text;
    note.rev = Math.max(note.rev, params.rev) + 1;
    note.updatedAt = new Date().toISOString();
    this.emit({ type: 'context', projectId: params.projectId });
    return { ok: true, note };
  }

  async setPinnedFile(params: { projectId: string; path: string; pinned: boolean }): Promise<{ ok: boolean }> {
    const context = this.ensureContext(params.projectId);
    const file = context.files.find((item) => item.path === params.path);
    if (file) {
      file.pinned = params.pinned;
    } else if (params.pinned) {
      context.files.push({ path: params.path, pinned: true, addedBy: 'preview' });
    }
    this.emit({ type: 'context', projectId: params.projectId });
    return { ok: true };
  }

  async addContextFile(params: { projectId: string; path: string }): Promise<{ ok: boolean }> {
    const context = this.ensureContext(params.projectId);
    if (!context.files.some((item) => item.path === params.path)) {
      context.files.push({ path: params.path, pinned: false, addedBy: 'preview' });
    }
    this.emit({ type: 'context', projectId: params.projectId });
    return { ok: true };
  }

  async removeContextFile(params: { projectId: string; path: string }): Promise<{ ok: boolean }> {
    const context = this.ensureContext(params.projectId);
    context.files = context.files.filter((item) => item.path !== params.path);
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
    const project: Project = {
      id: `proj-${++this.seq}`,
      name: params.name,
      path: params.path,
      machine: params.machine,
      leadAgent: params.leadAgent,
      leadModel: params.leadModel,
      leadStatus: 'idle',
    };
    this.projects.push(project);
    this.emit({ type: 'snapshot' });
    return project;
  }

  async setLead(params: { projectId: string; agent?: string; model?: string }): Promise<{ ok: boolean }> {
    const project = this.projects.find((item) => item.id === params.projectId);
    if (project) {
      if (params.agent) project.leadAgent = params.agent;
      if (params.model) project.leadModel = params.model;
      this.emit({ type: 'snapshot' });
    }
    return { ok: true };
  }

  async setRightPanel(_params: { width?: number; open?: boolean }): Promise<{ ok: boolean }> {
    return { ok: true };
  }

  onEvent(handler: (event: PushEvent) => void): () => void {
    this.handlers.add(handler);
    return () => {
      this.handlers.delete(handler);
    };
  }

  private emit(event: PushEvent): void {
    this.handlers.forEach((handler) => handler(event));
  }

  private ensureContext(projectId: string): ContextData {
    const existing = this.contexts[projectId];
    if (existing) return existing;
    const created: ContextData = { projectId, notes: [], files: [] };
    this.contexts[projectId] = created;
    return created;
  }

  private buildGitStatus(): GitStatus {
    return {
      branch: 'feat/webui-command',
      ahead: 3,
      behind: 0,
      files: DIFF_FILES.map((file) => ({ ...file })),
    };
  }
}

function resolveInitialTheme(): 'light' | 'dark' {
  const param = new URLSearchParams(window.location.search).get('theme');
  if (param === 'dark') return 'dark';
  if (param === 'light') return 'light';
  if (typeof window.matchMedia === 'function' && window.matchMedia('(prefers-color-scheme: dark)').matches) {
    return 'dark';
  }
  return 'light';
}

function PreviewApp() {
  const [theme, setTheme] = useState<'light' | 'dark'>(resolveInitialTheme);
  const [paletteOpen, setPaletteOpen] = useState<boolean>(() => {
    return new URLSearchParams(window.location.search).get('open') === '1';
  });
  const [shortcutsOpen, setShortcutsOpen] = useState(false);
  const [log, setLog] = useState<string[]>(['准备就绪：⌘K 打开命令面板，? 查看快捷键']);
  const [bridge] = useState(() => new MockBridge());

  const pushLog = useCallback((message: string) => {
    setLog((previous) => [message, ...previous].slice(0, 8));
  }, []);

  useEffect(() => {
    document.documentElement.dataset.theme = theme;
    document.documentElement.style.colorScheme = theme;
    document.body.style.margin = '0';
    document.body.style.background = theme === 'dark' ? '#0e0f12' : '#f3f4f7';
  }, [theme]);

  useEffect(() => {
    return bridge.onEvent((event) => {
      if (event.type === 'snapshot' || event.type === 'threads') {
        pushLog(`收到推送事件：${event.type}（命令面板已刷新数据）`);
      }
    });
  }, [bridge, pushLog]);

  useGlobalShortcuts({
    onCommandPalette: () => setPaletteOpen((value) => !value),
    onToggleSidebar: () => pushLog('⌘B / Ctrl+B：切换侧栏（预览仅记录）'),
    onToggleRightPanel: () => pushLog('⌘J / Ctrl+J：切换右侧面板（预览仅记录）'),
    onShowShortcuts: () => setShortcutsOpen(true),
    onEscape: () => {
      setPaletteOpen(false);
      setShortcutsOpen(false);
    },
  });

  const paramSummary = useMemo(() => {
    const params = new URLSearchParams(window.location.search);
    const parts: string[] = [];
    if (params.get('open') === '1') parts.push('open=1');
    const themeParam = params.get('theme');
    if (themeParam === 'dark' || themeParam === 'light') parts.push(`theme=${themeParam}`);
    return parts.length > 0 ? parts.join(' · ') : '未指定（可加 ?open=1&theme=dark）';
  }, []);

  return (
    <div className="siu-preview">
      <div className="siu-preview-card">
        <div className="siu-preview-eyebrow">SuperIU WebUI · Command Palette</div>
        <h1 className="siu-preview-title">⌘K 全局命令面板</h1>
        <p className="siu-preview-desc">
          按 ⌘K / Ctrl+K 唤起，支持中英文与拼音模糊子序列匹配、分组结果与完整键盘导航；
          按 ? 可打开快捷键帮助弹窗。
        </p>

        <div className="siu-preview-actions">
          <button
            type="button"
            className="siu-preview-btn siu-preview-btn--primary"
            onClick={() => setPaletteOpen(true)}
          >
            打开命令面板 <kbd className="siu-kbd">⌘ K</kbd>
          </button>
          <button
            type="button"
            className="siu-preview-btn"
            onClick={() => setShortcutsOpen(true)}
          >
            查看快捷键 <kbd className="siu-kbd">?</kbd>
          </button>
          <button
            type="button"
            className="siu-preview-btn siu-preview-btn--ghost"
            onClick={() => {
              setTheme((value) => (value === 'dark' ? 'light' : 'dark'));
              pushLog('切换深色 / 浅色主题');
            }}
          >
            当前主题：{theme === 'dark' ? '深色' : '浅色'}
          </button>
        </div>

        <div className="siu-preview-meta">
          <span>URL 参数：</span>
          <code>?open=1</code>
          <code>?theme=dark|light</code>
          <span>· 当前：{paramSummary}</span>
        </div>

        <div className="siu-preview-log">
          <div className="siu-preview-log-title">事件日志</div>
          {log.map((line, index) => (
            <div className="siu-preview-log-line" key={`${line}-${index}`}>
              {line}
            </div>
          ))}
        </div>
      </div>

      <CommandPalette
        open={paletteOpen}
        onClose={() => setPaletteOpen(false)}
        bridge={bridge}
        onSelectChat={(projectId, threadId) => {
          pushLog(threadId ? `打开会话：${projectId} / ${threadId}` : `打开主对话：${projectId}`);
        }}
        onSelectView={(view) => {
          pushLog(view === 'inbox' ? '切换到拍板收件箱' : '切换到四列看板');
        }}
        onOpenPanel={(tab) => {
          pushLog(`打开面板：${tab}`);
        }}
        onNewProject={() => {
          pushLog('触发 onNewProject：打开新建项目流程');
        }}
        onOpenSettings={() => {
          pushLog('触发 onOpenSettings：打开设置');
        }}
        onToggleTheme={() => {
          setTheme((value) => (value === 'dark' ? 'light' : 'dark'));
          pushLog('触发 onToggleTheme：切换深色 / 浅色主题');
        }}
      />

      <ShortcutsModal open={shortcutsOpen} onClose={() => setShortcutsOpen(false)} />
    </div>
  );
}

const rootElement = document.getElementById('root');
if (rootElement) {
  createRoot(rootElement).render(<PreviewApp />);
}
