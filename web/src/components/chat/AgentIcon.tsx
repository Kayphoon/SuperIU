import * as React from 'react';
import type { AgentKind } from '../../api/types';

export interface AgentIconProps {
  agent?: AgentKind;
  size?: number;
  className?: string;
  /** Render as a plain glyph without the tinted tile background. */
  bare?: boolean;
  title?: string;
}

type KnownAgent = 'claude' | 'codex' | 'agy' | 'pi' | 'unknown';

function normalizeAgent(agent?: AgentKind): KnownAgent {
  const a = (agent ?? '').toLowerCase();
  if (a.includes('claude') || a.includes('sonnet') || a.includes('opus') || a.includes('haiku')) return 'claude';
  if (a.includes('codex') || a.includes('gpt') || a.includes('openai') || a.includes('o3') || a.includes('o4')) return 'codex';
  if (a.includes('agy') || a.includes('antigravity') || a.includes('gemini')) return 'agy';
  if (a === 'pi' || a.includes('pi-') || a.startsWith('pi ')) return 'pi';
  return 'unknown';
}

export function agentDisplayName(agent?: AgentKind): string {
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
      return agent ? String(agent) : 'Agent';
  }
}

export function AgentIcon({ agent, size = 20, className, bare, title }: AgentIconProps) {
  const kind = normalizeAgent(agent);
  const label = title ?? agentDisplayName(agent);
  const cls = [
    'siu-agent-icon',
    `siu-agent-icon--${kind}`,
    bare ? 'siu-agent-icon--bare' : '',
    className ?? '',
  ]
    .filter(Boolean)
    .join(' ');

  return (
    <span
      className={cls}
      style={{ width: size, height: size }}
      role="img"
      aria-label={label}
      title={title}
    >
      <svg
        viewBox="0 0 24 24"
        width={size}
        height={size}
        fill="none"
        aria-hidden="true"
        focusable="false"
      >
        {kind === 'claude' && (
          <>
            <path
              d="M12 3.2v17.6M4.4 7.6l15.2 8.8M19.6 7.6L4.4 16.4"
              stroke="currentColor"
              strokeWidth="2.1"
              strokeLinecap="round"
            />
            <circle cx="12" cy="12" r="2.2" fill="currentColor" />
          </>
        )}

        {kind === 'codex' && (
          <>
            <rect
              x="2.6"
              y="4.2"
              width="18.8"
              height="15.6"
              rx="3.4"
              fill="currentColor"
              fillOpacity="0.16"
              stroke="currentColor"
              strokeWidth="1.6"
            />
            <path
              d="M6.6 9.2l3.1 2.9-3.1 2.9"
              stroke="currentColor"
              strokeWidth="1.9"
              strokeLinecap="round"
              strokeLinejoin="round"
            />
            <path
              d="M12.2 15.2h5"
              stroke="currentColor"
              strokeWidth="1.9"
              strokeLinecap="round"
            />
          </>
        )}

        {kind === 'agy' && (
          <>
            <path
              d="M12 2.6l2.3 6.5 6.6 2.4-6.6 2.4-2.3 6.5-2.3-6.5L3.1 11.5l6.6-2.4L12 2.6z"
              fill="currentColor"
            />
            <circle cx="18.6" cy="5.4" r="1.5" fill="currentColor" fillOpacity="0.65" />
            <circle cx="5.4" cy="18.6" r="1.1" fill="currentColor" fillOpacity="0.5" />
          </>
        )}

        {kind === 'pi' && (
          <>
            <path
              d="M5.6 8.2h12.8"
              stroke="currentColor"
              strokeWidth="2.2"
              strokeLinecap="round"
            />
            <path
              d="M9.6 8.2v8.2c0 1.4-.5 2.3-1.9 2.7M15 8.2v7.6"
              stroke="currentColor"
              strokeWidth="2.2"
              strokeLinecap="round"
              strokeLinejoin="round"
            />
            <circle cx="18.7" cy="15.7" r="1.4" fill="currentColor" fillOpacity="0.7" />
          </>
        )}

        {kind === 'unknown' && (
          <>
            <circle cx="12" cy="12" r="8.4" stroke="currentColor" strokeWidth="1.7" />
            <circle cx="12" cy="12" r="2.6" fill="currentColor" />
          </>
        )}
      </svg>
    </span>
  );
}

export default AgentIcon;
