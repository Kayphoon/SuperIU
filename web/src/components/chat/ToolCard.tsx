import * as React from 'react';
import type { ToolPart } from '../../api/types';
import { CopyButton } from './Markdown';

export interface ToolCardProps {
  tool: ToolPart;
  defaultOpen?: boolean;
}

const RESULT_PREVIEW_LINES = 12;

function toolIconName(name: string): string {
  const n = name.toLowerCase();
  if (n === 'bash' || n === 'shell' || n === 'exec' || n === 'run') return 'bash';
  if (n === 'read' || n === 'view' || n === 'cat') return 'read';
  if (n === 'edit' || n === 'str_replace' || n === 'patch') return 'edit';
  if (n === 'write' || n === 'create' || n === 'write_file') return 'write';
  if (n === 'grep' || n === 'rg' || n === 'search' || n === 'glob') return 'search';
  if (n === 'webfetch' || n === 'websearch' || n === 'fetch') return 'web';
  if (n === 'task' || n === 'agent' || n === 'superiud') return 'agent';
  return 'generic';
}

function ToolGlyph({ kind }: { kind: string }) {
  switch (kind) {
    case 'bash':
      return (
        <svg viewBox="0 0 24 24" width="14" height="14" fill="none" aria-hidden="true">
          <rect x="3" y="4.5" width="18" height="15" rx="2.5" stroke="currentColor" strokeWidth="1.6" />
          <path d="M7 9.5l3 2.6-3 2.6M12.5 15h4.5" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" strokeLinejoin="round" />
        </svg>
      );
    case 'read':
      return (
        <svg viewBox="0 0 24 24" width="14" height="14" fill="none" aria-hidden="true">
          <path d="M6 3.5h8l4 4v13H6z" stroke="currentColor" strokeWidth="1.6" strokeLinejoin="round" />
          <path d="M14 3.5v4h4M9 12h6M9 15.5h6" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" />
        </svg>
      );
    case 'edit':
      return (
        <svg viewBox="0 0 24 24" width="14" height="14" fill="none" aria-hidden="true">
          <path d="M4 20l1-4L16.5 4.5a1.8 1.8 0 012.6 0l.4.4a1.8 1.8 0 010 2.6L8 19l-4 1z" stroke="currentColor" strokeWidth="1.6" strokeLinejoin="round" />
          <path d="M14.5 6.5l3 3" stroke="currentColor" strokeWidth="1.5" />
        </svg>
      );
    case 'write':
      return (
        <svg viewBox="0 0 24 24" width="14" height="14" fill="none" aria-hidden="true">
          <path d="M6 3.5h8l4 4v13H6z" stroke="currentColor" strokeWidth="1.6" strokeLinejoin="round" />
          <path d="M14 3.5v4h4M12 11v6M9 14h6" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" />
        </svg>
      );
    case 'search':
      return (
        <svg viewBox="0 0 24 24" width="14" height="14" fill="none" aria-hidden="true">
          <circle cx="10.5" cy="10.5" r="5.8" stroke="currentColor" strokeWidth="1.6" />
          <path d="M15 15l4.5 4.5" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" />
        </svg>
      );
    case 'web':
      return (
        <svg viewBox="0 0 24 24" width="14" height="14" fill="none" aria-hidden="true">
          <circle cx="12" cy="12" r="8.5" stroke="currentColor" strokeWidth="1.6" />
          <path d="M3.8 12h16.4M12 3.5c2.6 2.5 3.8 5.3 3.8 8.5s-1.2 6-3.8 8.5c-2.6-2.5-3.8-5.3-3.8-8.5S9.4 6 12 3.5z" stroke="currentColor" strokeWidth="1.4" />
        </svg>
      );
    case 'agent':
      return (
        <svg viewBox="0 0 24 24" width="14" height="14" fill="none" aria-hidden="true">
          <rect x="4" y="7" width="16" height="12" rx="3" stroke="currentColor" strokeWidth="1.6" />
          <path d="M12 3.5V7M8.5 12.5h.01M15.5 12.5h.01M9 16h6" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" />
        </svg>
      );
    default:
      return (
        <svg viewBox="0 0 24 24" width="14" height="14" fill="none" aria-hidden="true">
          <path d="M14.7 6.3a4.5 4.5 0 00-6 5.9L4 17l3 3 4.8-4.7a4.5 4.5 0 005.9-6l-2.9 2.9-2.4-.4-.4-2.4 2.7-3.1z" stroke="currentColor" strokeWidth="1.5" strokeLinejoin="round" />
        </svg>
      );
  }
}

function formatInput(tool: ToolPart): string {
  if (tool.input !== undefined && tool.input !== null) {
    if (typeof tool.input === 'string') return tool.input;
    try {
      return JSON.stringify(tool.input, null, 2);
    } catch {
      return String(tool.input);
    }
  }
  return tool.argsPreview ?? '';
}

function StatusMark({ status }: { status: ToolPart['status'] }) {
  if (status === 'running') {
    return (
      <span className="siu-tool-status siu-tool-status--running" title="Running" aria-label="Running">
        <span className="siu-spinner" />
      </span>
    );
  }
  if (status === 'error') {
    return (
      <span className="siu-tool-status siu-tool-status--error" title="Failed" aria-label="Failed">
        <svg viewBox="0 0 24 24" width="13" height="13" fill="none" aria-hidden="true">
          <path d="M6.5 6.5l11 11M17.5 6.5l-11 11" stroke="currentColor" strokeWidth="2.2" strokeLinecap="round" />
        </svg>
      </span>
    );
  }
  if (status === 'pending_approval') {
    return (
      <span className="siu-tool-status siu-tool-status--approval" title="Waiting for approval">
        <span className="siu-tool-status-dot" />
        Approval
      </span>
    );
  }
  return (
    <span className="siu-tool-status siu-tool-status--done" title="Done" aria-label="Done">
      <svg viewBox="0 0 24 24" width="13" height="13" fill="none" aria-hidden="true">
        <path d="M5 12.5l4.2 4.2L19 7" stroke="currentColor" strokeWidth="2.1" strokeLinecap="round" strokeLinejoin="round" />
      </svg>
    </span>
  );
}

export function ToolCard({ tool, defaultOpen = false }: ToolCardProps) {
  const [open, setOpen] = React.useState(defaultOpen || tool.status === 'pending_approval');
  const [showAllResult, setShowAllResult] = React.useState(false);
  const kind = toolIconName(tool.name);
  const inputText = formatInput(tool);
  const resultText = tool.result ?? '';
  const resultLines = React.useMemo(
    () => (resultText ? resultText.replace(/\r\n?/g, '\n').split('\n') : []),
    [resultText],
  );
  const truncated = resultLines.length > RESULT_PREVIEW_LINES && !showAllResult;
  const visibleResult = truncated ? resultLines.slice(0, RESULT_PREVIEW_LINES).join('\n') : resultText;
  const summary = tool.summary || tool.argsPreview || tool.filePath || '';

  const showDiffStats =
    (kind === 'edit' || kind === 'write' || tool.additions !== undefined || tool.deletions !== undefined) &&
    (tool.additions !== undefined || tool.deletions !== undefined);

  return (
    <div className={`siu-tool siu-tool--${tool.status} ${open ? 'is-open' : ''}`} data-tool={tool.name}>
      <button
        type="button"
        className="siu-tool-head"
        onClick={() => setOpen((v) => !v)}
        aria-expanded={open}
      >
        <span className={`siu-tool-icon siu-tool-icon--${kind}`} aria-hidden="true">
          <ToolGlyph kind={kind} />
        </span>
        <span className="siu-tool-name">{tool.name}</span>
        {summary && <span className="siu-tool-summary">{summary}</span>}
        {showDiffStats && (
          <span className="siu-tool-diffstat">
            {tool.additions !== undefined && <span className="siu-tool-add">+{tool.additions}</span>}
            {tool.deletions !== undefined && <span className="siu-tool-del">-{tool.deletions}</span>}
          </span>
        )}
        {tool.durationMs !== undefined && tool.durationMs !== null && (
          <span className="siu-tool-duration">
            {tool.durationMs < 1000 ? `${Math.round(tool.durationMs)}ms` : `${(tool.durationMs / 1000).toFixed(1)}s`}
          </span>
        )}
        <StatusMark status={tool.status} />
        <svg
          className="siu-tool-chevron"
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
        <div className="siu-tool-body">
          {inputText && (
            <div className="siu-tool-section">
              <div className="siu-tool-section-head">
                <span className="siu-tool-section-label">Input</span>
                <CopyButton text={inputText} label="Copy" className="siu-tool-copy" />
              </div>
              <pre className="siu-tool-pre siu-scroll">{inputText}</pre>
            </div>
          )}

          {tool.status === 'pending_approval' && (
            <div className="siu-tool-approval-note">
              <span className="siu-tool-status-dot" />
              Waiting for your approval before running.
            </div>
          )}

          {tool.status === 'running' && !resultText && (
            <div className="siu-tool-running-note">
              <span className="siu-spinner" /> Running…
            </div>
          )}

          {resultText && (
            <div className="siu-tool-section">
              <div className="siu-tool-section-head">
                <span className="siu-tool-section-label">
                  {tool.status === 'error' ? 'Error' : 'Result'}
                </span>
                <CopyButton text={resultText} label="Copy" className="siu-tool-copy" />
              </div>
              <pre className={`siu-tool-pre siu-scroll ${tool.status === 'error' ? 'is-error' : ''}`}>
                {visibleResult}
              </pre>
              {resultLines.length > RESULT_PREVIEW_LINES && (
                <button
                  type="button"
                  className="siu-tool-expand"
                  onClick={() => setShowAllResult((v) => !v)}
                >
                  {showAllResult
                    ? 'Collapse'
                    : `Expand all (${resultLines.length} lines)`}
                </button>
              )}
            </div>
          )}

          {!inputText && !resultText && tool.status !== 'pending_approval' && tool.status !== 'running' && (
            <div className="siu-tool-empty">No input or output recorded.</div>
          )}
        </div>
      )}
    </div>
  );
}

export default ToolCard;
