// Task outputs / code diff review view.
// Fetches task diff from the WebUI bridge when no static diff is supplied,
// renders a filterable list of file cards with sticky headers, and delegates
// diff rendering to DiffBlock.
import * as React from 'react';
import type { DiffFile, WorkerThread } from '../../api/types';
import { DiffBlock } from './DiffBlock';
import type { DiffMode } from './DiffBlock';
// @ts-ignore -- CSS is extracted by esbuild's CSS loader.
import './outputs.css';

export interface TaskOutputsProps {
  projectId?: string;
  taskId?: string;
  diff?: DiffFile[];
  onClose?: () => void;
  onOpenThread?: (threadId: string) => void;
  /** Optional initial view mode; useful for standalone previews. */
  defaultMode?: DiffMode;
}

interface TaskDetailPayload {
  task?: unknown;
  threads?: WorkerThread[];
  diff?: DiffFile[];
}

interface FileDiffState {
  loading?: boolean;
  error?: string;
  diff?: string;
}

function normalizeFiles(value: unknown): DiffFile[] {
  if (!Array.isArray(value)) return [];
  return value.filter((item): item is DiffFile => {
    if (!item || typeof item !== 'object') return false;
    const file = item as Partial<DiffFile>;
    return typeof file.path === 'string';
  });
}

async function fetchTaskDetail(
  taskId: string,
  signal?: AbortSignal,
): Promise<{ diff: DiffFile[]; threads: WorkerThread[] }> {
  try {
    const res = await fetch('/api/getTaskDetail', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ taskId }),
      signal,
    });
    if (!res.ok) {
      let message = `HTTP ${res.status}`;
      try {
        const body = (await res.json()) as { error?: unknown };
        if (typeof body?.error === 'string' && body.error) message = body.error;
      } catch {
        /* ignore non-JSON error body */
      }
      throw new Error(message);
    }
    const data = (await res.json()) as TaskDetailPayload;
    return {
      diff: normalizeFiles(data?.diff),
      threads: Array.isArray(data?.threads) ? data.threads : [],
    };
  } catch (err) {
    if (signal?.aborted) throw err;
    const bridge = window.superiu;
    if (bridge?.getTaskDetail) {
      const data = await bridge.getTaskDetail({ taskId });
      return {
        diff: normalizeFiles(data?.diff),
        threads: Array.isArray(data?.threads) ? data.threads : [],
      };
    }
    throw err;
  }
}

async function copyToClipboard(text: string): Promise<boolean> {
  try {
    if (navigator.clipboard?.writeText) {
      await navigator.clipboard.writeText(text);
      return true;
    }
  } catch {
    /* fall through to legacy copy */
  }
  try {
    const textarea = document.createElement('textarea');
    textarea.value = text;
    textarea.setAttribute('readonly', '');
    textarea.style.position = 'fixed';
    textarea.style.opacity = '0';
    textarea.style.pointerEvents = 'none';
    document.body.appendChild(textarea);
    textarea.select();
    const ok = document.execCommand('copy');
    document.body.removeChild(textarea);
    return ok;
  } catch {
    return false;
  }
}

function statusLabel(status: DiffFile['status']): string {
  switch (status) {
    case 'A':
      return '新增文件';
    case 'D':
      return '删除文件';
    case 'R':
      return '重命名文件';
    case 'M':
    default:
      return '修改文件';
  }
}

function PathLabel({ path }: { path: string }) {
  const slash = path.lastIndexOf('/');
  const dir = slash >= 0 ? path.slice(0, slash + 1) : '';
  const base = slash >= 0 ? path.slice(slash + 1) : path;
  return (
    <span className="outputs-path" title={path}>
      {dir ? <span className="outputs-path-dir">{dir}</span> : null}
      <span className="outputs-path-base">{base}</span>
    </span>
  );
}

function SearchIcon() {
  return (
    <svg className="outputs-icon" viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" strokeWidth="1.9" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      <circle cx="11" cy="11" r="7" />
      <path d="m20 20-3.2-3.2" />
    </svg>
  );
}

function FileDiffIcon() {
  return (
    <svg className="outputs-icon" viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      <path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z" />
      <path d="M14 2v6h6" />
      <path d="M9 15h6" />
      <path d="M12 12v6" />
    </svg>
  );
}

function ChevronIcon({ open }: { open: boolean }) {
  return (
    <svg className={`outputs-icon outputs-chevron${open ? ' is-open' : ''}`} viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      <polyline points="9 18 15 12 9 6" />
    </svg>
  );
}

function CopyIcon() {
  return (
    <svg className="outputs-icon" viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      <rect x="9" y="9" width="13" height="13" rx="2" />
      <path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1" />
    </svg>
  );
}

function CheckIcon() {
  return (
    <svg className="outputs-icon" viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      <polyline points="20 6 9 17 4 12" />
    </svg>
  );
}

function RefreshIcon({ spinning }: { spinning: boolean }) {
  return (
    <svg className={`outputs-icon${spinning ? ' outputs-spin' : ''}`} viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      <path d="M21 12a9 9 0 1 1-2.64-6.36" />
      <polyline points="21 3 21 9 15 9" />
    </svg>
  );
}

function CloseIcon() {
  return (
    <svg className="outputs-icon" viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" strokeWidth="1.9" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      <path d="M18 6 6 18" />
      <path d="m6 6 12 12" />
    </svg>
  );
}

function AlertIcon() {
  return (
    <svg className="outputs-icon" viewBox="0 0 24 24" width="17" height="17" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      <path d="M10.3 3.9 2.4 17.5A2 2 0 0 0 4.1 20.5h15.8a2 2 0 0 0 1.7-3L13.7 3.9a2 2 0 0 0-3.4 0z" />
      <path d="M12 9v4" />
      <path d="M12 17h.01" />
    </svg>
  );
}

function OutputsSkeleton() {
  return (
    <div className="outputs-skeleton" aria-label="正在加载任务产出" aria-busy="true">
      {[0, 1, 2].map((card) => (
        <div className="outputs-skeleton-card" key={card}>
          <div className="outputs-skeleton-head">
            <span className="outputs-skeleton-block outputs-skeleton-badge" />
            <span
              className="outputs-skeleton-block outputs-skeleton-path"
              style={{ width: `${32 + card * 13}%` }}
            />
            <span className="outputs-skeleton-block outputs-skeleton-stats" />
          </div>
          <div className="outputs-skeleton-lines">
            {[0, 1, 2, 3].map((line) => (
              <span
                className="outputs-skeleton-block outputs-skeleton-line"
                key={line}
                style={{ width: `${42 + ((line * 17 + card * 11) % 42)}%` }}
              />
            ))}
          </div>
        </div>
      ))}
    </div>
  );
}

export function TaskOutputs({
  projectId,
  taskId,
  diff,
  onClose,
  onOpenThread,
  defaultMode = 'unified',
}: TaskOutputsProps) {
  const hasStaticDiff = diff !== undefined;

  const [fetchedFiles, setFetchedFiles] = React.useState<DiffFile[] | null>(null);
  const [threads, setThreads] = React.useState<WorkerThread[]>([]);
  const [loading, setLoading] = React.useState<boolean>(!hasStaticDiff && Boolean(taskId));
  const [refreshing, setRefreshing] = React.useState(false);
  const [error, setError] = React.useState<string | null>(null);
  const [reloadTick, setReloadTick] = React.useState(0);

  const [mode, setMode] = React.useState<DiffMode>(defaultMode);
  const [wrap, setWrap] = React.useState(false);
  const [search, setSearch] = React.useState('');
  const [expanded, setExpanded] = React.useState<Set<string>>(
    () => new Set((diff ?? []).slice(0, 5).map((file) => file.path)),
  );
  const [fileStates, setFileStates] = React.useState<Record<string, FileDiffState>>({});
  const [copiedPath, setCopiedPath] = React.useState<string | null>(null);

  const copyTimer = React.useRef<number | null>(null);
  const refreshTimer = React.useRef<number | null>(null);

  React.useEffect(() => {
    setMode(defaultMode);
  }, [defaultMode]);

  React.useEffect(() => {
    if (hasStaticDiff) {
      setLoading(false);
      setError(null);
      return;
    }
    if (!taskId) {
      setLoading(false);
      setFetchedFiles(null);
      setThreads([]);
      setError(null);
      return;
    }

    let cancelled = false;
    const controller = new AbortController();
    setLoading(true);
    setError(null);

    fetchTaskDetail(taskId, controller.signal)
      .then((result) => {
        if (cancelled) return;
        setFetchedFiles(result.diff);
        setThreads(result.threads);
        setLoading(false);
      })
      .catch((err: unknown) => {
        if (cancelled) return;
        setLoading(false);
        setError(err instanceof Error ? err.message : '加载任务产出失败');
      });

    return () => {
      cancelled = true;
      controller.abort();
    };
  }, [hasStaticDiff, taskId, reloadTick]);

  React.useEffect(
    () => () => {
      if (copyTimer.current !== null) window.clearTimeout(copyTimer.current);
      if (refreshTimer.current !== null) window.clearTimeout(refreshTimer.current);
    },
    [],
  );

  const files = React.useMemo<DiffFile[]>(
    () => diff ?? fetchedFiles ?? [],
    [diff, fetchedFiles],
  );

  const filesKey = React.useMemo(
    () =>
      files
        .map((file) => `${file.path}\u0000${file.status}\u0000${file.additions}\u0000${file.deletions}`)
        .join('\u0001'),
    [files],
  );
  const lastFilesKey = React.useRef<string | null>(null);

  React.useEffect(() => {
    if (lastFilesKey.current === filesKey) return;
    lastFilesKey.current = filesKey;
    setExpanded(new Set(files.slice(0, 5).map((file) => file.path)));
    setFileStates({});
  }, [filesKey, files]);

  const totals = React.useMemo(() => {
    let additions = 0;
    let deletions = 0;
    for (const file of files) {
      additions += Number.isFinite(file.additions) ? file.additions : 0;
      deletions += Number.isFinite(file.deletions) ? file.deletions : 0;
    }
    return { additions, deletions };
  }, [files]);

  const visibleFiles = React.useMemo(() => {
    const query = search.trim().toLowerCase();
    if (!query) return files;
    return files.filter((file) => file.path.toLowerCase().includes(query));
  }, [files, search]);

  const allExpanded =
    visibleFiles.length > 0 && visibleFiles.every((file) => expanded.has(file.path));
  const busy = loading || refreshing;

  const toggleFile = (path: string) => {
    setExpanded((prev) => {
      const next = new Set(prev);
      if (next.has(path)) next.delete(path);
      else next.add(path);
      return next;
    });
  };

  const toggleAll = () => {
    setExpanded((prev) => {
      const next = new Set(prev);
      if (allExpanded) {
        for (const file of visibleFiles) next.delete(file.path);
      } else {
        for (const file of visibleFiles) next.add(file.path);
      }
      return next;
    });
  };

  const handleRefresh = () => {
    setFileStates({});
    setCopiedPath(null);
    if (!hasStaticDiff && taskId) {
      setReloadTick((tick) => tick + 1);
      return;
    }
    setRefreshing(true);
    if (refreshTimer.current !== null) window.clearTimeout(refreshTimer.current);
    refreshTimer.current = window.setTimeout(() => setRefreshing(false), 420);
    setExpanded(new Set(files.slice(0, 5).map((file) => file.path)));
  };

  const handleCopy = async (file: DiffFile) => {
    const text = fileStates[file.path]?.diff ?? file.diff;
    if (!text) return;
    const ok = await copyToClipboard(text);
    if (!ok) return;
    setCopiedPath(file.path);
    if (copyTimer.current !== null) window.clearTimeout(copyTimer.current);
    copyTimer.current = window.setTimeout(() => setCopiedPath(null), 1800);
  };

  const handleLoadFullDiff = async (file: DiffFile) => {
    setFileStates((prev) => ({
      ...prev,
      [file.path]: { ...prev[file.path], loading: true, error: undefined },
    }));
    try {
      const res = await fetch('/api/getFileDiff', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ projectId, taskId, path: file.path }),
      });
      const raw = await res.text();
      let data: { diff?: unknown; text?: unknown; error?: unknown } = {};
      if (raw) {
        try {
          data = JSON.parse(raw) as { diff?: unknown; text?: unknown; error?: unknown };
        } catch {
          data = { text: raw };
        }
      }
      if (!res.ok) {
        const message =
          typeof data.error === 'string' && data.error ? data.error : `HTTP ${res.status}`;
        throw new Error(message);
      }
      const content =
        typeof data.diff === 'string' && data.diff
          ? data.diff
          : typeof data.text === 'string'
            ? data.text
            : '';
      if (!content) throw new Error('接口未返回 Diff 内容');
      setFileStates((prev) => ({
        ...prev,
        [file.path]: { loading: false, error: undefined, diff: content },
      }));
    } catch (err) {
      setFileStates((prev) => ({
        ...prev,
        [file.path]: {
          ...prev[file.path],
          loading: false,
          error: err instanceof Error ? err.message : '未知错误',
        },
      }));
    }
  };

  const renderBody = () => {
    if (loading) return <OutputsSkeleton />;

    if (error && files.length === 0) {
      return (
        <div className="outputs-empty outputs-error-state" role="alert">
          <div className="outputs-empty-icon outputs-empty-icon-error">
            <AlertIcon />
          </div>
          <div className="outputs-empty-title">加载任务产出失败</div>
          <div className="outputs-empty-hint">{error}</div>
          <button type="button" className="outputs-btn outputs-btn-primary" onClick={handleRefresh}>
            重试
          </button>
        </div>
      );
    }

    if (files.length === 0) {
      return (
        <div className="outputs-empty">
          <div className="outputs-empty-icon">
            <FileDiffIcon />
          </div>
          <div className="outputs-empty-title">暂无代码变更</div>
          <div className="outputs-empty-hint">该任务还没有产生可审查的文件改动。</div>
        </div>
      );
    }

    if (visibleFiles.length === 0) {
      return (
        <div className="outputs-no-results">
          <SearchIcon />
          <span>没有匹配 “{search.trim()}” 的文件</span>
          <button type="button" className="outputs-btn" onClick={() => setSearch('')}>
            清除搜索
          </button>
        </div>
      );
    }

    return (
      <div className="outputs-list">
        {visibleFiles.map((file) => {
          const isExpanded = expanded.has(file.path);
          const state = fileStates[file.path];
          const effectiveDiff = state?.diff ?? file.diff;
          const isEmptyDiff = effectiveDiff.trim().length === 0;
          const isCopied = copiedPath === file.path;

          return (
            <section
              className={`outputs-file${isExpanded ? ' is-expanded' : ''}`}
              key={file.path}
            >
              <div className="outputs-file-head">
                <button
                  type="button"
                  className="outputs-file-toggle"
                  aria-expanded={isExpanded}
                  onClick={() => toggleFile(file.path)}
                  title={isExpanded ? '收起文件' : '展开文件'}
                >
                  <ChevronIcon open={isExpanded} />
                  <span
                    className={`outputs-status outputs-status-${file.status}`}
                    title={statusLabel(file.status)}
                    aria-label={statusLabel(file.status)}
                  >
                    {file.status}
                  </span>
                  <PathLabel path={file.path} />
                  <span className="outputs-file-stats">
                    <span className="outputs-stat outputs-stat-add">+{file.additions}</span>
                    <span className="outputs-stat outputs-stat-del">-{file.deletions}</span>
                  </span>
                </button>
                <button
                  type="button"
                  className={`outputs-icon-btn outputs-copy-btn${isCopied ? ' is-copied' : ''}`}
                  onClick={() => void handleCopy(file)}
                  disabled={isEmptyDiff}
                  title={isCopied ? '已复制' : '复制 Diff'}
                  aria-label={isCopied ? '已复制 Diff' : '复制 Diff'}
                >
                  {isCopied ? <CheckIcon /> : <CopyIcon />}
                </button>
              </div>

              {isExpanded ? (
                <div className="outputs-file-body">
                  {!isEmptyDiff ? (
                    <DiffBlock diff={effectiveDiff} mode={mode} wrap={wrap} />
                  ) : (
                    <div className="outputs-empty-diff">
                      <div className="outputs-empty-diff-row">
                        <div className="outputs-empty-diff-text">
                          <strong>未内联 Diff 内容</strong>
                          <span>该文件仅返回了变更摘要，可按需加载完整 Diff。</span>
                        </div>
                        <button
                          type="button"
                          className="outputs-btn outputs-btn-primary"
                          disabled={Boolean(state?.loading)}
                          onClick={() => void handleLoadFullDiff(file)}
                        >
                          {state?.loading ? '加载中…' : '加载完整 Diff'}
                        </button>
                      </div>
                      {state?.error ? (
                        <div className="outputs-inline-error" role="alert">
                          加载失败：{state.error}
                        </div>
                      ) : null}
                    </div>
                  )}
                </div>
              ) : null}
            </section>
          );
        })}
      </div>
    );
  };

  return (
    <div className="outputs-root">
      <header className="outputs-toolbar">
        <div className="outputs-title-group">
          <span className="outputs-title-icon">
            <FileDiffIcon />
          </span>
          <h2 className="outputs-title">文件变更</h2>
          <span className="outputs-count-badge">{files.length}</span>
          <span
            className="outputs-total-stats"
            aria-label={`新增 ${totals.additions} 行，删除 ${totals.deletions} 行`}
          >
            <span className="outputs-stat outputs-stat-add">+{totals.additions}</span>
            <span className="outputs-stat outputs-stat-del">-{totals.deletions}</span>
          </span>
        </div>

        <div className="outputs-toolbar-actions">
          <label className="outputs-search">
            <SearchIcon />
            <input
              type="search"
              value={search}
              onChange={(event) => setSearch(event.target.value)}
              placeholder="搜索文件…"
              aria-label="搜索文件"
              spellCheck={false}
            />
            {search ? (
              <button
                type="button"
                className="outputs-search-clear"
                onClick={() => setSearch('')}
                aria-label="清除搜索"
              >
                ×
              </button>
            ) : null}
          </label>

          <div className="outputs-segmented" role="group" aria-label="Diff 视图模式">
            <button
              type="button"
              className={mode === 'unified' ? 'is-active' : ''}
              aria-pressed={mode === 'unified'}
              onClick={() => setMode('unified')}
              title="统一视图"
            >
              统一
            </button>
            <button
              type="button"
              className={mode === 'split' ? 'is-active' : ''}
              aria-pressed={mode === 'split'}
              onClick={() => setMode('split')}
              title="并排视图"
            >
              并排
            </button>
          </div>

          <button
            type="button"
            className="outputs-btn"
            onClick={toggleAll}
            disabled={visibleFiles.length === 0}
            title={allExpanded ? '收起所有文件' : '展开所有文件'}
          >
            {allExpanded ? '全部收起' : '全部展开'}
          </button>

          <button
            type="button"
            className={`outputs-btn outputs-btn-toggle${wrap ? ' is-active' : ''}`}
            aria-pressed={wrap}
            onClick={() => setWrap((value) => !value)}
            title="自动换行"
          >
            自动换行
          </button>

          <button
            type="button"
            className="outputs-icon-btn"
            onClick={handleRefresh}
            disabled={busy}
            title="刷新"
            aria-label="刷新"
          >
            <RefreshIcon spinning={busy} />
          </button>

          {onClose ? (
            <button
              type="button"
              className="outputs-icon-btn"
              onClick={onClose}
              title="关闭"
              aria-label="关闭"
            >
              <CloseIcon />
            </button>
          ) : null}
        </div>
      </header>

      {threads.length > 0 && onOpenThread ? (
        <div className="outputs-threads" aria-label="关联线程">
          <span className="outputs-threads-label">关联线程</span>
          <div className="outputs-thread-list">
            {threads.map((thread) => (
              <button
                type="button"
                className="outputs-thread-chip"
                key={thread.id}
                onClick={() => onOpenThread(thread.id)}
                title={thread.title || thread.id}
              >
                <span className="outputs-thread-dot" data-status={thread.status} />
                <span className="outputs-thread-name">{thread.title || thread.id}</span>
                <span className="outputs-thread-agent">{thread.agent}</span>
              </button>
            ))}
          </div>
        </div>
      ) : null}

      {error && files.length > 0 && !loading ? (
        <div className="outputs-error-banner" role="alert">
          <AlertIcon />
          <span>刷新失败：{error}</span>
          <button type="button" className="outputs-btn" onClick={handleRefresh}>
            重试
          </button>
        </div>
      ) : null}

      <div className="outputs-scroll">{renderBody()}</div>
    </div>
  );
}

export default TaskOutputs;
