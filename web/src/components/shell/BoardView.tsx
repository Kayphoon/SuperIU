import * as React from 'react';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import type { FormEvent } from 'react';
import type {
  ApiBridge,
  BootstrapData,
  DiffFile,
  FeatureTask,
  TaskStatus,
  WorkerThread,
} from '../../api/types';
import {
  AgentIcon,
  AgentIconStack,
  StatusDot,
  TASK_COLUMNS,
  cx,
  formatRelative,
  resolveBridge,
  statusLabel,
  taskStatusLabel,
} from './AgentIcon';
import { fetchVisibleBootstrap, isPageHidden, subscribePageLifecycle } from '../../lib/visibility';
// @ts-ignore -- CSS is bundled by esbuild / the host app bundler
import './shell.css';

export interface BoardViewProps {
  projectId: string;
  onOpenThread?: (id: string) => void;
  onOpenTask?: (id: string) => void;
  bridge?: ApiBridge;
}

interface BoardDetail {
  task: FeatureTask;
  threads: WorkerThread[];
  diff: DiffFile[];
}

const STATUS_ACTIONS: Array<{ status: TaskStatus; label: string }> = [
  { status: 'running', label: '移至进行中' },
  { status: 'review', label: '移至待验收' },
  { status: 'done', label: '移至已完成' },
];

function progressPercent(done?: number, total?: number): number {
  if (!total || total <= 0) return 0;
  return Math.max(0, Math.min(100, Math.round(((done ?? 0) / total) * 100)));
}

export function BoardView({ projectId, onOpenThread, onOpenTask, bridge }: BoardViewProps) {
  const [boot, setBoot] = useState<BootstrapData | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [newTitle, setNewTitle] = useState('');
  const [newDesc, setNewDesc] = useState('');
  const [showDesc, setShowDesc] = useState(false);
  const [creating, setCreating] = useState(false);
  const [createError, setCreateError] = useState<string | null>(null);
  const [selectedTaskId, setSelectedTaskId] = useState<string | null>(null);
  const [detail, setDetail] = useState<BoardDetail | null>(null);
  const [detailLoading, setDetailLoading] = useState(false);
  const [detailError, setDetailError] = useState<string | null>(null);
  const [updatingStatus, setUpdatingStatus] = useState<TaskStatus | null>(null);
  const [toast, setToast] = useState<string | null>(null);
  const mountedRef = useRef(true);
  const bootSeqRef = useRef(0);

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
          setError('未连接 SuperIU 后端');
        }
        return;
      }
      const pending = fetchVisibleBootstrap(b);
      if (!pending) return;
      const req = ++bootSeqRef.current;
      try {
        const data = await pending;
        if (!mountedRef.current || req !== bootSeqRef.current || isPageHidden()) return;
        setBoot(data);
        setError(null);
      } catch (e) {
        if (mountedRef.current && !silent && req === bootSeqRef.current && !isPageHidden()) {
          setError(e instanceof Error ? e.message : '加载看板失败');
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
      if (ev.type === 'tasks' || ev.type === 'threads' || ev.type === 'snapshot') {
        void load(true);
      }
    });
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

  useEffect(() => {
    setSelectedTaskId(null);
    setDetail(null);
    setDetailError(null);
    setNewTitle('');
    setNewDesc('');
    setShowDesc(false);
    setCreateError(null);
  }, [projectId]);

  useEffect(() => {
    if (!toast) return;
    const timer = window.setTimeout(() => setToast(null), 2600);
    return () => window.clearTimeout(timer);
  }, [toast]);

  const closeDetail = useCallback(() => {
    setSelectedTaskId(null);
    setDetail(null);
    setDetailError(null);
    setDetailLoading(false);
    setUpdatingStatus(null);
  }, []);

  useEffect(() => {
    if (!selectedTaskId) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') closeDetail();
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [selectedTaskId, closeDetail]);

  const tasks = useMemo(
    () => (boot?.tasks ?? []).filter((t) => t.projectId === projectId),
    [boot, projectId],
  );

  const project = useMemo(
    () => boot?.projects.find((p) => p.id === projectId),
    [boot, projectId],
  );

  const threadById = useMemo(() => {
    const map = new Map<string, WorkerThread>();
    for (const t of boot?.threads ?? []) map.set(t.id, t);
    return map;
  }, [boot]);

  const agentsForTask = (task: FeatureTask): string[] => {
    const agents: string[] = [];
    for (const id of task.threadIds) {
      const t = threadById.get(id);
      if (t?.agent) agents.push(t.agent);
    }
    return agents;
  };

  const handleCreate = async (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    const title = newTitle.trim();
    if (!title || creating) return;
    const b = resolveBridge(bridge);
    if (!b) {
      setCreateError('未连接 SuperIU 后端');
      return;
    }
    setCreating(true);
    setCreateError(null);
    try {
      const created = await b.createTask({
        projectId,
        title,
        description: newDesc.trim() || undefined,
      });
      if (mountedRef.current) {
        setBoot((prev) => (prev ? { ...prev, tasks: [...prev.tasks, created] } : prev));
        setNewTitle('');
        setNewDesc('');
        setShowDesc(false);
        setToast('已创建需求');
      }
    } catch (err) {
      if (mountedRef.current) setCreateError(err instanceof Error ? err.message : '创建需求失败');
    } finally {
      if (mountedRef.current) setCreating(false);
    }
  };

  const openDetail = async (taskId: string) => {
    setSelectedTaskId(taskId);
    setDetail(null);
    setDetailError(null);
    setDetailLoading(true);
    const b = resolveBridge(bridge);
    if (!b) {
      setDetailError('未连接 SuperIU 后端');
      setDetailLoading(false);
      return;
    }
    try {
      const data = await b.getTaskDetail({ taskId });
      if (mountedRef.current) setDetail(data);
    } catch (err) {
      if (mountedRef.current) setDetailError(err instanceof Error ? err.message : '加载需求详情失败');
    } finally {
      if (mountedRef.current) setDetailLoading(false);
    }
  };

  const moveTask = async (task: FeatureTask, status: TaskStatus) => {
    if (updatingStatus) return;
    const b = resolveBridge(bridge);
    if (!b) {
      setDetailError('未连接 SuperIU 后端');
      return;
    }
    setUpdatingStatus(status);
    setDetailError(null);
    try {
      const res = await b.updateTaskStatus({ taskId: task.id, status });
      if (!res.ok) throw new Error('更新任务状态失败');
      const now = new Date().toISOString();
      if (mountedRef.current) {
        setBoot((prev) =>
          prev
            ? {
                ...prev,
                tasks: prev.tasks.map((t) =>
                  t.id === task.id ? { ...t, status, updatedAt: now } : t,
                ),
              }
            : prev,
        );
        setDetail((d) =>
          d && d.task.id === task.id ? { ...d, task: { ...d.task, status, updatedAt: now } } : d,
        );
        setToast(`已移至${taskStatusLabel(status)}`);
      }
    } catch (err) {
      if (mountedRef.current) setDetailError(err instanceof Error ? err.message : '更新任务状态失败');
    } finally {
      if (mountedRef.current) setUpdatingStatus(null);
    }
  };

  const selectedTask = detail?.task ?? tasks.find((t) => t.id === selectedTaskId) ?? null;
  const selectedThreads =
    detail?.threads ??
    (selectedTask ? selectedTask.threadIds.map((id) => threadById.get(id)).filter((t): t is WorkerThread => Boolean(t)) : []);

  return (
    <section className="siu-board" aria-label="需求看板">
      <header className="siu-board-head">
        <div className="siu-board-head-left">
          <h2>需求看板</h2>
          {project && (
            <span className="siu-board-project">
              <span
                className="siu-project-color siu-project-color-sm"
                style={{ background: project.color || 'var(--siu-muted, #71717a)' }}
              />
              {project.name}
            </span>
          )}
        </div>
        <span className="siu-board-total">{tasks.length} 项需求</span>
      </header>

      <div className="siu-board-create">
        <form className="siu-board-create-form" onSubmit={handleCreate}>
          <input
            type="text"
            value={newTitle}
            onChange={(e) => setNewTitle(e.target.value)}
            placeholder="新建需求标题，回车创建…"
            aria-label="新建需求标题"
            disabled={creating}
          />
          <button
            type="button"
            className="siu-btn siu-btn-sm"
            onClick={() => setShowDesc((v) => !v)}
            aria-expanded={showDesc}
          >
            {showDesc ? '收起描述' : '+ 描述'}
          </button>
          <button
            type="submit"
            className="siu-btn siu-btn-sm siu-btn-primary"
            disabled={!newTitle.trim() || creating}
          >
            {creating ? '创建中…' : '创建需求'}
          </button>
        </form>
        {showDesc && (
          <textarea
            value={newDesc}
            onChange={(e) => setNewDesc(e.target.value)}
            placeholder="需求描述（可选）"
            aria-label="新建需求描述"
            rows={2}
            disabled={creating}
          />
        )}
        {createError && <div className="siu-inline-error">{createError}</div>}
      </div>

      {loading && !boot ? (
        <div className="siu-board-state">加载看板中…</div>
      ) : error && !boot ? (
        <div className="siu-board-state">
          <span>{error}</span>
          <button type="button" className="siu-btn siu-btn-sm" onClick={() => void load()}>
            重试加载
          </button>
        </div>
      ) : (
        <div className="siu-board-columns">
          {TASK_COLUMNS.map((col) => {
            const colTasks = tasks.filter((t) => t.status === col.status);
            return (
              <div className="siu-board-col" key={col.status} data-status={col.status}>
                <div className="siu-board-col-head">
                  <StatusDot status={col.dot} />
                  <span className="siu-board-col-title">{col.label}</span>
                  <span className="siu-board-col-count">{colTasks.length}</span>
                </div>
                <div className="siu-board-col-body">
                  {colTasks.map((task) => (
                    <button
                      key={task.id}
                      type="button"
                      className="siu-board-card"
                      onClick={() => void openDetail(task.id)}
                      title={task.title}
                    >
                      <span className="siu-board-card-title">{task.title}</span>
                      {task.description && <span className="siu-board-card-desc">{task.description}</span>}
                      <span className="siu-board-card-meta">
                        <AgentIconStack agents={agentsForTask(task)} size="xs" />
                        <span className="siu-board-card-progress">
                          {task.stepDone ?? 0}/{task.stepTotal ?? 0}
                        </span>
                      </span>
                      <span className={cx('siu-progress-bar', `is-${task.status}`)}>
                        <span style={{ width: `${progressPercent(task.stepDone, task.stepTotal)}%` }} />
                      </span>
                    </button>
                  ))}
                  {colTasks.length === 0 && <div className="siu-board-empty-col">暂无</div>}
                </div>
              </div>
            );
          })}
        </div>
      )}

      {selectedTaskId && (
        <div className="siu-modal-backdrop" role="presentation" onClick={closeDetail}>
          <div
            className="siu-modal siu-board-modal"
            role="dialog"
            aria-modal="true"
            aria-label="需求详情"
            onClick={(e) => e.stopPropagation()}
          >
            {detailLoading && !selectedTask ? (
              <div className="siu-board-modal-state">加载需求详情…</div>
            ) : detailError && !selectedTask ? (
              <div className="siu-board-modal-state">
                <span>{detailError}</span>
                <button type="button" className="siu-btn siu-btn-sm" onClick={() => void openDetail(selectedTaskId)}>
                  重试
                </button>
              </div>
            ) : selectedTask ? (
              <>
                <div className="siu-board-modal-head">
                  <StatusDot status={TASK_COLUMNS.find((c) => c.status === selectedTask.status)?.dot ?? 'idle'} />
                  <h3>{selectedTask.title}</h3>
                  <button type="button" className="siu-icon-btn" aria-label="关闭详情" onClick={closeDetail}>
                    ×
                  </button>
                </div>
                <div className="siu-board-modal-meta">
                  <span className={cx('siu-status-badge', `task-${selectedTask.status}`)}>
                    {taskStatusLabel(selectedTask.status)}
                  </span>
                  <span>更新于 {formatRelative(selectedTask.updatedAt)}</span>
                  {typeof selectedTask.stepTotal === 'number' && selectedTask.stepTotal > 0 && (
                    <span>
                      进度 {selectedTask.stepDone ?? 0}/{selectedTask.stepTotal}
                    </span>
                  )}
                </div>
                {selectedTask.description ? (
                  <p className="siu-board-modal-desc">{selectedTask.description}</p>
                ) : (
                  <p className="siu-board-modal-desc is-muted">暂无描述</p>
                )}
                {typeof selectedTask.stepTotal === 'number' && selectedTask.stepTotal > 0 && (
                  <span
                    className={cx('siu-progress-bar', 'siu-progress-bar-lg', `is-${selectedTask.status}`)}
                    title={`${selectedTask.stepDone ?? 0}/${selectedTask.stepTotal}`}
                  >
                    <span
                      style={{
                        width: `${progressPercent(selectedTask.stepDone, selectedTask.stepTotal)}%`,
                      }}
                    />
                  </span>
                )}

                <section className="siu-board-modal-section">
                  <h4>
                    关联线程 <span className="siu-rp-detail-count">{selectedThreads.length}</span>
                  </h4>
                  {selectedThreads.length === 0 ? (
                    <div className="siu-board-modal-empty">暂未关联线程</div>
                  ) : (
                    <div className="siu-thread-cards">
                      {selectedThreads.map((t) => (
                        <button
                          key={t.id}
                          type="button"
                          className="siu-thread-card"
                          onClick={() => {
                            onOpenThread?.(t.id);
                            closeDetail();
                          }}
                          disabled={!onOpenThread}
                          title={onOpenThread ? '打开线程' : undefined}
                        >
                          <AgentIcon agent={t.agent} size="sm" />
                          <span className="siu-thread-card-info">
                            <span className="siu-thread-card-title">{t.title}</span>
                            <span className="siu-thread-card-sub">
                              {statusLabel(t.status)}
                              {typeof t.stepTotal === 'number' && t.stepTotal > 0
                                ? ` · ${t.stepDone ?? 0}/${t.stepTotal}`
                                : ''}
                            </span>
                          </span>
                          {onOpenThread && (
                            <span className="siu-thread-card-arrow" aria-hidden="true">
                              →
                            </span>
                          )}
                        </button>
                      ))}
                    </div>
                  )}
                </section>

                {detail?.diff && detail.diff.length > 0 && (
                  <section className="siu-board-modal-section">
                    <h4>
                      相关变更 <span className="siu-rp-detail-count">{detail.diff.length}</span>
                    </h4>
                    <div className="siu-detail-diff-list">
                      {detail.diff.map((f) => (
                        <div key={f.path} className="siu-detail-diff-row">
                          <span className={cx('siu-file-status', `is-${f.status.toLowerCase()}`)}>{f.status}</span>
                          <span className="siu-detail-diff-path">{f.path}</span>
                          <span className="siu-diff-stat">
                            <span className="add">+{f.additions}</span>
                            <span className="del">-{f.deletions}</span>
                          </span>
                        </div>
                      ))}
                    </div>
                  </section>
                )}

                {detailError && <div className="siu-inline-error siu-board-modal-error">{detailError}</div>}

                <div className="siu-board-modal-actions">
                  {STATUS_ACTIONS.map((action) => (
                    <button
                      key={action.status}
                      type="button"
                      className="siu-btn siu-btn-sm"
                      disabled={updatingStatus !== null || selectedTask.status === action.status}
                      onClick={() => void moveTask(selectedTask, action.status)}
                    >
                      {updatingStatus === action.status ? '更新中…' : action.label}
                    </button>
                  ))}
                  {onOpenTask && (
                    <button
                      type="button"
                      className="siu-btn siu-btn-sm siu-btn-primary siu-board-modal-open"
                      onClick={() => {
                        onOpenTask(selectedTask.id);
                        closeDetail();
                      }}
                    >
                      在右侧打开
                    </button>
                  )}
                </div>
              </>
            ) : (
              <div className="siu-board-modal-state">需求不存在或已删除</div>
            )}
          </div>
        </div>
      )}

      {toast && (
        <div className="siu-toast" role="status">
          {toast}
        </div>
      )}
    </section>
  );
}

export default BoardView;
