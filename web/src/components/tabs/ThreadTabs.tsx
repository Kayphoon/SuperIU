import * as React from 'react';
import { useCallback, useEffect, useRef, useState } from 'react';
import type { WorkerThread } from '../../api/types';
import type { OpenTab } from './useOpenTabs';
// @ts-ignore -- CSS is bundled by esbuild / the host app bundler
import './ThreadTabs.css';

export interface ThreadTabsProps {
  tabs: OpenTab[];
  activeKey?: string;
  activeWorkers?: WorkerThread[];
  onSelect: (tab: OpenTab) => void;
  onClose: (key: string) => void;
  onCloseOthers?: (key: string) => void;
  onNewTab?: () => void;
}

type AgentKind = 'claude' | 'codex' | 'agy' | 'pi' | 'other';

function cx(...parts: Array<string | false | null | undefined>): string {
  return parts.filter(Boolean).join(' ');
}

function normalizeAgent(agent?: string): AgentKind {
  const a = (agent ?? '').trim().toLowerCase();
  if (a.includes('claude')) return 'claude';
  if (a.includes('codex') || a.includes('openai') || a.includes('gpt')) return 'codex';
  if (a.includes('agy') || a.includes('antigravity') || a.includes('gemini')) return 'agy';
  if (a === 'pi' || a.startsWith('pi-') || a.startsWith('pi_')) return 'pi';
  return 'other';
}

function agentLabel(agent?: string): string {
  switch (normalizeAgent(agent)) {
    case 'claude':
      return 'Claude';
    case 'codex':
      return 'Codex';
    case 'agy':
      return 'Agy';
    case 'pi':
      return 'Pi';
    default:
      return agent || 'Agent';
  }
}

function AgentBadge({ agent }: { agent?: string }) {
  const kind = normalizeAgent(agent);
  const label = agentLabel(agent);
  return (
    <span
      className={cx('siu-tab-agent', `siu-tab-agent-${kind}`)}
      title={label}
      role="img"
      aria-label={label}
    >
      {kind === 'other' ? (
        <span className="siu-tab-agent-fallback">{(agent || '?').trim().slice(0, 1).toUpperCase()}</span>
      ) : (
        <svg viewBox="0 0 16 16" aria-hidden="true" focusable="false">
          {kind === 'claude' && (
            <g fill="none" stroke="currentColor" strokeLinecap="round">
              <path d="M8 2.3v11.4M2.3 8h11.4M4.1 4.1l7.8 7.8M11.9 4.1l-7.8 7.8" strokeWidth="1.45" />
              <path d="M8 5V2.3M8 13.7V11M5 8H2.3M13.7 8H11" strokeWidth="1.1" opacity="0.55" />
            </g>
          )}
          {kind === 'codex' && (
            <g fill="none" stroke="currentColor" strokeLinecap="round" strokeLinejoin="round">
              <path d="M8 2.4l4.8 2.8v5.6L8 13.6l-4.8-2.8V5.2L8 2.4z" strokeWidth="1.15" />
              <path d="M8 5.2v5.6M5.6 6.6l4.8 2.8M10.4 6.6L5.6 9.4" strokeWidth="1.05" opacity="0.9" />
            </g>
          )}
          {kind === 'agy' && (
            <g fill="none" stroke="currentColor" strokeLinecap="round" strokeLinejoin="round">
              <path d="M8 2.6l5.2 10.2H10.6L8 7.5l-2.6 5.3H2.8L8 2.6z" fill="currentColor" strokeWidth="0.8" />
              <path d="M6.4 10.3h3.2" strokeWidth="1.2" />
            </g>
          )}
          {kind === 'pi' && (
            <g fill="none" stroke="currentColor" strokeLinecap="round" strokeLinejoin="round">
              <path d="M3.1 5.1h9.8" strokeWidth="1.55" />
              <path d="M6 5.1v5.7M10.1 5.1v4.2c0 .9.5 1.4 1.3 1.4h1.1" strokeWidth="1.5" />
            </g>
          )}
        </svg>
      )}
    </span>
  );
}

function CloseIcon() {
  return (
    <svg viewBox="0 0 12 12" aria-hidden="true" focusable="false">
      <path d="M2.6 2.6l6.8 6.8M9.4 2.6L2.6 9.4" fill="none" stroke="currentColor" strokeWidth="1.45" strokeLinecap="round" />
    </svg>
  );
}

function ArrowIcon({ direction }: { direction: 'left' | 'right' }) {
  return (
    <svg viewBox="0 0 12 12" width="12" height="12" aria-hidden="true" focusable="false">
      <path
        d={direction === 'left' ? 'M7.4 2.4L3.8 6l3.6 3.6' : 'M4.6 2.4L8.2 6 4.6 9.6'}
        fill="none"
        stroke="currentColor"
        strokeWidth="1.4"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
    </svg>
  );
}

function workerForTab(tab: OpenTab, workers?: WorkerThread[]): WorkerThread | undefined {
  if (!tab.threadId || !workers || workers.length === 0) return undefined;
  return (
    workers.find((w) => w.id === tab.threadId && w.projectId === tab.projectId) ??
    workers.find((w) => w.id === tab.threadId)
  );
}

function statusLabel(status: 'working' | 'needs_input'): string {
  return status === 'working' ? '运行中' : '待输入';
}

interface MenuState {
  key: string;
  x: number;
  y: number;
}

export function ThreadTabs({
  tabs,
  activeKey,
  activeWorkers,
  onSelect,
  onClose,
  onCloseOthers,
  onNewTab,
}: ThreadTabsProps) {
  const scrollerRef = useRef<HTMLDivElement | null>(null);
  const tabElsRef = useRef<Map<string, HTMLDivElement>>(new Map());
  const [hasOverflow, setHasOverflow] = useState(false);
  const [canScrollLeft, setCanScrollLeft] = useState(false);
  const [canScrollRight, setCanScrollRight] = useState(false);
  const [menu, setMenu] = useState<MenuState | null>(null);

  const updateScrollState = useCallback(() => {
    const el = scrollerRef.current;
    if (!el) {
      setHasOverflow(false);
      setCanScrollLeft(false);
      setCanScrollRight(false);
      return;
    }
    const max = el.scrollWidth - el.clientWidth;
    const overflow = max > 1;
    setHasOverflow(overflow);
    setCanScrollLeft(overflow && el.scrollLeft > 1);
    setCanScrollRight(overflow && el.scrollLeft < max - 1);
  }, []);

  useEffect(() => {
    updateScrollState();
    const el = scrollerRef.current;
    if (!el) return;
    el.addEventListener('scroll', updateScrollState, { passive: true });
    window.addEventListener('resize', updateScrollState);
    let observer: ResizeObserver | undefined;
    if (typeof ResizeObserver !== 'undefined') {
      observer = new ResizeObserver(() => updateScrollState());
      observer.observe(el);
    }
    return () => {
      el.removeEventListener('scroll', updateScrollState);
      window.removeEventListener('resize', updateScrollState);
      observer?.disconnect();
    };
  }, [updateScrollState]);

  useEffect(() => {
    updateScrollState();
    if (!activeKey) return;
    const el = tabElsRef.current.get(activeKey);
    const scroller = scrollerRef.current;
    if (!el || !scroller) return;
    const scrollerRect = scroller.getBoundingClientRect();
    const elRect = el.getBoundingClientRect();
    if (elRect.left < scrollerRect.left) {
      scroller.scrollTo({
        left: Math.max(0, scroller.scrollLeft + (elRect.left - scrollerRect.left) - 8),
        behavior: 'smooth',
      });
    } else if (elRect.right > scrollerRect.right) {
      scroller.scrollTo({
        left: scroller.scrollLeft + (elRect.right - scrollerRect.right) + 8,
        behavior: 'smooth',
      });
    }
  }, [activeKey, tabs, hasOverflow, updateScrollState]);

  useEffect(() => {
    if (!menu) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setMenu(null);
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [menu]);

  const scrollTabs = (direction: -1 | 1) => {
    const el = scrollerRef.current;
    if (!el) return;
    const delta = Math.max(140, Math.round(el.clientWidth * 0.65));
    el.scrollTo({ left: el.scrollLeft + direction * delta, behavior: 'smooth' });
  };

  const setTabRef = useCallback((key: string, node: HTMLDivElement | null) => {
    if (node) tabElsRef.current.set(key, node);
    else tabElsRef.current.delete(key);
  }, []);

  const handleTabKeyDown = (e: React.KeyboardEvent<HTMLDivElement>, tab: OpenTab) => {
    if (e.target !== e.currentTarget) return;
    if (e.key === 'Enter' || e.key === ' ') {
      e.preventDefault();
      onSelect(tab);
    } else if (e.key === 'Delete' || e.key === 'Backspace') {
      e.preventDefault();
      onClose(tab.key);
    }
  };

  const handleContextMenu = (e: React.MouseEvent<HTMLDivElement>, tab: OpenTab) => {
    e.preventDefault();
    e.stopPropagation();
    const width = 164;
    const height = 82;
    const x = typeof window !== 'undefined' ? Math.max(8, Math.min(e.clientX, window.innerWidth - width - 8)) : e.clientX;
    const y = typeof window !== 'undefined' ? Math.max(8, Math.min(e.clientY, window.innerHeight - height - 8)) : e.clientY;
    setMenu({ key: tab.key, x, y });
  };

  return (
    <div className="siu-thread-tabs">
      <div className="siu-tabs-bar" role="tablist" aria-label="打开的会话标签页">
        {hasOverflow && (
          <button
            type="button"
            className={cx('siu-tabs-arrow', 'is-left', !canScrollLeft && 'is-hidden')}
            aria-label="向左滚动标签页"
            aria-hidden={!canScrollLeft}
            title="向左滚动"
            tabIndex={canScrollLeft ? 0 : -1}
            disabled={!canScrollLeft}
            onClick={() => scrollTabs(-1)}
          >
            <ArrowIcon direction="left" />
          </button>
        )}

        <div className="siu-tabs-scroller" ref={scrollerRef} onScroll={updateScrollState}>
          <div className="siu-tabs-track">
            {tabs.length === 0 ? (
              <div className="siu-tabs-empty">暂无打开的会话</div>
            ) : (
              tabs.map((tab) => {
                const active = tab.key === activeKey;
                const worker = workerForTab(tab, activeWorkers);
                const status =
                  worker && (worker.status === 'working' || worker.status === 'needs_input')
                    ? worker.status
                    : undefined;
                return (
                  <div
                    key={tab.key}
                    ref={(node) => setTabRef(tab.key, node)}
                    role="tab"
                    aria-selected={active}
                    tabIndex={0}
                    className={cx('siu-thread-tab', active && 'is-active')}
                    title={tab.title}
                    onClick={() => onSelect(tab)}
                    onAuxClick={(e) => {
                      if (e.button === 1) {
                        e.preventDefault();
                        e.stopPropagation();
                        onClose(tab.key);
                      }
                    }}
                    onMouseDown={(e) => {
                      if (e.button === 1) e.preventDefault();
                    }}
                    onKeyDown={(e) => handleTabKeyDown(e, tab)}
                    onContextMenu={(e) => handleContextMenu(e, tab)}
                  >
                    <AgentBadge agent={tab.agent} />
                    <span className="siu-tab-title">{tab.title}</span>
                    {status && (
                      <span
                        className={cx('siu-tab-status', `is-${status}`)}
                        role="img"
                        aria-label={statusLabel(status)}
                      />
                    )}
                    <button
                      type="button"
                      className="siu-tab-close"
                      aria-label={`关闭 ${tab.title}`}
                      title="关闭标签页"
                      onClick={(e) => {
                        e.stopPropagation();
                        onClose(tab.key);
                      }}
                    >
                      <CloseIcon />
                    </button>
                  </div>
                );
              })
            )}
          </div>
        </div>

        {hasOverflow && (
          <button
            type="button"
            className={cx('siu-tabs-arrow', 'is-right', !canScrollRight && 'is-hidden')}
            aria-label="向右滚动标签页"
            aria-hidden={!canScrollRight}
            title="向右滚动"
            tabIndex={canScrollRight ? 0 : -1}
            disabled={!canScrollRight}
            onClick={() => scrollTabs(1)}
          >
            <ArrowIcon direction="right" />
          </button>
        )}

        {onNewTab && (
          <button
            type="button"
            className="siu-tabs-new"
            aria-label="新建标签页"
            title="新建标签页"
            onClick={onNewTab}
          >
            +
          </button>
        )}
      </div>

      {menu && (
        <div
          className="siu-tabs-menu-layer"
          onClick={() => setMenu(null)}
          onContextMenu={(e) => {
            e.preventDefault();
            setMenu(null);
          }}
        >
          <div
            className="siu-tabs-menu"
            role="menu"
            style={{ left: menu.x, top: menu.y }}
            onClick={(e) => e.stopPropagation()}
          >
            <button
              type="button"
              role="menuitem"
              className="siu-tabs-menu-item"
              onClick={() => {
                const key = menu.key;
                setMenu(null);
                onClose(key);
              }}
            >
              关闭标签页
            </button>
            <button
              type="button"
              role="menuitem"
              className="siu-tabs-menu-item"
              disabled={tabs.length <= 1 || !onCloseOthers}
              onClick={() => {
                const key = menu.key;
                setMenu(null);
                onCloseOthers?.(key);
              }}
            >
              关闭其他标签页
            </button>
          </div>
        </div>
      )}
    </div>
  );
}

export default ThreadTabs;
