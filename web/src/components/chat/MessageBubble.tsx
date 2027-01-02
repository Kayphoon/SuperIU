import * as React from 'react';
import type { ChatMessage, ContentPart, ReportPart, TextPart, ToolCallPart, ThinkingPart, ProgressCardPart } from '../../api/types';
import { AgentIcon, agentDisplayName } from './AgentIcon';
import { Markdown, CopyButton } from './Markdown';
import { ThinkingBlock } from './ThinkingBlock';
import { ToolCard } from './ToolCard';
import { ProgressCard } from './ProgressCard';

export interface AssistantPartRenderContext {
  streaming?: boolean;
  isLast: boolean;
  defaultNode: React.ReactNode;
}

export interface MessageBubbleProps {
  message: ChatMessage;
  onOpenThread?: (id: string) => void;
  onOpenTask?: (id: string) => void;
  /** Optional display hook used to fold consecutive read-only tools in place. */
  renderPart?: (part: ContentPart, index: number, ctx: AssistantPartRenderContext) => React.ReactNode;
}

function formatTime(iso?: string): string {
  if (!iso) return '';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '';
  const now = new Date();
  const sameDay =
    d.getFullYear() === now.getFullYear() &&
    d.getMonth() === now.getMonth() &&
    d.getDate() === now.getDate();
  const hh = String(d.getHours()).padStart(2, '0');
  const mm = String(d.getMinutes()).padStart(2, '0');
  if (sameDay) return `${hh}:${mm}`;
  const mon = d.getMonth() + 1;
  const day = d.getDate();
  return `${mon}/${day} ${hh}:${mm}`;
}

function formatTokens(n?: number): string {
  if (n === undefined || n === null) return '';
  if (n < 1000) return String(n);
  if (n < 1_000_000) return `${(n / 1000).toFixed(n < 10_000 ? 1 : 0)}k`;
  return `${(n / 1_000_000).toFixed(1)}M`;
}

function formatCost(n?: number): string {
  if (n === undefined || n === null) return '';
  if (n === 0) return '$0';
  if (n < 0.01) return `$${n.toFixed(4)}`;
  return `$${n.toFixed(2)}`;
}

function plainTextOf(parts: ContentPart[]): string {
  return parts
    .map((p) => {
      if (p.type === 'text') return p.text;
      if (p.type === 'thinking') return `Thought: ${p.text}`;
      return '';
    })
    .filter(Boolean)
    .join('\n\n');
}

function ReportCard({
  part,
  onOpenThread,
}: {
  part: ReportPart;
  onOpenThread?: (id: string) => void;
}) {
  const statusText =
    part.status === 'done' ? 'Done' : part.status === 'needs_you' ? 'Needs you' : 'Failed';
  const statusClass =
    part.status === 'done' ? 'is-done' : part.status === 'needs_you' ? 'is-needs-you' : 'is-failed';

  return (
    <button
      type="button"
      className={`siu-report ${statusClass}`}
      onClick={() => onOpenThread?.(part.threadId)}
      title={`Open thread: ${part.threadTitle}`}
    >
      <span className="siu-report-bar" aria-hidden="true" />
      <span className="siu-report-body">
        <span className="siu-report-kicker">
          <span className="siu-report-kicker-label">自动汇报</span>
          <span className={`siu-report-status ${statusClass}`}>
            <span className="siu-report-status-dot" />
            {statusText}
          </span>
        </span>
        <span className="siu-report-title">{part.threadTitle}</span>
        <span className="siu-report-summary">{part.summary}</span>
      </span>
      <svg className="siu-report-chevron" viewBox="0 0 24 24" width="15" height="15" fill="none" aria-hidden="true">
        <path d="M9 6l6 6-6 6" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" />
      </svg>
    </button>
  );
}

function AssistantPart({
  part,
  index,
  streaming,
  isLast,
  onOpenThread,
}: {
  part: ContentPart;
  index: number;
  streaming?: boolean;
  isLast: boolean;
  onOpenThread?: (id: string) => void;
}) {
  switch (part.type) {
    case 'text': {
      const p = part as TextPart;
      return (
        <div className="siu-part siu-part-text">
          <Markdown text={p.text} />
          {streaming && isLast && <span className="siu-stream-cursor" aria-hidden="true" />}
        </div>
      );
    }
    case 'thinking': {
      const p = part as ThinkingPart;
      return (
        <div className="siu-part siu-part-thinking">
          <ThinkingBlock text={p.text} durationMs={p.durationMs} />
        </div>
      );
    }
    case 'tool': {
      const p = part as ToolCallPart;
      return (
        <div className="siu-part siu-part-tool">
          <ToolCard tool={p.tool} />
        </div>
      );
    }
    case 'progress_card': {
      const p = part as ProgressCardPart;
      return (
        <div className="siu-part siu-part-progress">
          <ProgressCard part={p} onOpenThread={onOpenThread} />
        </div>
      );
    }
    case 'report': {
      const p = part as ReportPart;
      return (
        <div className="siu-part siu-part-report">
          <ReportCard part={p} onOpenThread={onOpenThread} />
        </div>
      );
    }
    default:
      return null;
  }
}

export function MessageBubble({ message, onOpenThread, renderPart }: MessageBubbleProps) {
  const isUser = message.role === 'user';
  const isSystem = message.role === 'system';
  const time = formatTime(message.createdAt);
  const copyTextValue = plainTextOf(message.parts);

  if (isSystem) {
    return (
      <div className="siu-msg siu-msg--system">
        <span className="siu-system-note">{copyTextValue || message.authorLabel || 'System'}</span>
      </div>
    );
  }

  if (isUser) {
    return (
      <div className="siu-msg siu-msg--user">
        <div className="siu-user-bubble-wrap">
          <div className="siu-user-bubble">
            {message.parts.map((part, i) =>
              part.type === 'text' ? (
                <div key={i} className="siu-user-text">
                  <Markdown text={(part as TextPart).text} />
                </div>
              ) : null,
            )}
          </div>
          <div className="siu-user-meta">
            {time && <span className="siu-user-time">{time}</span>}
            {copyTextValue && <CopyButton text={copyTextValue} label="Copy" className="siu-msg-copy" />}
          </div>
        </div>
      </div>
    );
  }

  const authorName = message.authorLabel || agentDisplayName(message.agent);
  const usage = message.usage;
  const usageBits: string[] = [];
  if (usage?.input !== undefined) usageBits.push(`${formatTokens(usage.input)} in`);
  if (usage?.output !== undefined) usageBits.push(`${formatTokens(usage.output)} out`);
  if (usage?.cacheRead !== undefined && usage.cacheRead > 0) {
    usageBits.push(`cache ${formatTokens(usage.cacheRead)}`);
  }
  const cost = formatCost(message.costUsd);
  const ctx = message.contextPercent;
  const hasMeta = usageBits.length > 0 || !!cost || ctx !== undefined || !!time;

  return (
    <div className={`siu-msg siu-msg--assistant ${message.streaming ? 'is-streaming' : ''}`}>
      <div className="siu-msg-avatar">
        <AgentIcon agent={message.agent} size={24} />
      </div>
      <div className="siu-msg-main">
        <div className="siu-msg-header">
          <span className="siu-msg-author">{authorName}</span>
          {message.model && <span className="siu-msg-model">{message.model}</span>}
          {message.streaming && <span className="siu-msg-streaming-tag">streaming</span>}
        </div>

        <div className="siu-msg-body">
          {message.parts.map((part, i) => {
            const isLast = i === message.parts.length - 1;
            const defaultNode = (
              <AssistantPart
                key={i}
                part={part}
                index={i}
                streaming={message.streaming}
                isLast={isLast}
                onOpenThread={onOpenThread}
              />
            );
            const custom = renderPart
              ? renderPart(part, i, { streaming: message.streaming, isLast, defaultNode })
              : undefined;
            return <React.Fragment key={i}>{custom === undefined ? defaultNode : custom}</React.Fragment>;
          })}
          {message.parts.length === 0 && message.streaming && (
            <div className="siu-part siu-part-text">
              <span className="siu-stream-cursor" aria-hidden="true" />
            </div>
          )}
        </div>

        {hasMeta && (
          <div className="siu-msg-meta">
            {time && <span className="siu-msg-meta-item">{time}</span>}
            {usageBits.length > 0 && (
              <span className="siu-msg-meta-item siu-msg-usage">{usageBits.join(' · ')}</span>
            )}
            {cost && <span className="siu-msg-meta-item">{cost}</span>}
            {ctx !== undefined && (
              <span
                className={`siu-msg-meta-item siu-msg-context ${ctx >= 80 ? 'is-high' : ''}`}
                title="Context window usage"
              >
                <span className="siu-msg-context-dot" aria-hidden="true" />
                {Math.round(ctx)}% context
              </span>
            )}
            {copyTextValue && <CopyButton text={copyTextValue} label="Copy" className="siu-msg-copy siu-msg-copy--assistant" />}
          </div>
        )}
      </div>
    </div>
  );
}

export default MessageBubble;
