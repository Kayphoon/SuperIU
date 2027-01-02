import * as React from 'react';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import type { FormEvent } from 'react';
import type {
  ApiBridge,
  BootstrapData,
  ContextData,
  DiffFile,
  FeatureTask,
  GitStatus,
  MemoryNote,
  WorkerThread,
} from '../../api/types';
import {
  AgentIcon,
  AgentIconStack,
  StatusDot,
  TASK_COLUMNS,
  agentLabel,
  agentLongLabel,
  basename,
  cx,
  dirname,
  fileSize,
  formatRelative,
  resolveBridge,
  taskStatusDot,
  taskStatusLabel,
} from './AgentIcon';
import { LiveDot } from './LiveStatus';
import { computeLiveStatus, liveStatusText, useLiveStatus } from './live-status';
import { MergeTrainView } from '../mergetrain';
import { ReviewDiffPanel } from './ReviewDiffPanel';
import {
  fetchVisibleBootstrap,
  isPageHidden,
  subscribePageLifecycle,
  trackLifecycleRequest,
} from '../../lib/visibility';
import { ViewRecovery } from '../../lib/view-recovery';
// @ts-ignore -- CSS is bundled by esbuild / the host app bundler
import './shell.css';

export type RightPanelTab = 'tasks' | 'context' | 'diff' | 'mergetrain';

export interface RightPanelProps {
  projectId: string;
  threadId?: string;
  tab?: RightPanelTab;
  openDetailTaskId?: string | null;
  onDetailTaskOpened?: () => void;
  onTabChange?: (tab: RightPanelTab) => void;
  onOpenThread?: (threadId: string) => void;
  onOpenProjectThread?: (projectId: string, threadId?: string) => void;
  onOpenFile?: (path: string) => void;
  onOpenOutputs?: (taskId?: string) => void;
  onOpenTerminal?: () => void;
  onClose?: () => void;
  bridge?: ApiBridge;
}

const TABS: Array<{ id: RightPanelTab; label: string }> = [
  { id: 'tasks', label: '特性' },
  { id: 'context', label: 'Context' },
  { id: 'mergetrain', label: '合并' },
];

interface TaskDetailData {
  task: FeatureTask;
  threads: WorkerThread[];
  diff: DiffFile[];
}

function progressPercent(done?: number, total?: number): number {
  if (!total || total <= 0) return 0;
  return Math.max(0, Math.min(100, Math.round(((done ?? 0) / total) * 100)));
}

function memorySource(source: string): { label: string; tone: string } {
  const s = (source || '').toLowerCase();
  if (s === 'user' || s.includes('用户')) return { label: '用户', tone: 'user' };
  if (s === 'lead' || s === 'main' || s.includes('主对话') || s.includes('superiu')) {
    return { label: '主对话', tone: 'lead' };
  }
  return { label: '子线程', tone: 'worker' };
}

function PinIcon({ off = false }: { off?: boolean }) {
  return (
    <svg viewBox="0 0 16 16" width="13" height="13" aria-hidden="true">
      <path
        d="M9.7 2.2l4.1 4.1-1.2 1.2-.7-.3-2.2 2.2.2 1.5-1.1 1.1-2.3-2.3-2.6 2.6-.7-.7 2.6-2.6-2.3-2.3 1.1-1.1 1.5.2 2.2-2.2-.3-.7 1.2-1.2z"
        fill="none"
        stroke="currentColor"
        strokeWidth="1.15"
        strokeLinejoin="round"
      />
      {off && <path d="M2.4 13.6L13.6 2.4" stroke="currentColor" strokeWidth="1.3" strokeLinecap="round" />}
    </svg>
  );
}

function XIcon() {
  return (
    <svg viewBox="0 0 16 16" width="12" height="12" aria-hidden="true">
      <path d="M4 4l8 8M12 4l-8 8" stroke="currentColor" strokeWidth="1.4" strokeLinecap="round" />
    </svg>
  );
}

function EditIcon() {
  return (
    <svg viewBox="0 0 16 16" width="12" height="12" aria-hidden="true">
      <path
        d="M3 13l.6-2.7L10.8 3l2.2 2.2-7.2 7.2L3 13zM9.6 4.2l2.2 2.2"
        fill="none"
        stroke="currentColor"
        strokeWidth="1.25"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
    </svg>
  );
}

function FileIcon() {
  return (
    <svg viewBox="0 0 16 16" width="14" height="14" aria-hidden="true">
      <path
        d="M4 2.2h5l3 3v8.6H4V2.2z"
        fill="none"
        stroke="currentColor"
        strokeWidth="1.2"
        strokeLinejoin="round"
      />
      <path d="M9 2.4v3h3" fill="none" stroke="currentColor" strokeWidth="1.1" strokeLinejoin="round" />
    </svg>
  );
}

function ChevronIcon({ open }: { open: boolean }) {
  return (
    <svg className={cx('siu-chevron', open && 'is-open')} viewBox="0 0 12 12" width="11" height="11" aria-hidden="true">
      <path d="M4 2.5L7.5 6 4 9.5" fill="none" stroke="currentColor" strokeWidth="1.4" strokeLinecap="round" strokeLinejoin="round" />
    </svg>
  );
}

function ListIcon() {
  return (
    <svg viewBox="0 0 16 16" width="13" height="13" aria-hidden="true">
      <path d="M3 4.5h10M3 8h10M3 11.5h10" stroke="currentColor" strokeWidth="1.3" strokeLinecap="round" />
    </svg>
  );
}

function ColumnsIcon() {
  return (
    <svg viewBox="0 0 16 16" width="13" height="13" aria-hidden="true">
      <rect x="2.4" y="3" width="3" height="10" rx="0.7" fill="none" stroke="currentColor" strokeWidth="1.1" />
      <rect x="6.5" y="3" width="3" height="7" rx="0.7" fill="none" stroke="currentColor" strokeWidth="1.1" />
      <rect x="10.6" y="3" width="3" height="8.5" rx="0.7" fill="none" stroke="currentColor" strokeWidth="1.1" />
    </svg>
  );
}

function BrainIcon() {
  return (
    <svg viewBox="0 0 16 16" width="13" height="13" aria-hidden="true">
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

export function RightPanel({
  projectId,
  threadId,
  tab,
  openDetailTaskId,
  onDetailTaskOpened,
  onTabChange,
  onOpenThread,
  onOpenProjectThread,
  onOpenFile,
  onOpenOutputs,
  onOpenTerminal,
  onClose,
  bridge,
}: RightPanelProps) {
  const [internalTab, setInternalTab] = useState<RightPanelTab>('tasks');
  const activeTab = tab ?? internalTab;
  const mountedRef = useRef(true);
  const projectIdRef = useRef(projectId);
  projectIdRef.current = projectId;
  const bootSeqRef = useRef(0);
  const bootFetchStartRef = useRef(0);
  const contextReqSeqRef = useRef(0);
  const diffReqSeqRef = useRef(0);
  const detailReqSeqRef = useRef(0);
  const lastAutoOpenedRef = useRef<string | null>(null);

  const [boot, setBoot] = useState<BootstrapData | null>(null);
  const [bootError, setBootError] = useState<string | null>(null);
  const liveStore = useLiveStatus(bridge);

  const [taskLayout, setTaskLayout] = useState<'list' | 'grid'>('list');
  const [showNewTask, setShowNewTask] = useState(false);
  const [taskTitle, setTaskTitle] = useState('');
  const [taskDesc, setTaskDesc] = useState('');
  const [creatingTask, setCreatingTask] = useState(false);
  const [taskError, setTaskError] = useState<string | null>(null);

  const [detailTaskId, setDetailTaskId] = useState<string | null>(null);
  const [detail, setDetail] = useState<TaskDetailData | null>(null);
  const [detailLoading, setDetailLoading] = useState(false);
  const [detailError, setDetailError] = useState<string | null>(null);

  const [context, setContext] = useState<ContextData | null>(null);
  const [ctxLoading, setCtxLoading] = useState(false);
  const [ctxError, setCtxError] = useState<string | null>(null);
  const [instructionsOpen, setInstructionsOpen] = useState(true);
  const [fileInput, setFileInput] = useState('');
  const [fileBusy, setFileBusy] = useState<string | null>(null);
  const [fileError, setFileError] = useState<string | null>(null);
  const [rememberText, setRememberText] = useState('');
  const [rememberBusy, setRememberBusy] = useState(false);
  const [rememberError, setRememberError] = useState<string | null>(null);
  const [editingId, setEditingId] = useState<string | null>(null);
  const [editText, setEditText] = useState('');
  const [editBusy, setEditBusy] = useState(false);
  const [editError, setEditError] = useState<string | null>(null);

  const [diff, setDiff] = useState<GitStatus | null>(null);
  const [diffLoading, setDiffLoading] = useState(false);
  const [diffError, setDiffError] = useState<string | null>(null);

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
    };
  }, []);

  const changeTab = (next: RightPanelTab) => {
    if (tab === undefined) setInternalTab(next);
    onTabChange?.(next);
  };

  const loadBoot = useCallback(
    async (silent = false) => {
      const b = resolveBridge(bridge);
      if (!b) {
        if (mountedRef.current && !silent) setBootError('未连接 SuperIU 后端');
        return;
      }
      const startedAt = Date.now();
      const pending = fetchVisibleBootstrap(b);
      if (!pending) return;
      bootFetchStartRef.current = Math.max(bootFetchStartRef.current, startedAt);
      const req = ++bootSeqRef.current;
      try {
        const data = await pending;
        if (!mountedRef.current || req !== bootSeqRef.current || isPageHidden()) return;
        setBoot(data);
        setBootError(null);
      } catch (e) {
        if (mountedRef.current && !silent && req === bootSeqRef.current && !isPageHidden()) {
          setBootError(e instanceof Error ? e.message : '加载任务失败');
        }
      }
    },
    [bridge],
  );

  const viewRecoveryRef = useRef<ViewRecovery | null>(null);
  const loadContextRef = useRef<(opts?: boolean | { silent?: boolean; fromRetry?: boolean }) => void>(null);

  useEffect(() => {
    return () => {
      viewRecoveryRef.current?.dispose();
      viewRecoveryRef.current = null;
    };
  }, []);

  const getViewRecovery = useCallback((): ViewRecovery => {
    if (!viewRecoveryRef.current) {
      viewRecoveryRef.current = new ViewRecovery({
        isTargetCurrent: (kind, targetKey) =>
          kind === 'context' && targetKey === projectIdRef.current && activeTabRef.current === 'context',
        onRetry: (kind, targetKey) => {
          if (kind !== 'context' || targetKey !== projectIdRef.current) return;
          void loadContextRef.current?.({ silent: true, fromRetry: true });
        },
        onChange: () => {
          if (!mountedRef.current || isPageHidden()) return;
          if (activeTabRef.current !== 'context') return;
          const info = viewRecoveryRef.current?.getEntry('context', projectIdRef.current);
          if (!info) return;
          if (info.failed) {
            setCtxError(
              info.exhausted
                ? 'Context 加载多次失败，请检查服务状态后点击重试'
                : 'Context 加载失败，已保留上次内容，正在自动重试…',
            );
          } else {
            setCtxError(null);
          }
        },
      });
    }
    return viewRecoveryRef.current;
  }, []);

  const loadContext = useCallback(
    async (silentOrOpts: boolean | { silent?: boolean; fromRetry?: boolean } = false) => {
      const silent = typeof silentOrOpts === 'boolean' ? silentOrOpts : !!silentOrOpts.silent;
      const fromRetry = typeof silentOrOpts === 'boolean' ? false : !!silentOrOpts.fromRetry;
      const b = resolveBridge(bridge);
      if (!b) {
        if (!silent) setCtxError('未连接 SuperIU 后端');
        return;
      }
      if (isPageHidden()) return;
      const pid = projectId;
      const vr = getViewRecovery();
      if (!fromRetry && vr.shouldDeferExternal('context', pid)) {
        return;
      }
      const seq = ++contextReqSeqRef.current;
      if (!silent) setCtxLoading(true);
      try {
        const data = await vr.run('context', pid, () =>
          trackLifecycleRequest(b.getContext({ projectId: pid }), 'context'),
        );
        if (
          mountedRef.current &&
          seq === contextReqSeqRef.current &&
          projectIdRef.current === pid &&
          !isPageHidden()
        ) {
          setContext(data);
          setCtxError(null);
        }
      } catch (e) {
        // Silent and non-silent failures surface Chinese failure + retry state
        // while preserving any previously loaded context data. seq guard
        // prevents late old-project responses from touching current project.
        if (
          mountedRef.current &&
          seq === contextReqSeqRef.current &&
          projectIdRef.current === pid &&
          !isPageHidden()
        ) {
          const info = vr.getEntry('context', pid);
          setCtxError(info?.exhausted ? 'Context 加载多次失败，请检查服务状态后点击重试' : 'Context 加载失败，已保留上次内容，正在自动重试…');
        }
      } finally {
        if (
          mountedRef.current &&
          seq === contextReqSeqRef.current &&
          projectIdRef.current === pid
        ) {
          setCtxLoading(false);
        }
      }
    },
    [bridge, projectId, getViewRecovery],
  );

  useEffect(() => {
    loadContextRef.current = loadContext;
  }, [loadContext]);

  const retryContextManual = useCallback(async () => {
    viewRecoveryRef.current?.resetForManual('context', projectIdRef.current);
    await loadContext();
  }, [loadContext]);

  const loadDiff = useCallback(
    async (silent = false) => {
      const b = resolveBridge(bridge);
      if (!b) {
        if (!silent) setDiffError('未连接 SuperIU 后端');
        return;
      }
      if (isPageHidden()) return;
      const seq = ++diffReqSeqRef.current;
      const pid = projectId;
      if (!silent) setDiffLoading(true);
      try {
        const data = await trackLifecycleRequest(b.getProjectDiff({ projectId }), 'diff');
        if (
          mountedRef.current &&
          seq === diffReqSeqRef.current &&
          projectIdRef.current === pid &&
          !isPageHidden()
        ) {
          setDiff(data);
          setDiffError(null);
        }
      } catch (e) {
        if (
          mountedRef.current &&
          !silent &&
          seq === diffReqSeqRef.current &&
          projectIdRef.current === pid &&
          !isPageHidden()
        ) {
          setDiffError(e instanceof Error ? e.message : '加载 Diff 失败');
        }
      } finally {
        if (
          mountedRef.current &&
          !silent &&
          seq === diffReqSeqRef.current &&
          projectIdRef.current === pid &&
          !isPageHidden()
        ) {
          setDiffLoading(false);
        }
      }
    },
    [bridge, projectId],
  );

  const activeTabRef = useRef(activeTab);
  activeTabRef.current = activeTab;
  const contextRef = useRef(context);
  contextRef.current = context;
  const diffRef = useRef(diff);
  diffRef.current = diff;
  const ctxLoadingRef = useRef(ctxLoading);
  ctxLoadingRef.current = ctxLoading;
  const diffLoadingRef = useRef(diffLoading);
  diffLoadingRef.current = diffLoading;

  useEffect(() => {
    void loadBoot();
    const b = resolveBridge(bridge);
    if (!b) return;
    const off = b.onEvent((ev) => {
      if (isPageHidden()) return;
      if (ev.type === 'tasks' || ev.type === 'threads' || ev.type === 'snapshot') {
        void loadBoot(true);
      }
    });
    // Pause polling while hidden; shared lifecycle resyncs current tab on return.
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
        if (!isPageHidden()) void loadBoot(true);
      }, 5000);
    };
    const resume = () => {
      void loadBoot(true);
      if (activeTabRef.current === 'context') {
        // Open load (not silent): surfaces failure and clears loading in finally.
        void loadContext();
      }
      if (activeTabRef.current === 'diff') {
        void loadDiff();
      }
    };
    const unsubLifecycle = subscribePageLifecycle((ev) => {
      if (ev.type === 'visibility') {
        if (ev.hidden) {
          bootSeqRef.current += 1;
          contextReqSeqRef.current += 1;
          diffReqSeqRef.current += 1;
          // Invalidate loading flags from pre-hide requests that we just
          // invalidated above, so they cannot stay stuck on silent resume.
          ctxLoadingRef.current = false;
          diffLoadingRef.current = false;
          setCtxLoading(false);
          setDiffLoading(false);
          stopTimer();
        } else {
          startTimer();
          resume();
        }
      } else if (ev.type === 'online' && !ev.hidden) {
        resume();
      }
    });
    startTimer();
    return () => {
      off();
      stopTimer();
      unsubLifecycle();
    };
  }, [bridge, loadBoot, loadContext, loadDiff]);

  // Reconcile tool signals without letting a stale snapshot delete newer turn signals.
  useEffect(() => {
    if (!liveStore || !boot) return;
    for (const p of boot.projects) {
      if (p.leadStatus && p.leadStatus !== 'working') {
        liveStore.reconcile(p.id, undefined, p.leadStatus, bootFetchStartRef.current, undefined);
      }
    }
    for (const t of boot.threads) {
      if (t.status !== 'working') {
        liveStore.reconcile(t.projectId, t.id, t.status, bootFetchStartRef.current, t.updatedAt);
      }
    }
  }, [boot, liveStore]);

  useEffect(() => {
    // Invalidate any in-flight Context/Diff/detail requests from the previous
    // project so a slow old response can never overwrite the new project.
    contextReqSeqRef.current += 1;
    diffReqSeqRef.current += 1;
    detailReqSeqRef.current += 1;
    lastAutoOpenedRef.current = null;
    viewRecoveryRef.current?.cancelAll(false);
    setContext(null);
    setCtxError(null);
    setCtxLoading(false);
    setEditingId(null);
    setEditText('');
    setEditError(null);
    setFileError(null);
    setFileInput('');
    setRememberText('');
    setRememberError(null);
    setDiff(null);
    setDiffError(null);
    setDetail(null);
    setDetailTaskId(null);
    setDetailError(null);
    setDetailLoading(false);
    setShowNewTask(false);
    setTaskError(null);
  }, [projectId]);

  useEffect(() => {
    if (activeTab === 'context') void loadContext();
    else viewRecoveryRef.current?.cancelTarget('context', projectIdRef.current, false);
  }, [activeTab, loadContext, projectId]);

  useEffect(() => {
    if (activeTab === 'diff') void loadDiff();
  }, [activeTab, loadDiff]);

  useEffect(() => {
    const b = resolveBridge(bridge);
    if (!b) return;
    const off = b.onEvent((ev) => {
      if (isPageHidden()) return;
      if (ev.type === 'context' && ev.projectId === projectId) {
        void loadContext(true);
      }
    });
    return off;
  }, [bridge, projectId, loadContext]);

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

  const project = boot?.projects.find((p) => p.id === projectId);
  const leadAgent = project?.leadAgent ?? 'claude';
  const mainLive = computeLiveStatus({
    projectId,
    project,
    inbox: boot?.inbox,
    signals: liveStore?.getSignals(projectId),
    baseObservedAt: bootFetchStartRef.current,
  });

  const renderFileLinks = (changesActive: boolean) => (
    <div className="siu-rp-filelinks">
      <span className="siu-rp-filelinks-label">文件</span>
      <div className="siu-rp-filelinks-row" role="group" aria-label="文件视图切换">
        <button
          type="button"
          className={cx('siu-rp-filelink', changesActive && 'is-active')}
          aria-pressed={changesActive}
          onClick={() => changeTab('diff')}
        >
          Changes
        </button>
        <button
          type="button"
          className="siu-rp-filelink"
          onClick={() => onOpenOutputs?.(detailTaskId ?? undefined)}
          disabled={!onOpenOutputs}
        >
          Preview
        </button>
        <button
          type="button"
          className="siu-rp-filelink"
          onClick={() => onOpenTerminal?.()}
          disabled={!onOpenTerminal}
        >
          Terminal
        </button>
      </div>
    </div>
  );

  const handleCreateTask = async (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    const title = taskTitle.trim();
    if (!title || creatingTask) return;
    const b = resolveBridge(bridge);
    if (!b) {
      setTaskError('未连接 SuperIU 后端');
      return;
    }
    setCreatingTask(true);
    setTaskError(null);
    try {
      const created = await b.createTask({ projectId, title, description: taskDesc.trim() || undefined });
      if (mountedRef.current) {
        setBoot((prev) => (prev ? { ...prev, tasks: [...prev.tasks, created] } : prev));
        setTaskTitle('');
        setTaskDesc('');
        setShowNewTask(false);
      }
    } catch (err) {
      if (mountedRef.current) setTaskError(err instanceof Error ? err.message : '创建需求失败');
    } finally {
      if (mountedRef.current) setCreatingTask(false);
    }
  };

  const openTaskDetail = async (taskId: string) => {
    const b = resolveBridge(bridge);
    if (!b) {
      setDetailTaskId(taskId);
      setDetailError('未连接 SuperIU 后端');
      return;
    }
    const seq = ++detailReqSeqRef.current;
    const pid = projectIdRef.current;
    setDetailTaskId(taskId);
    setDetailLoading(true);
    setDetailError(null);
    setDetail(null);
    try {
      const data = await b.getTaskDetail({ taskId });
      if (mountedRef.current && seq === detailReqSeqRef.current && projectIdRef.current === pid) {
        setDetail(data);
      }
    } catch (err) {
      if (mountedRef.current && seq === detailReqSeqRef.current && projectIdRef.current === pid) {
        setDetailError(err instanceof Error ? err.message : '加载任务详情失败');
      }
    } finally {
      if (mountedRef.current && seq === detailReqSeqRef.current && projectIdRef.current === pid) {
        setDetailLoading(false);
      }
    }
  };

  // Explicit "open in right panel" request from the board / chat: switch to
  // the tasks tab, load the detail, then hand control back so the one-way
  // trigger clears and cannot loop.
  useEffect(() => {
    if (!openDetailTaskId) {
      lastAutoOpenedRef.current = null;
      return;
    }
    if (lastAutoOpenedRef.current === openDetailTaskId) return;
    lastAutoOpenedRef.current = openDetailTaskId;
    changeTab('tasks');
    void openTaskDetail(openDetailTaskId);
    onDetailTaskOpened?.();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [openDetailTaskId]);

  const handleRemember = async (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    const text = rememberText.trim();
    if (!text || rememberBusy) return;
    const b = resolveBridge(bridge);
    if (!b) {
      setRememberError('未连接 SuperIU 后端');
      return;
    }
    setRememberBusy(true);
    setRememberError(null);
    try {
      const res = await b.remember({ projectId, text });
      if (!res.ok) throw new Error('保存记忆失败');
      if (mountedRef.current) setRememberText('');
      await loadContext(true);
    } catch (err) {
      if (mountedRef.current) setRememberError(err instanceof Error ? err.message : '保存记忆失败');
    } finally {
      if (mountedRef.current) setRememberBusy(false);
    }
  };

  const startEdit = (note: MemoryNote) => {
    setEditingId(note.id);
    setEditText(note.text);
    setEditError(null);
  };

  const cancelEdit = () => {
    setEditingId(null);
    setEditText('');
    setEditError(null);
  };

  const saveEdit = async (note: MemoryNote) => {
    const text = editText.trim();
    if (!text || editBusy) return;
    const b = resolveBridge(bridge);
    if (!b) {
      setEditError('未连接 SuperIU 后端');
      return;
    }
    setEditBusy(true);
    setEditError(null);
    try {
      const res = await b.editMemory({ projectId, id: note.id, text, rev: note.rev });
      if (res.error) {
        if (mountedRef.current) setEditError(res.error);
        await loadContext(true);
        return;
      }
      if (!res.ok) throw new Error('保存记忆失败');
      if (mountedRef.current) {
        setEditingId(null);
        setEditText('');
        setEditError(null);
      }
      await loadContext(true);
    } catch (err) {
      if (mountedRef.current) setEditError(err instanceof Error ? err.message : '保存记忆失败');
    } finally {
      if (mountedRef.current) setEditBusy(false);
    }
  };

  const togglePin = async (path: string, pinned: boolean) => {
    if (fileBusy) return;
    const b = resolveBridge(bridge);
    if (!b) {
      setFileError('未连接 SuperIU 后端');
      return;
    }
    setFileBusy(`pin:${path}`);
    setFileError(null);
    try {
      const res = await b.setPinnedFile({ projectId, path, pinned });
      if (!res.ok) throw new Error('更新置顶状态失败');
      await loadContext(true);
    } catch (err) {
      if (mountedRef.current) setFileError(err instanceof Error ? err.message : '更新置顶状态失败');
    } finally {
      if (mountedRef.current) setFileBusy(null);
    }
  };

  const removeFile = async (path: string) => {
    if (fileBusy) return;
    const b = resolveBridge(bridge);
    if (!b) {
      setFileError('未连接 SuperIU 后端');
      return;
    }
    setFileBusy(`remove:${path}`);
    setFileError(null);
    try {
      const res = await b.removeContextFile({ projectId, path });
      if (!res.ok) throw new Error('移除文件失败');
      await loadContext(true);
    } catch (err) {
      if (mountedRef.current) setFileError(err instanceof Error ? err.message : '移除文件失败');
    } finally {
      if (mountedRef.current) setFileBusy(null);
    }
  };

  const handleAddFile = async (e: FormEvent<HTMLFormElement>) => {
    e.preventDefault();
    const path = fileInput.trim();
    if (!path || fileBusy) return;
    const b = resolveBridge(bridge);
    if (!b) {
      setFileError('未连接 SuperIU 后端');
      return;
    }
    setFileBusy(`add:${path}`);
    setFileError(null);
    try {
      const res = await b.addContextFile({ projectId, path });
      if (!res.ok) throw new Error('添加文件失败，请检查路径');
      if (mountedRef.current) setFileInput('');
      await loadContext(true);
    } catch (err) {
      if (mountedRef.current) setFileError(err instanceof Error ? err.message : '添加文件失败');
    } finally {
      if (mountedRef.current) setFileBusy(null);
    }
  };

  const renderTasks = () => {
    if (detailTaskId) {
      const detailTask = detail?.task;
      return (
        <div className="siu-rp-detail">
          <button
            type="button"
            className="siu-back-btn"
            onClick={() => {
              setDetailTaskId(null);
              setDetail(null);
              setDetailError(null);
            }}
          >
            <span aria-hidden="true">←</span> 返回特性列表
          </button>
          {detailLoading && !detail ? (
            <div className="siu-rp-state">加载任务详情…</div>
          ) : detailError && !detail ? (
            <div className="siu-rp-state">
              <span>{detailError}</span>
              <button type="button" className="siu-btn siu-btn-sm" onClick={() => void openTaskDetail(detailTaskId)}>
                重试
              </button>
            </div>
          ) : detailTask ? (
            <>
              <div className="siu-rp-detail-head">
                <StatusDot status={taskStatusDot(detailTask.status)} />
                <h3>{detailTask.title}</h3>
              </div>
              <div className="siu-rp-detail-meta">
                <span className={cx('siu-status-badge', `task-${detailTask.status}`)}>
                  {taskStatusLabel(detailTask.status)}
                </span>
                <span>更新于 {formatRelative(detailTask.updatedAt)}</span>
                {typeof detailTask.stepTotal === 'number' && detailTask.stepTotal > 0 && (
                  <span>
                    进度 {detailTask.stepDone ?? 0}/{detailTask.stepTotal}
                  </span>
                )}
              </div>
              {detailTask.description ? (
                <p className="siu-rp-detail-desc">{detailTask.description}</p>
              ) : (
                <p className="siu-rp-detail-desc is-muted">暂无描述</p>
              )}
              {typeof detailTask.stepTotal === 'number' && detailTask.stepTotal > 0 && (
                <span
                  className="siu-progress-bar siu-progress-bar-lg"
                  title={`${detailTask.stepDone ?? 0}/${detailTask.stepTotal}`}
                >
                  <span style={{ width: `${progressPercent(detailTask.stepDone, detailTask.stepTotal)}%` }} />
                </span>
              )}
              <section className="siu-rp-detail-section">
                <h4>
                  关联线程 <span className="siu-rp-detail-count">{detail.threads.length}</span>
                </h4>
                {detail.threads.length === 0 ? (
                  <div className="siu-rp-state siu-rp-state-sm">暂未关联线程</div>
                ) : (
                  <div className="siu-thread-cards">
                    {detail.threads.map((t) => {
                      const live = computeLiveStatus({
                        projectId,
                        threadId: t.id,
                        thread: t,
                        project,
                        inbox: boot?.inbox,
                        signals: liveStore?.getSignals(projectId, t.id),
                        baseObservedAt: bootFetchStartRef.current,
                      });
                      return (
                      <button
                        key={t.id}
                        type="button"
                        className="siu-thread-card"
                        onClick={() => onOpenThread?.(t.id)}
                        disabled={!onOpenThread}
                        title={onOpenThread ? '打开线程' : undefined}
                      >
                        <AgentIcon agent={t.agent} size="sm" />
                        <span className="siu-thread-card-info">
                          <span className="siu-thread-card-title">{t.title}</span>
                          <span className="siu-thread-card-sub">
                            {liveStatusText(live)}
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
                      );
                    })}
                  </div>
                )}
              </section>
              {detail.diff.length > 0 && (
                <section className="siu-rp-detail-section">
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
            </>
          ) : null}
        </div>
      );
    }

    const tasks = (boot?.tasks ?? []).filter((t) => t.projectId === projectId);

    return (
      <div className="siu-rp-tasks">
        <div className="siu-rp-toolbar">
          <button
            type="button"
            className="siu-btn siu-btn-sm siu-btn-primary"
            onClick={() => {
              setShowNewTask((v) => !v);
              setTaskError(null);
            }}
          >
            <span aria-hidden="true">+</span> 新需求
          </button>
          <span className="siu-rp-toolbar-spacer" />
          <div className="siu-mini-toggle" role="group" aria-label="任务视图切换">
            <button
              type="button"
              className={cx('siu-mini-toggle-btn', taskLayout === 'list' && 'is-active')}
              aria-pressed={taskLayout === 'list'}
              title="列表视图"
              onClick={() => setTaskLayout('list')}
            >
              <ListIcon />
            </button>
            <button
              type="button"
              className={cx('siu-mini-toggle-btn', taskLayout === 'grid' && 'is-active')}
              aria-pressed={taskLayout === 'grid'}
              title="四列视图"
              onClick={() => setTaskLayout('grid')}
            >
              <ColumnsIcon />
            </button>
          </div>
        </div>

        {showNewTask && (
          <form className="siu-rp-form" onSubmit={handleCreateTask}>
            <input
              type="text"
              value={taskTitle}
              onChange={(e) => setTaskTitle(e.target.value)}
              placeholder="需求标题"
              aria-label="需求标题"
              autoFocus
            />
            <textarea
              value={taskDesc}
              onChange={(e) => setTaskDesc(e.target.value)}
              placeholder="描述（可选）"
              rows={2}
              aria-label="需求描述"
            />
            {taskError && <div className="siu-inline-error">{taskError}</div>}
            <div className="siu-rp-form-actions">
              <button
                type="button"
                className="siu-btn siu-btn-sm"
                onClick={() => {
                  setShowNewTask(false);
                  setTaskError(null);
                }}
              >
                取消新建
              </button>
              <button
                type="submit"
                className="siu-btn siu-btn-sm siu-btn-primary"
                disabled={!taskTitle.trim() || creatingTask}
              >
                {creatingTask ? '创建中…' : '创建需求'}
              </button>
            </div>
          </form>
        )}

        {!boot ? (
          <div className="siu-rp-state">{bootError ?? '加载任务中…'}</div>
        ) : tasks.length === 0 ? (
          <div className="siu-rp-state">
            <span>还没有需求</span>
            <button type="button" className="siu-btn siu-btn-sm" onClick={() => setShowNewTask(true)}>
              + 新需求
            </button>
          </div>
        ) : taskLayout === 'grid' ? (
          <div className="siu-rp-mini-board">
            {TASK_COLUMNS.map((col) => {
              const colTasks = tasks.filter((t) => t.status === col.status);
              return (
                <div className="siu-rp-mini-col" key={col.status}>
                  <div className="siu-rp-mini-col-head">
                    <span className="siu-mini-col-name">
                      <StatusDot status={col.dot} />
                      {col.label}
                    </span>
                    <span>{colTasks.length}</span>
                  </div>
                  {colTasks.map((task) => (
                    <button
                      key={task.id}
                      type="button"
                      className="siu-rp-mini-card"
                      onClick={() => void openTaskDetail(task.id)}
                      title={task.title}
                    >
                      <span className="siu-rp-mini-card-title">{task.title}</span>
                      <AgentIconStack agents={agentsForTask(task)} size="xs" />
                    </button>
                  ))}
                  {colTasks.length === 0 && <div className="siu-rp-mini-empty">—</div>}
                </div>
              );
            })}
          </div>
        ) : (
          <div className="siu-rp-feature-tree">
            {tasks.map((task) => {
              const threads = task.threadIds
                .map((id) => threadById.get(id))
                .filter((t): t is WorkerThread => Boolean(t));
              const isCurrentTask = Boolean(threadId && task.threadIds.includes(threadId));
              return (
                <div className="siu-feature" key={task.id}>
                  <button
                    type="button"
                    className={cx('siu-feature-head', isCurrentTask && 'is-current')}
                    onClick={() => void openTaskDetail(task.id)}
                    title={task.title}
                  >
                    <StatusDot status={taskStatusDot(task.status)} />
                    <span className="siu-feature-title">{task.title}</span>
                    <span className="siu-feature-status">{taskStatusLabel(task.status)}</span>
                  </button>
                  <div className="siu-feature-agents">
                    <button
                      type="button"
                      className="siu-feature-agent"
                      onClick={() => onOpenProjectThread?.(projectId, undefined)}
                      disabled={!onOpenProjectThread}
                      title={`打开 ${project?.name ?? ''} 主对话 · ${liveStatusText(mainLive)}`}
                    >
                      <span className="siu-tree-glyph" aria-hidden="true">
                        {threads.length > 0 ? '├' : '└'}
                      </span>
                      <LiveDot status={mainLive} decorative />
                      <AgentIcon agent={leadAgent} size="xs" />
                      <span className="siu-feature-agent-name">Chief</span>
                      <span
                        className="siu-feature-agent-sub siu-feature-agent-tag siu-live-status-text"
                        data-tone={mainLive.tone}
                      >
                        {mainLive.kind === 'idle'
                          ? agentLabel(leadAgent)
                          : liveStatusText(mainLive)}
                      </span>
                    </button>
                    {threads.map((t, i) => {
                      const live = computeLiveStatus({
                        projectId,
                        threadId: t.id,
                        thread: t,
                        project,
                        inbox: boot?.inbox,
                        signals: liveStore?.getSignals(projectId, t.id),
                        baseObservedAt: bootFetchStartRef.current,
                      });
                      const fallback = t.title === task.title ? undefined : t.title;
                      const liveText = live.detail
                        ? liveStatusText(live)
                        : fallback
                          ? `${live.label} · ${fallback}`
                          : live.label;
                      return (
                        <button
                          key={t.id}
                          type="button"
                          className={cx('siu-feature-agent', threadId === t.id && 'is-active')}
                          onClick={() => onOpenThread?.(t.id)}
                          disabled={!onOpenThread}
                          title={`${t.title} · ${liveStatusText(live)}`}
                        >
                          <span className="siu-tree-glyph" aria-hidden="true">
                            {i === threads.length - 1 ? '└' : '├'}
                          </span>
                          <LiveDot status={live} decorative />
                          <AgentIcon agent={t.agent} size="xs" />
                          <span className="siu-feature-agent-name">{agentLongLabel(t.agent)}</span>
                          <span
                            className="siu-feature-agent-sub siu-live-status-text"
                            data-tone={live.tone}
                          >
                            {liveText}
                          </span>
                        </button>
                      );
                    })}
                  </div>
                </div>
              );
            })}
          </div>
        )}
        {renderFileLinks(false)}
      </div>
    );
  };

  const renderContext = () => {
    if (ctxLoading && !context) {
      return <div className="siu-rp-state">加载 Context 中…</div>;
    }
    if (ctxError && !context) {
      return (
        <div className="siu-rp-state" role="alert">
          <span>{ctxError}</span>
          <button type="button" className="siu-btn siu-btn-sm" onClick={() => void retryContextManual()}>
            重试
          </button>
        </div>
      );
    }
    const notes = context?.notes ?? [];
    const files = context?.files ?? [];
    const pinned = files.filter((f) => f.pinned);
    const unpinned = files.filter((f) => !f.pinned);

    return (
      <div className="siu-rp-context">
        {ctxError ? (
          <div className="siu-rp-state siu-rp-context-error" role="alert">
            <span>{ctxError}</span>
            <button type="button" className="siu-btn siu-btn-sm" onClick={() => void retryContextManual()}>
              重试
            </button>
          </div>
        ) : null}
        <section className="siu-ctx-section">
          <button
            type="button"
            className="siu-ctx-collapse-head"
            onClick={() => setInstructionsOpen((v) => !v)}
            aria-expanded={instructionsOpen}
          >
            <ChevronIcon open={instructionsOpen} />
            <span className="siu-ctx-title">项目指令</span>
            <span className="siu-ctx-hint">新线程自动带入</span>
          </button>
          {instructionsOpen && (
            <div className="siu-instructions-box">
              {context?.instructions ? (
                <pre className="siu-instructions-text">{context.instructions}</pre>
              ) : (
                <span className="siu-muted">暂无项目指令</span>
              )}
            </div>
          )}
        </section>

        <section className="siu-ctx-section">
          <div className="siu-ctx-section-head">
            <span className="siu-ctx-title">
              <PinIcon /> 置顶文件
            </span>
            <span className="siu-ctx-count">{pinned.length}</span>
            <span className="siu-ctx-hint">线程优先读取</span>
          </div>
          <div className="siu-file-list">
            {pinned.map((file) => (
              <div className="siu-file-card" key={file.path}>
                <div className="siu-file-main">
                  <span className="siu-file-icon">
                    <FileIcon />
                  </span>
                  <div className="siu-file-info">
                    <button
                      type="button"
                      className="siu-file-name siu-file-open"
                      title={`打开 ${file.path}`}
                      onClick={() => onOpenFile?.(file.path)}
                    >
                      {basename(file.path)}
                    </button>
                    {file.path !== basename(file.path) && (
                      <div className="siu-file-path" title={file.path}>
                        {file.path}
                      </div>
                    )}
                    <div className="siu-file-source">
                      {file.addedBy ? `来源：${file.addedBy}` : '来源：项目文件'}
                      {file.size ? ` · ${fileSize(file.size)}` : ''}
                    </div>
                    {file.preview && <div className="siu-file-preview">{file.preview}</div>}
                  </div>
                  <div className="siu-file-actions">
                    <button
                      type="button"
                      className="siu-icon-btn siu-icon-btn-sm"
                      title="取消置顶"
                      aria-label={`取消置顶 ${file.path}`}
                      disabled={Boolean(fileBusy)}
                      onClick={() => void togglePin(file.path, false)}
                    >
                      <PinIcon off />
                    </button>
                    <button
                      type="button"
                      className="siu-icon-btn siu-icon-btn-sm"
                      title="移除文件引用"
                      aria-label={`移除 ${file.path}`}
                      disabled={Boolean(fileBusy)}
                      onClick={() => void removeFile(file.path)}
                    >
                      <XIcon />
                    </button>
                  </div>
                </div>
              </div>
            ))}
            {pinned.length === 0 && <div className="siu-ctx-empty">暂无置顶文件</div>}
          </div>

          <form className="siu-add-file" onSubmit={handleAddFile}>
            <input
              type="text"
              value={fileInput}
              onChange={(e) => setFileInput(e.target.value)}
              placeholder="添加文件路径，如 internal/server/server.go"
              aria-label="添加文件路径"
              spellCheck={false}
              disabled={Boolean(fileBusy)}
            />
            <button
              type="submit"
              className="siu-btn siu-btn-sm"
              disabled={!fileInput.trim() || Boolean(fileBusy)}
            >
              {fileBusy?.startsWith('add:') ? '添加中…' : '添加文件'}
            </button>
          </form>
          {fileError && <div className="siu-inline-error">{fileError}</div>}

          {unpinned.length > 0 && (
            <>
              <div className="siu-ctx-subhead">
                <span>项目文件</span>
                <span className="siu-ctx-count">{unpinned.length}</span>
              </div>
              <div className="siu-file-rows">
                {unpinned.map((file) => (
                  <div className="siu-file-row" key={file.path}>
                    <span className="siu-file-icon">
                      <FileIcon />
                    </span>
                    <button
                      type="button"
                      className="siu-file-row-info siu-file-open"
                      title={`打开 ${file.path}`}
                      onClick={() => onOpenFile?.(file.path)}
                    >
                      <span className="siu-file-row-name">{basename(file.path)}</span>
                      {dirname(file.path) && (
                        <span className="siu-file-row-path">{dirname(file.path)}/</span>
                      )}
                    </button>
                    <div className="siu-file-actions">
                      <button
                        type="button"
                        className="siu-icon-btn siu-icon-btn-sm"
                        title="置顶文件"
                        aria-label={`置顶 ${file.path}`}
                        disabled={Boolean(fileBusy)}
                        onClick={() => void togglePin(file.path, true)}
                      >
                        <PinIcon />
                      </button>
                      <button
                        type="button"
                        className="siu-icon-btn siu-icon-btn-sm"
                        title="移除文件引用"
                        aria-label={`移除 ${file.path}`}
                        disabled={Boolean(fileBusy)}
                        onClick={() => void removeFile(file.path)}
                      >
                        <XIcon />
                      </button>
                    </div>
                  </div>
                ))}
              </div>
            </>
          )}
          <p className="siu-ctx-footnote">仅保存相对路径引用，移除不会删除磁盘文件。</p>
        </section>

        <section className="siu-ctx-section">
          <div className="siu-ctx-section-head">
            <span className="siu-ctx-title">
              <BrainIcon /> 项目记忆
            </span>
            <span className="siu-ctx-count">{notes.length}</span>
            <span className="siu-ctx-hint">线程间共享，agent 可读写</span>
          </div>

          <form className="siu-remember-form" onSubmit={handleRemember}>
            <textarea
              value={rememberText}
              onChange={(e) => setRememberText(e.target.value)}
              placeholder="记下一条项目级约定，如：发布前必须跑全量单测"
              rows={2}
              aria-label="新增项目记忆"
              disabled={rememberBusy}
            />
            <div className="siu-remember-actions">
              {rememberError ? <span className="siu-inline-error">{rememberError}</span> : <span />}
              <button
                type="submit"
                className="siu-btn siu-btn-sm siu-btn-primary"
                disabled={!rememberText.trim() || rememberBusy}
              >
                {rememberBusy ? '保存中…' : '保存记忆'}
              </button>
            </div>
          </form>

          <div className="siu-memory-list">
            {notes.map((note) => {
              const src = memorySource(note.source);
              const isEditing = editingId === note.id;
              return (
                <div className={cx('siu-memory-card', isEditing && 'is-editing')} key={note.id}>
                  {isEditing ? (
                    <div className="siu-memory-edit">
                      <textarea
                        value={editText}
                        onChange={(e) => setEditText(e.target.value)}
                        rows={3}
                        aria-label="编辑记忆内容"
                        autoFocus
                        disabled={editBusy}
                      />
                      {editError && <div className="siu-inline-error">{editError}</div>}
                      <div className="siu-memory-edit-actions">
                        <button type="button" className="siu-btn siu-btn-sm" onClick={cancelEdit} disabled={editBusy}>
                          取消编辑
                        </button>
                        <button
                          type="button"
                          className="siu-btn siu-btn-sm siu-btn-primary"
                          onClick={() => void saveEdit(note)}
                          disabled={!editText.trim() || editBusy}
                        >
                          {editBusy ? '保存中…' : '保存'}
                        </button>
                      </div>
                    </div>
                  ) : (
                    <>
                      <div className="siu-memory-text">{note.text}</div>
                      <div className="siu-memory-meta">
                        <span className={cx('siu-source-badge', `tone-${src.tone}`)} title={note.source}>
                          {src.label}
                        </span>
                        <span className="siu-rev-badge">rev {note.rev}</span>
                        {note.updatedAt && <span className="siu-memory-time">{formatRelative(note.updatedAt)}</span>}
                        <button
                          type="button"
                          className="siu-icon-btn siu-icon-btn-sm siu-memory-edit-btn"
                          title="编辑记忆"
                          aria-label={`编辑记忆 rev ${note.rev}`}
                          onClick={() => startEdit(note)}
                        >
                          <EditIcon />
                        </button>
                      </div>
                    </>
                  )}
                </div>
              );
            })}
            {notes.length === 0 && <div className="siu-ctx-empty">暂无项目记忆</div>}
          </div>
        </section>
      </div>
    );
  };

  const renderDiff = () => {
    return (
      <div className="siu-rp-diff">
        {renderFileLinks(true)}
        <ReviewDiffPanel
          key={projectId}
          diff={diff}
          error={diffError}
          onReload={() => void loadDiff()}
          allFiles={context?.files ?? null}
          allFilesLoading={ctxLoading}
          allFilesError={ctxError}
          onRequestAllFiles={() => void loadContext(context !== null)}
          onOpenFile={onOpenFile}
        />
      </div>
    );
  };

  return (
    <aside className="siu-rp" aria-label="右侧面板">
      <header className="siu-rp-head">
        <div className="siu-rp-seg" role="tablist" aria-label="右侧面板切换">
          {TABS.map((t) => {
            const active = t.id === 'tasks' ? activeTab === 'tasks' || activeTab === 'diff' : activeTab === t.id;
            return (
              <button
                key={t.id}
                type="button"
                role="tab"
                aria-selected={active}
                className={cx('siu-rp-tab', active && 'is-active')}
                onClick={() => changeTab(t.id === 'tasks' && activeTab === 'diff' ? 'tasks' : t.id)}
              >
                {t.label}
              </button>
            );
          })}
        </div>
        <div className="siu-rp-head-actions">
          <button
            type="button"
            className="siu-icon-btn siu-icon-btn-sm"
            title="全屏审查 Diff"
            aria-label="全屏审查 Diff"
            onClick={() => onOpenOutputs?.(detailTaskId ?? undefined)}
          >
            <svg viewBox="0 0 16 16" width="14" height="14" aria-hidden="true">
              <path
                d="M6 2.5H2.5V6M10 2.5h3.5V6M6 13.5H2.5V10M10 13.5h3.5V10M2.5 2.5l4 4M13.5 2.5l-4 4M2.5 13.5l4-4M13.5 13.5l-4-4"
                fill="none"
                stroke="currentColor"
                strokeWidth="1.3"
                strokeLinecap="round"
                strokeLinejoin="round"
              />
            </svg>
          </button>
          {onClose && (
            <button
              type="button"
              className="siu-icon-btn siu-icon-btn-sm"
              title="收起右侧面板"
              aria-label="收起右侧面板"
              onClick={onClose}
            >
              <svg viewBox="0 0 16 16" width="14" height="14" aria-hidden="true">
                <path
                  d="M6 3.5L10.5 8 6 12.5"
                  fill="none"
                  stroke="currentColor"
                  strokeWidth="1.5"
                  strokeLinecap="round"
                  strokeLinejoin="round"
                />
              </svg>
            </button>
          )}
        </div>
      </header>
      <div className="siu-rp-body">
        {activeTab === 'tasks' && renderTasks()}
        {activeTab === 'context' && renderContext()}
        {activeTab === 'diff' && renderDiff()}
        {activeTab === 'mergetrain' && (
          <MergeTrainView projectId={projectId} bridge={bridge} onOpenThread={onOpenProjectThread} />
        )}
      </div>
    </aside>
  );
}

export default RightPanel;
