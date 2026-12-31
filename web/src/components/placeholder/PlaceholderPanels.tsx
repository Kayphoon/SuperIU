// Temporary shell panels used until web/src/components/shell lands.
// App.tsx imports Sidebar/RightPanel/IconRail/InboxView/BoardView from here;
// swapping to the real shell later only requires changing that import.
import * as React from 'react';
import type {
  BootstrapData,
  ContextData,
  FeatureTask,
  GitStatus,
  InboxItem,
  WorkerThread,
} from '../../api/types';
import { Icon, type IconName } from '../icons/Icon';
import { AgentIcon } from '../chat';

export type MainView = 'chat' | 'inbox' | 'board';
export type RightTab = 'tasks' | 'context' | 'diff';

/* ------------------------------------------------------------------ */
/* Helpers                                                             */
/* ------------------------------------------------------------------ */

function statusDotClass(status?: string): string {
  switch (status) {
    case 'working':
    case 'running':
      return 'is-working';
    case 'done':
      return 'is-done';
    case 'error':
    case 'failed':
      return 'is-error';
    case 'needs_input':
    case 'needs_you':
    case 'review':
      return 'is-warn';
    default:
      return 'is-idle';
  }
}

function statusLabel(status?: string): string {
  switch (status) {
    case 'working':
    case 'running':
      return '进行中';
    case 'done':
      return '已完成';
    case 'error':
    case 'failed':
      return '失败';
    case 'needs_input':
    case 'needs_you':
      return '待确认';
    case 'review':
      return '待审查';
    case 'idle':
      return '空闲';
    default:
      return status || '待办';
  }
}

function formatRelative(iso?: string): string {
  if (!iso) return '';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '';
  const diff = Date.now() - d.getTime();
  if (diff < 60_000) return '刚刚';
  if (diff < 3_600_000) return `${Math.floor(diff / 60_000)} 分钟前`;
  if (diff < 86_400_000) return `${Math.floor(diff / 3_600_000)} 小时前`;
  const m = d.getMonth() + 1;
  const day = d.getDate();
  return `${m}/${day}`;
}

function formatBytes(n?: number): string {
  if (!n || n <= 0) return '';
  if (n < 1024) return `${n} B`;
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(n < 10240 ? 1 : 0)} KB`;
  return `${(n / (1024 * 1024)).toFixed(1)} MB`;
}

/* ------------------------------------------------------------------ */
/* Icon rail                                                           */
/* ------------------------------------------------------------------ */

export interface IconRailProps {
  view: MainView;
  inboxCount: number;
  theme: 'light' | 'dark';
  onViewChange: (view: MainView) => void;
  onToggleTheme: () => void;
}

const RAIL_ITEMS: { view: MainView; icon: IconName; label: string }[] = [
  { view: 'chat', icon: 'message', label: '对话' },
  { view: 'inbox', icon: 'inbox', label: '收件箱' },
  { view: 'board', icon: 'kanban', label: '任务看板' },
];

export function IconRail({ view, inboxCount, theme, onViewChange, onToggleTheme }: IconRailProps) {
  return (
    <nav className="siu-app-rail" aria-label="主导航">
      <div className="siu-rail-logo" title="SuperIU">
        <Icon name="sparkles" size={18} />
      </div>
      <div className="siu-rail-group">
        {RAIL_ITEMS.map((item) => (
          <button
            key={item.view}
            type="button"
            className={`siu-rail-btn ${view === item.view ? 'is-active' : ''}`}
            title={item.label}
            aria-label={item.label}
            aria-pressed={view === item.view}
            onClick={() => onViewChange(item.view)}
          >
            <Icon name={item.icon} size={17} />
            {item.view === 'inbox' && inboxCount > 0 && (
              <span className="siu-rail-badge" aria-label={`${inboxCount} 条未读`}>
                {inboxCount > 9 ? '9+' : inboxCount}
              </span>
            )}
          </button>
        ))}
      </div>
      <div className="siu-rail-spacer" />
      <button
        type="button"
        className="siu-rail-btn"
        title={theme === 'dark' ? '切换到浅色主题' : '切换到深色主题'}
        aria-label="切换主题"
        onClick={onToggleTheme}
      >
        <Icon name="settings" size={17} />
      </button>
    </nav>
  );
}

/* ------------------------------------------------------------------ */
/* Left sidebar                                                        */
/* ------------------------------------------------------------------ */

export interface SidebarProps {
  bootstrap: BootstrapData | null;
  activeProjectId: string;
  activeThreadId?: string;
  view: MainView;
  theme: 'light' | 'dark';
  onSelectProject: (projectId: string) => void;
  onOpenMainChat: (projectId: string) => void;
  onSelectThread: (thread: WorkerThread) => void;
  onToggleTheme: () => void;
}

export function Sidebar({
  bootstrap,
  activeProjectId,
  activeThreadId,
  view,
  theme,
  onSelectProject,
  onOpenMainChat,
  onSelectThread,
  onToggleTheme,
}: SidebarProps) {
  const projects = bootstrap?.projects ?? [];
  const threads = (bootstrap?.threads ?? []).filter((t) => t.projectId === activeProjectId);
  const activeProject = projects.find((p) => p.id === activeProjectId);
  const working = threads.filter((t) => t.status === 'working');
  const others = threads.filter((t) => t.status !== 'working');
  const conn = bootstrap?.connection;

  return (
    <aside className="siu-app-sidebar" aria-label="项目与线程">
      <div className="siu-sidebar-head">
        <span className="siu-sidebar-title">项目</span>
        <span className="siu-sidebar-count">{projects.length}</span>
      </div>

      <div className="siu-sidebar-scroll siu-scroll">
        <div className="siu-project-list">
          {projects.map((p) => {
            const active = p.id === activeProjectId;
            const projectThreads = (bootstrap?.threads ?? []).filter((t) => t.projectId === p.id);
            const workingCount = projectThreads.filter((t) => t.status === 'working').length;
            return (
              <button
                key={p.id}
                type="button"
                className={`siu-project-row ${active ? 'is-active' : ''}`}
                onClick={() => onSelectProject(p.id)}
              >
                <span
                  className="siu-project-dot"
                  style={{ background: p.color || 'var(--muted-foreground)' }}
                />
                <span className="siu-project-main">
                  <span className="siu-project-name">{p.name}</span>
                  <span className="siu-project-path">{p.machine || p.path}</span>
                </span>
                {workingCount > 0 && (
                  <span className="siu-project-working" title={`${workingCount} 个线程进行中`}>
                    {workingCount}
                  </span>
                )}
              </button>
            );
          })}
        </div>

        {activeProject && (
          <>
            <div className="siu-sidebar-section">
              <span>主对话</span>
            </div>
            <button
              type="button"
              className={`siu-thread-row siu-thread-row--main ${
                view === 'chat' && !activeThreadId ? 'is-active' : ''
              }`}
              onClick={() => onOpenMainChat(activeProject.id)}
            >
              <AgentIcon agent={activeProject.leadAgent} size={20} />
              <span className="siu-thread-main">
                <span className="siu-thread-title">主对话</span>
                <span className="siu-thread-sub">
                  {activeProject.leadModel || activeProject.leadAgent || 'Lead'}
                </span>
              </span>
              <span className={`siu-status-dot ${statusDotClass(activeProject.leadStatus)}`} />
            </button>

            {threads.length > 0 && (
              <>
                <div className="siu-sidebar-section">
                  <span>子线程</span>
                  <span className="siu-sidebar-count">{threads.length}</span>
                </div>
                <div className="siu-thread-list">
                  {[...working, ...others].map((t) => (
                    <button
                      key={t.id}
                      type="button"
                      className={`siu-thread-row ${
                        view === 'chat' && activeThreadId === t.id ? 'is-active' : ''
                      }`}
                      onClick={() => onSelectThread(t)}
                      title={`${t.title}${t.summary ? ` — ${t.summary}` : ''}`}
                    >
                      <AgentIcon agent={t.agent} size={20} />
                      <span className="siu-thread-main">
                        <span className="siu-thread-title">{t.title}</span>
                        <span className="siu-thread-sub">
                          {t.stepTotal ? `${t.stepDone ?? 0}/${t.stepTotal} · ` : ''}
                          {statusLabel(t.status)}
                        </span>
                      </span>
                      <span className="siu-thread-side">
                        {t.unread && <span className="siu-unread-dot" title="未读" />}
                        <span className={`siu-status-dot ${statusDotClass(t.status)}`} />
                      </span>
                    </button>
                  ))}
                </div>
              </>
            )}
          </>
        )}
      </div>

      <div className="siu-sidebar-foot">
        <div className="siu-connection" title={conn?.label || '未连接'}>
          <span
            className={`siu-conn-dot ${conn?.ok ? 'is-ok' : 'is-warn'}`}
            aria-hidden="true"
          />
          <span className="siu-conn-label">{conn?.label || '正在连接…'}</span>
        </div>
        <button type="button" className="siu-theme-btn" onClick={onToggleTheme}>
          <Icon name={theme === 'dark' ? 'sun' : 'moon'} size={14} />
          <span>主题切换</span>
          <span className="siu-theme-state">{theme === 'dark' ? '深色' : '浅色'}</span>
        </button>
      </div>
    </aside>
  );
}

/* ------------------------------------------------------------------ */
/* Right panel                                                         */
/* ------------------------------------------------------------------ */

export interface RightPanelProps {
  bootstrap: BootstrapData | null;
  projectId: string;
  activeTab: RightTab;
  selectedTaskId?: string;
  context: ContextData | null;
  diff: GitStatus | null;
  onTabChange: (tab: RightTab) => void;
  onClose: () => void;
  onOpenTask: (taskId: string) => void;
  onOpenThread?: (threadId: string) => void;
}

const RIGHT_TABS: { id: RightTab; label: string; icon: IconName }[] = [
  { id: 'tasks', label: '任务', icon: 'checkCircle' },
  { id: 'context', label: 'Context', icon: 'layers' },
  { id: 'diff', label: 'Diff', icon: 'fileDiff' },
];

function TaskList({
  tasks,
  threads,
  selectedTaskId,
  onOpenTask,
  onOpenThread,
}: {
  tasks: FeatureTask[];
  threads: WorkerThread[];
  selectedTaskId?: string;
  onOpenTask: (id: string) => void;
  onOpenThread?: (id: string) => void;
}) {
  if (tasks.length === 0) {
    return <div className="siu-panel-empty">这个项目还没有任务。</div>;
  }
  return (
    <div className="siu-task-list">
      {tasks.map((task) => {
        const open = task.id === selectedTaskId;
        const assigned = threads.filter(
          (t) => t.taskId === task.id || task.threadIds.includes(t.id),
        );
        return (
          <div key={task.id} className={`siu-task-card ${open ? 'is-open' : ''}`}>
            <button
              type="button"
              className="siu-task-head"
              onClick={() => onOpenTask(task.id)}
              aria-expanded={open}
            >
              <span className={`siu-status-dot ${statusDotClass(task.status)}`} />
              <span className="siu-task-title">{task.title}</span>
              <span className={`siu-task-status ${statusDotClass(task.status)}`}>
                {statusLabel(task.status)}
              </span>
            </button>
            <div className="siu-task-meta">
              <span>
                {task.stepTotal ? `进度 ${task.stepDone ?? 0}/${task.stepTotal}` : '暂无步骤'}
              </span>
              <span>{formatRelative(task.updatedAt)}</span>
            </div>
            {open && (
              <div className="siu-task-detail">
                {task.description && <p className="siu-task-desc">{task.description}</p>}
                {assigned.length > 0 && (
                  <div className="siu-task-threads">
                    {assigned.map((t) => (
                      <button
                        key={t.id}
                        type="button"
                        className="siu-task-thread"
                        onClick={() => onOpenThread?.(t.id)}
                        title={`打开线程：${t.title}`}
                      >
                        <AgentIcon agent={t.agent} size={18} />
                        <span className="siu-task-thread-title">{t.title}</span>
                        <span className={`siu-status-dot ${statusDotClass(t.status)}`} />
                      </button>
                    ))}
                  </div>
                )}
                {!task.description && assigned.length === 0 && (
                  <div className="siu-panel-empty siu-panel-empty--small">暂无更多详情</div>
                )}
              </div>
            )}
          </div>
        );
      })}
    </div>
  );
}

function ContextBody({ context }: { context: ContextData | null }) {
  if (!context) {
    return <div className="siu-panel-empty">正在读取项目 Context…</div>;
  }
  const notes = context.notes ?? [];
  const files = context.files ?? [];
  return (
    <div className="siu-context">
      {context.instructions && (
        <section className="siu-panel-section">
          <h3 className="siu-panel-h3">项目指令</h3>
          <p className="siu-panel-text">{context.instructions}</p>
        </section>
      )}
      <section className="siu-panel-section">
        <h3 className="siu-panel-h3">
          记忆 <span className="siu-panel-badge">{notes.length}</span>
        </h3>
        {notes.length === 0 ? (
          <div className="siu-panel-empty siu-panel-empty--small">还没有项目记忆。</div>
        ) : (
          <ul className="siu-note-list">
            {notes.map((n) => (
              <li key={n.id} className="siu-note-row">
                <span className="siu-note-text">{n.text}</span>
                <span className="siu-note-meta">
                  {n.source} · rev {n.rev}
                </span>
              </li>
            ))}
          </ul>
        )}
      </section>
      <section className="siu-panel-section">
        <h3 className="siu-panel-h3">
          上下文文件 <span className="siu-panel-badge">{files.length}</span>
        </h3>
        {files.length === 0 ? (
          <div className="siu-panel-empty siu-panel-empty--small">还没有添加上下文文件。</div>
        ) : (
          <ul className="siu-file-list">
            {files.map((f) => (
              <li key={f.path} className="siu-file-row">
                <span className="siu-file-icon">
                  <Icon name="fileCode" size={14} />
                </span>
                <span className="siu-file-main">
                  <span className="siu-file-path" title={f.path}>
                    {f.path}
                  </span>
                  <span className="siu-file-meta">
                    {f.pinned ? '已固定' : '未固定'}
                    {f.addedBy ? ` · ${f.addedBy}` : ''}
                    {f.size ? ` · ${formatBytes(f.size)}` : ''}
                  </span>
                </span>
              </li>
            ))}
          </ul>
        )}
      </section>
    </div>
  );
}

function DiffBody({ diff }: { diff: GitStatus | null }) {
  if (!diff) {
    return <div className="siu-panel-empty">正在读取工作区改动…</div>;
  }
  const files = diff.files ?? [];
  return (
    <div className="siu-diff">
      <div className="siu-diff-summary">
        <span className="siu-diff-branch">
          <Icon name="gitBranch" size={13} />
          {diff.branch || '未检测到分支'}
        </span>
        <span className="siu-diff-counts">
          {diff.ahead ? `↑${diff.ahead}` : '↑0'} {diff.behind ? `↓${diff.behind}` : '↓0'}
        </span>
      </div>
      {files.length === 0 ? (
        <div className="siu-panel-empty">工作区干净，没有未提交改动。</div>
      ) : (
        <ul className="siu-diff-list">
          {files.map((f) => (
            <li key={f.path} className="siu-diff-row">
              <div className="siu-diff-row-head">
                <span className={`siu-diff-status is-${f.status}`}>{f.status}</span>
                <span className="siu-diff-path" title={f.path}>
                  {f.path}
                </span>
                <span className="siu-diff-stat siu-diff-stat--add">+{f.additions}</span>
                <span className="siu-diff-stat siu-diff-stat--del">-{f.deletions}</span>
              </div>
              {f.diff && (
                <pre className="siu-diff-preview">
                  {f.diff.split('\n').slice(0, 12).join('\n')}
                </pre>
              )}
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

export function RightPanel({
  bootstrap,
  projectId,
  activeTab,
  selectedTaskId,
  context,
  diff,
  onTabChange,
  onClose,
  onOpenTask,
  onOpenThread,
}: RightPanelProps) {
  const tasks = (bootstrap?.tasks ?? []).filter((t) => t.projectId === projectId);
  const threads = (bootstrap?.threads ?? []).filter((t) => t.projectId === projectId);

  return (
    <aside className="siu-app-right" aria-label="右侧面板">
      <header className="siu-right-head">
        <div className="siu-right-tabs" role="tablist" aria-label="右侧面板标签">
          {RIGHT_TABS.map((tab) => (
            <button
              key={tab.id}
              type="button"
              role="tab"
              aria-selected={activeTab === tab.id}
              className={`siu-right-tab ${activeTab === tab.id ? 'is-active' : ''}`}
              onClick={() => onTabChange(tab.id)}
            >
              <Icon name={tab.icon} size={13} />
              <span>{tab.label}</span>
            </button>
          ))}
        </div>
        <button
          type="button"
          className="siu-icon-btn"
          onClick={onClose}
          title="收起右侧面板"
          aria-label="收起右侧面板"
        >
          <Icon name="panelRight" size={16} />
        </button>
      </header>
      <div className="siu-right-body siu-scroll">
        {activeTab === 'tasks' && (
          <TaskList
            tasks={tasks}
            threads={threads}
            selectedTaskId={selectedTaskId}
            onOpenTask={onOpenTask}
            onOpenThread={onOpenThread}
          />
        )}
        {activeTab === 'context' && <ContextBody context={context} />}
        {activeTab === 'diff' && <DiffBody diff={diff} />}
      </div>
    </aside>
  );
}

/* ------------------------------------------------------------------ */
/* Inbox view                                                          */
/* ------------------------------------------------------------------ */

export interface InboxViewProps {
  bootstrap: BootstrapData | null;
  onAnswer: (inboxId: string, optionIndex?: number, text?: string) => void;
  onOpenThread: (projectId: string, threadId?: string) => void;
}

function inboxKindLabel(kind: InboxItem['kind']): string {
  switch (kind) {
    case 'question':
      return '提问';
    case 'approval':
      return '审批';
    case 'permission':
      return '权限';
    case 'review':
      return '审查';
    case 'error':
      return '错误';
    default:
      return kind;
  }
}

export function InboxView({ bootstrap, onAnswer, onOpenThread }: InboxViewProps) {
  const items = bootstrap?.inbox ?? [];
  return (
    <div className="siu-page siu-inbox-page">
      <header className="siu-page-head">
        <div>
          <h1 className="siu-page-title">收件箱</h1>
          <p className="siu-page-sub">需要你确认的问题、审批和回报</p>
        </div>
        <span className="siu-page-count">{items.length}</span>
      </header>
      <div className="siu-page-scroll siu-scroll">
        {items.length === 0 ? (
          <div className="siu-page-empty">
            <Icon name="inbox" size={26} />
            <span>收件箱是空的，一切都在按计划推进。</span>
          </div>
        ) : (
          <div className="siu-inbox-list">
            {items.map((item) => {
              const project = bootstrap?.projects.find((p) => p.id === item.projectId);
              return (
                <article key={item.id} className="siu-inbox-card">
                  <div className="siu-inbox-card-head">
                    <span className={`siu-inbox-kind is-${item.kind}`}>{inboxKindLabel(item.kind)}</span>
                    <span className="siu-inbox-project">
                      {project?.name || item.projectId}
                      {item.threadTitle ? ` · ${item.threadTitle}` : ''}
                    </span>
                    <span className="siu-inbox-time">{formatRelative(item.createdAt)}</span>
                  </div>
                  <h2 className="siu-inbox-title">{item.title}</h2>
                  {item.detail && <p className="siu-inbox-detail">{item.detail}</p>}
                  <div className="siu-inbox-actions">
                    {(item.options ?? []).map((opt, idx) => (
                      <button
                        key={`${item.id}-${idx}`}
                        type="button"
                        className="siu-btn"
                        onClick={() => onAnswer(item.id, idx)}
                      >
                        {opt}
                      </button>
                    ))}
                    {item.threadId && (
                      <button
                        type="button"
                        className="siu-btn siu-btn--ghost"
                        onClick={() => onOpenThread(item.projectId, item.threadId)}
                      >
                        打开线程
                      </button>
                    )}
                  </div>
                </article>
              );
            })}
          </div>
        )}
      </div>
    </div>
  );
}

/* ------------------------------------------------------------------ */
/* Board view                                                          */
/* ------------------------------------------------------------------ */

export interface BoardViewProps {
  bootstrap: BootstrapData | null;
  projectId: string;
  onOpenTask: (taskId: string) => void;
}

const BOARD_COLUMNS: { status: FeatureTask['status']; label: string }[] = [
  { status: 'todo', label: '待办' },
  { status: 'running', label: '进行中' },
  { status: 'review', label: '待审查' },
  { status: 'done', label: '已完成' },
];

export function BoardView({ bootstrap, projectId, onOpenTask }: BoardViewProps) {
  const tasks = (bootstrap?.tasks ?? []).filter((t) => t.projectId === projectId);
  const project = bootstrap?.projects.find((p) => p.id === projectId);
  return (
    <div className="siu-page siu-board-page">
      <header className="siu-page-head">
        <div>
          <h1 className="siu-page-title">{project?.name || '项目'} · 任务看板</h1>
          <p className="siu-page-sub">按状态浏览任务，点击卡片在右侧查看详情</p>
        </div>
        <span className="siu-page-count">{tasks.length}</span>
      </header>
      <div className="siu-board-scroll siu-scroll">
        <div className="siu-board">
          {BOARD_COLUMNS.map((col) => {
            const colTasks = tasks.filter((t) => t.status === col.status);
            return (
              <section key={col.status} className="siu-board-col">
                <header className="siu-board-col-head">
                  <span className={`siu-status-dot ${statusDotClass(col.status)}`} />
                  <span>{col.label}</span>
                  <span className="siu-board-col-count">{colTasks.length}</span>
                </header>
                <div className="siu-board-cards">
                  {colTasks.map((task) => (
                    <button
                      key={task.id}
                      type="button"
                      className="siu-board-card"
                      onClick={() => onOpenTask(task.id)}
                    >
                      <span className="siu-board-card-title">{task.title}</span>
                      {task.description && (
                        <span className="siu-board-card-desc">{task.description}</span>
                      )}
                      <span className="siu-board-card-meta">
                        {task.stepTotal ? `${task.stepDone ?? 0}/${task.stepTotal}` : '无步骤'}
                        <span>{formatRelative(task.updatedAt)}</span>
                      </span>
                    </button>
                  ))}
                  {colTasks.length === 0 && <div className="siu-board-empty">暂无任务</div>}
                </div>
              </section>
            );
          })}
        </div>
      </div>
    </div>
  );
}
