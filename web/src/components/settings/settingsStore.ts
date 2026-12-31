import { useCallback, useEffect, useRef, useState } from 'react';

export interface WebUISettings {
  theme: 'light' | 'dark' | 'system';
  fontSize: 'compact' | 'default' | 'large';
  defaultLeadAgent: string;
  defaultLeadModel: string;
  showWorkingStrip: boolean;
  collapseCompletedThreads: boolean;
  autoOpenProgressCards: boolean;
  notifyOnInbox: boolean;
  showTokenUsage: boolean;
  serverAddr: string;
  autoTidyMemory: boolean;
  tidyIntervalMin: number;
  guardMainLoop: boolean;
}

export const SETTINGS_STORAGE_KEY = 'superiu.webui.settings';
export const SETTINGS_CHANGED_EVENT = 'superiu-settings-changed';

export const DEFAULT_SETTINGS: WebUISettings = {
  theme: 'system',
  fontSize: 'default',
  defaultLeadAgent: 'claude',
  defaultLeadModel: '',
  showWorkingStrip: true,
  collapseCompletedThreads: true,
  autoOpenProgressCards: true,
  notifyOnInbox: false,
  showTokenUsage: true,
  serverAddr: '',
  autoTidyMemory: false,
  tidyIntervalMin: 30,
  guardMainLoop: true,
};

const THEMES: ReadonlyArray<WebUISettings['theme']> = ['light', 'dark', 'system'];
const FONT_SIZES: ReadonlyArray<WebUISettings['fontSize']> = ['compact', 'default', 'large'];
const TIDY_INTERVALS = [15, 30, 60] as const;

function asBoolean(value: unknown, fallback: boolean): boolean {
  return typeof value === 'boolean' ? value : fallback;
}

function asString(value: unknown, fallback: string): string {
  return typeof value === 'string' ? value : fallback;
}

function normalizeSettings(raw: unknown): WebUISettings {
  if (!raw || typeof raw !== 'object') {
    return { ...DEFAULT_SETTINGS };
  }
  const input = raw as Record<string, unknown>;
  const theme = THEMES.includes(input.theme as WebUISettings['theme'])
    ? (input.theme as WebUISettings['theme'])
    : DEFAULT_SETTINGS.theme;
  const fontSize = FONT_SIZES.includes(input.fontSize as WebUISettings['fontSize'])
    ? (input.fontSize as WebUISettings['fontSize'])
    : DEFAULT_SETTINGS.fontSize;
  const tidyIntervalMin = TIDY_INTERVALS.includes(Number(input.tidyIntervalMin) as 15 | 30 | 60)
    ? Number(input.tidyIntervalMin)
    : DEFAULT_SETTINGS.tidyIntervalMin;
  const defaultLeadAgent = asString(input.defaultLeadAgent, DEFAULT_SETTINGS.defaultLeadAgent).trim();

  return {
    theme,
    fontSize,
    defaultLeadAgent: defaultLeadAgent || DEFAULT_SETTINGS.defaultLeadAgent,
    defaultLeadModel: asString(input.defaultLeadModel, DEFAULT_SETTINGS.defaultLeadModel),
    showWorkingStrip: asBoolean(input.showWorkingStrip, DEFAULT_SETTINGS.showWorkingStrip),
    collapseCompletedThreads: asBoolean(
      input.collapseCompletedThreads,
      DEFAULT_SETTINGS.collapseCompletedThreads,
    ),
    autoOpenProgressCards: asBoolean(
      input.autoOpenProgressCards,
      DEFAULT_SETTINGS.autoOpenProgressCards,
    ),
    notifyOnInbox: asBoolean(input.notifyOnInbox, DEFAULT_SETTINGS.notifyOnInbox),
    showTokenUsage: asBoolean(input.showTokenUsage, DEFAULT_SETTINGS.showTokenUsage),
    serverAddr: asString(input.serverAddr, DEFAULT_SETTINGS.serverAddr),
    autoTidyMemory: asBoolean(input.autoTidyMemory, DEFAULT_SETTINGS.autoTidyMemory),
    tidyIntervalMin,
    guardMainLoop: asBoolean(input.guardMainLoop, DEFAULT_SETTINGS.guardMainLoop),
  };
}

function settingsEqual(a: WebUISettings, b: WebUISettings): boolean {
  return (
    a.theme === b.theme &&
    a.fontSize === b.fontSize &&
    a.defaultLeadAgent === b.defaultLeadAgent &&
    a.defaultLeadModel === b.defaultLeadModel &&
    a.showWorkingStrip === b.showWorkingStrip &&
    a.collapseCompletedThreads === b.collapseCompletedThreads &&
    a.autoOpenProgressCards === b.autoOpenProgressCards &&
    a.notifyOnInbox === b.notifyOnInbox &&
    a.showTokenUsage === b.showTokenUsage &&
    a.serverAddr === b.serverAddr &&
    a.autoTidyMemory === b.autoTidyMemory &&
    a.tidyIntervalMin === b.tidyIntervalMin &&
    a.guardMainLoop === b.guardMainLoop
  );
}

export function loadSettings(): WebUISettings {
  if (typeof window === 'undefined') {
    return { ...DEFAULT_SETTINGS };
  }
  try {
    const raw = window.localStorage.getItem(SETTINGS_STORAGE_KEY);
    if (!raw) return { ...DEFAULT_SETTINGS };
    return normalizeSettings(JSON.parse(raw) as unknown);
  } catch {
    return { ...DEFAULT_SETTINGS };
  }
}

export function saveSettings(s: WebUISettings): void {
  if (typeof window === 'undefined') return;
  const next = normalizeSettings(s);
  try {
    window.localStorage.setItem(SETTINGS_STORAGE_KEY, JSON.stringify(next));
  } catch {
    // Storage can be unavailable (private mode, quota, sandbox); keep in-memory state usable.
  }
  try {
    window.dispatchEvent(
      new CustomEvent<WebUISettings>(SETTINGS_CHANGED_EVENT, { detail: next }),
    );
  } catch {
    // CustomEvent may be unavailable in very old environments; state still updates locally.
  }
}

function applyTheme(theme: WebUISettings['theme']): void {
  if (typeof document === 'undefined') return;
  const root = document.documentElement;
  if (theme !== 'system') {
    root.dataset.theme = theme;
    return;
  }
  if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') {
    root.dataset.theme = 'light';
    return;
  }
  const query = window.matchMedia('(prefers-color-scheme: dark)');
  root.dataset.theme = query.matches ? 'dark' : 'light';
}

export function useSettings(): [WebUISettings, (patch: Partial<WebUISettings>) => void] {
  const [settings, setSettings] = useState<WebUISettings>(() => loadSettings());
  const latestRef = useRef(settings);
  latestRef.current = settings;

  useEffect(() => {
    if (typeof window === 'undefined') return;
    const commit = (next: WebUISettings) => {
      latestRef.current = next;
      setSettings((prev) => (settingsEqual(prev, next) ? prev : next));
    };
    const onChanged = (event: Event) => {
      const detail = (event as CustomEvent<WebUISettings>).detail;
      commit(detail ? normalizeSettings(detail) : loadSettings());
    };
    const onStorage = (event: StorageEvent) => {
      if (event.key !== null && event.key !== SETTINGS_STORAGE_KEY) return;
      commit(loadSettings());
    };
    window.addEventListener(SETTINGS_CHANGED_EVENT, onChanged as EventListener);
    window.addEventListener('storage', onStorage);
    return () => {
      window.removeEventListener(SETTINGS_CHANGED_EVENT, onChanged as EventListener);
      window.removeEventListener('storage', onStorage);
    };
  }, []);

  useEffect(() => {
    if (typeof window === 'undefined' || typeof document === 'undefined') return;
    if (settings.theme !== 'system') {
      applyTheme(settings.theme);
      return;
    }
    applyTheme('system');
    if (typeof window.matchMedia !== 'function') return;
    const query = window.matchMedia('(prefers-color-scheme: dark)');
    const onChange = () => applyTheme('system');
    if (typeof query.addEventListener === 'function') {
      query.addEventListener('change', onChange);
      return () => query.removeEventListener('change', onChange);
    }
    if (typeof query.addListener === 'function') {
      query.addListener(onChange);
      return () => query.removeListener(onChange);
    }
  }, [settings.theme]);

  const update = useCallback((patch: Partial<WebUISettings>) => {
    const next = normalizeSettings({ ...latestRef.current, ...patch });
    latestRef.current = next;
    setSettings((prev) => (settingsEqual(prev, next) ? prev : next));
    saveSettings(next);
  }, []);

  return [settings, update];
}
