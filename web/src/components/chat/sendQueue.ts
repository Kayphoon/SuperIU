import type { BootstrapData, QueueItem } from '../../api/types';

export interface QueueTarget {
  projectId: string;
  threadId?: string;
}

export interface LocalQueueItem {
  id: string;
  text: string;
  targetKey: string;
  state: 'sending' | 'queued' | 'uncertain' | 'error' | 'never' | 'absent';
  /** True once the backend confirmed the item is on its durable queue. */
  confirmed: boolean;
  /** Set when confirmed; the local copy is dropped only after a newer snapshot. */
  minBootstrapVersion?: number;
  error?: string;
  agent?: string;
  model?: string;
}

export interface DisplayQueueItem {
  id: string;
  text: string;
  state: string;
  source: 'server' | 'local';
  error?: string;
}

const LOCAL_QUEUE_KEY = 'siu_send_queue_local_v1';

export function queueTargetKey(projectId: string, threadId?: string): string {
  return threadId && threadId.trim() !== ''
    ? `${projectId}::${threadId}`
    : `${projectId}::__main__`;
}

export function queueForTarget(
  boot: BootstrapData | null | undefined,
  target: QueueTarget,
): { items: QueueItem[]; paused: boolean; projectHeld?: boolean; recoverError?: string } {
  if (!boot) return { items: [], paused: false };
  if (target.threadId && target.threadId.trim() !== '') {
    const thread = (boot.threads ?? []).find(
      (t) => t.id === target.threadId && (!t.projectId || t.projectId === target.projectId),
    );
    const proj = (boot.projects ?? []).find((p) => p.id === target.projectId);
    const projHeld = !!(thread?.queueProjectHeld ?? proj?.queueProjectHeld);
    return { items: thread?.queue ?? [], paused: !!thread?.queuePaused, projectHeld: projHeld, recoverError: thread?.queueRecoverError };
  }
  const project = (boot.projects ?? []).find((p) => p.id === target.projectId);
  return { items: project?.queue ?? [], paused: !!project?.queuePaused, projectHeld: !!project?.queueProjectHeld, recoverError: project?.queueRecoverError };
}

export function loadLocalQueue(): LocalQueueItem[] {
  try {
    if (typeof window === 'undefined' || !window.sessionStorage) return [];
    const raw = window.sessionStorage.getItem(LOCAL_QUEUE_KEY);
    if (!raw) return [];
    const parsed: unknown = JSON.parse(raw);
    if (!Array.isArray(parsed)) return [];
    return parsed
      .filter(
        (it): it is LocalQueueItem =>
          !!it &&
          typeof it === 'object' &&
          typeof (it as LocalQueueItem).id === 'string' &&
          typeof (it as LocalQueueItem).text === 'string' &&
          typeof (it as LocalQueueItem).targetKey === 'string',
      )
      .map((it) => {
        if (it.confirmed) return { ...it, minBootstrapVersion: 1 };
        if (it.state === 'sending') {
          return { ...it, state: 'uncertain' as const, error: '状态未知，请核实' };
        }
        return it;
      });
  } catch {
    return [];
  }
}

export function saveLocalQueue(items: LocalQueueItem[]): void {
  try {
    if (typeof window === 'undefined' || !window.sessionStorage) return;
    const trimmed = items.slice(-50);
    if (trimmed.length === 0) window.sessionStorage.removeItem(LOCAL_QUEUE_KEY);
    else window.sessionStorage.setItem(LOCAL_QUEUE_KEY, JSON.stringify(trimmed));
  } catch {
    /* storage unavailable: keep in-memory state */
  }
}

/** Merge authoritative server items with local-only (not yet reconciled) items. */
export function mergeQueueForDisplay(
  server: QueueItem[],
  local: LocalQueueItem[],
  targetKey: string,
): DisplayQueueItem[] {
  const serverIds = new Set(server.map((it) => it.id));
  const out: DisplayQueueItem[] = server.map((it) => ({
    id: it.id,
    text: it.text,
    state: it.state,
    source: 'server',
  }));
  for (const it of local) {
    if (it.targetKey !== targetKey) continue;
    if (serverIds.has(it.id)) continue;
    out.push({
      id: it.id,
      text: it.text,
      state: it.state,
      source: it.confirmed ? 'server' : 'local',
      error: it.error,
    });
  }
  return out;
}

/**
 * Drop local copies that the backend now owns, and drop confirmed copies that
 * are gone from a newer durable snapshot (only after delivery/removal).
 * Unconfirmed local items are never dropped automatically.
 */
export function reconcileLocalQueue(
  local: LocalQueueItem[],
  server: QueueItem[],
  targetKey: string,
  bootstrapVersion: number,
): { items: LocalQueueItem[]; changed: boolean } {
  const serverIds = new Set(server.map((it) => it.id));
  let changed = false;
  const next: LocalQueueItem[] = [];
  for (const it of local) {
    if (it.targetKey !== targetKey) {
      next.push(it);
      continue;
    }
    if (serverIds.has(it.id)) {
      if (it.confirmed) {
        changed = true;
        continue;
      }
      // An authoritative snapshot proves the server owns this ID. Promote the
      // local copy so it hides behind the server item and is dropped by a later
      // snapshot once delivered/discarded, instead of surfacing as stale.
      next.push({ ...it, confirmed: true, minBootstrapVersion: bootstrapVersion + 1 });
      changed = true;
      continue;
    }
    if (
      it.confirmed &&
      it.minBootstrapVersion !== undefined &&
      bootstrapVersion >= it.minBootstrapVersion
    ) {
      // Confirmed by enqueue and absent from a newer snapshot: the backend
      // delivered or removed it. This is the only automatic removal path.
      changed = true;
      continue;
    }
    next.push(it);
  }
  return { items: changed ? next : local, changed };
}

export function createQueueItemId(): string {
  const rand = randomToken(8);
  return `wq-${Date.now().toString(36)}-${rand}`;
}

export function createQueueRequestId(): string {
  return `wr-${Date.now().toString(36)}-${randomToken(10)}`;
}

function randomToken(bytes: number): string {
  try {
    if (typeof crypto !== 'undefined' && typeof crypto.getRandomValues === 'function') {
      const buf = new Uint8Array(bytes);
      crypto.getRandomValues(buf);
      return Array.from(buf, (b) => b.toString(16).padStart(2, '0')).join('');
    }
  } catch {
    /* fall through */
  }
  return Math.random().toString(36).slice(2, 2 + bytes * 2);
}

export function errorText(e: unknown, fallback: string): string {
  if (e instanceof Error && e.message) return e.message;
  if (typeof e === 'string' && e) return e;
  return fallback;
}

interface ClassifiedError extends Error {
  businessRejected?: boolean;
  businessError?: boolean;
  uncertain?: boolean;
  delivery?: string;
}

/** Build a classified Error from a structured QueueOpResult without losing flags. */
export function queueResultError(
  res: { ok?: boolean; error?: string; businessError?: boolean; uncertain?: boolean; delivery?: string } | undefined | null,
  fallback: string,
): Error | null {
  if (res && res.ok !== false) return null;
  const err = new Error((res && res.error) || fallback) as ClassifiedError;
  if (res?.uncertain) err.uncertain = true;
  if (res?.businessError) {
    err.businessRejected = true;
    err.businessError = true;
  }
  if (res?.delivery) err.delivery = res.delivery;
  return err;
}

/**
 * True only for ambiguous transport/receipt-loss failures (EOF, truncated or
 * invalid response body, timeout, connection reset/broken pipe, SSH 255) where
 * the server may already have applied the mutation. Explicit business
 * rejections and parameter errors always return false.
 */
export function isUnknownDeliveryError(e: unknown): boolean {
  if (e && typeof e === 'object') {
    const ce = e as ClassifiedError;
    if (ce.businessRejected || ce.businessError || ce.uncertain === false) return false;
    if (ce.uncertain === true) return true;
  }
  const msg = errorText(e, '').toLowerCase();
  if (!msg) return true; // empty thrown failure on a fetch/mutation is unconfirmed
  return (
    /\beof\b/.test(msg) ||
    msg.includes('result unknown') ||
    msg.includes('incomplete or oversized') ||
    msg.includes('incomplete response') ||
    msg.includes('empty reply') ||
    msg.includes('empty superiud response') ||
    msg.includes('empty response') ||
    msg.includes('incomplete or invalid response') ||
    msg.includes('invalid superiud response') ||
    msg.includes('unexpected end of json') ||
    msg.includes('exit status 255') ||
    msg.includes('ssh') ||
    msg.includes('timeout') ||
    msg.includes('timed out') ||
    msg.includes('deadline exceeded') ||
    msg.includes('broken pipe') ||
    msg.includes('connection reset') ||
    msg.includes('connection refused') ||
    msg.includes('connection closed') ||
    msg.includes('econnreset') ||
    msg.includes('econnrefused') ||
    msg.includes('epipe') ||
    msg.includes('etimedout') ||
    msg.includes('failed to fetch') ||
    msg.includes('networkerror') ||
    msg.includes('network error') ||
    msg.includes('load failed') ||
    msg.includes('http 502') ||
    msg.includes('http 503') ||
    msg.includes('http 504') ||
    msg.includes('http 408')
  );
}

export function deliveryToLocalState(delivery?: string): LocalQueueItem['state'] | null {
  switch (delivery) {
    case 'waiting':
    case 'queued':
    case 'edited':
    case 'resumed':
      return 'queued';
    case 'sending':
      return 'sending';
    case 'uncertain':
    case 'unknown':
      return 'uncertain';
    case 'never':
      return 'never';
    case 'absent':
      return 'absent';
    case 'error':
      return 'error';
    default:
      return null;
  }
}

export function queueStateLabel(state: string, source: 'server' | 'local'): string {
  if (state === 'sending') return '发送中…';
  if (state === 'uncertain' || state === 'unknown') return '状态未知';
  if (state === 'never') return '未送达';
  if (state === 'absent') return '未确认';
  if (state === 'error') return '未发送';
  if (state === 'queued') return source === 'local' ? '提交中…' : '排队中';
  if (state === 'delivered') return '已发送';
  if (state === 'discarded') return '已撤回';
  return state || '排队中';
}
