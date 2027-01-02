/// <reference path="./css.d.ts" />
import * as React from 'react';
import type {
  AgentKind,
  ApiBridge,
  BootstrapData,
  ChatMessage,
  ModelOption,
  WorkerThread,
} from '../../api/types';
import { AgentIcon } from './AgentIcon';
import { MessageList } from './MessageList';
import {
  Composer,
  composerAgentLabel,
  getStoredComposerAgent,
  modelsForAgent,
  type ComposerHandle,
} from './Composer';
import { InlineApprovalBar } from './InlineApprovalBar';
import { EmptyState } from './EmptyState';
import { WorkingStrip } from './WorkingStrip';
import { computeLiveStatus, isWorkingLiveStatus, useLiveStatus } from '../shell/live-status';
import { matchesConversationEvent, mergeChatMessages } from './messageMerge';
import {
  fetchVisibleBootstrap,
  isPageHidden,
  subscribePageLifecycle,
  trackLifecycleRequest,
} from '../../lib/visibility';
import { ViewRecovery, type RecoverableViewKind } from '../../lib/view-recovery';
import '../../styles/tokens.css';
import './ChatView.css';

export interface ChatViewProps {
  projectId: string;
  threadId?: string;
  title?: string;
  bridge?: ApiBridge;
  activeWorkers?: WorkerThread[];
  onOpenTask?: (id: string) => void;
  onOpenThread?: (id: string) => void;
  onOpenPanel?: (tab: 'tasks' | 'context' | 'diff') => void;
  onOpenInbox?: () => void;
}

function getBridge(explicit?: ApiBridge): ApiBridge | undefined {
  if (explicit) return explicit;
  if (typeof window !== 'undefined' && window.superiu) return window.superiu;
  return undefined;
}

function normalizeThread(threadId?: string): string | undefined {
  return threadId && threadId.trim() !== '' ? threadId : undefined;
}

function errorMessage(e: unknown): string {
  if (e instanceof Error) return e.message;
  if (typeof e === 'string') return e;
  return 'Unknown error';
}

export function ChatView({
  projectId,
  threadId,
  title,
  bridge: bridgeProp,
  activeWorkers,
  onOpenTask,
  onOpenThread,
  onOpenPanel,
  onOpenInbox,
}: ChatViewProps) {
  const bridge = getBridge(bridgeProp);
  const liveStore = useLiveStatus(bridge);
  const currentThreadId = normalizeThread(threadId);

  const [bootstrap, setBootstrap] = React.useState<BootstrapData | null>(null);
  const [messages, setMessages] = React.useState<ChatMessage[]>([]);
  const [fetchedTitle, setFetchedTitle] = React.useState<string | undefined>(undefined);
  const [loading, setLoading] = React.useState<boolean>(true);
  const [error, setError] = React.useState<string | null>(null);
  const [sending, setSending] = React.useState(false);
  const [composerAgent, setComposerAgent] = React.useState<string>(() => getStoredComposerAgent());
  const [selectedModel, setSelectedModel] = React.useState<string>('');
  const [scrolled, setScrolled] = React.useState(false);
  const [atBottom, setAtBottom] = React.useState(true);

  const scrollRef = React.useRef<HTMLDivElement | null>(null);
  const composerRef = React.useRef<ComposerHandle | null>(null);
  const initialReqRef = React.useRef(0);
  const silentSeqRef = React.useRef(0);
  const bootReqRef = React.useRef(0);
  const loadedKeyRef = React.useRef<string | null>(null);
  const bootFetchStartRef = React.useRef(0);
  const mountedRef = React.useRef(true);
  const sessionRef = React.useRef<string | undefined>(undefined);
  const currentTargetKeyRef = React.useRef(`${projectId}\u0000${currentThreadId ?? ''}`);
  currentTargetKeyRef.current = `${projectId}\u0000${currentThreadId ?? ''}`;
  const viewRecoveryRef = React.useRef<ViewRecovery | null>(null);
  const recoveryRetryFnRef = React.useRef<((kind: RecoverableViewKind, targetKey: string) => void) | null>(null);

  React.useEffect(() => {
    return () => {
      viewRecoveryRef.current?.dispose();
      viewRecoveryRef.current = null;
    };
  }, []);

  const bootstrapRef = React.useRef<BootstrapData | null>(null);
  const errorSourceRef = React.useRef<'messages' | 'bootstrap' | null>(null);
  const atBottomRef = React.useRef(true);
  const forceScrollRef = React.useRef(true);
  const scrolledRef = React.useRef(false);

  React.useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
    };
  }, []);

  React.useEffect(() => {
    bootstrapRef.current = bootstrap;
  }, [bootstrap]);

  const setScopedError = React.useCallback(
    (source: 'messages' | 'bootstrap', message: string | null) => {
      if (message === null) {
        if (errorSourceRef.current === source) {
          errorSourceRef.current = null;
          setError(null);
        }
        return;
      }
      errorSourceRef.current = source;
      setError(message);
    },
    [],
  );

  const getViewRecovery = React.useCallback((): ViewRecovery => {
    if (!viewRecoveryRef.current) {
      viewRecoveryRef.current = new ViewRecovery({
        isTargetCurrent: (kind, targetKey) => kind === 'messages' && targetKey === currentTargetKeyRef.current,
        onRetry: (kind, targetKey) => {
          recoveryRetryFnRef.current?.(kind, targetKey);
        },
        onChange: () => {
          if (!mountedRef.current || isPageHidden()) return;
          const info = viewRecoveryRef.current?.getEntry('messages', currentTargetKeyRef.current);
          if (!info) return;
          if (info.failed) {
            setScopedError(
              'messages',
              info.exhausted
                ? '对话加载多次失败，请检查服务状态后点击重试'
                : '对话加载失败（已保留当前内容），正在自动重试…',
            );
          } else if (errorSourceRef.current === 'messages') {
            setScopedError('messages', null);
          }
        },
      });
    }
    return viewRecoveryRef.current;
  }, [setScopedError]);

  /* ----------------------------- data ----------------------------- */

  const loadMessages = React.useCallback(
    async (opts?: { silent?: boolean; fromRetry?: boolean }) => {
      const silent = !!opts?.silent;
      if (!bridge) {
        if (!silent) setLoading(false);
        return;
      }
      if (isPageHidden()) return;
      const key = `${projectId}:${currentThreadId ?? ''}`;

      const targetKey = `${projectId}\u0000${currentThreadId ?? ''}`;
      const vr = getViewRecovery();
      if (!opts?.fromRetry && vr.shouldDeferExternal('messages', targetKey)) {
        // Cooldown/exhausted budget: timer-driven retry or manual button owns
        // the next fetch. Never issue extra automatic requests in between.
        return;
      }
      if (silent) {
        // Silent refresh: never invalidates a non-silent load's request id.
        // Only the latest silent request is allowed to apply its response.
        const seq = ++silentSeqRef.current;
        try {
          const res = await vr.run('messages', targetKey, () =>
            trackLifecycleRequest(
              bridge.getMessages({
                projectId,
                threadId: currentThreadId,
                limit: 200,
              }),
              'messages',
            ),
          );
          if (!mountedRef.current || seq !== silentSeqRef.current || isPageHidden()) return;
          const session = (res as { session?: string }).session;
          if (session) sessionRef.current = session;
          // HTTP getMessages is a full authoritative window from the same single
          // source as SSE pushes: replaceAll avoids unioning stale rows.
          setMessages((prev) => mergeChatMessages(prev, res.messages ?? [], { replaceAll: true }));
          if (res.title) setFetchedTitle(res.title);
          setScopedError('messages', null);
          loadedKeyRef.current = key;
        } catch {
          // Failure banner and bounded per-target retry are driven by ViewRecovery.
        } finally {
          if (mountedRef.current && seq === silentSeqRef.current && !isPageHidden()) {
            setLoading(false);
          }
        }
        return;
      }

      // Non-silent load: supersedes older non-silent loads and in-flight silent refreshes.
      const reqId = ++initialReqRef.current;
      silentSeqRef.current++;
      setLoading(true);
      try {
        const res = await vr.run('messages', targetKey, () =>
          trackLifecycleRequest(
            bridge.getMessages({
              projectId,
              threadId: currentThreadId,
              limit: 200,
            }),
            'messages',
          ),
        );
        if (!mountedRef.current || reqId !== initialReqRef.current || isPageHidden()) return;
        const session = (res as { session?: string }).session;
        if (session) sessionRef.current = session;
        setMessages((prev) => mergeChatMessages(prev, res.messages ?? [], { replaceAll: true }));
        if (res.title) setFetchedTitle(res.title);
        setScopedError('messages', null);
        forceScrollRef.current = true;
        loadedKeyRef.current = key;
      } catch {
        if (mountedRef.current && reqId === initialReqRef.current && !isPageHidden()) {
          const info = vr.getEntry('messages', targetKey);
          setScopedError(
            'messages',
            info?.exhausted
              ? '对话加载多次失败，请检查服务状态后点击重试'
              : '对话加载失败（已保留当前内容），正在自动重试…',
          );
        }
      } finally {
        if (mountedRef.current && reqId === initialReqRef.current && !isPageHidden()) {
          setLoading(false);
        }
      }
    },
    [bridge, projectId, currentThreadId, setScopedError, getViewRecovery],
  );

  React.useEffect(() => {
    recoveryRetryFnRef.current = (kind, targetKey) => {
      if (kind !== 'messages' || targetKey !== currentTargetKeyRef.current) return;
      void loadMessages({ silent: true, fromRetry: true });
    };
  }, [loadMessages]);

  const loadBootstrap = React.useCallback(
    async (silent?: boolean) => {
      if (!bridge) return;
      const startedAt = Date.now();
      const pending = fetchVisibleBootstrap(bridge);
      if (!pending) return;
      bootFetchStartRef.current = Math.max(bootFetchStartRef.current, startedAt);
      const req = ++bootReqRef.current;
      try {
        const data = await pending;
        if (!mountedRef.current || req !== bootReqRef.current || isPageHidden()) return;
        setBootstrap(data);
        bootstrapRef.current = data;
        setScopedError('bootstrap', null);
      } catch (e) {
        if (!silent && mountedRef.current && req === bootReqRef.current && !isPageHidden()) {
          setScopedError('bootstrap', '无法加载项目信息，请检查连接后重试');
        }
      }
    },
    [bridge, projectId, setScopedError],
  );

  // Reset the selected model whenever the project changes so a previous
  // project's model id is never sent to the new project.
  React.useEffect(() => {
    setSelectedModel('');
  }, [projectId]);

  // Initial load + reload when conversation changes.
  React.useEffect(() => {
    setMessages([]);
    setFetchedTitle(undefined);
    setError(null);
    errorSourceRef.current = null;
    sessionRef.current = undefined;
    viewRecoveryRef.current?.cancelAll(false);
    setSending(false);
    atBottomRef.current = true;
    forceScrollRef.current = true;
    setAtBottom(true);
    scrolledRef.current = false;
    setScrolled(false);
    loadedKeyRef.current = null;
    void loadMessages();
  }, [loadMessages]);

  React.useEffect(() => {
    void loadBootstrap();
  }, [loadBootstrap]);

  // Shared visibility lifecycle: drop in-flight pre-hide responses on hide;
  // on return fetch bootstrap + latest messages for the current conversation.
  React.useEffect(() => {
    if (!bridge) return;
    const resume = () => {
      void loadBootstrap(true);
      const key = `${projectId}:${currentThreadId ?? ''}`;
      if (loadedKeyRef.current === key) void loadMessages({ silent: true });
      else void loadMessages();
    };
    return subscribePageLifecycle((ev) => {
      if (ev.type === 'visibility') {
        if (ev.hidden) {
          initialReqRef.current += 1;
          silentSeqRef.current += 1;
          bootReqRef.current += 1;
          viewRecoveryRef.current?.cancelAll(false);
          return;
        }
        resume();
        return;
      }
      if (ev.type === 'online' && !ev.hidden) {
        // Central lifecycle already deduplicates online recovery emissions;
        // never swallow recovery events triggered by a failed resume.
        resume();
      }
    });
  }, [bridge, projectId, currentThreadId, loadBootstrap, loadMessages]);

  // Live push events.
  React.useEffect(() => {
    if (!bridge) return;
    const off = bridge.onEvent((ev) => {
      if (isPageHidden()) return;
      if (ev.type === 'messages') {
        const matched = matchesConversationEvent(
          { projectId: ev.projectId, threadId: ev.threadId },
          { projectId, threadId: currentThreadId },
          bootstrapRef.current?.threads ?? [],
        );
        if (!matched) return;
        // Discard in-flight silent refreshes that may be older than this push.
        silentSeqRef.current++;
        // Align with 01's session/reset convention: same-source pushes merge by
        // id (preserving paged history and optimistic rows); session switches
        // replace so the old session's rows never linger.
        const session = (ev as { session?: string }).session;
        const sessionChanged = Boolean(session && sessionRef.current && sessionRef.current !== session);
        if (session) sessionRef.current = session;
        setMessages((prev) => mergeChatMessages(prev, ev.messages ?? [], { replaceAll: sessionChanged }));
        // Generic SSE window merge does NOT cancel in-flight HTTP recovery
        // retries (an SSE window without the pending reply must not pretend
        // the failed HTTP load recovered). HTTP retries stay owned by the
        // bounded ViewRecovery schedule and stop on HTTP success. Only hide
        // the error banner here when no HTTP recovery failure is active.
        if (!viewRecoveryRef.current?.getEntry('messages', currentTargetKeyRef.current)?.failed) {
          setScopedError('messages', null);
        }
        setLoading(false);
      } else if (ev.type === 'inbox') {
        setBootstrap((prev) => (prev ? { ...prev, inbox: ev.items } : prev));
      } else if (ev.type === 'threads' || ev.type === 'snapshot') {
        void loadBootstrap(true);
        void loadMessages({ silent: true });
      }
    });
    return off;
  }, [bridge, projectId, currentThreadId, loadBootstrap, loadMessages, setScopedError]);

  /* ---------------------------- derived --------------------------- */

  const project = React.useMemo(
    () => (bootstrap?.projects ?? []).find((p) => p.id === projectId),
    [bootstrap, projectId],
  );

  const models: ModelOption[] = bootstrap?.models ?? [];

  const allWorkers = React.useMemo<WorkerThread[]>(() => {
    if (activeWorkers) return activeWorkers;
    return bootstrap?.threads ?? [];
  }, [activeWorkers, bootstrap]);

  // Membership of the composer working strip derives from the exact same
  // shared live status as left/right rails (not bootstrap status==='working').
  const workingWorkers = allWorkers.filter(
    (w) =>
      (!w.projectId || w.projectId === projectId) &&
      isWorkingLiveStatus(
        computeLiveStatus({
          projectId: w.projectId || projectId,
          threadId: w.id,
          thread: w,
          project,
          inbox: bootstrap?.inbox,
          signals: liveStore?.getSignals(w.projectId || projectId, w.id),
          baseObservedAt: bootFetchStartRef.current,
        }),
      ),
  );

  const currentWorker = currentThreadId
    ? allWorkers.find((w) => w.id === currentThreadId)
    : undefined;

  const currentAgent: AgentKind = currentWorker?.agent ?? project?.leadAgent ?? 'claude';

  const streaming = React.useMemo(() => messages.some((m) => m.streaming), [messages]);

  const threadWorking = currentThreadId
    ? workingWorkers.some((w) => w.id === currentThreadId)
    : project?.leadStatus === 'working';

  // Same computeLiveStatus derivation as left/right rails and WorkingStrip:
  // left/right labels, strip chips, body streaming flag and stop button agree.
  const currentLive = computeLiveStatus({
    projectId,
    threadId: currentThreadId,
    thread: currentWorker,
    project,
    inbox: bootstrap?.inbox,
    signals: liveStore?.getSignals(projectId, currentThreadId),
    baseObservedAt: bootFetchStartRef.current,
  });
  const turnWorking = liveStore ? isWorkingLiveStatus(currentLive) : streaming || !!threadWorking;
  const working = sending || turnWorking;
  const displayMessages = React.useMemo(
    () =>
      turnWorking || !messages.some((m) => m.streaming)
        ? messages
        : messages.map((m) => (m.streaming ? { ...m, streaming: false } : m)),
    [messages, turnWorking],
  );

  const contextPercent = React.useMemo(() => {
    for (let i = messages.length - 1; i >= 0; i--) {
      const p = messages[i].contextPercent;
      if (p !== undefined && p !== null) return p;
    }
    return currentWorker?.contextPercent;
  }, [messages, currentWorker]);

  const headerTitle = title || fetchedTitle || project?.name || 'Conversation';

  const selectedModelLabel = React.useMemo(() => {
    const options = modelsForAgent(composerAgent);
    const found = options.find((m) => m.id === selectedModel);
    if (found) return found.label;
    if (selectedModel) return `${composerAgentLabel(composerAgent)} · ${selectedModel}`;
    const defaultOpt = options[0];
    return defaultOpt ? defaultOpt.label : `${composerAgentLabel(composerAgent)} · 默认模型`;
  }, [selectedModel, composerAgent]);

  const inlineInboxItems = React.useMemo(
    () =>
      (bootstrap?.inbox ?? []).filter(
        (item) =>
          item.projectId === projectId &&
          (item.kind === 'approval' || item.kind === 'permission' || item.kind === 'question'),
      ),
    [bootstrap, projectId],
  );

  /* ---------------------------- actions --------------------------- */

  const handleSend = React.useCallback(
    async (text: string) => {
      if (!bridge) return;
      const trimmed = text.trim();
      if (!trimmed) return;

      const tempId = `local-${Date.now()}-${Math.random().toString(36).slice(2, 7)}`;
      const optimistic: ChatMessage = {
        id: tempId,
        role: 'user',
        authorLabel: 'You',
        createdAt: new Date().toISOString(),
        parts: [{ type: 'text', text: trimmed }],
      };

      forceScrollRef.current = true;
      setMessages((prev) => [...prev, optimistic]);
      setSending(true);
      errorSourceRef.current = null;
      setError(null);

      try {
        const res = await bridge.sendMessage({
          projectId,
          threadId: currentThreadId,
          text: trimmed,
          agent: composerAgent,
          model: selectedModel || undefined,
        });
        if (res && res.ok === false) {
          throw new Error('Failed to send message');
        }
        const returned = res?.message;
        setMessages((prev) => {
          if (!returned) return prev;
          if (returned.role === 'user') {
            const withoutTemp = prev.filter((m) => m.id !== tempId);
            return mergeChatMessages(withoutTemp, [returned]);
          }
          return mergeChatMessages(prev, [returned]);
        });
      } catch (e) {
        setMessages((prev) => prev.filter((m) => m.id !== tempId));
        setScopedError('messages', '发送失败，请重试');
        composerRef.current?.setText(trimmed);
      } finally {
        setSending(false);
      }
    },
    [bridge, projectId, currentThreadId, selectedModel, composerAgent, setScopedError],
  );

  const handleStop = React.useCallback(async () => {
    if (!bridge) return;
    try {
      await bridge.interrupt({ projectId, threadId: currentThreadId });
      // Confirmed stop: immediately clear stale streaming flags and resync.
      setMessages((prev) =>
        prev.some((m) => m.streaming) ? prev.map((m) => (m.streaming ? { ...m, streaming: false } : m)) : prev,
      );
      void loadBootstrap(true);
      void loadMessages({ silent: true });
    } catch (e) {
      setScopedError('messages', '停止失败，请重试');
    }
  }, [bridge, projectId, currentThreadId, setScopedError, loadBootstrap, loadMessages]);

  const handleModelChange = React.useCallback((modelId: string) => {
    setSelectedModel(modelId);
  }, []);

  const handleComposerAgentChange = React.useCallback((agentId: string) => {
    setComposerAgent(agentId);
    setSelectedModel('');
  }, []);

  const handlePickSuggestion = React.useCallback((prompt: string) => {
    composerRef.current?.setText(prompt);
  }, []);

  /* ----------------------------- scroll --------------------------- */

  const scrollToBottom = React.useCallback((smooth: boolean) => {
    const el = scrollRef.current;
    if (!el) return;
    if (smooth && typeof el.scrollTo === 'function') {
      el.scrollTo({ top: el.scrollHeight, behavior: 'smooth' });
    } else {
      el.scrollTop = el.scrollHeight;
    }
    atBottomRef.current = true;
    setAtBottom(true);
  }, []);

  const handleScroll = React.useCallback(() => {
    const el = scrollRef.current;
    if (!el) return;
    const distance = el.scrollHeight - el.scrollTop - el.clientHeight;
    const bottom = distance < 48;
    atBottomRef.current = bottom;
    setAtBottom((prev) => (prev === bottom ? prev : bottom));

    const isScrolled = el.scrollTop > 10;
    if (scrolledRef.current !== isScrolled) {
      scrolledRef.current = isScrolled;
      setScrolled(isScrolled);
    }
  }, []);

  // Auto-scroll on new messages when the user is already at the bottom.
  React.useEffect(() => {
    if (messages.length === 0) return;
    if (forceScrollRef.current || atBottomRef.current) {
      forceScrollRef.current = false;
      const el = scrollRef.current;
      if (el) el.scrollTop = el.scrollHeight;
    }
  }, [messages]);

  // Keep pinned to bottom on resize while at bottom.
  React.useEffect(() => {
    const el = scrollRef.current;
    if (!el || typeof ResizeObserver === 'undefined') return;
    const ro = new ResizeObserver(() => {
      if (atBottomRef.current) el.scrollTop = el.scrollHeight;
    });
    ro.observe(el);
    return () => ro.disconnect();
  }, []);

  /* ----------------------------- render --------------------------- */

  const showEmpty = !loading && messages.length === 0;
  const showScrollButton = !atBottom && messages.length > 0;

  return (
    <div className="siu-chat-root siu-chat">
      <header className={`siu-chat-header ${scrolled ? 'is-scrolled' : ''}`}>
        <div className="siu-chat-header-left">
          <span className="siu-chat-header-agent">
            <AgentIcon agent={currentAgent} size={22} />
          </span>
          <h1 className="siu-chat-title" title={headerTitle}>
            {headerTitle}
          </h1>
          <span className="siu-chat-model-pill" title={selectedModelLabel}>
            {selectedModelLabel}
          </span>
        </div>

        <div className="siu-chat-header-actions">
          <button
            type="button"
            className="siu-header-btn"
            onClick={() => onOpenPanel?.('tasks')}
            title="Open tasks panel"
          >
            <svg viewBox="0 0 24 24" width="14" height="14" fill="none" aria-hidden="true">
              <path d="M4 6.5l1.8 1.8L9 5M4 12.5l1.8 1.8L9 11M4 18.5l1.8 1.8L9 17M12.5 6.5H20M12.5 12.5H20M12.5 18.5H20" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" strokeLinejoin="round" />
            </svg>
            <span>任务</span>
          </button>
          <button
            type="button"
            className="siu-header-btn"
            onClick={() => onOpenPanel?.('context')}
            title="Open context panel"
          >
            <svg viewBox="0 0 24 24" width="14" height="14" fill="none" aria-hidden="true">
              <path d="M12 3.5l8 4.2-8 4.2-8-4.2 8-4.2zM4 12l8 4.2 8-4.2M4 16.3l8 4.2 8-4.2" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round" />
            </svg>
            <span>Context</span>
          </button>
          <button
            type="button"
            className="siu-header-btn"
            onClick={() => onOpenPanel?.('diff')}
            title="Open diff panel"
          >
            <svg viewBox="0 0 24 24" width="14" height="14" fill="none" aria-hidden="true">
              <path d="M8 6l-4 6 4 6M16 6l4 6-4 6M13.5 4l-3 16" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" strokeLinejoin="round" />
            </svg>
            <span>Diff</span>
          </button>
        </div>
      </header>

      <div className="siu-chat-body">
        <div
          className="siu-chat-scroll siu-scroll"
          ref={scrollRef}
          onScroll={handleScroll}
        >
          <div className={`siu-chat-column ${showEmpty ? 'is-empty' : ''}`}>
            {loading && messages.length === 0 && (
              <div className="siu-chat-loading">
                <span className="siu-spinner siu-spinner--lg" />
                <span>正在加载对话…</span>
              </div>
            )}

            {!loading && showEmpty && (
              <EmptyState projectName={project?.name} onPick={handlePickSuggestion} />
            )}

            {messages.length > 0 && (
              <MessageList
                messages={displayMessages}
                onOpenThread={onOpenThread}
                onOpenTask={onOpenTask}
              />
            )}

            {error && (
              <div className="siu-chat-error" role="alert">
                <svg viewBox="0 0 24 24" width="14" height="14" fill="none" aria-hidden="true">
                  <circle cx="12" cy="12" r="8.5" stroke="currentColor" strokeWidth="1.7" />
                  <path d="M12 7.8v5M12 16.1h.01" stroke="currentColor" strokeWidth="1.9" strokeLinecap="round" />
                </svg>
                <span>{error}</span>
                <button
                  type="button"
                  className="siu-chat-error-retry"
                  onClick={() => {
                    viewRecoveryRef.current?.resetForManual('messages', currentTargetKeyRef.current);
                    void loadMessages();
                    void loadBootstrap();
                  }}
                >
                  重试
                </button>
              </div>
            )}
          </div>
        </div>

        {showScrollButton && (
          <button
            type="button"
            className="siu-scroll-bottom"
            onClick={() => scrollToBottom(true)}
            aria-label="Scroll to bottom"
          >
            <svg viewBox="0 0 24 24" width="14" height="14" fill="none" aria-hidden="true">
              <path d="M12 5v14M6 13l6 6 6-6" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" />
            </svg>
            <span>回到底部</span>
          </button>
        )}
      </div>

      <div className="siu-chat-footer">
        <div className="siu-chat-footer-inner">
          <WorkingStrip
            workers={workingWorkers}
            projectId={projectId}
            bridge={bridge}
            project={project}
            inbox={bootstrap?.inbox}
            baseObservedAt={bootFetchStartRef.current}
            onOpenThread={onOpenThread}
          />
          <InlineApprovalBar
            items={inlineInboxItems}
            bridge={bridge}
            onAnswered={() => {
              void loadBootstrap(true);
            }}
            onOpenInbox={onOpenInbox}
          />
          <Composer
            ref={composerRef}
            projectId={projectId}
            threadId={currentThreadId}
            bridge={bridge}
            models={models}
            model={selectedModel}
            onModelChange={handleModelChange}
            agent={currentAgent}
            composerAgent={composerAgent}
            onComposerAgentChange={handleComposerAgentChange}
            working={working}
            contextPercent={contextPercent}
            disabled={!bridge}
            onSend={(text) => void handleSend(text)}
            onStop={() => void handleStop()}
          />
        </div>
      </div>
    </div>
  );
}

export default ChatView;
