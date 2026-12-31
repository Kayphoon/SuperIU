import { useCallback, useEffect, useRef, useState } from 'react';
import type { ApiBridge } from '../../api/types';
import { isPageHidden, subscribePageLifecycle } from '../../lib/visibility';
import './MergeTrainView.css';

export type MergeTrainStage = 'testing' | 'merging' | 'pushing';
export type MergeTrainQueueStatus = 'ready' | 'testing' | 'conflict' | 'queued';
export type MergeTrainActionName = 'trigger' | 'pause' | 'resume';

export interface MergeTrainRunning {
  id: string;
  branchNames: string[];
  stage: MergeTrainStage | string;
  startedAt: string;
  detail?: string;
}

export interface MergeTrainQueueItem {
  branch: string;
  headSha: string;
  subject: string;
  author?: string;
  aheadCount?: number;
  status: MergeTrainQueueStatus | string;
  source?: 'worker' | 'branch' | string;
}

export interface MergeTrainHistoryItem {
  sha: string;
  subject: string;
  branch?: string;
  mergedAt: string;
  status: string;
}

export interface MergeTrainStats {
  queuedCount: number;
  runningCount: number;
  mergedCount: number;
}

export interface MergeTrainStatus {
  ok: boolean;
  running: MergeTrainRunning | null;
  queue: MergeTrainQueueItem[];
  history: MergeTrainHistoryItem[];
  stats: MergeTrainStats;
  paused?: boolean;
  error?: string;
}

export interface MergeTrainActionParams {
  action: MergeTrainActionName;
  branchNames?: string[];
  projectId?: string;
}

export interface MergeTrainActionResponse {
  ok: boolean;
  action?: string;
  branchNames?: string[];
  started?: boolean;
  pid?: number;
  detail?: string;
  error?: string;
  status?: MergeTrainStatus;
}

export interface MergeTrainViewProps {
  projectId?: string;
  bridge?: ApiBridge;
  compact?: boolean;
  onOpenThread?: (projectId: string, threadId?: string) => void;
  onClose?: () => void;
}

interface MergeTrainCapableBridge extends ApiBridge {
  getMergeTrain?: (params?: { projectId?: string }) => Promise<MergeTrainStatus>;
  getMergeTrainStatus?: (params?: { projectId?: string }) => Promise<MergeTrainStatus>;
  mergeTrainAction?: (params: MergeTrainActionParams) => Promise<MergeTrainActionResponse>;
  runMergeTrainAction?: (params: MergeTrainActionParams) => Promise<MergeTrainActionResponse>;
}

interface Notice {
  kind: 'ok' | 'error' | 'info';
  text: string;
}

const STAGE_ORDER: MergeTrainStage[] = ['merging', 'testing', 'pushing'];

const STAGE_META: Record<MergeTrainStage, { label: string; hint: string }> = {
  merging: { label: '解冲突', hint: 'rebase & merge' },
  testing: { label: '全量测试', hint: 'go test / tsc' },
  pushing: { label: '推送 master', hint: 'push origin master' },
};

const STATUS_META: Record<MergeTrainQueueStatus, { label: string }> = {
  ready: { label: '就绪' },
  testing: { label: '测试中' },
  conflict: { label: '冲突' },
  queued: { label: '排队' },
};

function normalizeStage(stage: unknown): MergeTrainStage {
  if (stage === 'merging' || stage === 'testing' || stage === 'pushing') return stage;
  return 'testing';
}

function normalizeQueueStatus(status: unknown): MergeTrainQueueStatus {
  if (status === 'ready' || status === 'testing' || status === 'conflict' || status === 'queued') {
    return status;
  }
  return 'ready';
}

function resolveApiBase(): string {
  if (typeof window === 'undefined') return '';
  const w = window as Window & { __SUPERIU_API_BASE__?: string };
  if (w.__SUPERIU_API_BASE__) return w.__SUPERIU_API_BASE__;
  try {
    const params = new URLSearchParams(window.location.search);
    return params.get('api') || params.get('superiuApi') || '';
  } catch {
    return '';
  }
}

async function postJson<T>(path: string, body: unknown): Promise<T> {
  const res = await fetch(`${resolveApiBase()}${path}`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body ?? {}),
  });
  const text = await res.text();
  let data: unknown = null;
  if (text) {
    try {
      data = JSON.parse(text);
    } catch {
      data = null;
    }
  }
  if (!res.ok) {
    const msg =
      data && typeof data === 'object' && 'error' in data
        ? String((data as { error?: unknown }).error ?? '')
        : '';
    throw new Error(msg || `HTTP ${res.status}`);
  }
  return data as T;
}

async function requestMergeTrainStatus(
  bridge: ApiBridge | undefined,
  projectId?: string,
): Promise<MergeTrainStatus> {
  const b = bridge as MergeTrainCapableBridge | undefined;
  const params = projectId ? { projectId } : {};
  if (b && typeof b.getMergeTrain === 'function') return b.getMergeTrain(params);
  if (b && typeof b.getMergeTrainStatus === 'function') return b.getMergeTrainStatus(params);
  return postJson<MergeTrainStatus>('/api/mergeTrainStatus', params);
}

async function requestMergeTrainAction(
  bridge: ApiBridge | undefined,
  params: MergeTrainActionParams,
): Promise<MergeTrainActionResponse> {
  const b = bridge as MergeTrainCapableBridge | undefined;
  if (b && typeof b.mergeTrainAction === 'function') return b.mergeTrainAction(params);
  if (b && typeof b.runMergeTrainAction === 'function') return b.runMergeTrainAction(params);
  return postJson<MergeTrainActionResponse>('/api/mergeTrainAction', params);
}

function normalizeStatus(raw: Partial<MergeTrainStatus> | null | undefined): MergeTrainStatus {
  const queue: MergeTrainQueueItem[] = raw && Array.isArray(raw.queue) ? raw.queue : [];
  const history: MergeTrainHistoryItem[] = raw && Array.isArray(raw.history) ? raw.history : [];
  const running: MergeTrainRunning | null =
    raw && raw.running && Array.isArray(raw.running.branchNames) ? raw.running : null;
  const rawStats = raw?.stats;
  return {
    ok: raw?.ok !== false,
    running,
    queue,
    history,
    stats: {
      queuedCount:
        typeof rawStats?.queuedCount === 'number' ? rawStats.queuedCount : queue.length,
      runningCount:
        typeof rawStats?.runningCount === 'number'
          ? rawStats.runningCount
          : running
            ? 1
            : 0,
      mergedCount:
        typeof rawStats?.mergedCount === 'number' ? rawStats.mergedCount : history.length,
    },
    paused: Boolean(raw?.paused),
    error: typeof raw?.error === 'string' ? raw.error : undefined,
  };
}

function demoAgo(now: number, ms: number): string {
  return new Date(now - ms).toISOString();
}

// Local fallback used only when the API is unavailable (404 / offline preview),
// so the panel still renders a useful demo instead of crashing.
function buildDemoStatus(): MergeTrainStatus {
  const now = Date.now();
  const queue: MergeTrainQueueItem[] = [
    {
      branch: 'feat/webui-shell',
      headSha: 'a1b2c3d',
      subject: 'feat(webui): 三栏壳层与项目分组侧边栏',
      author: 'xkf',
      aheadCount: 4,
      status: 'ready',
      source: 'branch',
    },
    {
      branch: 'fix/sse-reconnect',
      headSha: '7d9e2f1',
      subject: 'fix(webui): SSE 断线后指数退避重连',
      author: 'dev',
      aheadCount: 2,
      status: 'queued',
      source: 'worker',
    },
    {
      branch: 'train/tabs-filetree',
      headSha: '3c4f5a6',
      subject: 'merge: origin/master (train merges for tabs/filetree/notify)',
      author: 'train',
      aheadCount: 6,
      status: 'conflict',
      source: 'branch',
    },
  ];
  const history: MergeTrainHistoryItem[] = [
    {
      sha: '9f2c1ab',
      subject: 'merge: origin/master (train merges for chat/search)',
      branch: 'train/chat-search',
      mergedAt: demoAgo(now, 18 * 60_000),
      status: 'merged',
    },
    {
      sha: '4b8d0e2',
      subject: 'merge: origin/master (train merges for outputs/fileviewer)',
      branch: 'train/outputs-fileviewer',
      mergedAt: demoAgo(now, 70 * 60_000),
      status: 'merged',
    },
    {
      sha: 'c7a91f4',
      subject: 'merge: origin/master (train merges for notify/settings)',
      branch: 'train/notify-settings',
      mergedAt: demoAgo(now, 3 * 3_600_000),
      status: 'merged',
    },
    {
      sha: 'e3f5b67',
      subject: 'merge: origin/master (train merges for command/shell)',
      branch: 'train/command-shell',
      mergedAt: demoAgo(now, 22 * 3_600_000),
      status: 'merged',
    },
    {
      sha: '1a6c9d3',
      subject: 'merge: origin/master (train merges for rpc-bridge/terminal)',
      branch: 'train/rpc-terminal',
      mergedAt: demoAgo(now, 46 * 3_600_000),
      status: 'merged',
    },
  ];
  return {
    ok: true,
    running: {
      id: 'train-20250308-01',
      branchNames: ['feat/mock-data', 'fix/inbox-badge'],
      stage: 'testing',
      startedAt: demoAgo(now, 42_000),
      detail: '正在跑 go test ./...（2/4 包通过）',
    },
    queue,
    history,
    stats: { queuedCount: queue.length, runningCount: 1, mergedCount: history.length },
    paused: false,
  };
}

function shortSha(sha: string): string {
  const s = (sha || '').trim();
  if (!s) return '—';
  return s.length > 7 ? s.slice(0, 7) : s;
}

function formatRelative(iso?: string): string {
  if (!iso) return '—';
  const t = Date.parse(iso);
  if (!Number.isFinite(t)) return iso;
  const diff = Date.now() - t;
  if (diff < 45_000) return '刚刚';
  if (diff < 3_600_000) return `${Math.max(1, Math.floor(diff / 60_000))} 分钟前`;
  if (diff < 86_400_000) return `${Math.floor(diff / 3_600_000)} 小时前`;
  if (diff < 7 * 86_400_000) return `${Math.floor(diff / 86_400_000)} 天前`;
  return new Date(t).toLocaleDateString('zh-CN', { month: '2-digit', day: '2-digit' });
}

function formatElapsed(iso?: string): string {
  if (!iso) return '';
  const t = Date.parse(iso);
  if (!Number.isFinite(t)) return '';
  const sec = Math.max(0, Math.floor((Date.now() - t) / 1000));
  const m = Math.floor(sec / 60);
  const s = sec % 60;
  return `${String(m).padStart(2, '0')}:${String(s).padStart(2, '0')}`;
}

export function MergeTrainView({
  projectId,
  bridge,
  compact = false,
  onOpenThread,
  onClose,
}: MergeTrainViewProps) {
  const [status, setStatus] = useState<MergeTrainStatus | null>(null);
  const [loading, setLoading] = useState(true);
  const [usingFallback, setUsingFallback] = useState(false);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [selected, setSelected] = useState<Set<string>>(() => new Set());
  const [busyAction, setBusyAction] = useState<MergeTrainActionName | null>(null);
  const [notice, setNotice] = useState<Notice | null>(null);
  const [copiedSha, setCopiedSha] = useState<string | null>(null);

  const mountedRef = useRef(true);
  const hasStatusRef = useRef(false);
  const requestSeqRef = useRef(0);
  const copyTimerRef = useRef<number | null>(null);

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
      if (copyTimerRef.current !== null) {
        window.clearTimeout(copyTimerRef.current);
        copyTimerRef.current = null;
      }
    };
  }, []);

  const hasProject = Boolean(projectId && projectId.trim());

  const refresh = useCallback(async () => {
    if (!projectId || !projectId.trim()) return;
    if (isPageHidden()) return;
    const seq = ++requestSeqRef.current;
    try {
      const raw = await requestMergeTrainStatus(bridge, projectId);
      if (!mountedRef.current || seq !== requestSeqRef.current || isPageHidden()) return;
      const next = normalizeStatus(raw);
      hasStatusRef.current = true;
      setStatus(next);
      setUsingFallback(false);
      setLoadError(null);
    } catch (err) {
      if (!mountedRef.current || seq !== requestSeqRef.current || isPageHidden()) return;
      const msg = err instanceof Error ? err.message : String(err);
      setLoadError(msg);
      if (!hasStatusRef.current) {
        hasStatusRef.current = true;
        setUsingFallback(true);
        setStatus(buildDemoStatus());
      }
    } finally {
      if (mountedRef.current && seq === requestSeqRef.current && !isPageHidden()) setLoading(false);
    }
  }, [bridge, projectId]);

  useEffect(() => {
    // Invalidate in-flight responses and reset view state when the target
    // project or bridge changes.
    requestSeqRef.current += 1;
    hasStatusRef.current = false;
    setStatus(null);
    setSelected(new Set());
    setUsingFallback(false);
    setLoadError(null);
    setNotice(null);

    if (!projectId || !projectId.trim()) {
      setLoading(false);
      return;
    }

    setLoading(true);
    void refresh();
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
        if (!isPageHidden()) void refresh();
      }, 5000);
    };
    const unsubLifecycle = subscribePageLifecycle((ev) => {
      if (ev.type === 'visibility') {
        if (ev.hidden) {
          requestSeqRef.current += 1;
          stopTimer();
        } else {
          startTimer();
          void refresh();
        }
      } else if (ev.type === 'online' && !ev.hidden) {
        void refresh();
      }
    });
    startTimer();
    return () => {
      stopTimer();
      unsubLifecycle();
    };
  }, [refresh]);

  useEffect(() => {
    if (!status) return;
    const valid = new Set(status.queue.map((item) => item.branch));
    setSelected((prev) => {
      let changed = false;
      const next = new Set<string>();
      prev.forEach((name) => {
        if (valid.has(name)) next.add(name);
        else changed = true;
      });
      return changed ? next : prev;
    });
  }, [status]);

  const runAction = useCallback(
    async (action: MergeTrainActionName, branchNames?: string[]) => {
      setBusyAction(action);
      setNotice(null);
      try {
        const payload: MergeTrainActionParams = { action };
        if (projectId) payload.projectId = projectId;
        if (branchNames && branchNames.length > 0) payload.branchNames = branchNames;
        const res = await requestMergeTrainAction(bridge, payload);
        if (!mountedRef.current) return;
        if (res && res.status) {
          const next = normalizeStatus(res.status);
          hasStatusRef.current = true;
          setStatus(next);
          setUsingFallback(false);
          setLoadError(null);
        } else {
          await refresh();
        }
        if (res?.ok) {
          const fallbackText =
            action === 'trigger'
              ? '已触发合并班车'
              : action === 'pause'
                ? '已暂停合并班车'
                : '已恢复合并班车';
          setNotice({ kind: 'ok', text: res.detail || fallbackText });
          if (action === 'trigger' && branchNames && branchNames.length > 0) {
            setSelected(new Set());
          }
        } else {
          setNotice({ kind: 'error', text: res?.error || res?.detail || '操作失败' });
        }
      } catch (err) {
        if (!mountedRef.current) return;
        setNotice({ kind: 'error', text: err instanceof Error ? err.message : String(err) });
      } finally {
        if (mountedRef.current) setBusyAction(null);
      }
    },
    [bridge, projectId, refresh],
  );

  const handleCopy = useCallback(async (sha: string) => {
    const text = (sha || '').trim();
    if (!text) return;
    let copied = false;
    try {
      if (navigator.clipboard && typeof navigator.clipboard.writeText === 'function') {
        await navigator.clipboard.writeText(text);
        copied = true;
      }
    } catch {
      copied = false;
    }
    if (!copied) {
      try {
        const ta = document.createElement('textarea');
        ta.value = text;
        ta.setAttribute('readonly', '');
        ta.style.position = 'fixed';
        ta.style.top = '-1000px';
        ta.style.opacity = '0';
        document.body.appendChild(ta);
        ta.select();
        copied = document.execCommand('copy');
        document.body.removeChild(ta);
      } catch {
        copied = false;
      }
    }
    if (!mountedRef.current) return;
    if (copied) {
      setCopiedSha(text);
      if (copyTimerRef.current !== null) window.clearTimeout(copyTimerRef.current);
      copyTimerRef.current = window.setTimeout(() => {
        if (mountedRef.current) setCopiedSha(null);
      }, 1400);
    } else {
      setNotice({ kind: 'error', text: `复制失败，请手动复制 ${text}` });
    }
  }, []);

  const queue = status?.queue ?? [];
  const history = status?.history ?? [];
  const running = status?.running ?? null;
  const paused = Boolean(status?.paused);
  const stats = status?.stats ?? {
    queuedCount: queue.length,
    runningCount: running ? 1 : 0,
    mergedCount: history.length,
  };
  const allSelected = queue.length > 0 && queue.every((item) => selected.has(item.branch));
  const selectedBranches = queue.filter((item) => selected.has(item.branch)).map((item) => item.branch);
  const currentStage = running ? normalizeStage(running.stage) : null;
  const currentStageIndex = currentStage ? STAGE_ORDER.indexOf(currentStage) : -1;

  const toggleSelect = (branch: string) => {
    setSelected((prev) => {
      const next = new Set(prev);
      if (next.has(branch)) next.delete(branch);
      else next.add(branch);
      return next;
    });
  };

  const toggleAll = () => {
    setSelected(allSelected ? new Set() : new Set(queue.map((item) => item.branch)));
  };

  const pillLabel = running
    ? paused
      ? `已暂停 · ${STAGE_META[normalizeStage(running.stage)].label}`
      : `运行中 · ${STAGE_META[normalizeStage(running.stage)].label}`
    : '空闲';

  return (
    <section
      className={`siu-mt${compact ? ' siu-mt--compact' : ''}`}
      data-testid="merge-train-view"
      data-running={running ? 'true' : 'false'}
      data-paused={paused ? 'true' : 'false'}
      aria-label="合并班车 Merge Train"
    >
      <header className="siu-mt-header">
        <div className="siu-mt-heading">
          <div className="siu-mt-kicker">ADE · MERGE TRAIN</div>
          <div className="siu-mt-title-row">
            <h2 className="siu-mt-title">
              合并班车 <span className="siu-mt-title-en">Merge Train</span>
            </h2>
            <span
              className={`siu-mt-pill ${running ? (paused ? 'is-paused' : 'is-running') : 'is-idle'}`}
              data-testid="mt-status-pill"
            >
              <span className="siu-mt-pill-dot" aria-hidden="true" />
              {pillLabel}
            </span>
          </div>
        </div>
        <div className="siu-mt-header-actions">
          <button
            type="button"
            className="siu-mt-btn siu-mt-btn-primary"
            onClick={() => void runAction('trigger')}
            disabled={!hasProject || busyAction !== null || loading}
            title="立即发车：触发合并班车处理队列中的分支"
            data-testid="mt-trigger-btn"
          >
            {busyAction === 'trigger' ? '发车中…' : '立即发车'}
          </button>
          <button
            type="button"
            className="siu-mt-btn"
            onClick={() => void runAction(paused ? 'resume' : 'pause')}
            disabled={!running || busyAction !== null}
            title={
              !running
                ? '当前没有正在运行的班次，无法暂停'
                : paused
                  ? '恢复当前班次'
                  : '暂停当前班次'
            }
            data-testid="mt-pause-btn"
          >
            {paused ? '恢复' : '暂停'}
          </button>
          {onClose && (
            <button
              type="button"
              className="siu-mt-icon-btn"
              onClick={onClose}
              aria-label="关闭合并班车面板"
              title="关闭"
            >
              ×
            </button>
          )}
        </div>
      </header>

      {!compact && (
        <div className="siu-mt-stats" data-testid="mt-stats">
          <div className="siu-mt-stat">
            <span className="siu-mt-stat-label">待合并队列</span>
            <span className="siu-mt-stat-value" data-testid="mt-stat-queued">
              {stats.queuedCount}
            </span>
          </div>
          <div className="siu-mt-stat">
            <span className="siu-mt-stat-label">运行中班次</span>
            <span className="siu-mt-stat-value" data-testid="mt-stat-running">
              {stats.runningCount}
            </span>
          </div>
          <div className="siu-mt-stat">
            <span className="siu-mt-stat-label">最近已发车</span>
            <span className="siu-mt-stat-value" data-testid="mt-stat-merged">
              {stats.mergedCount}
            </span>
          </div>
        </div>
      )}

      {notice && (
        <div
          className={`siu-mt-notice is-${notice.kind}`}
          role="status"
          data-testid="mt-notice"
        >
          {notice.text}
        </div>
      )}
      {usingFallback && (
        <div className="siu-mt-fallback-note" data-testid="mt-fallback-note">
          接口不可用，当前显示演示数据
          {loadError ? `（${loadError}）` : ''}
        </div>
      )}

      <div className="siu-mt-body">
        {!hasProject ? (
          <section className="siu-mt-card siu-mt-empty-card" data-testid="mt-no-project">
            <div className="siu-mt-empty siu-mt-empty-project">
              <div className="siu-mt-empty-title">未选择项目</div>
              <div className="siu-mt-empty-sub">
                当前没有可用的项目根路径，请先在左侧选择一个项目后再查看合并班车。
              </div>
            </div>
          </section>
        ) : (
          <>
        <section className="siu-mt-card siu-mt-running-card" data-testid="mt-running-card">
          <div className="siu-mt-card-head">
            <div className="siu-mt-card-title-wrap">
              <h3 className="siu-mt-card-title">当前班次</h3>
              {running && <code className="siu-mt-run-id">{running.id}</code>}
            </div>
            {running && (
              <span className="siu-mt-elapsed" title="当前班次已运行时间">
                {formatElapsed(running.startedAt)}
              </span>
            )}
          </div>

          {running ? (
            <div className="siu-mt-running-body">
              <div className="siu-mt-running-branches" data-testid="mt-running-branches">
                {running.branchNames.map((name) => (
                  <code className="siu-mt-branch-tag" key={name}>
                    {name}
                  </code>
                ))}
              </div>

              <div className="siu-mt-stepper" data-testid="mt-stepper" data-stage={currentStage}>
                {STAGE_ORDER.map((stage, idx) => {
                  const meta = STAGE_META[stage];
                  const stepState =
                    idx === currentStageIndex ? 'active' : idx < currentStageIndex ? 'done' : 'pending';
                  return (
                    <div
                      className={`siu-mt-step is-${stepState}`}
                      key={stage}
                      data-stage={stage}
                      data-state={stepState}
                    >
                      <span className="siu-mt-step-dot" aria-hidden="true">
                        {stepState === 'done' ? '✓' : idx + 1}
                      </span>
                      <span className="siu-mt-step-text">
                        <span className="siu-mt-step-label">{meta.label}</span>
                        <span className="siu-mt-step-hint">{meta.hint}</span>
                      </span>
                    </div>
                  );
                })}
              </div>

              {running.detail && (
                <div className="siu-mt-running-detail" data-testid="mt-running-detail">
                  <span className="siu-mt-detail-dot" aria-hidden="true" />
                  <span>{running.detail}</span>
                </div>
              )}
            </div>
          ) : (
            <div className="siu-mt-empty siu-mt-empty-running" data-testid="mt-running-empty">
              <div className="siu-mt-empty-title">当前空闲，没有正在运行的班次</div>
              <div className="siu-mt-empty-sub">
                勾选下方待合分支后点「仅合选中」，或直接点「立即发车」开始下一班。
              </div>
            </div>
          )}
        </section>

        <section className="siu-mt-card siu-mt-queue-card" data-testid="mt-queue-card">
          <div className="siu-mt-card-head">
            <div className="siu-mt-card-title-wrap">
              <h3 className="siu-mt-card-title">待合队列 ({queue.length})</h3>
              {queue.length > 0 && (
                <label className="siu-mt-select-all" title="全选 / 取消全选">
                  <input
                    type="checkbox"
                    checked={allSelected}
                    onChange={toggleAll}
                    aria-label="全选待合分支"
                    data-testid="mt-select-all"
                  />
                  <span>全选</span>
                </label>
              )}
            </div>
            {selectedBranches.length > 0 && (
              <button
                type="button"
                className="siu-mt-btn siu-mt-btn-sm siu-mt-btn-accent"
                onClick={() => void runAction('trigger', selectedBranches)}
                disabled={busyAction !== null}
                title="仅触发已勾选的分支进入合并班车"
                data-testid="mt-merge-selected-btn"
              >
                {busyAction === 'trigger' ? '发车中…' : `仅合选中 (${selectedBranches.length})`}
              </button>
            )}
          </div>

          {queue.length === 0 ? (
            <div className="siu-mt-empty" data-testid="mt-queue-empty">
              <div className="siu-mt-empty-title">队列为空</div>
              <div className="siu-mt-empty-sub">没有未合入 master 的 feat / fix / train 分支。</div>
            </div>
          ) : (
            <div className="siu-mt-queue-list" role="list">
              {queue.map((item) => {
                const qStatus = normalizeQueueStatus(item.status);
                const statusLabel = STATUS_META[qStatus].label;
                const checked = selected.has(item.branch);
                return (
                  <div
                    className={`siu-mt-queue-row${checked ? ' is-selected' : ''}`}
                    key={item.branch}
                    role="listitem"
                    data-testid={`mt-queue-row-${item.branch}`}
                    data-status={qStatus}
                  >
                    <label className="siu-mt-check">
                      <input
                        type="checkbox"
                        checked={checked}
                        onChange={() => toggleSelect(item.branch)}
                        aria-label={`选择分支 ${item.branch}`}
                        data-testid={`mt-queue-check-${item.branch}`}
                      />
                    </label>
                    <div className="siu-mt-queue-main">
                      <div className="siu-mt-queue-top">
                        <code className="siu-mt-branch-name" title={item.branch}>
                          {item.branch}
                        </code>
                        <span className="siu-mt-sha" title="最新 commit 短 SHA">
                          {shortSha(item.headSha)}
                        </span>
                        <span
                          className={`siu-mt-tag is-${qStatus}`}
                          data-testid={`mt-queue-status-${item.branch}`}
                        >
                          {statusLabel}
                        </span>
                        {item.source === 'worker' && (
                          <span className="siu-mt-source-tag" title="来自已完成的 worker 任务">
                            worker
                          </span>
                        )}
                        {typeof item.aheadCount === 'number' && item.aheadCount > 0 && (
                          <span className="siu-mt-ahead" title={`领先 master ${item.aheadCount} 个提交`}>
                            +{item.aheadCount}
                          </span>
                        )}
                      </div>
                      <div className="siu-mt-subject" title={item.subject}>
                        {item.subject || '（无提交说明）'}
                      </div>
                      {(item.author || onOpenThread) && (
                        <div className="siu-mt-queue-meta">
                          {item.author && <span className="siu-mt-author">{item.author}</span>}
                          {onOpenThread && projectId && (
                            <button
                              type="button"
                              className="siu-mt-link-btn"
                              onClick={() => onOpenThread(projectId, undefined)}
                              title="打开项目线程"
                            >
                              打开线程
                            </button>
                          )}
                        </div>
                      )}
                    </div>
                  </div>
                );
              })}
            </div>
          )}
        </section>

        <section className="siu-mt-card siu-mt-history-card" data-testid="mt-history-card">
          <div className="siu-mt-card-head">
            <div className="siu-mt-card-title-wrap">
              <h3 className="siu-mt-card-title">最近合并历史</h3>
              <span className="siu-mt-history-count">{history.length}</span>
            </div>
            <span className="siu-mt-history-hint">点击 SHA 复制</span>
          </div>

          {history.length === 0 ? (
            <div className="siu-mt-empty" data-testid="mt-history-empty">
              <div className="siu-mt-empty-title">暂无合并历史</div>
              <div className="siu-mt-empty-sub">master 上还没有合并提交，或尚未配置合并日志。</div>
            </div>
          ) : (
            <div className="siu-mt-history-list" data-testid="mt-history-list">
              {history.map((item, idx) => {
                const isCopied = copiedSha === item.sha;
                return (
                  <button
                    type="button"
                    className={`siu-mt-history-row${isCopied ? ' is-copied' : ''}`}
                    key={`${item.sha}-${idx}`}
                    onClick={() => void handleCopy(item.sha)}
                    title={`点击复制 commit SHA：${item.sha}`}
                    data-testid={`mt-history-item-${idx}`}
                    data-sha={item.sha}
                  >
                    <span className="siu-mt-history-dot" aria-hidden="true" />
                    <code className="siu-mt-history-sha">{shortSha(item.sha)}</code>
                    <span className="siu-mt-history-main">
                      {item.branch && (
                        <span className="siu-mt-history-branch" title={item.branch}>
                          {item.branch}
                        </span>
                      )}
                      <span className="siu-mt-history-subject" title={item.subject}>
                        {item.subject || item.branch || '—'}
                      </span>
                    </span>
                    <span className="siu-mt-history-meta">
                      {isCopied ? (
                        <span className="siu-mt-copied" data-testid="mt-copied">
                          已复制
                        </span>
                      ) : (
                        <span className="siu-mt-history-time">{formatRelative(item.mergedAt)}</span>
                      )}
                    </span>
                  </button>
                );
              })}
            </div>
          )}
        </section>
          </>
        )}
      </div>
    </section>
  );
}

export default MergeTrainView;
