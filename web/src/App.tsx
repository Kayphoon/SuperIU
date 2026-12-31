import * as React from 'react';
import './styles/tokens.css';
import './styles/alma-theme.css';
import './styles/app.css';
import type { ApiBridge, BootstrapData, ContextData, GitStatus, PushEvent, WorkerThread } from './api/types';
import { ChatView } from './components/chat';
import {
  BoardView,
  IconRail,
  InboxView,
  RightPanel,
  Sidebar,
  type MainView,
  type RightTab,
} from './components/placeholder/PlaceholderPanels';

type Theme = 'light' | 'dark';

function parseInitialQuery() {
  const params = new URLSearchParams(window.location.search);
  const viewParam = params.get('view') || '';
  const rightTabParam = params.get('rightTab') || '';
  const rightTab: RightTab =
    rightTabParam === 'tasks' || rightTabParam === 'context' || rightTabParam === 'diff'
      ? rightTabParam
      : viewParam === 'tasks' || viewParam === 'context' || viewParam === 'diff'
        ? viewParam
        : 'tasks';
  const view: MainView =
    viewParam === 'inbox' ? 'inbox' : viewParam === 'board' ? 'board' : 'chat';
  const themeParam = params.get('theme');
  const stored = (() => {
    try {
      return window.localStorage.getItem('superiu-theme');
    } catch {
      return null;
    }
  })();
  const theme: Theme =
    themeParam === 'dark' || themeParam === 'light'
      ? themeParam
      : stored === 'dark' || stored === 'light'
        ? stored
        : 'light';
  return {
    theme,
    view,
    rightTab,
    rightOpen: params.get('panel') !== 'closed',
    projectId: params.get('project') || '',
    threadId: params.get('thread') || '',
  };
}

function errorText(e: unknown): string {
  if (e instanceof Error) return e.message;
  if (typeof e === 'string') return e;
  return '未知错误';
}

export function App() {
  const initial = React.useMemo(parseInitialQuery, []);
  const bridge: ApiBridge | undefined = typeof window !== 'undefined' ? window.superiu : undefined;

  const [bootstrap, setBootstrap] = React.useState<BootstrapData | null>(null);
  const [error, setError] = React.useState<string | null>(null);
  const [theme, setTheme] = React.useState<Theme>(initial.theme);
  const [view, setView] = React.useState<MainView>(initial.view);
  const [activeProjectId, setActiveProjectId] = React.useState<string>(initial.projectId);
  const [threadId, setThreadId] = React.useState<string | undefined>(initial.threadId || undefined);
  const [rightTab, setRightTab] = React.useState<RightTab>(initial.rightTab);
  const [rightOpen, setRightOpen] = React.useState<boolean>(initial.rightOpen);
  const [selectedTaskId, setSelectedTaskId] = React.useState<string | undefined>(undefined);
  const [contextData, setContextData] = React.useState<ContextData | null>(null);
  const [diffData, setDiffData] = React.useState<GitStatus | null>(null);
  const [contextTick, setContextTick] = React.useState(0);
  const bootReqRef = React.useRef(0);
  const queryRef = React.useRef(initial);

  /* ------------------------------ theme ------------------------------ */
  React.useEffect(() => {
    document.documentElement.dataset.theme = theme;
    try {
      window.localStorage.setItem('superiu-theme', theme);
    } catch {
      /* localStorage unavailable */
    }
  }, [theme]);

  const toggleTheme = React.useCallback(() => {
    setTheme((prev) => (prev === 'dark' ? 'light' : 'dark'));
  }, []);

  /* ---------------------------- bootstrap ---------------------------- */
  const loadBootstrap = React.useCallback(
    async (silent?: boolean) => {
      if (!bridge) return;
      const req = ++bootReqRef.current;
      try {
        const data = await bridge.getBootstrap();
        if (req !== bootReqRef.current) return;
        setBootstrap(data);
        setError(null);
        const ids = new Set((data.projects ?? []).map((p) => p.id));
        const queryThread = queryRef.current.threadId;
        const queryProject = queryRef.current.projectId;
        setActiveProjectId((prev) => {
          if (prev && ids.has(prev)) return prev;
          if (queryProject && ids.has(queryProject)) return queryProject;
          if (data.activeProjectId && ids.has(data.activeProjectId)) return data.activeProjectId;
          return data.projects?.[0]?.id ?? '';
        });
        if (queryThread) {
          const thread = (data.threads ?? []).find((t) => t.id === queryThread);
          if (thread) setActiveProjectId(thread.projectId);
        }
      } catch (e) {
        if (req === bootReqRef.current && !silent) setError(errorText(e));
      }
    },
    [bridge],
  );

  React.useEffect(() => {
    if (!bridge) {
      setError('window.superiu 不可用：请通过 Go 桥接服务打开页面。');
      return;
    }
    void loadBootstrap();
    const off = bridge.onEvent((ev: PushEvent) => {
      if (ev.type === 'messages') return;
      void loadBootstrap(true);
      if (ev.type === 'context') setContextTick((n) => n + 1);
    });
    return off;
  }, [bridge, loadBootstrap]);

  /* ------------------------ right panel data ------------------------ */
  React.useEffect(() => {
    if (!bridge || !activeProjectId || !rightOpen || rightTab !== 'context') return;
    let alive = true;
    bridge
      .getContext({ projectId: activeProjectId })
      .then((data) => {
        if (alive) setContextData(data);
      })
      .catch(() => {
        if (alive) setContextData(null);
      });
    return () => {
      alive = false;
    };
  }, [bridge, activeProjectId, rightOpen, rightTab, contextTick]);

  React.useEffect(() => {
    if (!bridge || !activeProjectId || !rightOpen || rightTab !== 'diff') return;
    let alive = true;
    bridge
      .getProjectDiff({ projectId: activeProjectId })
      .then((data) => {
        if (alive) setDiffData(data);
      })
      .catch(() => {
        if (alive) setDiffData(null);
      });
    return () => {
      alive = false;
    };
  }, [bridge, activeProjectId, rightOpen, rightTab, contextTick]);

  /* ---------------------------- actions ----------------------------- */
  const handleSelectProject = React.useCallback((projectId: string) => {
    setActiveProjectId(projectId);
    setThreadId(undefined);
    setSelectedTaskId(undefined);
    setView('chat');
  }, []);

  const handleOpenMainChat = React.useCallback((projectId: string) => {
    setActiveProjectId(projectId);
    setThreadId(undefined);
    setView('chat');
  }, []);

  const handleSelectThread = React.useCallback((thread: WorkerThread) => {
    setActiveProjectId(thread.projectId);
    setThreadId(thread.id);
    setView('chat');
  }, []);

  const handleOpenThread = React.useCallback(
    (id: string) => {
      const thread = (bootstrap?.threads ?? []).find((t) => t.id === id);
      if (thread) setActiveProjectId(thread.projectId);
      setThreadId(id);
      setView('chat');
    },
    [bootstrap],
  );

  const handleOpenPanel = React.useCallback((tab: RightTab) => {
    setRightTab(tab);
    setRightOpen(true);
  }, []);

  const handleOpenTask = React.useCallback((taskId: string) => {
    setSelectedTaskId(taskId);
    setRightTab('tasks');
    setRightOpen(true);
  }, []);

  const handleOpenInboxThread = React.useCallback((projectId: string, thread?: string) => {
    setActiveProjectId(projectId);
    setThreadId(thread);
    setView('chat');
  }, []);

  const handleAnswerInbox = React.useCallback(
    async (inboxId: string, optionIndex?: number) => {
      if (!bridge) return;
      try {
        await bridge.answerInbox({ inboxId, optionIndex });
        await loadBootstrap(true);
      } catch (e) {
        setError(errorText(e));
      }
    },
    [bridge, loadBootstrap],
  );

  /* ---------------------------- derived ----------------------------- */
  const activeWorkers = React.useMemo<WorkerThread[]>(
    () =>
      (bootstrap?.threads ?? []).filter(
        (t) => t.projectId === activeProjectId && t.status === 'working',
      ),
    [bootstrap, activeProjectId],
  );

  const inboxCount = bootstrap?.inbox?.length ?? 0;

  return (
    <div className="siu-app">
      <IconRail
        view={view}
        inboxCount={inboxCount}
        theme={theme}
        onViewChange={setView}
        onToggleTheme={toggleTheme}
      />
      <Sidebar
        bootstrap={bootstrap}
        activeProjectId={activeProjectId}
        activeThreadId={threadId}
        view={view}
        theme={theme}
        onSelectProject={handleSelectProject}
        onOpenMainChat={handleOpenMainChat}
        onSelectThread={handleSelectThread}
        onToggleTheme={toggleTheme}
      />

      <main className="siu-app-main">
        {error && !bootstrap && (
          <div className="siu-app-fatal">
            <strong>连接失败</strong>
            <span>{error}</span>
          </div>
        )}
        {!bootstrap && !error && (
          <div className="siu-app-loading">
            <span className="siu-spinner" />
            <span>正在连接 SuperIU…</span>
          </div>
        )}
        {bootstrap && view === 'chat' && activeProjectId && (
          <ChatView
            key={`${activeProjectId}:${threadId ?? 'main'}`}
            projectId={activeProjectId}
            threadId={threadId}
            bridge={bridge}
            activeWorkers={activeWorkers}
            onOpenThread={handleOpenThread}
            onOpenPanel={handleOpenPanel}
            onOpenTask={handleOpenTask}
          />
        )}
        {bootstrap && view === 'inbox' && (
          <InboxView
            bootstrap={bootstrap}
            onAnswer={(id, idx) => void handleAnswerInbox(id, idx)}
            onOpenThread={handleOpenInboxThread}
          />
        )}
        {bootstrap && view === 'board' && (
          <BoardView
            bootstrap={bootstrap}
            projectId={activeProjectId}
            onOpenTask={handleOpenTask}
          />
        )}
      </main>

      {rightOpen ? (
        <RightPanel
          bootstrap={bootstrap}
          projectId={activeProjectId}
          activeTab={rightTab}
          selectedTaskId={selectedTaskId}
          context={contextData}
          diff={diffData}
          onTabChange={setRightTab}
          onClose={() => setRightOpen(false)}
          onOpenTask={handleOpenTask}
          onOpenThread={handleOpenThread}
        />
      ) : (
        <div className="siu-app-right-collapsed">
          <button
            type="button"
            className="siu-icon-btn"
            title="展开右侧面板"
            aria-label="展开右侧面板"
            onClick={() => setRightOpen(true)}
          >
            <svg viewBox="0 0 24 24" width="16" height="16" fill="none" aria-hidden="true">
              <rect x="3.5" y="4.5" width="17" height="15" rx="2.5" stroke="currentColor" strokeWidth="1.6" />
              <path d="M14.5 4.5v15" stroke="currentColor" strokeWidth="1.6" />
            </svg>
          </button>
        </div>
      )}
    </div>
  );
}

export default App;
