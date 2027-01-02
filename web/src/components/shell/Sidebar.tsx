import * as React from 'react';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import type { FormEvent } from 'react';
import type { ApiBridge, BootstrapData, WorkerThread } from '../../api/types';
import { agentLabel, cx, resolveBridge } from './AgentIcon';
import { BrandLogo } from './BrandLogo';
import { LiveDot, LiveStatusLine } from './LiveStatus';
import { computeLiveStatus, liveStatusText, useLiveStatus } from './live-status';
import { fetchVisibleBootstrap, isPageHidden, subscribePageLifecycle } from '../../lib/visibility';
// @ts-ignore -- CSS is bundled by esbuild / the host app bundler
import './shell.css';

export interface SidebarProps {
  activeProjectId?: string;
  activeThreadId?: string;
  view: 'chat' | 'inbox' | 'board' | 'search';
  memoryOpen?: boolean;
  onSelectChat: (projectId: string, threadId?: string) => void;
  onSelectView: (view: 'inbox' | 'board') => void;
  onOpenMemory?: (projectId: string) => void;
  onOpenSettings?: () => void;
  bridge?: ApiBridge;
}

const PROJECT_FALLBACK_COLORS = ['#c26d3d', '#4f8a5b', '#b8862f', '#5b8fa8', '#a05a2c'];
// Legacy cold-purple project colors from older mock/seed data are mapped onto
// the warm oat/charcoal palette instead of painting purple dots in the rail.
const COLD_PROJECT_COLORS = new Set(['#6366f1', '#8b7cf6', '#818cf8', '#4f46e5', '#3b82f6']);

function projectColor(color: string | undefined, index: number): string {
  const fallback = PROJECT_FALLBACK_COLORS[index % PROJECT_FALLBACK_COLORS.length];
  if (!color) return fallback;
  return COLD_PROJECT_COLORS.has(color.trim().toLowerCase()) ? fallback : color;
}

function shortMachine(machine?: string): string {
  if (!machine) return '';
  return machine.trim().split(/[\s(]/)[0] || machine;
}

function ChevronIcon({ open }: { open: boolean }) {
  return (
    <svg
      className={cx('siu-chevron', open && 'is-open')}
      viewBox="0 0 12 12"
      width="12"
      height="12"
      aria-hidden="true"
    >
      <path d="M4 2.5L7.5 6 4 9.5" fill="none" stroke="currentColor" strokeWidth="1.4" strokeLinecap="round" strokeLinejoin="round" />
    </svg>
  );
}

function InboxIcon() {
  return (
    <svg viewBox="0 0 16 16" width="14" height="14" aria-hidden="true">
      <path
        d="M2.5 9.2V4.1c0-.6.4-1 1-1h9c.6 0 1 .4 1 1v5.1M2.5 9.2h3l.9 1.5h3.2l.9-1.5h3M2.5 9.2v2.7c0 .6.4 1 1 1h9c.6 0 1-.4 1-1V9.2"
        fill="none"
        stroke="currentColor"
        strokeWidth="1.25"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
    </svg>
  );
}

function BoardIcon() {
  return (
    <svg viewBox="0 0 16 16" width="14" height="14" aria-hidden="true">
      <rect x="2.3" y="2.5" width="3.2" height="11" rx="0.8" fill="none" stroke="currentColor" strokeWidth="1.2" />
      <rect x="6.4" y="2.5" width="3.2" height="7.4" rx="0.8" fill="none" stroke="currentColor" strokeWidth="1.2" />
      <rect x="10.5" y="2.5" width="3.2" height="9.2" rx="0.8" fill="none" stroke="currentColor" strokeWidth="1.2" />
    </svg>
  );
}

function MemoryIcon() {
  return (
    <svg viewBox="0 0 16 16" width="14" height="14" aria-hidden="true">
      <path
        d="M6.2 3.2c-1.4 0-2.5 1-2.5 2.3-1 .3-1.7 1.1-1.7 2.1 0 .9.5 1.6 1.3 2-.1.3-.1.6-.1.8 0 1.4 1.2 2.5 2.7 2.5.8 0 1.5-.3 2-.8V3.9c-.4-.4-1-.7-1.7-.7zM9.8 3.2c1.4 0 2.5 1 2.5 2.3 1 .3 1.7 1.1 1.7 2.1 0 .9-.5 1.6-1.3 2 .1.3.1.6.1.8 0 1.4-1.2 2.5-2.7 2.5-.8 0-1.5-.3-2-.8V3.9c.4-.4 1-.7 1.7-.7z"
        fill="none"
        stroke="currentColor"
        strokeWidth="1.1"
        strokeLinejoin="round"
      />
    </svg>
  );
}

function ConversationIcon() {
  return (
    <svg viewBox="0 0 16 16" width="14" height="14" aria-hidden="true">
      <path
        d="M2.8 4.5c0-.8.6-1.4 1.4-1.4h7.6c.8 0 1.4.6 1.4 1.4v5.1c0 .8-.6 1.4-1.4 1.4H7.2l-3 2c-.4.3-.9 0-.9-.5V4.5z"
        fill="none"
        stroke="currentColor"
        strokeWidth="1.2"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
    </svg>
  );
}

interface ThreadGroup {
  taskId?: string;
  threads: WorkerThread[];
}

function groupThreads(threads: WorkerThread[]): ThreadGroup[] {
  const groups: ThreadGroup[] = [];
  const index = new Map<string, number>();
  for (const t of threads) {
    const key = t.taskId ?? '';
    let i = index.get(key);
    if (i === undefined) {
      i = groups.length;
      index.set(key, i);
      groups.push({ taskId: t.taskId, threads: [] });
    }
    groups[i].threads.push(t);
  }
  return groups;
}

export function Sidebar({
  activeProjectId,
  activeThreadId,
  view,
  memoryOpen,
  onSelectChat,
  onSelectView,
  onOpenMemory,
  onOpenSettings,
  bridge,
}: SidebarProps) {
  const [data, setData] = useState<BootstrapData | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [collapsed, setCollapsed] = useState<Record<string, boolean>>({});
  const [showNewProject, setShowNewProject] = useState(false);
  const [form, setForm] = useState({
    name: '',
    path: '',
    leadAgent: 'claude',
    leadModel: 'claude-sonnet-4',
  });
  const [creating, setCreating] = useState(false);
  const [formError, setFormError] = useState<string | null>(null);
  const mountedRef = useRef(true);
  const bootSeqRef = useRef(0);
  const bootFetchStartRef = useRef(0);
  const liveStore = useLiveStatus(bridge);

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
    };
  }, []);

  const load = useCallback(
    async (silent = false) => {
      const b = resolveBridge(bridge);
      if (!b) {
        if (mountedRef.current) {
          setLoading(false);
          setError('无法连接到 superiud，请确认后端服务运行后重试');
        }
        return;
      }
      const startedAt = Date.now();
      const pending = fetchVisibleBootstrap(b);
      if (!pending) return;
      bootFetchStartRef.current = Math.max(bootFetchStartRef.current, startedAt);
      const req = ++bootSeqRef.current;
      try {
        const boot = await pending;
        if (!mountedRef.current || req !== bootSeqRef.current || isPageHidden()) return;
        setData(boot);
        setError(null);
      } catch (e) {
        if (mountedRef.current && !silent && req === bootSeqRef.current && !isPageHidden()) {
          setError('无法加载项目列表，请检查连接后重试');
        }
      } finally {
        if (mountedRef.current && req === bootSeqRef.current && !isPageHidden()) setLoading(false);
      }
    },
    [bridge],
  );

  useEffect(() => {
    setLoading(true);
    void load();
    const b = resolveBridge(bridge);
    if (!b) return;
    const off = b.onEvent((ev) => {
      if (isPageHidden()) return;
      if (ev.type === 'snapshot' || ev.type === 'threads' || ev.type === 'tasks' || ev.type === 'inbox') {
        void load(true);
      }
    });
    // Pause bootstrap polling while hidden; shared lifecycle resyncs on return.
    let timer: number | undefined;
    const stopTimer = () => {
      if (timer !== undefined) {
        window.clearInterval(timer);
        timer = undefined;
      }
    };
    const startTimer = () => {
      if (timer !== undefined || isPageHidden()) return;
      timer = window.setInterval(() => {
        if (!isPageHidden()) void load(true);
      }, 5000);
    };
    const unsubLifecycle = subscribePageLifecycle((ev) => {
      if (ev.type === 'visibility') {
        if (ev.hidden) {
          bootSeqRef.current += 1;
          stopTimer();
        } else {
          startTimer();
          void load(true);
        }
      } else if (ev.type === 'online' && !ev.hidden) {
        void load(true);
      }
    });
    startTimer();
    return () => {
      off();
      stopTimer();
      unsubLifecycle();
    };
  }, [bridge, load]);

  // Reconcile tool signals against bootstrap without letting a stale snapshot
  // (requested before this turn's signals arrived) drop a newer turn's signals.
  useEffect(() => {
    if (!liveStore || !data) return;
    for (const p of data.projects) {
      if (p.leadStatus && p.leadStatus !== 'working') {
        liveStore.reconcile(p.id, undefined, p.leadStatus, bootFetchStartRef.current, undefined);
      }
    }
    for (const t of data.threads) {
      if (t.status !== 'working') {
        liveStore.reconcile(t.projectId, t.id, t.status, bootFetchStartRef.current, t.updatedAt);
      }
    }
  }, [data, liveStore]);

  const projects = data?.projects ?? [];
  const threads = data?.threads ?? [];
  const tasks = data?.tasks ?? [];
  const inboxCount = data?.inbox.length ?? 0;
  const connectionOk = data?.connection.ok !== false;
  const connectionLabel = data?.connection.label || (connectionOk ? '已连接' : '未连接');

  const threadsByProject = useMemo(() => {
    const map = new Map<string, WorkerThread[]>();
    for (const t of threads) {
      const list = map.get(t.projectId);
      if (list) list.push(t);
      else map.set(t.projectId, [t]);
    }
    return map;
  }, [threads]);

  const taskById = useMemo(() => {
    const map = new Map<string, string>();
    for (const t of tasks) map.set(t.id, t.title);
    return map;
  }, [tasks]);

  const activeProjects = useMemo(() => projects.filter((p) => !p.archived), [projects]);

  // Global entry: prefer a real global project, else the active project's
  // main conversation, else the first project's lead conversation.
  const globalProject = useMemo(() => {
    const named = activeProjects.find((p) => p.id === 'global' || /全局|global/i.test(p.name));
    if (named) return named;
    return activeProjects.find((p) => p.id === activeProjectId) ?? activeProjects[0];
  }, [activeProjects, activeProjectId]);

  const machineName = useMemo(() => {
    const first = activeProjects.find((p) => p.machine)?.machine;
    const short = shortMachine(first);
    if (short && short !== '本机') return short;
    const server = data?.connection.serverName || '';
    // Real daemons can report a socket path here; only show a short machine name.
    return server && !server.includes('/') && server.length <= 24 ? server : '';
  }, [activeProjects, data]);

  const footerMachine = machineName ? `本机 · ${machineName}` : '本机';

  const toggleProject = (id: string) => {
    setCollapsed((prev) => ({ ...prev, [id]: !prev[id] }));
  };

  const openProjectBoard = (projectId: string) => {
    onSelectChat(projectId);
    onSelectView('board');
  };

  const openNewProject = () => {
    setShowNewProject(true);
    setFormError(null);
  };

  const handleCreateProject = async (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    if (creating) return;
    const name = form.name.trim();
    const path = form.path.trim();
    if (!name || !path) {
      setFormError('请填写项目名称和路径');
      return;
    }
    const b = resolveBridge(bridge);
    if (!b) {
      setFormError('未连接 SuperIU 后端');
      return;
    }
    setCreating(true);
    setFormError(null);
    try {
      const created = await b.createProject({
        name,
        path,
        leadAgent: form.leadAgent || undefined,
        leadModel: form.leadModel || undefined,
      });
      setForm({ name: '', path: '', leadAgent: 'claude', leadModel: 'claude-sonnet-4' });
      setShowNewProject(false);
      await load(true);
      if (created?.id) onSelectChat(created.id);
    } catch (err) {
      setFormError(err instanceof Error ? err.message : '创建项目失败');
    } finally {
      setCreating(false);
    }
  };

  const models = data?.models ?? [];
  const selectedModelOptions = models.length > 0 ? models : null;
  const globalActive =
    view === 'chat' && Boolean(globalProject) && activeProjectId === globalProject?.id && !activeThreadId;

  return (
    <aside className="siu-sidebar" aria-label="SuperIU 导航">
      <div className="siu-brand-bar">
        <button
          type="button"
          className={cx('siu-brand-global', globalActive && 'is-active')}
          onClick={() => globalProject && onSelectChat(globalProject.id)}
          disabled={!globalProject}
          title="回到主对话"
          aria-label="SuperIU 全局"
          aria-current={globalActive ? 'page' : undefined}
        >
          <BrandLogo size={26} />
          <span className="siu-brand-name">SuperIU</span>
          <span className="siu-brand-env">全局</span>
          <span
            className={cx('siu-conn-dot', connectionOk ? 'is-ok' : 'is-off')}
            title={`${connectionLabel}${data?.connection.serverName ? ` · ${data.connection.serverName}` : ''}`}
            role="img"
            aria-label={connectionLabel}
          />
        </button>
      </div>
      <div className="siu-sidebar-scroll">
        <nav className="siu-nav siu-nav-global" aria-label="全局入口">
          <button
            type="button"
            className={cx('siu-nav-item', view === 'inbox' && 'is-active')}
            onClick={() => onSelectView('inbox')}
          >
            <span className="siu-nav-icon">
              <InboxIcon />
            </span>
            <span className="siu-nav-label">Inbox 待拍板</span>
            {inboxCount > 0 && <span className="siu-count-badge">{inboxCount}</span>}
          </button>
          <button
            type="button"
            className={cx('siu-nav-item', view === 'board' && 'is-active')}
            onClick={() => onSelectView('board')}
          >
            <span className="siu-nav-icon">
              <BoardIcon />
            </span>
            <span className="siu-nav-label">需求看板</span>
          </button>
        </nav>

        <div className="siu-section-label">
          <span>Projects</span>
          <button
            type="button"
            className="siu-section-add"
            title="新建项目"
            aria-label="新建项目"
            onClick={openNewProject}
          >
            +
          </button>
        </div>

        {loading && !data ? (
          <div className="siu-side-skeleton" aria-label="加载中">
            <span />
            <span />
            <span />
          </div>
        ) : error && !data ? (
          <div className="siu-side-error">
            <p>{error}</p>
            <button type="button" className="siu-btn siu-btn-sm" onClick={() => void load()}>
              重试连接
            </button>
          </div>
        ) : activeProjects.length === 0 ? (
          <div className="siu-side-empty">还没有项目，点击 Projects 右侧的 + 新建</div>
        ) : (
          activeProjects.map((project, projectIndex) => {
            const isCollapsed = Boolean(collapsed[project.id]);
            const projectThreads = threadsByProject.get(project.id) ?? [];
            const groups = groupThreads(projectThreads);
            const color = projectColor(project.color, projectIndex);
            const leadAgent = project.leadAgent ?? 'claude';
            const mainActive =
              view === 'chat' && activeProjectId === project.id && !activeThreadId;
            const boardActive = view === 'board' && activeProjectId === project.id;
            const memoryActive = Boolean(memoryOpen) && activeProjectId === project.id;
            const mainLive = computeLiveStatus({
              projectId: project.id,
              project,
              inbox: data?.inbox,
              signals: liveStore?.getSignals(project.id),
              baseObservedAt: bootFetchStartRef.current,
            });
            const showMainLive = mainLive.kind !== 'idle';
            return (
              <section className="siu-project" key={project.id} aria-label={project.name}>
                <div className="siu-project-head">
                  <button
                    type="button"
                    className="siu-project-toggle"
                    onClick={() => toggleProject(project.id)}
                    aria-expanded={!isCollapsed}
                    title={project.path}
                  >
                    <ChevronIcon open={!isCollapsed} />
                    <span className="siu-project-color" style={{ background: color }} />
                    <span className="siu-project-name">{project.name}</span>
                    <LiveDot status={mainLive} />
                  </button>
                  <button
                    type="button"
                    className="siu-project-action"
                    title="打开需求看板"
                    aria-label={`打开 ${project.name} 需求看板`}
                    onClick={() => openProjectBoard(project.id)}
                  >
                    <BoardIcon />
                  </button>
                </div>

                {!isCollapsed && (
                  <div className="siu-project-body">
                    <button
                      type="button"
                      className={cx(
                        'siu-side-row',
                        'siu-main-row',
                        showMainLive && 'siu-live-row',
                        mainActive && 'is-active',
                      )}
                      onClick={() => onSelectChat(project.id)}
                      title={
                        showMainLive
                          ? `主对话 · ${agentLabel(leadAgent)} · ${liveStatusText(mainLive)}`
                          : `主对话 · ${agentLabel(leadAgent)}`
                      }
                    >
                      <span className="siu-live-row-main">
                        <span className="siu-row-icon">
                          <ConversationIcon />
                        </span>
                        <span className="siu-side-row-title">主对话</span>
                        <span className="siu-row-caption">{agentLabel(leadAgent)}</span>
                      </span>
                      {showMainLive && <LiveStatusLine status={mainLive} />}
                    </button>
                    <button
                      type="button"
                      className={cx('siu-side-row', 'siu-board-row', boardActive && 'is-active')}
                      onClick={() => openProjectBoard(project.id)}
                      title={`${project.name} 需求看板`}
                    >
                      <span className="siu-row-icon">
                        <BoardIcon />
                      </span>
                      <span className="siu-side-row-title">看板</span>
                    </button>
                    <button
                      type="button"
                      className={cx('siu-side-row', 'siu-memory-row', memoryActive && 'is-active')}
                      onClick={() => onOpenMemory?.(project.id)}
                      disabled={!onOpenMemory}
                      title={`${project.name} 记忆与上下文`}
                    >
                      <span className="siu-row-icon">
                        <MemoryIcon />
                      </span>
                      <span className="siu-side-row-title">记忆</span>
                    </button>

                    {projectThreads.length > 0 && (
                      <div className="siu-thread-tree">
                        {groups.map((group, gi) => (
                          <div className="siu-thread-group" key={group.taskId ?? `ungrouped-${gi}`}>
                            {group.taskId &&
                              taskById.get(group.taskId) &&
                              !(
                                group.threads.length === 1 &&
                                group.threads[0].title === taskById.get(group.taskId)
                              ) && (
                                <div className="siu-task-group-head" title={taskById.get(group.taskId)}>
                                  <span className="siu-task-group-title">{taskById.get(group.taskId)}</span>
                                </div>
                              )}
                            {group.threads.map((thread) => {
                              const live = computeLiveStatus({
                                projectId: project.id,
                                threadId: thread.id,
                                thread,
                                project,
                                inbox: data?.inbox,
                                signals: liveStore?.getSignals(project.id, thread.id),
                                baseObservedAt: bootFetchStartRef.current,
                              });
                              const hasSteps = typeof thread.stepTotal === 'number' && thread.stepTotal > 0;
                              return (
                                <button
                                  key={thread.id}
                                  type="button"
                                  className={cx(
                                    'siu-side-row',
                                    'siu-worker-row',
                                    'siu-live-row',
                                    view === 'chat' &&
                                      activeProjectId === project.id &&
                                      activeThreadId === thread.id &&
                                      'is-active',
                                  )}
                                  onClick={() => onSelectChat(project.id, thread.id)}
                                  title={`${thread.title} · ${liveStatusText(live)}`}
                                >
                                  <span className="siu-live-row-main">
                                    <span className="siu-row-icon">
                                      <ConversationIcon />
                                    </span>
                                    <span className="siu-side-row-title">{thread.title}</span>
                                    {thread.unread && <span className="siu-unread-dot" aria-label="未读" />}
                                    {hasSteps && (
                                      <span className="siu-worker-progress">
                                        {thread.stepDone ?? 0}/{thread.stepTotal}
                                      </span>
                                    )}
                                  </span>
                                  <LiveStatusLine status={live} />
                                </button>
                              );
                            })}
                          </div>
                        ))}
                      </div>
                    )}
                  </div>
                )}
              </section>
            );
          })
        )}
      </div>

      <footer className="siu-sidebar-footer">
        {showNewProject ? (
          <form className="siu-new-project" onSubmit={handleCreateProject}>
            <div className="siu-new-project-head">
              <span>新建项目</span>
              <button
                type="button"
                className="siu-icon-btn"
                aria-label="取消新建项目"
                onClick={() => {
                  setShowNewProject(false);
                  setFormError(null);
                }}
              >
                ×
              </button>
            </div>
            <input
              type="text"
              value={form.name}
              onChange={(e) => setForm((f) => ({ ...f, name: e.target.value }))}
              placeholder="项目名称"
              aria-label="项目名称"
              autoFocus
            />
            <input
              type="text"
              value={form.path}
              onChange={(e) => setForm((f) => ({ ...f, path: e.target.value }))}
              placeholder="项目路径，如 /home/me/app"
              aria-label="项目路径"
              spellCheck={false}
            />
            <div className="siu-form-row">
              <select
                value={form.leadAgent}
                aria-label="Lead agent"
                onChange={(e) => setForm((f) => ({ ...f, leadAgent: e.target.value }))}
              >
                <option value="claude">Claude</option>
                <option value="codex">Codex</option>
                <option value="agy">Agy</option>
                <option value="pi">Pi</option>
              </select>
              <select
                value={form.leadModel}
                aria-label="Lead 模型"
                onChange={(e) => setForm((f) => ({ ...f, leadModel: e.target.value }))}
              >
                {selectedModelOptions ? (
                  selectedModelOptions.map((m) => (
                    <option key={m.id} value={m.id}>
                      {m.label}
                    </option>
                  ))
                ) : (
                  <>
                    <option value="claude-sonnet-4">Claude Sonnet 4</option>
                    <option value="gpt-5-codex">GPT-5 Codex</option>
                    <option value="pi-2.0">Pi 2.0</option>
                  </>
                )}
              </select>
            </div>
            {formError && <div className="siu-form-error">{formError}</div>}
            <button
              type="submit"
              className="siu-btn siu-btn-primary siu-btn-sm"
              disabled={creating || !form.name.trim() || !form.path.trim()}
            >
              {creating ? '创建中…' : '创建项目'}
            </button>
          </form>
        ) : (
          <div className="siu-sidebar-foot-row">
            <span className="siu-machine-label" title={data?.connection.serverName || undefined}>
              {footerMachine}
            </span>
            <button
              type="button"
              className="siu-icon-btn siu-sidebar-settings"
              title="设置"
              aria-label="设置"
              onClick={() => onOpenSettings?.()}
            >
              <svg viewBox="0 0 16 16" width="15" height="15" aria-hidden="true">
                <path
                  d="M8 10.1a2.1 2.1 0 1 0 0-4.2 2.1 2.1 0 0 0 0 4.2z"
                  fill="none"
                  stroke="currentColor"
                  strokeWidth="1.25"
                />
                <path
                  d="M13.2 8c0-.3 0-.6-.1-.9l1.1-.8-1-1.7-1.3.5a4.9 4.9 0 0 0-1.5-.9L10.1 2.8H8.1l-.3 1.4c-.6.2-1.1.5-1.5.9l-1.3-.5-1 1.7 1.1.8a4.6 4.6 0 0 0 0 1.8l-1.1.8 1 1.7 1.3-.5c.4.4.9.7 1.5.9l.3 1.4h2l.3-1.4c.6-.2 1.1-.5 1.5-.9l1.3.5 1-1.7-1.1-.8c.1-.3.1-.6.1-.9z"
                  fill="none"
                  stroke="currentColor"
                  strokeWidth="1.15"
                  strokeLinejoin="round"
                />
              </svg>
            </button>
          </div>
        )}
      </footer>
    </aside>
  );
}

export default Sidebar;
