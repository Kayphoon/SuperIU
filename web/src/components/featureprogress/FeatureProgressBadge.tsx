import React, { useEffect, useMemo, useRef, useState } from 'react';
import type { ApiBridge, FeatureProgressData, FeatureProgressItem } from '../../api/types';
import './featureprogress.css';

export interface FeatureProgressBadgeProps {
  projectId?: string;
  bridge?: ApiBridge;
}

interface FeatureProgressApi {
  getFeatureProgress?: (req: { projectId?: string }) => Promise<FeatureProgressData>;
}

function resolveFeatureProgressApi(bridge?: ApiBridge): FeatureProgressApi | undefined {
  if (bridge) {
    const api = bridge as unknown as FeatureProgressApi;
    if (typeof api.getFeatureProgress === 'function') return api;
  }
  if (typeof window !== 'undefined') {
    const win = window as unknown as {
      superiu?: FeatureProgressApi;
      __SUPERIU_API_BASE__?: string;
    };
    if (win.superiu && typeof win.superiu.getFeatureProgress === 'function') return win.superiu;
  }
  return undefined;
}

function apiBase(): string {
  if (typeof window === 'undefined') return '';
  return (window as unknown as { __SUPERIU_API_BASE__?: string }).__SUPERIU_API_BASE__ || '';
}

function shortSha(sha?: string): string {
  const v = (sha || '').trim();
  if (!v) return '—';
  return v.length > 7 ? v.slice(0, 7) : v;
}

function branchLabel(item: FeatureProgressItem): string {
  const branch = (item.branch || '').replace(/^refs\/heads\//, '').trim();
  if (branch) return branch;
  return shortSha(item.sha);
}

function pct(part: number, total: number): string {
  if (!Number.isFinite(part) || !Number.isFinite(total) || total <= 0) return '0%';
  return `${Math.max(0, Math.min(100, (part / total) * 100))}%`;
}

const GROUPS: Array<{ status: FeatureProgressItem['status']; title: string }> = [
  { status: 'doneUnmerged', title: '待合并' },
  { status: 'working', title: '开发中' },
  { status: 'merged', title: '已合入 master' },
];

export function FeatureProgressBadge({ projectId, bridge }: FeatureProgressBadgeProps) {
  const [data, setData] = useState<FeatureProgressData | null>(null);
  const [open, setOpen] = useState(false);
  const [align, setAlign] = useState<'left' | 'right'>('right');
  const wrapRef = useRef<HTMLDivElement | null>(null);

  useEffect(() => {
    let cancelled = false;
    let controller: AbortController | null = null;

    const load = async () => {
      if (typeof document !== 'undefined' && document.visibilityState === 'hidden') return;
      controller?.abort();
      const ctrl = new AbortController();
      controller = ctrl;
      try {
        const api = resolveFeatureProgressApi(bridge);
        let next: FeatureProgressData | null = null;
        if (api && typeof api.getFeatureProgress === 'function') {
          next = await api.getFeatureProgress({ projectId: projectId || undefined });
        } else {
          const res = await fetch(`${apiBase()}/api/getFeatureProgress`, {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ projectId: projectId || undefined }),
            signal: ctrl.signal,
          });
          if (!res.ok) return;
          next = (await res.json()) as FeatureProgressData;
        }
        if (cancelled || ctrl.signal.aborted) return;
        if (next && next.ok !== false && next.counts) setData(next);
      } catch {
        // Unsupported / network failure: keep the last known counts.
      }
    };

    void load();
    const timer = window.setInterval(() => {
      void load();
    }, 5000);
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
  }, [bridge, projectId]);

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

  const grouped = useMemo(() => {
    const features = data?.features ?? [];
    const map: Record<FeatureProgressItem['status'], FeatureProgressItem[]> = {
      doneUnmerged: [],
      working: [],
      merged: [],
    };
    for (const f of features) {
      if (f.status in map) map[f.status].push(f);
    }
    return map;
  }, [data]);

  if (!data || !data.counts) return null;

  const counts = data.counts;
  const total = Number(counts.total) || 0;
  const working = Number(counts.working) || 0;
  const doneUnmerged = Number(counts.doneUnmerged) || 0;
  const merged = Number(counts.merged) || 0;
  const done = merged + doneUnmerged;

  const toggleOpen = () => {
    if (!open && wrapRef.current && typeof window !== 'undefined') {
      const rect = wrapRef.current.getBoundingClientRect();
      setAlign(window.innerWidth - rect.right >= 360 ? 'left' : 'right');
    }
    setOpen((v) => !v);
  };

  return (
    <div className="siu-fp" ref={wrapRef}>
      <button
        type="button"
        className="siu-fp-badge"
        onClick={toggleOpen}
        aria-expanded={open}
        aria-haspopup="dialog"
        aria-label={`功能进度：已进 master ${merged} 个，待合并 ${doneUnmerged} 个，开发中 ${working} 个`}
        title="功能进度"
      >
        <span className="siu-fp-ratio" aria-hidden="true">
          <span className="siu-fp-ratio-seg tone-merged" style={{ width: pct(merged, total) }} />
          <span className="siu-fp-ratio-seg tone-pending" style={{ width: pct(doneUnmerged, total) }} />
          <span className="siu-fp-ratio-seg tone-working" style={{ width: pct(working, total) }} />
        </span>
        <span className="siu-fp-part">
          <span className="siu-fp-num tone-merged">{merged}</span>
          <span className="siu-fp-label">已进 master</span>
        </span>
        <span className="siu-fp-sep" aria-hidden="true">·</span>
        <span className="siu-fp-part">
          <span className="siu-fp-num tone-pending">{doneUnmerged}</span>
          <span className="siu-fp-label">待合并</span>
        </span>
        <span className="siu-fp-sep" aria-hidden="true">·</span>
        <span className="siu-fp-part">
          <span className="siu-fp-num tone-working">{working}</span>
          <span className="siu-fp-label">开发中</span>
        </span>
      </button>

      {open && (
        <div
          className={`siu-fp-popover is-align-${align}`}
          role="dialog"
          aria-label="功能进度详情"
        >
          <div className="siu-fp-summary">
            <div className="siu-fp-summary-main">
              已写完功能：<span className="siu-fp-summary-num">{done}</span> 个
            </div>
            <div className="siu-fp-summary-sub">
              其中已合并 master <span className="siu-fp-num tone-merged">{merged}</span> 个、待合并{' '}
              <span className="siu-fp-num tone-pending">{doneUnmerged}</span> 个
            </div>
            <div className="siu-fp-summary-meta">
              <span>
                正在开发：<span className="siu-fp-num tone-working">{working}</span> 个
              </span>
              <span className="siu-fp-meta-sep" aria-hidden="true">·</span>
              <span>
                master <span className="siu-fp-mono">{shortSha(data.masterSha)}</span>
              </span>
              <span className="siu-fp-meta-sep" aria-hidden="true">·</span>
              <span>5 秒刷新</span>
            </div>
          </div>

          <div className="siu-fp-groups">
            {GROUPS.map((group) => {
              const list = grouped[group.status];
              return (
                <div className="siu-fp-group" key={group.status}>
                  <div className="siu-fp-group-title">
                    {group.title}（{list.length}）
                  </div>
                  {list.map((f) => (
                    <div className="siu-fp-row" key={f.id}>
                      <span className={`siu-fp-dot tone-${f.status}`} aria-hidden="true" />
                      <span className="siu-fp-title" title={f.title}>
                        {f.title}
                      </span>
                      <span className="siu-fp-branch" title={f.branch || f.sha}>
                        {branchLabel(f)}
                      </span>
                    </div>
                  ))}
                </div>
              );
            })}
          </div>
        </div>
      )}
    </div>
  );
}

export default FeatureProgressBadge;
