import type { ChatMessage, TextPart, WorkerThread } from '../../api/types';

export interface MergeChatMessagesOptions {
  /** Full refresh (e.g. silent snapshot refresh): drop stale existing messages. */
  replaceAll?: boolean;
  /** Test hook: override current time for the 15s optimistic preservation window. */
  now?: number;
}

const OPTIMISTIC_PREFIXES = ['local-', 'optimistic-'] as const;
const CONFIRM_WINDOW_MS = 60_000;
const OPTIMISTIC_RECENT_MS = 15_000;

export function isOptimisticMessage(message: ChatMessage): boolean {
  const id = message.id ?? '';
  return OPTIMISTIC_PREFIXES.some((prefix) => id.startsWith(prefix));
}

function parseTime(iso?: string): number | undefined {
  if (!iso) return undefined;
  const t = Date.parse(iso);
  return Number.isNaN(t) ? undefined : t;
}

/** Plain text of a message's text parts (joined with newlines). */
export function messagePlainText(message: ChatMessage): string {
  const parts = message.parts ?? [];
  return parts
    .filter((part): part is TextPart => part.type === 'text')
    .map((part) => part.text)
    .join('\n')
    .trim();
}

function withinWindow(a: string | undefined, b: string | undefined, windowMs: number): boolean {
  const ta = parseTime(a);
  const tb = parseTime(b);
  if (ta === undefined || tb === undefined) return true;
  return Math.abs(ta - tb) <= windowMs;
}

/**
 * A local optimistic message is confirmed when an incoming server-side user
 * message has the same text and a timestamp within 60 seconds.
 */
function isConfirmedOptimistic(optimistic: ChatMessage, serverUserMessages: ChatMessage[]): boolean {
  const text = messagePlainText(optimistic);
  if (!text) return false;
  return serverUserMessages.some((candidate) => {
    if (candidate.id === optimistic.id) return false;
    if (candidate.role !== 'user') return false;
    if (isOptimisticMessage(candidate)) return false;
    const candidateText = messagePlainText(candidate);
    if (!candidateText || candidateText !== text) return false;
    return withinWindow(optimistic.createdAt, candidate.createdAt, CONFIRM_WINDOW_MS);
  });
}

/**
 * Stable sort by createdAt. Messages without a valid createdAt keep their
 * original slot (and relative order); timestamped messages fill the remaining
 * slots sorted ascending, with original index as the stability tiebreaker.
 */
function stableSortByCreatedAt(messages: ChatMessage[]): ChatMessage[] {
  const untimedPositions: number[] = [];
  const untimed: ChatMessage[] = [];
  const timed: Array<{ message: ChatMessage; index: number; time: number }> = [];

  messages.forEach((message, index) => {
    const time = parseTime(message.createdAt);
    if (time === undefined) {
      untimedPositions.push(index);
      untimed.push(message);
    } else {
      timed.push({ message, index, time });
    }
  });

  if (timed.length === 0) return messages.slice();

  timed.sort((a, b) => (a.time !== b.time ? a.time - b.time : a.index - b.index));

  const result = new Array<ChatMessage>(messages.length);
  const placed = new Array<boolean>(messages.length).fill(false);

  untimedPositions.forEach((position, i) => {
    result[position] = untimed[i];
    placed[position] = true;
  });

  let ti = 0;
  for (let i = 0; i < messages.length; i++) {
    if (!placed[i]) {
      result[i] = timed[ti++].message;
    }
  }
  return result;
}

/**
 * Merge incoming chat messages into existing ones.
 *
 * - Same `id`: incoming overrides existing (parts / streaming status update).
 * - New `id`: appended.
 * - Optimistic messages (`local-` / `optimistic-` prefix) missing from incoming
 *   are kept on incremental merges, and removed once a matching server-side
 *   user message arrives (same text, within 60s).
 * - `replaceAll: true` treats incoming as a full snapshot (drops stale history)
 *   but still preserves the latest unconfirmed optimistic message sent within
 *   the last 15 seconds so it does not flash away right after sending.
 * - Result is stably sorted by `createdAt`.
 */
export function mergeChatMessages(
  existing: ChatMessage[],
  incoming: ChatMessage[],
  opts: MergeChatMessagesOptions = {},
): ChatMessage[] {
  const replaceAll = !!opts.replaceAll;
  const now = opts.now ?? Date.now();
  const existingList = existing ?? [];
  const incomingList = incoming ?? [];
  const serverUserMessages = incomingList.filter(
    (m) => m.role === 'user' && !isOptimisticMessage(m),
  );

  const merged: ChatMessage[] = [];
  const indexById = new Map<string, number>();

  const pushOrReplace = (message: ChatMessage) => {
    const existingIndex = indexById.get(message.id);
    if (existingIndex !== undefined) {
      merged[existingIndex] = message;
      return;
    }
    indexById.set(message.id, merged.length);
    merged.push(message);
  };

  if (replaceAll) {
    incomingList.forEach(pushOrReplace);

    const recentOptimistic = existingList.filter((m) => {
      if (!isOptimisticMessage(m)) return false;
      if (indexById.has(m.id)) return false;
      if (isConfirmedOptimistic(m, serverUserMessages)) return false;
      const t = parseTime(m.createdAt);
      return t !== undefined && Math.abs(now - t) <= OPTIMISTIC_RECENT_MS;
    });
    if (recentOptimistic.length > 0) {
      pushOrReplace(recentOptimistic[recentOptimistic.length - 1]);
    }
  } else {
    for (const message of existingList) {
      const optimistic = isOptimisticMessage(message);
      const incomingHasSameId = incomingList.some((inc) => inc.id === message.id);
      if (optimistic && !incomingHasSameId && isConfirmedOptimistic(message, serverUserMessages)) {
        continue;
      }
      pushOrReplace(message);
    }
    incomingList.forEach(pushOrReplace);
  }

  return stableSortByCreatedAt(merged);
}

export interface ConversationRef {
  projectId: string;
  threadId?: string;
}

function normalizeThreadId(threadId?: string): string | undefined {
  return threadId && threadId.trim() !== '' ? threadId : undefined;
}

/**
 * Decide whether a push event belongs to the currently displayed conversation.
 *
 * - Thread view: thread ids must match exactly (after normalization).
 * - Main conversation (`current.threadId` empty): accept events from the current
 *   project with no thread id, the project id itself, the project's lead/main
 *   thread (a known thread without batch/task assignment), or an unknown
 *   thread-like id (backend main-thread alias). Known dispatched worker threads
 *   (with batch/task assignment) are rejected so they don't pollute main chat.
 */
export function matchesConversationEvent(
  event: ConversationRef,
  current: ConversationRef,
  projectThreads: WorkerThread[] = [],
): boolean {
  if (event.projectId !== current.projectId) return false;
  const evThreadId = normalizeThreadId(event.threadId);
  const curThreadId = normalizeThreadId(current.threadId);

  if (curThreadId) {
    return evThreadId === curThreadId;
  }

  if (!evThreadId) return true;
  if (evThreadId === current.projectId) return true;

  const known = projectThreads.find((t) => t.id === evThreadId);
  if (!known) return true;
  if (known.batch || known.taskId) return false;
  return true;
}
