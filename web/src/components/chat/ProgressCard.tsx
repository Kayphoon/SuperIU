import * as React from 'react';
import type { ProgressCardItem, ProgressCardPart } from '../../api/types';
import { AgentIcon } from './AgentIcon';

export interface ProgressCardProps {
  part: ProgressCardPart;
  onOpenThread?: (id: string) => void;
  defaultOpen?: boolean;
}

function statusLabel(status: ProgressCardItem['status']): string {
  switch (status) {
    case 'working':
      return 'Working';
    case 'done':
      return 'Done';
    case 'error':
      return 'Failed';
    case 'needs_input':
      return 'Needs input';
    case 'idle':
    default:
      return 'Idle';
  }
}

function pct(done?: number, total?: number): number {
  if (!total || total <= 0) return 0;
  return Math.max(0, Math.min(100, Math.round(((done ?? 0) / total) * 100)));
}

function ItemStatus({ status }: { status: ProgressCardItem['status'] }) {
  return (
    <span className={`siu-progress-item-status is-${status}`}>
      {status === 'working' && <span className="siu-spinner siu-spinner--xs" />}
      {status === 'done' && (
        <svg viewBox="0 0 24 24" width="11" height="11" fill="none" aria-hidden="true">
          <path d="M5 12.5l4.2 4.2L19 7" stroke="currentColor" strokeWidth="2.4" strokeLinecap="round" strokeLinejoin="round" />
        </svg>
      )}
      {status === 'error' && (
        <svg viewBox="0 0 24 24" width="11" height="11" fill="none" aria-hidden="true">
          <path d="M6.5 6.5l11 11M17.5 6.5l-11 11" stroke="currentColor" strokeWidth="2.4" strokeLinecap="round" />
        </svg>
      )}
      {status === 'needs_input' && <span className="siu-progress-item-dot" />}
      {status === 'idle' && <span className="siu-progress-item-dot" />}
      <span>{statusLabel(status)}</span>
    </span>
  );
}

function ProgressItemRow({
  item,
  onOpenThread,
}: {
  item: ProgressCardItem;
  onOpenThread?: (id: string) => void;
}) {
  const hasSteps = item.stepTotal !== undefined && item.stepTotal > 0;
  const stepPct = pct(item.stepDone, item.stepTotal);

  return (
    <button
      type="button"
      className="siu-progress-item"
      data-thread-id={item.threadId}
      onClick={(e) => {
        e.stopPropagation();
        onOpenThread?.(item.threadId);
      }}
      title={`查看会话：${item.title}`}
      aria-label={`查看会话：${item.title}`}
    >
      <AgentIcon agent={item.agent} size={20} className="siu-progress-item-icon" />
      <span className="siu-progress-item-main">
        <span className="siu-progress-item-top">
          <span className="siu-progress-item-title">{item.title}</span>
          <ItemStatus status={item.status} />
        </span>
        {hasSteps ? (
          <span className="siu-progress-item-steps">
            <span className="siu-progress-item-bar">
              <span className="siu-progress-item-bar-fill" style={{ width: `${stepPct}%` }} />
            </span>
            <span className="siu-progress-item-steps-text">
              {item.stepDone ?? 0}/{item.stepTotal}
            </span>
            {item.currentLine && <span className="siu-progress-item-line">{item.currentLine}</span>}
          </span>
        ) : (
          item.currentLine && <span className="siu-progress-item-line">{item.currentLine}</span>
        )}
      </span>
      <span className="siu-progress-item-open" aria-hidden="true">查看会话 ↗</span>
      <svg className="siu-progress-item-chevron" viewBox="0 0 24 24" width="12" height="12" fill="none" aria-hidden="true">
        <path d="M9 6l6 6-6 6" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" />
      </svg>
    </button>
  );
}

export function ProgressCard({ part, onOpenThread, defaultOpen = false }: ProgressCardProps) {
  const [open, setOpen] = React.useState(defaultOpen);
  const [hovered, setHovered] = React.useState(false);
  const total = part.totalCount || part.items.length;
  const done = part.doneCount ?? 0;
  const percent = pct(done, total);
  const allDone = total > 0 && done >= total;
  const avatars = part.items.slice(0, 4);
  const overflow = part.items.length - avatars.length;

  return (
    <div
      className={`siu-progress ${open ? 'is-open' : ''}`}
      onMouseEnter={() => setHovered(true)}
      onMouseLeave={() => setHovered(false)}
    >
      <button
        type="button"
        className="siu-progress-head"
        onClick={() => setOpen((v) => !v)}
        aria-expanded={open}
      >
        <span className="siu-progress-avatars" aria-hidden="true">
          {avatars.map((item, i) => (
            <span key={`${item.threadId}-${i}`} className="siu-progress-avatar">
              <AgentIcon agent={item.agent} size={18} bare />
            </span>
          ))}
          {overflow > 0 && <span className="siu-progress-avatar siu-progress-avatar--more">+{overflow}</span>}
        </span>

        <span className="siu-progress-summary">{part.summary || `${total} threads`}</span>

        <span className="siu-progress-bar" aria-hidden="true">
          <span
            className={`siu-progress-bar-fill ${allDone ? 'is-done' : ''}`}
            style={{ width: `${percent}%` }}
          />
        </span>

        <span className="siu-progress-count">
          {done}/{total}
        </span>

        <svg
          className="siu-progress-chevron"
          viewBox="0 0 24 24"
          width="14"
          height="14"
          fill="none"
          aria-hidden="true"
        >
          <path d="M9 6l6 6-6 6" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" />
        </svg>
      </button>

      {hovered && !open && part.items.length > 0 && (
        <div className="siu-progress-popover" role="tooltip">
          <div className="siu-progress-popover-title">
            {part.summary || `${total} threads`}
            <span>
              {done}/{total} done
            </span>
          </div>
          <div className="siu-progress-popover-list">
            {part.items.slice(0, 5).map((item, i) => (
              <div key={`${item.threadId}-${i}`} className="siu-progress-popover-row">
                <AgentIcon agent={item.agent} size={16} bare />
                <span className="siu-progress-popover-name">{item.title}</span>
                <ItemStatus status={item.status} />
              </div>
            ))}
            {part.items.length > 5 && (
              <div className="siu-progress-popover-more">+{part.items.length - 5} more</div>
            )}
          </div>
        </div>
      )}

      {open && (
        <div className="siu-progress-items">
          {part.items.map((item, i) => (
            <ProgressItemRow key={`${item.threadId}-${i}`} item={item} onOpenThread={onOpenThread} />
          ))}
        </div>
      )}
    </div>
  );
}

export default ProgressCard;
