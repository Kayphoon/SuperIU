import React, {
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
  type KeyboardEvent as ReactKeyboardEvent,
  type ReactNode,
} from 'react';
import type { ApiBridge, BootstrapData, ChatMessage, Project, WorkerThread } from '../../api/types';
import {
  findHighlightRanges,
  getMessageText,
  searchMessagesLocal,
  type HighlightRange,
  type LocalSearchHit,
} from './searchIndex';
import { fetchVisibleBootstrap, isPageHidden, subscribePageLifecycle } from '../../lib/visibility';
import './SearchView.css';

export interface SearchViewProps {
  bridge?: ApiBridge;
  onOpenChat?: (projectId: string, threadId?: string, messageId?: string) => void;
  initialQuery?: string;
  onClose?: () => void;
}

type ScopeFilter = 'all' | 'main' | 'thread';
type RoleFilter = 'all' | 'user' | 'assistant';

interface RawServerResult {
  projectId: string;
  threadId?: string | null;
  messageId: string;
  snippet: string;
  timestamp?: string;
  role?: string;
  authorLabel?: string;
  agent?: string;
  title?: string;
  projectName?: string;
  threadTitle?: string;
  highlights?: Array<{ start?: unknown; end?: unknown }>;
  [key: string]: unknown;
}

interface ContextMessage {
  id: string;
  role: string;
  authorLabel?: string;
  text: string;
  timestamp: string;
  isCurrent: boolean;
}

interface SearchResultItem {
  key: string;
  projectId: string;
  threadId?: string;
  messageId: string;
  projectName: string;
  threadTitle: string;
  role: string;
  authorLabel?: string;
  agent?: string;
  timestamp: string;
  snippet: string;
  highlights: HighlightRange[];
  prefixEllipsis: boolean;
  suffixEllipsis: boolean;
  matchCount: number;
  context?: ContextMessage[];
}

interface SearchSession {
  key: string;
  projectId: string;
  threadId?: string;
  title: string;
  projectName: string;
  updatedAt?: string;
}

const SUGGESTED_QUERIES = ['命令面板', '快捷键', '主题', 'bug', '决策', 'Diff', '搜索'];

const SCOPE_OPTIONS: Array<{ value: ScopeFilter; label: string }> = [
  { value: 'all', label: '全部' },
  { value: 'main', label: '仅主对话' },
  { value: 'thread', label: '仅子线程' },
];

const ROLE_OPTIONS: Array<{ value: RoleFilter; label: string }> = [
  { value: 'all', label: '全部' },
  { value: 'user', label: '只看用户说过' },
  { value: 'assistant', label: '只看 AI 回复' },
];

const THREAD_STATUS_LABELS: Record<string, string> = {
  working: '进行中',
  idle: '空闲',
  done: '完成',
  error: '错误',
  needs_input: '待确认',
  unknown: '未知',
};

/* -------------------------------------------------------------------------- */
/* Icons                                                                      */
/* -------------------------------------------------------------------------- */

const iconProps = {
  viewBox: '0 0 24 24',
  fill: 'none',
  stroke: 'currentColor',
  strokeWidth: 1.8,
  strokeLinecap: 'round' as const,
  strokeLinejoin: 'round' as const,
  'aria-hidden': true,
  className: 'siu-searchview-icon',
};

function SearchIcon() {
  return (
    <svg {...iconProps}>
      <circle cx="11" cy="11" r="7" />
      <path d="m20 20-3.6-3.6" />
    </svg>
  );
}

function FolderIcon() {
  return (
    <svg {...iconProps}>
      <path d="M3.5 7.5a2 2 0 0 1 2-2h4l2 2h7a2 2 0 0 1 2 2v7a2 2 0 0 1-2 2h-13a2 2 0 0 1-2-2z" />
    </svg>
  );
}

function CloseIcon() {
  return (
    <svg {...iconProps}>
      <path d="M6 6l12 12M18 6 6 18" />
    </svg>
  );
}

function ChevronIcon() {
  return (
    <svg {...iconProps} className="siu-searchview-icon siu-searchview-chevron">
      <path d="m6 9 6 6 6-6" />
    </svg>
  );
}

/* -------------------------------------------------------------------------- */
/* Helpers                                                                    */
/* -------------------------------------------------------------------------- */

function roleLabel(role: string): string {
  if (role === 'user') return '你';
  if (role === 'assistant') return '助手';
  if (role === 'system') return '系统';
  return role || '助手';
}

function roleModifier(role: string): string {
  if (role === 'user') return 'user';
  if (role === 'assistant') return 'assistant';
  if (role === 'system') return 'system';
  return 'assistant';
}

function normalizeRole(value: unknown): string {
  if (value === 'user' || value === 'assistant' || value === 'system') return value;
  if (typeof value === 'string' && value.length > 0) return value;
  return 'assistant';
}

function threadStatusLabel(status: string): string {
  return THREAD_STATUS_LABELS[status] ?? '未知';
}

function formatTimestamp(value: string): string {
  if (!value) return '';
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return value;
  const now = new Date();
  const pad = (part: number) => String(part).padStart(2, '0');
  if (date.toDateString() === now.toDateString()) {
    return `${pad(date.getHours())}:${pad(date.getMinutes())}`;
  }
  if (date.getFullYear() === now.getFullYear()) {
    return `${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}`;
  }
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}`;
}

function isRawServerResult(value: unknown): value is RawServerResult {
  if (!value || typeof value !== 'object') return false;
  const record = value as Record<string, unknown>;
  if (typeof record.projectId !== 'string' || typeof record.messageId !== 'string') return false;
  if (typeof record.snippet !== 'string') return false;
  if (record.threadId !== undefined && record.threadId !== null && typeof record.threadId !== 'string') {
    return false;
  }
  if (record.timestamp !== undefined && typeof record.timestamp !== 'string') return false;
  return true;
}

function isServerResultArray(value: unknown): value is RawServerResult[] {
  return Array.isArray(value) && value.every(isRawServerResult);
}

function matchesScope(threadId: string | undefined, scope: ScopeFilter): boolean {
  if (scope === 'all') return true;
  if (scope === 'main') return !threadId;
  return Boolean(threadId);
}

function matchesRole(role: string | undefined, filter: RoleFilter): boolean {
  if (filter === 'all') return true;
  return role === filter;
}

function normalizeRanges(ranges: HighlightRange[], textLength: number): HighlightRange[] {
  const clean = ranges
    .map((range) => ({
      start: Math.max(0, Math.min(textLength, Math.floor(range.start))),
      end: Math.max(0, Math.min(textLength, Math.floor(range.end))),
    }))
    .filter((range) => Number.isFinite(range.start) && Number.isFinite(range.end) && range.end > range.start)
    .sort((a, b) => a.start - b.start || a.end - b.end);

  const merged: HighlightRange[] = [];
  for (const range of clean) {
    const last = merged[merged.length - 1];
    if (last && range.start < last.end) {
      last.end = Math.max(last.end, range.end);
    } else {
      merged.push({ ...range });
    }
  }
  return merged;
}

function renderSnippet(text: string, ranges: HighlightRange[]): ReactNode {
  const normalized = normalizeRanges(ranges, text.length);
  if (normalized.length === 0) return <>{text}</>;

  const nodes: ReactNode[] = [];
  let cursor = 0;

  normalized.forEach((range, index) => {
    if (range.start > cursor) {
      nodes.push(<React.Fragment key={`text-${index}-${cursor}`}>{text.slice(cursor, range.start)}</React.Fragment>);
    }
    nodes.push(
      <mark className="siu-searchview-mark" key={`mark-${index}-${range.start}`}>
        {text.slice(range.start, range.end)}
      </mark>,
    );
    cursor = range.end;
  });

  if (cursor < text.length) {
    nodes.push(<React.Fragment key={`text-end-${cursor}`}>{text.slice(cursor)}</React.Fragment>);
  }

  return <>{nodes}</>;
}

function sortByTimestampDesc(a: SearchResultItem, b: SearchResultItem): number {
  const ta = Date.parse(a.timestamp);
  const tb = Date.parse(b.timestamp);
  return (Number.isNaN(tb) ? 0 : tb) - (Number.isNaN(ta) ? 0 : ta);
}

function toContextMessage(message: ChatMessage, isCurrent: boolean): ContextMessage {
  return {
    id: message.id,
    role: message.role,
    authorLabel: message.authorLabel,
    text: getMessageText(message) || '（无文本内容）',
    timestamp: message.createdAt,
    isCurrent,
  };
}

function fallbackContext(item: SearchResultItem): ContextMessage[] {
  return [
    {
      id: item.messageId,
      role: item.role,
      authorLabel: item.authorLabel,
      text: item.snippet,
      timestamp: item.timestamp,
      isCurrent: true,
    },
  ];
}

function buildServerResults(
  raw: RawServerResult[],
  query: string,
  bootstrap: BootstrapData | null,
): SearchResultItem[] {
  const projectMap = new Map<string, Project>();
  (bootstrap?.projects ?? []).forEach((project) => projectMap.set(project.id, project));
  const threadMap = new Map<string, WorkerThread>();
  (bootstrap?.threads ?? []).forEach((thread) => threadMap.set(thread.id, thread));

  return raw.map((item, index) => {
    const project = projectMap.get(item.projectId);
    const threadId = item.threadId ? item.threadId : undefined;
    const thread = threadId ? threadMap.get(threadId) : undefined;
    const projectName = item.projectName || project?.name || item.projectId;
    const threadTitle =
      item.threadTitle ||
      item.title ||
      (threadId ? thread?.title ?? threadId : `${projectName} · 主对话`);

    const snippet = item.snippet;
    let highlights: HighlightRange[] = [];
    if (Array.isArray(item.highlights)) {
      highlights = item.highlights
        .map((range) => ({
          start: Number(range?.start),
          end: Number(range?.end),
        }))
        .filter(
          (range) =>
            Number.isFinite(range.start) &&
            Number.isFinite(range.end) &&
            range.start >= 0 &&
            range.end > range.start &&
            range.end <= snippet.length,
        );
    }
    if (highlights.length === 0) {
      highlights = findHighlightRanges(snippet, query);
    }

    return {
      key: `${item.projectId}:${threadId ?? 'main'}:${item.messageId}:${index}`,
      projectId: item.projectId,
      threadId,
      messageId: item.messageId,
      projectName,
      threadTitle,
      role: normalizeRole(item.role ?? item['messageRole'] ?? item['authorRole']),
      authorLabel: item.authorLabel,
      agent: item.agent,
      timestamp: item.timestamp ?? '',
      snippet,
      highlights,
      prefixEllipsis: false,
      suffixEllipsis: false,
      matchCount: Math.max(1, highlights.length),
    };
  });
}

function toResultFromLocal(
  hit: LocalSearchHit,
  session: SearchSession,
  messages: ChatMessage[],
): SearchResultItem {
  const index = messages.findIndex((message) => message.id === hit.messageId);
  let context: ContextMessage[] | undefined;
  if (index >= 0) {
    const slice = messages.slice(Math.max(0, index - 3), Math.min(messages.length, index + 4));
    context = slice.map((message) => toContextMessage(message, message.id === hit.messageId));
  }

  return {
    key: `${session.projectId}:${session.threadId ?? 'main'}:${hit.messageId}`,
    projectId: session.projectId,
    threadId: session.threadId,
    messageId: hit.messageId,
    projectName: session.projectName,
    threadTitle: session.threadId ? session.title : `${session.projectName} · 主对话`,
    role: hit.role,
    authorLabel: hit.authorLabel,
    agent: hit.agent,
    timestamp: hit.timestamp,
    snippet: hit.snippet,
    highlights: hit.highlights,
    prefixEllipsis: hit.prefixEllipsis,
    suffixEllipsis: hit.suffixEllipsis,
    matchCount: hit.matchCount,
    context,
  };
}

function buildSearchSessions(
  data: BootstrapData,
  projectFilter: string,
  scopeFilter: ScopeFilter,
): SearchSession[] {
  const projects = data.projects ?? [];
  const projectById = new Map<string, Project>();
  projects.forEach((project) => projectById.set(project.id, project));

  const sessions: SearchSession[] = [];

  for (const project of projects) {
    if (projectFilter !== 'all' && project.id !== projectFilter) continue;
    if (scopeFilter === 'all' || scopeFilter === 'main') {
      sessions.push({
        key: `${project.id}:main`,
        projectId: project.id,
        title: '主对话',
        projectName: project.name,
      });
    }
  }

  const threads = [...(data.threads ?? [])].sort((a, b) => {
    const ta = Date.parse(a.updatedAt);
    const tb = Date.parse(b.updatedAt);
    return (Number.isNaN(tb) ? 0 : tb) - (Number.isNaN(ta) ? 0 : ta);
  });

  for (const thread of threads) {
    if (projectFilter !== 'all' && thread.projectId !== projectFilter) continue;
    if (scopeFilter === 'main') continue;
    const project = projectById.get(thread.projectId);
    sessions.push({
      key: `${thread.projectId}:${thread.id}`,
      projectId: thread.projectId,
      threadId: thread.id,
      title: thread.title,
      projectName: project?.name ?? thread.projectId,
      updatedAt: thread.updatedAt,
    });
  }

  return sessions;
}

async function mapWithConcurrency<T, R>(
  items: T[],
  limit: number,
  mapper: (item: T, index: number) => Promise<R>,
): Promise<R[]> {
  if (items.length === 0) return [];
  const results = new Array<R>(items.length);
  let cursor = 0;
  const workerCount = Math.min(Math.max(1, limit), items.length);

  const workers = Array.from({ length: workerCount }, async () => {
    while (cursor < items.length) {
      const index = cursor;
      cursor += 1;
      results[index] = await mapper(items[index], index);
    }
  });

  await Promise.all(workers);
  return results;
}

async function tryServerSearch(query: string, projectFilter: string): Promise<RawServerResult[] | null> {
  if (typeof fetch !== 'function') return null;
  try {
    const response = await fetch('/api/searchMessages', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        query,
        projectId: projectFilter === 'all' ? '' : projectFilter,
        limit: 200,
      }),
    });
    if (!response.ok) return null;
    const payload: unknown = await response.json();
    if (!isServerResultArray(payload)) return null;
    return payload;
  } catch {
    return null;
  }
}

/* -------------------------------------------------------------------------- */
/* Component                                                                  */
/* -------------------------------------------------------------------------- */

export function SearchView({ bridge, onOpenChat, initialQuery, onClose }: SearchViewProps) {
  const api = bridge ?? (typeof window !== 'undefined' ? window.superiu : undefined);

  const [inputValue, setInputValue] = useState(initialQuery ?? '');
  const [debouncedQuery, setDebouncedQuery] = useState((initialQuery ?? '').trim());
  const [bootstrap, setBootstrap] = useState<BootstrapData | null>(null);
  const [projectFilter, setProjectFilter] = useState<string>('all');
  const [scopeFilter, setScopeFilter] = useState<ScopeFilter>('all');
  const [roleFilter, setRoleFilter] = useState<RoleFilter>('all');
  const [results, setResults] = useState<SearchResultItem[]>([]);
  const [searching, setSearching] = useState(false);
  const [searchSource, setSearchSource] = useState<'idle' | 'server' | 'local'>('idle');
  const [activeIndex, setActiveIndex] = useState(0);
  const [expandedKey, setExpandedKey] = useState<string | null>(null);
  const [contextCache, setContextCache] = useState<Record<string, ContextMessage[]>>({});
  const [contextLoadingKey, setContextLoadingKey] = useState<string | null>(null);

  const bootstrapRef = useRef<BootstrapData | null>(null);
  const inputRef = useRef<HTMLInputElement>(null);
  const listRef = useRef<HTMLDivElement>(null);
  const [resumeEpoch, setResumeEpoch] = useState(0);

  useEffect(() => {
    return subscribePageLifecycle((event) => {
      if ((event.type === 'visibility' || event.type === 'online') && !event.hidden) {
        setResumeEpoch((n) => n + 1);
      }
    });
  }, []);

  const applyBootstrap = useCallback((data: BootstrapData) => {
    bootstrapRef.current = data;
    setBootstrap(data);
  }, []);

  /* Sync initialQuery if the parent supplies a new one. */
  useEffect(() => {
    if (initialQuery === undefined) return;
    setInputValue(initialQuery);
    setDebouncedQuery(initialQuery.trim());
  }, [initialQuery]);

  /* Load bootstrap + refresh on snapshot/threads pushes. */
  useEffect(() => {
    if (!api) {
      bootstrapRef.current = null;
      setBootstrap(null);
      return;
    }
    let alive = true;
    let seq = 0;

    const load = async () => {
      const pending = fetchVisibleBootstrap(api);
      if (!pending) return;
      const req = ++seq;
      try {
        const data = await pending;
        if (alive && req === seq && !isPageHidden()) applyBootstrap(data);
      } catch {
        // Keep the previous bootstrap snapshot when refresh fails.
      }
    };

    void load();
    const unsubscribe = api.onEvent((event) => {
      if (isPageHidden()) return;
      if (event.type === 'snapshot' || event.type === 'threads') {
        void load();
      }
    });
    const unsubLifecycle = subscribePageLifecycle((event) => {
      if (event.type === 'visibility' && event.hidden) {
        seq += 1;
        return;
      }
      if ((event.type === 'visibility' || event.type === 'online') && !event.hidden) {
        void load();
      }
    });

    return () => {
      alive = false;
      unsubscribe?.();
      unsubLifecycle();
    };
  }, [api, applyBootstrap]);

  /* 250ms input debounce. */
  useEffect(() => {
    const timer = window.setTimeout(() => {
      setDebouncedQuery(inputValue.trim());
    }, 250);
    return () => window.clearTimeout(timer);
  }, [inputValue]);

  /* "/" focuses the big search input when no editable element is focused. */
  useEffect(() => {
    const handleWindowKeyDown = (event: KeyboardEvent) => {
      if (event.defaultPrevented || event.metaKey || event.ctrlKey || event.altKey) return;
      if (event.key !== '/') return;
      const target = event.target;
      if (target instanceof HTMLElement) {
        const tag = target.tagName.toLowerCase();
        if (tag === 'input' || tag === 'textarea' || tag === 'select' || target.isContentEditable) {
          return;
        }
      }
      event.preventDefault();
      inputRef.current?.focus();
      inputRef.current?.select();
    };

    window.addEventListener('keydown', handleWindowKeyDown);
    return () => window.removeEventListener('keydown', handleWindowKeyDown);
  }, []);

  /* Search: try POST /api/searchMessages first, fall back to local bridge search. */
  useEffect(() => {
    const query = debouncedQuery.trim();
    if (!query) {
      setResults([]);
      setSearching(false);
      setSearchSource('idle');
      setActiveIndex(0);
      setExpandedKey(null);
      return;
    }
    if (isPageHidden()) return;

    let cancelled = false;

    const run = async () => {
      setSearching(true);
      setResults([]);
      setActiveIndex(0);
      setExpandedKey(null);
      setContextCache({});
      setContextLoadingKey(null);

      const serverRaw = await tryServerSearch(query, projectFilter);
      if (cancelled || isPageHidden()) return;

      if (serverRaw) {
        const items = buildServerResults(serverRaw, query, bootstrapRef.current)
          .filter((item) => projectFilter === 'all' || item.projectId === projectFilter)
          .filter((item) => matchesScope(item.threadId, scopeFilter))
          .filter((item) => matchesRole(item.role, roleFilter))
          .sort(sortByTimestampDesc);
        setResults(items);
        setSearchSource('server');
        setSearching(false);
        return;
      }

      if (!api) {
        setResults([]);
        setSearchSource('local');
        setSearching(false);
        return;
      }

      let data = bootstrapRef.current;
      if (!data) {
        const pending = fetchVisibleBootstrap(api);
        if (pending) {
          try {
            data = await pending;
            if (!cancelled && !isPageHidden()) applyBootstrap(data);
          } catch {
            data = null;
          }
        } else {
          data = null;
        }
      }
      if (cancelled || isPageHidden()) return;
      if (!data) {
        setResults([]);
        setSearchSource('local');
        setSearching(false);
        return;
      }

      const sessions = buildSearchSessions(data, projectFilter, scopeFilter).slice(0, 40);
      const fetched = await mapWithConcurrency(sessions, 6, async (session) => {
        try {
          const params = session.threadId
            ? { projectId: session.projectId, threadId: session.threadId }
            : { projectId: session.projectId };
          const response = await api.getMessages(params);
          return { session, messages: response.messages ?? [] };
        } catch {
          return { session, messages: [] as ChatMessage[] };
        }
      });
      if (cancelled || isPageHidden()) return;

      const localResults: SearchResultItem[] = [];
      for (const { session, messages } of fetched) {
        const hits = searchMessagesLocal(messages, query, {
          contextChars: 50,
          projectId: session.projectId,
          threadId: session.threadId,
          projectName: session.projectName,
          title: session.title,
        });
        for (const hit of hits) {
          if (!matchesScope(hit.threadId, scopeFilter)) continue;
          if (!matchesRole(hit.role, roleFilter)) continue;
          localResults.push(toResultFromLocal(hit, session, messages));
        }
      }

      localResults.sort(sortByTimestampDesc);
      setResults(localResults);
      setSearchSource('local');
      setSearching(false);
    };

    void run();
    return () => {
      cancelled = true;
    };
  }, [debouncedQuery, projectFilter, scopeFilter, roleFilter, api, bootstrap, applyBootstrap, resumeEpoch]);

  const trimmedInput = inputValue.trim();
  const trimmedQuery = debouncedQuery.trim();
  const showIdle = trimmedInput.length === 0;
  const isDebouncing = trimmedInput !== trimmedQuery;
  const showLoading = !showIdle && (searching || isDebouncing) && results.length === 0;

  const activeIndexSafe = results.length > 0 ? Math.min(activeIndex, results.length - 1) : 0;
  const activeResult = results[activeIndexSafe];

  useEffect(() => {
    setActiveIndex(0);
  }, [debouncedQuery, projectFilter, scopeFilter, roleFilter]);

  useEffect(() => {
    if (results.length === 0) {
      if (activeIndex !== 0) setActiveIndex(0);
    } else if (activeIndex >= results.length) {
      setActiveIndex(results.length - 1);
    }
  }, [results.length, activeIndex]);

  useEffect(() => {
    if (results.length === 0) return;
    const container = listRef.current;
    if (!container) return;
    const element = container.querySelector<HTMLElement>(`[data-result-index="${activeIndexSafe}"]`);
    element?.scrollIntoView({ block: 'nearest' });
  }, [activeIndexSafe, results.length]);

  const projectNameById = useMemo(() => {
    const map = new Map<string, string>();
    (bootstrap?.projects ?? []).forEach((project) => map.set(project.id, project.name));
    return map;
  }, [bootstrap]);

  const recentThreads = useMemo(() => {
    const threads = bootstrap?.threads ?? [];
    return [...threads]
      .sort((a, b) => {
        const ta = Date.parse(a.updatedAt);
        const tb = Date.parse(b.updatedAt);
        return (Number.isNaN(tb) ? 0 : tb) - (Number.isNaN(ta) ? 0 : ta);
      })
      .slice(0, 6);
  }, [bootstrap]);

  const openResult = useCallback(
    (item: SearchResultItem | undefined) => {
      if (!item) return;
      onOpenChat?.(item.projectId, item.threadId, item.messageId);
    },
    [onOpenChat],
  );

  const applySuggestion = useCallback((term: string) => {
    setInputValue(term);
    setDebouncedQuery(term);
    inputRef.current?.focus();
  }, []);

  const handleClear = useCallback(() => {
    setInputValue('');
    setDebouncedQuery('');
    inputRef.current?.focus();
  }, []);

  const toggleExpand = useCallback(
    async (item: SearchResultItem) => {
      if (expandedKey === item.key) {
        setExpandedKey(null);
        return;
      }
      setExpandedKey(item.key);

      if (item.context && item.context.length > 0) return;
      if (contextCache[item.key]) return;

      if (!api) {
        setContextCache((previous) => ({ ...previous, [item.key]: fallbackContext(item) }));
        return;
      }

      setContextLoadingKey(item.key);
      try {
        const params = item.threadId
          ? { projectId: item.projectId, threadId: item.threadId }
          : { projectId: item.projectId };
        const response = await api.getMessages(params);
        const messages = response.messages ?? [];
        const index = messages.findIndex((message) => message.id === item.messageId);
        let context: ContextMessage[];
        if (index >= 0) {
          const slice = messages.slice(Math.max(0, index - 3), Math.min(messages.length, index + 4));
          context = slice.map((message) => toContextMessage(message, message.id === item.messageId));
        } else {
          context = fallbackContext(item);
        }
        setContextCache((previous) => ({ ...previous, [item.key]: context }));
      } catch {
        setContextCache((previous) => ({ ...previous, [item.key]: fallbackContext(item) }));
      } finally {
        setContextLoadingKey((previous) => (previous === item.key ? null : previous));
      }
    },
    [api, contextCache, expandedKey],
  );

  const handleKeyDown = (event: ReactKeyboardEvent<HTMLElement>) => {
    if (event.key === 'Escape') {
      if (inputValue.length > 0) {
        event.preventDefault();
        handleClear();
      } else if (onClose) {
        event.preventDefault();
        onClose();
      }
      return;
    }

    const target = event.target as HTMLElement | null;
    const tag = target?.tagName?.toLowerCase();

    if (results.length > 0) {
      if (event.key === 'ArrowDown' && tag !== 'select') {
        event.preventDefault();
        setActiveIndex((index) => (index + 1) % results.length);
        return;
      }
      if (event.key === 'ArrowUp' && tag !== 'select') {
        event.preventDefault();
        setActiveIndex((index) => (index - 1 + results.length) % results.length);
        return;
      }
      if (event.key === 'Enter' && tag !== 'select' && tag !== 'textarea' && tag !== 'button') {
        event.preventDefault();
        openResult(activeResult);
      }
    }
  };

  const handleBoxKeyDown = (event: ReactKeyboardEvent<HTMLInputElement>) => {
    if (event.key === 'Escape') {
      event.preventDefault();
      event.stopPropagation();
      if (inputValue.length > 0) {
        handleClear();
      } else {
        onClose?.();
      }
    }
  };

  const sourceLabel = searchSource === 'server' ? '后端搜索' : searchSource === 'local' ? '本地回退搜索' : '';

  return (
    <section className="siu-searchview" onKeyDown={handleKeyDown} aria-label="全局会话搜索">
      <header className="siu-searchview-header">
        <div className="siu-searchview-title-row">
          <div>
            <div className="siu-searchview-eyebrow">Global Search</div>
            <h1 className="siu-searchview-heading">全局会话搜索</h1>
            <p className="siu-searchview-subheading">跨项目搜索历史消息内容，快速定位某次决策、bug 讨论或工具输出。</p>
          </div>
          {onClose ? (
            <button type="button" className="siu-searchview-close" onClick={onClose} aria-label="关闭搜索">
              <CloseIcon />
            </button>
          ) : null}
        </div>

        <div className="siu-searchview-box">
          <span className="siu-searchview-box-icon">
            <SearchIcon />
          </span>
          <input
            ref={inputRef}
            className="siu-searchview-input"
            value={inputValue}
            onChange={(event) => setInputValue(event.target.value)}
            onKeyDown={handleBoxKeyDown}
            placeholder="搜索所有项目的历史消息、决策或 bug 讨论…"
            aria-label="搜索历史消息"
            spellCheck={false}
            autoComplete="off"
            autoFocus={Boolean(initialQuery)}
          />
          {inputValue.length > 0 ? (
            <button type="button" className="siu-searchview-clear" onClick={handleClear} aria-label="清空搜索">
              <CloseIcon />
            </button>
          ) : null}
          <kbd className="siu-searchview-kbd siu-searchview-box-hint" title="按 / 聚焦搜索框">
            /
          </kbd>
        </div>

        <div className="siu-searchview-filters">
          <label className="siu-searchview-select-wrap">
            <span className="siu-searchview-select-label">项目</span>
            <select
              className="siu-searchview-select"
              value={projectFilter}
              onChange={(event) => setProjectFilter(event.target.value)}
              aria-label="按项目筛选"
            >
              <option value="all">全部项目</option>
              {(bootstrap?.projects ?? []).map((project) => (
                <option key={project.id} value={project.id}>
                  {project.name}
                </option>
              ))}
            </select>
          </label>

          <div className="siu-searchview-segmented" role="group" aria-label="会话范围筛选">
            {SCOPE_OPTIONS.map((option) => (
              <button
                key={option.value}
                type="button"
                className="siu-searchview-segment"
                data-active={scopeFilter === option.value}
                aria-pressed={scopeFilter === option.value}
                onClick={() => setScopeFilter(option.value)}
              >
                {option.label}
              </button>
            ))}
          </div>

          <div className="siu-searchview-segmented" role="group" aria-label="角色筛选">
            {ROLE_OPTIONS.map((option) => (
              <button
                key={option.value}
                type="button"
                className="siu-searchview-segment"
                data-active={roleFilter === option.value}
                aria-pressed={roleFilter === option.value}
                onClick={() => setRoleFilter(option.value)}
              >
                {option.label}
              </button>
            ))}
          </div>
        </div>
      </header>

      <div className="siu-searchview-meta">
        <div className="siu-searchview-meta-left">
          {showIdle ? (
            <span>输入关键词开始搜索，按 / 可随时聚焦搜索框</span>
          ) : searching || isDebouncing ? (
            <span>正在搜索历史消息…</span>
          ) : (
            <>
              <span>找到 {results.length} 条结果</span>
              {sourceLabel ? <span className="siu-searchview-source-badge">{sourceLabel}</span> : null}
            </>
          )}
        </div>
        {!showIdle && !searching && !isDebouncing && results.length > 0 ? (
          <span className="siu-searchview-meta-hint">按时间倒序 · ↑↓ 选择 · Enter 打开</span>
        ) : null}
      </div>

      {showIdle ? (
        <div className="siu-searchview-idle">
          <div>
            <div className="siu-searchview-section-head">
              <h2 className="siu-searchview-section-title">最近访问的对话</h2>
              <span className="siu-searchview-section-hint">从 bootstrap threads 取前 6 个</span>
            </div>
            {recentThreads.length > 0 ? (
              <div className="siu-searchview-recent-grid">
                {recentThreads.map((thread) => (
                  <button
                    key={thread.id}
                    type="button"
                    className="siu-searchview-recent-card"
                    onClick={() => onOpenChat?.(thread.projectId, thread.id)}
                  >
                    <span className="siu-searchview-recent-project">
                      <FolderIcon />
                      {projectNameById.get(thread.projectId) ?? thread.projectId}
                    </span>
                    <span className="siu-searchview-recent-title">{thread.title}</span>
                    <span className="siu-searchview-recent-meta">
                      <span className={`siu-searchview-status siu-searchview-status--${thread.status}`}>
                        {threadStatusLabel(thread.status)}
                      </span>
                      <span>{formatTimestamp(thread.updatedAt)}</span>
                    </span>
                  </button>
                ))}
              </div>
            ) : (
              <div className="siu-searchview-idle-empty">
                {bootstrap ? '暂无最近会话' : '正在加载会话列表…'}
              </div>
            )}
          </div>

          <div>
            <div className="siu-searchview-section-head">
              <h2 className="siu-searchview-section-title">热门建议搜索</h2>
              <span className="siu-searchview-section-hint">点击直接搜索</span>
            </div>
            <div className="siu-searchview-suggestions">
              {SUGGESTED_QUERIES.map((term) => (
                <button
                  key={term}
                  type="button"
                  className="siu-searchview-suggestion"
                  onClick={() => applySuggestion(term)}
                >
                  <SearchIcon />
                  {term}
                </button>
              ))}
            </div>
          </div>
        </div>
      ) : showLoading ? (
        <div className="siu-searchview-loading">
          <span className="siu-searchview-spinner" aria-hidden="true" />
          <span>正在搜索历史消息…</span>
        </div>
      ) : results.length === 0 ? (
        <div className="siu-searchview-empty">
          <span className="siu-searchview-empty-icon">
            <SearchIcon />
          </span>
          <div className="siu-searchview-empty-title">没有找到包含 "{trimmedQuery || trimmedInput}" 的消息</div>
          <div className="siu-searchview-empty-hint">试试更换关键词，或放宽项目 / 范围 / 角色筛选条件</div>
        </div>
      ) : (
        <div className="siu-searchview-list" ref={listRef} role="listbox" aria-label="搜索结果">
          {results.map((item, index) => {
            const isActive = index === activeIndexSafe;
            const isExpanded = expandedKey === item.key;
            const context = isExpanded ? item.context ?? contextCache[item.key] : undefined;
            const isLoadingContext = isExpanded && contextLoadingKey === item.key && !context;

            return (
              <div
                key={item.key}
                data-result-index={index}
                data-active={isActive}
                className="siu-searchview-result"
                role="option"
                aria-selected={isActive}
                onMouseMove={() => setActiveIndex(index)}
                onMouseDown={(event) => event.preventDefault()}
                onClick={() => openResult(item)}
              >
                <div className="siu-searchview-result-head">
                  <span className="siu-searchview-project-tag">
                    <FolderIcon />
                    {item.projectName}
                  </span>
                  <button
                    type="button"
                    className="siu-searchview-result-title"
                    onClick={(event) => {
                      event.stopPropagation();
                      openResult(item);
                    }}
                  >
                    {item.threadTitle}
                  </button>
                  <span className="siu-searchview-result-spacer" />
                  <span className={`siu-searchview-role siu-searchview-role--${roleModifier(item.role)}`}>
                    {roleLabel(item.role)}
                  </span>
                  <span className="siu-searchview-result-time">{formatTimestamp(item.timestamp)}</span>
                </div>

                <div className="siu-searchview-snippet">
                  {item.prefixEllipsis ? <span className="siu-searchview-ellipsis">…</span> : null}
                  {renderSnippet(item.snippet, item.highlights)}
                  {item.suffixEllipsis ? <span className="siu-searchview-ellipsis">…</span> : null}
                </div>

                <div className="siu-searchview-result-foot">
                  <span className="siu-searchview-result-meta">
                    {item.agent ? <span className="siu-searchview-agent">{item.agent}</span> : null}
                    {item.authorLabel && item.role !== 'user' ? <span>{item.authorLabel}</span> : null}
                    {item.matchCount > 1 ? <span>{item.matchCount} 处命中</span> : null}
                  </span>
                  <button
                    type="button"
                    className="siu-searchview-expand-btn"
                    aria-expanded={isExpanded}
                    onClick={(event) => {
                      event.stopPropagation();
                      void toggleExpand(item);
                    }}
                  >
                    {isExpanded ? '收起上下文' : '查看上下文'}
                    <ChevronIcon />
                  </button>
                </div>

                {isExpanded ? (
                  <div
                    className="siu-searchview-context"
                    onClick={(event) => event.stopPropagation()}
                    onMouseDown={(event) => event.stopPropagation()}
                  >
                    <div className="siu-searchview-context-header">
                      完整上下文预览 <span>当前消息前后各 3 条</span>
                    </div>
                    {isLoadingContext ? (
                      <div className="siu-searchview-context-loading">正在加载上下文…</div>
                    ) : (
                      <div className="siu-searchview-context-list">
                        {(context ?? fallbackContext(item)).map((message) => (
                          <div
                            key={message.id}
                            className={`siu-searchview-context-item${message.isCurrent ? ' siu-searchview-context-item--current' : ''}`}
                          >
                            <div className="siu-searchview-context-meta">
                              <span className={`siu-searchview-role siu-searchview-role--${roleModifier(message.role)}`}>
                                {roleLabel(message.role)}
                              </span>
                              {message.authorLabel && message.role !== 'user' ? (
                                <span className="siu-searchview-context-author">{message.authorLabel}</span>
                              ) : null}
                              <span className="siu-searchview-context-time">{formatTimestamp(message.timestamp)}</span>
                            </div>
                            <div className="siu-searchview-context-text">{message.text}</div>
                          </div>
                        ))}
                      </div>
                    )}
                  </div>
                ) : null}
              </div>
            );
          })}
        </div>
      )}
    </section>
  );
}

export default SearchView;
