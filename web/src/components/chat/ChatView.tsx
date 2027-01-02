/// <reference path="./css.d.ts" />
import * as React from 'react';
import type {
  AgentKind,
  ApiBridge,
  BootstrapData,
  ChatMessage,
  ModelOption,
  QueueItem,
  QueueOpResult,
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
import { SendQueueTray } from './SendQueueTray';
import {
  createQueueItemId,
  createQueueRequestId,
  deliveryToLocalState,
  errorText,
  isUnknownDeliveryError,
  queueResultError,
  loadLocalQueue,
  mergeQueueForDisplay,
  queueForTarget,
  queueTargetKey,
  reconcileLocalQueue,
  saveLocalQueue,
  type LocalQueueItem,
} from './sendQueue';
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
  const [localQueue, setLocalQueue] = React.useState<LocalQueueItem[]>(() => loadLocalQueue());
  const [queueBusy, setQueueBusy] = React.useState<{
    id: string | null;
    action: 'edit' | 'discard' | 'resend' | 'resume' | 'verify' | null;
  }>({ id: null, action: null });
  const [queueError, setQueueError] = React.useState<string | null>(null);
  const [queueNotice, setQueueNotice] = React.useState<string | null>(null);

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
  const targetKey = queueTargetKey(projectId, currentThreadId);
  const targetRef = React.useRef({ projectId, threadId: currentThreadId });
  targetRef.current = { projectId, threadId: currentThreadId };
  const targetKeyRef = React.useRef(targetKey);
  targetKeyRef.current = targetKey;
  const localQueueRef = React.useRef(localQueue);
  const bootstrapVersionRef = React.useRef(0);
  const serverQueueRef = React.useRef<QueueItem[]>([]);
  const queueInFlightRef = React.useRef<Set<string>>(new Set());
  const autoVerifyRunningRef = React.useRef(false);
  const autoVerifyLastRef = React.useRef(0);
  const autoVerifyTimerRef = React.useRef<number | null>(null);
  const [autoVerifyTick, setAutoVerifyTick] = React.useState(0);
  const applyLocalQueue = React.useCallback(
    (updater: (prev: LocalQueueItem[]) => LocalQueueItem[]) => {
      const next = updater(localQueueRef.current);
      if (next === localQueueRef.current) return;
      localQueueRef.current = next;
      saveLocalQueue(next);
      setLocalQueue(next);
    },
    [],
  );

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
    async (silent?: boolean): Promise<BootstrapData | null> => {
      if (!bridge) return null;
      const startedAt = Date.now();
      const pending = fetchVisibleBootstrap(bridge);
      if (!pending) return null;
      bootFetchStartRef.current = Math.max(bootFetchStartRef.current, startedAt);
      const req = ++bootReqRef.current;
      try {
        const data = await pending;
        if (!mountedRef.current || req !== bootReqRef.current || isPageHidden()) return null;
        setBootstrap(data);
        bootstrapRef.current = data;
        setScopedError('bootstrap', null);
        bootstrapVersionRef.current += 1;
        const target = targetRef.current;
        const key = queueTargetKey(target.projectId, target.threadId);
        const server = queueForTarget(data, target);
        const reconciled = reconcileLocalQueue(
          localQueueRef.current,
          server.items,
          key,
          bootstrapVersionRef.current,
        );
        if (reconciled.changed) applyLocalQueue(() => reconciled.items);
        return data;
      } catch (e) {
        if (!silent && mountedRef.current && req === bootReqRef.current && !isPageHidden()) {
          setScopedError('bootstrap', '无法加载项目信息，请检查连接后重试');
        }
        return null;
      }
    },
    [bridge, projectId, setScopedError, applyLocalQueue],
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

  // Steering capability comes from the backend; fall back conservatively for
  // older payloads. Non-lossless engines require an explicit interrupt choice.
  const targetNativeSteer = React.useMemo(() => {
    if (currentThreadId) {
      if (currentWorker && typeof currentWorker.nativeSteer === 'boolean') {
        return currentWorker.nativeSteer;
      }
      const fromBoot = (bootstrap?.threads ?? []).find((t) => t.id === currentThreadId);
      if (fromBoot && typeof fromBoot.nativeSteer === 'boolean') return fromBoot.nativeSteer;
    } else if (project && typeof project.nativeSteer === 'boolean') {
      return project.nativeSteer;
    }
    return currentAgent === 'pi' || currentAgent === 'claude' || currentAgent === 'codex';
  }, [bootstrap, currentThreadId, currentWorker, project, currentAgent]);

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

  const targetQueue = React.useMemo(
    () => queueForTarget(bootstrap, { projectId, threadId: currentThreadId }),
    [bootstrap, projectId, currentThreadId],
  );
  serverQueueRef.current = targetQueue.items;

  const displayQueue = React.useMemo(
    () => mergeQueueForDisplay(targetQueue.items, localQueue, targetKey),
    [targetQueue.items, localQueue, targetKey],
  );

  /* ---------------------------- actions --------------------------- */

  const legacySend = React.useCallback(
    async (trimmed: string): Promise<boolean> => {
      if (!bridge) return false;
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
        return true;
      } catch (e) {
        setMessages((prev) => prev.filter((m) => m.id !== tempId));
        setScopedError('messages', '发送失败，请重试');
        return false;
      } finally {
        setSending(false);
      }
    },
    [bridge, projectId, currentThreadId, selectedModel, composerAgent, setScopedError],
  );

  const handleSend = React.useCallback(
    async (
      text: string,
      mode: 'queue' | 'steer' = 'queue',
      confirmInterrupt = false,
    ): Promise<boolean> => {
      if (!bridge) {
        setScopedError('messages', '未连接后端，无法发送');
        return false;
      }
      const trimmed = text.trim();
      if (!trimmed) return false;
      setQueueError(null);
      setQueueNotice(null);
      errorSourceRef.current = null;
      setError(null);

      if (mode === 'steer') {
        if (!bridge.steerMessage) {
          const msg = '当前后端不支持立即插话，内容已保留';
          setQueueError(msg);
          setScopedError('messages', msg);
          return false;
        }
      } else if (!bridge.enqueueMessage) {
        if (working) {
          const msg = '当前后端不支持排队发送，请停止当前回复后再发送';
          setQueueError(msg);
          setScopedError('messages', msg);
          return false;
        }
        return legacySend(trimmed);
      }

      const target = { projectId, threadId: currentThreadId };
      const key = queueTargetKey(projectId, currentThreadId);
      const itemId = createQueueItemId();
      const requestId = createQueueRequestId();
      const agent = composerAgent;
      const model = selectedModel || undefined;
      applyLocalQueue((prev) => [
        ...prev,
        {
          id: itemId,
          text: trimmed,
          targetKey: key,
          state: 'sending',
          confirmed: false,
          agent,
          model,
        },
      ]);

      const settleTerminal = async (delivery: string) => {
        applyLocalQueue((prev) => prev.filter((it) => it.id !== itemId));
        await loadBootstrap(true);
        if (delivery === 'delivered') {
          setQueueNotice('消息已确认送达，无需重试');
          void loadMessages({ silent: true });
        } else if (delivery === 'discarded') {
          setQueueNotice('消息已撤回，不会重发');
        }
        return true;
      };

      const markQueued = async (serverId: string, state: 'queued' | 'uncertain') => {
        const minVersion = bootstrapVersionRef.current + 1;
        applyLocalQueue((prev) =>
          prev.map((it) =>
            it.id === itemId
              ? {
                  ...it,
                  id: serverId,
                  state,
                  confirmed: true,
                  minBootstrapVersion: minVersion,
                  error: state === 'uncertain' ? '状态未知，请核实' : undefined,
                }
              : it,
          ),
        );
        await loadBootstrap(true);
        if (state === 'uncertain') {
          setQueueError('发送状态未知，内容已保留在待发列表，请核实后再决定是否重试');
        }
        return true;
      };

      try {
        const call = mode === 'steer' ? bridge.steerMessage! : bridge.enqueueMessage!;
        const res = await call.call(bridge, {
          projectId: target.projectId,
          threadId: target.threadId,
          text: trimmed,
          itemId,
          requestId,
          agent,
          model,
          ...(mode === 'steer' ? { confirmInterrupt } : {}),
        });
        const submitErr = queueResultError(res, '发送失败，请重试');
        if (submitErr) throw submitErr;
        const serverId = res.id || itemId;
        const delivery = res.delivery || '';
        if (delivery === 'sent' || delivery === 'delivered' || delivery === 'discarded') {
          if (delivery === 'sent') {
            applyLocalQueue((prev) => prev.filter((it) => it.id !== itemId));
            await loadBootstrap(true);
            void loadMessages({ silent: true });
            return true;
          }
          return settleTerminal(delivery);
        }
        if (delivery === 'uncertain') {
          return markQueued(serverId, 'uncertain');
        }
        return markQueued(serverId, 'queued');
      } catch (e) {
        // Unknown delivery: verify the logical item ID against durable queue
        // and receipts. Never infer "not delivered" just from absence in Queue.
        if (!isUnknownDeliveryError(e)) {
          applyLocalQueue((prev) => prev.filter((it) => it.id !== itemId));
          const msg = errorText(e, '发送失败，请重试');
          setQueueError(msg);
          setScopedError('messages', msg);
          return false;
        }
        let outcome: QueueOpResult | null = null;
        if (bridge.verifyQueuedMessage) {
          try {
            outcome = await bridge.verifyQueuedMessage({
              projectId: target.projectId,
              threadId: target.threadId,
              itemId,
            });
          } catch (ve) {
            if (!errorText(ve, '').includes('不支持')) outcome = null;
          }
        }
        if (outcome && outcome.delivery) {
          const delivery = outcome.delivery;
          if (delivery === 'delivered' || delivery === 'discarded') {
            return settleTerminal(delivery);
          }
          const state = deliveryToLocalState(delivery);
          const serverBacked =
            delivery === 'waiting' ||
            delivery === 'queued' ||
            delivery === 'sending' ||
            delivery === 'uncertain';
          if (state) {
            const minVersion = serverBacked ? bootstrapVersionRef.current + 1 : undefined;
            const verifyError =
              delivery === 'uncertain' || delivery === 'unknown'
                ? '状态未知，请核实'
                : delivery === 'never'
                  ? '服务端未收到这条消息，可安全重试'
                  : delivery === 'absent'
                    ? '服务端无此记录且历史已截断，无法确认是否已送达'
                    : undefined;
            applyLocalQueue((prev) =>
              prev.map((it) =>
                it.id === itemId
                  ? {
                      ...it,
                      text: outcome.text && outcome.text.trim() ? outcome.text : it.text,
                      state,
                      confirmed: serverBacked,
                      minBootstrapVersion: minVersion,
                      error: verifyError,
                    }
                  : it,
              ),
            );
            setQueueError(
              delivery === 'never'
                ? '服务端确认尚未收到这条消息，内容已保留，可安全重试'
                : delivery === 'absent'
                  ? '服务端无此消息记录且历史已截断，无法确认是否已送达；内容已保留'
                  : delivery === 'uncertain' || delivery === 'unknown'
                    ? '发送状态未知，内容已保留在待发列表，请核实后再决定是否重试'
                    : null,
            );
            void loadBootstrap(true);
            return true;
          }
        }
        // Older daemon fallback: check the queue snapshot once.
        try {
          const data = await bridge.getBootstrap();
          const server = queueForTarget(data, target);
          if (server.items.some((it) => it.id === itemId)) {
            return markQueued(itemId, 'queued');
          }
        } catch {
          /* keep content as uncertain below */
        }
        applyLocalQueue((prev) =>
          prev.map((it) =>
            it.id === itemId
              ? { ...it, state: 'uncertain', error: '状态未知，请核实' }
              : it,
          ),
        );
        setQueueError('发送状态未知，无法确认是否已送达；内容已保留，请核实后再决定是否重试');
        return true;
      }
    },
    [
      bridge,
      projectId,
      currentThreadId,
      working,
      composerAgent,
      selectedModel,
      applyLocalQueue,
      loadBootstrap,
      loadMessages,
      legacySend,
      setScopedError,
    ],
  );

  const beginQueueOp = React.useCallback(
    (id: string, action: 'edit' | 'discard' | 'resend' | 'resume' | 'verify'): boolean => {
      const guard = `${action}:${id}`;
      if (queueInFlightRef.current.size > 0 || queueInFlightRef.current.has(guard)) return false;
      queueInFlightRef.current.add(guard);
      setQueueBusy({ id, action });
      setQueueError(null);
      setQueueNotice(null);
      return true;
    },
    [],
  );

  const endQueueOp = React.useCallback(() => {
    queueInFlightRef.current.clear();
    setQueueBusy({ id: null, action: null });
  }, []);

  const verifyTargetItem = React.useCallback(
    async (target: { projectId: string; threadId?: string }, id: string): Promise<QueueOpResult | null> => {
      if (!bridge?.verifyQueuedMessage) return null;
      try {
        return await bridge.verifyQueuedMessage({
          projectId: target.projectId,
          threadId: target.threadId,
          itemId: id,
        });
      } catch (e) {
        if (errorText(e, '').includes('不支持')) return null;
        throw e;
      }
    },
    [bridge],
  );

  const settleQueueTerminal = React.useCallback(
    async (
      key: string,
      id: string,
      delivery: 'delivered' | 'discarded',
      context: 'send' | 'edit' | 'discard' | 'resend' | 'verify',
    ): Promise<boolean> => {
      applyLocalQueue((prev) =>
        prev.filter((it) => !(it.id === id && it.targetKey === key)),
      );
      setQueueError(null);
      await loadBootstrap(true);
      if (delivery === 'delivered') {
        if (context === 'edit') setQueueNotice('消息已送达，无法修改');
        else if (context === 'discard') setQueueNotice('消息已送达，无法撤回');
        else setQueueNotice('消息已确认送达，无需重试');
        void loadMessages({ silent: true });
      } else if (context === 'edit') {
        setQueueNotice('消息已撤回，无法修改');
      } else {
        setQueueNotice('消息已撤回，不会重发');
      }
      return true;
    },
    [applyLocalQueue, loadBootstrap, loadMessages],
  );

  const applyVerifiedLocal = React.useCallback(
    (
      key: string,
      id: string,
      outcome: QueueOpResult,
      fallback?: { text?: string; agent?: string; model?: string },
    ) => {
      const delivery = outcome.delivery || '';
      const state = deliveryToLocalState(delivery);
      const serverBacked =
        delivery === 'waiting' ||
        delivery === 'queued' ||
        delivery === 'sending' ||
        delivery === 'uncertain' ||
        delivery === 'edited' ||
        delivery === 'resumed';
      const error =
        delivery === 'uncertain' || delivery === 'unknown'
          ? '状态未知，请核实'
          : delivery === 'never'
            ? '服务端未收到这条消息，可安全重试'
            : delivery === 'absent'
              ? '服务端无此记录且回执历史不完整，无法确认是否已送达'
              : undefined;
      const minVersion = serverBacked ? bootstrapVersionRef.current + 1 : undefined;
      applyLocalQueue((prev) => {
        let found = false;
        const next = prev.map((it) => {
          if (it.id !== id || it.targetKey !== key) return it;
          found = true;
          const text =
            outcome.text && outcome.text.trim() ? outcome.text : it.text;
          return {
            ...it,
            text,
            state: state ?? it.state,
            confirmed: serverBacked,
            minBootstrapVersion: minVersion,
            error,
          };
        });
        if (!found && state) {
          const text =
            (outcome.text && outcome.text.trim()) || fallback?.text || '';
          if (text) {
            next.push({
              id,
              text,
              targetKey: key,
              state,
              confirmed: serverBacked,
              minBootstrapVersion: minVersion,
              error,
              agent: fallback?.agent,
              model: fallback?.model,
            });
          }
        }
        return next;
      });
    },
    [applyLocalQueue],
  );

  const markLocalError = React.useCallback(
    (key: string, id: string, message: string, state?: LocalQueueItem['state']) => {
      applyLocalQueue((prev) =>
        prev.map((it) =>
          it.id === id && it.targetKey === key
            ? { ...it, ...(state ? { state } : {}), error: message }
            : it,
        ),
      );
    },
    [applyLocalQueue],
  );

  const handleQueueEdit = React.useCallback(
    async (id: string, text: string): Promise<boolean> => {
      const next = text.trim();
      if (!next || !beginQueueOp(id, 'edit')) return false;
      const target = { projectId, threadId: currentThreadId };
      const key = queueTargetKey(projectId, currentThreadId);
      const localItem = localQueueRef.current.find(
        (it) => it.id === id && it.targetKey === key,
      );
      const serverItem = serverQueueRef.current.find((it) => it.id === id);
      const fallback = {
        text: localItem?.text || serverItem?.text || '',
        agent: localItem?.agent,
        model: localItem?.model,
      };
      try {
        let verified: QueueOpResult | null = null;
        try {
          verified = await verifyTargetItem(target, id);
        } catch {
          markLocalError(key, id, '无法核实服务端状态，修改未保存；内容已保留');
          setQueueError('无法核实服务端状态，修改未保存；内容已保留');
          return false;
        }
        if (!verified) {
          if (!serverItem || !bridge?.editQueuedMessage) {
            setQueueError('当前后端不支持核实待发消息，修改未保存；内容已保留');
            return false;
          }
          verified = {
            ok: true,
            id,
            delivery: serverItem.state === 'uncertain' ? 'uncertain' : 'waiting',
            text: serverItem.text,
          };
        }
        const delivery = verified.delivery || '';
        if (delivery === 'delivered' || delivery === 'discarded') {
          return await settleQueueTerminal(key, id, delivery, 'edit');
        }
        if (delivery === 'never') {
          applyLocalQueue((prev) => {
            let found = false;
            const mapped = prev.map((it) => {
              if (it.id !== id || it.targetKey !== key) return it;
              found = true;
              return {
                ...it,
                text: next,
                state: 'never' as const,
                confirmed: false,
                minBootstrapVersion: undefined,
                error: undefined,
              };
            });
            if (!found && fallback.text) {
              mapped.push({
                id,
                text: next,
                targetKey: key,
                state: 'never',
                confirmed: false,
                agent: fallback.agent,
                model: fallback.model,
              });
            }
            return mapped;
          });
          await loadBootstrap(true);
          setQueueNotice('服务端尚未收到这条消息，已更新本地草稿，重试时按同一 ID 发送');
          return true;
        }
        if (delivery === 'absent') {
          applyVerifiedLocal(key, id, verified, fallback);
          await loadBootstrap(true);
          setQueueError('服务端当前无此消息记录且历史不完整，修改未保存；内容已保留，也可选择「仅本地移除」');
          return false;
        }
        if (delivery === 'sending') {
          applyVerifiedLocal(key, id, verified, fallback);
          await loadBootstrap(true);
          setQueueError('消息正在投递中，暂时无法修改；内容已保留');
          return false;
        }
        applyVerifiedLocal(key, id, verified, fallback);
        if (!bridge?.editQueuedMessage) {
          setQueueError('当前后端不支持修改待发消息，内容未变');
          return false;
        }
        const requestId = createQueueRequestId();
        try {
          const res = await bridge.editQueuedMessage({
            projectId: target.projectId,
            threadId: target.threadId,
            itemId: id,
            text: next,
            requestId,
          });
          const editErr = queueResultError(res, '修改失败，请重试');
          if (editErr) throw editErr;
          if (res.delivery === 'delivered' || res.delivery === 'discarded') {
            return await settleQueueTerminal(key, id, res.delivery, 'edit');
          }
          const verifiedUncertain =
            verified.delivery === 'uncertain' || verified.delivery === 'unknown';
          const nextState: LocalQueueItem['state'] =
            verifiedUncertain || res.delivery === 'uncertain' ? 'uncertain' : 'queued';
          const minVersion = bootstrapVersionRef.current + 1;
          applyLocalQueue((prev) => {
            let found = false;
            const mapped = prev.map((it) => {
              if (it.id !== id || it.targetKey !== key) return it;
              found = true;
              return {
                ...it,
                text: next,
                state: nextState,
                confirmed: true,
                minBootstrapVersion: minVersion,
                error: nextState === 'uncertain' ? '状态未知，请核实' : undefined,
              };
            });
            if (!found) {
              mapped.push({
                id,
                text: next,
                targetKey: key,
                state: nextState,
                confirmed: true,
                minBootstrapVersion: minVersion,
                error: nextState === 'uncertain' ? '状态未知，请核实' : undefined,
                agent: fallback.agent,
                model: fallback.model,
              });
            }
            return mapped;
          });
          await loadBootstrap(true);
          return true;
        } catch (e) {
          const errDelivery = (e as { delivery?: string } | null)?.delivery;
          if (errDelivery === 'delivered' || errDelivery === 'discarded') {
            return await settleQueueTerminal(key, id, errDelivery, 'edit');
          }
          if (!isUnknownDeliveryError(e)) {
            const msg = errorText(e, '修改失败，请重试');
            setQueueError(msg);
            try {
              const again = await verifyTargetItem(target, id);
              if (again) {
                const d = again.delivery || '';
                if (d === 'delivered' || d === 'discarded') {
                  return await settleQueueTerminal(key, id, d, 'edit');
                }
                applyVerifiedLocal(key, id, again, fallback);
                await loadBootstrap(true);
                if (d === 'never') {
                  setQueueError('服务端未收到这条消息，修改未保存；内容已保留');
                }
              }
            } catch {
              /* keep original error and local content */
            }
            return false;
          }
          let again: QueueOpResult | null = null;
          try {
            again = await verifyTargetItem(target, id);
          } catch {
            const msg = '修改结果未知，无法核实服务端状态；编辑内容已保留，请恢复连接后重试';
            markLocalError(key, id, msg);
            setQueueError(msg);
            return false;
          }
          if (again) {
            const d = again.delivery || '';
            if (d === 'delivered' || d === 'discarded') {
              return await settleQueueTerminal(key, id, d, 'edit');
            }
            if (d === 'never') {
              applyLocalQueue((prev) => {
                let found = false;
                const mapped = prev.map((it) => {
                  if (it.id !== id || it.targetKey !== key) return it;
                  found = true;
                  return {
                    ...it,
                    text: next,
                    state: 'never' as const,
                    confirmed: false,
                    minBootstrapVersion: undefined,
                    error: undefined,
                  };
                });
                if (!found && fallback.text) {
                  mapped.push({
                    id,
                    text: next,
                    targetKey: key,
                    state: 'never',
                    confirmed: false,
                    agent: fallback.agent,
                    model: fallback.model,
                  });
                }
                return mapped;
              });
              await loadBootstrap(true);
              setQueueNotice('服务端尚未收到这条消息，已更新本地草稿，重试时按同一 ID 发送');
              return true;
            }
            if (d === 'absent') {
              applyVerifiedLocal(key, id, again, fallback);
              await loadBootstrap(true);
              setQueueError('服务端当前无此消息记录且历史不完整，无法确认修改结果；内容已保留');
              return false;
            }
            if (d === 'sending') {
              const applied = (again.text || '') === next;
              applyVerifiedLocal(key, id, again, fallback);
              await loadBootstrap(true);
              if (applied) {
                setQueueError('消息正在投递中，已无法再修改');
                return true;
              }
              setQueueError('消息正在投递中，修改未保存；内容已保留');
              return false;
            }
            const appliedText = again.text && again.text.trim() ? again.text : '';
            if (appliedText === next) {
              applyVerifiedLocal(key, id, again, fallback);
              await loadBootstrap(true);
              return true;
            }
            applyVerifiedLocal(key, id, again, fallback);
            await loadBootstrap(true);
            const msg = '修改结果未确认，已保留编辑内容；当前队列内容以服务端为准，请核实后重试';
            markLocalError(key, id, msg);
            setQueueError(msg);
            return false;
          }
          const msg = '修改结果未知，无法核实服务端状态；编辑内容已保留，请恢复连接后重试';
          markLocalError(key, id, msg);
          setQueueError(msg);
          return false;
        }
      } finally {
        endQueueOp();
      }
    },
    [
      bridge,
      projectId,
      currentThreadId,
      applyLocalQueue,
      applyVerifiedLocal,
      beginQueueOp,
      endQueueOp,
      loadBootstrap,
      markLocalError,
      settleQueueTerminal,
      verifyTargetItem,
    ],
  );

  const handleQueueDiscard = React.useCallback(
    async (id: string): Promise<boolean> => {
      if (!beginQueueOp(id, 'discard')) return false;
      const target = { projectId, threadId: currentThreadId };
      const key = queueTargetKey(projectId, currentThreadId);
      const localItem = localQueueRef.current.find(
        (it) => it.id === id && it.targetKey === key,
      );
      const serverItem = serverQueueRef.current.find((it) => it.id === id);
      const fallback = {
        text: localItem?.text || serverItem?.text || '',
        agent: localItem?.agent,
        model: localItem?.model,
      };
      try {
        let verified: QueueOpResult | null = null;
        try {
          verified = await verifyTargetItem(target, id);
        } catch {
          markLocalError(key, id, '无法核实服务端状态，未撤回；内容已保留');
          setQueueError('无法核实服务端状态，未撤回；内容已保留');
          return false;
        }
        if (!verified) {
          if (!serverItem || !bridge?.discardQueuedMessage) {
            setQueueError('当前后端不支持核实待发消息，未撤回；内容已保留');
            return false;
          }
          verified = {
            ok: true,
            id,
            delivery: serverItem.state === 'uncertain' ? 'uncertain' : 'waiting',
            text: serverItem.text,
          };
        }
        const delivery = verified.delivery || '';
        if (delivery === 'delivered' || delivery === 'discarded') {
          return await settleQueueTerminal(key, id, delivery, 'discard');
        }
        if (delivery === 'never') {
          applyLocalQueue((prev) =>
            prev.filter((it) => !(it.id === id && it.targetKey === key)),
          );
          await loadBootstrap(true);
          setQueueNotice('消息未送达，已移除本地草稿');
          return true;
        }
        if (delivery === 'absent') {
          applyVerifiedLocal(key, id, verified, fallback);
          await loadBootstrap(true);
          setQueueError('服务端当前无此消息记录且历史不完整，未撤回；内容已保留，也可选择「仅本地移除」');
          return false;
        }
        if (delivery === 'sending') {
          applyVerifiedLocal(key, id, verified, fallback);
          await loadBootstrap(true);
          setQueueError('消息正在投递中，无法撤回');
          return false;
        }
        applyVerifiedLocal(key, id, verified, fallback);
        if (!bridge?.discardQueuedMessage) {
          setQueueError('当前后端不支持撤回待发消息，内容已保留');
          return false;
        }
        const requestId = createQueueRequestId();
        try {
          const res = await bridge.discardQueuedMessage({
            projectId: target.projectId,
            threadId: target.threadId,
            itemId: id,
            requestId,
          });
          const discardErr = queueResultError(res, '撤回失败，请重试');
          if (discardErr) throw discardErr;
          if (res.delivery === 'delivered' || res.delivery === 'discarded') {
            return await settleQueueTerminal(key, id, res.delivery, 'discard');
          }
          setQueueError('撤回结果未确认，内容已保留');
          return false;
        } catch (e) {
          const errDelivery = (e as { delivery?: string } | null)?.delivery;
          if (errDelivery === 'delivered' || errDelivery === 'discarded') {
            return await settleQueueTerminal(key, id, errDelivery, 'discard');
          }
          if (!isUnknownDeliveryError(e)) {
            const msg = errorText(e, '撤回失败，请重试');
            let again: QueueOpResult | null = null;
            try {
              again = await verifyTargetItem(target, id);
            } catch {
              /* keep original error */
            }
            if (again) {
              const d = again.delivery || '';
              if (d === 'delivered' || d === 'discarded') {
                return await settleQueueTerminal(key, id, d, 'discard');
              }
              if (d === 'never') {
                applyLocalQueue((prev) =>
                  prev.filter((it) => !(it.id === id && it.targetKey === key)),
                );
                await loadBootstrap(true);
                setQueueNotice('消息未送达，已移除本地草稿');
                return true;
              }
              applyVerifiedLocal(key, id, again, fallback);
              await loadBootstrap(true);
              if (d === 'sending') {
                setQueueError('消息正在投递中，无法撤回');
              } else {
                setQueueError(msg);
              }
              return false;
            }
            setQueueError(msg);
            return false;
          }
          let again: QueueOpResult | null = null;
          try {
            again = await verifyTargetItem(target, id);
          } catch {
            const msg = '撤回结果未确认，无法核实服务端状态；消息已保留，请恢复连接后核实';
            markLocalError(key, id, msg);
            setQueueError(msg);
            return false;
          }
          if (again) {
            const d = again.delivery || '';
            if (d === 'delivered' || d === 'discarded') {
              return await settleQueueTerminal(key, id, d, 'discard');
            }
            if (d === 'never') {
              applyLocalQueue((prev) =>
                prev.filter((it) => !(it.id === id && it.targetKey === key)),
              );
              await loadBootstrap(true);
              setQueueNotice('消息未送达，已移除本地草稿');
              return true;
            }
            applyVerifiedLocal(key, id, again, fallback);
            await loadBootstrap(true);
            if (d === 'sending') {
              setQueueError('消息正在投递中，无法撤回');
              return false;
            }
            if (d === 'absent') {
              setQueueError('服务端无此消息记录且历史不完整，未确认撤回；内容已保留，也可选择「仅本地移除」');
              return false;
            }
            if (d === 'waiting' || d === 'queued' || d === 'uncertain' || d === 'unknown') {
              setQueueError('撤回结果未生效，消息仍在队列中；请核实后重试');
              return false;
            }
          }
          const msg = '撤回结果未确认，无法核实服务端状态；消息已保留，请恢复连接后核实';
          markLocalError(key, id, msg);
          setQueueError(msg);
          return false;
        }
      } finally {
        endQueueOp();
      }
    },
    [
      bridge,
      projectId,
      currentThreadId,
      applyLocalQueue,
      applyVerifiedLocal,
      beginQueueOp,
      endQueueOp,
      loadBootstrap,
      markLocalError,
      settleQueueTerminal,
      verifyTargetItem,
    ],
  );

  const handleQueueResend = React.useCallback(
    async (id: string): Promise<boolean> => {
      if (!beginQueueOp(id, 'resend')) return false;
      const target = { projectId, threadId: currentThreadId };
      const key = queueTargetKey(projectId, currentThreadId);
      const localItem = localQueueRef.current.find(
        (it) => it.id === id && it.targetKey === key,
      );
      const serverItem = serverQueueRef.current.find((it) => it.id === id);
      const fallback = {
        text: localItem?.text || serverItem?.text || '',
        agent: localItem?.agent,
        model: localItem?.model,
      };
      try {
        let verified: QueueOpResult | null = null;
        try {
          verified = await verifyTargetItem(target, id);
        } catch {
          markLocalError(key, id, '无法核实状态，未重试；内容已保留');
          setQueueError('无法核实服务端状态，未重试；内容已保留');
          return false;
        }
        if (!verified) {
          if (serverItem && bridge?.resendQueuedMessage) {
            verified = {
              ok: true,
              id,
              delivery: serverItem.state === 'uncertain' ? 'uncertain' : 'waiting',
              text: serverItem.text,
            };
          } else if (localItem && localItem.state === 'never' && bridge?.enqueueMessage) {
            verified = { ok: true, id, delivery: 'never' };
          } else {
            setQueueError('当前后端不支持核实待发消息，无法安全重试；内容已保留');
            return false;
          }
        }
        const delivery = verified.delivery || '';
        if (delivery === 'delivered' || delivery === 'discarded') {
          return await settleQueueTerminal(key, id, delivery, 'resend');
        }
        if (delivery === 'sending') {
          applyVerifiedLocal(key, id, verified, fallback);
          await loadBootstrap(true);
          setQueueError('消息正在投递中，请稍后核实');
          return false;
        }
        if (delivery === 'absent') {
          applyVerifiedLocal(key, id, verified, fallback);
          await loadBootstrap(true);
          setQueueError('服务端无此消息记录且回执历史不完整，无法安全重试；内容已保留');
          return false;
        }
        if (delivery === 'unknown') {
          applyVerifiedLocal(key, id, verified, fallback);
          await loadBootstrap(true);
          setQueueError('无法确认消息状态，未重试；内容已保留');
          return false;
        }
        if (delivery === 'waiting' || delivery === 'queued') {
          applyVerifiedLocal(key, id, verified, fallback);
          await loadBootstrap(true);
          setQueueError(null);
          return true;
        }
        if (delivery === 'never') {
          const text = localItem?.text || verified.text || fallback.text;
          if (!text) {
            setQueueError('缺少待发送内容，无法重试');
            return false;
          }
          if (!bridge?.enqueueMessage) {
            applyVerifiedLocal(key, id, verified, fallback);
            setQueueError('当前后端不支持重试发送，内容已保留');
            return false;
          }
          const requestId = createQueueRequestId();
          try {
            const res = await bridge.enqueueMessage({
              projectId: target.projectId,
              threadId: target.threadId,
              text,
              itemId: id,
              requestId,
              agent: localItem?.agent,
              model: localItem?.model,
            });
            const retryErr = queueResultError(res, '重试失败，请重试');
            if (retryErr) throw retryErr;
            if (res.delivery === 'delivered' || res.delivery === 'discarded') {
              return await settleQueueTerminal(key, id, res.delivery, 'resend');
            }
            const outcome: QueueOpResult = {
              ...res,
              id: res.id || id,
              delivery: res.delivery || 'waiting',
              text: res.text || text,
            };
            applyVerifiedLocal(key, id, outcome, { ...fallback, text });
            await loadBootstrap(true);
            if (res.delivery === 'uncertain') {
              setQueueError('发送状态未知，内容已保留在待发列表，请核实后再决定是否重试');
            }
            return true;
          } catch (e) {
            const errDelivery = (e as { delivery?: string } | null)?.delivery;
            if (errDelivery === 'delivered' || errDelivery === 'discarded') {
              return await settleQueueTerminal(key, id, errDelivery, 'resend');
            }
            if (!isUnknownDeliveryError(e)) {
              const msg = errorText(e, '重试失败，请重试');
              try {
                const again = await verifyTargetItem(target, id);
                if (again) {
                  const d = again.delivery || '';
                  if (d === 'delivered' || d === 'discarded') {
                    return await settleQueueTerminal(key, id, d, 'resend');
                  }
                  applyVerifiedLocal(key, id, again, { ...fallback, text });
                  await loadBootstrap(true);
                } else {
                  markLocalError(key, id, msg, 'never');
                }
              } catch {
                markLocalError(key, id, msg, 'never');
              }
              setQueueError(msg);
              return false;
            }
            let again: QueueOpResult | null = null;
            try {
              again = await verifyTargetItem(target, id);
            } catch {
              const msg = '重试结果未知，无法核实服务端状态；内容已保留，请恢复连接后核实';
              markLocalError(key, id, msg);
              setQueueError(msg);
              return false;
            }
            if (again) {
              const d = again.delivery || '';
              if (d === 'delivered' || d === 'discarded') {
                return await settleQueueTerminal(key, id, d, 'resend');
              }
              if (d === 'waiting' || d === 'queued' || d === 'sending') {
                applyVerifiedLocal(key, id, again, { ...fallback, text });
                await loadBootstrap(true);
                return true;
              }
              applyVerifiedLocal(key, id, again, { ...fallback, text });
              await loadBootstrap(true);
              const msg =
                d === 'never' || d === 'absent'
                  ? '重试结果未知，无法确认服务端状态；内容已保留，请核实'
                  : '重试结果仍未确认，消息状态未知；内容已保留';
              setQueueError(msg);
              return false;
            }
            const msg = '重试结果未知，无法核实服务端状态；内容已保留，请恢复连接后核实';
            markLocalError(key, id, msg);
            setQueueError(msg);
            return false;
          }
        }
        if (delivery === 'uncertain') {
          applyVerifiedLocal(key, id, verified, fallback);
          if (!bridge?.resendQueuedMessage) {
            setQueueError('当前后端不支持重试待发消息，内容已保留');
            return false;
          }
          const requestId = createQueueRequestId();
          try {
            const res = await bridge.resendQueuedMessage({
              projectId: target.projectId,
              threadId: target.threadId,
              itemId: id,
              requestId,
            });
            const retryErr = queueResultError(res, '重试失败，请重试');
            if (retryErr) throw retryErr;
            if (res.delivery === 'delivered' || res.delivery === 'discarded') {
              return await settleQueueTerminal(key, id, res.delivery, 'resend');
            }
            const outcome: QueueOpResult = {
              ...res,
              id: res.id || id,
              delivery: res.delivery || 'waiting',
              text: res.text || verified.text || fallback.text,
            };
            applyVerifiedLocal(key, id, outcome, { ...fallback, text: outcome.text });
            await loadBootstrap(true);
            if (res.delivery === 'uncertain' || res.delivery === 'unknown') {
              setQueueError('状态仍未知，请核实后再决定是否重试；内容已保留');
              return false;
            }
            return true;
          } catch (e) {
            const errDelivery = (e as { delivery?: string } | null)?.delivery;
            if (errDelivery === 'delivered' || errDelivery === 'discarded') {
              return await settleQueueTerminal(key, id, errDelivery, 'resend');
            }
            if (!isUnknownDeliveryError(e)) {
              const msg = errorText(e, '重试失败，请重试');
              try {
                const again = await verifyTargetItem(target, id);
                if (again) {
                  const d = again.delivery || '';
                  if (d === 'delivered' || d === 'discarded') {
                    return await settleQueueTerminal(key, id, d, 'resend');
                  }
                  applyVerifiedLocal(key, id, again, fallback);
                  await loadBootstrap(true);
                  if (d === 'waiting' || d === 'queued') {
                    setQueueError(null);
                    return true;
                  }
                }
              } catch {
                /* keep original error */
              }
              setQueueError(msg);
              return false;
            }
            let again: QueueOpResult | null = null;
            try {
              again = await verifyTargetItem(target, id);
            } catch {
              const msg = '重试结果未知，无法核实服务端状态；内容已保留，请恢复连接后核实';
              markLocalError(key, id, msg, 'uncertain');
              setQueueError(msg);
              return false;
            }
            if (again) {
              const d = again.delivery || '';
              if (d === 'delivered' || d === 'discarded') {
                return await settleQueueTerminal(key, id, d, 'resend');
              }
              if (d === 'waiting' || d === 'queued' || d === 'sending') {
                applyVerifiedLocal(key, id, again, fallback);
                await loadBootstrap(true);
                return true;
              }
              applyVerifiedLocal(key, id, again, fallback);
              await loadBootstrap(true);
              if (d === 'uncertain' || d === 'unknown') {
                setQueueError('重试结果仍未确认，消息状态未知；内容已保留');
              } else {
                setQueueError('重试结果未知，无法确认服务端状态；内容已保留');
              }
              return false;
            }
            const msg = '重试结果未知，无法核实服务端状态；内容已保留，请恢复连接后核实';
            markLocalError(key, id, msg, 'uncertain');
            setQueueError(msg);
            return false;
          }
        }
        applyVerifiedLocal(key, id, verified, fallback);
        await loadBootstrap(true);
        setQueueError('无法确认消息状态，未重试；内容已保留');
        return false;
      } finally {
        endQueueOp();
      }
    },
    [
      bridge,
      projectId,
      currentThreadId,
      applyLocalQueue,
      applyVerifiedLocal,
      beginQueueOp,
      endQueueOp,
      loadBootstrap,
      markLocalError,
      settleQueueTerminal,
      verifyTargetItem,
    ],
  );

  const handleQueueRemoveLocal = React.useCallback(
    async (id: string): Promise<boolean> => {
      const key = queueTargetKey(projectId, currentThreadId);
      applyLocalQueue((prev) => prev.filter((it) => !(it.id === id && it.targetKey === key)));
      setQueueError(null);
      setQueueNotice('已从本地列表移除；未执行服务端撤回，不撤销已送达的内容');
      void loadBootstrap(true);
      return true;
    },
    [projectId, currentThreadId, applyLocalQueue, loadBootstrap],
  );

  // Automatic read-only convergence after reconnect / late-arriving receipts.
  // Only calls verifyQueuedMessage (queueStatus on server). Never auto-resends,
  // never deletes server items, pauses while the page is hidden, and never stalls:
  // timers live in autoVerifyTimerRef (cleared on unmount / when converged, NOT on
  // ordinary bootstrap updates while a verify request is in flight), and the
  // in-flight completion always re-arms a follow-up check when items remain.
  const scheduleAutoVerify = React.useCallback((delayMs: number) => {
    if (autoVerifyTimerRef.current !== null) return;
    autoVerifyTimerRef.current = window.setTimeout(() => {
      autoVerifyTimerRef.current = null;
      setAutoVerifyTick((v) => v + 1);
    }, Math.max(50, delayMs));
  }, []);

  React.useEffect(() => {
    return () => {
      if (autoVerifyTimerRef.current !== null) {
        window.clearTimeout(autoVerifyTimerRef.current);
        autoVerifyTimerRef.current = null;
      }
    };
  }, []);

  React.useEffect(() => {
    const onVis = () => {
      if (typeof document !== 'undefined' && !document.hidden) {
        setAutoVerifyTick((v) => v + 1);
      }
    };
    document.addEventListener('visibilitychange', onVis);
    return () => document.removeEventListener('visibilitychange', onVis);
  }, []);

  React.useEffect(() => {
    const target = { projectId, threadId: currentThreadId };
    const key = queueTargetKey(projectId, currentThreadId);
    const candidates = localQueueRef.current.filter(
      (it) =>
        it.targetKey === key &&
        !it.confirmed &&
        (it.state === 'uncertain' ||
          it.state === 'absent' ||
          it.state === 'never' ||
          it.state === 'sending'),
    );
    const clearScheduled = () => {
      if (autoVerifyTimerRef.current !== null) {
        window.clearTimeout(autoVerifyTimerRef.current);
        autoVerifyTimerRef.current = null;
      }
    };
    if (!bridge?.verifyQueuedMessage || !bootstrap || candidates.length === 0) {
      clearScheduled();
      return;
    }
    if (typeof document !== 'undefined' && document.hidden) {
      clearScheduled();
      return;
    }
    const hasLongTail = candidates.some((c) => c.state === 'absent' || c.state === 'never');
    const minInterval = hasLongTail ? 8000 : 2000;
    if (autoVerifyRunningRef.current) {
      // A verify request is in flight (e.g. bootstrap just refreshed): ensure a
      // follow-up tick is scheduled so completion cannot leave the pump idle.
      scheduleAutoVerify(Math.min(2000, minInterval));
      return;
    }
    const sinceLast = Date.now() - autoVerifyLastRef.current;
    if (sinceLast < minInterval) {
      scheduleAutoVerify(minInterval - sinceLast);
      return;
    }
    clearScheduled();
    autoVerifyLastRef.current = Date.now();
    autoVerifyRunningRef.current = true;
    void (async () => {
      try {
        let deliveredAny = false;
        for (const it of candidates.slice(0, 8)) {
          try {
            const out = await bridge.verifyQueuedMessage!({
              projectId: target.projectId,
              threadId: target.threadId,
              itemId: it.id,
            });
            if (!out || !out.delivery) continue;
            if (out.delivery === 'delivered' || out.delivery === 'discarded') {
              applyLocalQueue((prev) =>
                prev.filter((p) => !(p.id === it.id && p.targetKey === key)),
              );
              if (out.delivery === 'delivered') deliveredAny = true;
            } else {
              applyVerifiedLocal(key, it.id, out, {
                text: it.text,
                agent: it.agent,
                model: it.model,
              });
            }
          } catch {
            // Query unreachable: keep local text, ID and state unchanged.
          }
        }
        if (deliveredAny) {
          await loadBootstrap(true);
          void loadMessages({ silent: true });
        }
      } finally {
        autoVerifyRunningRef.current = false;
        if (mountedRef.current && !(typeof document !== 'undefined' && document.hidden)) {
          const remaining = localQueueRef.current.some(
            (it) =>
              it.targetKey === key &&
              !it.confirmed &&
              (it.state === 'uncertain' || it.state === 'absent' || it.state === 'never' || it.state === 'sending'),
          );
          if (remaining) {
            const longTailNow = localQueueRef.current.some(
              (it) => it.targetKey === key && (it.state === 'absent' || it.state === 'never'),
            );
            scheduleAutoVerify(longTailNow ? 8000 : 2000);
          }
        }
      }
    })();
  }, [
    bootstrap,
    autoVerifyTick,
    projectId,
    currentThreadId,
    bridge,
    scheduleAutoVerify,
    applyLocalQueue,
    applyVerifiedLocal,
    loadBootstrap,
    loadMessages,
  ]);

  const handleQueueVerify = React.useCallback(
    async (id: string): Promise<boolean> => {
      if (!beginQueueOp(id, 'verify')) return false;
      const target = { projectId, threadId: currentThreadId };
      const key = queueTargetKey(projectId, currentThreadId);
      const localItem = localQueueRef.current.find(
        (it) => it.id === id && it.targetKey === key,
      );
      const serverItem = serverQueueRef.current.find((it) => it.id === id);
      const fallback = {
        text: localItem?.text || serverItem?.text || '',
        agent: localItem?.agent,
        model: localItem?.model,
      };
      try {
        let outcome: QueueOpResult | null = null;
        try {
          outcome = await verifyTargetItem(target, id);
        } catch (e) {
          setQueueError(errorText(e, '核实失败，请重试'));
          return false;
        }
        if (outcome) {
          const delivery = outcome.delivery || '';
          if (delivery === 'delivered' || delivery === 'discarded') {
            return await settleQueueTerminal(key, id, delivery, 'verify');
          }
          applyVerifiedLocal(key, id, outcome, fallback);
          await loadBootstrap(true);
          if (delivery === 'never') {
            setQueueError(null);
            setQueueNotice('服务端确认尚未收到这条消息，可安全重试');
          } else if (delivery === 'absent') {
            setQueueError('服务端当前无此消息记录且历史不完整，未确认是否送达；不会自动重试，内容已保留');
          } else if (delivery === 'uncertain' || delivery === 'unknown') {
            setQueueError('状态未知：仍未确认是否已送达；请核对对话后再决定是否重试');
          } else if (delivery === 'sending') {
            setQueueError('消息正在投递中');
          } else {
            setQueueError(null);
          }
          return true;
        }
        // Older daemon fallback: only the queue snapshot is available. Absence
        // cannot prove non-delivery, so keep the item uncertain and warn.
        const data = await loadBootstrap(true);
        const server = queueForTarget(data, target);
        if (server.items.some((it) => it.id === id)) {
          applyLocalQueue((prev) =>
            prev.filter((it) => !(it.id === id && it.targetKey === key)),
          );
          setQueueError(null);
          return true;
        }
        setQueueError('无法查询送达记录，队列中也没有该消息；请核对对话后再决定是否重试');
        return false;
      } finally {
        endQueueOp();
      }
    },
    [
      beginQueueOp,
      endQueueOp,
      loadBootstrap,
      projectId,
      currentThreadId,
      applyLocalQueue,
      applyVerifiedLocal,
      settleQueueTerminal,
      verifyTargetItem,
    ],
  );

  const handleResumeQueue = React.useCallback(async (): Promise<boolean> => {
    if (!beginQueueOp('__queue__', 'resume')) return false;
    try {
      if (!bridge?.resumeQueue) {
        setQueueError('当前后端不支持继续发送队列');
        return false;
      }
      const res = await bridge.resumeQueue({
        projectId,
        threadId: currentThreadId,
        requestId: createQueueRequestId(),
      });
      const resumeErr = queueResultError(res, '继续发送失败，请重试');
      if (resumeErr) throw resumeErr;
      await loadBootstrap(true);
      return true;
    } catch (e) {
      setQueueError(errorText(e, '继续发送失败，请重试'));
      void loadBootstrap(true);
      return false;
    } finally {
      endQueueOp();
    }
  }, [bridge, projectId, currentThreadId, beginQueueOp, endQueueOp, loadBootstrap]);

  const handleStop = React.useCallback(async () => {
    if (!bridge) return;
    try {
      await bridge.interrupt({ projectId, threadId: currentThreadId });
      setQueueError(null);
      // Confirmed stop: immediately clear stale streaming flags and resync.
      setMessages((prev) =>
        prev.some((m) => m.streaming) ? prev.map((m) => (m.streaming ? { ...m, streaming: false } : m)) : prev,
      );
      void loadMessages({ silent: true });
      // Stop pauses any pending queue server-side; refresh to show the state.
      await loadBootstrap(true);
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
          <SendQueueTray
            items={displayQueue}
            paused={targetQueue.paused}
            projectHeld={targetQueue.projectHeld}
            busyId={queueBusy.id}
            busyAction={queueBusy.action}
            error={queueError}
            notice={queueNotice || targetQueue.recoverError || null}
            onEdit={handleQueueEdit}
            onDiscard={handleQueueDiscard}
            onResend={handleQueueResend}
            onResume={handleResumeQueue}
            onVerify={handleQueueVerify}
            onRemoveLocal={handleQueueRemoveLocal}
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
            steerRequiresConfirm={!targetNativeSteer}
            contextPercent={contextPercent}
            disabled={!bridge}
            onSend={(text, mode, confirmInterrupt) => handleSend(text, mode, confirmInterrupt)}
            onStop={() => void handleStop()}
          />
        </div>
      </div>
    </div>
  );
}

export default ChatView;
