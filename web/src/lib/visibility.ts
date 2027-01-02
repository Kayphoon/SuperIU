import * as React from 'react';
import type { ApiBridge, BootstrapData } from '../api/types';

/**
 * Shared page-lifecycle and visible-only refresh scheduling.
 *
 * One DOM listener set (visibilitychange/online/offline) is shared by every
 * mounted view. Hidden pages never schedule automatic fetches. Visible resume
 * and online recovery share one coalesced emission point so components never
 * need their own network recovery polling or duplicate bootstrap readers.
 */
export type PageLifecycleEvent =
  | { type: 'visibility'; hidden: boolean }
  | { type: 'online'; hidden: boolean }
  | { type: 'offline'; hidden: boolean };

export type PageLifecycleListener = (event: PageLifecycleEvent) => void;

export type LifecycleRequestKind = 'bootstrap' | 'messages' | 'context' | 'diff' | 'view';

interface GenStats {
  gen: number;
  pendingCount: number;
  startSeq: number;
  latestSeq: Record<string, number>;
  outcomes: Record<string, 'ok' | 'error'>;
  offlineSeen: boolean;
  watchers: Array<() => void>;
}

export function isPageHidden(): boolean {
  return typeof document !== 'undefined' && document.hidden;
}

const listeners = new Set<PageLifecycleListener>();
let attached = false;
let bootstrapInflight = new WeakMap<ApiBridge, Promise<BootstrapData>>();
let lastVisibleResumeAt = 0;
let lastOnlineEmitAt = 0;
let onlineTimer: ReturnType<typeof setTimeout> | undefined;
let recoveryTimer: ReturnType<typeof setTimeout> | undefined;
let recoverySafetyTimer: ReturnType<typeof setTimeout> | undefined;
let failureTimer: ReturnType<typeof setTimeout> | undefined;
let autoRetryWaveActive = false;
let currentGen = 1;
let statsByGen = new Map<number, GenStats>();

/**
 * Single owner of the root <html data-siu-hidden> marker. Kept in sync even when
 * no component subscribes (both rails hidden / page loaded hidden) and never
 * removed on unsubscribe. CSS keyed on this attribute pauses all CSS animations
 * (element and pseudo-element) and cancels transitions.
 */
function syncHiddenMarker() {
  if (typeof document === 'undefined' || !document.documentElement) return;
  if (isPageHidden()) {
    if (document.documentElement.dataset.siuHidden !== 'true') {
      document.documentElement.dataset.siuHidden = 'true';
    }
  } else if (document.documentElement.dataset.siuHidden !== undefined) {
    delete document.documentElement.dataset.siuHidden;
  }
}

function emit(event: PageLifecycleEvent) {
  for (const listener of Array.from(listeners)) {
    try {
      listener(event);
    } catch {
      /* one broken subscriber must not block others */
    }
  }
}

function clearLifecycleTimers() {
  if (onlineTimer !== undefined) {
    clearTimeout(onlineTimer);
    onlineTimer = undefined;
  }
  if (recoveryTimer !== undefined) {
    clearTimeout(recoveryTimer);
    recoveryTimer = undefined;
  }
  if (recoverySafetyTimer !== undefined) {
    clearTimeout(recoverySafetyTimer);
    recoverySafetyTimer = undefined;
  }
  if (failureTimer !== undefined) {
    clearTimeout(failureTimer);
    failureTimer = undefined;
  }
}

function statsFor(gen: number, create = true): GenStats | undefined {
  let rec = statsByGen.get(gen);
  if (!rec && create) {
    rec = { gen, pendingCount: 0, startSeq: 0, latestSeq: {}, outcomes: {}, offlineSeen: false, watchers: [] };
    statsByGen.set(gen, rec);
    // Bound memory: only current and the two most recent generations are needed.
    for (const key of Array.from(statsByGen.keys())) {
      if (key < currentGen - 2) statsByGen.delete(key);
    }
  }
  return rec;
}

function recAllSettledOk(rec: GenStats | undefined): boolean {
  if (!rec) return false;
  if (rec.pendingCount > 0 || rec.offlineSeen) return false;
  const kinds = Object.keys(rec.outcomes);
  if (kinds.length === 0) return false;
  // Bootstrap is required for any resume recovery; other kinds are required
  // only once a view actually issued a request of that kind in this generation.
  if (rec.outcomes.bootstrap !== 'ok') return false;
  return kinds.every((k) => rec.outcomes[k] === 'ok');
}

/**
 * Observe a real view RPC promise for resume/recovery readiness without
 * changing its result or error semantics. Only requests issued while visible
 * in the current lifecycle generation affect readiness; late results from
 * older generations or pre-hide requests never trigger or block recovery.
 */
export function trackLifecycleRequest<T>(promise: Promise<T>, kind: LifecycleRequestKind = 'view'): Promise<T> {
  if (isPageHidden()) return promise;
  const gen = currentGen;
  const rec = statsFor(gen);
  if (!rec) return promise;
  const mySeq = ++rec.startSeq;
  rec.pendingCount += 1;
  let settled = false;
  const done = (ok: boolean) => {
    if (settled) return;
    settled = true;
    rec.pendingCount = Math.max(0, rec.pendingCount - 1);
    if (mySeq >= (rec.latestSeq[kind] || 0)) {
      rec.latestSeq[kind] = mySeq;
      rec.outcomes[kind] = ok ? 'ok' : 'error';
    }
    if (ok) {
      autoRetryWaveActive = false;
    }
    const cbs = rec.watchers.splice(0);
    for (const cb of cbs) {
      try {
        cb();
      } catch {
        /* ignore watcher failure */
      }
    }
    if (!ok && gen === currentGen) {
      scheduleFailureRecovery();
    }
  };
  promise.then(
    () => done(true),
    () => done(false),
  );
  return promise;
}

function emitOnlineRecovery() {
  if (isPageHidden()) return;
  const now = Date.now();
  // Coalesce bursts from visibilitychange/online/offline/failure timers into
  // one shared recovery event per 200ms window.
  if (now - lastOnlineEmitAt < 200) return;
  lastOnlineEmitAt = now;
  lastVisibleResumeAt = 0;
  bootstrapInflight = new WeakMap();
  if (recoverySafetyTimer !== undefined) {
    clearTimeout(recoverySafetyTimer);
    recoverySafetyTimer = undefined;
  }
  currentGen += 1;
  emit({ type: 'online', hidden: false });
}

function runOnlineRecoveryCheck(gen: number) {
  if (isPageHidden() || gen !== currentGen) return;
  const rec = statsFor(gen, false);
  if (rec && rec.pendingCount > 0) {
    // In-flight resume request: do not issue parallel duplicate fetches.
    // Re-check as soon as one settles, with a single bounded safety cap for
    // hung requests (one-shot timer, never an interval/poller).
    const cb = () => {
      if (rec.watchers.includes(cb)) rec.watchers = rec.watchers.filter((f) => f !== cb);
      runOnlineRecoveryCheck(gen);
    };
    if (!rec.watchers.includes(cb)) rec.watchers.push(cb);
    if (recoverySafetyTimer === undefined) {
      recoverySafetyTimer = setTimeout(() => {
        recoverySafetyTimer = undefined;
        if (!isPageHidden() && currentGen === gen) emitOnlineRecovery();
      }, 1500);
    }
    return;
  }
  if (recAllSettledOk(rec)) {
    // Visible resume already succeeded: an overlapping `online` within the
    // resume window must NOT trigger a duplicate batch of requests.
    return;
  }
  emitOnlineRecovery();
}

function scheduleOnlineRecoveryCheck(delayMs: number) {
  if (isPageHidden()) return;
  if (recoveryTimer !== undefined) return;
  const gen = currentGen;
  recoveryTimer = setTimeout(() => {
    recoveryTimer = undefined;
    runOnlineRecoveryCheck(gen);
  }, delayMs);
}

function scheduleFailureRecovery() {
  if (isPageHidden()) return;
  if (typeof navigator !== 'undefined' && navigator.onLine === false) {
    // Still offline: never poll/retry on a timer. Mark offlineSeen so the next
    // `online` event always triggers a trailing recovery check.
    const rec = statsFor(currentGen, true);
    if (rec) rec.offlineSeen = true;
    return;
  }
  if (autoRetryWaveActive) return;
  // Browser considers itself online (delayed/partial failure after `online`
  // or transient server/SSE hiccup): coalesce failures into ONE bounded retry
  // wave per outage. If that wave also fails, further auto retries stop until
  // a fresh success or a new `online`/`visibility` signal arrives (no loop).
  autoRetryWaveActive = true;
  if (failureTimer !== undefined) return;
  failureTimer = setTimeout(() => {
    failureTimer = undefined;
    runOnlineRecoveryCheck(currentGen);
  }, 60);
}

function handleVisibility() {
  const hidden = isPageHidden();
  syncHiddenMarker();
  clearLifecycleTimers();
  if (hidden) {
    // Drop pre-hide inflight sharing and bump generation so late pre-hide
    // responses/failures can never mutate or trigger current recovery.
    bootstrapInflight = new WeakMap();
    lastVisibleResumeAt = 0;
    currentGen += 1;
    statsFor(currentGen, true);
  } else {
    bootstrapInflight = new WeakMap();
    lastVisibleResumeAt = Date.now();
    currentGen += 1;
    statsFor(currentGen, true);
  }
  emit({ type: 'visibility', hidden });
}

function handleOnline() {
  const hidden = isPageHidden();
  if (hidden) {
    bootstrapInflight = new WeakMap();
    emit({ type: 'online', hidden: true });
    return;
  }
  bootstrapInflight = new WeakMap();
  autoRetryWaveActive = false; // a fresh external `online` signal re-arms one recovery wave
  const now = Date.now();
  if (now - lastVisibleResumeAt < 250) {
    // Never swallow `online` inside the post-visible window: a trailing check
    // verifies whether resume succeeded (skip duplicate) or failed/partially
    // failed (emit ONE merged recovery event once pending settles).
    scheduleOnlineRecoveryCheck(40);
    return;
  }
  if (onlineTimer !== undefined) return;
  onlineTimer = setTimeout(() => {
    onlineTimer = undefined;
    if (isPageHidden()) return;
    emitOnlineRecovery();
  }, 40);
}

function handleOffline() {
  bootstrapInflight = new WeakMap();
  const rec = statsFor(currentGen, true);
  if (rec) rec.offlineSeen = true;
  emit({ type: 'offline', hidden: isPageHidden() });
}

function attach() {
  if (attached) return;
  attached = true;
  syncHiddenMarker();
  if (typeof document !== 'undefined') {
    document.addEventListener('visibilitychange', handleVisibility);
  }
  if (typeof window !== 'undefined') {
    window.addEventListener('online', handleOnline);
    window.addEventListener('offline', handleOffline);
  }
}

// Attach at module load so the root marker and visibility tracking do not
// depend on Sidebar/RightPanel or any store being mounted. DOM listeners stay
// attached for the lifetime of the page even when subscriber count drops to 0.
attach();

export function subscribePageLifecycle(listener: PageLifecycleListener): () => void {
  listeners.add(listener);
  attach();
  syncHiddenMarker();
  return () => {
    listeners.delete(listener);
  };
}

/**
 * Integration hook for the streaming/reconnect branch: call once from the
 * shared EventSource `open` handler (in main.tsx where the single EventSource
 * lives) so all views resync through this lifecycle instead of each fetching.
 */
export function notifyStreamOpenResync(): void {
  if (isPageHidden()) return;
  emitOnlineRecovery();
}

/**
 * Shared visible-only getBootstrap. Returns null while the document is hidden
 * so hidden pushes/timers/resumes never issue a view refresh request. Each
 * underlying single-flight RPC is also tracked for resume recovery readiness.
 */
export function fetchVisibleBootstrap(bridge?: ApiBridge): Promise<BootstrapData> | null {
  if (!bridge || isPageHidden()) return null;
  const existing = bootstrapInflight.get(bridge);
  if (existing) return existing;
  const request = trackLifecycleRequest(bridge.getBootstrap(), 'bootstrap');
  const tracked = request.finally(() => {
    if (bootstrapInflight.get(bridge) === tracked) bootstrapInflight.delete(bridge);
  });
  bootstrapInflight.set(bridge, tracked);
  return tracked;
}

export function usePageLifecycle(handler: PageLifecycleListener): void {
  const ref = React.useRef(handler);
  ref.current = handler;
  React.useEffect(() => subscribePageLifecycle((event) => ref.current(event)), []);
}

/**
 * Subscribe a component to visible resume / online recovery. Central lifecycle
 * already coalesces and suppresses redundant online emissions, so this hook
 * passes through every emitted resume event (including failure-recovery ones).
 */
export function useVisibleResync(onResume: () => void, onHidden?: () => void): void {
  const resumeRef = React.useRef(onResume);
  resumeRef.current = onResume;
  const hiddenRef = React.useRef(onHidden);
  hiddenRef.current = onHidden;
  React.useEffect(() => {
    return subscribePageLifecycle((event) => {
      if (event.type === 'visibility') {
        if (event.hidden) hiddenRef.current?.();
        else resumeRef.current();
        return;
      }
      if (event.type === 'online' && !event.hidden) {
        resumeRef.current();
      }
    });
  }, []);
}
