import * as React from 'react';
import type { ApiBridge, BootstrapData } from '../api/types';

/**
 * Shared page-lifecycle and visible-only refresh scheduling.
 *
 * One DOM listener set (visibilitychange/online/offline) is shared by every
 * mounted view. Hidden pages never schedule automatic fetches; visible resume
 * calls `refreshVisibleBootstrap` so all panels share one in-flight request
 * instead of firing one getBootstrap per component.
 */
export type PageLifecycleEvent =
  | { type: 'visibility'; hidden: boolean }
  | { type: 'online'; hidden: boolean }
  | { type: 'offline'; hidden: boolean };

export type PageLifecycleListener = (event: PageLifecycleEvent) => void;

export function isPageHidden(): boolean {
  return typeof document !== 'undefined' && document.hidden;
}

const listeners = new Set<PageLifecycleListener>();
let attached = false;
let bootstrapInflight = new WeakMap<ApiBridge, Promise<BootstrapData>>();
let lastVisibleResumeAt = 0;
let onlineTimer: ReturnType<typeof setTimeout> | undefined;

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

function handleVisibility() {
  const hidden = isPageHidden();
  syncHiddenMarker();
  // Drop a pre-hide shared request so a later resume starts a fresh fetch
  // instead of reusing a response that may predate the hidden period.
  if (hidden) {
    bootstrapInflight = new WeakMap();
    lastVisibleResumeAt = 0;
    if (onlineTimer !== undefined) {
      clearTimeout(onlineTimer);
      onlineTimer = undefined;
    }
  } else {
    lastVisibleResumeAt = Date.now();
    if (onlineTimer !== undefined) {
      clearTimeout(onlineTimer);
      onlineTimer = undefined;
    }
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
  const now = Date.now();
  if (now - lastVisibleResumeAt < 250) return;
  // Coalesce with a visibilitychange that fires within ~40ms of online.
  if (onlineTimer !== undefined) clearTimeout(onlineTimer);
  onlineTimer = setTimeout(() => {
    onlineTimer = undefined;
    if (isPageHidden() || Date.now() - lastVisibleResumeAt < 250) return;
    lastVisibleResumeAt = Date.now();
    emit({ type: 'online', hidden: false });
  }, 40);
}

function handleOffline() {
  bootstrapInflight = new WeakMap();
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
 * Shared visible-only getBootstrap. Returns null while the document is hidden
 * so hidden pushes/timers/resumes never issue a view refresh request.
 */
export function fetchVisibleBootstrap(bridge?: ApiBridge): Promise<BootstrapData> | null {
  if (!bridge || isPageHidden()) return null;
  const existing = bootstrapInflight.get(bridge);
  if (existing) return existing;
  const request = bridge.getBootstrap();
  const tracked = request.finally(() => {
    if (bootstrapInflight.get(bridge) === tracked) bootstrapInflight.delete(bridge);
  });
  bootstrapInflight.set(bridge, tracked);
  return tracked;
}

/**
 * Subscribe a component to visible resume / online recovery. `onHidden` is the
 * place to invalidate in-flight request ids without scheduling any new work.
 */
export function usePageLifecycle(handler: PageLifecycleListener): void {
  const ref = React.useRef(handler);
  ref.current = handler;
  React.useEffect(() => subscribePageLifecycle((event) => ref.current(event)), []);
}

export function useVisibleResync(onResume: () => void, onHidden?: () => void): void {
  const resumeRef = React.useRef(onResume);
  resumeRef.current = onResume;
  const hiddenRef = React.useRef(onHidden);
  hiddenRef.current = onHidden;
  React.useEffect(() => {
    let lastResumeAt = 0;
    return subscribePageLifecycle((event) => {
      if (event.type === 'visibility') {
        if (event.hidden) {
          lastResumeAt = 0;
          hiddenRef.current?.();
        } else {
          lastResumeAt = Date.now();
          resumeRef.current();
        }
        return;
      }
      if (event.type === 'online' && !event.hidden) {
        const now = Date.now();
        // visibilitychange + online often fire together after a tab returns;
        // let them share the same resume refresh instead of duplicating it.
        if (now - lastResumeAt < 180) return;
        lastResumeAt = now;
        resumeRef.current();
      }
    });
  }, []);
}
