import React, { useEffect, useMemo, useRef, useState } from 'react';
import type { ApiBridge } from '../../api/types';
import './usage.css';

export interface UsageSessionStats {
  threadId: string;
  title?: string;
  agent?: string;
  model?: string;
  totalTokens: number;
  inputTokens: number;
  outputTokens: number;
  cacheReadTokens: number;
  cacheWriteTokens?: number;
  costUSD: number;
  contextWindow?: number;
  lastContextTokens?: number;
}

export interface UsageStats {
  ok: boolean;
  totalTokens: number;
  inputTokens: number;
  outputTokens: number;
  cacheReadTokens: number;
  cacheWriteTokens?: number;
  costUSD: number;
  contextWindow: number;
  lastContextTokens: number;
  sessions: UsageSessionStats[];
  updatedAt?: string;
}

export interface UsageBadgeProps {
  projectId: string;
  threadId?: string;
  bridge?: ApiBridge;
  compact?: boolean;
}

interface UsageApi {
  getUsageStats?: (params: { projectId: string; threadId?: string }) => Promise<UsageStats>;
}

function resolveUsageApi(bridge?: ApiBridge): UsageApi | undefined {
  if (bridge) {
    const api = bridge as unknown as UsageApi;
    if (typeof api.getUsageStats === 'function') return api;
  }
  if (typeof window !== 'undefined') {
    const win = window as unknown as {
      superiu?: UsageApi;
      __SUPERIU_API_BASE__?: string;
    };
    if (win.superiu && typeof win.superiu.getUsageStats === 'function') return win.superiu;
  }
  return undefined;
}

function formatInt(n: number): string {
  const v = Math.max(0, Math.round(Number.isFinite(n) ? n : 0));
  return String(v).replace(/\B(?=(\d{3})+(?!\d))/g, ',');
}

function formatWindow(n: number): string {
  const v = Math.max(0, Math.round(Number.isFinite(n) ? n : 0));
  if (v >= 1_000_000 && v % 1_000_000 === 0) return `${v / 1_000_000}M`;
  if (v >= 1000 && v % 1000 === 0) return `${v / 1000}k`;
  return formatInt(v);
}

function formatTokensShort(n: number): string {
  const v = Math.max(0, Number.isFinite(n) ? n : 0);
  if (v >= 1_000_000) return `${(v / 1_000_000).toFixed(2)}M`;
  if (v >= 1000) return `${(v / 1000).toFixed(1)}k`;
  return formatInt(v);
}

function formatCost(usd: number): string {
  const v = Number.isFinite(usd) ? Math.max(0, usd) : 0;
  if (v >= 100) return `$${v.toFixed(2)}`;
  return `$${v.toFixed(4)}`;
}

function formatTime(iso?: string): string {
  if (!iso) return '';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '';
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`;
}

function toneFor(pct: number): 'low' | 'mid' | 'high' {
  if (pct >= 85) return 'high';
  if (pct >= 60) return 'mid';
  return 'low';
}

const RING_R = 8;
const RING_C = 2 * Math.PI * RING_R;

export function UsageBadge({ projectId, threadId, bridge, compact = false }: UsageBadgeProps) {
  const [stats, setStats] = useState<UsageStats | null>(null);
  const [open, setOpen] = useState(false);
  const [align, setAlign] = useState<'left' | 'right'>('left');
  const wrapRef = useRef<HTMLDivElement | null>(null);

  useEffect(() => {
    let cancelled = false;
    let controller: AbortController | null = null;

    const load = async () => {
      if (!projectId) return;
      if (typeof document !== 'undefined' && document.visibilityState === 'hidden') return;
      controller?.abort();
      const ctrl = new AbortController();
      controller = ctrl;
      try {
        const api = resolveUsageApi(bridge);
        let data: UsageStats | null = null;
        if (api && typeof api.getUsageStats === 'function') {
          data = await api.getUsageStats({ projectId, threadId: threadId || undefined });
        } else {
          const base =
            typeof window !== 'undefined' && (window as unknown as { __SUPERIU_API_BASE__?: string }).__SUPERIU_API_BASE__
              ? String((window as unknown as { __SUPERIU_API_BASE__?: string }).__SUPERIU_API_BASE__)
              : '';
          const res = await fetch(`${base}/api/getUsageStats`, {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ projectId, threadId: threadId || undefined }),
            signal: ctrl.signal,
          });
          if (!res.ok) {
            if (!cancelled) setStats(null);
            return;
          }
          data = (await res.json()) as UsageStats;
        }
        if (cancelled || ctrl.signal.aborted) return;
        if (data && data.ok !== false) setStats(data);
        else setStats(null);
      } catch {
        // 404 / unsupported / network failures hide the badge silently.
        if (!cancelled) setStats(null);
      }
    };

    void load();
    const timer = window.setInterval(() => {
      void load();
    }, 15000);
    const onVisibility = () => {
      if (document.visibilityState === 'visible') void load();
    };
    document.addEventListener('visibilitychange', onVisibility);
    return () => {
      cancelled = true;
      controller?.abort();
      window.clearInterval(timer);
      document.removeEventListener('visibilitychange', onVisibility);
    };
  }, [bridge, projectId, threadId]);

  useEffect(() => {
    if (!open) return;
    const onDown = (ev: MouseEvent) => {
      if (wrapRef.current && !wrapRef.current.contains(ev.target as Node)) setOpen(false);
    };
    const onKey = (ev: KeyboardEvent) => {
      if (ev.key === 'Escape') setOpen(false);
    };
    document.addEventListener('mousedown', onDown);
    document.addEventListener('keydown', onKey);
    return () => {
      document.removeEventListener('mousedown', onDown);
      document.removeEventListener('keydown', onKey);
    };
  }, [open]);

  const sessions = useMemo(() => {
    const list = stats && Array.isArray(stats.sessions) ? [...stats.sessions] : [];
    return list.sort((a, b) => (b.totalTokens || 0) - (a.totalTokens || 0));
  }, [stats]);

  if (!stats) return null;
  const totalTokens = Number(stats.totalTokens) || 0;
  const inputTokens = Number(stats.inputTokens) || 0;
  const outputTokens = Number(stats.outputTokens) || 0;
  const cacheReadTokens = Number(stats.cacheReadTokens) || 0;
  const cacheWriteTokens = Number(stats.cacheWriteTokens) || 0;
  const costUSD = Number(stats.costUSD) || 0;
  const lastContext = Number(stats.lastContextTokens) || 0;
  const contextWindow = Number(stats.contextWindow) > 0 ? Number(stats.contextWindow) : 200000;
  if (totalTokens <= 0 && lastContext <= 0 && sessions.length === 0) return null;

  const pct = contextWindow > 0 ? Math.max(0, Math.min(100, (lastContext / contextWindow) * 100)) : 0;
  const tone = toneFor(pct);
  const dash = (pct / 100) * RING_C;
  const isAggregate = !threadId || sessions.length > 1;
  const firstModel = stats.sessions?.find((s) => s.model)?.model;

  const toggleOpen = () => {
    if (!open && wrapRef.current && typeof window !== 'undefined') {
      const rect = wrapRef.current.getBoundingClientRect();
      setAlign(window.innerWidth - rect.left >= 340 ? 'left' : 'right');
    }
    setOpen((v) => !v);
  };

  return (
    <div className={`siu-usage${compact ? ' is-compact' : ''}`} ref={wrapRef}>
      <button
        type="button"
        className="siu-usage-badge"
        onClick={toggleOpen}
        aria-expanded={open}
        aria-haspopup="dialog"
        title={`上下文 ${formatInt(lastContext)} / ${formatInt(contextWindow)} tokens (${pct.toFixed(1)}%) · 累计 ${formatInt(totalTokens)} tokens · ${formatCost(costUSD)}`}
      >
        <span className={`siu-usage-ring-wrap tone-${tone}`}>
          <svg className="siu-usage-ring" width="20" height="20" viewBox="0 0 20 20" aria-hidden="true">
            <circle
              className="siu-usage-ring-track"
              cx="10"
              cy="10"
              r={RING_R}
              fill="none"
              stroke="currentColor"
              strokeOpacity="0.2"
              strokeWidth="2.4"
            />
            <circle
              className="siu-usage-ring-value"
              cx="10"
              cy="10"
              r={RING_R}
              fill="none"
              stroke="currentColor"
              strokeWidth="2.4"
              strokeLinecap="round"
              strokeDasharray={`${dash} ${Math.max(0, RING_C - dash)}`}
              transform="rotate(-90 10 10)"
            />
          </svg>
        </span>
        <span className="siu-usage-badge-ctx">⬡ {formatInt(lastContext)} / {formatWindow(contextWindow)}</span>
        {!compact && (
          <>
            <span className="siu-usage-badge-sep" aria-hidden="true">·</span>
            <span className="siu-usage-badge-total">{formatTokensShort(totalTokens)} tok</span>
            <span className="siu-usage-badge-sep" aria-hidden="true">·</span>
            <span className="siu-usage-badge-cost">{formatCost(costUSD)}</span>
          </>
        )}
      </button>

      {open && (
        <div
          className={`siu-usage-popover is-align-${align}`}
          role="dialog"
          aria-label="会话 Token 用量统计"
        >
          <div className="siu-usage-pop-head">
            <div>
              <div className="siu-usage-pop-title">{isAggregate ? '项目 Token 用量' : '会话 Token 用量'}</div>
              <div className="siu-usage-pop-sub">
                {isAggregate ? `${sessions.length} 个会话` : firstModel || sessions[0]?.title || '当前会话'}
              </div>
            </div>
            <span className="siu-usage-pop-cost">{formatCost(costUSD)}</span>
          </div>

          <div className="siu-usage-pop-section">
            <div className="siu-usage-pop-row">
              <span>Context 上下文</span>
              <span className="siu-usage-mono">
                {formatInt(lastContext)} / {formatInt(contextWindow)} ({pct.toFixed(1)}%)
              </span>
            </div>
            <div
              className="siu-usage-bar"
              role="progressbar"
              aria-valuemin={0}
              aria-valuemax={100}
              aria-valuenow={Math.round(pct)}
            >
              <div className={`siu-usage-bar-fill tone-${tone}`} style={{ width: `${pct}%` }} />
            </div>
            <div className="siu-usage-pop-hint">
              剩余上下文 {formatInt(Math.max(0, contextWindow - lastContext))} tokens
            </div>
          </div>

          <div className="siu-usage-pop-section">
            <div className="siu-usage-pop-label">累计消耗</div>
            <div className="siu-usage-total-line">
              <span className="siu-usage-mono siu-usage-total-num">{formatInt(totalTokens)}</span>
              <span>tokens</span>
            </div>
            <div className="siu-usage-breakdown">
              <span>
                输入 <b className="siu-usage-mono">{formatInt(inputTokens)}</b>
              </span>
              <span className="siu-usage-dot" aria-hidden="true">·</span>
              <span>
                输出 <b className="siu-usage-mono">{formatInt(outputTokens)}</b>
              </span>
              <span className="siu-usage-dot" aria-hidden="true">·</span>
              <span>
                缓存 <b className="siu-usage-mono">{formatInt(cacheReadTokens)}</b>
              </span>
              {cacheWriteTokens > 0 && (
                <>
                  <span className="siu-usage-dot" aria-hidden="true">·</span>
                  <span>
                    缓存写 <b className="siu-usage-mono">{formatInt(cacheWriteTokens)}</b>
                  </span>
                </>
              )}
            </div>
            <div className="siu-usage-cost-row">
              <span>费用</span>
              <b className="siu-usage-mono siu-usage-cost">{formatCost(costUSD)}</b>
            </div>
          </div>

          {isAggregate && sessions.length > 0 && (
            <div className="siu-usage-pop-section siu-usage-sessions">
              <div className="siu-usage-pop-label">会话排行（{sessions.length}）</div>
              <div className="siu-usage-session-list">
                {sessions.map((s, idx) => (
                  <div className="siu-usage-session-row" key={s.threadId || `${s.title || 'session'}-${idx}`}>
                    <span className="siu-usage-session-title" title={s.title || s.threadId}>
                      {s.title || s.threadId || '未命名会话'}
                    </span>
                    <span className="siu-usage-session-tok siu-usage-mono">{formatInt(s.totalTokens || 0)}</span>
                    <span className="siu-usage-session-cost siu-usage-mono">{formatCost(s.costUSD || 0)}</span>
                  </div>
                ))}
              </div>
            </div>
          )}

          <div className="siu-usage-pop-foot">
            每 15 秒刷新{stats.updatedAt ? ` · 更新于 ${formatTime(stats.updatedAt)}` : ''}
          </div>
        </div>
      )}
    </div>
  );
}

export default UsageBadge;
