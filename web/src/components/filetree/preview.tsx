import React, { useEffect, useState } from 'react';
import { createRoot } from 'react-dom/client';
import type { ApiBridge, ContextData, ContextFile } from '../../api/types';
import { ProjectFileTree, type FileEntry } from './ProjectFileTree';

function mockFile(path: string, size: number): FileEntry {
  return {
    path,
    name: path.split('/').pop() || path,
    type: 'file',
    size,
  };
}

function mockDir(path: string, children: FileEntry[]): FileEntry {
  return {
    path,
    name: path.split('/').pop() || path,
    type: 'dir',
    children,
  };
}

// 5 top-level directories, 25 files.
const MOCK_TREE: FileEntry[] = [
  mockDir('src', [
    mockFile('src/main.tsx', 1840),
    mockFile('src/components/App.tsx', 5230),
    mockFile('src/components/SettingsModal.tsx', 21400),
    mockFile('src/components/ProjectFileTree.tsx', 24800),
    mockFile('src/hooks/useSettings.ts', 3120),
    mockFile('src/api/client.ts', 4620),
    mockFile('src/styles/theme.css', 7820),
    mockFile('src/utils/format.ts', 2280),
  ]),
  mockDir('web', [
    mockFile('web/index.html', 1240),
    mockFile('web/preview-filetree.html', 1620),
    mockFile('web/preview-settings.html', 1480),
    mockFile('web/styles/tokens.css', 6120),
    mockFile('web/assets/logo.svg', 840),
  ]),
  mockDir('internal', [
    mockFile('internal/server/rpc.go', 8320),
    mockFile('internal/server/files.go', 10450),
    mockFile('internal/server/context.go', 6140),
    mockFile('internal/chat/merge.go', 9280),
    mockFile('internal/config/config.go', 4320),
  ]),
  mockDir('docs', [
    mockFile('docs/README.md', 3320),
    mockFile('docs/ARCHITECTURE.md', 8860),
    mockFile('docs/CHANGELOG.md', 14200),
    mockFile('docs/guides/onboarding.md', 4560),
  ]),
  mockDir('tests', [
    mockFile('tests/treeUtils.test.ts', 3240),
    mockFile('tests/api.test.ts', 2180),
    mockFile('tests/e2e/settings.spec.ts', 4860),
  ]),
];

function flattenFiles(entries: FileEntry[]): FileEntry[] {
  const result: FileEntry[] = [];
  const visit = (list: FileEntry[]) => {
    for (const entry of list) {
      if (entry.type === 'file') result.push(entry);
      else if (entry.children) visit(entry.children);
    }
  };
  visit(entries);
  return result;
}

const MOCK_SIZES = new Map(flattenFiles(MOCK_TREE).map((entry) => [entry.path, entry.size ?? 0]));
const contextFiles: string[] = [
  'src/components/SettingsModal.tsx',
  'docs/ARCHITECTURE.md',
];
const pinnedFiles = new Set<string>(['docs/ARCHITECTURE.md']);

function delay(ms: number): Promise<void> {
  return new Promise((resolve) => window.setTimeout(resolve, ms));
}

async function mockLoadFiles(_projectId: string, _subPath?: string): Promise<FileEntry[]> {
  await delay(140);
  return MOCK_TREE;
}

const MOCK_BRIDGE: ApiBridge = {
  getBootstrap: async () => ({
    projects: [
      {
        id: 'superiu',
        name: 'SuperIU',
        path: '/root/xkfnb/superiu',
        machine: '本机',
        leadAgent: 'claude',
        leadStatus: 'working',
      },
    ],
    activeProjectId: 'superiu',
    threads: [],
    tasks: [],
    inbox: [],
    models: [],
    connection: { ok: true, label: 'preview mock', serverName: 'mock-superiud' },
  }),
  getMessages: async () => ({ messages: [], hasMore: false }),
  getWorkerDetail: async () => {
    throw new Error('getWorkerDetail is not available in filetree preview');
  },
  getTaskDetail: async () => {
    throw new Error('getTaskDetail is not available in filetree preview');
  },
  getContext: async ({ projectId }): Promise<ContextData> => {
    await delay(25);
    const files: ContextFile[] = contextFiles.map((path) => ({
      path,
      pinned: pinnedFiles.has(path),
      addedBy: '用户',
      size: MOCK_SIZES.get(path),
    }));
    return { projectId, notes: [], files };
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
  setPinnedFile: async ({ path, pinned }) => {
    await delay(35);
    if (pinned) pinnedFiles.add(path);
    else pinnedFiles.delete(path);
    return { ok: true };
  },
  addContextFile: async ({ path }) => {
    await delay(60);
    if (!contextFiles.includes(path)) contextFiles.push(path);
    return { ok: true };
  },
  removeContextFile: async ({ path }) => {
    const index = contextFiles.indexOf(path);
    if (index >= 0) contextFiles.splice(index, 1);
    pinnedFiles.delete(path);
    return { ok: true };
  },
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

const previewParams =
  typeof window !== 'undefined' ? new URLSearchParams(window.location.search) : new URLSearchParams();
const previewInitialTheme: 'light' | 'dark' = previewParams.get('theme') === 'dark' ? 'dark' : 'light';
const previewInitialOpen = previewParams.get('open') === '1';
const previewInitialCompact = previewParams.get('compact') === '1';

function PreviewApp() {
  const [theme, setTheme] = useState<'light' | 'dark'>(previewInitialTheme);
  const [open, setOpen] = useState(previewInitialOpen);
  const [compactMode, setCompactMode] = useState(previewInitialCompact);
  const [mockContext, setMockContext] = useState<ContextFile[]>([]);

  useEffect(() => {
    document.documentElement.dataset.theme = theme;
  }, [theme]);

  useEffect(() => {
    let active = true;
    const refresh = async () => {
      try {
        const context = await MOCK_BRIDGE.getContext({ projectId: 'superiu' });
        if (active) setMockContext(context.files);
      } catch {
        // ignore preview refresh errors
      }
    };
    void refresh();
    const timer = window.setInterval(() => void refresh(), 400);
    return () => {
      active = false;
      window.clearInterval(timer);
    };
  }, []);

  const openModal = () => {
    setCompactMode(false);
    setOpen(true);
  };

  const toggleCompact = () => {
    setOpen(false);
    setCompactMode((value) => !value);
  };

  return (
    <div className="siu-ft-preview-page">
      <main className="siu-ft-preview-shell">
        <div className="siu-ft-preview-eyebrow">SuperIU WebUI · Component Preview</div>
        <h1>
          项目文件树 <span>ProjectFileTree</span>
        </h1>
        <p className="siu-ft-preview-lead">
          支持目录展开、文件名搜索、目录级联勾选、批量添加到 Context 或添加并置顶、双击预览与键盘导航。
          当前使用 Mock loadFiles 与 MockBridge 提供 5 个目录、25 个文件的逼真树。
        </p>
        <div className="siu-ft-preview-meta">
          <span className="siu-ft-preview-chip">Mock loadFiles · 5 目录 · 25 文件</span>
          <span className="siu-ft-preview-chip">初始已添加 2 个文件</span>
          <span className="siu-ft-preview-chip">主题：{theme === 'dark' ? '深色' : '浅色'}</span>
        </div>
        <div className="siu-ft-preview-actions">
          <button type="button" className="siu-filetree-btn is-primary" onClick={openModal}>
            打开文件选择器
          </button>
          <button
            type="button"
            className={`siu-filetree-btn${theme === 'light' ? ' is-primary' : ''}`}
            onClick={() => setTheme('light')}
          >
            浅色
          </button>
          <button
            type="button"
            className={`siu-filetree-btn${theme === 'dark' ? ' is-primary' : ''}`}
            onClick={() => setTheme('dark')}
          >
            深色
          </button>
          <button
            type="button"
            className={`siu-filetree-btn${compactMode ? ' is-primary' : ''}`}
            onClick={toggleCompact}
          >
            {compactMode ? '关闭紧凑预览' : '紧凑模式预览'}
          </button>
        </div>
        <div className="siu-ft-preview-hint">
          支持查询参数：<code>?open=1</code>、<code>?theme=dark</code>、<code>?theme=light</code>、
          <code>?compact=1</code>
        </div>

        <div className="siu-ft-preview-meta" aria-label="Mock Context 状态">
          <span className="siu-ft-preview-chip">
            Mock Context：{mockContext.length} 个文件 · 置顶{' '}
            {mockContext.filter((file) => file.pinned).length} 个
          </span>
          {mockContext.map((file) => (
            <span key={file.path} className="siu-ft-preview-chip">
              {file.pinned ? '置顶 · ' : ''}
              {file.path}
            </span>
          ))}
        </div>

        {compactMode ? (
          <div className="siu-ft-preview-compact-wrap">
            <ProjectFileTree
              compact
              projectId="superiu"
              bridge={MOCK_BRIDGE}
              loadFiles={mockLoadFiles}
            />
          </div>
        ) : null}
      </main>

      {!compactMode ? (
        <ProjectFileTree
          open={open}
          projectId="superiu"
          bridge={MOCK_BRIDGE}
          loadFiles={mockLoadFiles}
          onClose={() => setOpen(false)}
        />
      ) : null}
    </div>
  );
}

const rootElement = document.getElementById('root');
if (rootElement) {
  createRoot(rootElement).render(<PreviewApp />);
}
