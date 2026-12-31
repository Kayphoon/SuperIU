import * as React from 'react';
import type { ChatMessage } from '../../api/types';
import { MessageBubble } from './MessageBubble';

export interface MessageListProps {
  messages: ChatMessage[];
  onOpenThread?: (id: string) => void;
  onOpenTask?: (id: string) => void;
}

function dayKey(iso?: string): string {
  if (!iso) return '';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '';
  return `${d.getFullYear()}-${d.getMonth()}-${d.getDate()}`;
}

function dayLabel(iso?: string): string {
  if (!iso) return '';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '';
  const now = new Date();
  const startOfDay = (x: Date) => new Date(x.getFullYear(), x.getMonth(), x.getDate()).getTime();
  const diff = Math.round((startOfDay(now) - startOfDay(d)) / 86_400_000);
  if (diff === 0) return 'Today';
  if (diff === 1) return 'Yesterday';
  try {
    return new Intl.DateTimeFormat('zh-CN', { month: 'long', day: 'numeric' }).format(d);
  } catch {
    return `${d.getMonth() + 1}/${d.getDate()}`;
  }
}

export function MessageList({ messages, onOpenThread, onOpenTask }: MessageListProps) {
  let lastDay = '';
  return (
    <div className="siu-message-list" role="log" aria-live="polite" aria-relevant="additions text">
      {messages.map((message, index) => {
        const key = message.id || `msg-${index}`;
        const day = dayKey(message.createdAt);
        const showDivider = day !== '' && day !== lastDay;
        if (showDivider) lastDay = day;
        return (
          <React.Fragment key={key}>
            {showDivider && (
              <div className="siu-day-divider" role="separator">
                <span>{dayLabel(message.createdAt)}</span>
              </div>
            )}
            <MessageBubble message={message} onOpenThread={onOpenThread} onOpenTask={onOpenTask} />
          </React.Fragment>
        );
      })}
    </div>
  );
}

export default MessageList;
