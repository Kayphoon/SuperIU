import * as React from 'react';

export interface ThinkingBlockProps {
  text: string;
  durationMs?: number;
  defaultOpen?: boolean;
}

function formatDuration(ms?: number): string {
  if (ms === undefined || ms === null || Number.isNaN(ms)) return '';
  if (ms < 1000) return `${Math.max(0, Math.round(ms))}ms`;
  const s = ms / 1000;
  if (s < 60) return `${s.toFixed(s < 10 ? 1 : 0)}s`;
  const m = Math.floor(s / 60);
  const rest = Math.round(s % 60);
  return `${m}m ${rest}s`;
}

export function ThinkingBlock({ text, durationMs, defaultOpen = false }: ThinkingBlockProps) {
  const [open, setOpen] = React.useState(defaultOpen);
  const duration = formatDuration(durationMs);

  return (
    <div className={`siu-thinking ${open ? 'is-open' : ''}`}>
      <button
        type="button"
        className="siu-thinking-head"
        onClick={() => setOpen((v) => !v)}
        aria-expanded={open}
      >
        <span className="siu-thinking-icon" aria-hidden="true">
          <svg viewBox="0 0 24 24" width="13" height="13" fill="none">
            <path
              d="M9.2 18.2h5.6M10 21h4M12 3a6.4 6.4 0 00-3.8 11.5c.5.4.8 1 .8 1.7h6c0-.7.3-1.3.8-1.7A6.4 6.4 0 0012 3z"
              stroke="currentColor"
              strokeWidth="1.6"
              strokeLinecap="round"
              strokeLinejoin="round"
            />
          </svg>
        </span>
        <span className="siu-thinking-label">Thought</span>
        {duration && <span className="siu-thinking-duration">for {duration}</span>}
        <svg
          className="siu-thinking-chevron"
          viewBox="0 0 24 24"
          width="13"
          height="13"
          fill="none"
          aria-hidden="true"
        >
          <path d="M9 6l6 6-6 6" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" />
        </svg>
      </button>
      {open && (
        <div className="siu-thinking-body siu-scroll">
          {text.split('\n').map((line, i) => (
            <p key={i} className="siu-thinking-line">
              {line || '\u00a0'}
            </p>
          ))}
        </div>
      )}
    </div>
  );
}

export default ThinkingBlock;
