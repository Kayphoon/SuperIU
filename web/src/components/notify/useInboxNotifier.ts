import { useCallback, useEffect, useRef, useState } from 'react';
import type { ApiBridge, InboxItem } from '../../api/types';
import { InboxProtocol, type CachedInboxWatermark, type InboxPushFrame } from '../../lib/inbox-protocol';
import { fetchVisibleBootstrap, isPageHidden, subscribePageLifecycle } from '../../lib/visibility';

export const SETTINGS_STORAGE_KEY = 'superiu.webui.settings';
export const NOTIFY_SETTINGS_EVENT = 'superiu-settings-changed';
export const MAX_INLINE_NOTIFICATIONS = 3;
export const INBOX_POLL_INTERVAL_MS = 20_000;
export const SNAPSHOT_FALLBACK_INTERVAL_MS = 30_000;
export const INBOX_BASELINE_CACHE_KEY = 'superiu.inbox.knownIds.v1';

interface CachedInboxBaseline {
  ids: string[];
  savedAt: number;
  epoch?: string;
  maxSeq?: number;
}

type ExtendedInboxItem = InboxItem & { inboxSeq?: number };

function readCachedInboxBaseline(): CachedInboxBaseline | null {
  try {
    if (typeof window === 'undefined' || !window.sessionStorage) return null;
    const raw = window.sessionStorage.getItem(INBOX_BASELINE_CACHE_KEY);
    if (!raw) return null;
    const parsed = JSON.parse(raw) as Partial<CachedInboxBaseline>;
    if (!parsed || !Array.isArray(parsed.ids)) return null;
    const ids = parsed.ids.filter((x): x is string => typeof x === 'string').slice(-200);
    const savedAt = typeof parsed.savedAt === 'number' && Number.isFinite(parsed.savedAt) ? parsed.savedAt : 0;
    return {
      ids,
      savedAt,
      epoch: typeof parsed.epoch === 'string' ? parsed.epoch : '',
      maxSeq: typeof parsed.maxSeq === 'number' && Number.isFinite(parsed.maxSeq) ? parsed.maxSeq : 0,
    };
  } catch {
    return null;
  }
}

function writeCachedInboxBaseline(
  ids: ReadonlySet<string>,
  meta?: { epoch?: string; maxSeq?: number },
): void {
  try {
    if (typeof window === 'undefined' || !window.sessionStorage) return;
    const prev = readCachedInboxBaseline();
    const epoch = meta?.epoch || prev?.epoch || '';
    const maxSeq = meta?.epoch && prev?.epoch && meta.epoch !== prev.epoch ? meta.maxSeq || 0 : Math.max(prev?.maxSeq || 0, meta?.maxSeq || 0);
    const arr = Array.from(ids).slice(-200);
    window.sessionStorage.setItem(
      INBOX_BASELINE_CACHE_KEY,
      JSON.stringify({ ids: arr, savedAt: Date.now(), epoch, maxSeq }),
    );
  } catch {
    // Storage unavailable (private mode / sandbox): in-memory baseline still works.
  }
}

/* Per-bridge stream cache and notified-id memory survive StrictMode effect
 * remounts without creating extra subscriptions or re-notifying items. */
type ExtendedInboxPush = InboxPushFrame;

interface InboxStreamCache {
  rev: number;
  lastFrame: ExtendedInboxPush | null;
  epoch: string;
  maxSeq: number;
}

const streamCacheByBridge = new WeakMap<ApiBridge, InboxStreamCache>();
const notifiedIdsByBridge = new WeakMap<ApiBridge, Set<string>>();

function ensureInboxStreamCache(bridge: ApiBridge): InboxStreamCache {
  let c = streamCacheByBridge.get(bridge);
  if (c) return c;
  c = { rev: 0, lastFrame: null, epoch: '', maxSeq: 0 };
  streamCacheByBridge.set(bridge, c);
  bridge.onEvent((ev) => {
    if (ev.type !== 'inbox') return;
    const ext = ev as unknown as ExtendedInboxPush;
    const cached = streamCacheByBridge.get(bridge);
    if (!cached) return;
    cached.rev += 1;
    cached.lastFrame = ext;
    if (ext.inboxEpoch) cached.epoch = ext.inboxEpoch;
    if (typeof ext.inboxMaxSeq === 'number') cached.maxSeq = Math.max(cached.maxSeq, ext.inboxMaxSeq);
    for (const it of ext.items || []) {
      const seq = (it as ExtendedInboxItem).inboxSeq;
      if (typeof seq === 'number') cached.maxSeq = Math.max(cached.maxSeq, seq);
    }
  });
  return c;
}

function getNotifiedIds(bridge: ApiBridge): Set<string> {
  let set = notifiedIdsByBridge.get(bridge);
  if (!set) {
    set = new Set<string>();
    notifiedIdsByBridge.set(bridge, set);
  }
  return set;
}

function maxSeqInItems(items: readonly InboxItem[]): number {
  let m = 0;
  for (const it of items || []) {
    const s = (it as ExtendedInboxItem).inboxSeq;
    if (typeof s === 'number' && s > m) m = s;
  }
  return m;
}

/**
 * Pure baseline partition for the FIRST inbox event arriving before initial
 * bootstrap has initialized our id baseline (e.g. initial hidden tab or
 * bootstrap in-flight when page hid). Only items provably created after page
 * load (or absent from a session baseline cache without a timestamp) are
 * candidates for notification; pre-existing items are never replayed.
 */
export function partitionUninitializedInbox(
  items: readonly InboxItem[],
  cachedOldIds: ReadonlySet<string> | null,
  createdAfterMs: number,
): { oldIds: Set<string>; freshItems: InboxItem[] } {
  const oldIds = new Set<string>();
  const freshItems: InboxItem[] = [];
  const seen = new Set<string>();
  for (const item of items || []) {
    if (!item || typeof item.id !== 'string' || seen.has(item.id)) continue;
    seen.add(item.id);
    const createdMs = Date.parse(item.createdAt || '');
    let isOld: boolean;
    if (Number.isFinite(createdMs)) {
      isOld = createdMs <= createdAfterMs || Boolean(cachedOldIds?.has(item.id));
    } else {
      isOld = cachedOldIds ? cachedOldIds.has(item.id) : true;
    }
    if (isOld) oldIds.add(item.id);
    else freshItems.push(item);
  }
  return { oldIds, freshItems };
}

export interface UseInboxNotifierOptions {
  /** Optional explicit override; when omitted, reads notifyOnInbox from localStorage. */
  enabled?: boolean;
  bridge?: ApiBridge;
  /** Defaults to the initial document.title (or 'SuperIU'). */
  baseTitle?: string;
  onOpenInbox?: () => void;
  onOpenThread?: (projectId: string, threadId?: string) => void;
}

export interface UseInboxNotifierResult {
  inboxCount: number;
  permission: NotificationPermission | 'unsupported';
  requestPermission: () => Promise<NotificationPermission | 'unsupported'>;
  testNotify: () => void;
}

/**
 * Pure diff: returns inbox items whose id was not present in prevIds.
 * - prevIds == null/undefined means "first load": suppress everything.
 * - An empty Set/array means the previous list was known and empty, so any
 *   next item is considered new again (e.g. after clear-all then re-arrival).
 */
export { diffNewInbox } from '../../lib/inbox-protocol';

export function formatInboxTitle(baseTitle: string, inboxCount: number): string {
  return inboxCount > 0 ? `(${inboxCount}) ${baseTitle}` : baseTitle;
}

export function readNotifyOnInbox(): boolean {
  try {
    // Product default is OFF (DEFAULT_SETTINGS.notifyOnInbox = false). Never
    // pop notifications or auto-request permission unless user enabled it.
    if (typeof window === 'undefined' || !window.localStorage) return false;
    const raw = window.localStorage.getItem(SETTINGS_STORAGE_KEY);
    if (raw == null || raw.trim() === '') return false;
    try {
      const parsed: unknown = JSON.parse(raw);
      if (typeof parsed === 'boolean') return parsed;
      if (parsed && typeof parsed === 'object') {
        const obj = parsed as Record<string, unknown>;
        if (typeof obj.notifyOnInbox === 'boolean') return obj.notifyOnInbox;
        const nested = obj.settings;
        if (
          nested &&
          typeof nested === 'object' &&
          typeof (nested as Record<string, unknown>).notifyOnInbox === 'boolean'
        ) {
          return (nested as Record<string, unknown>).notifyOnInbox as boolean;
        }
      }
    } catch {
      if (raw.trim() === 'false') return false;
      if (raw.trim() === 'true') return true;
    }
  } catch {
    // localStorage can be unavailable (private mode / sandbox).
  }
  return false;
}

function isNotificationSupported(): boolean {
  return typeof window !== 'undefined' && 'Notification' in window;
}

function getNotificationPermission(): NotificationPermission | 'unsupported' {
  if (!isNotificationSupported()) return 'unsupported';
  try {
    return window.Notification.permission;
  } catch {
    return 'unsupported';
  }
}

function fallbackBody(item: InboxItem): string {
  switch (item.kind) {
    case 'question':
      return '有新的问题待你拍板';
    case 'approval':
      return '有新的审批待你确认';
    case 'permission':
      return '有新的权限请求待你确认';
    case 'review':
      return '有新的复核事项待你处理';
    case 'error':
      return '有新的错误需要你处理';
    default:
      return '有新的待拍板事项需要你处理';
  }
}

export function useInboxNotifier(options: UseInboxNotifierOptions = {}): UseInboxNotifierResult {
  const { enabled, baseTitle: baseTitleOption, bridge: bridgeOption, onOpenInbox, onOpenThread } = options;

  const onOpenInboxRef = useRef<(() => void) | undefined>(onOpenInbox);
  onOpenInboxRef.current = onOpenInbox;
  const onOpenThreadRef = useRef<((projectId: string, threadId?: string) => void) | undefined>(onOpenThread);
  onOpenThreadRef.current = onOpenThread;

  const [inbox, setInbox] = useState<InboxItem[]>([]);
  const inboxCount = inbox.length;
  const [permission, setPermission] = useState<NotificationPermission | 'unsupported'>(() =>
    getNotificationPermission(),
  );

  const protoRef = useRef<InboxProtocol | null>(null);
  const lastAppliedFrameRef = useRef<InboxPushFrame | null>(null);

  const [settingEnabled, setSettingEnabled] = useState<boolean>(() => readNotifyOnInbox());
  const effectiveEnabled = enabled !== undefined ? enabled : settingEnabled;
  const enabledRef = useRef(effectiveEnabled);
  enabledRef.current = effectiveEnabled;

  // React to SettingsModal changes (same-tab custom event + cross-tab storage).
  useEffect(() => {
    if (enabled !== undefined) return;
    if (typeof window === 'undefined') return;
    const sync = () => setSettingEnabled(readNotifyOnInbox());
    const onStorage = (event: StorageEvent) => {
      if (event.key === null || event.key === SETTINGS_STORAGE_KEY) sync();
    };
    window.addEventListener(NOTIFY_SETTINGS_EVENT, sync);
    window.addEventListener('storage', onStorage);
    return () => {
      window.removeEventListener(NOTIFY_SETTINGS_EVENT, sync);
      window.removeEventListener('storage', onStorage);
    };
  }, [enabled]);

  // Keep permission state fresh when the user changes it in browser UI.
  useEffect(() => {
    if (typeof window === 'undefined') return;
    const sync = () => setPermission(getNotificationPermission());
    window.addEventListener('focus', sync);
    const unsubVisibility = subscribePageLifecycle((event) => {
      if (event.type === 'visibility') sync();
    });
    return () => {
      window.removeEventListener('focus', sync);
      unsubVisibility();
    };
  }, []);

  const initialTitleRef = useRef<string | null>(null);
  if (initialTitleRef.current === null) {
    initialTitleRef.current =
      typeof document !== 'undefined' && document.title ? document.title : 'SuperIU';
  }
  const originalTitleRef = useRef<string | null>(null);
  if (originalTitleRef.current === null && typeof document !== 'undefined') {
    originalTitleRef.current = document.title;
  }
  const baseTitle = baseTitleOption ?? initialTitleRef.current;

  useEffect(() => {
    if (typeof document === 'undefined') return;
    const nextTitle = formatInboxTitle(baseTitle, inboxCount);
    if (document.title !== nextTitle) document.title = nextTitle;
  }, [baseTitle, inboxCount]);

  // Restore the original title on unmount.
  useEffect(() => {
    return () => {
      if (typeof document !== 'undefined' && originalTitleRef.current !== null) {
        document.title = originalTitleRef.current;
      }
    };
  }, []);

  const requestPermission = useCallback(async (): Promise<NotificationPermission | 'unsupported'> => {
    if (!isNotificationSupported()) {
      setPermission('unsupported');
      return 'unsupported';
    }
    try {
      const result = await window.Notification.requestPermission();
      const next = result || window.Notification.permission;
      setPermission(next);
      return next;
    } catch {
      const current = getNotificationPermission();
      setPermission(current);
      return current;
    }
  }, []);

  const showNotification = useCallback(
    (title: string, notificationOptions: NotificationOptions, onClick: () => void) => {
      if (!isNotificationSupported()) return;
      try {
        const notification = new window.Notification(title, notificationOptions);
        notification.onclick = () => {
          try {
            notification.close();
          } catch {
            // ignore
          }
          try {
            window.focus();
          } catch {
            // ignore
          }
          try {
            onClick();
          } catch {
            // ignore callback errors
          }
        };
      } catch {
        // Some environments throw when notifications are blocked/unavailable.
      }
    },
    [],
  );

  const notifyNewItems = useCallback(
    (items: InboxItem[]) => {
      if (items.length === 0) return;
      if (!enabledRef.current) return;
      if (!isNotificationSupported()) return;
      if (window.Notification.permission !== 'granted') return;

      const openItem = (item: InboxItem) => {
        if (item.threadId && onOpenThreadRef.current) {
          onOpenThreadRef.current(item.projectId, item.threadId);
        } else {
          onOpenInboxRef.current?.();
        }
      };

      if (items.length > MAX_INLINE_NOTIFICATIONS) {
        showNotification(
          `有 ${items.length} 项新事项待你拍板`,
          { body: '点击打开待拍板列表', tag: 'superiu-inbox-batch' },
          () => {
            if (onOpenInboxRef.current) {
              onOpenInboxRef.current();
              return;
            }
            const firstWithThread = items.find((item) => item.threadId);
            if (firstWithThread?.threadId && onOpenThreadRef.current) {
              onOpenThreadRef.current(firstWithThread.projectId, firstWithThread.threadId);
            }
          },
        );
        return;
      }

      for (const item of items) {
        showNotification(
          item.title || '有新的待拍板事项',
          { body: item.detail?.trim() || fallbackBody(item), tag: item.id },
          () => openItem(item),
        );
      }
    },
    [showNotification],
  );

  // Baseline + monotonic sequence protocol (pure machine, zero clock skew).
  const canNotifyNow = useCallback((): boolean => {
    return (
      enabledRef.current &&
      isNotificationSupported() &&
      window.Notification.permission === 'granted'
    );
  }, []);

  const handleOutcome = useCallback(
    (out: { accepted: boolean; items: InboxItem[]; notify: InboxItem[]; watermark: CachedInboxWatermark | null }) => {
      if (!out.accepted) return;
      setInbox(out.items);
      if (out.notify.length > 0) notifyNewItems(out.notify);
      if (out.watermark) {
        writeCachedInboxBaseline(new Set(out.watermark.ids), { epoch: out.watermark.epoch, maxSeq: out.watermark.maxSeq });
      }
    },
    [notifyNewItems],
  );

  // Initial bootstrap + event subscription + 20s visible-only polling fallback.
  useEffect(() => {
    const bridge = bridgeOption ?? (typeof window !== 'undefined' ? window.superiu : undefined);
    if (!bridge) return;

    if (!protoRef.current) {
      protoRef.current = new InboxProtocol({
        notified: getNotifiedIds(bridge),
        cached: readCachedInboxBaseline(),
      });
    }
    const proto = protoRef.current;
    const cache = ensureInboxStreamCache(bridge);
    let alive = true;
    let lastRefresh = Date.now();
    let loadSeq = 0;

    const loadBootstrap = async () => {
      const pending = fetchVisibleBootstrap(bridge);
      if (!pending) return;
      const req = ++loadSeq;
      const revAtStart = proto.currentRevision();
      try {
        const boot = await pending;
        if (!alive || req !== loadSeq) return;
        const out = proto.applyBootstrap(
          boot.inbox,
          { epoch: cache.epoch || undefined, maxSeq: cache.maxSeq || undefined },
          revAtStart,
          canNotifyNow(),
        );
        if (!out.accepted) return;
        lastRefresh = Date.now();
        handleOutcome(out);
      } catch {
        // Transient failure: event push or polling will retry.
      }
    };

    const off = bridge.onEvent((ev) => {
      if (!alive) return;
      if (ev.type === 'inbox') {
        // Uses push payload directly: zero view requests while hidden.
        lastRefresh = Date.now();
        const frame = ev as unknown as InboxPushFrame;
        lastAppliedFrameRef.current = frame;
        handleOutcome(proto.applyPush(frame, canNotifyNow()));
      } else if (ev.type === 'snapshot') {
        if (isPageHidden()) return;
        if (Date.now() - lastRefresh > SNAPSHOT_FALLBACK_INTERVAL_MS) {
          void loadBootstrap();
        }
      }
    });

    if (cache.lastFrame && cache.lastFrame !== lastAppliedFrameRef.current) {
      lastAppliedFrameRef.current = cache.lastFrame;
      handleOutcome(proto.applyPush(cache.lastFrame, canNotifyNow()));
    }

    void loadBootstrap();

    let timer: number | undefined;
    const stopTimer = () => {
      if (timer !== undefined) {
        window.clearInterval(timer);
        timer = undefined;
      }
    };
    const startTimer = () => {
      if (timer !== undefined || isPageHidden()) return;
      timer = window.setInterval(() => {
        if (!isPageHidden()) void loadBootstrap();
      }, INBOX_POLL_INTERVAL_MS);
    };
    const unsubLifecycle = subscribePageLifecycle((ev) => {
      if (ev.type === 'visibility') {
        if (ev.hidden) {
          loadSeq += 1;
          stopTimer();
        } else {
          startTimer();
          void loadBootstrap();
        }
      } else if (ev.type === 'online' && !ev.hidden) {
        void loadBootstrap();
      }
    });
    startTimer();

    return () => {
      alive = false;
      off();
      stopTimer();
      unsubLifecycle();
    };
  }, [bridgeOption, canNotifyNow, handleOutcome]);

  const showTestNotification = useCallback(() => {
    if (!isNotificationSupported()) return;
    if (window.Notification.permission !== 'granted') return;
    showNotification(
      'SuperIU 通知测试 · 有 1 项待拍板事项',
      { body: '点击打开待拍板列表', tag: 'superiu-notify-test' },
      () => {
        onOpenInboxRef.current?.();
      },
    );
  }, [showNotification]);

  const testNotify = useCallback(() => {
    if (!isNotificationSupported()) return;
    if (window.Notification.permission === 'granted') {
      showTestNotification();
      return;
    }
    void requestPermission().then((result) => {
      if (result === 'granted') showTestNotification();
    });
  }, [requestPermission, showTestNotification]);

  return {
    inboxCount,
    permission,
    requestPermission,
    testNotify,
  };
}
