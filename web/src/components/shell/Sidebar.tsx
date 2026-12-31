import * as React from 'react';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import type { FormEvent } from 'react';
import type { ApiBridge, BootstrapData, GtdStatus, WorkerThread } from '../../api/types';
import { AgentIcon, StatusDot, cx, resolveBridge, statusLabel } from './AgentIcon';
// @ts-ignore -- CSS is bundled by esbuild / the host app bundler
import './shell.css';

export interface SidebarProps {
  activeProjectId?: string;
  activeThreadId?: string;
  view: 'chat' | 'inbox' | 'board' | 'search';
  onSelectChat: (projectId: string, threadId?: string) => void;
  onSelectView: (view: 'inbox' | 'board') => void;
  onOpenSearch?: () => void;
  onOpenSettings?: () => void;
  bridge?: ApiBridge;
}

type GtdFilter = 'all' | 'in_progress' | 'inbox' | 'done';

const GTD_OPTIONS: Array<{ value: GtdFilter; label: string }> = [
  { value: 'all', label: '全部' },
  { value: 'in_progress', label: '进行中' },
  { value: 'inbox', label: '待处理' },
  { value: 'done', label: '已完成' },
];

const PROJECT_FALLBACK_COLORS = ['#8b7cf6', '#10b981', '#f59e0b', '#3b82f6', '#ec4899'];

function effectiveGtd(thread: WorkerThread): GtdStatus {
  if (thread.gtd) return thread.gtd;
  if (thread.status === 'done') return 'done';
  if (thread.status === 'needs_input' || thread.status === 'idle') return 'inbox';
  return 'in_progress';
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

function SearchIcon() {
  return (
    <svg viewBox="0 0 16 16" width="13" height="13" aria-hidden="true">
      <circle cx="7" cy="7" r="4.2" fill="none" stroke="currentColor" strokeWidth="1.4" />
      <path d="M10.2 10.2L13.4 13.4" stroke="currentColor" strokeWidth="1.4" strokeLinecap="round" />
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
  onSelectChat,
  onSelectView,
  onOpenSearch,
  onOpenSettings,
  bridge,
}: SidebarProps) {
  const [data, setData] = useState<BootstrapData | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [query, setQuery] = useState('');
  const [gtd, setGtd] = useState<GtdFilter>('all');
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
  const searchRef = useRef<HTMLInputElement>(null);
  const mountedRef = useRef(true);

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
      try {
        const boot = await b.getBootstrap();
        if (mountedRef.current) {
          setData(boot);
          setError(null);
        }
      } catch (e) {
        if (mountedRef.current && !silent) {
          setError('无法加载项目列表，请检查连接后重试');
        }
      } finally {
        if (mountedRef.current) setLoading(false);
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
      if (ev.type === 'snapshot' || ev.type === 'threads' || ev.type === 'tasks' || ev.type === 'inbox') {
        void load(true);
      }
    });
    const timer = window.setInterval(() => {
      void load(true);
    }, 5000);
    return () => {
      off();
      window.clearInterval(timer);
    };
  }, [bridge, load]);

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

  const q = query.trim().toLowerCase();

  const filteredProjects = useMemo(() => {
    const activeProjects = projects.filter((p) => !p.archived);
    const gtdMatch = (t: WorkerThread) => gtd === 'all' || effectiveGtd(t) === gtd;
    return activeProjects
      .map((project) => {
        const projectThreads = threadsByProject.get(project.id) ?? [];
        const projectMatches =
          !q ||
          project.name.toLowerCase().includes(q) ||
          project.path.toLowerCase().includes(q) ||
          (project.machine ?? '').toLowerCase().includes(q) ||
          (project.leadModel ?? '').toLowerCase().includes(q);
        const matchingThreads = projectThreads.filter((t) => {
          if (!gtdMatch(t)) return false;
          if (!q || projectMatches) return true;
          return (
            t.title.toLowerCase().includes(q) ||
            t.id.toLowerCase().includes(q) ||
            (t.taskId ?? '').toLowerCase().includes(q) ||
            (t.branch ?? '').toLowerCase().includes(q) ||
            (t.agent ?? '').toLowerCase().includes(q) ||
            (t.model ?? '').toLowerCase().includes(q)
          );
        });
        const visible = gtd === 'all' ? projectMatches || matchingThreads.length > 0 : matchingThreads.length > 0;
        return { project, threads: matchingThreads, visible };
      })
      .filter((x) => x.visible);
  }, [projects, threadsByProject, q, gtd]);

  const toggleProject = (id: string) => {
    setCollapsed((prev) => ({ ...prev, [id]: !prev[id] }));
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

  return (
    <aside className="siu-sidebar" aria-label="SuperIU 导航">
      <header className="siu-sidebar-head">
        <div className="siu-brand">
          <span className="siu-brand-name">SuperIU</span>
          <span
            className={cx('siu-conn-dot', connectionOk ? 'is-ok' : 'is-off')}
            title={`${connectionLabel}${data?.connection.serverName ? ` · ${data.connection.serverName}` : ''}`}
            role="img"
            aria-label={connectionLabel}
          />
        </div>
        <button type="button" className="siu-icon-btn siu-new-btn" title="新建项目" aria-label="新建项目" onClick={openNewProject}>
          <svg viewBox="0 0 16 16" width="15" height="15" aria-hidden="true">
            <path d="M8 3.2v9.6M3.2 8h9.6" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" />
          </svg>
        </button>
      </header>

      <div className="siu-search">
        <span className="siu-search-icon">
          <SearchIcon />
        </span>
        <input
          ref={searchRef}
          type="search"
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          placeholder="搜索项目、线程…"
          aria-label="搜索项目、线程"
          spellCheck={false}
        />
        <button
          type="button"
          className="siu-search-global"
          title="打开全局会话搜索"
          aria-label="打开全局会话搜索"
          onClick={() => (onOpenSearch ? onOpenSearch() : searchRef.current?.focus())}
        >
          <svg viewBox="0 0 16 16" width="13" height="13" aria-hidden="true">
            <path
              d="M6.4 3.4h6.2v6.2M12.6 3.4L7.1 8.9M12 9.6v2.2c0 .4-.3.8-.8.8H4.2c-.5 0-.8-.4-.8-.8V4.8c0-.5.3-.8.8-.8h2.2"
              fill="none"
              stroke="currentColor"
              strokeWidth="1.3"
              strokeLinecap="round"
              strokeLinejoin="round"
            />
          </svg>
        </button>
      </div>

      <nav className="siu-nav" aria-label="固定入口">
        <button
          type="button"
          className={cx('siu-nav-item', view === 'inbox' && 'is-active')}
          onClick={() => onSelectView('inbox')}
        >
          <span className="siu-nav-icon">
            <InboxIcon />
          </span>
          <span className="siu-nav-label">Inbox 待你拍板</span>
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

      <div className="siu-gtd-filter" role="group" aria-label="GTD 过滤">
        {GTD_OPTIONS.map((opt) => (
          <button
            key={opt.value}
            type="button"
            className={cx('siu-gtd-pill', gtd === opt.value && 'is-active')}
            aria-pressed={gtd === opt.value}
            onClick={() => setGtd(opt.value)}
          >
            {opt.label}
          </button>
        ))}
      </div>

      <div className="siu-section-label">
        <span>项目</span>
        <span className="siu-section-count">{projects.filter((p) => !p.archived).length}</span>
      </div>

      <div className="siu-sidebar-scroll">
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
        ) : filteredProjects.length === 0 ? (
          <div className="siu-side-empty">
            {q ? '没有匹配的项目或线程' : gtd !== 'all' ? '该状态下暂无线程' : '还没有项目，点击下方「新建项目」开始'}
          </div>
        ) : (
          filteredProjects.map(({ project, threads: projectThreads }, projectIndex) => {
            const isCollapsed = Boolean(collapsed[project.id]);
            const groups = groupThreads(projectThreads);
            const color = project.color || PROJECT_FALLBACK_COLORS[projectIndex % PROJECT_FALLBACK_COLORS.length];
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
                    {project.machine && (
                      <span className="siu-machine-tag" title={project.machine}>
                        {shortMachine(project.machine)}
                      </span>
                    )}
                  </button>
                </div>

                {!isCollapsed && (
                  <div className="siu-project-body">
                    <button
                      type="button"
                      className={cx(
                        'siu-side-row',
                        'siu-main-row',
                        view === 'chat' && activeProjectId === project.id && !activeThreadId && 'is-active',
                      )}
                      onClick={() => onSelectChat(project.id)}
                      title={`主对话${project.leadModel ? ` · ${project.leadModel}` : ''}`}
                    >
                      <AgentIcon agent={project.leadAgent ?? 'claude'} size="xs" />
                      <span className="siu-side-row-title">{project.leadModel || '主对话'}</span>
                      <span className="siu-row-caption">主对话</span>
                      <StatusDot status={project.leadStatus ?? 'idle'} />
                    </button>

                    {projectThreads.length > 0 && (
                      <div className="siu-thread-tree">
                        {groups.map((group, gi) => (
                          <div className="siu-thread-group" key={group.taskId ?? `ungrouped-${gi}`}>
                            {group.taskId && (
                              <div className="siu-task-group-head" title={taskById.get(group.taskId) ?? group.taskId}>
                                <span className="siu-task-chip">{group.taskId}</span>
                                <span className="siu-task-group-title">
                                  {taskById.get(group.taskId) ?? '未命名任务'}
                                </span>
                              </div>
                            )}
                            {group.threads.map((thread) => (
                              <button
                                key={thread.id}
                                type="button"
                                className={cx(
                                  'siu-side-row',
                                  'siu-worker-row',
                                  view === 'chat' &&
                                    activeProjectId === project.id &&
                                    activeThreadId === thread.id &&
                                    'is-active',
                                )}
                                onClick={() => onSelectChat(project.id, thread.id)}
                                title={`${thread.title} · ${statusLabel(thread.status)}`}
                              >
                                <StatusDot status={thread.status} spinner={thread.status === 'working'} />
                                <AgentIcon agent={thread.agent} size="xs" />
                                <span className="siu-side-row-title">{thread.title}</span>
                                {thread.unread && <span className="siu-unread-dot" aria-label="未读" />}
                                <span className="siu-worker-progress">
                                  {typeof thread.stepTotal === 'number' && thread.stepTotal > 0
                                    ? `${thread.stepDone ?? 0}/${thread.stepTotal}`
                                    : statusLabel(thread.status)}
                                </span>
                              </button>
                            ))}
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
            <button type="button" className="siu-new-project-btn" onClick={openNewProject}>
              <span className="siu-plus">+</span>
              <span>新建项目</span>
            </button>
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
