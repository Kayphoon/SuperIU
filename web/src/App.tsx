import * as React from 'react';
import './styles/tokens.css';
import './styles/alma-theme.css';
import './styles/app.css';
import type { ApiBridge, BootstrapData, PushEvent, WorkerThread } from './api/types';
import { ChatView } from './components/chat';
import { BoardView, Inbox, RightPanel, Sidebar, type RightPanelTab } from './components/shell';
import { CommandPalette, ShortcutsModal, useGlobalShortcuts } from './components/command';
import { SettingsModal, loadSettings, saveSettings, useSettings, type SettingsSection } from './components/settings';
import { TerminalDrawer } from './components/terminal';
import { TaskOutputs } from './components/outputs';
import { FileViewerModal } from './components/fileviewer';
import { SearchView } from './components/search';
import { ThreadTabs, useOpenTabs, tabKeyOf, type OpenTab } from './components/tabs';
import { ProjectFileTree } from './components/filetree';
import { useInboxNotifier } from './components/notify';
import { UsageBadge } from './components/usage';
import { FeatureProgressBadge } from './components/featureprogress';
import { fetchVisibleBootstrap, isPageHidden, useVisibleResync } from './lib/visibility';

type MainView = 'chat' | 'inbox' | 'board' | 'search';
type Theme = 'light' | 'dark';

function parseInitialQuery() {
  const params = new URLSearchParams(window.location.search);
  const viewParam = params.get('view') || '';
  const tabParam = params.get('tab') || params.get('rightTab') || '';
  const rightTab: RightPanelTab =
    tabParam === 'tasks' || tabParam === 'context' || tabParam === 'diff' || tabParam === 'mergetrain'
      ? tabParam
      : viewParam === 'tasks' || viewParam === 'context' || viewParam === 'diff' || viewParam === 'mergetrain'
        ? viewParam
        : 'tasks';
  const view: MainView =
    viewParam === 'inbox'
      ? 'inbox'
      : viewParam === 'board'
        ? 'board'
        : viewParam === 'search'
          ? 'search'
          : 'chat';
  const themeParam = params.get('theme');
  const theme: Theme | null = themeParam === 'dark' || themeParam === 'light' ? themeParam : null;
  return {
    theme,
    view,
    rightTab,
    rightOpen: params.get('panel') !== 'closed',
    sidebarOpen: params.get('sidebar') !== 'closed',
    projectId: params.get('project') || '',
    threadId: params.get('thread') || '',
    searchQuery: params.get('q') || '',
  };
}

const INITIAL_QUERY = parseInitialQuery();

// Sync the URL ?theme= override into the persisted settings store before the
// first render so document.documentElement.dataset.theme is right on paint.
if (typeof window !== 'undefined') {
  if (INITIAL_QUERY.theme) {
    try {
      const current = loadSettings();
      if (current.theme !== INITIAL_QUERY.theme) {
        saveSettings({ ...current, theme: INITIAL_QUERY.theme });
      }
    } catch {
      /* localStorage unavailable */
    }
    document.documentElement.dataset.theme = INITIAL_QUERY.theme;
  }
}

function errorText(e: unknown): string {
  if (e instanceof Error) return e.message;
  if (typeof e === 'string') return e;
  return '未知错误';
}

function TopbarIcon({
  name,
}: {
  name: 'terminal' | 'search' | 'diff' | 'panel' | 'settings' | 'bell' | 'folder' | 'inbox';
}) {
  switch (name) {
    case 'inbox':
      return (
        <svg viewBox="0 0 16 16" width="14" height="14" fill="none" aria-hidden="true">
          <path
            d="M2.5 9.2V4.1c0-.6.4-1 1-1h9c.6 0 1 .4 1 1v5.1M2.5 9.2h3l.9 1.5h3.2l.9-1.5h3M2.5 9.2v2.7c0 .6.4 1 1 1h9c.6 0 1-.4 1-1V9.2"
            stroke="currentColor"
            strokeWidth="1.25"
            strokeLinecap="round"
            strokeLinejoin="round"
          />
        </svg>
      );
    case 'terminal':
      return (
        <svg viewBox="0 0 16 16" width="14" height="14" fill="none" aria-hidden="true">
          <rect x="2" y="3" width="12" height="10" rx="2" stroke="currentColor" strokeWidth="1.3" />
          <path d="M4.6 6.4L6.8 8l-2.2 1.6M8.2 9.8h3.2" stroke="currentColor" strokeWidth="1.3" strokeLinecap="round" strokeLinejoin="round" />
        </svg>
      );
    case 'search':
      return (
        <svg viewBox="0 0 16 16" width="14" height="14" fill="none" aria-hidden="true">
          <circle cx="7" cy="7" r="4.2" stroke="currentColor" strokeWidth="1.4" />
          <path d="M10.2 10.2L13.4 13.4" stroke="currentColor" strokeWidth="1.4" strokeLinecap="round" />
        </svg>
      );
    case 'diff':
      return (
        <svg viewBox="0 0 16 16" width="14" height="14" fill="none" aria-hidden="true">
          <path d="M5.4 4.2L2.6 8l2.8 3.8M10.6 4.2L13.4 8l-2.8 3.8M9.4 2.8L6.6 13.2" stroke="currentColor" strokeWidth="1.35" strokeLinecap="round" strokeLinejoin="round" />
        </svg>
      );
    case 'panel':
      return (
        <svg viewBox="0 0 16 16" width="14" height="14" fill="none" aria-hidden="true">
          <rect x="2" y="3" width="12" height="10" rx="2" stroke="currentColor" strokeWidth="1.3" />
          <path d="M9.6 3v10" stroke="currentColor" strokeWidth="1.3" />
        </svg>
      );
    case 'bell':
      return (
        <svg viewBox="0 0 16 16" width="14" height="14" fill="none" aria-hidden="true">
          <path
            d="M4.2 6.8a3.8 3.8 0 0 1 7.6 0c0 2.6.9 3.6 1.4 4.1H2.8c.5-.5 1.4-1.5 1.4-4.1z"
            stroke="currentColor"
            strokeWidth="1.3"
            strokeLinejoin="round"
          />
          <path d="M6.6 12.7a1.5 1.5 0 0 0 2.8 0" stroke="currentColor" strokeWidth="1.3" strokeLinecap="round" />
        </svg>
      );
    case 'folder':
      return (
        <svg viewBox="0 0 16 16" width="14" height="14" fill="none" aria-hidden="true">
          <path
            d="M2 4.6c0-.6.5-1.1 1.1-1.1h2.6l1.3 1.4h5.9c.6 0 1.1.5 1.1 1.1v5.4c0 .6-.5 1.1-1.1 1.1H3.1c-.6 0-1.1-.5-1.1-1.1V4.6z"
            stroke="currentColor"
            strokeWidth="1.3"
            strokeLinejoin="round"
          />
        </svg>
      );
    case 'settings':
    default:
      return (
        <svg viewBox="0 0 16 16" width="14" height="14" fill="none" aria-hidden="true">
          <circle cx="8" cy="8" r="2.1" stroke="currentColor" strokeWidth="1.25" />
          <path
            d="M13.2 8c0-.3 0-.6-.1-.9l1.1-.8-1-1.7-1.3.5a4.9 4.9 0 0 0-1.5-.9L10.1 2.8H8.1l-.3 1.4c-.6.2-1.1.5-1.5.9l-1.3-.5-1 1.7 1.1.8a4.6 4.6 0 0 0 0 1.8l-1.1.8 1 1.7 1.3-.5c.4.4.9.7 1.5.9l.3 1.4h2l.3-1.4c.6-.2 1.1-.5 1.5-.9l1.3.5 1-1.7-1.1-.8c.1-.3.1-.6.1-.9z"
            stroke="currentColor"
            strokeWidth="1.15"
            strokeLinejoin="round"
          />
        </svg>
      );
  }
}

export function App() {
  const bridge: ApiBridge | undefined = typeof window !== 'undefined' ? window.superiu : undefined;
  const [settings, updateSettings] = useSettings();
  const settingsRef = React.useRef(settings);
  settingsRef.current = settings;

  const [bootstrap, setBootstrap] = React.useState<BootstrapData | null>(null);
  const [error, setError] = React.useState<string | null>(null);
  const [view, setView] = React.useState<MainView>(INITIAL_QUERY.view);
  const [sidebarOpen, setSidebarOpen] = React.useState<boolean>(
    () => INITIAL_QUERY.sidebarOpen && (typeof window === 'undefined' || window.innerWidth > 640),
  );
  const [activeProjectId, setActiveProjectId] = React.useState<string>(INITIAL_QUERY.projectId);
  const [threadId, setThreadId] = React.useState<string | undefined>(INITIAL_QUERY.threadId || undefined);
  const [rightTab, setRightTab] = React.useState<RightPanelTab>(INITIAL_QUERY.rightTab);
  const [rightOpen, setRightOpen] = React.useState<boolean>(
    () => INITIAL_QUERY.rightOpen && (typeof window === 'undefined' || window.innerWidth > 900),
  );

  React.useEffect(() => {
    if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') return;
    const mq = window.matchMedia('(max-width: 640px)');
    const onChange = (e: MediaQueryListEvent | MediaQueryList) => {
      if (e.matches) {
        setSidebarOpen(false);
        setRightOpen(false);
      }
    };
    onChange(mq);
    mq.addEventListener('change', onChange);
    return () => mq.removeEventListener('change', onChange);
  }, []);

  const [paletteOpen, setPaletteOpen] = React.useState(false);
  const [shortcutsOpen, setShortcutsOpen] = React.useState(false);
  const [settingsOpen, setSettingsOpen] = React.useState(false);
  const [settingsSection, setSettingsSection] = React.useState<SettingsSection>('general');
  const [terminalOpen, setTerminalOpen] = React.useState(false);
  const [fileViewerPath, setFileViewerPath] = React.useState<string | null>(null);
  const [outputsTaskId, setOutputsTaskId] = React.useState<string | null>(null);
  const [outputsOpen, setOutputsOpen] = React.useState(false);
  const [selectedTaskId, setSelectedTaskId] = React.useState<string | undefined>(undefined);
  const [fileTreeOpen, setFileTreeOpen] = React.useState(false);
  const {
    tabs,
    activeId: activeTabKey,
    openTab,
    closeTab,
    setActive: setActiveTab,
    closeOthers,
  } = useOpenTabs();

  const bootReqRef = React.useRef(0);
  const initialQueryHandledRef = React.useRef(false);

  /* ---------------------------- bootstrap ---------------------------- */
  const loadBootstrap = React.useCallback(
    async (silent?: boolean) => {
      if (!bridge) return;
      const pending = fetchVisibleBootstrap(bridge);
      if (!pending) return;
      const req = ++bootReqRef.current;
      try {
        const data = await pending;
        if (req !== bootReqRef.current || isPageHidden()) return;
        setBootstrap(data);
        setError(null);
        const ids = new Set((data.projects ?? []).map((p) => p.id));
        const firstLoad = !initialQueryHandledRef.current;
        const queryThread = firstLoad ? INITIAL_QUERY.threadId : '';
        const queryProject = firstLoad ? INITIAL_QUERY.projectId : '';
        setActiveProjectId((prev) => {
          if (prev && ids.has(prev)) return prev;
          if (queryProject && ids.has(queryProject)) return queryProject;
          if (data.activeProjectId && ids.has(data.activeProjectId)) return data.activeProjectId;
          return data.projects?.[0]?.id ?? '';
        });
        if (queryThread) {
          const thread = (data.threads ?? []).find((t) => t.id === queryThread);
          if (thread && ids.has(thread.projectId)) setActiveProjectId(thread.projectId);
        }
        initialQueryHandledRef.current = true;
      } catch (e) {
        if (req === bootReqRef.current && !silent && !isPageHidden()) setError(errorText(e));
      }
    },
    [bridge],
  );

  useVisibleResync(
    React.useCallback(() => {
      void loadBootstrap(true);
    }, [loadBootstrap]),
    React.useCallback(() => {
      // Invalidate an in-flight pre-hide response; resume starts a fresh fetch.
      bootReqRef.current += 1;
    }, []),
  );

  React.useEffect(() => {
    if (!bridge) {
      setError('window.superiu 不可用：请通过 Go 桥接服务打开页面。');
      return;
    }
    void loadBootstrap();
    const off = bridge.onEvent((ev: PushEvent) => {
      if (isPageHidden() || ev.type === 'messages') return;
      void loadBootstrap(true);
    });
    return off;
  }, [bridge, loadBootstrap]);

  // Keep the URL query in sync with the active view/project/thread so deep
  // links, refresh and automation can observe navigation (e.g. clicking a
  // progress-card worker updates ?thread=<id>).
  React.useEffect(() => {
    if (typeof window === 'undefined') return;
    const url = new URL(window.location.href);
    if (activeProjectId) url.searchParams.set('project', activeProjectId);
    else url.searchParams.delete('project');
    if (threadId) url.searchParams.set('thread', threadId);
    else url.searchParams.delete('thread');
    if (view !== 'chat') url.searchParams.set('view', view);
    else url.searchParams.delete('view');
    const search = url.searchParams.toString();
    const next = `${url.pathname}${search ? `?${search}` : ''}${url.hash}`;
    const current = `${window.location.pathname}${window.location.search}${window.location.hash}`;
    if (next !== current) window.history.replaceState(null, '', next);
  }, [activeProjectId, threadId, view]);

  // Support browser back/forward for the query-synced state above.
  React.useEffect(() => {
    if (typeof window === 'undefined') return;
    const onPop = () => {
      const q = parseInitialQuery();
      setView(q.view);
      setActiveProjectId(q.projectId);
      setThreadId(q.threadId || undefined);
      setRightTab(q.rightTab);
      setRightOpen(q.rightOpen);
      setSidebarOpen(q.sidebarOpen);
    };
    window.addEventListener('popstate', onPop);
    return () => window.removeEventListener('popstate', onPop);
  }, []);

  /* ---------------------------- actions ----------------------------- */
  const openTabExplicit = React.useCallback(
    (projectId: string, tid?: string) => {
      if (!projectId) return;
      const normalizedTid = tid && tid.trim() ? tid : undefined;
      const project = (bootstrap?.projects ?? []).find((p) => p.id === projectId);
      const thread = normalizedTid
        ? (bootstrap?.threads ?? []).find((t) => t.id === normalizedTid)
        : undefined;
      const title = thread ? thread.title : project ? `${project.name} · 主对话` : projectId;
      const agent = thread?.agent ?? project?.leadAgent;
      setActiveProjectId(projectId);
      setThreadId(normalizedTid);
      setView('chat');
      openTab({
        key: tabKeyOf(projectId, normalizedTid),
        projectId,
        threadId: normalizedTid,
        title,
        agent,
      });
    },
    [bootstrap, openTab],
  );

  const handleSelectChat = React.useCallback(
    (projectId: string, tid?: string) => {
      openTabExplicit(projectId, tid);
    },
    [openTabExplicit],
  );

  const handleSelectView = React.useCallback((next: 'inbox' | 'board') => {
    setView(next);
  }, []);

  const handleOpenThread = React.useCallback(
    (id: string) => {
      const thread = (bootstrap?.threads ?? []).find((t) => t.id === id);
      if (thread) {
        openTabExplicit(thread.projectId, id);
        return;
      }
      setThreadId(id);
      setView('chat');
    },
    [bootstrap, openTabExplicit],
  );

  const handleOpenInboxThread = React.useCallback(
    (projectId: string, tid?: string) => {
      openTabExplicit(projectId, tid);
    },
    [openTabExplicit],
  );

  const {
    permission: notifyPermission,
    testNotify,
    inboxCount: notifyInboxCount,
  } = useInboxNotifier({
    bridge,
    onOpenInbox: () => setView('inbox'),
    onOpenThread: (projectId: string, tid?: string) => {
      openTabExplicit(projectId, tid);
    },
  });

  const handleSelectTab = React.useCallback(
    (tab: OpenTab) => {
      openTabExplicit(tab.projectId, tab.threadId);
      setActiveTab(tab.key);
    },
    [openTabExplicit, setActiveTab],
  );

  const handleCloseTab = React.useCallback(
    (key: string) => {
      const closingIndex = tabs.findIndex((t) => t.key === key);
      const closingTab = closingIndex >= 0 ? tabs[closingIndex] : undefined;
      const wasActive = key === activeTabKey;
      const remaining = tabs.filter((t) => t.key !== key);
      const next = wasActive ? remaining[closingIndex] ?? remaining[closingIndex - 1] : undefined;
      closeTab(key);
      if (wasActive) {
        if (next) {
          openTabExplicit(next.projectId, next.threadId);
        } else {
          // Never leave the tab strip empty: closing the last tab explicitly
          // opens the current project's main conversation tab.
          openTabExplicit(closingTab?.projectId || activeProjectId, undefined);
        }
      }
    },
    [tabs, activeTabKey, activeProjectId, closeTab, openTabExplicit],
  );

  const handleCloseOtherTabs = React.useCallback(
    (key: string) => {
      const target = tabs.find((t) => t.key === key);
      closeOthers(key);
      if (target) {
        openTabExplicit(target.projectId, target.threadId);
      }
    },
    [tabs, closeOthers, openTabExplicit],
  );

  const handleOpenPanel = React.useCallback((tab: RightPanelTab) => {
    setRightTab(tab);
    setRightOpen(true);
  }, []);

  const handleOpenTask = React.useCallback((taskId: string) => {
    setSelectedTaskId(taskId);
    setRightTab('tasks');
    setRightOpen(true);
    setView('chat');
  }, []);

  const handleOpenFile = React.useCallback((path: string) => {
    setFileViewerPath(path);
  }, []);

  const handleOpenOutputs = React.useCallback(
    (taskId?: string) => {
      const projectTasks = (bootstrap?.tasks ?? []).filter((t) => t.projectId === activeProjectId);
      const byId = (id?: string | null) =>
        id ? projectTasks.find((t) => t.id === id) : undefined;
      const fallback = byId(taskId) ?? byId(selectedTaskId) ?? projectTasks[0];
      setOutputsTaskId(fallback?.id ?? null);
      setOutputsOpen(true);
    },
    [activeProjectId, bootstrap, selectedTaskId],
  );

  const handleToggleTheme = React.useCallback(() => {
    updateSettings({ theme: settingsRef.current.theme === 'dark' ? 'light' : 'dark' });
  }, [updateSettings]);

  const openSettings = React.useCallback((section: SettingsSection = 'general') => {
    setSettingsSection(section);
    setSettingsOpen(true);
  }, []);

  const handleSelectChatFromPalette = React.useCallback(
    (projectId: string, tid?: string) => {
      handleSelectChat(projectId, tid);
      setPaletteOpen(false);
    },
    [handleSelectChat],
  );

  /* ---------------------------- shortcuts --------------------------- */
  useGlobalShortcuts({
    onCommandPalette: () => setPaletteOpen((v) => !v),
    onToggleRightPanel: () => setRightOpen((v) => !v),
    onToggleSidebar: () => setSidebarOpen((v) => !v),
    onShowShortcuts: () => setShortcutsOpen(true),
    onEscape: () => {
      if (paletteOpen) setPaletteOpen(false);
      else if (shortcutsOpen) setShortcutsOpen(false);
      else if (settingsOpen) setSettingsOpen(false);
      else if (outputsOpen) setOutputsOpen(false);
      // FileViewerModal owns its Escape handling so unsaved edits can show a
      // confirmation dialog instead of being unmounted by the global handler.
      else if (fileViewerPath) return;
      else if (terminalOpen) setTerminalOpen(false);
      else if (view === 'search') setView('chat');
    },
  });

  // Switching projects must never carry a task selection (and its diff) over
  // from the previous project.
  React.useEffect(() => {
    setSelectedTaskId(undefined);
  }, [activeProjectId]);

  /* ---------------------------- derived ----------------------------- */
  const activeProject = React.useMemo(
    () => (bootstrap?.projects ?? []).find((p) => p.id === activeProjectId),
    [bootstrap, activeProjectId],
  );

  const activeThread = React.useMemo(
    () => (bootstrap?.threads ?? []).find((t) => t.id === threadId),
    [bootstrap, threadId],
  );

  // Pass all current-project threads to ChatView; WorkingStrip membership is
  // derived from shared live status so a stale snapshot `status` cannot hide
  // a worker whose new turn is already streaming tools.
  const activeWorkers = React.useMemo<WorkerThread[]>(
    () => (bootstrap?.threads ?? []).filter((t) => t.projectId === activeProjectId),
    [bootstrap, activeProjectId],
  );

  const chatTitle = activeThread
    ? activeThread.title
    : activeProject
      ? `${activeProject.name} · 主对话`
      : undefined;

  const activeProjectName = activeProject?.name;
  const activeAgent = activeThread?.agent ?? activeProject?.leadAgent;

  // Keep the open-tab list in sync with the currently selected session: opening
  // or switching a project/thread adds (or focuses) its tab.
  React.useEffect(() => {
    if (!activeProjectId) return;
    openTab({
      key: tabKeyOf(activeProjectId, threadId),
      projectId: activeProjectId,
      threadId: threadId || undefined,
      title: chatTitle || activeProjectName || activeProjectId,
      agent: activeAgent,
    });
  }, [activeProjectId, threadId, chatTitle, activeProjectName, activeAgent, openTab]);

  const terminalTitle = activeThread
    ? `${activeThread.title} · 终端`
    : activeProject
      ? `${activeProject.name} · 终端`
      : '终端画面';

  return (
    <div className="siu-app siu-app--int2">
      {sidebarOpen && (
        <>
          <button
            type="button"
            className="siu-mobile-backdrop"
            aria-label="关闭侧栏"
            onClick={() => setSidebarOpen(false)}
          />
          <Sidebar
          activeProjectId={activeProjectId}
          activeThreadId={threadId}
          view={view}
          memoryOpen={rightOpen && rightTab === 'context'}
          onSelectChat={handleSelectChat}
          onSelectView={handleSelectView}
          onOpenMemory={(projectId) => {
            openTabExplicit(projectId, undefined);
            handleOpenPanel('context');
          }}
            onOpenSettings={() => openSettings('general')}
            bridge={bridge}
          />
        </>
      )}

      <main className="siu-app-main">
        {error && !bootstrap && (
          <div className="siu-app-fatal">
            <strong>无法连接到 superiud</strong>
            <span>请确认后端服务已启动，然后重试连接。</span>
            <span className="siu-app-fatal-detail">{error}</span>
            <button type="button" className="siu-btn siu-btn-sm" onClick={() => void loadBootstrap()}>
              重试连接
            </button>
          </div>
        )}
        {!bootstrap && !error && (
          <div className="siu-app-loading">
            <span className="siu-spinner" />
            <span>正在连接 SuperIU…</span>
          </div>
        )}

        {bootstrap && (
          <header className="siu-topbar">
            <div className="siu-topbar-left">
              {!sidebarOpen && (
                <button
                  type="button"
                  className="siu-icon-btn"
                  title="展开侧栏 (⌘B)"
                  aria-label="展开侧栏"
                  onClick={() => setSidebarOpen(true)}
                >
                  <svg viewBox="0 0 16 16" width="15" height="15" fill="none" aria-hidden="true">
                    <path d="M2.5 4h11M2.5 8h11M2.5 12h11" stroke="currentColor" strokeWidth="1.4" strokeLinecap="round" />
                  </svg>
                </button>
              )}

            </div>
            <div className="siu-topbar-actions">
              {activeProjectId && (
                <span className="siu-topbar-usage">
                  <UsageBadge
                    projectId={activeProjectId}
                    threadId={threadId || undefined}
                    bridge={bridge}
                    compact
                  />
                </span>
              )}
              {activeProjectId && (
                <span className="siu-topbar-fp">
                  <FeatureProgressBadge projectId={activeProjectId} bridge={bridge} />
                </span>
              )}
              <button
                type="button"
                className="siu-icon-btn"
                title="终端画面"
                aria-label="终端画面"
                onClick={() => setTerminalOpen((v) => !v)}
                disabled={!activeProjectId}
              >
                <TopbarIcon name="terminal" />
              </button>
              <button
                type="button"
                className="siu-icon-btn"
                title="全局搜索 (/)"
                aria-label="搜索"
                onClick={() => setView(view === 'search' ? 'chat' : 'search')}
              >
                <TopbarIcon name="search" />
              </button>
              <button
                type="button"
                className={`siu-icon-btn siu-topbar-inbox${view === 'inbox' ? ' is-active' : ''}`}
                title="收件箱 · 待你拍板"
                aria-label="收件箱"
                onClick={() => setView(view === 'inbox' ? 'chat' : 'inbox')}
              >
                <TopbarIcon name="inbox" />
                {(bootstrap.inbox?.length ?? 0) > 0 && (
                  <span className="siu-topbar-badge">{bootstrap.inbox.length}</span>
                )}
              </button>
              <button
                type="button"
                className="siu-icon-btn"
                title="全屏审查 Diff"
                aria-label="审查 Diff"
                onClick={() => handleOpenOutputs()}
                disabled={!activeProjectId}
              >
                <TopbarIcon name="diff" />
              </button>
              <button
                type="button"
                className="siu-icon-btn"
                title="浏览项目文件并添加到 Context"
                aria-label="项目文件"
                onClick={() => setFileTreeOpen(true)}
                disabled={!activeProjectId}
              >
                <TopbarIcon name="folder" />
              </button>
              <button
                type="button"
                className={`siu-icon-btn${rightOpen ? ' is-active' : ''}`}
                title={rightOpen ? '收起右侧面板 (⌘J)' : '展开右侧面板 (⌘J)'}
                aria-label="切换右侧面板"
                onClick={() => setRightOpen((v) => !v)}
              >
                <TopbarIcon name="panel" />
              </button>
              <button
                type="button"
                className="siu-icon-btn siu-notify-btn"
                title={
                  notifyPermission === 'granted'
                    ? '测试桌面通知'
                    : notifyPermission === 'unsupported'
                      ? '当前环境不支持桌面通知'
                      : '开启桌面通知'
                }
                aria-label="通知"
                onClick={() => testNotify()}
              >
                <TopbarIcon name="bell" />
                {notifyInboxCount > 0 && <span className="siu-notify-dot" aria-hidden="true" />}
              </button>
              <button
                type="button"
                className="siu-icon-btn"
                title="设置"
                aria-label="设置"
                onClick={() => openSettings('general')}
              >
                <TopbarIcon name="settings" />
              </button>
            </div>
          </header>
        )}

        {bootstrap && view === 'chat' && (
          <ThreadTabs
            tabs={tabs}
            activeKey={activeTabKey}
            activeWorkers={bootstrap.threads ?? []}
            onSelect={handleSelectTab}
            onClose={handleCloseTab}
            onCloseOthers={handleCloseOtherTabs}
            onNewTab={() => {
              const targetProject =
                activeProjectId || (bootstrap?.projects ?? [])[0]?.id || '';
              if (!targetProject) return;
              openTabExplicit(targetProject, undefined);
            }}
          />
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
            onOpenInbox={() => setView('inbox')}
          />
        )}
        {bootstrap && view === 'chat' && !activeProjectId && (
          <div className="siu-app-loading">
            <span>还没有项目，请在左侧新建一个项目。</span>
          </div>
        )}
        {bootstrap && view === 'inbox' && (
          <Inbox
            bridge={bridge}
            onOpenThread={handleOpenInboxThread}
            onAnswered={() => {
              void loadBootstrap(true);
            }}
          />
        )}
        {bootstrap && view === 'board' && activeProjectId && (
          <BoardView
            projectId={activeProjectId}
            onOpenThread={handleOpenThread}
            onOpenTask={handleOpenTask}
            bridge={bridge}
          />
        )}
        {bootstrap && view === 'search' && (
          <div className="siu-view-scroll">
              <SearchView
                bridge={bridge}
                initialQuery={INITIAL_QUERY.searchQuery}
                onOpenChat={(projectId, tid) => {
                  handleSelectChat(projectId, tid);
                }}
                onClose={() => setView('chat')}
              />
            </div>
        )}

        {terminalOpen && activeProjectId && (
          <TerminalDrawer
            open={terminalOpen}
            onClose={() => setTerminalOpen(false)}
            projectId={activeProjectId}
            threadId={threadId}
            title={terminalTitle}
            agent={activeThread?.agent ?? activeProject?.leadAgent}
            bridge={bridge}
          />
        )}
      </main>

      {rightOpen ? (
        <div className="siu-app-right">
          {rightTab === 'context' && (
            <div className="siu-rp-filetree-bar">
              <button
                type="button"
                className="siu-rp-filetree-btn"
                title="浏览项目文件并添加到 Context"
                onClick={() => setFileTreeOpen(true)}
                disabled={!activeProjectId}
              >
                <TopbarIcon name="folder" />
                <span>浏览项目文件添加</span>
              </button>
            </div>
          )}
          <RightPanel
            projectId={activeProjectId}
            threadId={threadId}
            tab={rightTab}
            openDetailTaskId={selectedTaskId}
            onDetailTaskOpened={() => setSelectedTaskId(undefined)}
            onTabChange={setRightTab}
            onOpenThread={handleOpenThread}
            onOpenProjectThread={handleOpenInboxThread}
            onOpenFile={handleOpenFile}
            onOpenOutputs={handleOpenOutputs}
            onOpenTerminal={() => setTerminalOpen(true)}
            onClose={() => setRightOpen(false)}
            bridge={bridge}
          />
        </div>
      ) : (
        <div className="siu-app-right-collapsed">
          <button
            type="button"
            className="siu-icon-btn"
            title="展开右侧面板 (⌘J)"
            aria-label="展开右侧面板"
            onClick={() => setRightOpen(true)}
          >
            <TopbarIcon name="panel" />
          </button>
        </div>
      )}

      {outputsOpen && (
        <div className="siu-overlay-full" role="dialog" aria-label="任务产出与 Diff 审查">
          <TaskOutputs
            projectId={activeProjectId}
            taskId={outputsTaskId ?? undefined}
            onClose={() => setOutputsOpen(false)}
            onOpenThread={(tid) => {
              setOutputsOpen(false);
              handleOpenThread(tid);
            }}
          />
        </div>
      )}

      {fileTreeOpen && activeProjectId && (
        <ProjectFileTree
          projectId={activeProjectId}
          bridge={bridge}
          open={fileTreeOpen}
          onClose={() => setFileTreeOpen(false)}
          onPreviewFile={(path) => setFileViewerPath(path)}
        />
      )}

      <FileViewerModal
        open={Boolean(fileViewerPath)}
        onClose={() => setFileViewerPath(null)}
        projectId={activeProjectId}
        filePath={fileViewerPath}
      />

      <CommandPalette
        open={paletteOpen}
        onClose={() => setPaletteOpen(false)}
        bridge={bridge}
        onSelectChat={handleSelectChatFromPalette}
        onSelectView={(next) => {
          setView(next);
          setPaletteOpen(false);
        }}
        onOpenPanel={(tab) => {
          handleOpenPanel(tab);
          setPaletteOpen(false);
        }}
        onNewProject={() => {
          setPaletteOpen(false);
          setSidebarOpen(true);
        }}
        onOpenSettings={() => {
          setPaletteOpen(false);
          openSettings('general');
        }}
        onToggleTheme={() => {
          handleToggleTheme();
        }}
      />

      <ShortcutsModal open={shortcutsOpen} onClose={() => setShortcutsOpen(false)} />

      <SettingsModal
        open={settingsOpen}
        onClose={() => setSettingsOpen(false)}
        bridge={bridge}
        initialSection={settingsSection}
        onOpenContext={(projectId) => {
          if (projectId) setActiveProjectId(projectId);
          setSettingsOpen(false);
          handleOpenPanel('context');
        }}
      />
    </div>
  );
}

export default App;
