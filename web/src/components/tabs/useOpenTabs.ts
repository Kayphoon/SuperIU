import { useCallback, useEffect, useReducer } from 'react';

export interface OpenTab {
  key: string;
  projectId: string;
  threadId?: string;
  title: string;
  agent?: string;
}

export interface TabsState {
  tabs: OpenTab[];
  activeId?: string;
}

export interface UseOpenTabsResult {
  tabs: OpenTab[];
  activeId?: string;
  openTab: (tab: OpenTab) => void;
  closeTab: (key: string) => void;
  setActive: (key: string) => void;
  closeOthers: (key: string) => void;
  closeAll: () => void;
}

export type TabsAction =
  | { type: 'open'; tab: OpenTab }
  | { type: 'close'; key: string }
  | { type: 'setActive'; key: string }
  | { type: 'closeOthers'; key: string }
  | { type: 'closeAll' };

export const OPEN_TABS_STORAGE_KEY = 'superiu.openTabs';

/** Unified key rule: main chat is `<projectId>:main`, worker is `<projectId>:<threadId>`. */
export function tabKeyOf(projectId: string, threadId?: string): string {
  const tid = typeof threadId === 'string' ? threadId.trim() : '';
  return `${projectId}:${tid || 'main'}`;
}

export function emptyTabsState(): TabsState {
  return { tabs: [], activeId: undefined };
}

/**
 * Pure state transitions for the open-tab list. Exported for node tests and
 * for integrators that want to drive the list from their own store.
 */
export function tabsReducer(state: TabsState, action: TabsAction): TabsState {
  switch (action.type) {
    case 'open': {
      const incoming = action.tab;
      const idx = state.tabs.findIndex((t) => t.key === incoming.key);
      if (idx >= 0) {
        const tabs = state.tabs.map((t, i) =>
          i === idx
            ? {
                ...t,
                projectId: incoming.projectId,
                threadId: incoming.threadId,
                title: incoming.title,
                agent: incoming.agent !== undefined ? incoming.agent : t.agent,
              }
            : t,
        );
        return { tabs, activeId: incoming.key };
      }
      return { tabs: [...state.tabs, { ...incoming }], activeId: incoming.key };
    }
    case 'close': {
      const idx = state.tabs.findIndex((t) => t.key === action.key);
      if (idx < 0) return state;
      const tabs = state.tabs.filter((_, i) => i !== idx);
      if (state.activeId !== action.key) {
        return { tabs, activeId: state.activeId };
      }
      // Right neighbour first, then left neighbour.
      const nextActive = tabs[idx] ?? tabs[idx - 1];
      return { tabs, activeId: nextActive?.key };
    }
    case 'setActive': {
      if (!state.tabs.some((t) => t.key === action.key)) return state;
      if (state.activeId === action.key) return state;
      return { ...state, activeId: action.key };
    }
    case 'closeOthers': {
      const target = state.tabs.find((t) => t.key === action.key);
      if (!target) return state;
      if (state.tabs.length === 1 && state.activeId === action.key) return state;
      return { tabs: [target], activeId: action.key };
    }
    case 'closeAll': {
      if (state.tabs.length === 0 && state.activeId === undefined) return state;
      return { tabs: [], activeId: undefined };
    }
    default:
      return state;
  }
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value);
}

function isOpenTab(value: unknown): value is OpenTab {
  if (!isRecord(value)) return false;
  if (typeof value.key !== 'string' || value.key.length === 0) return false;
  if (typeof value.projectId !== 'string' || value.projectId.length === 0) return false;
  if (typeof value.title !== 'string') return false;
  if (value.threadId !== undefined && typeof value.threadId !== 'string') return false;
  if (value.agent !== undefined && typeof value.agent !== 'string') return false;
  return true;
}

/**
 * Parse persisted state. Corrupted JSON, wrong shapes or invalid tab entries
 * fall back to an empty state; missing/invalid activeId falls back to the
 * first valid tab.
 */
export function parseStoredTabs(raw: string | null | undefined): TabsState {
  if (typeof raw !== 'string' || raw.trim() === '') return emptyTabsState();
  let parsed: unknown;
  try {
    parsed = JSON.parse(raw);
  } catch {
    return emptyTabsState();
  }
  if (!isRecord(parsed) || !Array.isArray(parsed.tabs)) return emptyTabsState();

  const tabs: OpenTab[] = [];
  const seen = new Set<string>();
  for (const item of parsed.tabs) {
    if (!isOpenTab(item)) return emptyTabsState();
    if (seen.has(item.key)) continue;
    seen.add(item.key);
    const tab: OpenTab = {
      key: item.key,
      projectId: item.projectId,
      title: item.title,
    };
    if (item.threadId !== undefined) tab.threadId = item.threadId;
    if (item.agent !== undefined) tab.agent = item.agent;
    tabs.push(tab);
  }
  if (tabs.length === 0) return emptyTabsState();

  const storedActive = typeof parsed.activeId === 'string' ? parsed.activeId : undefined;
  const activeId =
    storedActive && tabs.some((t) => t.key === storedActive) ? storedActive : tabs[0].key;
  return { tabs, activeId };
}

export function serializeTabs(state: TabsState): string {
  return JSON.stringify({ tabs: state.tabs, activeId: state.activeId });
}

export function readStoredTabs(): TabsState {
  try {
    if (typeof window === 'undefined' || !window.sessionStorage) return emptyTabsState();
    return parseStoredTabs(window.sessionStorage.getItem(OPEN_TABS_STORAGE_KEY));
  } catch {
    return emptyTabsState();
  }
}

export function writeStoredTabs(state: TabsState): void {
  try {
    if (typeof window === 'undefined' || !window.sessionStorage) return;
    window.sessionStorage.setItem(OPEN_TABS_STORAGE_KEY, serializeTabs(state));
  } catch {
    // Storage can be unavailable (private mode / quota); tabs still work in memory.
  }
}

export function useOpenTabs(): UseOpenTabsResult {
  const [state, dispatch] = useReducer(tabsReducer, undefined, () => readStoredTabs());

  useEffect(() => {
    writeStoredTabs(state);
  }, [state]);

  const openTab = useCallback((tab: OpenTab) => {
    dispatch({ type: 'open', tab });
  }, []);
  const closeTab = useCallback((key: string) => {
    dispatch({ type: 'close', key });
  }, []);
  const setActive = useCallback((key: string) => {
    dispatch({ type: 'setActive', key });
  }, []);
  const closeOthers = useCallback((key: string) => {
    dispatch({ type: 'closeOthers', key });
  }, []);
  const closeAll = useCallback(() => {
    dispatch({ type: 'closeAll' });
  }, []);

  return {
    tabs: state.tabs,
    activeId: state.activeId,
    openTab,
    closeTab,
    setActive,
    closeOthers,
    closeAll,
  };
}
