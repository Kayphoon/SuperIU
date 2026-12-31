import * as React from 'react';
import type { ApiBridge } from '../../api/types';
import { isPageHidden, subscribePageLifecycle } from '../../lib/visibility';
// @ts-ignore -- CSS side-effect import; this branch is restricted to the files listed in the task.
import './terminal.css';

/* ------------------------------------------------------------------ */
/* ANSI parser (pure, exported for tests / reuse)                      */
/* ------------------------------------------------------------------ */

export interface AnsiStyle {
  color?: string;
  backgroundColor?: string;
  bold?: boolean;
}

export interface AnsiSpan {
  text: string;
  style: AnsiStyle;
}

export type AnsiLine = AnsiSpan[];

const NORMAL_COLORS = [
  '#3f3f46', // 30 black
  '#e06c75', // 31 red
  '#98c379', // 32 green
  '#e5c07b', // 33 yellow
  '#61afef', // 34 blue
  '#c678dd', // 35 magenta
  '#56b6c2', // 36 cyan
  '#d4d4d8', // 37 white
];

const BRIGHT_COLORS = [
  '#71717a', // 90 bright black
  '#ff7b86', // 91 bright red
  '#b5e890', // 92 bright green
  '#ffd68a', // 93 bright yellow
  '#7cc4ff', // 94 bright blue
  '#e29cf5', // 95 bright magenta
  '#7fdce8', // 96 bright cyan
  '#ffffff', // 97 bright white
];

function toHex(n: number): string {
  const v = Math.max(0, Math.min(255, Math.round(n)));
  return v.toString(16).padStart(2, '0');
}

function xterm256(n: number): string | undefined {
  if (!Number.isFinite(n) || n < 0 || n > 255) return undefined;
  if (n < 8) return NORMAL_COLORS[n];
  if (n < 16) return BRIGHT_COLORS[n - 8];
  if (n < 232) {
    const idx = n - 16;
    const r = Math.floor(idx / 36);
    const g = Math.floor((idx % 36) / 6);
    const b = idx % 6;
    const levels = [0, 95, 135, 175, 215, 255];
    return `#${toHex(levels[r])}${toHex(levels[g])}${toHex(levels[b])}`;
  }
  const gray = 8 + (n - 232) * 10;
  return `#${toHex(gray)}${toHex(gray)}${toHex(gray)}`;
}

function applySgr(prev: AnsiStyle, rawParams: string): AnsiStyle {
  const next: AnsiStyle = { ...prev };
  const params = rawParams === '' ? ['0'] : rawParams.split(';');
  for (let i = 0; i < params.length; i++) {
    const token = params[i];
    if (token === '') continue;
    const code = Number(token);
    if (!Number.isFinite(code)) continue;
    if (code === 0) {
      delete next.color;
      delete next.backgroundColor;
      delete next.bold;
    } else if (code === 1) {
      next.bold = true;
    } else if (code === 22) {
      delete next.bold;
    } else if (code === 39) {
      delete next.color;
    } else if (code === 49) {
      delete next.backgroundColor;
    } else if (code >= 30 && code <= 37) {
      next.color = NORMAL_COLORS[code - 30];
    } else if (code >= 90 && code <= 97) {
      next.color = BRIGHT_COLORS[code - 90];
    } else if (code >= 40 && code <= 47) {
      next.backgroundColor = NORMAL_COLORS[code - 40];
    } else if (code >= 100 && code <= 107) {
      next.backgroundColor = BRIGHT_COLORS[code - 100];
    } else if (code === 38 || code === 48) {
      const key = code === 38 ? 'color' : 'backgroundColor';
      const mode = Number(params[i + 1]);
      if (mode === 5) {
        const color = xterm256(Number(params[i + 2]));
        if (color) next[key] = color;
        i += 2;
      } else if (mode === 2) {
        const r = Number(params[i + 2]);
        const g = Number(params[i + 3]);
        const b = Number(params[i + 4]);
        if ([r, g, b].every(Number.isFinite)) {
          next[key] = `#${toHex(r)}${toHex(g)}${toHex(b)}`;
        }
        i += 4;
      }
    }
  }
  return next;
}

type SgrHandler = (params: string, final: string) => void;

// Consume a CSI sequence; `start` points just after the `[`.
function consumeCsi(src: string, start: number, onFinal: SgrHandler): number {
  let i = start;
  while (i < src.length) {
    const code = src.charCodeAt(i);
    if (code >= 0x40 && code <= 0x7e) {
      const params = src.slice(start, i);
      onFinal(params, src[i]);
      return i + 1;
    }
    // Parameter/intermediate bytes continue; anything else (e.g. newline) aborts the sequence.
    if (code < 0x20 || code > 0x3f) {
      return i;
    }
    i++;
  }
  return src.length;
}

// Consume an ESC-initiated sequence; `start` points at ESC.
function consumeEscape(src: string, start: number, onSgr: SgrHandler): number {
  const next = src[start + 1];
  if (next === undefined) return start + 1;
  if (next === '[') return consumeCsi(src, start + 2, onSgr);
  if (next === ']') {
    // OSC: terminated by BEL or ST (ESC \)
    let i = start + 2;
    while (i < src.length) {
      if (src[i] === '\x07') return i + 1;
      if (src[i] === '\x1b' && src[i + 1] === '\\') return i + 2;
      i++;
    }
    return src.length;
  }
  if (next === 'P' || next === '^' || next === '_') {
    let i = start + 2;
    while (i < src.length) {
      if (src[i] === '\x1b' && src[i + 1] === '\\') return i + 2;
      i++;
    }
    return src.length;
  }
  if (next === '(' || next === ')' || next === '#' || next === '%') {
    return Math.min(src.length, start + 3);
  }
  return Math.min(src.length, start + 2);
}

/**
 * Parse ANSI SGR-colored text into lines of styled spans.
 * Non-SGR control sequences (clear screen, cursor moves, hidden cursor, OSC titles,
 * etc.) are removed so no `←[` / ESC residue reaches the rendered screen.
 */
export function parseAnsi(input: string): AnsiLine[] {
  const src = typeof input === 'string' ? input : '';
  const lines: AnsiLine[] = [[]];
  let style: AnsiStyle = {};

  const pushText = (text: string) => {
    if (!text) return;
    const parts = text.split('\n');
    for (let p = 0; p < parts.length; p++) {
      if (p > 0) lines.push([]);
      const part = parts[p];
      if (part) lines[lines.length - 1].push({ text: part, style: { ...style } });
    }
  };

  const handleSgr = (params: string, final: string) => {
    if (final === 'm') style = applySgr(style, params);
  };

  let i = 0;
  while (i < src.length) {
    const ch = src[i];
    if (ch === '\x1b') {
      i = consumeEscape(src, i, handleSgr);
      continue;
    }
    if (ch === '\x9b') {
      // C1 CSI
      i = consumeCsi(src, i + 1, handleSgr);
      continue;
    }
    if (ch === '\u2190' && src[i + 1] === '[') {
      // Literal "←[" mojibake from an ESC rendered as an arrow.
      i = consumeCsi(src, i + 2, handleSgr);
      continue;
    }
    if (ch === '\r') {
      if (src[i + 1] === '\n') {
        i++;
        continue;
      }
      // Bare CR: emulate a progress-line overwrite by clearing the current line.
      lines[lines.length - 1] = [];
      i++;
      continue;
    }
    if (ch === '\x07' || ch === '\x08' || ch === '\x00') {
      i++;
      continue;
    }

    let j = i;
    while (j < src.length) {
      const c = src[j];
      if (
        c === '\x1b' ||
        c === '\x9b' ||
        c === '\r' ||
        c === '\x07' ||
        c === '\x08' ||
        c === '\x00' ||
        (c === '\u2190' && src[j + 1] === '[')
      ) {
        break;
      }
      j++;
    }
    if (j === i) {
      i++;
      continue;
    }
    pushText(src.slice(i, j));
    i = j;
  }

  return lines;
}

/** Remove all ANSI/control sequences and return plain screen text. */
export function stripAnsi(input: string): string {
  return parseAnsi(input)
    .map((line) => line.map((span) => span.text).join(''))
    .join('\n');
}

/* ------------------------------------------------------------------ */
/* API helpers                                                         */
/* ------------------------------------------------------------------ */

interface ApiResponseShape {
  text?: unknown;
  Text?: unknown;
  screen?: unknown;
  ok?: unknown;
}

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

function extractScreen(res: unknown): string {
  if (typeof res === 'string') return res;
  if (res && typeof res === 'object') {
    const obj = res as ApiResponseShape;
    if (typeof obj.text === 'string') return obj.text;
    if (typeof obj.Text === 'string') return obj.Text;
    if (typeof obj.screen === 'string') return obj.screen;
  }
  return '';
}

/* ------------------------------------------------------------------ */
/* Component                                                           */
/* ------------------------------------------------------------------ */

export interface TerminalDrawerProps {
  open: boolean;
  onClose: () => void;
  projectId: string;
  threadId?: string;
  title?: string;
  agent?: string;
  bridge?: ApiBridge;
  loadScreen?: (projectId: string, threadId?: string) => Promise<string>;
  placement?: 'bottom' | 'right';
  height?: number | string;
}

type FontSize = 11 | 12 | 13;

const FUNCTION_KEYS: Array<{ label: string; key: string; title: string }> = [
  { label: 'Enter', key: 'enter', title: '发送 Enter' },
  { label: 'Esc', key: 'escape', title: '发送 Esc' },
  { label: 'Ctrl+C', key: 'ctrl+c', title: '发送 Ctrl+C' },
  { label: '↑', key: 'up', title: '方向键上' },
  { label: '↓', key: 'down', title: '方向键下' },
];

const MIN_HEIGHT = 200;
const MAX_HEIGHT = 700;
const POLL_MS = 1500;

export function TerminalDrawer({
  open,
  onClose,
  projectId,
  threadId,
  title,
  agent,
  bridge,
  loadScreen,
  placement = 'bottom',
  height,
}: TerminalDrawerProps) {
  const [screen, setScreen] = React.useState('');
  const [autoFollow, setAutoFollow] = React.useState(true);
  const [fontSize, setFontSize] = React.useState<FontSize>(12);
  const [loading, setLoading] = React.useState(false);
  const [error, setError] = React.useState<string | null>(null);
  const [notice, setNotice] = React.useState<string | null>(null);
  const [input, setInput] = React.useState('');
  const [sending, setSending] = React.useState(false);
  const [isAtBottom, setIsAtBottom] = React.useState(true);
  const [dragHeight, setDragHeight] = React.useState<number | null>(null);

  const panelRef = React.useRef<HTMLElement | null>(null);
  const bodyRef = React.useRef<HTMLDivElement | null>(null);
  const atBottomRef = React.useRef(true);
  const nextReqIdRef = React.useRef(0);
  const lastAppliedSeqRef = React.useRef(0);
  const targetKey = `${projectId}:${threadId ?? ''}`;
  const currentTargetKeyRef = React.useRef(targetKey);
  currentTargetKeyRef.current = targetKey;
  const prevTargetKeyRef = React.useRef(targetKey);
  const loadScreenRef = React.useRef(loadScreen);
  loadScreenRef.current = loadScreen;

  const fetchScreen = React.useCallback(
    async (silent = false) => {
      if (!projectId || isPageHidden()) return;
      const requestTarget = `${projectId}:${threadId ?? ''}`;
      const reqId = ++nextReqIdRef.current;
      if (!silent) setLoading(true);
      try {
        let raw: unknown;
        if (loadScreenRef.current) {
          raw = await loadScreenRef.current(projectId, threadId);
        } else {
          raw = await callApi('getScreen', { projectId, threadId });
        }
        if (currentTargetKeyRef.current !== requestTarget || isPageHidden()) return;
        // Apply out-of-order responses by request id, not by "latest poll" so a
        // slow getScreen (> POLL_MS) still updates instead of being dropped.
        if (reqId <= lastAppliedSeqRef.current) return;
        lastAppliedSeqRef.current = reqId;
        setScreen(extractScreen(raw));
        setError(null);
      } catch (err) {
        if (currentTargetKeyRef.current !== requestTarget || isPageHidden()) return;
        if (reqId <= lastAppliedSeqRef.current) return;
        lastAppliedSeqRef.current = reqId;
        setError(err instanceof Error ? err.message : '无法获取终端画面');
      } finally {
        if (
          !silent &&
          currentTargetKeyRef.current === requestTarget &&
          reqId >= lastAppliedSeqRef.current &&
          !isPageHidden()
        ) {
          setLoading(false);
        }
      }
    },
    [projectId, threadId],
  );

  // Switching project/thread clears the draft and screen; stale in-flight
  // responses are rejected by the target-key check above.
  React.useEffect(() => {
    if (prevTargetKeyRef.current === targetKey) return;
    prevTargetKeyRef.current = targetKey;
    lastAppliedSeqRef.current = 0;
    setScreen('');
    setInput('');
    setError(null);
    setNotice(null);
    setLoading(false);
  }, [targetKey]);

  // Poll while open + auto-follow enabled; pause while hidden and resume on return.
  React.useEffect(() => {
    if (!open) return;
    void fetchScreen(false);
    if (!autoFollow) return;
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
        if (!isPageHidden()) void fetchScreen(true);
      }, POLL_MS);
    };
    const unsubLifecycle = subscribePageLifecycle((ev) => {
      if (ev.type === 'visibility') {
        if (ev.hidden) {
          stopTimer();
          nextReqIdRef.current += 1;
          lastAppliedSeqRef.current = nextReqIdRef.current;
        } else {
          void fetchScreen(false);
          startTimer();
        }
      } else if (ev.type === 'online' && !ev.hidden) {
        void fetchScreen(false);
      }
    });
    startTimer();
    return () => {
      stopTimer();
      unsubLifecycle();
    };
  }, [open, autoFollow, fetchScreen]);

  // Auto-scroll to the bottom on new content only while the user is already at the bottom.
  React.useEffect(() => {
    const el = bodyRef.current;
    if (!el) return;
    if (atBottomRef.current) {
      el.scrollTop = el.scrollHeight;
    }
  }, [screen, fontSize, open]);

  // Reset to bottom when reopened.
  React.useEffect(() => {
    if (!open) return;
    atBottomRef.current = true;
    setIsAtBottom(true);
    const el = bodyRef.current;
    if (el) el.scrollTop = el.scrollHeight;
  }, [open]);

  // Auto-clear transient notices.
  React.useEffect(() => {
    if (!notice) return;
    const timer = window.setTimeout(() => setNotice(null), 2600);
    return () => window.clearTimeout(timer);
  }, [notice]);

  const lines = React.useMemo(() => parseAnsi(screen), [screen]);

  const scrollToBottom = () => {
    const el = bodyRef.current;
    atBottomRef.current = true;
    setIsAtBottom(true);
    if (el) el.scrollTop = el.scrollHeight;
  };

  const handleScroll = () => {
    const el = bodyRef.current;
    if (!el) return;
    const nearBottom = el.scrollHeight - el.scrollTop - el.clientHeight < 28;
    atBottomRef.current = nearBottom;
    setIsAtBottom(nearBottom);
  };

  const handleCopyAll = async () => {
    const text = stripAnsi(screen);
    try {
      if (navigator.clipboard && navigator.clipboard.writeText) {
        await navigator.clipboard.writeText(text);
      } else {
        throw new Error('clipboard unavailable');
      }
      setNotice('已复制全部画面');
    } catch {
      try {
        const ta = document.createElement('textarea');
        ta.value = text;
        ta.style.position = 'fixed';
        ta.style.opacity = '0';
        document.body.appendChild(ta);
        ta.select();
        document.execCommand('copy');
        document.body.removeChild(ta);
        setNotice('已复制全部画面');
      } catch {
        setNotice('复制失败，请手动选择文本');
      }
    }
  };

  const fallbackSendMessage = async (text: string, projectId: string, threadId?: string) => {
    const candidates: ApiBridge[] = [];
    if (bridge) candidates.push(bridge);
    if (typeof window !== 'undefined' && window.superiu) candidates.push(window.superiu);
    let lastError: unknown = new Error('no bridge');
    for (const b of candidates) {
      if (!b || typeof b.sendMessage !== 'function') continue;
      try {
        await b.sendMessage({ projectId, threadId, text });
        return;
      } catch (err) {
        lastError = err;
      }
    }
    throw lastError;
  };

  const handleSendText = async () => {
    const text = input.trim();
    if (!text || sending) return;
    // Snapshot the target at send time so typing in thread A can never be
    // delivered to thread B after a switch.
    const sendProjectId = projectId;
    const sendThreadId = threadId;
    const sendTargetKey = `${sendProjectId}:${sendThreadId ?? ''}`;
    setInput('');
    setNotice(null);
    setSending(true);
    try {
      await callApi('sendInput', { projectId: sendProjectId, threadId: sendThreadId, text });
    } catch {
      try {
        await fallbackSendMessage(text, sendProjectId, sendThreadId);
      } catch {
        if (currentTargetKeyRef.current === sendTargetKey) {
          setInput((prev) => (prev ? prev : text));
        }
        setNotice('输入发送失败，请稍后重试');
      }
    } finally {
      setSending(false);
    }
    if (autoFollow && currentTargetKeyRef.current === sendTargetKey) {
      void fetchScreen(true);
    }
  };

  const handleSendKey = async (key: string) => {
    const sendProjectId = projectId;
    const sendThreadId = threadId;
    const sendTargetKey = `${sendProjectId}:${sendThreadId ?? ''}`;
    setNotice(null);
    try {
      await callApi('sendKey', { projectId: sendProjectId, threadId: sendThreadId, key });
    } catch {
      setNotice(`按键未送达：${key}`);
    }
    if (autoFollow && currentTargetKeyRef.current === sendTargetKey) {
      void fetchScreen(true);
    }
  };

  const handleDragStart = (e: React.PointerEvent<HTMLDivElement>) => {
    if (placement !== 'bottom') return;
    e.preventDefault();
    const startY = e.clientY;
    const startHeight = panelRef.current?.getBoundingClientRect().height ?? 340;
    const onMove = (ev: PointerEvent) => {
      const next = Math.min(MAX_HEIGHT, Math.max(MIN_HEIGHT, startHeight + (startY - ev.clientY)));
      setDragHeight(Math.round(next));
    };
    const onEnd = () => {
      window.removeEventListener('pointermove', onMove);
      window.removeEventListener('pointerup', onEnd);
      window.removeEventListener('pointercancel', onEnd);
    };
    window.addEventListener('pointermove', onMove);
    window.addEventListener('pointerup', onEnd);
    window.addEventListener('pointercancel', onEnd);
  };

  const panelStyle: React.CSSProperties = {};
  if (placement === 'bottom') {
    if (dragHeight != null) panelStyle.height = `${dragHeight}px`;
    else if (typeof height === 'number') panelStyle.height = `${height}px`;
    else if (typeof height === 'string') panelStyle.height = height;
  } else if (typeof height === 'string') {
    panelStyle.width = height;
  } else if (typeof height === 'number') {
    panelStyle.width = `${Math.max(320, height)}px`;
  }

  return (
    <aside
      ref={panelRef}
      className={`term-drawer term-drawer--${placement}${open ? ' is-open' : ''}`}
      style={panelStyle}
      aria-hidden={!open}
      aria-label="终端画面"
      data-placement={placement}
      data-open={open ? 'true' : 'false'}
    >
      {placement === 'bottom' && (
        <div
          className="term-drag-handle"
          onPointerDown={handleDragStart}
          role="separator"
          aria-orientation="horizontal"
          aria-label="拖动调整终端高度"
          title="拖动调整高度"
        >
          <span className="term-drag-grip" />
        </div>
      )}

      <header className="term-toolbar">
        <div className="term-heading">
          <span className="term-icon" aria-hidden="true">
            &gt;_
          </span>
          <span className="term-title">终端画面</span>
          {title && (
            <span className="term-subtitle" title={title}>
              {title}
            </span>
          )}
          {agent && <span className="term-agent">{agent}</span>}
          {error && (
            <span className="term-error" title={error}>
              {error}
            </span>
          )}
        </div>

        <div className="term-actions">
          <button
            type="button"
            className={`term-btn term-toggle${autoFollow ? ' is-on' : ''}`}
            role="switch"
            aria-checked={autoFollow}
            onClick={() => setAutoFollow((v) => !v)}
            title="每 1.5 秒自动刷新画面"
          >
            <span className="term-dot" aria-hidden="true" />
            自动跟随
          </button>
          <button
            type="button"
            className="term-btn"
            onClick={() => void fetchScreen(false)}
            disabled={loading}
            title="立即刷新终端画面"
          >
            {loading ? '刷新中…' : '↻ 刷新'}
          </button>
          <button
            type="button"
            className="term-btn"
            onClick={scrollToBottom}
            title="滚动到终端底部"
          >
            ↓ 回到底部
          </button>
          <button
            type="button"
            className="term-btn"
            onClick={() => void handleCopyAll()}
            title="复制全部画面文字"
          >
            复制全部
          </button>
          <div className="term-font-group" role="group" aria-label="终端字号">
            {([11, 12, 13] as FontSize[]).map((size) => (
              <button
                key={size}
                type="button"
                className={`term-font-btn${fontSize === size ? ' is-active' : ''}`}
                aria-pressed={fontSize === size}
                onClick={() => setFontSize(size)}
                title={`字号 ${size}px`}
              >
                {size}
              </button>
            ))}
          </div>
          <button
            type="button"
            className="term-btn term-close"
            onClick={onClose}
            aria-label="关闭终端画面"
            title="关闭"
          >
            ✕
          </button>
        </div>
      </header>

      <div className="term-body-wrap">
        <div className="term-body" ref={bodyRef} onScroll={handleScroll}>
          <pre className="term-pre" style={{ fontSize: `${fontSize}px` }}>
            <code>
              {lines.map((line, li) => (
                <React.Fragment key={li}>
                  {line.map((span, si) => (
                    <span
                      key={si}
                      className={span.style.bold ? 'term-bold' : undefined}
                      style={{
                        color: span.style.color,
                        backgroundColor: span.style.backgroundColor,
                      }}
                    >
                      {span.text}
                    </span>
                  ))}
                  {li < lines.length - 1 ? '\n' : null}
                </React.Fragment>
              ))}
            </code>
          </pre>
          {!screen && !loading && !error && (
            <div className="term-empty">等待终端画面…</div>
          )}
        </div>
        {!isAtBottom && (
          <button
            type="button"
            className="term-jump-fab"
            onClick={scrollToBottom}
            title="回到底部"
          >
            ↓ 回到底部
          </button>
        )}
      </div>

      {notice && (
        <div className="term-notice" role="status">
          {notice}
        </div>
      )}

      <footer className="term-sendbar">
        <div className="term-keys">
          {FUNCTION_KEYS.map((item) => (
            <button
              key={item.key}
              type="button"
              className="term-pill"
              onClick={() => void handleSendKey(item.key)}
              title={item.title}
            >
              {item.label}
            </button>
          ))}
        </div>
        <input
          className="term-input"
          type="text"
          value={input}
          onChange={(e) => setInput(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === 'Enter' && !e.nativeEvent.isComposing) {
              e.preventDefault();
              void handleSendText();
            }
          }}
          placeholder="发送一行输入，回车确认…"
          aria-label="终端输入"
          spellCheck={false}
          autoComplete="off"
        />
        <button
          type="button"
          className="term-pill term-send"
          onClick={() => void handleSendText()}
          disabled={!input.trim() || sending}
        >
          发送
        </button>
      </footer>
    </aside>
  );
}

export default TerminalDrawer;
