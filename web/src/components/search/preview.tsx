import React, { useEffect, useMemo, useState } from 'react';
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
import { SearchView } from './SearchView';
import './SearchView.css';

function textMessage(
  id: string,
  role: ChatMessage['role'],
  createdAt: string,
  text: string,
  extra: Partial<ChatMessage> = {},
): ChatMessage {
  return {
    id,
    role,
    createdAt,
    parts: [{ type: 'text', text }],
    ...extra,
  };
}

function toolMessage(
  id: string,
  createdAt: string,
  text: string,
  toolSummary: string,
  toolResult: string,
  extra: Partial<ChatMessage> = {},
): ChatMessage {
  return {
    id,
    role: 'assistant',
    createdAt,
    parts: [
      { type: 'text', text },
      {
        type: 'tool',
        tool: {
          id: `tool-${id}`,
          name: 'Bash',
          summary: toolSummary,
          result: toolResult,
          status: 'done',
        },
      },
    ],
    ...extra,
  };
}

const DIFF_FILES: DiffFile[] = [
  {
    path: 'web/src/components/search/SearchView.tsx',
    status: 'A',
    additions: 612,
    deletions: 0,
    diff: '@@ -0,0 +1,4 @@\n+export function SearchView() {\n+  // global message search\n+}',
  },
  {
    path: 'web/src/components/search/searchIndex.ts',
    status: 'A',
    additions: 236,
    deletions: 0,
    diff: '@@ -0,0 +1,3 @@\n+export function searchMessagesLocal() {\n+  // pure local search\n+}',
  },
  {
    path: 'web/src/components/search/SearchView.css',
    status: 'A',
    additions: 742,
    deletions: 0,
    diff: '@@ -0,0 +1,2 @@\n+:root { --siu-mark-bg: #fde68a; }\n+[data-theme="dark"] { --siu-mark-bg: rgba(250, 204, 21, 0.28); }',
  },
];

const LONG_DECISION =
  '我们复盘了上一轮的实现：团队决定把命令面板做成 ⌘K 全局浮层，支持拼音和中文模糊搜索，并且把搜索历史消息的能力放到独立的全局搜索页，方便跨项目定位某次决策或 bug 讨论。这个决策会记录在项目 Context 的置顶笔记里。';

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
      id: 'th-cmd',
      projectId: 'proj-superiu',
      taskId: 'task-01',
      title: '⌘K 命令面板交互设计',
      agent: 'claude',
      model: 'claude-opus-4-1',
      status: 'working',
      gtd: 'in_progress',
      summary: '命令面板分组、键盘导航与焦点管理',
      stepDone: 4,
      stepTotal: 6,
      branch: 'feat/webui-command',
      contextPercent: 42,
      costUsd: 1.28,
      updatedAt: '2025-01-15T09:42:00Z',
    },
    {
      id: 'th-theme',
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
      id: 'th-kanban',
      projectId: 'proj-webui',
      taskId: 'task-02',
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
      id: 'th-diff',
      projectId: 'proj-webui',
      taskId: 'task-02',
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
      id: 'th-memory',
      projectId: 'proj-lab',
      taskId: 'task-03',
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
      id: 'th-dispatch',
      projectId: 'proj-lab',
      taskId: 'task-03',
      title: '多 Agent 派工调度',
      agent: 'claude',
      model: 'claude-opus-4-1',
      status: 'needs_input',
      gtd: 'in_progress',
      summary: '按批次分派线程并汇总进度',
      stepDone: 6,
      stepTotal: 9,
      branch: 'feat/dispatch-batch',
      contextPercent: 64,
      costUsd: 3.42,
      updatedAt: '2025-01-15T09:38:00Z',
    },
  ];

  private tasks: FeatureTask[] = [
    {
      id: 'task-01',
      projectId: 'proj-superiu',
      title: '实现 ⌘K 全局命令面板与搜索',
      status: 'running',
      description: '命令面板、全局搜索页与快捷键帮助',
      threadIds: ['th-cmd', 'th-theme'],
      stepDone: 7,
      stepTotal: 12,
      updatedAt: '2025-01-15T09:42:00Z',
    },
    {
      id: 'task-02',
      projectId: 'proj-webui',
      title: 'WebUI 工作台核心视图',
      status: 'running',
      description: '看板、上下文、Diff 与侧栏',
      threadIds: ['th-kanban', 'th-diff'],
      stepDone: 9,
      stepTotal: 18,
      updatedAt: '2025-01-15T09:10:00Z',
    },
    {
      id: 'task-03',
      projectId: 'proj-lab',
      title: '多 Agent 协作能力',
      status: 'todo',
      description: '派工批次与记忆整理',
      threadIds: ['th-memory', 'th-dispatch'],
      stepDone: 0,
      stepTotal: 6,
      updatedAt: '2025-01-15T09:38:00Z',
    },
  ];

  private inbox: InboxItem[] = [
    {
      id: 'inbox-01',
      projectId: 'proj-superiu',
      threadId: 'th-cmd',
      threadTitle: '⌘K 命令面板交互设计',
      kind: 'review',
      title: '命令面板空态文案待确认',
      detail: '请确认是否显示热门建议搜索词。',
      createdAt: '2025-01-15T09:22:00Z',
    },
    {
      id: 'inbox-02',
      projectId: 'proj-lab',
      threadId: 'th-dispatch',
      threadTitle: '多 Agent 派工调度',
      kind: 'question',
      title: '是否需要展示批次成本汇总？',
      detail: '当前 Mock 仅展示进度与状态。',
      options: ['展示成本', '暂不展示'],
      createdAt: '2025-01-15T09:12:00Z',
    },
  ];

  private models: ModelOption[] = [
    { id: 'claude-opus-4-1', label: 'Claude Opus 4.1', group: 'Anthropic' },
    { id: 'gpt-5', label: 'GPT-5', group: 'OpenAI' },
    { id: 'o3', label: 'o3', group: 'OpenAI' },
    { id: 'gemini-2.5-pro', label: 'Gemini 2.5 Pro', group: 'Google' },
  ];

  private messages: Record<string, ChatMessage[]> = {
    'proj-superiu:main': [
      textMessage('msg-su-main-1', 'user', '2025-01-15T09:00:00Z', LONG_DECISION, { authorLabel: '你' }),
      toolMessage(
        'msg-su-main-2',
        '2025-01-15T09:02:00Z',
        '收到，我会先实现命令面板的分组结果与键盘导航，并补充快捷键帮助弹窗。',
        '运行命令面板交互测试',
        '全部 14 项 Chromium 检查通过，包含快捷键与焦点陷阱用例',
        { authorLabel: 'Claude Code', agent: 'claude', model: 'claude-opus-4-1' },
      ),
      textMessage(
        'msg-su-main-3',
        'user',
        '2025-01-15T09:05:00Z',
        '顺便检查一下 Safari 下 backdrop-filter 的 bug，之前折叠侧栏动画有抖动。',
        { authorLabel: '你' },
      ),
      toolMessage(
        'msg-su-main-4',
        '2025-01-15T09:07:00Z',
        '已定位：backdrop-filter 与 transform 同时动画导致抖动，建议拆分过渡属性。这是主题适配里需要规避的 bug。',
        '检查 Safari 动画兼容性',
        '确认 backdrop-filter 与 transform 同时动画会触发抖动',
        { authorLabel: 'Claude Code', agent: 'claude', model: 'claude-opus-4-1' },
      ),
    ],
    'proj-superiu:th-cmd': [
      textMessage(
        'msg-cmd-1',
        'user',
        '2025-01-15T09:20:00Z',
        '命令面板的搜索框要支持 250ms 防抖，输入中文或拼音都能找到命令和会话。',
        { authorLabel: '你' },
      ),
      toolMessage(
        'msg-cmd-2',
        '2025-01-15T09:24:00Z',
        '已实现命令面板，并补充了快捷键提示条；当前正在校对空态文案。',
        '运行搜索索引单测',
        '6 个纯函数断言全部通过，覆盖高亮区间与 snippet 截取',
        { authorLabel: 'Claude Code', agent: 'claude', model: 'claude-opus-4-1' },
      ),
      textMessage(
        'msg-cmd-3',
        'user',
        '2025-01-15T09:28:00Z',
        '这个决策需要记录到 Context 面板，避免后续回归。',
        { authorLabel: '你' },
      ),
    ],
    'proj-superiu:th-theme': [
      textMessage(
        'msg-theme-1',
        'assistant',
        '2025-01-15T09:30:00Z',
        '主题变量统一使用 --siu-* 双重回退，暗色模式下确保对比度。',
        { authorLabel: 'Pi', agent: 'pi', model: 'gpt-5' },
      ),
      textMessage(
        'msg-theme-2',
        'user',
        '2025-01-15T09:33:00Z',
        '暗色主题里命令面板的边框太亮，调整一下。',
        { authorLabel: '你' },
      ),
    ],
    'proj-webui:main': [
      textMessage(
        'msg-web-main-1',
        'user',
        '2025-01-15T08:30:00Z',
        '前端工作台先做全局搜索页，支持按项目、会话范围和角色过滤。',
        { authorLabel: '你' },
      ),
      textMessage(
        'msg-web-main-2',
        'assistant',
        '2025-01-15T08:32:00Z',
        '好的，我会优先尝试 /api/searchMessages，失败时回退到本地客户端搜索。',
        { authorLabel: 'Pi', agent: 'pi', model: 'gpt-5' },
      ),
    ],
    'proj-webui:th-kanban': [
      textMessage(
        'msg-kanban-1',
        'user',
        '2025-01-15T08:40:00Z',
        '看板需要四列：todo / running / review / done，并支持拖拽排序。',
        { authorLabel: '你' },
      ),
      toolMessage(
        'msg-kanban-2',
        '2025-01-15T08:48:00Z',
        '已完成四列看板，相关 bug 已修复。',
        '运行看板排序单测',
        '3 个用例通过，拖拽排序状态同步正常',
        { authorLabel: 'Claude Code', agent: 'claude', model: 'claude-opus-4-1' },
      ),
    ],
    'proj-webui:th-diff': [
      toolMessage(
        'msg-diff-1',
        '2025-01-15T09:00:00Z',
        'Diff 面板会展示统一 diff，并用绿色/红色标记增删行。',
        '生成差异摘要',
        'diff 渲染正常，新增 3 个文件',
        { authorLabel: 'Pi', agent: 'pi', model: 'gpt-5' },
      ),
      textMessage(
        'msg-diff-2',
        'user',
        '2025-01-15T09:08:00Z',
        '搜索一下之前的 bug 讨论，看看差异渲染有没有遗漏。',
        { authorLabel: '你' },
      ),
    ],
    'proj-lab:main': [
      textMessage(
        'msg-lab-main-1',
        'user',
        '2025-01-14T16:00:00Z',
        '实验性功能先在独立 worktree 开发，验证后再合并。',
        { authorLabel: '你' },
      ),
      textMessage(
        'msg-lab-main-2',
        'assistant',
        '2025-01-14T16:05:00Z',
        '已创建 feat/webui-search worktree，并准备好 MockBridge 预览数据。',
        { authorLabel: 'Codex', agent: 'codex', model: 'o3' },
      ),
    ],
    'proj-lab:th-memory': [
      textMessage(
        'msg-memory-1',
        'user',
        '2025-01-14T17:10:00Z',
        '把记忆笔记按项目分组，并标记来源和更新时间。',
        { authorLabel: '你' },
      ),
      textMessage(
        'msg-memory-2',
        'assistant',
        '2025-01-14T17:30:00Z',
        '已完成记忆整理，重复笔记已合并，并保留了原始来源。',
        { authorLabel: 'Codex', agent: 'codex', model: 'o3' },
      ),
    ],
    'proj-lab:th-dispatch': [
      textMessage(
        'msg-dispatch-1',
        'user',
        '2025-01-15T09:20:00Z',
        '派工调度要限制并发，最多同时跑 6 个会话。',
        { authorLabel: '你' },
      ),
      textMessage(
        'msg-dispatch-2',
        'assistant',
        '2025-01-15T09:38:00Z',
        '已实现并发限制和批次进度汇总，等待确认是否需要展示成本。',
        { authorLabel: 'Claude Code', agent: 'claude', model: 'claude-opus-4-1' },
      ),
    ],
  };

  private contexts: Record<string, ContextData> = {
    'proj-superiu': {
      projectId: 'proj-superiu',
      instructions: '优先保证搜索与命令面板的键盘可达性。',
      notes: [
        {
          id: 'note-01',
          text: '命令面板与全局搜索共享 --siu-* 设计变量。',
          source: 'user',
          pinned: true,
          rev: 1,
          createdAt: '2025-01-14T10:00:00Z',
          updatedAt: '2025-01-14T10:00:00Z',
        },
      ],
      files: [
        {
          path: 'web/src/components/search/SearchView.tsx',
          pinned: true,
          addedBy: 'user',
          size: 18240,
        },
      ],
    },
    'proj-webui': { projectId: 'proj-webui', notes: [], files: [] },
    'proj-lab': { projectId: 'proj-lab', notes: [], files: [] },
  };

  async getBootstrap(): Promise<BootstrapData> {
    return {
      projects: this.projects.map((project) => ({ ...project })),
      activeProjectId: this.projects[0]?.id,
      threads: this.threads.map((thread) => ({ ...thread })),
      tasks: this.tasks.map((task) => ({ ...task, threadIds: [...task.threadIds] })),
      inbox: this.inbox.map((item) => ({ ...item })),
      models: this.models.map((model) => ({ ...model })),
      connection: { ok: true, label: 'Mock Bridge · 本地搜索预览', serverName: 'preview' },
    };
  }

  async getMessages(params: GetMessagesParams): Promise<GetMessagesResult> {
    const key = `${params.projectId}:${params.threadId ?? 'main'}`;
    const messages = this.messages[key] ?? [];
    const thread = params.threadId ? this.threads.find((item) => item.id === params.threadId) : undefined;
    const project = this.projects.find((item) => item.id === params.projectId);
    return {
      messages: messages.map((message) => ({ ...message, parts: [...message.parts] })),
      hasMore: false,
      title: thread?.title ?? `${project?.name ?? params.projectId} · 主对话`,
    };
  }

  async getWorkerDetail(params: { threadId: string }): Promise<WorkerDetail> {
    const thread = this.threads.find((item) => item.id === params.threadId);
    if (!thread) throw new Error(`Thread not found: ${params.threadId}`);
    const result = await this.getMessages({ projectId: thread.projectId, threadId: thread.id });
    return {
      thread,
      messages: result.messages,
      git: this.buildGitStatus(),
      todos: [
        { text: '梳理搜索范围与字段', done: true },
        { text: '完成本地回退搜索与测试', done: false },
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
    return {
      ok: true,
      message: textMessage(`msg-${++this.seq}`, 'user', new Date().toISOString(), params.text, {
        authorLabel: '你',
      }),
    };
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

  async editMemory(params: {
    projectId: string;
    id: string;
    text: string;
    rev: number;
  }): Promise<{ ok: boolean; note?: MemoryNote; error?: string }> {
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
      branch: 'feat/webui-search',
      ahead: 2,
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
  const initialQuery = useMemo(() => {
    const value = new URLSearchParams(window.location.search).get('q');
    return value && value.length > 0 ? value : undefined;
  }, []);
  const [theme, setTheme] = useState<'light' | 'dark'>(resolveInitialTheme);
  const [lastCallback, setLastCallback] = useState('等待交互…');
  const [bridge] = useState(() => new MockBridge());

  useEffect(() => {
    document.documentElement.dataset.theme = theme;
    document.documentElement.style.colorScheme = theme;
    document.body.style.margin = '0';
    document.body.style.background = theme === 'dark' ? '#0e0f12' : '#f3f4f7';
  }, [theme]);

  return (
    <div className="siu-searchview-preview">
      <div className="siu-searchview-preview-toolbar">
        <div className="siu-searchview-preview-brand">
          <span className="siu-searchview-preview-dot" />
          SuperIU WebUI · 全局会话搜索预览
        </div>
        <div className="siu-searchview-preview-actions">
          <span className="siu-searchview-preview-callback" data-testid="search-callback">
            {lastCallback}
          </span>
          <button
            type="button"
            className="siu-searchview-preview-theme"
            onClick={() => setTheme((value) => (value === 'dark' ? 'light' : 'dark'))}
          >
            主题：{theme === 'dark' ? '深色' : '浅色'}
          </button>
        </div>
      </div>

      <SearchView
        bridge={bridge}
        initialQuery={initialQuery}
        onOpenChat={(projectId, threadId, messageId) => {
          setLastCallback(
            `onOpenChat(${projectId}, ${threadId ?? '主对话'}, ${messageId ?? '-'})`,
          );
        }}
        onClose={() => setLastCallback('onClose()')}
      />
    </div>
  );
}

const rootElement = document.getElementById('root');
if (rootElement) {
  createRoot(rootElement).render(<PreviewApp />);
}
