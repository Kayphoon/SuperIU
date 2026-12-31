import * as React from 'react';
import type { AgentKind, ModelOption } from '../../api/types';
import { AgentIcon, agentDisplayName } from './AgentIcon';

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
    <div className="siu-model-select" ref={rootRef}>
      <button
        type="button"
        ref={buttonRef}
        className={`siu-model-btn ${open ? 'is-open' : ''}`}
        onClick={() => setOpen((v) => !v)}
        aria-haspopup="listbox"
        aria-expanded={open}
        title="Choose model"
      >
        <span className="siu-model-btn-dot" aria-hidden="true" />
        <span className="siu-model-btn-label">{selected?.label ?? 'Model'}</span>
        <svg className="siu-model-btn-chevron" viewBox="0 0 24 24" width="12" height="12" fill="none" aria-hidden="true">
          <path d="M6 9l6 6 6-6" stroke="currentColor" strokeWidth="1.9" strokeLinecap="round" strokeLinejoin="round" />
        </svg>
      </button>

      {open && (
        <div className="siu-model-pop" role="listbox" onKeyDown={onKeyDown}>
          <div className="siu-model-search">
            <svg viewBox="0 0 24 24" width="13" height="13" fill="none" aria-hidden="true">
              <circle cx="10.5" cy="10.5" r="5.8" stroke="currentColor" strokeWidth="1.7" />
              <path d="M15 15l4.5 4.5" stroke="currentColor" strokeWidth="1.9" strokeLinecap="round" />
            </svg>
            <input
              ref={inputRef}
              type="text"
              className="siu-model-search-input"
              placeholder="Search models…"
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              aria-label="Search models"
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
                aria-label="Clear search"
              >
                <svg viewBox="0 0 24 24" width="12" height="12" fill="none">
                  <path d="M6.5 6.5l11 11M17.5 6.5l-11 11" stroke="currentColor" strokeWidth="2" strokeLinecap="round" />
                </svg>
              </button>
            )}
          </div>

          <div className="siu-model-list siu-scroll" ref={listRef}>
            {flat.length === 0 && <div className="siu-model-empty">No matching models</div>}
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
                      key={m.id}
                      type="button"
                      role="option"
                      aria-selected={isSelected}
                      data-active={isActive ? 'true' : 'false'}
                      className={`siu-model-option ${isSelected ? 'is-selected' : ''} ${isActive ? 'is-active' : ''}`}
                      onMouseEnter={() => setActiveIndex(idx)}
                      onClick={() => choose(m)}
                    >
                      <span className="siu-model-option-label">{m.label}</span>
                      {isSelected && (
                        <svg viewBox="0 0 24 24" width="13" height="13" fill="none" aria-hidden="true">
                          <path d="M5 12.5l4.2 4.2L19 7" stroke="currentColor" strokeWidth="2.1" strokeLinecap="round" strokeLinejoin="round" />
                        </svg>
                      )}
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
  models?: ModelOption[];
  model?: string;
  onModelChange?: (modelId: string) => void;
  agent?: AgentKind;
  working?: boolean;
  contextPercent?: number;
  placeholder?: string;
  disabled?: boolean;
  onSend: (text: string) => void;
  onStop?: () => void;
  onDraftChange?: (text: string) => void;
}

const MAX_TEXTAREA_HEIGHT = 200;

export const Composer = React.forwardRef<ComposerHandle, ComposerProps>(function Composer(
  {
    projectId,
    threadId,
    models,
    model,
    onModelChange,
    agent,
    working = false,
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
  const textareaRef = React.useRef<HTMLTextAreaElement | null>(null);
  const keyRef = React.useRef(key);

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
  }, [key, onDraftChange]);

  // Auto-resize whenever text changes.
  React.useEffect(() => {
    resize();
  }, [text, resize]);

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

  const submit = () => {
    const value = text.trim();
    if (!value || disabled || working) return;
    updateText('');
    onSend(value);
    window.setTimeout(() => textareaRef.current?.focus(), 0);
  };

  const onKeyDown = (e: React.KeyboardEvent<HTMLTextAreaElement>) => {
    if (e.key === 'Enter' && !e.shiftKey) {
      if (e.nativeEvent.isComposing) return;
      e.preventDefault();
      submit();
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
    <div className={`siu-composer-wrap ${focused ? 'is-focused' : ''}`}>
      <div className={`siu-composer ${focused ? 'is-focused' : ''} ${working ? 'is-working' : ''}`}>
        <textarea
          ref={textareaRef}
          className="siu-composer-input siu-scroll"
          value={text}
          rows={1}
          placeholder={placeholder}
          onChange={(e) => updateText(e.target.value)}
          onKeyDown={onKeyDown}
          onFocus={() => setFocused(true)}
          onBlur={() => setFocused(false)}
          disabled={disabled}
          aria-label="Message"
          spellCheck={false}
        />

        <div className="siu-composer-bar">
          <div className="siu-composer-left">
            <ModelSelect models={models} value={model} onChange={onModelChange} />
            {agent && (
              <span className="siu-composer-agent" title={`Lead agent: ${agentDisplayName(agent)}`}>
                <AgentIcon agent={agent} size={14} bare />
                <span>{agentDisplayName(agent)}</span>
              </span>
            )}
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

            {working ? (
              <button
                type="button"
                className="siu-composer-btn siu-composer-btn--stop"
                onClick={onStop}
                aria-label="Stop generating"
                title="Stop (interrupt)"
              >
                <span className="siu-composer-stop-square" aria-hidden="true" />
              </button>
            ) : (
              <button
                type="button"
                className="siu-composer-btn siu-composer-btn--send"
                onClick={submit}
                disabled={disabled || text.trim().length === 0}
                aria-label="Send message"
                title="Send (Enter)"
              >
                <svg viewBox="0 0 24 24" width="16" height="16" fill="none" aria-hidden="true">
                  <path d="M12 19V5M6 11l6-6 6 6" stroke="currentColor" strokeWidth="2.1" strokeLinecap="round" strokeLinejoin="round" />
                </svg>
              </button>
            )}
          </div>
        </div>
      </div>
      <div className="siu-composer-hint">
        <span>
          <kbd>Enter</kbd> 发送 · <kbd>Shift</kbd>+<kbd>Enter</kbd> 换行
        </span>
      </div>
    </div>
  );
});

export default Composer;
