import React, { StrictMode, useState } from 'react';
import { createRoot } from 'react-dom/client';
import type {
  ApiBridge,
  ContextData,
  ContextFile,
  MemoryNote,
  ModelOption,
  Project,
} from '../../api/types';
import { SettingsModal, type SettingsSection } from './SettingsModal';
import { loadSettings, saveSettings, useSettings } from './settingsStore';

const SECTION_IDS: SettingsSection[] = [
  'general',
  'appearance',
  'engine',
  'context',
  'connection',
];

const SECTION_LABELS: Record<SettingsSection, string> = {
  general: '通用',
  appearance: '外观',
  engine: '主对话与模型',
  context: '记忆与 Context',
  connection: '连接',
};

function parseSection(value: string | null): SettingsSection | undefined {
  if (!value) return undefined;
  return SECTION_IDS.includes(value as SettingsSection) ? (value as SettingsSection) : undefined;
}

const previewQuery =
  typeof window !== 'undefined' ? new URLSearchParams(window.location.search) : new URLSearchParams();
const previewInitialSection = parseSection(previewQuery.get('section'));
const previewInitialOpen = previewQuery.get('open') === '1';
const previewTheme = previewQuery.get('theme');

if (
  typeof window !== 'undefined' &&
  (previewTheme === 'dark' || previewTheme === 'light')
) {
  const current = loadSettings();
  if (current.theme !== previewTheme) {
    saveSettings({ ...current, theme: previewTheme });
  }
}

function minutesAgo(minutes: number): string {
  return new Date(Date.now() - minutes * 60_000).toISOString();
}

const MOCK_PROJECTS: Project[] = [
  {
    id: 'superiu',
    name: 'SuperIU',
    path: '/root/xkfnb/superiu',
    machine: '本机',
    color: '#6366f1',
    leadAgent: 'claude',
    leadModel: 'claude-sonnet-4-5',
    leadStatus: 'working',
  },
  {
    id: 'alma-desktop',
    name: 'Alma Desktop',
    path: '/root/alma',
    machine: 'dev (ubuntu2604-xkf)',
    remote: true,
    color: '#10a37f',
    leadAgent: 'codex',
    leadModel: 'gpt-5.2-codex',
    leadStatus: 'idle',
  },
  {
    id: 'docs-site',
    name: 'Docs Site',
    path: '/root/docs',
    machine: '本机',
    color: '#a855f7',
    leadAgent: 'pi',
    leadStatus: 'idle',
  },
];

const MOCK_MODELS: ModelOption[] = [
  { id: 'claude-sonnet-4-5', label: 'Claude Sonnet 4.5', group: 'Anthropic' },
  { id: 'claude-opus-4-1', label: 'Claude Opus 4.1', group: 'Anthropic' },
  { id: 'gpt-5.2-codex', label: 'GPT-5.2 Codex', group: 'OpenAI' },
  { id: 'gpt-5.1', label: 'GPT-5.1', group: 'OpenAI' },
  { id: 'gemini-2.5-pro', label: 'Gemini 2.5 Pro', group: 'Google' },
  { id: 'agy-pro', label: 'AGY Pro', group: 'Antigravity' },
  { id: 'pi-local', label: 'Pi Local', group: 'Local' },
];

const MOCK_NOTES: Record<string, MemoryNote[]> = {
  superiu: [
    {
      id: 'note-1',
      text: 'WebUI 视觉严格对标 Alma：中性色、克制的边框与阴影，避免过度装饰。',
      source: 'SuperIU',
      pinned: true,
      rev: 3,
      updatedAt: minutesAgo(12),
    },
    {
      id: 'note-2',
      text: '特性开发必须在独立 worktree / 分支进行，测试通过后合入 master。',
      source: '用户',
      rev: 2,
      updatedAt: minutesAgo(42),
    },
    {
      id: 'note-3',
      text: '发版只在 master 操作，版本号唯一位置为 packages/desktop/package.json。',
      source: '用户',
      rev: 1,
      updatedAt: minutesAgo(95),
    },
    {
      id: 'note-4',
      text: '这是一条较旧的记忆，用于验证记忆概览只展示最近 3 条摘要。',
      source: 'Claude Code',
      rev: 1,
      updatedAt: minutesAgo(60 * 26),
    },
  ],
  'alma-desktop': [
    {
      id: 'note-a1',
      text: 'Alma 设置窗口使用左侧分类导航与右侧分组卡片表单。',
      source: 'SuperIU',
      rev: 1,
      updatedAt: minutesAgo(30),
    },
    {
      id: 'note-a2',
      text: '桌面通知仅在用户明确开启后请求浏览器权限。',
      source: '用户',
      rev: 1,
      updatedAt: minutesAgo(180),
    },
  ],
  'docs-site': [],
};

const MOCK_FILES: Record<string, ContextFile[]> = {
  superiu: [
    { path: 'AGENTS.md', pinned: true, addedBy: '用户', size: 981 },
    { path: 'web/src/api/types.ts', pinned: true, addedBy: 'SuperIU', size: 7314 },
    { path: 'CHANGELOG.md', pinned: false, addedBy: '用户', size: 153801 },
  ],
  'alma-desktop': [{ path: 'README.md', pinned: true, addedBy: '用户', size: 8363 }],
  'docs-site': [],
};

function delay(ms: number): Promise<void> {
  return new Promise((resolve) => window.setTimeout(resolve, ms));
}

const MOCK_BRIDGE: ApiBridge = {
  getBootstrap: async () => {
    await delay(140);
    return {
      projects: MOCK_PROJECTS,
      activeProjectId: 'superiu',
      threads: [],
      tasks: [],
      inbox: [],
      models: MOCK_MODELS,
      connection: {
        ok: true,
        label: 'RPC 已连接 · ws://127.0.0.1:7842',
        serverName: 'superiud-dev',
      },
    };
  },
  getContext: async ({ projectId }): Promise<ContextData> => {
    await delay(180);
    return {
      projectId,
      instructions: '预览用 Mock Context：所有数据均为静态示例。',
      notes: MOCK_NOTES[projectId] ?? [],
      files: MOCK_FILES[projectId] ?? [],
    };
  },
  getMessages: async () => ({ messages: [], hasMore: false }),
  getWorkerDetail: async () => {
    throw new Error('getWorkerDetail is not available in settings preview');
  },
  getTaskDetail: async () => {
    throw new Error('getTaskDetail is not available in settings preview');
  },
  getProjectDiff: async () => ({ files: [] }),
  sendMessage: async () => ({ ok: true }),
  interrupt: async () => ({ ok: true }),
  answerInbox: async () => ({ ok: true }),
  createTask: async ({ projectId, title, description }) => ({
    id: `task-${Date.now()}`,
    projectId,
    title,
    status: 'todo',
    description,
    threadIds: [],
    updatedAt: new Date().toISOString(),
  }),
  updateTaskStatus: async () => ({ ok: true }),
  remember: async ({ text }) => ({
    ok: true,
    note: {
      id: `note-${Date.now()}`,
      text,
      source: '用户',
      rev: 1,
      updatedAt: new Date().toISOString(),
    },
  }),
  editMemory: async () => ({ ok: true }),
  setPinnedFile: async () => ({ ok: true }),
  addContextFile: async () => ({ ok: true }),
  removeContextFile: async () => ({ ok: true }),
  createProject: async ({ name, path, machine, leadAgent, leadModel }) => ({
    id: `project-${Date.now()}`,
    name,
    path,
    machine,
    leadAgent,
    leadModel,
  }),
  setLead: async () => ({ ok: true }),
  setRightPanel: async () => ({ ok: true }),
  onEvent: () => () => {},
};

function PreviewApp() {
  const [settings] = useSettings();
  const [open, setOpen] = useState(previewInitialOpen);
  const [section, setSection] = useState<SettingsSection>(previewInitialSection ?? 'general');
  const [contextNotice, setContextNotice] = useState<string | null>(null);

  const openSection = (next: SettingsSection) => {
    setSection(next);
    setOpen(true);
  };

  return (
    <div className="siu-preview-page">
      <main className="siu-preview-shell">
        <div className="siu-preview-eyebrow">SuperIU WebUI · Component Preview</div>
        <h1>
          设置弹窗 <span>SettingsModal</span>
        </h1>
        <p className="siu-preview-lead">
          左侧分类导航 + 右侧分组卡片表单，所有控件均写入 localStorage 并实时同步。当前使用
          MockBridge 提供模型列表、项目列表、Context 记忆与连接状态。
        </p>
        <div className="siu-preview-meta">
          <span className="siu-preview-chip">主题：{settings.theme}</span>
          <span className="siu-preview-chip">字号：{settings.fontSize}</span>
          <span className="siu-preview-chip">默认 Agent：{settings.defaultLeadAgent}</span>
          <span className="siu-preview-chip">
            默认模型：{settings.defaultLeadModel || '跟随 Agent'}
          </span>
          {contextNotice ? (
            <span className="siu-preview-chip">Context 跳转：{contextNotice}</span>
          ) : null}
        </div>
        <div className="siu-preview-actions">
          <button
            type="button"
            className="siu-button siu-button-primary"
            onClick={() => setOpen(true)}
          >
            打开设置
          </button>
          {SECTION_IDS.map((id) => (
            <button
              key={id}
              type="button"
              className="siu-button"
              onClick={() => openSection(id)}
            >
              {SECTION_LABELS[id]}
            </button>
          ))}
        </div>
        <div className="siu-preview-hint">
          支持查询参数：<code>?open=1</code>、<code>?section=appearance</code>、
          <code>?theme=dark</code>、<code>?theme=light</code>
        </div>
      </main>

      <SettingsModal
        open={open}
        onClose={() => setOpen(false)}
        bridge={MOCK_BRIDGE}
        initialSection={section}
        onOpenContext={(projectId) => {
          setContextNotice(projectId);
          console.info('[settings-preview] open context for project:', projectId);
        }}
      />
    </div>
  );
}

const rootElement = document.getElementById('root');
if (rootElement) {
  createRoot(rootElement).render(
    <StrictMode>
      <PreviewApp />
    </StrictMode>,
  );
}
