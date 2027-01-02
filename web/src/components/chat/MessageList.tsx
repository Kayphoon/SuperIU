import * as React from 'react';
import type { ChatMessage } from '../../api/types';
import { MessageBubble } from './MessageBubble';
import { groupMessages, type MessageItem } from './groupMessages';
import { ToolGroupRow } from './ToolGroupRow';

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

function MessagePartRenderer({
  item,
  onOpenThread,
  onOpenTask,
}: {
  item: MessageItem;
  onOpenThread?: (id: string) => void;
  onOpenTask?: (id: string) => void;
}) {
  const partGroups = item.partGroups ?? [];
  const renderPart = React.useCallback(
    (_part: ChatMessage['parts'][number], index: number) => {
      const plan = partGroups.find((pg) => index >= pg.startIndex && index < pg.endIndex);
      if (!plan) return undefined;
      if (index !== plan.startIndex) return null;
      return (
        <div className="siu-part siu-part-tool siu-part-tool-group">
          <ToolGroupRow group={plan.group} />
        </div>
      );
    },
    [partGroups],
  );
  return (
    <MessageBubble
      message={item.message}
      onOpenThread={onOpenThread}
      onOpenTask={onOpenTask}
      renderPart={partGroups.length > 0 ? renderPart : undefined}
    />
  );
}

export function MessageList({ messages, onOpenThread, onOpenTask }: MessageListProps) {
  const items = React.useMemo(() => groupMessages(messages), [messages]);
  let lastDay = '';
  return (
    <div className="siu-message-list" role="log" aria-live="polite" aria-relevant="additions text">
      {items.map((item) => {
        const createdAt =
          item.type === 'tool-group' ? item.firstCreatedAt : item.message.createdAt;
        const day = dayKey(createdAt);
        const showDivider = day !== '' && day !== lastDay;
        if (showDivider) lastDay = day;
        return (
          <React.Fragment key={item.key}>
            {showDivider && (
              <div className="siu-day-divider" role="separator">
                <span>{dayLabel(createdAt)}</span>
              </div>
            )}
            {item.type === 'tool-group' ? (
              <ToolGroupRow group={item} />
            ) : (
              <MessagePartRenderer
                item={item}
                onOpenThread={onOpenThread}
                onOpenTask={onOpenTask}
              />
            )}
          </React.Fragment>
        );
      })}
    </div>
  );
}

export default MessageList;
