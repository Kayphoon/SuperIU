import * as React from 'react';
import type { AgentKind, ApiBridge, ModelOption } from '../../api/types';
import { AgentIcon } from './AgentIcon';

/* ------------------------------------------------------------------ */
/* Draft cache (per conversation)                                      */
/* ------------------------------------------------------------------ */

const draftCache = new Map<string, string>();

export function draftKeyOf(projectId: string, threadId?: string): string {
  return `${projectId}::${threadId ?? '__main__'}`;
}

export function getDraft(key: string): string {
  return draftCache.get(key) ?? '';
}

export function setDraft(key: string, text: string): void {
  if (text) draftCache.set(key, text);
  else draftCache.delete(key);
}

export function clearDraft(key: string): void {
  draftCache.delete(key);
}

/* ------------------------------------------------------------------ */
/* Agent options + per-agent models                                    */
/* ------------------------------------------------------------------ */

export interface ComposerAgentOption {
  id: string;
  label: string;
}

export const COMPOSER_AGENTS: ComposerAgentOption[] = [
  { id: 'pi', label: 'Pi' },
  { id: 'claude', label: 'Claude Code' },
  { id: 'codex', label: 'Codex' },
  { id: 'agy', label: 'Agy' },
];

const COMPOSER_AGENT_STORAGE_KEY = 'siu_composer_agent';

export function getStoredComposerAgent(): string {
  try {
    if (typeof window === 'undefined' || !window.localStorage) return 'pi';
    const saved = window.localStorage.getItem(COMPOSER_AGENT_STORAGE_KEY);
    if (saved && COMPOSER_AGENTS.some((a) => a.id === saved)) return saved;
  } catch {
    /* storage unavailable: fall back to pi */
  }
  return 'pi';
}

export function storeComposerAgent(agentId: string): void {
  try {
    if (typeof window !== 'undefined' && window.localStorage) {
      window.localStorage.setItem(COMPOSER_AGENT_STORAGE_KEY, agentId);
    }
  } catch {
    /* ignore storage failures */
  }
}

export function composerAgentLabel(agentId: string): string {
  return COMPOSER_AGENTS.find((a) => a.id === agentId)?.label ?? agentId;
}

/**
 * Curated per-agent models. The empty-id entry is always the default model
 * (sent as an omitted `model` field so the daemon/CLI uses its configured
 * default, which is the safest and least error-prone choice).
 */
export function modelsForAgent(agentId: string): ModelOption[] {
  switch (agentId) {
    case 'claude':
      return [
        { id: '', label: 'Claude · 默认模型', group: 'Anthropic' },
        { id: 'claude-sonnet-4-5', label: 'Claude Sonnet 4.5', group: 'Anthropic' },
        { id: 'claude-opus-4-1', label: 'Claude Opus 4.1', group: 'Anthropic' },
      ];
    case 'codex':
      return [
        { id: '', label: 'Codex · 默认模型', group: 'OpenAI' },
        { id: 'gpt-5-codex', label: 'GPT-5 Codex', group: 'OpenAI' },
      ];
    case 'agy':
      return [{ id: '', label: 'Agy · 默认模型', group: 'Gemini' }];
    case 'pi':
    default:
      return [{ id: '', label: 'Pi · 默认模型', group: 'Pi' }];
  }
}

/* ------------------------------------------------------------------ */
/* ModelSelect                                                         */
/* ------------------------------------------------------------------ */

const FALLBACK_MODELS: ModelOption[] = [
  { id: 'claude-sonnet-4-5', label: 'Claude Sonnet 4.5', group: 'Anthropic' },
  { id: 'claude-opus-4-1', label: 'Claude Opus 4.1', group: 'Anthropic' },
  { id: 'claude-haiku-4-5', label: 'Claude Haiku 4.5', group: 'Anthropic' },
  { id: 'gpt-5-codex', label: 'GPT-5 Codex', group: 'OpenAI' },
  { id: 'gpt-5', label: 'GPT-5', group: 'OpenAI' },
  { id: 'o4-mini', label: 'o4-mini', group: 'OpenAI' },
  { id: 'gemini-2.5-pro', label: 'Gemini 2.5 Pro', group: 'Google' },
  { id: 'gemini-2.5-flash', label: 'Gemini 2.5 Flash', group: 'Google' },
  { id: 'pi-auto', label: 'Pi Auto', group: 'Pi' },
];

export interface ModelSelectProps {
  models?: ModelOption[];
  value?: string;
  onChange?: (modelId: string) => void;
}

export function ModelSelect({ models, value, onChange }: ModelSelectProps) {
  const [open, setOpen] = React.useState(false);
  const [query, setQuery] = React.useState('');
  const [activeIndex, setActiveIndex] = React.useState(0);
  const rootRef = React.useRef<HTMLDivElement | null>(null);
  const buttonRef = React.useRef<HTMLButtonElement | null>(null);
  const inputRef = React.useRef<HTMLInputElement | null>(null);
  const listRef = React.useRef<HTMLDivElement | null>(null);

  const source = React.useMemo(() => {
    const list = models && models.length > 0 ? models : FALLBACK_MODELS;
    // De-duplicate by id, keep order.
    const seen = new Set<string>();
    return list.filter((m) => {
      if (seen.has(m.id)) return false;
      seen.add(m.id);
      return true;
    });
  }, [models]);

  const selected = React.useMemo(() => {
    if (value) {
      const found = source.find((m) => m.id === value);
      if (found) return found;
      return { id: value, label: value, group: 'Selected' } as ModelOption;
    }
    return source[0];
  }, [source, value]);

  const groups = React.useMemo(() => {
    const q = query.trim().toLowerCase();
    const filtered = q
      ? source.filter(
          (m) =>
            m.label.toLowerCase().includes(q) ||
            m.id.toLowerCase().includes(q) ||
            m.group.toLowerCase().includes(q),
        )
      : source;
    const map = new Map<string, ModelOption[]>();
    filtered.forEach((m) => {
      const g = m.group || 'Other';
      const arr = map.get(g);
      if (arr) arr.push(m);
      else map.set(g, [m]);
    });
    return Array.from(map.entries()).map(([group, items]) => ({ group, items }));
  }, [source, query]);

  const flat = React.useMemo(() => groups.flatMap((g) => g.items), [groups]);

  // Reset active row when opening or filtering.
  React.useEffect(() => {
    if (!open) return;
    setQuery('');
    const idx = value ? source.findIndex((m) => m.id === value) : 0;
    setActiveIndex(idx >= 0 ? idx : 0);
    const t = window.setTimeout(() => inputRef.current?.focus(), 0);
    return () => window.clearTimeout(t);
  }, [open, value, source]);

  React.useEffect(() => {
    if (!open) return;
    const idx = flat.findIndex((m) => m.id === selected?.id);
    setActiveIndex(idx >= 0 ? idx : 0);
  }, [query, open]); // eslint-disable-line react-hooks/exhaustive-deps

  // Click outside to close.
  React.useEffect(() => {
    if (!open) return;
    const onDocMouseDown = (e: MouseEvent) => {
      if (rootRef.current && !rootRef.current.contains(e.target as Node)) {
        setOpen(false);
      }
    };
    document.addEventListener('mousedown', onDocMouseDown);
    return () => document.removeEventListener('mousedown', onDocMouseDown);
  }, [open]);

  // Keep the active option visible.
  React.useEffect(() => {
    if (!open || !listRef.current) return;
    const el = listRef.current.querySelector<HTMLElement>('[data-active="true"]');
    if (el && typeof el.scrollIntoView === 'function') {
      el.scrollIntoView({ block: 'nearest' });
    }
  }, [activeIndex, open]);

  const choose = (model: ModelOption) => {
    onChange?.(model.id);
    setOpen(false);
    buttonRef.current?.focus();
  };

  const onKeyDown = (e: React.KeyboardEvent) => {
    if (!open) {
      if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
        e.preventDefault();
        setOpen(true);
      }
      return;
    }
    if (e.key === 'ArrowDown') {
      e.preventDefault();
      if (flat.length === 0) return;
      setActiveIndex((i) => (i + 1) % flat.length);
    } else if (e.key === 'ArrowUp') {
      e.preventDefault();
      if (flat.length === 0) return;
      setActiveIndex((i) => (i - 1 + flat.length) % flat.length);
    } else if (e.key === 'Enter') {
      e.preventDefault();
      const picked = flat[activeIndex];
      if (picked) choose(picked);
    } else if (e.key === 'Escape') {
      e.preventDefault();
      e.stopPropagation();
      setOpen(false);
      buttonRef.current?.focus();
    } else if (e.key === 'Tab') {
      setOpen(false);
    }
  };

  let runningIndex = -1;

  return (
    <div className="siu-model-select" ref={rootRef} onKeyDown={onKeyDown}>
      <button
        type="button"
        ref={buttonRef}
        className={`siu-model-btn ${open ? 'is-open' : ''}`}
        onClick={() => setOpen((v) => !v)}
        aria-haspopup="listbox"
        aria-expanded={open}
        aria-label={`选择模型，当前 ${selected?.label ?? '默认模型'}`}
        title="选择模型"
      >
        <span className="siu-model-btn-dot" aria-hidden="true" />
        <span className="siu-model-btn-label">
          {(() => {
            const raw = selected?.label ?? 'Model';
            const sep = raw.indexOf(' · ');
            if (sep === -1) return <span className="siu-model-btn-name">{raw}</span>;
            return (
              <>
                <span className="siu-model-btn-name">{raw.slice(0, sep)}</span>
                <span className="siu-model-btn-desc"> · {raw.slice(sep + 3)}</span>
              </>
            );
          })()}
        </span>
        <svg className="siu-model-btn-chevron" viewBox="0 0 24 24" width="12" height="12" fill="none" aria-hidden="true">
          <path d="M6 9l6 6 6-6" stroke="currentColor" strokeWidth="1.9" strokeLinecap="round" strokeLinejoin="round" />
        </svg>
      </button>

      {open && (
        <div className="siu-model-pop" role="listbox">
          <div className="siu-model-search">
            <svg viewBox="0 0 24 24" width="13" height="13" fill="none" aria-hidden="true">
              <circle cx="10.5" cy="10.5" r="5.8" stroke="currentColor" strokeWidth="1.7" />
              <path d="M15 15l4.5 4.5" stroke="currentColor" strokeWidth="1.9" strokeLinecap="round" />
            </svg>
            <input
              ref={inputRef}
              type="text"
              className="siu-model-search-input"
              placeholder="搜索模型…"
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              aria-label="搜索模型"
              autoComplete="off"
              spellCheck={false}
            />
            {query && (
              <button
                type="button"
                className="siu-model-search-clear"
                onClick={() => {
                  setQuery('');
                  inputRef.current?.focus();
                }}
                aria-label="清空搜索"
              >
                <svg viewBox="0 0 24 24" width="12" height="12" fill="none">
                  <path d="M6.5 6.5l11 11M17.5 6.5l-11 11" stroke="currentColor" strokeWidth="2" strokeLinecap="round" />
                </svg>
              </button>
            )}
          </div>

          <div className="siu-model-list siu-scroll" ref={listRef}>
            {flat.length === 0 && <div className="siu-model-empty">没有匹配的模型</div>}
            {groups.map(({ group, items }) => (
              <div key={group} className="siu-model-group">
                <div className="siu-model-group-title">{group}</div>
                {items.map((m) => {
                  runningIndex += 1;
                  const idx = runningIndex;
                  const isSelected = m.id === selected?.id;
                  const isActive = idx === activeIndex;
                  return (
                    <button
                      key={m.id || '__default__'}
                      type="button"
                      role="option"
                      aria-selected={isSelected}
                      data-active={isActive ? 'true' : 'false'}
                      className={`siu-model-option ${isSelected ? 'is-selected' : ''} ${isActive ? 'is-active' : ''}`}
                      onMouseEnter={() => setActiveIndex(idx)}
                      onClick={() => choose(m)}
                    >
                      <span className="siu-model-option-check" aria-hidden="true">
                        {isSelected ? '✓' : ''}
                      </span>
                      <span className="siu-model-option-label">{m.label}</span>
                    </button>
                  );
                })}
              </div>
            ))}
          </div>
        </div>
      )}
    </div>
  );
}

/* ------------------------------------------------------------------ */
/* Slash commands                                                      */
/* ------------------------------------------------------------------ */

interface SlashCommand {
  id: string;
  label: string;
  description: string;
  text: string;
}

const SLASH_COMMANDS: SlashCommand[] = [
  {
    id: 'plan',
    label: '/plan',
    description: '先给我出一个实施计划，不要直接改代码',
    text: '/plan 先给我出一个实施计划，不要直接改代码',
  },
  {
    id: 'review',
    label: '/review',
    description: '帮我审查当前未提交的改动，列出问题和风险',
    text: '/review 帮我审查当前未提交的改动，列出问题和风险',
  },
  {
    id: 'test',
    label: '/test',
    description: '帮我运行测试并修复失败项',
    text: '/test 帮我运行测试并修复失败项',
  },
  {
    id: 'merge',
    label: '/merge',
    description: '把这个任务已完成的改动整理好，准备合并',
    text: '/merge 把这个任务已完成的改动整理好，准备合并',
  },
];

/* ------------------------------------------------------------------ */
/* Project file listing (for @ references)                             */
/* ------------------------------------------------------------------ */

interface ProjectFileEntry {
  path?: string;
  name?: string;
  type?: string;
}

function apiBase(): string {
  if (typeof window === 'undefined') return '';
  const w = window as Window & { __SUPERIU_API_BASE__?: string };
  if (w.__SUPERIU_API_BASE__) return w.__SUPERIU_API_BASE__;
  const params = new URLSearchParams(window.location.search);
  return params.get('api') || params.get('superiuApi') || '';
}

async function loadProjectFiles(
  projectId: string,
  threadId: string | undefined,
  bridge: ApiBridge | undefined,
): Promise<string[]> {
  const files: string[] = [];
  const seen = new Set<string>();
  const seenDirs = new Set<string>();
  const base = apiBase();

  const listDir = async (dir: string): Promise<ProjectFileEntry[]> => {
    const res = await fetch(`${base}/api/listProjectFiles`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        projectId,
        threadId: threadId || undefined,
        path: dir,
        subPath: dir,
        maxEntries: 200,
      }),
    });
    if (!res.ok) throw new Error(`HTTP ${res.status}`);
    const data = (await res.json()) as { files?: ProjectFileEntry[] };
    return Array.isArray(data.files) ? data.files : [];
  };

  const walk = async (dir: string, depth: number): Promise<void> => {
    if (files.length >= 200 || depth > 2) return;
    let entries: ProjectFileEntry[] = [];
    try {
      entries = await listDir(dir);
    } catch {
      return;
    }
    for (const entry of entries) {
      if (files.length >= 200) break;
      const entryPath = (entry.path || entry.name || '').replace(/^\.?\//, '');
      if (!entryPath) continue;
      if (entry.type === 'file' || (!entry.type && !entryPath.endsWith('/'))) {
        if (!seen.has(entryPath)) {
          seen.add(entryPath);
          files.push(entryPath);
        }
      } else if (entry.type === 'dir' && depth < 2 && !seenDirs.has(entryPath)) {
        seenDirs.add(entryPath);
        const before = files.length;
        await walk(entryPath, depth + 1);
        // Preserve a directory name as a selectable path only if it yielded
        // nothing; otherwise show the actual files underneath.
        if (files.length === before) {
          // keep dirs out of the file list
        }
      }
    }
  };

  try {
    await walk('', 0);
  } catch {
    /* fall through to context fallback */
  }

  if (files.length === 0 && bridge) {
    try {
      const ctx = await bridge.getContext({ projectId });
      for (const f of ctx.files ?? []) {
        const p = (f.path || '').replace(/^\.?\//, '');
        if (p && !seen.has(p)) {
          seen.add(p);
          files.push(p);
        }
      }
    } catch {
      /* ignore */
    }
  }
  return files;
}

/* ------------------------------------------------------------------ */
/* Composer                                                            */
/* ------------------------------------------------------------------ */

export interface ComposerHandle {
  focus: () => void;
  setText: (text: string) => void;
  getText: () => string;
}

export interface ComposerProps {
  projectId: string;
  threadId?: string;
  bridge?: ApiBridge;
  models?: ModelOption[];
  model?: string;
  onModelChange?: (modelId: string) => void;
  /** Currently active lead/thread agent (informational). */
  agent?: AgentKind;
  /** Selected agent for outgoing messages; defaults to localStorage / pi. */
  composerAgent?: string;
  onComposerAgentChange?: (agentId: string) => void;
  working?: boolean;
  /** True when the engine has no lossless steering and needs confirmation. */
  steerRequiresConfirm?: boolean;
  contextPercent?: number;
  placeholder?: string;
  disabled?: boolean;
  onSend: (
    text: string,
    mode?: 'queue' | 'steer',
    confirmInterrupt?: boolean,
  ) => Promise<boolean> | boolean | void;
  onStop?: () => void;
  onDraftChange?: (text: string) => void;
}

const MAX_TEXTAREA_HEIGHT = 200;

export const Composer = React.forwardRef<ComposerHandle, ComposerProps>(function Composer(
  {
    projectId,
    threadId,
    bridge,
    model,
    onModelChange,
    agent,
    composerAgent,
    onComposerAgentChange,
    working = false,
    steerRequiresConfirm = false,
    contextPercent,
    placeholder = '输入消息，描述你想推进的事情…',
    disabled = false,
    onSend,
    onStop,
    onDraftChange,
  },
  ref,
) {
  const key = draftKeyOf(projectId, threadId);
  const [text, setTextState] = React.useState<string>(() => getDraft(key));
  const [focused, setFocused] = React.useState(false);
  const [submitting, setSubmitting] = React.useState(false);
  const [steerConfirmOpen, setSteerConfirmOpen] = React.useState(false);
  const submittingRef = React.useRef(false);
  const [internalAgent, setInternalAgent] = React.useState<string>(getStoredComposerAgent);
  const [agentOpen, setAgentOpen] = React.useState(false);
  const [agentActiveIndex, setAgentActiveIndex] = React.useState(0);
  const [referenced, setReferenced] = React.useState<string[]>([]);
  const [files, setFiles] = React.useState<string[]>([]);
  const [filesLoading, setFilesLoading] = React.useState(false);
  const [fileMenu, setFileMenu] = React.useState<{ query: string; start: number; end: number } | null>(null);
  const [fileActive, setFileActive] = React.useState(0);
  const [slashActive, setSlashActive] = React.useState(0);
  const [slashDismissed, setSlashDismissed] = React.useState(false);
  const textareaRef = React.useRef<HTMLTextAreaElement | null>(null);
  const keyRef = React.useRef(key);
  const wrapRef = React.useRef<HTMLDivElement | null>(null);
  const agentButtonRef = React.useRef<HTMLButtonElement | null>(null);
  const agentOptionRefs = React.useRef<Array<HTMLButtonElement | null>>([]);
  const filesProjectRef = React.useRef<string | null>(null);

  const activeAgent = composerAgent ?? internalAgent;
  const agentModels = React.useMemo(() => modelsForAgent(activeAgent), [activeAgent]);

  const resize = React.useCallback(() => {
    const ta = textareaRef.current;
    if (!ta) return;
    ta.style.height = 'auto';
    const next = Math.min(ta.scrollHeight, MAX_TEXTAREA_HEIGHT);
    ta.style.height = `${Math.max(22, next)}px`;
    ta.style.overflowY = ta.scrollHeight > MAX_TEXTAREA_HEIGHT ? 'auto' : 'hidden';
  }, []);

  const updateText = React.useCallback(
    (value: string) => {
      setTextState(value);
      setDraft(keyRef.current, value);
      onDraftChange?.(value);
    },
    [onDraftChange],
  );

  // Switch drafts when the conversation key changes.
  React.useEffect(() => {
    if (keyRef.current === key) return;
    keyRef.current = key;
    setTextState(getDraft(key));
    onDraftChange?.(getDraft(key));
    setReferenced([]);
    setFileMenu(null);
    setSlashDismissed(false);
  }, [key, onDraftChange]);

  // Auto-resize whenever text changes.
  React.useEffect(() => {
    resize();
  }, [text, resize]);

  // The interrupt confirmation belongs to the current working turn only.
  React.useEffect(() => {
    if (!working || !text.trim() || !steerRequiresConfirm) {
      setSteerConfirmOpen(false);
    }
  }, [working, text, steerRequiresConfirm]);

  // Keep menus inside the composer: click outside closes everything.
  React.useEffect(() => {
    if (!agentOpen && !fileMenu) return;
    const onDocMouseDown = (e: MouseEvent) => {
      if (wrapRef.current && !wrapRef.current.contains(e.target as Node)) {
        setAgentOpen(false);
        setFileMenu(null);
      }
    };
    document.addEventListener('mousedown', onDocMouseDown);
    return () => document.removeEventListener('mousedown', onDocMouseDown);
  }, [agentOpen, fileMenu]);

  // Focus the active agent option when the menu opens.
  React.useEffect(() => {
    if (!agentOpen) return;
    const idx = COMPOSER_AGENTS.findIndex((a) => a.id === activeAgent);
    const next = idx >= 0 ? idx : 0;
    setAgentActiveIndex(next);
    const t = window.setTimeout(() => agentOptionRefs.current[next]?.focus(), 0);
    return () => window.clearTimeout(t);
  }, [agentOpen, activeAgent]);

  const fileMenuOpen = fileMenu !== null;

  // Lazily load project files the first time the @ menu opens for a project.
  React.useEffect(() => {
    if (!fileMenuOpen) return;
    if (filesProjectRef.current === projectId) return;
    filesProjectRef.current = projectId;
    let cancelled = false;
    setFilesLoading(true);
    loadProjectFiles(projectId, threadId, bridge)
      .then((list) => {
        if (cancelled) return;
        setFiles(list);
      })
      .catch(() => {
        if (!cancelled) setFiles([]);
      })
      .finally(() => {
        if (!cancelled) setFilesLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [fileMenuOpen, projectId, threadId, bridge]);

  const fileQuery = fileMenu?.query ?? '';
  const filteredFiles = React.useMemo(() => {
    if (!fileMenu) return [];
    const q = fileQuery.trim().toLowerCase();
    const list = q
      ? files.filter((p) => p.toLowerCase().includes(q))
      : files;
    return list.slice(0, 50);
  }, [fileMenu, fileQuery, files]);

  const slashQuery =
    !slashDismissed && text.startsWith('/') && !/\s/.test(text) ? text.slice(1).toLowerCase() : null;
  const slashItems = React.useMemo(() => {
    if (slashQuery === null) return [];
    return SLASH_COMMANDS.filter(
      (c) => c.id.startsWith(slashQuery) || c.label.toLowerCase().startsWith(`/${slashQuery}`),
    );
  }, [slashQuery]);
  const slashMenuOpen = slashQuery !== null && slashItems.length > 0;

  React.useEffect(() => {
    setSlashActive(0);
  }, [slashQuery]);

  React.useEffect(() => {
    setFileActive(0);
  }, [fileQuery]);

  React.useImperativeHandle(
    ref,
    () => ({
      focus: () => {
        textareaRef.current?.focus();
      },
      setText: (value: string) => {
        updateText(value);
        window.setTimeout(() => {
          textareaRef.current?.focus();
          const ta = textareaRef.current;
          if (ta) {
            ta.selectionStart = ta.selectionEnd = ta.value.length;
          }
        }, 0);
      },
      getText: () => text,
    }),
    [text, updateText],
  );

  const changeAgent = (agentId: string) => {
    storeComposerAgent(agentId);
    setInternalAgent(agentId);
    setAgentOpen(false);
    onComposerAgentChange?.(agentId);
    onModelChange?.('');
    agentButtonRef.current?.focus();
  };

  const onAgentButtonKeyDown = (e: React.KeyboardEvent<HTMLButtonElement>) => {
    if (!agentOpen) {
      if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
        e.preventDefault();
        setAgentOpen(true);
      }
      return;
    }
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      e.preventDefault();
      const dir = e.key === 'ArrowDown' ? 1 : -1;
      const next = (agentActiveIndex + dir + COMPOSER_AGENTS.length) % COMPOSER_AGENTS.length;
      setAgentActiveIndex(next);
      agentOptionRefs.current[next]?.focus();
    } else if (e.key === 'Escape') {
      e.preventDefault();
      e.stopPropagation();
      setAgentOpen(false);
    }
  };

  const onAgentOptionKeyDown = (e: React.KeyboardEvent<HTMLButtonElement>, index: number) => {
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      e.preventDefault();
      const dir = e.key === 'ArrowDown' ? 1 : -1;
      const next = (index + dir + COMPOSER_AGENTS.length) % COMPOSER_AGENTS.length;
      setAgentActiveIndex(next);
      agentOptionRefs.current[next]?.focus();
    } else if (e.key === 'Escape') {
      e.preventDefault();
      e.stopPropagation();
      setAgentOpen(false);
      agentButtonRef.current?.focus();
    } else if (e.key === 'Tab') {
      setAgentOpen(false);
    }
  };

  const removeReference = (path: string) => {
    setReferenced((prev) => prev.filter((p) => p !== path));
  };

  const detectFileMenu = (value: string, cursor: number) => {
    const upto = value.slice(0, cursor);
    const at = upto.lastIndexOf('@');
    if (at < 0) {
      setFileMenu(null);
      return;
    }
    const between = value.slice(at + 1, cursor);
    if (/\s/.test(between)) {
      setFileMenu(null);
      return;
    }
    const prevChar = at > 0 ? value[at - 1] : '';
    if (prevChar && !/\s/.test(prevChar)) {
      setFileMenu(null);
      return;
    }
    setFileMenu({ query: between, start: at, end: cursor });
  };

  const handleTextChange = (e: React.ChangeEvent<HTMLTextAreaElement>) => {
    const value = e.target.value;
    const cursor = e.target.selectionStart ?? value.length;
    updateText(value);
    setSlashDismissed(false);
    // Slash commands only compete at the very start of the input.
    if (value.startsWith('/') && !/\s/.test(value)) {
      setFileMenu(null);
      return;
    }
    detectFileMenu(value, cursor);
  };

  const chooseFile = (path: string) => {
    if (!fileMenu) return;
    const before = text.slice(0, fileMenu.start);
    const after = text.slice(fileMenu.end);
    const inserted = `@${path} `;
    const next = `${before}${inserted}${after}`;
    updateText(next);
    setReferenced((prev) => (prev.includes(path) ? prev : [...prev, path]));
    setFileMenu(null);
    const nextCursor = before.length + inserted.length;
    window.setTimeout(() => {
      const ta = textareaRef.current;
      if (!ta) return;
      ta.focus();
      ta.selectionStart = ta.selectionEnd = nextCursor;
    }, 0);
  };

  const chooseSlash = (cmd: SlashCommand) => {
    updateText(cmd.text);
    setSlashDismissed(true);
    setFileMenu(null);
    window.setTimeout(() => {
      const ta = textareaRef.current;
      if (!ta) return;
      ta.focus();
      ta.selectionStart = ta.selectionEnd = ta.value.length;
    }, 0);
  };

  const submit = async (mode: 'queue' | 'steer' = 'queue', confirmInterrupt = false) => {
    const value = text.trim();
    if (!value || disabled || submittingRef.current) return;
    const finalText =
      referenced.length > 0
        ? `${value}\n\n（参考文件：${referenced.join('、')}）`
        : value;
    submittingRef.current = true;
    setSubmitting(true);
    try {
      const result = await onSend(finalText, mode, confirmInterrupt);
      // Only clear the composer after the backend confirmed acceptance; a
      // rejected send leaves text, refs, and menus intact.
      if (result !== false) {
        updateText('');
        setReferenced([]);
        setFileMenu(null);
        setSlashDismissed(false);
      }
    } catch {
      // ChatView surfaces the error; keep the draft intact for retry.
    } finally {
      submittingRef.current = false;
      setSubmitting(false);
      window.setTimeout(() => textareaRef.current?.focus(), 0);
    }
  };

  const onKeyDown = (e: React.KeyboardEvent<HTMLTextAreaElement>) => {
    if (e.nativeEvent.isComposing) return;

    if (steerConfirmOpen && e.key === 'Escape') {
      e.preventDefault();
      e.stopPropagation();
      setSteerConfirmOpen(false);
      return;
    }

    if (fileMenu) {
      if (e.key === 'ArrowDown') {
        e.preventDefault();
        if (filteredFiles.length > 0) setFileActive((i) => (i + 1) % filteredFiles.length);
        return;
      }
      if (e.key === 'ArrowUp') {
        e.preventDefault();
        if (filteredFiles.length > 0) setFileActive((i) => (i - 1 + filteredFiles.length) % filteredFiles.length);
        return;
      }
      if (e.key === 'Enter' || e.key === 'Tab') {
        e.preventDefault();
        const picked = filteredFiles[fileActive] ?? filteredFiles[0];
        if (picked) chooseFile(picked);
        return;
      }
      if (e.key === 'Escape') {
        e.preventDefault();
        e.stopPropagation();
        setFileMenu(null);
        return;
      }
    }

    if (slashMenuOpen) {
      if (e.key === 'ArrowDown') {
        e.preventDefault();
        setSlashActive((i) => (i + 1) % slashItems.length);
        return;
      }
      if (e.key === 'ArrowUp') {
        e.preventDefault();
        setSlashActive((i) => (i - 1 + slashItems.length) % slashItems.length);
        return;
      }
      if (e.key === 'Enter' || e.key === 'Tab') {
        e.preventDefault();
        const picked = slashItems[slashActive] ?? slashItems[0];
        if (picked) chooseSlash(picked);
        return;
      }
      if (e.key === 'Escape') {
        e.preventDefault();
        e.stopPropagation();
        setSlashDismissed(true);
        return;
      }
    }

    if (e.key === 'Backspace' && text === '' && referenced.length > 0 && !fileMenu) {
      e.preventDefault();
      setReferenced((prev) => prev.slice(0, -1));
      return;
    }

    if (e.key === 'Enter' && !e.shiftKey) {
      e.preventDefault();
      void submit('queue');
    }
  };

  const pctValue =
    contextPercent === undefined || contextPercent === null
      ? undefined
      : Math.max(0, Math.min(100, contextPercent));
  const ringRadius = 7;
  const ringCirc = 2 * Math.PI * ringRadius;
  const ringOffset = pctValue === undefined ? ringCirc : ringCirc * (1 - pctValue / 100);
  const ctxHigh = pctValue !== undefined && pctValue > 80;

  return (
    <div className={`siu-composer-wrap ${focused ? 'is-focused' : ''}`} ref={wrapRef}>
      <div className={`siu-composer ${focused ? 'is-focused' : ''} ${working ? 'is-working' : ''}`}>
        {fileMenu && (
          <div className="siu-composer-pop siu-file-pop" role="listbox" aria-label="引用项目文件">
            <div className="siu-pop-head">
              <span>引用项目文件</span>
              <span className="siu-pop-hint">
                {fileQuery ? `筛选：${fileQuery}` : '↑↓ 选择 · Enter 确认 · Esc 关闭'}
              </span>
            </div>
            <div className="siu-pop-list siu-scroll">
              {filesLoading && files.length === 0 && (
                <div className="siu-pop-empty">正在加载项目文件…</div>
              )}
              {!filesLoading && filteredFiles.length === 0 && (
                <div className="siu-pop-empty">
                  {files.length === 0 ? '未找到项目文件' : '没有匹配的文件'}
                </div>
              )}
              {filteredFiles.map((path, idx) => (
                <button
                  key={path}
                  type="button"
                  role="option"
                  aria-selected={idx === fileActive}
                  className={`siu-pop-item ${idx === fileActive ? 'is-active' : ''}`}
                  onMouseDown={(e) => e.preventDefault()}
                  onMouseEnter={() => setFileActive(idx)}
                  onClick={() => chooseFile(path)}
                >
                  <span className="siu-pop-item-icon" aria-hidden="true">
                    <svg viewBox="0 0 24 24" width="14" height="14" fill="none">
                      <path d="M7 3.8h7.2L18.5 8v12.2H7z" stroke="currentColor" strokeWidth="1.6" strokeLinejoin="round" />
                      <path d="M14 4v4.3h4.3" stroke="currentColor" strokeWidth="1.6" strokeLinejoin="round" />
                    </svg>
                  </span>
                  <span className="siu-pop-item-label">{path}</span>
                </button>
              ))}
            </div>
          </div>
        )}

        {slashMenuOpen && !fileMenu && (
          <div className="siu-composer-pop siu-slash-pop" role="listbox" aria-label="斜杠命令">
            <div className="siu-pop-head">
              <span>快捷指令</span>
              <span className="siu-pop-hint">↑↓ 选择 · Enter 填入 · Esc 关闭</span>
            </div>
            <div className="siu-pop-list">
              {slashItems.map((cmd, idx) => (
                <button
                  key={cmd.id}
                  type="button"
                  role="option"
                  aria-selected={idx === slashActive}
                  className={`siu-pop-item ${idx === slashActive ? 'is-active' : ''}`}
                  onMouseDown={(e) => e.preventDefault()}
                  onMouseEnter={() => setSlashActive(idx)}
                  onClick={() => chooseSlash(cmd)}
                >
                  <span className="siu-slash-label">{cmd.label}</span>
                  <span className="siu-slash-desc">{cmd.description}</span>
                </button>
              ))}
            </div>
          </div>
        )}

        {referenced.length > 0 && (
          <div className="siu-composer-refs" aria-label="已引用文件">
            {referenced.map((path) => (
              <span className="siu-composer-ref" key={path}>
                <span className="siu-composer-ref-path" title={path}>
                  {path}
                </span>
                <button
                  type="button"
                  className="siu-composer-ref-remove"
                  aria-label={`移除引用 ${path}`}
                  onClick={() => removeReference(path)}
                >
                  <svg viewBox="0 0 24 24" width="11" height="11" fill="none" aria-hidden="true">
                    <path d="M6.5 6.5l11 11M17.5 6.5l-11 11" stroke="currentColor" strokeWidth="2" strokeLinecap="round" />
                  </svg>
                </button>
              </span>
            ))}
          </div>
        )}

        {steerConfirmOpen && working && steerRequiresConfirm && (
          <div
            className="siu-steer-confirm"
            role="alertdialog"
            aria-label="确认中断并插话"
            onKeyDown={(e) => {
              if (e.key === 'Escape') {
                e.preventDefault();
                e.stopPropagation();
                setSteerConfirmOpen(false);
              }
            }}
          >
            <div className="siu-steer-confirm-text">
              当前引擎不支持无损引导。插话会先中断当前回复，再把这条消息发送到同一线程；取消不会改变当前任务。
            </div>
            <div className="siu-steer-confirm-actions">
              <button
                type="button"
                className="siu-steer-confirm-cancel"
                onClick={() => setSteerConfirmOpen(false)}
                aria-label="取消插话"
              >
                取消
              </button>
              <button
                type="button"
                className="siu-steer-confirm-ok"
                disabled={disabled || submitting}
                onClick={() => {
                  setSteerConfirmOpen(false);
                  void submit('steer', true);
                }}
                aria-label="确认中断当前回复并插话"
              >
                中断并插话
              </button>
            </div>
          </div>
        )}

        <textarea
          ref={textareaRef}
          className="siu-composer-input siu-scroll"
          value={text}
          rows={1}
          placeholder={placeholder}
          onChange={handleTextChange}
          onKeyDown={onKeyDown}
          onFocus={() => setFocused(true)}
          onBlur={() => setFocused(false)}
          disabled={disabled}
          aria-label="输入消息"
          spellCheck={false}
        />

        <div className="siu-composer-bar">
          <div className="siu-composer-left">
            <div className="siu-agent-select">
              <button
                type="button"
                ref={agentButtonRef}
                className={`siu-agent-btn ${agentOpen ? 'is-open' : ''}`}
                onClick={() => setAgentOpen((v) => !v)}
                onKeyDown={onAgentButtonKeyDown}
                aria-haspopup="menu"
                aria-expanded={agentOpen}
                aria-label={`切换 Agent，当前 ${composerAgentLabel(activeAgent)}`}
                title={`当前 Agent：${composerAgentLabel(activeAgent)}`}
              >
                <AgentIcon agent={activeAgent} size={14} bare />
                <span className="siu-agent-btn-label">{composerAgentLabel(activeAgent)}</span>
                <svg className="siu-agent-btn-chevron" viewBox="0 0 24 24" width="11" height="11" fill="none" aria-hidden="true">
                  <path d="M6 9l6 6 6-6" stroke="currentColor" strokeWidth="1.9" strokeLinecap="round" strokeLinejoin="round" />
                </svg>
              </button>
              {agentOpen && (
                <div className="siu-agent-menu" role="menu" aria-label="选择 Agent">
                  {COMPOSER_AGENTS.map((option, idx) => {
                    const selected = option.id === activeAgent;
                    return (
                      <button
                        key={option.id}
                        type="button"
                        role="menuitemradio"
                        aria-checked={selected}
                        ref={(el) => {
                          agentOptionRefs.current[idx] = el;
                        }}
                        className={`siu-composer-agent-option ${selected ? 'is-selected' : ''} ${
                          idx === agentActiveIndex ? 'is-active' : ''
                        }`}
                        onMouseEnter={() => setAgentActiveIndex(idx)}
                        onFocus={() => setAgentActiveIndex(idx)}
                        onKeyDown={(e) => onAgentOptionKeyDown(e, idx)}
                        onClick={() => changeAgent(option.id)}
                      >
                        <span className="siu-composer-agent-option-check" aria-hidden="true">
                          {selected ? '✓' : ''}
                        </span>
                        <AgentIcon agent={option.id} size={15} bare />
                        <span className="siu-composer-agent-option-label">{option.label}</span>
                      </button>
                    );
                  })}
                </div>
              )}
            </div>

            <ModelSelect models={agentModels} value={model} onChange={onModelChange} />
          </div>

          <div className="siu-composer-right">
            {pctValue !== undefined && (
              <span
                className={`siu-context-ring ${ctxHigh ? 'is-high' : ''}`}
                title={`Context window ${Math.round(pctValue)}%${ctxHigh ? ' — consider compacting' : ''}`}
                aria-label={`Context ${Math.round(pctValue)} percent`}
              >
                <svg viewBox="0 0 20 20" width="18" height="18" aria-hidden="true">
                  <circle cx="10" cy="10" r={ringRadius} fill="none" stroke="var(--border-strong)" strokeWidth="2.4" />
                  <circle
                    cx="10"
                    cy="10"
                    r={ringRadius}
                    fill="none"
                    stroke="currentColor"
                    strokeWidth="2.4"
                    strokeLinecap="round"
                    strokeDasharray={ringCirc}
                    strokeDashoffset={ringOffset}
                    transform="rotate(-90 10 10)"
                    className="siu-context-ring-arc"
                  />
                </svg>
                <span className="siu-context-ring-label">{Math.round(pctValue)}%</span>
              </span>
            )}

            {working && (
              <button
                type="button"
                className="siu-composer-steer-btn"
                onClick={() => {
                  if (steerRequiresConfirm) {
                    setSteerConfirmOpen(true);
                  } else {
                    void submit('steer', false);
                  }
                }}
                disabled={disabled || submitting || text.trim().length === 0}
                aria-label={
                  steerRequiresConfirm
                    ? '中断当前回复后插话（需要确认）'
                    : '插话（直接送入当前线程，不中断当前回复）'
                }
                title={
                  steerRequiresConfirm
                    ? '当前引擎仅支持中断后插话，点击后需确认'
                    : '无损插话：直接送入当前线程，不中断当前回复'
                }
              >
                {submitting ? '发送中…' : steerRequiresConfirm ? '中断插话' : '插话'}
              </button>
            )}
            <button
              type="button"
              className={`siu-composer-btn siu-composer-btn--send ${working ? 'siu-composer-btn--queue' : ''} ${submitting ? 'is-busy' : ''}`}
              onClick={() => void submit('queue')}
              disabled={disabled || submitting || text.trim().length === 0}
              aria-label={working ? '排队发送' : '发送消息'}
              title={working ? '排队发送 (Enter)' : '发送消息 (Enter)'}
              aria-busy={submitting || undefined}
            >
              <svg viewBox="0 0 24 24" width="16" height="16" fill="none" aria-hidden="true">
                <path d="M12 19V5M6 11l6-6 6 6" stroke="currentColor" strokeWidth="2.1" strokeLinecap="round" strokeLinejoin="round" />
              </svg>
            </button>
            {working && (
              <button
                type="button"
                className="siu-composer-btn siu-composer-btn--stop"
                onClick={onStop}
                aria-label="停止生成"
                title="停止生成（待发消息会暂停，不会自动发送）"
              >
                <span className="siu-composer-stop-square" aria-hidden="true" />
              </button>
            )}
          </div>
        </div>
      </div>
      <div className="siu-composer-hint">
        {working ? (
          <span>
            <kbd>Enter</kbd> 排队发送 ·{' '}
            {steerRequiresConfirm ? '插话需确认中断当前回复' : '插话直接送入当前线程，不中断回复'} ·{' '}
            <kbd>@</kbd> 引用文件 · <kbd>/</kbd> 指令
          </span>
        ) : (
          <span>
            <kbd>Enter</kbd> 发送 · <kbd>Shift</kbd>+<kbd>Enter</kbd> 换行 · <kbd>@</kbd> 引用文件 · <kbd>/</kbd> 指令
          </span>
        )}
      </div>
    </div>
  );
});

export default Composer;
