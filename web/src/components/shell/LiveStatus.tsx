import * as React from 'react';
import type { LiveStatus } from './live-status';
import { liveStatusText } from './live-status';
// @ts-ignore -- CSS is bundled by esbuild / the host app bundler
import './live-status.css';

export function cxLive(...parts: Array<string | false | null | undefined>): string {
  return parts.filter(Boolean).join(' ');
}

export function LiveDot({
  status,
  decorative = false,
}: {
  status: LiveStatus;
  /** Decorative when the visible status text sits next to the dot. */
  decorative?: boolean;
}) {
  const label = liveStatusText(status, false);
  return (
    <span
      className={cxLive('siu-live-dot', `tone-${status.tone}`, status.animated && 'is-active')}
      {...(decorative
        ? { 'aria-hidden': true }
        : { role: 'img', 'aria-label': label, title: label })}
    />
  );
}

export function LiveStatusLine({
  status,
  className,
  detailFallback,
}: {
  status: LiveStatus;
  className?: string;
  /** Shown after the label when the live status has no file/test detail. */
  detailFallback?: string;
}) {
  const detail = status.detail ?? detailFallback;
  const text = detail ? `${status.label} · ${detail}` : status.label;
  return (
    <span className={cxLive('siu-live-status-line', className)} data-tone={status.tone} title={text}>
      <LiveDot status={status} decorative />
      <span className="siu-live-status-text">
        <span className="siu-live-label">{status.label}</span>
        {detail ? <span className="siu-live-detail"> · {detail}</span> : null}
      </span>
    </span>
  );
}

export default LiveStatusLine;
