import * as React from 'react';
import {
  detectLanguage,
  highlightCode,
  type CodeLanguage,
  type HighlightedLine,
} from './codeHighlight';
// @ts-ignore -- CSS side-effect import; this branch is limited to the scoped file list.
import './FileViewerModal.css';

export interface FileViewerModalProps {
  open: boolean;
  onClose: () => void;
  projectId: string;
  filePath: string | null;
  readOnly?: boolean;
  onSave?: (path: string, content: string) => Promise<{ ok: boolean; error?: string }>;
}

interface ReadFileResult {
  content: string;
  truncated: boolean;
  binary: boolean;
  totalLines?: number;
}

interface Notice {
  kind: 'ok' | 'error' | 'info';
  text: string;
}

type ConfirmAction = 'close' | 'view' | null;

async function callApi(method: string, body: Record<string, unknown>): Promise<unknown> {
  const res = await fetch('/api/' + method, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  });
  if (!res.ok) throw new Error(`HTTP ${res.status}`);
  const raw = await res.text();
  if (!raw) return '';
  try {
    return JSON.parse(raw);
  } catch {
    return raw;
  }
}

function parseReadFileResponse(res: unknown): ReadFileResult {
  if (typeof res === 'string') {
    return { content: res, truncated: false, binary: false };
  }
  let obj: Record<string, unknown> = {};
  if (res && typeof res === 'object') {
    obj = res as Record<string, unknown>;
    if (
      obj.content === undefined &&
      obj.Content === undefined &&
      obj.text === undefined &&
      obj.Text === undefined &&
      obj.data &&
      typeof obj.data === 'object'
    ) {
      obj = obj.data as Record<string, unknown>;
    }
  }
  const rawContent = obj.content ?? obj.Content ?? obj.text ?? obj.Text;
  const content = typeof rawContent === 'string' ? rawContent : '';
  const truncated = Boolean(obj.truncated ?? obj.Truncated ?? false);
  const binary = Boolean(obj.binary ?? obj.Binary ?? false);
  const rawLines = obj.totalLines ?? obj.TotalLines ?? obj.total_lines;
  const totalLines =
    typeof rawLines === 'number' && Number.isFinite(rawLines) && rawLines >= 0
      ? rawLines
      : undefined;
  return { content, truncated, binary, totalLines };
}

async function writeFileViaApi(
  projectId: string,
  filePath: string,
  content: string,
): Promise<{ ok: boolean; error?: string }> {
  let res: Response;
  try {
    res = await fetch('/api/writeFile', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ projectId, path: filePath, content }),
    });
  } catch {
    return { ok: false, error: '后端保存接口未开启' };
  }
  if (res.status === 404 || res.status === 405 || res.status === 501) {
    return { ok: false, error: '后端保存接口未开启' };
  }
  if (!res.ok) {
    return { ok: false, error: `保存请求失败（HTTP ${res.status}）` };
  }
  const raw = await res.text();
  if (!raw) return { ok: true };
  let parsed: unknown;
  try {
    parsed = JSON.parse(raw);
  } catch {
    return { ok: true };
  }
  if (parsed && typeof parsed === 'object') {
    const obj = parsed as Record<string, unknown>;
    if (obj.ok === false || obj.Ok === false) {
      const err = obj.error ?? obj.Error;
      return { ok: false, error: typeof err === 'string' ? err : '保存失败' };
    }
    if (
      typeof obj.error === 'string' &&
      obj.error &&
      obj.ok !== true &&
      obj.Ok !== true
    ) {
      return { ok: false, error: obj.error };
    }
  }
  return { ok: true };
}

function formatChars(n: number): string {
  return `${n.toLocaleString('en-US')} 字符`;
}

export function FileViewerModal({
  open,
  onClose,
  projectId,
  filePath,
  readOnly = false,
  onSave,
}: FileViewerModalProps) {
  const [loading, setLoading] = React.useState(false);
  const [loadError, setLoadError] = React.useState<string | null>(null);
  const [binary, setBinary] = React.useState(false);
  const [truncated, setTruncated] = React.useState(false);
  const [content, setContent] = React.useState('');
  const [draft, setDraft] = React.useState('');
  const [original, setOriginal] = React.useState('');
  const [totalLines, setTotalLines] = React.useState<number | undefined>(undefined);
  const [mode, setMode] = React.useState<'view' | 'edit'>('view');
  const [wrap, setWrap] = React.useState(false);
  const [saving, setSaving] = React.useState(false);
  const [notice, setNotice] = React.useState<Notice | null>(null);
  const [confirmAction, setConfirmAction] = React.useState<ConfirmAction>(null);
  const [reloadTick, setReloadTick] = React.useState(0);

  const textareaRef = React.useRef<HTMLTextAreaElement | null>(null);
  const gutterRef = React.useRef<HTMLDivElement | null>(null);

  const dirty = draft !== original;

  // Load file whenever the modal opens or the target file changes.
  React.useEffect(() => {
    if (!open || !filePath) return;
    let cancelled = false;
    setLoading(true);
    setLoadError(null);
    setBinary(false);
    setTruncated(false);
    setContent('');
    setDraft('');
    setOriginal('');
    setTotalLines(undefined);
    setMode('view');
    setNotice(null);
    setConfirmAction(null);

    (async () => {
      try {
        const res = await callApi('readFile', { projectId, path: filePath });
        if (cancelled) return;
        const parsed = parseReadFileResponse(res);
        setContent(parsed.content);
        setDraft(parsed.content);
        setOriginal(parsed.content);
        setTruncated(parsed.truncated);
        setBinary(parsed.binary);
        setTotalLines(parsed.totalLines);
      } catch (err) {
        if (cancelled) return;
        setLoadError(err instanceof Error ? err.message : '读取文件失败');
      } finally {
        if (!cancelled) setLoading(false);
      }
    })();

    return () => {
      cancelled = true;
    };
  }, [open, projectId, filePath, reloadTick]);

  // Auto-clear transient notices.
  React.useEffect(() => {
    if (!notice) return;
    const timer = window.setTimeout(() => setNotice(null), 3200);
    return () => window.clearTimeout(timer);
  }, [notice]);

  // Focus editor when switching into edit mode.
  React.useEffect(() => {
    if (open && mode === 'edit') {
      const ta = textareaRef.current;
      if (ta) ta.focus();
    }
  }, [open, mode]);

  const requestClose = React.useCallback(() => {
    if (mode === 'edit' && draft !== original) {
      setConfirmAction('close');
      return;
    }
    onClose();
  }, [mode, draft, original, onClose]);

  const handleDiscardAndClose = () => {
    setConfirmAction(null);
    setDraft(original);
    setMode('view');
    onClose();
  };

  const handleDiscardAndView = () => {
    setConfirmAction(null);
    setDraft(original);
    setMode('view');
  };

  const handleToggleMode = () => {
    if (readOnly || loading || binary || loadError) return;
    if (mode === 'view') {
      setDraft(content);
      setMode('edit');
      setNotice(null);
    } else if (dirty) {
      setConfirmAction('view');
    } else {
      setMode('view');
    }
  };

  const handleDiscardChanges = () => {
    setDraft(original);
    setMode('view');
    setNotice({ kind: 'info', text: '已放弃更改' });
  };

  const handleSave = React.useCallback(async () => {
    if (!filePath || saving) return;
    setSaving(true);
    setNotice(null);
    try {
      let result: { ok: boolean; error?: string };
      if (onSave) {
        result = await onSave(filePath, draft);
      } else {
        result = await writeFileViaApi(projectId, filePath, draft);
      }
      if (result && result.ok) {
        setContent(draft);
        setOriginal(draft);
        setMode('view');
        setNotice({ kind: 'ok', text: '已保存' });
      } else {
        setNotice({
          kind: 'error',
          text: `保存失败：${result?.error || '未知错误'}`,
        });
      }
    } catch (err) {
      setNotice({
        kind: 'error',
        text: `保存失败：${err instanceof Error ? err.message : '未知错误'}`,
      });
    } finally {
      setSaving(false);
    }
  }, [filePath, saving, onSave, draft, projectId]);

  // Keyboard shortcuts: Esc closes (confirming unsaved edits), Ctrl/Cmd+S saves.
  React.useEffect(() => {
    if (!open) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.preventDefault();
        if (confirmAction) {
          setConfirmAction(null);
          return;
        }
        requestClose();
        return;
      }
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 's') {
        if (mode === 'edit') {
          e.preventDefault();
          void handleSave();
        }
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [open, mode, confirmAction, requestClose, handleSave]);

  const activeText = mode === 'edit' ? draft : content;
  const language: CodeLanguage = React.useMemo(
    () => detectLanguage(filePath || ''),
    [filePath],
  );
  const highlighted: HighlightedLine[] = React.useMemo(
    () => highlightCode(content, language),
    [content, language],
  );
  const draftLineCount = React.useMemo(() => draft.split('\n').length, [draft]);
  const lineCount =
    mode === 'edit'
      ? draftLineCount
      : totalLines !== undefined
        ? totalLines
        : content.split('\n').length;
  const gutterDigits = Math.max(2, String(Math.max(lineCount, 1)).length);
  const breadcrumbParts = (filePath || '').split(/[\\/]+/).filter(Boolean);
  const fileName = breadcrumbParts[breadcrumbParts.length - 1] || filePath || '文件';

  const handleCopyAll = async () => {
    try {
      if (navigator.clipboard && navigator.clipboard.writeText) {
        await navigator.clipboard.writeText(activeText);
      } else {
        throw new Error('clipboard unavailable');
      }
      setNotice({ kind: 'ok', text: '已复制全部内容' });
    } catch {
      try {
        const ta = document.createElement('textarea');
        ta.value = activeText;
        ta.style.position = 'fixed';
        ta.style.opacity = '0';
        document.body.appendChild(ta);
        ta.select();
        document.execCommand('copy');
        document.body.removeChild(ta);
        setNotice({ kind: 'ok', text: '已复制全部内容' });
      } catch {
        setNotice({ kind: 'error', text: '复制失败，请手动选择文本' });
      }
    }
  };

  const handleDownload = () => {
    const blob = new Blob([activeText], { type: 'text/plain;charset=utf-8' });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    const name = (filePath || 'file.txt').split(/[\\/]/).pop() || 'file.txt';
    a.href = url;
    a.download = name;
    a.style.display = 'none';
    document.body.appendChild(a);
    a.click();
    document.body.removeChild(a);
    window.setTimeout(() => URL.revokeObjectURL(url), 0);
    setNotice({ kind: 'info', text: `已开始下载 ${name}` });
  };

  const syncGutterScroll = () => {
    const ta = textareaRef.current;
    const g = gutterRef.current;
    if (ta && g) g.scrollTop = ta.scrollTop;
  };

  if (!open || !filePath) return null;

  const blocked = loading || !!loadError || binary;

  return (
    <div
      className="fv-overlay"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget) requestClose();
      }}
    >
      <div
        className="fv-modal"
        role="dialog"
        aria-modal="true"
        aria-label={`文件预览 ${filePath}`}
        onMouseDown={(e) => e.stopPropagation()}
      >
        <header className="fv-header">
          <div className="fv-header-info">
            <div className="fv-breadcrumb" title={filePath}>
              <span className="fv-file-icon" aria-hidden="true">
                {'</>'}
              </span>
              {breadcrumbParts.map((part, idx) => (
                <React.Fragment key={`${part}-${idx}`}>
                  {idx > 0 && (
                    <span className="fv-crumb-sep" aria-hidden="true">
                      /
                    </span>
                  )}
                  <span
                    className={
                      idx === breadcrumbParts.length - 1
                        ? 'fv-crumb fv-crumb-last'
                        : 'fv-crumb'
                    }
                  >
                    {part}
                  </span>
                </React.Fragment>
              ))}
            </div>
            <div className="fv-meta">
              {binary ? (
                <span>二进制文件</span>
              ) : (
                <>
                  <span>{lineCount.toLocaleString('en-US')} 行</span>
                  <span className="fv-meta-dot" aria-hidden="true">
                    ·
                  </span>
                  <span>UTF-8</span>
                  <span className="fv-meta-dot" aria-hidden="true">
                    ·
                  </span>
                  <span>{formatChars(activeText.length)}</span>
                  {mode === 'edit' && <span className="fv-edit-badge">编辑中</span>}
                  {readOnly && <span className="fv-readonly-badge">只读</span>}
                </>
              )}
            </div>
          </div>

          <div className="fv-actions">
            {mode === 'edit' && (
              <>
                <button
                  type="button"
                  className="fv-btn fv-btn-primary"
                  onClick={() => void handleSave()}
                  disabled={saving || !dirty}
                  title="保存 (Ctrl+S / Cmd+S)"
                >
                  {saving ? '保存中…' : '保存'}
                </button>
                <button
                  type="button"
                  className="fv-btn"
                  onClick={handleDiscardChanges}
                  disabled={saving}
                  title="放弃未保存更改"
                >
                  放弃更改
                </button>
              </>
            )}
            <button
              type="button"
              className="fv-btn"
              onClick={handleToggleMode}
              disabled={blocked || readOnly}
              aria-pressed={mode === 'edit'}
              title={readOnly ? '只读模式' : mode === 'view' ? '编辑文件' : '切换为只读预览'}
            >
              {readOnly ? '只读' : mode === 'view' ? '编辑' : '只读预览'}
            </button>
            {mode === 'view' && (
              <button
                type="button"
                className={`fv-btn${wrap ? ' is-active' : ''}`}
                onClick={() => setWrap((v) => !v)}
                aria-pressed={wrap}
                title="切换自动换行"
              >
                {wrap ? '不换行' : '自动换行'}
              </button>
            )}
            <button
              type="button"
              className="fv-btn"
              onClick={() => void handleCopyAll()}
              disabled={blocked}
              title="复制全部内容"
            >
              复制全部
            </button>
            <button
              type="button"
              className="fv-btn"
              onClick={handleDownload}
              disabled={blocked}
              title="下载文件"
            >
              下载
            </button>
            <button
              type="button"
              className="fv-btn fv-btn-close"
              onClick={requestClose}
              aria-label="关闭文件预览"
              title="关闭"
            >
              ✕
            </button>
          </div>
        </header>

        {truncated && !binary && (
          <div className="fv-banner fv-banner-warn" role="status">
            文件较大，仅显示前 256KB
          </div>
        )}
        {notice && (
          <div className={`fv-banner fv-banner-${notice.kind}`} role="status">
            {notice.text}
          </div>
        )}

        <div className="fv-body">
          {loading && (
            <div className="fv-state-card">
              <span className="fv-spinner" aria-hidden="true" />
              <div className="fv-state-title">正在读取文件…</div>
              <div className="fv-state-sub">{filePath}</div>
            </div>
          )}

          {!loading && loadError && (
            <div className="fv-state-card fv-state-error">
              <div className="fv-state-icon" aria-hidden="true">
                !
              </div>
              <div className="fv-state-title">无法读取文件</div>
              <div className="fv-state-sub">{loadError}</div>
              <button
                type="button"
                className="fv-btn fv-btn-primary"
                onClick={() => setReloadTick((v) => v + 1)}
              >
                重试
              </button>
            </div>
          )}

          {!loading && !loadError && binary && (
            <div className="fv-state-card">
              <div className="fv-state-icon" aria-hidden="true">
                ⛁
              </div>
              <div className="fv-state-title">二进制文件不支持预览</div>
              <div className="fv-state-sub">
                该文件不是 UTF-8 文本，无法以代码形式显示。
              </div>
            </div>
          )}

          {!loading && !loadError && !binary && mode === 'view' && (
            <div className="fv-code-scroll" data-wrap={wrap ? 'true' : 'false'}>
              <div className={`fv-code-table${wrap ? ' is-wrap' : ''}`}>
                {highlighted.map((line) => (
                  <div className="fv-code-row" key={line.number}>
                    <span
                      className="fv-lineno"
                      style={{ width: `${gutterDigits + 2}ch` }}
                      aria-hidden="true"
                    >
                      {line.number}
                    </span>
                    <code className="fv-line">
                      {line.tokens.map((token, idx) => (
                        <span
                          key={idx}
                          className={`fv-tok fv-tok-${token.kind}`}
                        >
                          {token.text}
                        </span>
                      ))}
                    </code>
                  </div>
                ))}
              </div>
            </div>
          )}

          {!loading && !loadError && !binary && mode === 'edit' && (
            <div className="fv-edit-wrap">
              <div
                className="fv-edit-gutter"
                ref={gutterRef}
                aria-hidden="true"
              >
                <div className="fv-edit-gutter-inner">
                  {Array.from({ length: draftLineCount }, (_, idx) => (
                    <div
                      className="fv-edit-lineno"
                      key={idx}
                      style={{ width: `${gutterDigits + 2}ch` }}
                    >
                      {idx + 1}
                    </div>
                  ))}
                </div>
              </div>
              <textarea
                ref={textareaRef}
                className="fv-textarea"
                value={draft}
                onChange={(e) => {
                  setDraft(e.target.value);
                  window.requestAnimationFrame(syncGutterScroll);
                }}
                onScroll={syncGutterScroll}
                onKeyDown={(e) => {
                  if (e.key === 'Tab' && !e.shiftKey) {
                    e.preventDefault();
                    const ta = e.currentTarget;
                    const start = ta.selectionStart;
                    const end = ta.selectionEnd;
                    const next = draft.slice(0, start) + '  ' + draft.slice(end);
                    setDraft(next);
                    window.requestAnimationFrame(() => {
                      ta.selectionStart = ta.selectionEnd = start + 2;
                      syncGutterScroll();
                    });
                  }
                }}
                spellCheck={false}
                autoComplete="off"
                autoCapitalize="off"
                wrap="off"
                aria-label={`编辑 ${filePath}`}
              />
            </div>
          )}
        </div>

        {confirmAction && (
          <div className="fv-confirm-backdrop">
            <div
              className="fv-confirm"
              role="alertdialog"
              aria-modal="true"
              aria-label="放弃未保存的修改？"
            >
              <div className="fv-confirm-icon" aria-hidden="true">
                !
              </div>
              <div className="fv-confirm-title">放弃未保存的修改？</div>
              <div className="fv-confirm-sub">
                对「{fileName}」的修改尚未保存。
              </div>
              <div className="fv-confirm-actions">
                <button
                  type="button"
                  className="fv-btn"
                  onClick={() => setConfirmAction(null)}
                >
                  继续编辑
                </button>
                <button
                  type="button"
                  className="fv-btn fv-btn-danger"
                  onClick={
                    confirmAction === 'close'
                      ? handleDiscardAndClose
                      : handleDiscardAndView
                  }
                >
                  放弃修改
                </button>
              </div>
            </div>
          </div>
        )}
      </div>
    </div>
  );
}

export default FileViewerModal;
