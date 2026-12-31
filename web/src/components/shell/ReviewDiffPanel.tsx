import * as React from 'react';
import { useEffect, useMemo, useRef, useState } from 'react';
import type { ContextFile, DiffFile, GitStatus } from '../../api/types';
import {
  buildSplitRows,
  highlightLine,
  parseUnifiedDiff,
  type DiffLine,
  type SplitCell,
} from '../outputs/DiffBlock';
import { cx, fileSize } from './AgentIcon';

const LARGE_DIFF_LINES = 400;
const LARGE_DIFF_HEAD = 200;

type DiffStyle = 'unified' | 'split';
type FileScope = 'changes' | 'all';
type ReviewLayout = 'focus' | 'all';

interface LineComment {
  path: string;
  anchor: string;
  lineNo: number;
  text: string;
  status: 'idle' | 'copied' | 'error';
}

export interface ReviewDiffPanelProps {
  diff: GitStatus | null;
  error: string | null;
  onReload: () => void;
  allFiles: ContextFile[] | null;
  allFilesLoading: boolean;
  allFilesError: string | null;
  onRequestAllFiles: () => void;
  onOpenFile?: (path: string) => void;
}

function middleEllipsis(path: string, max = 42): string {
  if (path.length <= max) return path;
  const head = Math.max(4, Math.floor(max * 0.25));
  const tail = Math.max(6, max - head - 1);
  return `${path.slice(0, head)}…${path.slice(path.length - tail)}`;
}

async function copyText(text: string): Promise<boolean> {
  try {
    if (navigator.clipboard?.writeText) {
      await navigator.clipboard.writeText(text);
      return true;
    }
  } catch {
    /* fall back to execCommand below */
  }
  try {
    const ta = document.createElement('textarea');
    ta.value = text;
    ta.setAttribute('readonly', '');
    ta.style.position = 'fixed';
    ta.style.top = '-1000px';
    ta.style.opacity = '0';
    document.body.appendChild(ta);
    ta.select();
    const ok = document.execCommand('copy');
    document.body.removeChild(ta);
    return ok;
  } catch {
    return false;
  }
}

function statusBadge(status: DiffFile['status']) {
  return (
    <span className={cx('siu-file-status', `is-${status.toLowerCase()}`)} aria-label={`状态 ${status}`}>
      {status}
    </span>
  );
}

function ChevronIcon({ open }: { open: boolean }) {
  return (
    <svg
      className={cx('siu-chevron', open && 'is-open')}
      viewBox="0 0 12 12"
      width="11"
      height="11"
      aria-hidden="true"
    >
      <path
        d="M4 2.5L7.5 6 4 9.5"
        fill="none"
        stroke="currentColor"
        strokeWidth="1.4"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
    </svg>
  );
}

function RefreshIcon() {
  return (
    <svg viewBox="0 0 16 16" width="14" height="14" aria-hidden="true">
      <path
        d="M13 8a5 5 0 1 1-1.5-3.6M13 2.8v2.7h-2.7"
        fill="none"
        stroke="currentColor"
        strokeWidth="1.3"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
    </svg>
  );
}

function UnifiedIcon() {
  return (
    <svg viewBox="0 0 16 16" width="14" height="14" aria-hidden="true">
      <path
        d="M2.5 4h11M4.5 8h9M2.5 12h11"
        fill="none"
        stroke="currentColor"
        strokeWidth="1.3"
        strokeLinecap="round"
      />
    </svg>
  );
}

function SplitIcon() {
  return (
    <svg viewBox="0 0 16 16" width="14" height="14" aria-hidden="true">
      <rect x="2" y="3" width="5" height="10" rx="1" fill="none" stroke="currentColor" strokeWidth="1.2" />
      <rect x="9" y="3" width="5" height="10" rx="1" fill="none" stroke="currentColor" strokeWidth="1.2" />
    </svg>
  );
}

function FocusIcon() {
  return (
    <svg viewBox="0 0 16 16" width="14" height="14" aria-hidden="true">
      <rect x="2.2" y="2.8" width="11.6" height="10.4" rx="1.4" fill="none" stroke="currentColor" strokeWidth="1.2" />
      <path d="M5.6 2.8v10.4" stroke="currentColor" strokeWidth="1.2" />
    </svg>
  );
}

function ExpandAllIcon() {
  return (
    <svg viewBox="0 0 16 16" width="14" height="14" aria-hidden="true">
      <path
        d="M4 3.6L8 7l4-3.4M4 8.6L8 12l4-3.4"
        fill="none"
        stroke="currentColor"
        strokeWidth="1.3"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
    </svg>
  );
}

function CollapseAllIcon() {
  return (
    <svg viewBox="0 0 16 16" width="14" height="14" aria-hidden="true">
      <path
        d="M4 7.4L8 4l4 3.4M4 12.4L8 9l4 3.4"
        fill="none"
        stroke="currentColor"
        strokeWidth="1.3"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
    </svg>
  );
}

function CopyIcon() {
  return (
    <svg viewBox="0 0 16 16" width="14" height="14" aria-hidden="true">
      <rect x="5.5" y="5.5" width="7.5" height="8" rx="1.2" fill="none" stroke="currentColor" strokeWidth="1.2" />
      <path d="M10.5 3.5H4.2A1.2 1.2 0 0 0 3 4.7v6.3" fill="none" stroke="currentColor" strokeWidth="1.2" strokeLinecap="round" />
    </svg>
  );
}

function CheckIcon() {
  return (
    <svg viewBox="0 0 16 16" width="14" height="14" aria-hidden="true">
      <path
        d="M3.5 8.4l3 3 6-6.4"
        fill="none"
        stroke="currentColor"
        strokeWidth="1.5"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
    </svg>
  );
}

function CloseIcon() {
  return (
    <svg viewBox="0 0 16 16" width="12" height="12" aria-hidden="true">
      <path d="M4 4l8 8M12 4l-8 8" stroke="currentColor" strokeWidth="1.4" strokeLinecap="round" />
    </svg>
  );
}

function FileIcon() {
  return (
    <svg viewBox="0 0 16 16" width="14" height="14" aria-hidden="true">
      <path d="M4 2.2h5l3 3v8.6H4V2.2z" fill="none" stroke="currentColor" strokeWidth="1.2" strokeLinejoin="round" />
      <path d="M9 2.4v3h3" fill="none" stroke="currentColor" strokeWidth="1.1" strokeLinejoin="round" />
    </svg>
  );
}

function BranchIcon() {
  return (
    <svg viewBox="0 0 16 16" width="13" height="13" aria-hidden="true">
      <circle cx="4.5" cy="3.5" r="1.5" fill="none" stroke="currentColor" strokeWidth="1.2" />
      <circle cx="4.5" cy="12.5" r="1.5" fill="none" stroke="currentColor" strokeWidth="1.2" />
      <circle cx="11.5" cy="6" r="1.5" fill="none" stroke="currentColor" strokeWidth="1.2" />
      <path
        d="M4.5 5v6M11.5 7.5c0 2-2 2.5-4 3"
        fill="none"
        stroke="currentColor"
        strokeWidth="1.2"
        strokeLinecap="round"
      />
    </svg>
  );
}

function EmptyDiffIcon() {
  return (
    <svg viewBox="0 0 28 28" width="28" height="28" aria-hidden="true">
      <rect x="6" y="4" width="16" height="20" rx="3" fill="none" stroke="currentColor" strokeWidth="1.3" />
      <path
        d="M10 10h8M10 14h8M10 18h5"
        fill="none"
        stroke="currentColor"
        strokeWidth="1.3"
        strokeLinecap="round"
      />
    </svg>
  );
}

function signFor(kind: DiffLine['kind'] | SplitCell['kind']): string {
  if (kind === 'add') return '+';
  if (kind === 'del') return '-';
  return ' ';
}

function lineNumber(line: DiffLine): number | null {
  return line.newNo ?? line.oldNo ?? null;
}

interface CommentEditorProps {
  comment: LineComment;
  onText: (text: string) => void;
  onSubmit: () => void;
  onClose: () => void;
}

function CommentEditor({ comment, onText, onSubmit, onClose }: CommentEditorProps) {
  const hint =
    comment.status === 'copied'
      ? '已复制，粘贴给 Agent 即可'
      : comment.status === 'error'
        ? '复制失败，请手动选中文本复制'
        : `L${comment.lineNo} · 给 AI 的审查意见`;
  const canSubmit = comment.text.trim().length > 0;
  return (
    <div className="siu-rv-comment">
      <textarea
        className="siu-rv-comment-input"
        rows={2}
        placeholder="给 AI 的审查意见…"
        aria-label={`L${comment.lineNo} 的审查意见`}
        value={comment.text}
        onChange={(e) => onText(e.target.value)}
        autoFocus
      />
      <div className="siu-rv-comment-actions">
        <span
          className={cx(
            'siu-rv-comment-hint',
            comment.status === 'copied' && 'is-ok',
            comment.status === 'error' && 'is-err',
          )}
          role="status"
        >
          {hint}
        </span>
        <div className="siu-rv-comment-btns">
          <button
            type="button"
            className="siu-rv-tool"
            aria-label="关闭审查意见输入"
            title="关闭"
            onClick={onClose}
          >
            <CloseIcon />
          </button>
          <button
            type="button"
            className="siu-rv-comment-btn"
            onClick={onSubmit}
            disabled={!canSubmit}
          >
            复制意见
          </button>
        </div>
      </div>
    </div>
  );
}

interface FileDiffViewProps {
  file: DiffFile;
  diffStyle: DiffStyle;
  largeOpen: boolean;
  onToggleLarge: () => void;
  comment: LineComment | null;
  onToggleComment: (anchor: string, lineNo: number) => void;
  onCommentText: (text: string) => void;
  onSubmitComment: () => void;
  onCloseComment: () => void;
}

function FileDiffView({
  file,
  diffStyle,
  largeOpen,
  onToggleLarge,
  comment,
  onToggleComment,
  onCommentText,
  onSubmitComment,
  onCloseComment,
}: FileDiffViewProps) {
  const lines = useMemo(() => parseUnifiedDiff(file.diff), [file.diff]);
  const isLarge = lines.length > LARGE_DIFF_LINES;
  const folded = isLarge && !largeOpen;
  const visibleLines = useMemo(
    () => (folded ? lines.slice(0, LARGE_DIFF_HEAD) : lines),
    [lines, folded],
  );
  const remaining = Math.max(0, lines.length - LARGE_DIFF_HEAD);
  const splitRows = useMemo(
    () => (diffStyle === 'split' ? buildSplitRows(visibleLines) : []),
    [diffStyle, visibleLines],
  );

  const activeAnchor = comment && comment.path === file.path ? comment.anchor : null;

  const editorFor = (anchor: string) =>
    comment && comment.path === file.path && comment.anchor === anchor ? (
      <CommentEditor comment={comment} onText={onCommentText} onSubmit={onSubmitComment} onClose={onCloseComment} />
    ) : null;

  if (lines.length === 0) {
    return (
      <div className="siu-review-diff">
        <div className="siu-review-diff-scroll" tabIndex={0}>
          <pre className="siu-review-raw">{file.diff || '（空 Diff）'}</pre>
        </div>
      </div>
    );
  }

  return (
    <div className={cx('siu-review-diff', diffStyle === 'split' && 'is-split')}>
      <div className="siu-review-diff-scroll" tabIndex={0} aria-label={`${file.path} 的代码差异`}>
        <div className={cx('siu-review-rows', diffStyle === 'split' && 'is-split')}>
          {diffStyle === 'split'
            ? splitRows.map((row, index) => {
                if (row.type === 'hunk') {
                  return (
                    <div className="siu-rv-line is-hunk" key={`hunk-${index}`}>
                      <span className="siu-rv-hunk">{row.text}</span>
                    </div>
                  );
                }
                if (row.type === 'note') {
                  return (
                    <div className="siu-rv-line is-note" key={`note-${index}`}>
                      <span className="siu-rv-gutter" aria-hidden="true" />
                      <span className="siu-rv-ln" />
                      <span className="siu-rv-sign"> </span>
                      <code className="siu-rv-code siu-rv-note">{row.text}</code>
                    </div>
                  );
                }
                const left = row.left;
                const right = row.right;
                const targetNo = right.newNo ?? left.oldNo;
                const anchor = `s:${index}`;
                const commenting = activeAnchor === anchor;
                return (
                  <React.Fragment key={`pair-${index}`}>
                    <div className="siu-rv-splitrow">
                      <span className="siu-rv-gutter">
                        {targetNo !== null && (
                          <button
                            type="button"
                            className="siu-rv-add"
                            aria-label={`在 L${targetNo} 添加审查意见`}
                            title={`在 L${targetNo} 添加审查意见`}
                            aria-expanded={commenting}
                            onClick={() => onToggleComment(anchor, targetNo)}
                          >
                            +
                          </button>
                        )}
                      </span>
                      <div className={cx('siu-rv-cell', `is-${left.kind}`)}>
                        <span className="siu-rv-ln">{left.oldNo ?? ''}</span>
                        <span className="siu-rv-sign">{signFor(left.kind)}</span>
                        <code className="siu-rv-code">
                          {left.kind === 'empty' ? '' : highlightLine(left.text)}
                        </code>
                      </div>
                      <div className={cx('siu-rv-cell', `is-${right.kind}`)}>
                        <span className="siu-rv-ln">{right.newNo ?? ''}</span>
                        <span className="siu-rv-sign">{signFor(right.kind)}</span>
                        <code className="siu-rv-code">
                          {right.kind === 'empty' ? '' : highlightLine(right.text)}
                        </code>
                      </div>
                    </div>
                    {editorFor(anchor)}
                  </React.Fragment>
                );
              })
            : visibleLines.map((line, index) => {
                if (line.kind === 'hunk') {
                  return (
                    <div className="siu-rv-line is-hunk" key={`hunk-${index}`}>
                      <span className="siu-rv-hunk">{line.text}</span>
                    </div>
                  );
                }
                if (line.kind === 'note') {
                  return (
                    <div className="siu-rv-line is-note" key={`note-${index}`}>
                      <span className="siu-rv-gutter" aria-hidden="true" />
                      <span className="siu-rv-ln" />
                      <span className="siu-rv-sign"> </span>
                      <code className="siu-rv-code siu-rv-note">{line.text}</code>
                    </div>
                  );
                }
                const no = lineNumber(line);
                const anchor = `u:${index}`;
                const commenting = activeAnchor === anchor;
                return (
                  <React.Fragment key={`line-${index}`}>
                    <div
                      className={cx(
                        'siu-rv-line',
                        `is-${line.kind}`,
                        commenting && 'is-commenting',
                      )}
                    >
                      <span className="siu-rv-gutter">
                        {no !== null && (
                          <button
                            type="button"
                            className="siu-rv-add"
                            aria-label={`在 L${no} 添加审查意见`}
                            title={`在 L${no} 添加审查意见`}
                            aria-expanded={commenting}
                            onClick={() => onToggleComment(anchor, no)}
                          >
                            +
                          </button>
                        )}
                      </span>
                      <span className="siu-rv-ln">{no ?? ''}</span>
                      <span className="siu-rv-sign">{signFor(line.kind)}</span>
                      <code className="siu-rv-code">{highlightLine(line.text)}</code>
                    </div>
                    {editorFor(anchor)}
                  </React.Fragment>
                );
              })}
          {isLarge && folded && (
            <div className="siu-rv-more">
              <button type="button" className="siu-rv-morebtn" onClick={onToggleLarge}>
                展开剩余 {remaining} 行
              </button>
            </div>
          )}
          {isLarge && !folded && (
            <div className="siu-rv-more">
              <button type="button" className="siu-rv-morebtn" onClick={onToggleLarge}>
                收起大 Diff（仅显示前 {LARGE_DIFF_HEAD} 行）
              </button>
            </div>
          )}
        </div>
      </div>
    </div>
  );
}

function PlainCode({ text }: { text: string }) {
  const lines = useMemo(() => {
    const normalized = text.replace(/\r\n?/g, '\n');
    const raw = normalized.split('\n');
    if (raw.length > 0 && raw[raw.length - 1] === '') raw.pop();
    return raw;
  }, [text]);
  return (
    <div className="siu-review-preview" tabIndex={0}>
      <div className="siu-review-rows">
        {lines.map((line, index) => (
          <div className="siu-rv-line" key={index}>
            <span className="siu-rv-ln is-plain">{index + 1}</span>
            <code className="siu-rv-code">{line.length > 0 ? line : ' '}</code>
          </div>
        ))}
      </div>
    </div>
  );
}

export function ReviewDiffPanel({
  diff,
  error,
  onReload,
  allFiles,
  allFilesLoading,
  allFilesError,
  onRequestAllFiles,
  onOpenFile,
}: ReviewDiffPanelProps) {
  const files = useMemo(() => diff?.files ?? [], [diff]);
  const totalAdd = useMemo(() => files.reduce((sum, f) => sum + (f.additions || 0), 0), [files]);
  const totalDel = useMemo(() => files.reduce((sum, f) => sum + (f.deletions || 0), 0), [files]);

  const [scope, setScope] = useState<FileScope>('changes');
  const [layout, setLayout] = useState<ReviewLayout>('focus');
  const [diffStyle, setDiffStyle] = useState<DiffStyle>('unified');
  const [selectedPath, setSelectedPath] = useState<string | null>(null);
  const [expandedPaths, setExpandedPaths] = useState<Set<string>>(new Set());
  const [expandedLarge, setExpandedLarge] = useState<Set<string>>(new Set());
  const [allSelectedPath, setAllSelectedPath] = useState<string | null>(null);
  const [copyState, setCopyState] = useState<{ path: string; ok: boolean } | null>(null);
  const [comment, setComment] = useState<LineComment | null>(null);
  const copyTimerRef = useRef<number | null>(null);

  useEffect(() => {
    return () => {
      if (copyTimerRef.current !== null) window.clearTimeout(copyTimerRef.current);
    };
  }, []);

  // Keep the focused file valid and default to the heaviest change.
  useEffect(() => {
    if (files.length === 0) {
      setSelectedPath(null);
      setExpandedPaths(new Set());
      setComment(null);
      return;
    }
    setSelectedPath((prev) => {
      if (prev && files.some((f) => f.path === prev)) return prev;
      let best = files[0];
      let bestScore = (best.additions || 0) + (best.deletions || 0);
      for (const f of files) {
        const score = (f.additions || 0) + (f.deletions || 0);
        if (score > bestScore) {
          best = f;
          bestScore = score;
        }
      }
      return best.path;
    });
    setExpandedPaths((prev) => {
      if (prev.size === 0) return prev;
      const next = new Set<string>();
      for (const f of files) if (prev.has(f.path)) next.add(f.path);
      return next.size === prev.size ? prev : next;
    });
    setComment((prev) => (prev && files.some((f) => f.path === prev.path) ? prev : null));
  }, [files]);

  useEffect(() => {
    if (!allFiles || allFiles.length === 0) {
      setAllSelectedPath(null);
      return;
    }
    setAllSelectedPath((prev) =>
      prev && allFiles.some((f) => f.path === prev) ? prev : allFiles[0].path,
    );
  }, [allFiles]);

  const allExpanded = files.length > 0 && files.every((f) => expandedPaths.has(f.path));

  const switchScope = (next: FileScope) => {
    setScope(next);
    if (next === 'all' && allFiles === null && !allFilesLoading) onRequestAllFiles();
  };

  const handleRefresh = () => {
    if (scope === 'all') onRequestAllFiles();
    else onReload();
  };

  const handleExpandToggle = () => {
    if (layout === 'focus') {
      setLayout('all');
      setExpandedPaths(new Set(files.map((f) => f.path)));
      return;
    }
    if (allExpanded) {
      setExpandedPaths(new Set());
    } else {
      setExpandedPaths(new Set(files.map((f) => f.path)));
    }
  };

  const toggleAccordion = (path: string) => {
    setSelectedPath(path);
    setExpandedPaths((prev) => {
      const next = new Set(prev);
      if (next.has(path)) next.delete(path);
      else next.add(path);
      return next;
    });
  };

  const toggleLarge = (path: string) => {
    setExpandedLarge((prev) => {
      const next = new Set(prev);
      if (next.has(path)) next.delete(path);
      else next.add(path);
      return next;
    });
  };

  const copyFilePath = async (path: string) => {
    const ok = await copyText(path);
    setCopyState({ path, ok });
    if (copyTimerRef.current !== null) window.clearTimeout(copyTimerRef.current);
    copyTimerRef.current = window.setTimeout(() => {
      setCopyState(null);
      copyTimerRef.current = null;
    }, 1800);
  };

  const toggleComment = (path: string, anchor: string, lineNo: number) => {
    setComment((prev) => {
      if (prev && prev.path === path && prev.anchor === anchor) return null;
      return { path, anchor, lineNo, text: '', status: 'idle' };
    });
  };

  const commentText = (text: string) => {
    setComment((prev) => (prev ? { ...prev, text, status: 'idle' } : prev));
  };

  const submitComment = async () => {
    if (!comment) return;
    const body = comment.text.trim();
    if (!body) return;
    const ok = await copyText(`${comment.path}:${comment.lineNo}\n${body}`);
    setComment((prev) => (prev ? { ...prev, status: ok ? 'copied' : 'error' } : prev));
  };

  const copyFeedback = (path: string) => {
    if (!copyState || copyState.path !== path) return null;
    return (
      <span className={cx('siu-review-copied', !copyState.ok && 'is-err')} role="status">
        {copyState.ok ? '已复制路径' : '复制失败'}
      </span>
    );
  };

  const renderFileBar = (file: DiffFile | ContextFile, additions?: number, deletions?: number) => (
    <div className="siu-review-filebar">
      <span className="siu-review-fullpath" title={file.path}>
        {file.path}
      </span>
      {copyFeedback(file.path)}
      <div className="siu-review-filebar-actions">
        {typeof additions === 'number' && typeof deletions === 'number' && (
          <span className="siu-review-stat" aria-label={`新增 ${additions} 行，删除 ${deletions} 行`}>
            <span className="is-add">+{additions}</span>
            <span className="is-del">-{deletions}</span>
          </span>
        )}
        <button
          type="button"
          className="siu-rv-tool"
          aria-label={`复制 ${file.path} 路径`}
          title="复制路径"
          onClick={() => void copyFilePath(file.path)}
        >
          {copyState?.path === file.path && copyState.ok ? <CheckIcon /> : <CopyIcon />}
        </button>
        {onOpenFile && (
          <button
            type="button"
            className="siu-rv-tool"
            aria-label={`打开 ${file.path}`}
            title="打开文件"
            onClick={() => onOpenFile(file.path)}
          >
            <FileIcon />
          </button>
        )}
      </div>
    </div>
  );

  const renderEmptyChanges = () => (
    <div className="siu-review-empty">
      <span className="siu-review-empty-icon">
        <EmptyDiffIcon />
      </span>
      <div className="siu-review-empty-title">当前分支与 master 无差异</div>
      <div className="siu-review-empty-desc">点击上方「变更」查看最新代码修改</div>
      <button type="button" className="siu-rv-morebtn" onClick={onReload}>
        刷新 Diff
      </button>
    </div>
  );

  const renderChanges = () => {
    if (!diff && error) {
      return (
        <div className="siu-rp-state">
          <span>{error}</span>
          <button type="button" className="siu-btn siu-btn-sm" onClick={onReload}>
            重试
          </button>
        </div>
      );
    }
    if (!diff) {
      return <div className="siu-rp-state">加载 Diff 中…</div>;
    }
    if (files.length === 0) {
      return renderEmptyChanges();
    }
    const selected = files.find((f) => f.path === selectedPath) ?? files[0];

    return (
      <>
        {error && (
          <div className="siu-review-error" role="alert">
            <span>{error}</span>
            <button type="button" className="siu-rv-morebtn" onClick={onReload}>
              重试
            </button>
          </div>
        )}
        {layout === 'focus' ? (
          <>
            <div className="siu-review-filelist" role="group" aria-label="变更文件列表">
              {files.map((file) => {
                const active = file.path === selected.path;
                return (
                  <button
                    type="button"
                    key={file.path}
                    className={cx('siu-review-filerow', active && 'is-selected')}
                    aria-pressed={active}
                    title={file.path}
                    onClick={() => setSelectedPath(file.path)}
                  >
                    {statusBadge(file.status)}
                    <span className="siu-review-filerow-path">{middleEllipsis(file.path)}</span>
                    <span className="siu-review-stat">
                      <span className="is-add">+{file.additions}</span>
                      <span className="is-del">-{file.deletions}</span>
                    </span>
                  </button>
                );
              })}
            </div>
            <div className="siu-review-fileview">
              {renderFileBar(selected, selected.additions, selected.deletions)}
              <FileDiffView
                file={selected}
                diffStyle={diffStyle}
                largeOpen={expandedLarge.has(selected.path)}
                onToggleLarge={() => toggleLarge(selected.path)}
                comment={comment}
                onToggleComment={(anchor, lineNo) => toggleComment(selected.path, anchor, lineNo)}
                onCommentText={commentText}
                onSubmitComment={() => void submitComment()}
                onCloseComment={() => setComment(null)}
              />
            </div>
          </>
        ) : (
          <div className="siu-review-acc">
            {files.map((file) => {
              const open = expandedPaths.has(file.path);
              return (
                <section className="siu-review-acc-item" key={file.path}>
                  <button
                    type="button"
                    className={cx('siu-review-filerow', 'siu-review-acc-head', open && 'is-open')}
                    aria-expanded={open}
                    onClick={() => toggleAccordion(file.path)}
                  >
                    <ChevronIcon open={open} />
                    {statusBadge(file.status)}
                    <span className="siu-review-filerow-path">{middleEllipsis(file.path)}</span>
                    <span className="siu-review-stat">
                      <span className="is-add">+{file.additions}</span>
                      <span className="is-del">-{file.deletions}</span>
                    </span>
                  </button>
                  {open && (
                    <div className="siu-review-fileview is-nested">
                      {renderFileBar(file, file.additions, file.deletions)}
                      <FileDiffView
                        file={file}
                        diffStyle={diffStyle}
                        largeOpen={expandedLarge.has(file.path)}
                        onToggleLarge={() => toggleLarge(file.path)}
                        comment={comment}
                        onToggleComment={(anchor, lineNo) => toggleComment(file.path, anchor, lineNo)}
                        onCommentText={commentText}
                        onSubmitComment={() => void submitComment()}
                        onCloseComment={() => setComment(null)}
                      />
                    </div>
                  )}
                </section>
              );
            })}
          </div>
        )}
      </>
    );
  };

  const renderAllFiles = () => {
    if (allFiles === null) {
      if (allFilesError && !allFilesLoading) {
        return (
          <div className="siu-rp-state">
            <span>{allFilesError}</span>
            <button type="button" className="siu-btn siu-btn-sm" onClick={onRequestAllFiles}>
              重试
            </button>
          </div>
        );
      }
      return <div className="siu-rp-state">加载项目文件中…</div>;
    }
    if (allFiles.length === 0) {
      return (
        <div className="siu-review-empty">
          <span className="siu-review-empty-icon">
            <EmptyDiffIcon />
          </span>
          <div className="siu-review-empty-title">项目暂未登记文件</div>
          <div className="siu-review-empty-desc">在 Context 中添加项目文件后，这里会显示可浏览的内容</div>
        </div>
      );
    }
    const selected = allFiles.find((f) => f.path === allSelectedPath) ?? allFiles[0];
    return (
      <>
        <div className="siu-review-filelist" role="group" aria-label="项目文件列表">
          {allFiles.map((file) => {
            const active = file.path === selected.path;
            return (
              <button
                type="button"
                key={file.path}
                className={cx('siu-review-filerow', active && 'is-selected')}
                aria-pressed={active}
                title={file.path}
                onClick={() => setAllSelectedPath(file.path)}
              >
                <span className="siu-review-filerow-icon">
                  <FileIcon />
                </span>
                <span className="siu-review-filerow-path">{middleEllipsis(file.path)}</span>
                {typeof file.size === 'number' && file.size > 0 && (
                  <span className="siu-review-filesize">{fileSize(file.size)}</span>
                )}
              </button>
            );
          })}
        </div>
        <div className="siu-review-fileview">
          {renderFileBar(selected)}
          {selected.preview ? (
            <PlainCode text={selected.preview} />
          ) : (
            <div className="siu-review-preview-empty">
              <div className="siu-review-empty-desc">该文件暂无预览内容</div>
              {onOpenFile && (
                <button
                  type="button"
                  className="siu-rv-morebtn"
                  onClick={() => onOpenFile(selected.path)}
                >
                  打开文件
                </button>
              )}
            </div>
          )}
        </div>
      </>
    );
  };

  const count = scope === 'changes' ? files.length : (allFiles?.length ?? 0);
  const expandLabel = layout === 'focus' || !allExpanded ? '全部展开' : '全部收起';

  return (
    <div className="siu-review">
      <div className="siu-review-head">
        <div className="siu-review-headline">
          <span className="siu-review-title">Diff</span>
          <span className="siu-review-count">· {count} 个文件</span>
          {scope === 'changes' && files.length > 0 && (
            <span className="siu-review-totals" aria-label={`新增 ${totalAdd} 行，删除 ${totalDel} 行`}>
              <span className="is-add">+{totalAdd}</span>
              <span className="is-del">-{totalDel}</span>
            </span>
          )}
        </div>
        <button
          type="button"
          className="siu-rv-tool"
          aria-label={scope === 'all' ? '刷新项目文件' : '刷新 Diff'}
          title={scope === 'all' ? '刷新项目文件' : '刷新 Diff'}
          onClick={handleRefresh}
        >
          <RefreshIcon />
        </button>
      </div>
      <div className="siu-review-bar">
        <div className="siu-review-seg" role="tablist" aria-label="文件范围">
          <button
            type="button"
            role="tab"
            aria-selected={scope === 'changes'}
            className={cx('siu-review-segbtn', scope === 'changes' && 'is-active')}
            onClick={() => switchScope('changes')}
          >
            变更
          </button>
          <button
            type="button"
            role="tab"
            aria-selected={scope === 'all'}
            className={cx('siu-review-segbtn', scope === 'all' && 'is-active')}
            onClick={() => switchScope('all')}
          >
            全部文件
          </button>
        </div>
        {scope === 'changes' && files.length > 0 && (
          <div className="siu-review-tools">
            <button
              type="button"
              className={cx('siu-rv-tool', diffStyle === 'unified' && 'is-active')}
              aria-label="统一视图"
              aria-pressed={diffStyle === 'unified'}
              title="统一视图"
              onClick={() => {
                setDiffStyle('unified');
                setComment(null);
              }}
            >
              <UnifiedIcon />
            </button>
            <button
              type="button"
              className={cx('siu-rv-tool', diffStyle === 'split' && 'is-active')}
              aria-label="分栏对比"
              aria-pressed={diffStyle === 'split'}
              title="分栏对比"
              onClick={() => {
                setDiffStyle('split');
                setComment(null);
              }}
            >
              <SplitIcon />
            </button>
            <button
              type="button"
              className={cx('siu-rv-tool', layout === 'focus' && 'is-active')}
              aria-label="单文件聚焦"
              aria-pressed={layout === 'focus'}
              title="单文件聚焦"
              onClick={() => setLayout('focus')}
            >
              <FocusIcon />
            </button>
            <button
              type="button"
              className={cx('siu-rv-tool', layout === 'all' && 'is-active')}
              aria-label={expandLabel}
              aria-pressed={layout === 'all'}
              title={expandLabel}
              onClick={handleExpandToggle}
            >
              {expandLabel === '全部展开' ? <ExpandAllIcon /> : <CollapseAllIcon />}
            </button>
          </div>
        )}
      </div>
      {scope === 'changes' && diff?.branch && (
        <div className="siu-review-branch">
          <BranchIcon />
          <span className="siu-review-branch-name" title={diff.branch}>
            {diff.branch || '未知分支'}
          </span>
          <span className="siu-review-branch-meta">
            <span className={(diff.ahead ?? 0) > 0 ? 'is-ahead' : ''}>↑ {diff.ahead ?? 0}</span>
            <span className={(diff.behind ?? 0) > 0 ? 'is-behind' : ''}>↓ {diff.behind ?? 0}</span>
          </span>
        </div>
      )}
      {scope === 'changes' ? renderChanges() : renderAllFiles()}
    </div>
  );
}

export default ReviewDiffPanel;
