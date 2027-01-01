import { isPageHidden, subscribePageLifecycle } from './visibility';

/**
 * Per-view bounded recovery for individual failed view RPC kinds.
 *
 * - Tracks each (kind, targetKey) independently by start sequence and in-flight
 *   count, so a successful getBootstrap never masks a failed getMessages.
 * - Only failed requests are retried, with a finite backoff schedule and NO
 *   recurring interval/polling. After budget exhaustion automatic timers stop.
 * - Never issues a retry while a request for the same (kind, targetKey) is
 *   in flight (slow success wins without a duplicate request).
 * - Timers and target associations are cancelled on page hide or target switch.
 */

export type RecoverableViewKind = 'messages' | 'context' | 'diff';

export const VIEW_RETRY_DELAYS_MS: readonly number[] = [300, 900, 2200, 4500];

export interface ViewRecoveryEntryInfo {
  kind: RecoverableViewKind;
  targetKey: string;
  failed: boolean;
  inFlight: number;
  retriesDone: number;
  maxRetries: number;
  consecutiveFails: number;
  exhausted: boolean;
  lastError: string;
}

interface InternalEntry {
  kind: RecoverableViewKind;
  targetKey: string;
  failed: boolean;
  inFlight: number;
  retriesDone: number;
  consecutiveFails: number;
  firstFailAt: number;
  nextAt: number;
  lastError: string;
  latestStartSeq: number;
}

export interface ViewRecoveryOptions {
  isTargetCurrent: (kind: RecoverableViewKind, targetKey: string) => boolean;
  /** Called once per due (kind, targetKey) per coalesced timer tick. */
  onRetry: (kind: RecoverableViewKind, targetKey: string) => void;
  onChange?: () => void;
  delaysMs?: readonly number[];
}

function errorMessage(err: unknown): string {
  if (err instanceof Error && err.message) return err.message;
  if (typeof err === 'string' && err) return err;
  return '请求失败';
}

export class ViewRecovery {
  private entries = new Map<string, InternalEntry>();
  private readonly inFlightPromises = new Map<string, Promise<unknown>>();
  private timer: ReturnType<typeof setTimeout> | undefined;
  private seqCounter = 0;
  private disposed = false;
  private readonly delays: readonly number[];
  private readonly offLifecycle: () => void;

  constructor(private readonly opts: ViewRecoveryOptions) {
    this.delays = opts.delaysMs && opts.delaysMs.length > 0 ? opts.delaysMs : VIEW_RETRY_DELAYS_MS;
    this.offLifecycle = subscribePageLifecycle((ev) => {
      if (ev.type === 'visibility' && ev.hidden) {
        // Hide cancels all scheduled retry timers and stale failure state so
        // resume starts a clean bounded cycle for the current target.
        this.cancelAll(false);
        return;
      }
      // Do NOT reset budgets or timers on lifecycle `online`: visibility.ts
      // emits synthetic online waves on partial failures; letting those clear
      // budgets or timers caused runaway retry loops. Budgets reset only on a
      // settled success or an explicit resetForManual.
    });
  }

  private mapKey(kind: RecoverableViewKind, targetKey: string): string {
    return `${kind}\u0000${targetKey}`;
  }

  private getOrCreate(kind: RecoverableViewKind, targetKey: string): InternalEntry {
    const key = this.mapKey(kind, targetKey);
    let e = this.entries.get(key);
    if (!e) {
      e = {
        kind,
        targetKey,
        failed: false,
        inFlight: 0,
        retriesDone: 0,
        consecutiveFails: 0,
        firstFailAt: 0,
        nextAt: 0,
        lastError: '',
        latestStartSeq: 0,
      };
      this.entries.set(key, e);
      // Bound map size: drop oldest non-active entries if it ever grows large.
      if (this.entries.size > 64) {
        for (const [k, v] of this.entries) {
          if (v.inFlight === 0 && !v.failed) this.entries.delete(k);
        }
      }
    }
    return e;
  }

  /** Wrap a view RPC promise so start/settle outcomes are tracked with exact sequence ids. */
  run<T>(kind: RecoverableViewKind, targetKey: string, task: () => Promise<T>): Promise<T> {
    if (this.disposed) return task();
    const key = this.mapKey(kind, targetKey);
    // Single-flight per (kind, targetKey): concurrent callers (initial effect,
    // lifecycle resync, visibility resume) share ONE in-flight request instead
    // of issuing parallel duplicate HTTP calls.
    const existing = this.inFlightPromises.get(key);
    if (existing) return existing as Promise<T>;
    const e = this.getOrCreate(kind, targetKey);
    const seq = ++this.seqCounter;
    e.latestStartSeq = seq;
    e.inFlight += 1;
    let p: Promise<T>;
    try {
      p = Promise.resolve(task());
    } catch (err) {
      p = Promise.reject(err);
    }
    const tracked = p.then(
      (value) => {
        this.clearInFlight(key, tracked);
        this.settle(e, seq, true, '');
        return value;
      },
      (err) => {
        this.clearInFlight(key, tracked);
        this.settle(e, seq, false, errorMessage(err));
        throw err;
      },
    );
    this.inFlightPromises.set(key, tracked);
    return tracked;
  }

  private clearInFlight(key: string, promise: Promise<unknown>): void {
    if (this.inFlightPromises.get(key) === promise) this.inFlightPromises.delete(key);
  }

  private settle(e: InternalEntry, seq: number, ok: boolean, errText: string) {
    e.inFlight = Math.max(0, e.inFlight - 1);
    if (this.disposed || isPageHidden()) return;
    if (!this.opts.isTargetCurrent(e.kind, e.targetKey)) {
      // Old target: never mark failure or schedule retries for it.
      if (e.inFlight === 0 && !this.hasOtherLiveEntries(e)) {
        this.entries.delete(this.mapKey(e.kind, e.targetKey));
      }
      this.scheduleNext();
      return;
    }
    // A newer request for the same target+kind was already started: an older
    // straggler result must not overwrite newer recovery state.
    if (seq < e.latestStartSeq) {
      this.scheduleNext();
      return;
    }

    if (ok) {
      e.failed = false;
      e.lastError = '';
      e.consecutiveFails = 0;
      e.retriesDone = 0;
      e.firstFailAt = 0;
      e.nextAt = 0;
      this.opts.onChange?.();
      this.scheduleNext();
      return;
    }

    e.failed = true;
    e.lastError = errText;
    e.consecutiveFails += 1;
    const now = Date.now();
    if (!e.firstFailAt) e.firstFailAt = now;
    if (e.retriesDone >= this.delays.length) {
      // Budget exhausted: stop all automatic timers for this entry.
      e.nextAt = 0;
    } else {
      // Relative backoff from THIS settled failure; timer-driven retries are
      // the ONLY automatic fetch source while failed (see shouldDeferExternal).
      const delay = this.delays[Math.min(Math.max(0, e.retriesDone), this.delays.length - 1)];
      e.nextAt = now + Math.max(50, delay);
    }
    this.opts.onChange?.();
    this.scheduleNext();
  }

  private hasOtherLiveEntries(self: InternalEntry): boolean {
    for (const e of this.entries.values()) {
      if (e !== self) return true;
    }
    return false;
  }

  /**
   * True when an automatic (non-timer, non-manual) caller should skip issuing a
   * view request right now because this entry is mid-retry cooldown, already
   * in flight, or has exhausted its bounded retry budget. Prevents external
   * lifecycle `online` waves or SSE snapshot refreshes from bypassing backoff
   * and creating request storms. Explicit manual retry and onRetry timer calls
   * bypass this guard.
   */
  shouldDeferExternal(kind: RecoverableViewKind, targetKey: string): boolean {
    if (this.disposed || isPageHidden()) return true;
    const e = this.entries.get(this.mapKey(kind, targetKey));
    if (!e || !e.failed) return false;
    if (e.inFlight > 0) return true;
    return e.retriesDone >= this.delays.length || e.nextAt > Date.now();
  }

  /** Fresh SSE data delivered for this target makes an HTTP retry unnecessary. */
  reportExternalOk(kind: RecoverableViewKind, targetKey: string): void {
    const e = this.entries.get(this.mapKey(kind, targetKey));
    if (!e || !e.failed) return;
    e.failed = false;
    e.lastError = '';
    e.consecutiveFails = 0;
    e.retriesDone = 0;
    e.firstFailAt = 0;
    e.nextAt = 0;
    this.opts.onChange?.();
    this.scheduleNext();
  }

  /** Reset retry budget before a user-initiated manual retry fetch. */
  resetForManual(kind: RecoverableViewKind, targetKey: string): void {
    const e = this.getOrCreate(kind, targetKey);
    e.retriesDone = 0;
    e.consecutiveFails = 0;
    e.firstFailAt = 0;
    e.nextAt = 0;
    if (this.timer !== undefined) {
      clearTimeout(this.timer);
      this.timer = undefined;
    }
    this.scheduleNext();
  }

  cancelTarget(kind: RecoverableViewKind, targetKey: string, notify = true): void {
    this.entries.delete(this.mapKey(kind, targetKey));
    this.scheduleNext();
    if (notify) this.opts.onChange?.();
  }

  getEntry(kind: RecoverableViewKind, targetKey: string): ViewRecoveryEntryInfo | undefined {
    const e = this.entries.get(this.mapKey(kind, targetKey));
    if (!e) return undefined;
    return {
      kind: e.kind,
      targetKey: e.targetKey,
      failed: e.failed,
      inFlight: e.inFlight,
      retriesDone: e.retriesDone,
      maxRetries: this.delays.length,
      consecutiveFails: e.consecutiveFails,
      exhausted: e.failed && e.retriesDone >= this.delays.length && e.inFlight === 0,
      lastError: e.lastError,
    };
  }

  cancelAll(notify = false): void {
    if (this.timer !== undefined) {
      clearTimeout(this.timer);
      this.timer = undefined;
    }
    this.entries.clear();
    if (notify) this.opts.onChange?.();
  }

  dispose(): void {
    this.disposed = true;
    this.cancelAll(false);
    this.offLifecycle();
  }

  private scheduleNext(): void {
    if (this.timer !== undefined) {
      clearTimeout(this.timer);
      this.timer = undefined;
    }
    if (this.disposed || isPageHidden()) return;
    let next = Infinity;
    for (const e of this.entries.values()) {
      if (e.failed && e.nextAt > 0 && e.nextAt < next) next = e.nextAt;
    }
    if (!Number.isFinite(next)) return;
    const delay = Math.max(10, next - Date.now());
    this.timer = setTimeout(() => this.onTimer(), delay);
  }

  private onTimer(): void {
    this.timer = undefined;
    if (this.disposed || isPageHidden()) return;
    const now = Date.now();
    const due: InternalEntry[] = [];
    for (const e of this.entries.values()) {
      if (!e.failed || e.nextAt <= 0 || e.nextAt > now) continue;
      if (!this.opts.isTargetCurrent(e.kind, e.targetKey)) {
        e.nextAt = 0;
        continue;
      }
      if (e.retriesDone >= this.delays.length) {
        e.nextAt = 0;
        continue;
      }
      if (e.inFlight > 0) {
        // Slow in-flight request for this same kind/target: never duplicate it.
        // Re-check once shortly (or on settle) instead of firing parallel calls.
        e.nextAt = now + 150;
        continue;
      }
      due.push(e);
    }
    for (const e of due) {
      e.retriesDone += 1;
      e.nextAt = 0;
    }
    // Fire all due (kind, targetKey) retries once in this coalesced tick.
    for (const e of due) {
      try {
        this.opts.onRetry(e.kind, e.targetKey);
      } catch {
        /* onRetry wraps its own run(); guard against sync caller bugs */
      }
    }
    this.opts.onChange?.();
    this.scheduleNext();
  }
}
