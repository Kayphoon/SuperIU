import * as React from 'react';
import type { ToolGroupItem } from './groupMessages';
import { formatDurationMs, formatToolGroupSummary } from './groupMessages';
import { ToolCard } from './ToolCard';

export interface ToolGroupRowProps {
  group: ToolGroupItem;
}

function formatClock(iso?: string): string {
  if (!iso) return '';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '';
  const hh = String(d.getHours()).padStart(2, '0');
  const mm = String(d.getMinutes()).padStart(2, '0');
  return `${hh}:${mm}`;
}

function GroupGlyph() {
  return (
    <svg viewBox="0 0 24 24" width="14" height="14" fill="none" aria-hidden="true">
      <path
        d="M12 4.2l7.4 3.3L12 10.8 4.6 7.5 12 4.2z"
        stroke="currentColor"
        strokeWidth="1.5"
        strokeLinejoin="round"
      />
      <path
        d="M4.8 12L12 15.2 19.2 12M4.8 16.4L12 19.6l7.2-3.2"
        stroke="currentColor"
        strokeWidth="1.5"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
    </svg>
  );
}

export function ToolGroupRow({ group }: ToolGroupRowProps) {
  const [userExpanded, setUserExpanded] = React.useState<boolean | null>(null);
  const bodyId = React.useId();
  const expanded = userExpanded === null ? group.defaultExpanded : userExpanded;

  const summaryText = formatToolGroupSummary(group.summary);
  const durationText =
    group.summary.durationMs !== undefined ? formatDurationMs(group.summary.durationMs) : '';
  const metaText = durationText || formatClock(group.lastCreatedAt);

  const toggle = () => setUserExpanded(!expanded);

  return (
    <div
      className={`siu-tool-group ${expanded ? 'is-open' : ''} ${group.hasRunning ? 'is-running' : ''}`}
      data-tool-group={group.key}
    >
      <div className="siu-tool-group-head">
        <button
          type="button"
          className="siu-tool-group-toggle"
          aria-expanded={expanded}
          aria-controls={bodyId}
          onClick={toggle}
        >
          <span className="siu-tool-group-icon" aria-hidden="true">
            <GroupGlyph />
          </span>
          <span className="siu-tool-group-summary">{summaryText}</span>
          {metaText && <span className="siu-tool-group-meta">{metaText}</span>}
          <svg
            className="siu-tool-group-chevron"
            viewBox="0 0 24 24"
            width="14"
            height="14"
            fill="none"
            aria-hidden="true"
          >
            <path
              d="M9 6l6 6-6 6"
              stroke="currentColor"
              strokeWidth="1.8"
              strokeLinecap="round"
              strokeLinejoin="round"
            />
          </svg>
        </button>
        {expanded && (
          <button
            type="button"
            className="siu-tool-group-collapse"
            onClick={() => setUserExpanded(false)}
          >
            收起
          </button>
        )}
      </div>

      {expanded && (
        <div className="siu-tool-group-body" id={bodyId}>
          {group.tools.map((tool, index) => (
            <div className="siu-part siu-part-tool" key={tool.id || `group-tool-${index}`}>
              <ToolCard tool={tool} />
            </div>
          ))}
        </div>
      )}
    </div>
  );
}

export default ToolGroupRow;
