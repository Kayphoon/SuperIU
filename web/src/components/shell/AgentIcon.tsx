import * as React from 'react';
import type { ApiBridge, TaskStatus } from '../../api/types';

export type AgentIconSize = 'xs' | 'sm' | 'md';

export function cx(...parts: Array<string | false | null | undefined>): string {
  return parts.filter(Boolean).join(' ');
}

export function resolveBridge(bridge?: ApiBridge): ApiBridge | undefined {
  if (bridge) return bridge;
  if (typeof window !== 'undefined' && window.superiu) return window.superiu;
  return undefined;
}

export function normalizeAgent(agent?: string): 'claude' | 'codex' | 'agy' | 'pi' | 'other' {
  const a = (agent ?? '').trim().toLowerCase();
  if (a.includes('claude')) return 'claude';
  if (a.includes('codex') || a.includes('openai') || a.includes('gpt')) return 'codex';
  if (a.includes('agy') || a.includes('antigravity') || a.includes('gemini')) return 'agy';
  if (a === 'pi' || a.startsWith('pi-') || a.startsWith('pi_')) return 'pi';
  return 'other';
}

export function agentLabel(agent?: string): string {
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

export function agentLongLabel(agent?: string): string {
  switch (normalizeAgent(agent)) {
    case 'claude':
      return 'Claude Code';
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

export function AgentIcon({
  agent,
  size = 'sm',
  title,
}: {
  agent?: string;
  size?: AgentIconSize;
  title?: string;
}) {
  const kind = normalizeAgent(agent);
  const label = title ?? agentLabel(agent);
  return (
    <span
      className={cx('siu-agent-icon', `siu-agent-${kind}`, `siu-agent-${size}`)}
      title={label}
      role="img"
      aria-label={label}
    >
      {kind === 'other' ? (
        <span className="siu-agent-fallback">{(agent || '?').trim().slice(0, 1).toUpperCase()}</span>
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

export function AgentIconStack({
  agents,
  size = 'xs',
  max = 3,
}: {
  agents?: Array<string | undefined>;
  size?: AgentIconSize;
  max?: number;
}) {
  const list = (agents ?? []).filter((a): a is string => Boolean(a));
  if (list.length === 0) return null;
  const unique: string[] = [];
  for (const a of list) {
    const kind = normalizeAgent(a);
    if (!unique.some((u) => normalizeAgent(u) === kind)) unique.push(a);
  }
  const shown = unique.slice(0, max);
  const rest = unique.length - shown.length;
  return (
    <span className="siu-agent-stack">
      {shown.map((a, i) => (
        <AgentIcon key={`${a}-${i}`} agent={a} size={size} />
      ))}
      {rest > 0 && <span className="siu-agent-stack-more">+{rest}</span>}
    </span>
  );
}

export function statusLabel(status?: string): string {
  switch (status) {
    case 'working':
      return '运行中';
    case 'needs_input':
      return '待输入';
    case 'done':
      return '已完成';
    case 'error':
      return '出错';
    case 'idle':
      return '空闲';
    case 'unknown':
      return '未知';
    case 'todo':
      return '待开始';
    case 'review':
      return '待验收';
    default:
      return '未知';
  }
}

export function StatusDot({
  status,
  spinner = false,
  title,
}: {
  status?: string;
  spinner?: boolean;
  title?: string;
}) {
  const s = status || 'idle';
  const label = title ?? statusLabel(s);
  if (spinner && s === 'working') {
    return <span className="siu-status-spinner" role="img" aria-label={label} title={label} />;
  }
  return <span className={cx('siu-status-dot', `is-${s}`)} role="img" aria-label={label} title={label} />;
}

export const TASK_COLUMNS: Array<{ status: TaskStatus; label: string; dot: string }> = [
  { status: 'todo', label: '待开始', dot: 'todo' },
  { status: 'running', label: '进行中', dot: 'working' },
  { status: 'review', label: '待验收', dot: 'review' },
  { status: 'done', label: '已完成', dot: 'done' },
];

export function taskStatusLabel(status: TaskStatus): string {
  return TASK_COLUMNS.find((c) => c.status === status)?.label ?? '未知';
}

export function taskStatusDot(status: TaskStatus): string {
  return TASK_COLUMNS.find((c) => c.status === status)?.dot ?? 'idle';
}

export function formatRelative(iso?: string): string {
  if (!iso) return '';
  const t = Date.parse(iso);
  if (Number.isNaN(t)) return iso;
  const diff = Date.now() - t;
  if (diff < 0) return '刚刚';
  if (diff < 60_000) return '刚刚';
  if (diff < 3_600_000) return `${Math.floor(diff / 60_000)} 分钟前`;
  if (diff < 86_400_000) return `${Math.floor(diff / 3_600_000)} 小时前`;
  return `${Math.floor(diff / 86_400_000)} 天前`;
}

export function basename(path: string): string {
  const clean = path.replace(/\/+$/, '');
  const i = clean.lastIndexOf('/');
  return i >= 0 ? clean.slice(i + 1) || clean : clean;
}

export function dirname(path: string): string {
  const clean = path.replace(/\/+$/, '');
  const i = clean.lastIndexOf('/');
  return i > 0 ? clean.slice(0, i) : '';
}

export function fileSize(bytes?: number): string {
  if (typeof bytes !== 'number' || Number.isNaN(bytes)) return '';
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(bytes < 10240 ? 1 : 0)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}
