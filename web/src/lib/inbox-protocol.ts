import type { InboxItem } from '../api/types';

/**
 * Inbox notification baseline/sequence state machine (pure, clock-free).
 *
 * Guarantees:
 * - Never compares server/bridge item `createdAt` against the browser clock, so
 *   cross-machine clock skew or rewritten timestamps on existing items never
 *   create fake "new" items.
 * - Trust comes from explicit per-connection baseline frames (`inboxBaseline`)
 *   plus monotonic bridge-assigned `inboxSeq` under a stable `inboxEpoch`.
 * - Stable open-item identity (ID-set difference against prevIds) drives
 *   change notifications; each notified ID is emitted at most once via
 *   `sharedNotified` (survives StrictMode effect remounts).
 * - Any push/baseline applied while an HTTP bootstrap is in flight increments
 *   `revision`; the stale bootstrap response is rejected (`accepted: false`)
 *   instead of overwriting newer push state.
 * - `canNotify === false` (feature off, or Notification.permission != granted)
 *   never produces notifications and never auto-requests permission.
 */
export interface InboxSequenceMeta {
  epoch?: string;
  maxSeq?: number;
}

export interface CachedInboxWatermark extends InboxSequenceMeta {
  ids: string[];
}

export interface InboxPushFrame extends InboxSequenceMeta {
  items?: InboxItem[] | null;
  inboxBaseline?: boolean;
  inboxEpoch?: string;
  inboxMaxSeq?: number;
}

export interface InboxApplyOutcome {
  accepted: boolean;
  items: InboxItem[];
  notify: InboxItem[];
  revision: number;
  watermark: CachedInboxWatermark | null;
}

function sanitizeItems(raw: InboxItem[] | undefined | null): InboxItem[] {
  return Array.isArray(raw)
    ? raw.filter((item): item is InboxItem => Boolean(item && typeof item.id === 'string'))
    : [];
}

function itemSeq(item: InboxItem): number | undefined {
  const s = (item as InboxItem & { inboxSeq?: number }).inboxSeq;
  return typeof s === 'number' && Number.isFinite(s) ? s : undefined;
}

/** Pure set-difference by stable open-item ID (order preserved from items). */
export function diffNewInbox(
  prevIds: ReadonlySet<string> | readonly string[] | null | undefined,
  nextItems: readonly InboxItem[],
): InboxItem[] {
  if (prevIds == null) return [];
  const prev: ReadonlySet<string> =
    typeof (prevIds as ReadonlySet<string>).has === 'function'
      ? (prevIds as ReadonlySet<string>)
      : new Set(prevIds as readonly string[]);
  const out: InboxItem[] = [];
  const seen = new Set<string>();
  for (const item of nextItems ?? []) {
    if (!item || typeof item.id !== 'string') continue;
    if (prev.has(item.id) || seen.has(item.id)) continue;
    seen.add(item.id);
    out.push(item);
  }
  return out;
}

export function maxInboxSeq(items: InboxItem[]): number {
  let m = 0;
  for (const it of items) {
    const s = itemSeq(it);
    if (typeof s === 'number' && s > m) m = s;
  }
  return m;
}

export class InboxProtocol {
  private initialized = false;
  private streamSeen = false;
  private prevIds = new Set<string>();
  private revision = 0;
  private readonly notified: Set<string>;
  private cached: CachedInboxWatermark | null;

  constructor(opts: { notified: Set<string>; cached?: CachedInboxWatermark | null }) {
    this.notified = opts.notified;
    this.cached = opts.cached ?? null;
  }

  currentRevision(): number {
    return this.revision;
  }

  streamMeta(): InboxSequenceMeta {
    return { epoch: this.cached?.epoch || undefined, maxSeq: this.cached?.maxSeq || undefined };
  }

  private emitFresh(fresh: InboxItem[], canNotify: boolean): InboxItem[] {
    if (!canNotify || fresh.length === 0) return [];
    const out: InboxItem[] = [];
    for (const item of fresh) {
      if (this.notified.has(item.id)) continue;
      this.notified.add(item.id);
      out.push(item);
    }
    if (this.notified.size > 1000) {
      const first = this.notified.values().next().value;
      if (first) this.notified.delete(first);
    }
    return out;
  }

  applyBootstrap(
    rawItems: InboxItem[] | undefined | null,
    meta: InboxSequenceMeta,
    revAtStart: number,
    canNotify: boolean,
  ): InboxApplyOutcome {
    // Once stream has delivered inbox state (baseline or change push), the
    // stream is authoritative for notification state; HTTP bootstrap inbox
    // snapshots must not overwrite stream-established prevIds/watermark.
    if (this.streamSeen) {
      return { accepted: false, items: [], notify: [], revision: this.revision, watermark: null };
    }
    if (revAtStart !== this.revision) {
      return {
        accepted: false,
        items: [],
        notify: [],
        revision: this.revision,
        watermark: null,
      };
    }
    const items = sanitizeItems(rawItems);
    const nextIds = new Set(items.map((i) => i.id));
    const notify = this.initialized
      ? this.emitFresh(diffNewInbox(this.prevIds, items), canNotify)
      : [];
    this.initialized = true;
    this.prevIds = nextIds;
    this.revision += 1;
    const watermark: CachedInboxWatermark = {
      ids: Array.from(nextIds),
      epoch: meta.epoch || this.cached?.epoch || '',
      maxSeq: Math.max(meta.maxSeq || 0, maxInboxSeq(items)),
    };
    this.cached = watermark;
    return { accepted: true, items, notify, revision: this.revision, watermark };
  }

  applyPush(frame: InboxPushFrame, canNotify: boolean): InboxApplyOutcome {
    this.streamSeen = true;
    const items = sanitizeItems(frame.items);
    const nextIds = new Set(items.map((i) => i.id));
    const epoch = frame.inboxEpoch || frame.epoch || this.cached?.epoch || '';
    const epochChanged = Boolean(epoch && this.cached?.epoch && epoch !== this.cached.epoch);
    const rawSeqMax = Math.max(frame.inboxMaxSeq || 0, maxInboxSeq(items));
    const seqMax = epochChanged ? rawSeqMax : Math.max(rawSeqMax, this.cached?.maxSeq || 0);

    this.revision += 1;

    if (frame.inboxBaseline) {
      this.initialized = true;
      this.prevIds = nextIds;
      const watermark: CachedInboxWatermark = { ids: Array.from(nextIds), epoch, maxSeq: seqMax };
      this.cached = watermark;
      return { accepted: true, items, notify: [], revision: this.revision, watermark };
    }

    const wasInitialized = this.initialized;
    this.initialized = true;
    let fresh: InboxItem[] = [];
    if (!wasInitialized) {
      const cachedIds = new Set((this.cached?.ids || []).filter((id) => typeof id === 'string'));
      const sameEpoch = Boolean(this.cached?.epoch && epoch && this.cached.epoch === epoch);
      if (sameEpoch) {
        const minSeq = this.cached?.maxSeq || 0;
        fresh = items.filter((it) => {
          if (cachedIds.has(it.id)) return false;
          const s = itemSeq(it);
          return typeof s === 'number' && s > minSeq;
        });
      }
      // Without a matching trusted cache watermark, the first push IS the
      // baseline: 0 history notifications, no cross-machine clock guessing.
    } else {
      fresh = diffNewInbox(this.prevIds, items);
    }

    this.prevIds = nextIds;
    const watermark: CachedInboxWatermark = { ids: Array.from(nextIds), epoch, maxSeq: seqMax };
    this.cached = watermark;
    const notify = this.emitFresh(fresh, canNotify);
    return { accepted: true, items, notify, revision: this.revision, watermark };
  }
}
